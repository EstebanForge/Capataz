package adblock

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
)

const (
	// MaxRulesPerList is WebKit's content blocker limit for one compiled list.
	MaxRulesPerList = 150000

	// ConverterVersion invalidates cached conversions when the output changes.
	ConverterVersion = "1"
)

const (
	ReasonScriptlet       = "scriptlet"
	ReasonProcedural      = "procedural-cosmetic"
	ReasonCosmeticExcept  = "cosmetic-exception"
	ReasonUnsupportedOpt  = "unsupported-option"
	ReasonMixedDomains    = "mixed-domains"
	ReasonInvalidRegex    = "invalid-regex"
	ReasonInvalidPattern  = "invalid-pattern"
	ReasonNonASCII        = "non-ascii"
	ReasonInvalidDomain   = "invalid-domain"
	ReasonBadSelector     = "bad-selector"
	ReasonUnsupportedType = "unsupported-type"
	ReasonHostsEntry      = "hosts-entry"
)

const (
	domainPrefix = `^[^:]+://+([^:/]+\.)?`
	separator    = `[^a-zA-Z0-9_.%-]`
)

// Rule is one WebKit content blocker rule.
type Rule struct {
	Trigger Trigger `json:"trigger"`
	Action  Action  `json:"action"`
	kind    ruleKind
}

type Trigger struct {
	URLFilter                string   `json:"url-filter"`
	URLFilterIsCaseSensitive bool     `json:"url-filter-is-case-sensitive,omitempty"`
	IfDomain                 []string `json:"if-domain,omitempty"`
	UnlessDomain             []string `json:"unless-domain,omitempty"`
	ResourceType             []string `json:"resource-type,omitempty"`
	LoadType                 []string `json:"load-type,omitempty"`
}

type Action struct {
	Type     string `json:"type"`
	Selector string `json:"selector,omitempty"`
}

type ruleKind uint8

const (
	kindPre ruleKind = iota
	kindException
	kindPost
)

// Stats counts what a conversion kept and dropped.
type Stats struct {
	Total     int            `json:"total"`
	Network   int            `json:"network"`
	Exception int            `json:"exception"`
	Cosmetic  int            `json:"cosmetic"`
	Dropped   int            `json:"dropped"`
	Reasons   map[string]int `json:"reasons,omitempty"`
}

// Converted holds the rules and stats of one filter list conversion.
type Converted struct {
	Rules []Rule
	Stats Stats
}

// Convert parses an Adblock Plus or uBlock Origin filter list into WebKit
// content blocker rules.
func forEachLine(text string, fn func(line string) bool) {
	for len(text) > 0 {
		line := text
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			line = text[:i]
			text = text[i+1:]
		} else {
			text = ""
		}
		if strings.HasSuffix(line, "\r") {
			line = line[:len(line)-1]
		}
		if !fn(line) {
			return
		}
	}
}

func Convert(text string) (Converted, error) {
	var bad map[string]bool
	if strings.Contains(text, "badfilter") {
		bad = badfilterSet(text)
	}
	c := Converted{Stats: Stats{Reasons: map[string]int{}}}
	if est := len(text) / 48; est > 16 {
		if est > MaxRulesPerList*2 {
			est = MaxRulesPerList * 2
		}
		c.Rules = make([]Rule, 0, est)
	}
	forEachLine(text, func(raw string) bool {
		line := strings.TrimSpace(raw)
		if line == "" || isComment(line) {
			return true
		}
		if len(bad) > 0 && bad[normalizeBadfilter(line)] {
			return true
		}
		c.Stats.Total++
		parsed, reason := parseLine(line)
		if reason != "" {
			c.Stats.Dropped++
			c.Stats.Reasons[reason]++
			return true
		}
		for _, r := range parsed {
			switch r.kind {
			case kindException:
				c.Stats.Exception++
			case kindPre:
				if r.Action.Type == "css-display-none" {
					c.Stats.Cosmetic++
				} else {
					c.Stats.Network++
				}
			case kindPost:
				c.Stats.Network++
			}
			c.Rules = append(c.Rules, r)
		}
		return true
	})
	sort.SliceStable(c.Rules, func(i, j int) bool {
		return c.Rules[i].kind < c.Rules[j].kind
	})
	return c, nil
}

// Chunks serializes the rules into JSON arrays of at most max rules. Every
// chunk carries all exceptions because ignore-previous-rules only affects
// rules earlier in the same list.
func (c Converted) Chunks(max int) ([][]byte, error) {
	if max <= 0 {
		max = MaxRulesPerList
	}
	var pre, exc, post []Rule
	for _, r := range c.Rules {
		switch r.kind {
		case kindException:
			exc = append(exc, r)
		case kindPost:
			post = append(post, r)
		default:
			pre = append(pre, r)
		}
	}
	if len(exc) > max {
		return nil, fmt.Errorf("adblock: %d exceptions exceed chunk limit %d", len(exc), max)
	}
	cap := max - len(exc)
	if cap < 1 {
		cap = 1
	}
	total := len(pre) + len(post)
	n := (total + cap - 1) / cap
	if n < 1 {
		n = 1
	}
	chunks := make([][]byte, 0, n)
	preIdx, postIdx := 0, 0
	for i := 0; i < n; i++ {
		room := cap
		combined := make([]Rule, 0, max)
		for preIdx < len(pre) && room > 0 {
			combined = append(combined, pre[preIdx])
			preIdx++
			room--
		}
		combined = append(combined, exc...)
		for postIdx < len(post) && room > 0 {
			combined = append(combined, post[postIdx])
			postIdx++
			room--
		}
		data, err := json.Marshal(combined)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, data)
	}
	return chunks, nil
}

func isComment(line string) bool {
	if strings.HasPrefix(line, "!") || strings.HasPrefix(line, "[") {
		return true
	}
	if strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "##") && !strings.HasPrefix(line, "#@#") &&
		!strings.HasPrefix(line, "#?#") && !strings.HasPrefix(line, "#%#") && !strings.HasPrefix(line, "#$#") {
		return true
	}
	return false
}

func badfilterSet(text string) map[string]bool {
	bad := map[string]bool{}
	forEachLine(text, func(raw string) bool {
		line := strings.TrimSpace(raw)
		if line == "" || isComment(line) || !strings.Contains(line, "badfilter") {
			return true
		}
		pat, opts, ok := splitOptions(line)
		if !ok {
			return true
		}
		hasBad := false
		var kept []string
		for o := range strings.SplitSeq(opts, ",") {
			o = strings.TrimSpace(o)
			if o == "badfilter" {
				hasBad = true
				continue
			}
			kept = append(kept, o)
		}
		if hasBad {
			bad[pat+"$"+strings.Join(kept, ",")] = true
		}
		return true
	})
	return bad
}

func normalizeBadfilter(line string) string {
	pat, opts, ok := splitOptions(line)
	if !ok {
		return line + "$"
	}
	if !strings.Contains(opts, "badfilter") && !strings.ContainsAny(opts, " \t") {
		return pat + "$" + opts
	}
	kept := make([]string, 0, strings.Count(opts, ",")+1)
	for o := range strings.SplitSeq(opts, ",") {
		o = strings.TrimSpace(o)
		if o != "badfilter" {
			kept = append(kept, o)
		}
	}
	return pat + "$" + strings.Join(kept, ",")
}

// splitOptions splits a filter line at its last unescaped '$'.
func splitOptions(line string) (string, string, bool) {
	idx := -1
	escaped := false
	for i := 0; i < len(line); i++ {
		if escaped {
			escaped = false
			continue
		}
		if line[i] == '\\' {
			escaped = true
			continue
		}
		if line[i] == '$' {
			idx = i
		}
	}
	if idx < 0 {
		return line, "", false
	}
	return line[:idx], line[idx+1:], true
}

type parseOptions struct {
	caseSensitive bool
	important     bool
	loadType      []string
	types         []string
	ifDomain      []string
	unlessDomain  []string
	document      bool
	allTypes      bool
}

func parseLine(line string) ([]Rule, string) {
	if isHostsEntry(line) {
		return nil, ReasonHostsEntry
	}
	if r, reason := parseCosmetic(line); reason != "" || r != nil {
		if r == nil {
			return nil, reason
		}
		return []Rule{*r}, ""
	}
	if r, reason := parseNetwork(line); reason != "" || r != nil {
		if r == nil {
			return nil, reason
		}
		return r, ""
	}
	return nil, ReasonInvalidPattern
}

func isHostsEntry(line string) bool {
	if !strings.ContainsAny(line, " \t") {
		return false
	}
	fields := strings.Fields(line)
	if len(fields) == 2 && strings.Contains(fields[0], ".") && strings.Contains(fields[1], ".") {
		return true
	}
	return false
}

func parseCosmetic(line string) (*Rule, string) {
	markers := []string{"##", "#@#", "#?#", "#%#", "#$#"}
	idx := -1
	marker := ""
	for _, m := range markers {
		if i := strings.Index(line, m); i >= 0 && (idx < 0 || i < idx) {
			idx = i
			marker = m
		}
	}
	if idx < 0 {
		return nil, ""
	}
	if marker != "##" {
		if marker == "#@#" {
			return nil, ReasonCosmeticExcept
		}
		if strings.Contains(line, "+js(") {
			return nil, ReasonScriptlet
		}
		return nil, ReasonProcedural
	}
	selector := strings.TrimSpace(line[idx+2:])
	if selector == "" {
		return nil, ReasonBadSelector
	}
	if strings.Contains(selector, "+js(") {
		return nil, ReasonScriptlet
	}
	if hasProcedural(selector) {
		return nil, ReasonProcedural
	}
	if !validSelector(selector) {
		return nil, ReasonBadSelector
	}
	ifDomain, unlessDomain, reason := parseDomains(line[:idx], ",", true)
	if reason != "" {
		return nil, reason
	}
	r := Rule{
		Trigger: Trigger{
			URLFilter:    ".*",
			IfDomain:     ifDomain,
			UnlessDomain: unlessDomain,
		},
		Action: Action{Type: "css-display-none", Selector: selector},
		kind:   kindPre,
	}
	return &r, ""
}

func hasProcedural(sel string) bool {
	for _, p := range []string{":has(", ":has-text", ":xpath", ":matches-css", ":upward", ":remove(", ":style(", ":watch-attr", ":matches-path"} {
		if strings.Contains(sel, p) {
			return true
		}
	}
	return false
}

func validSelector(sel string) bool {
	if strings.ContainsAny(sel, "{ };@<>\\^\x00\n\r") {
		return false
	}
	var quote byte
	depth := 0
	for i := 0; i < len(sel); i++ {
		c := sel[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return quote == 0 && depth == 0
}

func parseNetwork(line string) ([]Rule, string) {
	exception := strings.HasPrefix(line, "@@")
	if exception {
		line = strings.TrimPrefix(line, "@@")
	}
	pat, opts, hasOpts := splitOptions(line)
	if pat == "" && !hasOpts {
		return nil, ReasonInvalidPattern
	}
	o, reason := parseOptionList(opts)
	if reason != "" {
		return nil, reason
	}

	if exception && o.document && len(o.types) == 1 && len(o.ifDomain) == 0 && len(o.unlessDomain) == 0 && len(o.loadType) == 0 && isHostPattern(pat) {
		domain := hostDomain(pat)
		if domain == "" {
			return nil, ReasonInvalidPattern
		}
		r := Rule{
			Trigger: Trigger{URLFilter: ".*", IfDomain: []string{"*" + domain}},
			Action:  Action{Type: "ignore-previous-rules"},
			kind:    kindException,
		}
		return []Rule{r}, ""
	}

	filters, reason := patternToFilters(pat)
	if reason != "" {
		return nil, reason
	}
	types := o.types
	if len(types) == 0 {
		if o.allTypes {
			types = allResourceTypes()
		} else {
			types = defaultResourceTypes()
		}
	}
	action := Action{Type: "block"}
	kind := kindPre
	if exception {
		action = Action{Type: "ignore-previous-rules"}
		kind = kindException
	} else if o.important {
		kind = kindPost
	}
	rules := make([]Rule, 0, len(filters))
	for _, f := range filters {
		rules = append(rules, Rule{
			Trigger: Trigger{
				URLFilter:                f,
				URLFilterIsCaseSensitive: o.caseSensitive,
				IfDomain:                 o.ifDomain,
				UnlessDomain:             o.unlessDomain,
				ResourceType:             types,
				LoadType:                 o.loadType,
			},
			Action: action,
			kind:   kind,
		})
	}
	return rules, ""
}

func parseOptionList(opts string) (parseOptions, string) {
	var o parseOptions
	for raw := range strings.SplitSeq(opts, ",") {
		opt := strings.TrimSpace(raw)
		if opt == "" {
			continue
		}
		switch {
		case opt == "third-party" || opt == "3p":
			o.loadType = []string{"third-party"}
		case opt == "~third-party" || opt == "~3p" || opt == "first-party" || opt == "1p":
			o.loadType = []string{"first-party"}
		case opt == "match-case":
			o.caseSensitive = true
		case opt == "important":
			o.important = true
		case opt == "badfilter":
			// Handled in the badfilter pass.
		case opt == "all":
			o.allTypes = true
		case strings.HasPrefix(opt, "domain=") || strings.HasPrefix(opt, "from="):
			value := opt[strings.Index(opt, "=")+1:]
			ifDomain, unlessDomain, reason := parseDomains(value, "|", false)
			if reason != "" {
				return o, reason
			}
			if len(ifDomain) > 0 {
				if len(o.ifDomain) > 0 {
					return o, ReasonMixedDomains
				}
				o.ifDomain = ifDomain
			}
			if len(unlessDomain) > 0 {
				if len(o.unlessDomain) > 0 {
					return o, ReasonMixedDomains
				}
				o.unlessDomain = unlessDomain
			}
		case opt == "document" || opt == "doc":
			o.document = true
			if !contains(o.types, "document") {
				o.types = append(o.types, "document")
			}
		default:
			if strings.HasPrefix(opt, "~") {
				return o, ReasonUnsupportedOpt
			}
			if opt == "xhr" || opt == "xmlhttprequest" {
				for _, t := range []string{"raw", "fetch"} {
					if !contains(o.types, t) {
						o.types = append(o.types, t)
					}
				}
				continue
			}
			if t, ok := resourceType(opt); ok {
				if !contains(o.types, t) {
					o.types = append(o.types, t)
				}
				continue
			}
			return o, ReasonUnsupportedOpt
		}
	}
	return o, ""
}

func resourceType(opt string) (string, bool) {
	switch opt {
	case "script":
		return "script", true
	case "image", "images":
		return "image", true
	case "stylesheet", "css":
		return "style-sheet", true
	case "xhr":
		return "raw", true
	case "xmlhttprequest":
		return "raw", true
	case "fetch":
		return "fetch", true
	case "media":
		return "media", true
	case "font":
		return "font", true
	case "ping", "beacon":
		return "ping", true
	case "websocket":
		return "websocket", true
	case "popup":
		return "popup", true
	case "other":
		return "other", true
	case "document", "doc":
		return "document", true
	case "subdocument", "object", "object-subrequest":
		return "", false
	}
	return "", false
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func parseDomains(raw, sep string, cosmetic bool) (ifDomain, unlessDomain []string, reason string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil, ""
	}
	for part := range strings.SplitSeq(raw, sep) {
		d := strings.ToLower(strings.TrimSpace(part))
		if d == "" {
			continue
		}
		neg := strings.HasPrefix(d, "~")
		if neg {
			d = strings.TrimPrefix(d, "~")
		}
		d = strings.TrimPrefix(d, "*")
		if d == "" || strings.ContainsAny(d, "*/|") {
			return nil, nil, ReasonInvalidDomain
		}
		if !isASCII(d) {
			return nil, nil, ReasonNonASCII
		}
		if neg {
			unlessDomain = append(unlessDomain, "*"+d)
		} else {
			ifDomain = append(ifDomain, "*"+d)
		}
	}
	if len(ifDomain) > 0 && len(unlessDomain) > 0 {
		return nil, nil, ReasonMixedDomains
	}
	return ifDomain, unlessDomain, ""
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isHostPattern(pat string) bool {
	return strings.HasPrefix(pat, "||") && hostDomain(pat) != ""
}

func hostDomain(pat string) string {
	if !strings.HasPrefix(pat, "||") {
		return ""
	}
	rest := pat[2:]
	if i := strings.IndexAny(rest, "^/*?|"); i >= 0 {
		if rest[i] != '^' && rest[i] != '/' {
			return ""
		}
		rest = rest[:i]
	}
	if rest == "" || !isASCII(rest) {
		return ""
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return ""
		}
	}
	return rest
}

func patternToFilters(pat string) ([]string, string) {
	if pat == "" {
		return []string{".*"}, ""
	}
	if !isASCII(pat) {
		return nil, ReasonNonASCII
	}
	if strings.HasPrefix(pat, "/") && strings.HasSuffix(pat, "/") && len(pat) > 2 {
		re := pat[1 : len(pat)-1]
		if err := validWebKitRegex(re); err != nil {
			return nil, ReasonInvalidRegex
		}
		if _, err := syntax.Parse(re, syntax.Perl); err != nil {
			return nil, ReasonInvalidRegex
		}
		return []string{re}, ""
	}
	if strings.HasPrefix(pat, "||") {
		rest := pat[2:]
		domainEnd := strings.IndexAny(rest, "^/*?|")
		if domainEnd < 0 {
			domainEnd = len(rest)
		}
		domain := rest[:domainEnd]
		if domain == "" || !isHostDomain(domain) {
			return nil, ReasonInvalidPattern
		}
		tail := rest[domainEnd:]
		if tail == "" || tail == "^" {
			return []string{domainPrefix + escapeDomain(domain) + "[:/]"}, ""
		}
		converted, err := convertPattern(tail)
		if err != nil {
			return nil, err.Error()
		}
		base := domainPrefix + escapeDomain(domain) + converted
		filters := []string{base}
		if endsWithSeparatorCaret(tail) {
			filters = append(filters, strings.TrimSuffix(base, separator)+"$")
		}
		for _, re := range filters {
			if err := validWebKitRegex(re); err != nil {
				return nil, ReasonInvalidRegex
			}
			if _, err := syntax.Parse(re, syntax.Perl); err != nil {
				return nil, ReasonInvalidRegex
			}
		}
		return filters, ""
	}
	re, err := convertPattern(pat)
	if err != nil {
		return nil, err.Error()
	}
	filters := []string{re}
	if endsWithSeparatorCaret(pat) {
		filters = append(filters, strings.TrimSuffix(re, separator)+"$")
	}
	for _, f := range filters {
		if err := validWebKitRegex(f); err != nil {
			return nil, ReasonInvalidRegex
		}
		if _, err := syntax.Parse(f, syntax.Perl); err != nil {
			return nil, ReasonInvalidRegex
		}
	}
	return filters, ""
}

func endsWithSeparatorCaret(pat string) bool {
	return strings.HasSuffix(pat, "^") && !strings.HasSuffix(pat, `\^`)
}

var defaultResourceTypesList = []string{"image", "style-sheet", "script", "font", "raw", "svg-document", "media", "ping", "fetch", "websocket", "other"}
var allResourceTypesList = []string{"document", "image", "style-sheet", "script", "font", "raw", "svg-document", "media", "popup", "ping", "fetch", "websocket", "other"}

func defaultResourceTypes() []string {
	return defaultResourceTypesList[:len(defaultResourceTypesList):len(defaultResourceTypesList)]
}

func allResourceTypes() []string {
	return allResourceTypesList[:len(allResourceTypesList):len(allResourceTypesList)]
}

func isHostDomain(d string) bool {
	if d == "" {
		return false
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func escapeDomain(d string) string {
	var b strings.Builder
	b.Grow(len(d) * 2)
	for i := 0; i < len(d); i++ {
		if d[i] == '.' {
			b.WriteByte('\\')
		}
		b.WriteByte(d[i])
	}
	return b.String()
}

func convertPattern(pat string) (string, error) {
	var b strings.Builder
	b.Grow(len(pat) * 2)
	if strings.HasPrefix(pat, "|") {
		b.WriteString("^")
		pat = pat[1:]
	}
	endAnchored := false
	if strings.HasSuffix(pat, "|") && !strings.HasSuffix(pat, `\|`) {
		endAnchored = true
		pat = pat[:len(pat)-1]
	}
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch c {
		case '*':
			b.WriteString(".*")
		case '^':
			b.WriteString(separator)
		case '\\':
			if i+1 >= len(pat) {
				return "", errors.New(ReasonInvalidPattern)
			}
			i++
			b.WriteString(regexp.QuoteMeta(string(pat[i])))
		default:
			if strings.ContainsRune(`.+?()[]{}|$`, rune(c)) {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		}
	}
	if endAnchored {
		b.WriteString("$")
	}
	return b.String(), nil
}

// validWebKitRegex mirrors MyGo's WebKit content blocker regex check.
func validWebKitRegex(source string) error {
	class := false
	for i := 0; i < len(source); i++ {
		c := source[i]
		switch {
		case c >= 0x80:
			return errors.New("not ASCII")
		case c == '\\':
			i++
			if i < len(source) {
				if source[i] >= 0x80 {
					return errors.New("not ASCII")
				}
				if strings.IndexByte("dDwWsSbBxX", source[i]) >= 0 {
					return fmt.Errorf(`\%c`, source[i])
				}
			}
		case class:
			class = c != ']'
		case c == '[':
			class = true
			if strings.HasPrefix(source[i+1:], "^") {
				i++
			}
		case c == '|', c == '{':
			return fmt.Errorf("%q", c)
		case c == '^' && i > 0:
			return errors.New(`"^" but at the start`)
		case c == '?' && i > 0 && (source[i-1] == '*' || source[i-1] == '+' || source[i-1] == '?'):
			return errors.New("lazy quantifier")
		case c == '(' && i+1 < len(source) && source[i+1] == '?':
			return errors.New("unsupported group")
		case c == '$' && i < len(source)-1:
			return errors.New(`"$" but at the end`)
		}
	}
	return nil
}
