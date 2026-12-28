package mods

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var validNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Capability names a bridge permission a mod declares in its manifest.
type Capability string

const (
	CapabilityHTTP    Capability = "http"
	CapabilitySecrets Capability = "secrets"
	CapabilityStorage Capability = "storage"
	CapabilityBadge   Capability = "badge"
	CapabilityNotify  Capability = "notify"
)

var knownCapabilities = map[Capability]struct{}{
	CapabilityHTTP:    {},
	CapabilitySecrets: {},
	CapabilityStorage: {},
	CapabilityBadge:   {},
	CapabilityNotify:  {},
}

var standardHTTPMethods = map[string]struct{}{
	http.MethodGet:    {},
	http.MethodPost:   {},
	http.MethodPut:    {},
	http.MethodPatch:  {},
	http.MethodDelete: {},
	http.MethodHead:   {},
}

// SecretInjection declares outbound headers populated by Go from mod secrets.
type SecretInjection struct {
	Headers map[string]string `json:"headers"`
}

// Manifest describes a Capataz service mod loaded from manifest.json.
type Manifest struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name"`
	Version       string                     `json:"version,omitempty"`
	Preload       []string                   `json:"preload,omitempty"`
	CSS           []string                   `json:"css,omitempty"`
	Capabilities  []string                   `json:"capabilities,omitempty"`
	Hosts         []string                   `json:"hosts,omitempty"`
	HostMethods   map[string][]string        `json:"host_methods,omitempty"`
	HostPaths     map[string][]string        `json:"host_paths,omitempty"`
	PopupHosts    []string                   `json:"popup_hosts,omitempty"`
	InAppHosts    []string                   `json:"in_app_hosts,omitempty"`
	Secrets       []string                   `json:"secrets,omitempty"`
	InjectSecrets map[string]SecretInjection `json:"inject_secrets,omitempty"`
}

// Mod is a validated mod loaded from disk.
type Mod struct {
	Manifest    Manifest
	Dir         string
	Scripts     []string
	Styles      []string
	allowed     map[string]struct{}
	hostMethods map[string]map[string]struct{}
	hostPaths   map[string][]string
	caps        map[Capability]struct{}
	popupHosts  map[string]struct{}
	inAppHosts  map[string]struct{}
	secrets     map[string]struct{}
	token       string
}

// Token returns the capability token of the mod. The token authorizes the
// calls of the mod: it stays in the closure of the preload script of the
// mod, where the scripts of the service page cannot read it.
func (r *Mod) Token() string {
	if r == nil {
		return ""
	}
	return r.token
}

// BaseDir returns the per-user mods directory.
func BaseDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "mods"), nil
}

// LoadByID loads the mod directory named id under BaseDir.
// It returns (nil, nil) when no mod with that ID exists.
func LoadByID(id string) (*Mod, error) {
	return LoadForService(id)
}

// LoadForService loads the mod for serviceID if its directory exists.
// It returns (nil, nil) when no mod is installed for that service.
func LoadForService(serviceID string) (*Mod, error) {
	if !validNameRe.MatchString(serviceID) {
		return nil, fmt.Errorf("mods: invalid service id %q", serviceID)
	}
	base, err := BaseDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, serviceID)
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("mods: %s is not a directory", dir)
	}
	return LoadFromDir(dir)
}

// LoadFromDir reads and validates a mod directory containing manifest.json.
func LoadFromDir(dir string) (*Mod, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, err
	}
	manifestPath, err := resolveInside(realDir, "manifest.json")
	if err != nil {
		return nil, fmt.Errorf("mods: manifest.json: %w", err)
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("mods: %s: %w", manifestPath, err)
	}
	if !validNameRe.MatchString(m.ID) {
		return nil, fmt.Errorf("mods: invalid manifest id %q", m.ID)
	}

	caps := make(map[Capability]struct{}, len(m.Capabilities))
	for i, raw := range m.Capabilities {
		c := Capability(strings.ToLower(strings.TrimSpace(raw)))
		if _, ok := knownCapabilities[c]; !ok {
			return nil, fmt.Errorf("mods: unknown capability %q", raw)
		}
		m.Capabilities[i] = string(c)
		caps[c] = struct{}{}
	}

	allowed := make(map[string]struct{}, len(m.Hosts))
	for i, raw := range m.Hosts {
		h := strings.ToLower(strings.TrimSpace(raw))
		if err := validateHost(h); err != nil {
			return nil, fmt.Errorf("mods: host %q: %w", raw, err)
		}
		m.Hosts[i] = h
		allowed[h] = struct{}{}
	}

	hostMethods := make(map[string]map[string]struct{}, len(m.HostMethods))
	for rawHost, methods := range m.HostMethods {
		h := strings.ToLower(strings.TrimSpace(rawHost))
		if _, ok := allowed[h]; !ok {
			return nil, fmt.Errorf("mods: host_methods host %q is not in hosts allowlist", rawHost)
		}
		set := make(map[string]struct{}, len(methods))
		for i, raw := range methods {
			method := strings.ToUpper(strings.TrimSpace(raw))
			if _, ok := standardHTTPMethods[method]; !ok {
				return nil, fmt.Errorf("mods: host_methods %q: unsupported method %q", h, raw)
			}
			methods[i] = method
			set[method] = struct{}{}
		}
		if len(set) == 0 {
			return nil, fmt.Errorf("mods: host_methods %q: empty method list", h)
		}
		hostMethods[h] = set
	}

	hostPaths := make(map[string][]string, len(m.HostPaths))
	for rawHost, prefixes := range m.HostPaths {
		h := strings.ToLower(strings.TrimSpace(rawHost))
		if _, ok := allowed[h]; !ok {
			return nil, fmt.Errorf("mods: host_paths host %q is not in hosts allowlist", rawHost)
		}
		out := make([]string, 0, len(prefixes))
		for _, raw := range prefixes {
			prefix := strings.TrimSpace(raw)
			if !strings.HasPrefix(prefix, "/") || strings.Contains(prefix, "..") || strings.ContainsAny(prefix, "\\\r\n\t ") {
				return nil, fmt.Errorf("mods: host_paths %q: invalid path prefix %q", h, raw)
			}
			out = append(out, prefix)
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("mods: host_paths %q: empty path list", h)
		}
		hostPaths[h] = out
	}

	popupHosts := make(map[string]struct{}, len(m.PopupHosts))
	for i, raw := range m.PopupHosts {
		h := strings.ToLower(strings.TrimSpace(raw))
		if err := validateHostPattern(h); err != nil {
			return nil, fmt.Errorf("mods: popup_host %q: %w", raw, err)
		}
		m.PopupHosts[i] = h
		popupHosts[h] = struct{}{}
	}

	inAppHosts := make(map[string]struct{}, len(m.InAppHosts))
	for i, raw := range m.InAppHosts {
		h := strings.ToLower(strings.TrimSpace(raw))
		if err := validateHostPattern(h); err != nil {
			return nil, fmt.Errorf("mods: in_app_host %q: %w", raw, err)
		}
		m.InAppHosts[i] = h
		inAppHosts[h] = struct{}{}
	}

	secrets := make(map[string]struct{}, len(m.Secrets))
	for _, name := range m.Secrets {
		if !validNameRe.MatchString(name) {
			return nil, fmt.Errorf("mods: invalid secret name %q", name)
		}
		secrets[name] = struct{}{}
	}

	normalizedInject := make(map[string]SecretInjection, len(m.InjectSecrets))
	for rawHost, inj := range m.InjectSecrets {
		h := strings.ToLower(strings.TrimSpace(rawHost))
		if _, ok := allowed[h]; !ok {
			return nil, fmt.Errorf("mods: inject_secrets host %q is not in hosts allowlist", rawHost)
		}
		normalizedInject[h] = inj
	}
	m.InjectSecrets = normalizedInject

	scripts, err := readAssets(realDir, m.Preload)
	if err != nil {
		return nil, fmt.Errorf("mods: preload: %w", err)
	}
	styles, err := readAssets(realDir, m.CSS)
	if err != nil {
		return nil, fmt.Errorf("mods: css: %w", err)
	}

	token, err := NewToken()
	if err != nil {
		return nil, fmt.Errorf("mods: token: %w", err)
	}

	return &Mod{
		Manifest:    m,
		Dir:         realDir,
		Scripts:     scripts,
		Styles:      styles,
		allowed:     allowed,
		hostMethods: hostMethods,
		hostPaths:   hostPaths,
		caps:        caps,
		popupHosts:  popupHosts,
		inAppHosts:  inAppHosts,
		secrets:     secrets,
		token:       token,
	}, nil
}

// HostAllowed reports whether host is in the mod's exact allowlist.
func (r *Mod) HostAllowed(host string) bool {
	if r == nil {
		return false
	}
	_, ok := r.allowed[strings.ToLower(strings.TrimSpace(host))]
	return ok
}

// HasCapability reports whether the manifest grants c.
func (r *Mod) HasCapability(c Capability) bool {
	if r == nil {
		return false
	}
	_, ok := r.caps[c]
	return ok
}

// MethodAllowed reports whether method is allowed for host. Hosts without a
// host_methods entry allow the standard HTTP methods.
func (r *Mod) MethodAllowed(host, method string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	method = strings.ToUpper(strings.TrimSpace(method))
	if r != nil {
		if set, ok := r.hostMethods[host]; ok {
			_, allowed := set[method]
			return allowed
		}
	}
	_, ok := standardHTTPMethods[method]
	return ok
}

// PathAllowed reports whether path starts with one of the host's configured
// path prefixes. Hosts without a host_paths entry allow every path.
func (r *Mod) PathAllowed(host, path string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if r == nil {
		return false
	}
	prefixes, ok := r.hostPaths[host]
	if !ok {
		return true
	}
	if path == "" {
		path = "/"
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// PopupAllowed reports whether rawURL may open in an in-app popup window.
func (r *Mod) PopupAllowed(rawURL string) bool {
	if r == nil || len(r.popupHosts) == 0 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	return hostPatternAllowed(r.popupHosts, strings.ToLower(u.Hostname()))
}

// InAppAllowed reports whether rawURL may navigate inside the Service's
// webview, including iframes, while the mod is loaded. Hosts are exact or a
// "*.domain" wildcard, HTTPS only.
func (r *Mod) InAppAllowed(rawURL string) bool {
	if r == nil || len(r.inAppHosts) == 0 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	return hostPatternAllowed(r.inAppHosts, host)
}

// hostPatternAllowed matches host against exact entries and "*.domain"
// wildcards in set.
func hostPatternAllowed(set map[string]struct{}, host string) bool {
	if host == "" {
		return false
	}
	if _, ok := set[host]; ok {
		return true
	}
	for pattern := range set {
		if strings.HasPrefix(pattern, "*.") && strings.HasSuffix(host, pattern[1:]) {
			return true
		}
	}
	return false
}

// SecretAllowed reports whether name is declared in the mod manifest.
func (r *Mod) SecretAllowed(name string) bool {
	if r == nil {
		return false
	}
	_, ok := r.secrets[name]
	return ok
}

// validateHostPattern accepts an exact hostname or a "*.domain" wildcard.
func validateHostPattern(pattern string) error {
	if strings.HasPrefix(pattern, "*.") {
		return validateHost(strings.TrimPrefix(pattern, "*."))
	}
	return validateHost(pattern)
}

func validateHost(host string) error {
	if host == "" {
		return errors.New("empty host")
	}
	if strings.ContainsAny(host, "*:/\\?#@ \t") {
		return errors.New("must be an exact hostname without scheme, port, path, or wildcard")
	}
	return nil
}

func readAssets(realDir string, relPaths []string) ([]string, error) {
	out := make([]string, 0, len(relPaths))
	for _, rel := range relPaths {
		p, err := resolveInside(realDir, rel)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", rel, err)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, string(data))
	}
	return out, nil
}

func resolveInside(realDir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.New("path must be relative")
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("path escapes mod directory")
	}
	candidate := filepath.Join(realDir, clean)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	prefix := realDir + string(os.PathSeparator)
	if !strings.HasPrefix(resolved, prefix) {
		return "", errors.New("symlink escapes mod directory")
	}
	return resolved, nil
}
