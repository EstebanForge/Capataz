package adblock

import (
	"encoding/json"
	"strings"
	"testing"
)

func convertOne(t *testing.T, line string) Rule {
	t.Helper()
	c, err := Convert(line)
	if err != nil {
		t.Fatalf("Convert(%q): %v", line, err)
	}
	if len(c.Rules) != 1 {
		t.Fatalf("Convert(%q): got %d rules, want 1 (stats=%+v)", line, len(c.Rules), c.Stats)
	}
	return c.Rules[0]
}

func TestHostAnchoredBlockUsesDomainPrefixShape(t *testing.T) {
	r := convertOne(t, "||ads.example.com^")
	if r.Action.Type != "block" {
		t.Fatalf("action = %q, want block", r.Action.Type)
	}
	want := `^[^:]+://+([^:/]+\.)?ads\.example\.com[:/]`
	if r.Trigger.URLFilter != want {
		t.Fatalf("url-filter = %q, want %q", r.Trigger.URLFilter, want)
	}
}

func TestOptions(t *testing.T) {
	r := convertOne(t, "||tracker.example^$third-party,script,match-case")
	if len(r.Trigger.LoadType) != 1 || r.Trigger.LoadType[0] != "third-party" {
		t.Fatalf("load-type = %v, want [third-party]", r.Trigger.LoadType)
	}
	if len(r.Trigger.ResourceType) != 1 || r.Trigger.ResourceType[0] != "script" {
		t.Fatalf("resource-type = %v, want [script]", r.Trigger.ResourceType)
	}
	if !r.Trigger.URLFilterIsCaseSensitive {
		t.Fatalf("case sensitive = false, want true")
	}
}

func TestDomainOptionAllPositiveAndAllNegative(t *testing.T) {
	r := convertOne(t, "||cdn.example^$domain=news.example|*other.example")
	if len(r.Trigger.IfDomain) != 2 || r.Trigger.IfDomain[0] != "*news.example" || r.Trigger.IfDomain[1] != "*other.example" {
		t.Fatalf("if-domain = %v", r.Trigger.IfDomain)
	}
	r = convertOne(t, "||cdn.example^$domain=~news.example|~other.example")
	if len(r.Trigger.UnlessDomain) != 2 || r.Trigger.UnlessDomain[0] != "*news.example" {
		t.Fatalf("unless-domain = %v", r.Trigger.UnlessDomain)
	}
}

func TestMixedDomainOptionDropped(t *testing.T) {
	c, err := Convert("||cdn.example^$domain=news.example|~other.example")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 0 || c.Stats.Dropped != 1 {
		t.Fatalf("rules=%d dropped=%d, want 0/1", len(c.Rules), c.Stats.Dropped)
	}
	if c.Stats.Reasons[ReasonMixedDomains] != 1 {
		t.Fatalf("reasons = %v", c.Stats.Reasons)
	}
}

func TestExceptionBecomesIgnorePrevious(t *testing.T) {
	r := convertOne(t, "@@||safe.example^")
	if r.Action.Type != "ignore-previous-rules" {
		t.Fatalf("action = %q, want ignore-previous-rules", r.Action.Type)
	}
}

func TestDocumentExceptionWhitelistsSite(t *testing.T) {
	r := convertOne(t, "@@||news.example^$document")
	if r.Action.Type != "ignore-previous-rules" {
		t.Fatalf("action = %q", r.Action.Type)
	}
	if r.Trigger.URLFilter != ".*" {
		t.Fatalf("url-filter = %q, want .*", r.Trigger.URLFilter)
	}
	if len(r.Trigger.IfDomain) != 1 || r.Trigger.IfDomain[0] != "*news.example" {
		t.Fatalf("if-domain = %v", r.Trigger.IfDomain)
	}
}

func TestOrderingBlocksThenExceptionsThenImportant(t *testing.T) {
	c, err := Convert(strings.Join([]string{
		"||ads.example^$important",
		"@@||safe.example^",
		"||ads.example^",
	}, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 3 {
		t.Fatalf("rules = %d, want 3", len(c.Rules))
	}
	if c.Rules[0].Action.Type != "block" || c.Rules[0].Trigger.URLFilter != `^[^:]+://+([^:/]+\.)?ads\.example[:/]` {
		t.Fatalf("rule 0 = %+v, want block", c.Rules[0])
	}
	if c.Rules[1].Action.Type != "ignore-previous-rules" {
		t.Fatalf("rule 1 = %q, want ignore-previous-rules", c.Rules[1].Action.Type)
	}
	if c.Rules[2].Action.Type != "block" {
		t.Fatalf("rule 2 = %q, want block", c.Rules[2].Action.Type)
	}
}

func TestCosmeticRules(t *testing.T) {
	c, err := Convert("##.ad-banner\nnews.example##.sponsored\n##+js(set-constant, foo, true)\nnews.example#@#.sponsored")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 2 {
		t.Fatalf("rules = %d, want 2 (stats=%+v)", len(c.Rules), c.Stats)
	}
	if c.Rules[0].Action.Type != "css-display-none" || c.Rules[0].Action.Selector != ".ad-banner" {
		t.Fatalf("rule 0 = %+v", c.Rules[0])
	}
	if c.Rules[1].Action.Selector != ".sponsored" || len(c.Rules[1].Trigger.IfDomain) != 1 || c.Rules[1].Trigger.IfDomain[0] != "*news.example" {
		t.Fatalf("rule 1 = %+v", c.Rules[1])
	}
	if c.Stats.Dropped != 2 {
		t.Fatalf("dropped = %d, want 2", c.Stats.Dropped)
	}
}

func TestUnsupportedOptionsAndRegexDropped(t *testing.T) {
	c, err := Convert(strings.Join([]string{
		"||ads.example^$redirect=noop.js",
		"||ads.example^$csp=script-src 'none'",
		"||ads.example^$removeparam=utm_source",
		"/ads\\d+/",
		"##div:has-text(ad)",
		"||ok.example^",
	}, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 1 || c.Rules[0].Trigger.URLFilter == "" {
		t.Fatalf("rules = %+v, want only the supported rule", c.Rules)
	}
	if c.Stats.Dropped != 5 {
		t.Fatalf("dropped = %d, want 5 (stats=%+v)", c.Stats.Dropped, c.Stats)
	}
}

func TestBadfilterDropsTarget(t *testing.T) {
	c, err := Convert("||ads.example^\n||ads.example^$badfilter\n||other.example^")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 1 {
		t.Fatalf("rules = %d, want 1", len(c.Rules))
	}
	if !strings.Contains(c.Rules[0].Trigger.URLFilter, `other\.example`) {
		t.Fatalf("kept %q, want other.example", c.Rules[0].Trigger.URLFilter)
	}
}

func TestPlainWildcardAndAnchors(t *testing.T) {
	r := convertOne(t, "|https://ads.example/*.js|")
	if !strings.HasPrefix(r.Trigger.URLFilter, "^https://ads\\.example/.*\\.js$") {
		t.Fatalf("url-filter = %q", r.Trigger.URLFilter)
	}
}

func TestSeparatorCaret(t *testing.T) {
	c, err := Convert("/ads^")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 2 {
		t.Fatalf("rules = %d, want 2", len(c.Rules))
	}
	if !strings.Contains(c.Rules[0].Trigger.URLFilter, "ads") || !strings.Contains(c.Rules[0].Trigger.URLFilter, "[^a-zA-Z0-9_.%-]") {
		t.Fatalf("url-filter = %q", c.Rules[0].Trigger.URLFilter)
	}
	if !strings.HasSuffix(c.Rules[1].Trigger.URLFilter, "ads$") {
		t.Fatalf("end-of-url url-filter = %q", c.Rules[1].Trigger.URLFilter)
	}
	for _, r := range c.Rules {
		if err := validWebKitRegex(r.Trigger.URLFilter); err != nil {
			t.Fatalf("converted regex rejected by WebKit validator: %v", err)
		}
	}
}

func TestDefaultResourceTypesExcludeDocumentAndPopup(t *testing.T) {
	r := convertOne(t, "||ads.example^")
	for _, typ := range r.Trigger.ResourceType {
		if typ == "document" || typ == "popup" {
			t.Fatalf("default resource-type includes %q: %v", typ, r.Trigger.ResourceType)
		}
	}
	if len(r.Trigger.ResourceType) == 0 {
		t.Fatalf("default resource-type is empty")
	}
	r = convertOne(t, "||ads.example^$document")
	if len(r.Trigger.ResourceType) != 1 || r.Trigger.ResourceType[0] != "document" {
		t.Fatalf("$document resource-type = %v", r.Trigger.ResourceType)
	}
}

func TestXHRMapsToRawAndFetch(t *testing.T) {
	r := convertOne(t, "||ads.example^$xmlhttprequest")
	if len(r.Trigger.ResourceType) != 2 || r.Trigger.ResourceType[0] != "raw" || r.Trigger.ResourceType[1] != "fetch" {
		t.Fatalf("resource-type = %v, want [raw fetch]", r.Trigger.ResourceType)
	}
}

func TestSelectorInjectionRejected(t *testing.T) {
	c, err := Convert("##a{background:url(//evil.example/x)}")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Rules) != 0 || c.Stats.Dropped != 1 {
		t.Fatalf("rules=%d dropped=%d, want 0/1", len(c.Rules), c.Stats.Dropped)
	}
}

func TestChunksRespectMaxWithImportant(t *testing.T) {
	var lines []string
	for i := 0; i < 6; i++ {
		lines = append(lines, "||ad"+strings.Repeat("x", i+1)+".example^")
		lines = append(lines, "||imp"+strings.Repeat("y", i+1)+".example^$important")
	}
	lines = append(lines, "@@||safe.example^")
	c, err := Convert(strings.Join(lines, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := c.Chunks(4)
	if err != nil {
		t.Fatal(err)
	}
	for i, raw := range chunks {
		var rules []Rule
		if err := json.Unmarshal(raw, &rules); err != nil {
			t.Fatal(err)
		}
		if len(rules) > 4 {
			t.Fatalf("chunk %d has %d rules, max 4", i, len(rules))
		}
	}
}

func TestChunksDuplicateExceptions(t *testing.T) {
	var lines []string
	for i := 0; i < 6; i++ {
		lines = append(lines, "||ad"+strings.Repeat("x", i+1)+".example^")
	}
	lines = append(lines, "@@||safe.example^")
	c, err := Convert(strings.Join(lines, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := c.Chunks(3)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d, want 3", len(chunks))
	}
	for i, raw := range chunks {
		var rules []Rule
		if err := json.Unmarshal(raw, &rules); err != nil {
			t.Fatalf("chunk %d: %v", i, err)
		}
		if len(rules) > 3 {
			t.Fatalf("chunk %d has %d rules, max 3", i, len(rules))
		}
		found := false
		for _, r := range rules {
			if r.Action.Type == "ignore-previous-rules" {
				found = true
			}
		}
		if !found {
			t.Fatalf("chunk %d lacks the exception", i)
		}
	}
}

func TestValidWebKitRegex(t *testing.T) {
	ok := []string{`^https?://example\.com/`, `.*ads[^a-z0-9_.%-].*`, `^[^:]+://+([^:/]+\.)?ads\.example[:/]`}
	for _, s := range ok {
		if err := validWebKitRegex(s); err != nil {
			t.Errorf("validWebKitRegex(%q) = %v, want nil", s, err)
		}
	}
	bad := []string{`a|b`, `a{2}`, `\d+`, `a^b`, `café`, `.*?`, `(?:ab)`, `a$b`, `\x41`}
	for _, s := range bad {
		if err := validWebKitRegex(s); err == nil {
			t.Errorf("validWebKitRegex(%q) = nil, want error", s)
		}
	}
}

func BenchmarkConvert(b *testing.B) {
	sample := strings.Repeat(strings.Join([]string{
		"! comment line",
		"||ads.example.com^$third-party,script",
		"||tracker.example.net/pixel.gif^$image",
		"@@||safe.example.com^$document",
		"example.com##.ad-banner",
		"||metrics.example.org/v1/*$xhr,domain=app.example.com|docs.example.com",
	}, "\n")+"\n", 500)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Convert(sample); err != nil {
			b.Fatal(err)
		}
	}
}
