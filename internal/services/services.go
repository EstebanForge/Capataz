package services

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Spec describes one service container instance.
type Spec struct {
	ID         string
	Name       string
	URL        string
	UserAgent  string
	Options    map[string]string
	InAppHosts []string
	// AuthPopupPaths lists path words that mark an in-app window.open as an
	// SSO/OAuth popup. "sso" matches /start_google_sso, not /lesson.
	AuthPopupPaths []string
	Disabled       bool
	ModDisabled    bool
	// AdBlock overrides the app ad blocking setting when non-nil.
	AdBlock *bool
	// ZoomPercent overrides the app zoom percentage when > 0 (25..500).
	ZoomPercent int
	// AutoSuspendEnabled opts this service into per-service idle auto-suspend.
	AutoSuspendEnabled bool
	// AutoSuspendMinutes is the idle timeout (1..60) when AutoSuspendEnabled is true.
	AutoSuspendMinutes int
}

const (
	// DefaultZoomPercent is the default page zoom percentage (100% = 1.0x).
	DefaultZoomPercent = 100
	// MinZoomPercent is the minimum allowed zoom percentage.
	MinZoomPercent = 25
	// MaxZoomPercent is the maximum allowed zoom percentage.
	MaxZoomPercent = 500
	// MinServiceAutoSuspendMinutes is the minimum per-service auto-suspend timeout.
	MinServiceAutoSuspendMinutes = 1
	// MaxServiceAutoSuspendMinutes is the maximum per-service auto-suspend timeout.
	MaxServiceAutoSuspendMinutes = 60
	// DefaultServiceAutoSuspendMinutes is what the editor uses for a blank timeout.
	DefaultServiceAutoSuspendMinutes = 15
)

// ValidateAutoSuspend checks per-service auto-suspend settings.
func ValidateAutoSuspend(enabled bool, minutes int) error {
	if enabled {
		if minutes < MinServiceAutoSuspendMinutes || minutes > MaxServiceAutoSuspendMinutes {
			return fmt.Errorf("auto_suspend_minutes must be %d..%d when auto_suspend_enabled is true (got %d)", MinServiceAutoSuspendMinutes, MaxServiceAutoSuspendMinutes, minutes)
		}
		return nil
	}
	if minutes != 0 && (minutes < MinServiceAutoSuspendMinutes || minutes > MaxServiceAutoSuspendMinutes) {
		return fmt.Errorf("auto_suspend_minutes must be %d..%d (got %d)", MinServiceAutoSuspendMinutes, MaxServiceAutoSuspendMinutes, minutes)
	}
	return nil
}

// EffectiveAutoSuspendMinutes returns the service auto-suspend timeout when
// enabled, otherwise the app-level idle suspend timeout.
func (s Spec) EffectiveAutoSuspendMinutes(globalMinutes int) int {
	if s.AutoSuspendEnabled && s.AutoSuspendMinutes > 0 {
		return s.AutoSuspendMinutes
	}
	return globalMinutes
}

// ValidateZoomPercent accepts 0 (unset/inherit) or MinZoomPercent..MaxZoomPercent.
func ValidateZoomPercent(pct int) error {
	if pct == 0 || (pct >= MinZoomPercent && pct <= MaxZoomPercent) {
		return nil
	}
	return fmt.Errorf("zoom_percent must be %d..%d (got %d)", MinZoomPercent, MaxZoomPercent, pct)
}

// EffectiveZoomPercent returns the service zoom percentage, then the app
// default, then DefaultZoomPercent.
func (s Spec) EffectiveZoomPercent(appDefault int) int {
	if s.ZoomPercent > 0 {
		return s.ZoomPercent
	}
	if appDefault > 0 {
		return appDefault
	}
	return DefaultZoomPercent
}

// EffectiveZoomFactor returns the effective page zoom factor (1.0 = 100%).
func (s Spec) EffectiveZoomFactor(appDefault int) float64 {
	return float64(s.EffectiveZoomPercent(appDefault)) / 100.0
}

// EffectiveAdBlock reports whether ad blocking applies to this service.
func (s Spec) EffectiveAdBlock(global bool) bool {
	if s.AdBlock != nil {
		return *s.AdBlock
	}
	return global
}

// OriginMatcher precomputes the resolved origin and normalized in-app hosts
// for a Spec. Keep it with the owner (for example a serviceEntry) rather than
// inside Spec, whose fields can be copied and mutated by value.
type OriginMatcher struct {
	scheme    string
	host      string
	hostPort  string
	inAppHost []string
}

// NewOriginMatcher builds an OriginMatcher from the current Spec values.
func NewOriginMatcher(s Spec) *OriginMatcher {
	m := &OriginMatcher{}
	if svcURL, err := url.Parse(strings.TrimSpace(s.ResolvedURL())); err == nil {
		m.scheme = strings.ToLower(svcURL.Scheme)
		m.host = strings.ToLower(svcURL.Hostname())
		m.hostPort = effectiveHostPort(svcURL)
	}
	for _, h := range s.InAppHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			m.inAppHost = append(m.inAppHost, h)
		}
	}
	return m
}

func (m *OriginMatcher) hostInApp(host string) bool {
	if m == nil {
		return false
	}
	for _, h := range m.inAppHost {
		if h == host {
			return true
		}
		if strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) {
			return true
		}
	}
	return false
}

// InAppAllowed reports whether rawURL should navigate inside this service's
// webview instead of opening in the default OS browser.
func (m *OriginMatcher) InAppAllowed(rawURL string) bool {
	if m == nil {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if m.host != "" && strings.EqualFold(m.host, host) {
		if u.Scheme == m.scheme || (m.scheme == "http" && u.Scheme == "https") {
			return true
		}
	}
	if u.Scheme != "https" {
		return false
	}
	return m.hostInApp(host)
}

// OriginAllowed reports whether rawURL is the Service's own origin (scheme,
// host and effective port) or an explicitly configured HTTPS in-app host.
func (m *OriginMatcher) OriginAllowed(rawURL string) bool {
	if m == nil {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if m.host != "" && u.Scheme == m.scheme && effectiveHostPort(u) == m.hostPort {
		return true
	}
	if u.Scheme != "https" {
		return false
	}
	if effectiveHostPort(u) != host+":443" {
		return false
	}
	return m.hostInApp(host)
}

// InAppAllowed reports whether rawURL should navigate inside this service's
// webview instead of opening in the default OS browser.
func (s Spec) InAppAllowed(rawURL string) bool {
	return NewOriginMatcher(s).InAppAllowed(rawURL)
}

// OriginAllowed reports whether rawURL is the Service's own origin (scheme,
// host and effective port) or an explicitly configured HTTPS in-app host.
func (s Spec) OriginAllowed(rawURL string) bool {
	return NewOriginMatcher(s).OriginAllowed(rawURL)
}

// NormalizeInAppHosts trims, lowercases, and dedupes host entries, keeping
// first-seen order.
func NormalizeInAppHosts(hosts []string) []string {
	out := make([]string, 0, len(hosts))
	seen := make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	return out
}

// NormalizeAuthPopupPaths trims, lowercases, and dedupes path words, keeping
// first-seen order.
func NormalizeAuthPopupPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// ValidateAuthPopupPaths rejects path words that carry URL syntax; each entry
// is one path word such as "sso" or "oauth", never a full path or URL.
func ValidateAuthPopupPaths(paths []string) error {
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.ContainsAny(p, "/?#:@ \t") {
			return fmt.Errorf("auth_popup_paths entry %q must be a single path word without / ? # : @ or spaces", p)
		}
	}
	return nil
}

// IsAuthPopupURL reports whether rawURL is an HTTPS URL whose path carries one
// of the service's AuthPopupPaths words as a whole segment, or as an '_'/'-'
// separated part of a segment, within the first two path segments. Whole-word
// matching keeps /lesson from matching "sso" while /start_google_sso still
// does; the segment cap keeps deep page paths such as /src/auth/x.go out.
func (s Spec) IsAuthPopupURL(rawURL string) bool {
	if len(s.AuthPopupPaths) == 0 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	want := make(map[string]struct{}, len(s.AuthPopupPaths))
	for _, p := range s.AuthPopupPaths {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			want[p] = struct{}{}
		}
	}
	depth := 0
	for _, seg := range strings.Split(strings.ToLower(u.Path), "/") {
		if seg == "" {
			continue
		}
		if depth++; depth > 2 {
			break
		}
		if _, ok := want[seg]; ok {
			return true
		}
		for _, part := range strings.FieldsFunc(seg, func(r rune) bool { return r == '_' || r == '-' }) {
			if _, ok := want[part]; ok {
				return true
			}
		}
	}
	return false
}

func effectiveHostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return strings.ToLower(u.Hostname()) + ":" + port
}

// SessionName returns the persistent MyGo session identifier for this service.
func (s Spec) SessionName() string {
	return "svc-" + s.ID
}

// ResolvedURL substitutes service options into the URL template.
// It returns an empty string while a placeholder is unresolved.
func (s Spec) ResolvedURL() string {
	u := s.URL
	for k, v := range s.Options {
		u = strings.ReplaceAll(u, "{{"+k+"}}", v)
	}
	if strings.Contains(u, "{{") {
		return ""
	}
	return u
}

// MissingOptions returns the URL placeholder names that have no option value,
// in template order. A Service with any missing option cannot resolve its URL.
func (s Spec) MissingOptions() []string {
	var missing []string
	for _, name := range s.Placeholders() {
		if strings.TrimSpace(s.Options[name]) == "" {
			missing = append(missing, name)
		}
	}
	return missing
}

// ValidateOptions checks that option values used in the URL host template are
// valid hostname labels, so an option cannot move the resolved origin.
func (s Spec) ValidateOptions() error {
	hostPart := s.URL
	if i := strings.Index(hostPart, "://"); i >= 0 {
		hostPart = hostPart[i+3:]
	}
	if i := strings.IndexAny(hostPart, "/?#"); i >= 0 {
		hostPart = hostPart[:i]
	}
	for _, name := range Placeholders(hostPart) {
		v := strings.TrimSpace(s.Options[name])
		if v == "" {
			continue
		}
		if !hostnameLabelRe.MatchString(v) {
			return fmt.Errorf("option %q value %q is not a valid hostname label", name, v)
		}
	}
	return nil
}

// EffectiveUserAgent returns the spec's user agent, then the app default,
// then the platform default.
func (s Spec) EffectiveUserAgent(appDefault string) string {
	if s.UserAgent != "" {
		return s.UserAgent
	}
	if appDefault != "" {
		return appDefault
	}
	return DefaultUserAgent()
}

// SafariMacUserAgent is the Safari 27.3 user agent reported on macOS.
const SafariMacUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.3 Safari/605.1.15"

// MaxIdleSuspendMinutes caps auto-hibernate to 7 days to avoid duration overflow.
const MaxIdleSuspendMinutes = 10080

// DefaultUserAgent returns the platform-appropriate default user agent.
func DefaultUserAgent() string {
	return DefaultUserAgentForOS(runtime.GOOS)
}

// DefaultUserAgentForOS returns the default user agent for the given GOOS.
// WebKit on macOS and Linux uses SafariMacUserAgent so strict web apps do not
// reject hybrid X11+Safari strings. Windows runs Edge WebView2 (Chromium), so
// returning empty keeps WebView2's native User-Agent matching its Sec-CH-UA
// client hints and avoids Google's "browser may not be secure" check.
func DefaultUserAgentForOS(goos string) string {
	if goos == "windows" {
		return ""
	}
	return SafariMacUserAgent
}

// Default returns the starter Services used when services.json is absent.
// It keeps the original built-ins so upgrades do not lose rail entries.
func Default() []Spec {
	return []Spec{
		catalogSpec("gmail"),
		catalogSpec("whatsapp"),
		legacySpec("gmail-2"),
		catalogSpec("slack"),
		catalogSpec("asana-harvest"),
		catalogSpec("harvest"),
	}
}

var (
	hostnameLabelRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	prefixBadgeRe   = regexp.MustCompile(`^[\s•●·*!-]*[\(\[](\d{1,3})\+?[\)\]]`)
	inboxBadgeRe    = regexp.MustCompile(`(?i)\b(?:inbox|my tasks)\s*\((\d{1,3})\+?\)`)
)

// ParseUnreadCount extracts an unread badge count from common web service titles.
func ParseUnreadCount(title string) int {
	t := strings.TrimSpace(title)
	if t == "" {
		return 0
	}
	if m := prefixBadgeRe.FindStringSubmatch(t); len(m) == 2 {
		n, err := strconv.Atoi(m[1])
		if err == nil && n > 0 {
			return n
		}
		return 0
	}
	if m := inboxBadgeRe.FindStringSubmatch(t); len(m) == 2 {
		n, err := strconv.Atoi(m[1])
		if err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func parseVmRSSKB(status string) (int64, bool) {
	return parseVmRSSKBBytes([]byte(status))
}

func parseVmRSSKBBytes(data []byte) (int64, bool) {
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line = data[:i]
			data = data[i+1:]
		} else {
			data = nil
		}
		if !bytes.HasPrefix(line, []byte("VmRSS:")) {
			continue
		}
		rest := bytes.TrimSpace(line[len("VmRSS:"):])
		i := 0
		var kb int64
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			kb = kb*10 + int64(rest[i]-'0')
			i++
		}
		if i == 0 {
			return 0, false
		}
		if i < len(rest) && rest[i] != ' ' && rest[i] != '\t' {
			return 0, false
		}
		return kb, true
	}
	return 0, false
}

// SumUniqueRSSKB totals resident memory in KiB across distinct positive PIDs.
func SumUniqueRSSKB(pids []int) int64 {
	return sumUniqueRSSKB(pids, ProcessRSSKB)
}

func sumUniqueRSSKB(pids []int, read func(int) (int64, bool)) int64 {
	seen := make(map[int]struct{}, len(pids))
	var total int64
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		if _, ok := seen[pid]; ok {
			continue
		}
		seen[pid] = struct{}{}
		if kb, ok := read(pid); ok {
			total += kb
		}
	}
	return total
}

// FormatMB rounds KiB to the nearest mebibyte for display.
func FormatMB(kb int64) string {
	if kb <= 0 {
		return "0 MB"
	}
	mb := (kb + 512) / 1024
	return fmt.Sprintf("%d MB", mb)
}

// ShortURL formats a URL for single-line status display by stripping queries when long.
func ShortURL(raw string, maxLen int) string {
	if raw == "" || maxLen <= 0 || len(raw) <= maxLen {
		return raw
	}
	s := raw
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		s = u.Host + u.Path
	}
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}
