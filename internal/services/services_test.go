package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDefaultServices(t *testing.T) {
	list := Default()
	if len(list) != 6 {
		t.Fatalf("got %d services, want the 6 built-in defaults", len(list))
	}
	want := []struct{ id, name, url string }{
		{"gmail", "Gmail", "https://mail.google.com/"},
		{"whatsapp", "WhatsApp", "https://web.whatsapp.com/"},
		{"gmail-2", "Gmail 2", "https://mail.google.com/"},
		{"slack", "Slack", "https://app.slack.com/client"},
		{"asana-harvest", "Asana", "https://app.asana.com/"},
		{"harvest", "Harvest", "https://{{workspace}}.harvestapp.com/"},
	}
	seenID := make(map[string]bool, len(list))
	for i, svc := range list {
		if svc.ID != want[i].id || svc.Name != want[i].name || svc.URL != want[i].url {
			t.Fatalf("service %d = %+v, want id %q name %q url %q", i, svc, want[i].id, want[i].name, want[i].url)
		}
		if seenID[svc.ID] {
			t.Fatalf("duplicate service id: %q", svc.ID)
		}
		seenID[svc.ID] = true
		if svc.SessionName() == "" {
			t.Fatalf("empty session name for %q", svc.ID)
		}
		if got := svc.EffectiveUserAgent(""); got != DefaultUserAgent() {
			t.Fatalf("%s user agent = %q, want %q", svc.ID, got, DefaultUserAgent())
		}
	}
}

func TestCatalog(t *testing.T) {
	catalog := Catalog()
	if len(catalog) != 24 {
		t.Fatalf("got %d presets, want 24", len(catalog))
	}
	wantIDs := []string{
		"whatsapp", "telegram", "slack", "discord", "gmail", "outlook",
		"microsoft-teams", "notion", "todoist", "trello", "harvest",
		"asana-harvest", "jira", "github", "google-calendar", "google-drive",
		"google-chat", "gemini", "bitbucket", "antigravity", "figma", "penpot", "gitlab", "miro",
	}
	seen := make(map[string]bool, len(catalog))
	for i, svc := range catalog {
		if svc.ID != wantIDs[i] {
			t.Fatalf("preset %d id = %q, want %q", i, svc.ID, wantIDs[i])
		}
		if svc.Name == "" || svc.URL == "" {
			t.Fatalf("preset %s has empty required field: %+v", svc.ID, svc)
		}
		if !strings.HasPrefix(svc.URL, "https://") {
			t.Fatalf("preset %s url %q is not HTTPS", svc.ID, svc.URL)
		}
		if seen[svc.ID] {
			t.Fatalf("duplicate preset id: %q", svc.ID)
		}
		seen[svc.ID] = true
	}
}

func TestMissingOptions(t *testing.T) {
	spec := Spec{URL: "https://{{site}}.atlassian.net/"}
	if got := spec.MissingOptions(); len(got) != 1 || got[0] != "site" {
		t.Fatalf("MissingOptions() = %v, want [site]", got)
	}
	spec.Options = map[string]string{"site": "acme"}
	if got := spec.MissingOptions(); len(got) != 0 {
		t.Fatalf("MissingOptions() = %v, want none", got)
	}
}

func TestPlaceholders(t *testing.T) {
	if got := Placeholders("https://{{workspace}}.harvestapp.com/"); len(got) != 1 || got[0] != "workspace" {
		t.Fatalf("Placeholders() = %v, want [workspace]", got)
	}
	if got := Placeholders("https://{{site}}.atlassian.net/"); len(got) != 1 || got[0] != "site" {
		t.Fatalf("Placeholders() = %v, want [site]", got)
	}
	if got := Placeholders("https://{{region}}.example.com/{{page}}"); len(got) != 2 || got[0] != "region" || got[1] != "page" {
		t.Fatalf("Placeholders() = %v, want [region page]", got)
	}
	if got := Placeholders("https://{{site}}.example.com/{{site}}/home"); len(got) != 1 || got[0] != "site" {
		t.Fatalf("repeated placeholder = %v, want [site] once", got)
	}
	got := Placeholders("https://mail.google.com/")
	if got == nil || len(got) != 0 {
		t.Fatalf("Placeholders() = %v, want empty non-nil", got)
	}
	spec := Spec{URL: "https://{{site}}.atlassian.net/"}
	if got := spec.Placeholders(); len(got) != 1 || got[0] != "site" {
		t.Fatalf("Spec.Placeholders() = %v, want [site]", got)
	}
}

func TestResolvedURL(t *testing.T) {
	spec := Spec{URL: "https://{{workspace}}.harvestapp.com/", Options: map[string]string{"workspace": "acme"}}
	if got := spec.ResolvedURL(); got != "https://acme.harvestapp.com/" {
		t.Fatalf("ResolvedURL() = %q", got)
	}
	missing := Spec{URL: "https://{{workspace}}.harvestapp.com/"}
	if got := missing.ResolvedURL(); got != "" {
		t.Fatalf("ResolvedURL() without workspace = %q, want empty", got)
	}
}

func TestLoadFrom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	data := `{"services":[{"id":"harvest","name":"Harvest Time","options":{"workspace":"acme"}},{"id":"slack","url":"https://acme.slack.com/"}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	byID := make(map[string]Spec, len(specs))
	for _, svc := range specs {
		byID[svc.ID] = svc
	}
	if got := byID["harvest"]; got.Name != "Harvest Time" || got.ResolvedURL() != "https://acme.harvestapp.com/" {
		t.Fatalf("harvest override = %+v, url %q", got, got.ResolvedURL())
	}
	if got := byID["slack"].ResolvedURL(); got != "https://acme.slack.com/" {
		t.Fatalf("slack url = %q", got)
	}
}

func TestLoadFromMissingFile(t *testing.T) {
	specs, err := LoadFrom(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != len(Default()) {
		t.Fatalf("got %d services, want %d", len(specs), len(Default()))
	}
	if len(specs) != 6 || specs[0].ID != "gmail" || specs[1].ID != "whatsapp" {
		t.Fatalf("got %+v, want the 6 built-in defaults", specs)
	}
}

func TestLoadFromDoesNotReAddMissingBuiltins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	if err := os.WriteFile(path, []byte(`{"services":[{"id":"gmail"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 1 || specs[0].ID != "gmail" {
		t.Fatalf("got %+v, want only gmail", specs)
	}
	if specs[0].Name != "Gmail" || specs[0].URL != "https://mail.google.com/" {
		t.Fatalf("gmail = %+v, want name and url inherited from Catalog", specs[0])
	}
}

func TestLoadFromInheritsCatalogURLTemplate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	if err := os.WriteFile(path, []byte(`{"services":[{"id":"harvest","options":{"workspace":"acme"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 1 || specs[0].ID != "harvest" {
		t.Fatalf("got %+v, want only harvest", specs)
	}
	if got := specs[0].ResolvedURL(); got != "https://acme.harvestapp.com/" {
		t.Fatalf("harvest url = %q, want https://acme.harvestapp.com/", got)
	}
}

func TestLoadFromURLOverrideKeepsCatalogName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	if err := os.WriteFile(path, []byte(`{"services":[{"id":"slack","url":"https://acme.slack.com/"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 1 || specs[0].ID != "slack" {
		t.Fatalf("got %+v, want only slack", specs)
	}
	if specs[0].Name != "Slack" {
		t.Fatalf("slack name = %q, want Slack inherited from Catalog", specs[0].Name)
	}
	if specs[0].URL != "https://acme.slack.com/" {
		t.Fatalf("slack url = %q, want the override", specs[0].URL)
	}
}

func TestLoadFromUnknownService(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	if err := os.WriteFile(path, []byte(`{"services":[{"id":"nope"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(path); err == nil {
		t.Fatal("LoadFrom() error = nil, want unknown service error")
	}
}

func TestParseUnreadCount(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  int
	}{
		{name: "empty", title: "", want: 0},
		{name: "no badge", title: "Inbox - user@example.com - Gmail", want: 0},
		{name: "prefix parens", title: "(3) WhatsApp", want: 3},
		{name: "prefix parens spaced", title: "(12) Slack | Workspace", want: 12},
		{name: "prefix with plus", title: "(99+) WhatsApp", want: 99},
		{name: "gmail inbox count", title: "Inbox (7) - user@example.com - Gmail", want: 7},
		{name: "asana count", title: "● My Tasks (4) - Asana", want: 4},
		{name: "bracket count", title: "[5] Slack", want: 5},
		{name: "zero count", title: "(0) Inbox", want: 0},
		{name: "non numeric parens", title: "Docs (Beta) - Asana", want: 0},
		{name: "year in parens", title: "Roadmap (2026) - Asana", want: 0},
		{name: "leading bullet and dot", title: "• (2) Slack", want: 2},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseUnreadCount(tc.title)
			if got != tc.want {
				t.Errorf("ParseUnreadCount(%q) = %d, want %d", tc.title, got, tc.want)
			}
		})
	}
}

func TestParseVmRSSKB(t *testing.T) {
	tests := []struct {
		name   string
		status string
		want   int64
		wantOK bool
	}{
		{
			name:   "valid proc status",
			status: "Name:\tWebKitWebProces\nState:\tS (sleeping)\nVmRSS:\t  123456 kB\nThreads:\t12\n",
			want:   123456,
			wantOK: true,
		},
		{
			name:   "missing field",
			status: "Name:\tfoo\nVmSize:\t999999 kB\n",
			want:   0,
			wantOK: false,
		},
		{
			name:   "malformed value",
			status: "VmRSS:\tnotanumber kB\n",
			want:   0,
			wantOK: false,
		},
		{
			name:   "empty",
			status: "",
			want:   0,
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseVmRSSKB(tc.status)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("parseVmRSSKB() = (%d, %v), want (%d, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestSumUniqueRSSKB(t *testing.T) {
	read := func(pid int) (int64, bool) {
		switch pid {
		case 10:
			return 50000, true
		case 20:
			return 120000, true
		case 30:
			return 0, false
		default:
			return 0, false
		}
	}

	got := sumUniqueRSSKB([]int{0, -1, 10, 20, 10, 30, 20}, read)
	if got != 170000 {
		t.Fatalf("sumUniqueRSSKB() = %d, want 170000", got)
	}
}

func TestFormatMB(t *testing.T) {
	tests := []struct {
		kb   int64
		want string
	}{
		{kb: 0, want: "0 MB"},
		{kb: 512, want: "1 MB"},
		{kb: 1024 * 64, want: "64 MB"},
		{kb: 1024 * 1234, want: "1234 MB"},
	}

	for _, tc := range tests {
		if got := FormatMB(tc.kb); got != tc.want {
			t.Errorf("FormatMB(%d) = %q, want %q", tc.kb, got, tc.want)
		}
	}
}

func TestShortURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		max  int
		want string
	}{
		{name: "empty", raw: "", max: 40, want: ""},
		{name: "short kept", raw: "https://app.asana.com/", max: 40, want: "https://app.asana.com/"},
		{
			name: "long oauth stripped query and trimmed",
			raw:  "https://accounts.google.com/v3/signin/identifier?continue=https://mail.google.com/mail/u/0/&dsh=S-1234567890",
			max:  48,
			want: "accounts.google.com/v3/signin/identifier",
		},
		{
			name: "long path truncated",
			raw:  "https://example.com/a/very/long/path/that/exceeds/the/display/limit",
			max:  30,
			want: "example.com/a/very/long/pat...",
		},
		{name: "invalid url falls back", raw: "not a url", max: 5, want: "no..."},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShortURL(tc.raw, tc.max); got != tc.want {
				t.Errorf("ShortURL(%q, %d) = %q, want %q", tc.raw, tc.max, got, tc.want)
			}
		})
	}
}

func TestLoadAppConfigDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := LoadAppConfig()
	if err != nil {
		t.Fatalf("LoadAppConfig() error: %v", err)
	}
	if cfg.EffectiveUserAgent() != DefaultUserAgent() {
		t.Fatalf("defaults = %+v", cfg)
	}
	if DefaultUserAgentForOS("darwin") != SafariMacUserAgent {
		t.Fatalf("darwin UA = %q, want SafariMacUserAgent", DefaultUserAgentForOS("darwin"))
	}
	if DefaultUserAgentForOS("linux") != SafariMacUserAgent {
		t.Fatalf("linux UA = %q, want SafariMacUserAgent", DefaultUserAgentForOS("linux"))
	}
	if DefaultUserAgentForOS("windows") != "" {
		t.Fatalf("windows UA = %q, want empty native WebView2 default", DefaultUserAgentForOS("windows"))
	}
}

func TestLoadAppConfigOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "Capataz", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `{"user_agent":"Custom/1.0"}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadAppConfig()
	if err != nil {
		t.Fatalf("LoadAppConfig() error: %v", err)
	}
	if cfg.EffectiveUserAgent() != "Custom/1.0" {
		t.Fatalf("overrides = %+v", cfg)
	}
	spec := Spec{}
	if got := spec.EffectiveUserAgent(cfg.EffectiveUserAgent()); got != "Custom/1.0" {
		t.Fatalf("service user agent = %q", got)
	}
	own := Spec{UserAgent: "Own/2.0"}
	if got := own.EffectiveUserAgent(cfg.EffectiveUserAgent()); got != "Own/2.0" {
		t.Fatalf("service override user agent = %q", got)
	}
}

func TestSpecInAppAllowed(t *testing.T) {
	spec := Spec{
		ID:         "gmail-2",
		URL:        "https://mail.google.com/",
		InAppHosts: []string{"accounts.google.com", "workspace.google.com"},
	}
	if !spec.InAppAllowed("https://accounts.google.com/AccountChooser") {
		t.Fatalf("expected accounts.google.com to stay in app")
	}
	if !spec.InAppAllowed("https://mail.google.com/mail/u/0/") {
		t.Fatalf("expected service host to stay in app")
	}
	if spec.InAppAllowed("http://accounts.google.com/signin") {
		t.Fatalf("expected http scheme to be rejected")
	}
	if spec.InAppAllowed("https://github.com/EstebanForge/Capataz") {
		t.Fatalf("expected external host to open in OS browser")
	}
}

func TestSpecInAppAllowedWildcard(t *testing.T) {
	spec := Spec{URL: "https://id.atlassian.com/login", InAppHosts: []string{"*.atlassian.net"}}
	if !spec.InAppAllowed("https://acme.atlassian.net/jira") {
		t.Fatalf("expected wildcard host to be allowed")
	}
	if spec.InAppAllowed("https://atlassian.net.evil.example/") {
		t.Fatalf("expected suffix trick host to be denied")
	}
}

func TestLoadFromLegacyGmail2(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	if err := os.WriteFile(path, []byte(`{"services":[{"id":"gmail-2","name":"Work Gmail","user_agent":"UA/1"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 1 || specs[0].ID != "gmail-2" || specs[0].Name != "Work Gmail" {
		t.Fatalf("got %+v, want legacy gmail-2", specs)
	}
	if specs[0].URL != "https://mail.google.com/" || specs[0].UserAgent != "UA/1" {
		t.Fatalf("gmail-2 = %+v, want inherited url and custom UA", specs[0])
	}
}

func TestLoadFromClearedFieldsStayCleared(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	if err := SaveTo(path, []Spec{{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"}}); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("got %d specs, want 1", len(specs))
	}
	if len(specs[0].InAppHosts) != 0 {
		t.Fatalf("in_app_hosts = %v, want cleared", specs[0].InAppHosts)
	}
}

func TestValidateOptions(t *testing.T) {
	good := Spec{URL: "https://{{workspace}}.harvestapp.com/", Options: map[string]string{"workspace": "acme-1"}}
	if err := good.ValidateOptions(); err != nil {
		t.Fatalf("valid option rejected: %v", err)
	}
	bad := Spec{URL: "https://{{workspace}}.harvestapp.com/", Options: map[string]string{"workspace": "evil.example/#"}}
	if err := bad.ValidateOptions(); err == nil {
		t.Fatal("expected invalid hostname label option to be rejected")
	}
}

func TestInAppAllowedHTTPOwnHost(t *testing.T) {
	spec := Spec{URL: "http://192.168.1.10:8065/"}
	if !spec.InAppAllowed("http://192.168.1.10:8065/channels/town-square") {
		t.Fatal("http own host should be allowed")
	}
	if spec.InAppAllowed("http://other.example/") {
		t.Fatal("external http should not be allowed")
	}
	if !spec.InAppAllowed("http://192.168.1.10:9999/") {
		t.Fatal("same hostname on another port should stay in app for navigation")
	}
	if spec.OriginAllowed("http://192.168.1.10:9999/") {
		t.Fatal("different port should not match strict permission origin")
	}
	if !spec.InAppAllowed("http://192.168.1.10:8065/") {
		t.Fatal("same origin should be allowed")
	}
	upgrade := Spec{URL: "http://app.example.com/"}
	if !upgrade.InAppAllowed("https://app.example.com/login") {
		t.Fatal("https upgrade of service host should be allowed for navigation")
	}
	if upgrade.OriginAllowed("https://app.example.com/") {
		t.Fatal("https upgrade must not match strict permission origin")
	}
	explicit := Spec{URL: "https://app.example.com:443/"}
	if !explicit.OriginAllowed("https://app.example.com/") {
		t.Fatal("explicit default port should normalize for origin checks")
	}
	inapp := Spec{URL: "https://mail.example.com/", InAppHosts: []string{"accounts.example.com"}}
	if !inapp.OriginAllowed("https://accounts.example.com/") {
		t.Fatal("in-app host on default port should be allowed")
	}
	if inapp.OriginAllowed("https://accounts.example.com:8443/") {
		t.Fatal("in-app host on non-default port must not be allowed")
	}
	if !explicit.InAppAllowed("https://app.example.com:8443/") {
		t.Fatal("same hostname on another port should stay in app for navigation")
	}
}

func TestSpecMethodsReflectMutations(t *testing.T) {
	spec := Spec{URL: "https://old.example/"}
	if !spec.InAppAllowed("https://old.example/") {
		t.Fatal("old origin should be allowed")
	}
	spec.URL = "https://new.example/"
	if spec.InAppAllowed("https://old.example/") {
		t.Fatal("old origin should not stay cached after mutation")
	}
	if !spec.InAppAllowed("https://new.example/") {
		t.Fatal("new origin should be allowed")
	}
}

func TestSpecIsAuthPopupURL(t *testing.T) {
	figma := Spec{AuthPopupPaths: []string{"sso"}}
	cases := []struct {
		name string
		spec Spec
		url  string
		want bool
	}{
		{"underscore split", figma, "https://www.figma.com/start_google_sso?origin=web", true},
		{"hyphen split", figma, "https://www.figma.com/start-google-sso", true},
		{"whole segment", figma, "https://www.figma.com/sso", true},
		{"case insensitive", figma, "https://www.figma.com/Start_Google_SSO", true},
		{"lesson is not sso", figma, "https://www.figma.com/file/x/Lesson-Plan", false},
		{"associations is not sso", figma, "https://www.figma.com/acme/associations", false},
		{"normal file", figma, "https://www.figma.com/file/abc123/Design", false},
		{"query only does not match", figma, "https://www.figma.com/?sso=1", false},
		{"http rejected", figma, "http://www.figma.com/start_google_sso", false},
		{"no configured paths", Spec{}, "https://www.figma.com/start_google_sso", false},
		{"deep auth segment ignored", Spec{AuthPopupPaths: []string{"auth"}}, "https://github.com/acme/app/tree/main/src/auth/x.go", false},
		{"second segment auth matches", Spec{AuthPopupPaths: []string{"auth"}}, "https://github.com/login/auth", true},
	}
	for _, tc := range cases {
		if got := tc.spec.IsAuthPopupURL(tc.url); got != tc.want {
			t.Errorf("%s: IsAuthPopupURL(%s) = %v, want %v", tc.name, tc.url, got, tc.want)
		}
	}
}

func TestNormalizeAndValidateAuthPopupPaths(t *testing.T) {
	got := NormalizeAuthPopupPaths([]string{" SSO ", "oauth", "sso", ""})
	if !slices.Equal(got, []string{"sso", "oauth"}) {
		t.Fatalf("NormalizeAuthPopupPaths = %v, want [sso oauth]", got)
	}
	if err := ValidateAuthPopupPaths([]string{"sso", "oauth"}); err != nil {
		t.Fatalf("valid paths rejected: %v", err)
	}
	for _, bad := range []string{"/auth/", "a/b", "sso?x", "a:b", "a b", "@x"} {
		if err := ValidateAuthPopupPaths([]string{bad}); err == nil {
			t.Errorf("ValidateAuthPopupPaths(%q) = nil, want error", bad)
		}
	}
}

func TestLoadFromBitbucketLegacyInAppHostsMigrate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	legacy := `{"services":[{"id":"bitbucket","name":"Bitbucket","url":"https://bitbucket.org/","user_agent":"","in_app_hosts":["id.atlassian.com","auth.atlassian.com"],"enabled":true,"mod_enabled":true}]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("got %d specs, want 1", len(specs))
	}
	if want := catalogSpec("bitbucket").InAppHosts; !slices.Equal(specs[0].InAppHosts, want) {
		t.Fatalf("in_app_hosts = %v, want migrated preset %v", specs[0].InAppHosts, want)
	}
}

func TestLoadFromKeepsCustomizedBitbucketHosts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	custom := `{"services":[{"id":"bitbucket","name":"Bitbucket","url":"https://bitbucket.org/","in_app_hosts":["id.atlassian.com","auth.atlassian.com","sso.example.com"]}]}`
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if want := []string{"id.atlassian.com", "auth.atlassian.com", "sso.example.com"}; !slices.Equal(specs[0].InAppHosts, want) {
		t.Fatalf("in_app_hosts = %v, want customized %v", specs[0].InAppHosts, want)
	}
}

func TestSaveToOmitsPresetDefaultsAndPinsOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	figma := catalogSpec("figma")
	if len(figma.AuthPopupPaths) == 0 {
		t.Fatal("figma preset should define auth popup paths")
	}
	if err := SaveTo(path, []Spec{figma}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Services []map[string]any `json:"services"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"in_app_hosts", "auth_popup_paths"} {
		if _, present := raw.Services[0][key]; present {
			t.Errorf("%s should be omitted when equal to the preset, file: %s", key, data)
		}
	}
	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(loaded[0].InAppHosts, figma.InAppHosts) || !slices.Equal(loaded[0].AuthPopupPaths, figma.AuthPopupPaths) {
		t.Fatalf("loaded preset fields = %v / %v, want inherited %v / %v", loaded[0].InAppHosts, loaded[0].AuthPopupPaths, figma.InAppHosts, figma.AuthPopupPaths)
	}

	custom := figma
	custom.InAppHosts = []string{"figma.com"}
	custom.AuthPopupPaths = nil
	if err := SaveTo(path, []Spec{custom}); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"figma.com"}; !slices.Equal(loaded[0].InAppHosts, want) {
		t.Fatalf("saved override hosts = %v, want %v", loaded[0].InAppHosts, want)
	}
	if len(loaded[0].AuthPopupPaths) != 0 {
		t.Fatalf("cleared auth_popup_paths = %v, want empty", loaded[0].AuthPopupPaths)
	}
}

func TestSecondInstanceInheritsPreset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "services.json")
	// A second Figma instance saved before auth_popup_paths existed, and a
	// second Bitbucket instance saved with the old two-host default.
	data := `{"services":[{"id":"figma-2","name":"Figma","url":"https://www.figma.com/","in_app_hosts":["figma.com","*.figma.com","accounts.google.com"]},{"id":"bitbucket-2","name":"Bitbucket","url":"https://bitbucket.org/","in_app_hosts":["id.atlassian.com","auth.atlassian.com"]}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("got %d specs, want 2", len(specs))
	}
	if specs[0].ID != "figma-2" {
		t.Fatalf("figma-2 id = %q", specs[0].ID)
	}
	if want := catalogSpec("figma").AuthPopupPaths; !slices.Equal(specs[0].AuthPopupPaths, want) {
		t.Errorf("figma-2 auth_popup_paths = %v, want inherited %v", specs[0].AuthPopupPaths, want)
	}
	if want := catalogSpec("bitbucket").InAppHosts; !slices.Equal(specs[1].InAppHosts, want) {
		t.Errorf("bitbucket-2 in_app_hosts = %v, want migrated %v", specs[1].InAppHosts, want)
	}

	// Saving the inherited second instance keeps preset-equal fields omitted.
	if err := SaveTo(path, specs); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "auth_popup_paths") {
		t.Errorf("figma-2 should not pin preset auth_popup_paths, file: %s", raw)
	}
}

func TestCatalogBitbucketAuthHosts(t *testing.T) {
	bb := catalogSpec("bitbucket")
	for _, url := range []string{
		"https://id.atlassian.com/login",
		"https://auth.atlassian.com/authorize",
		"https://acme.atlassian.net/jira",
		"https://api.bitbucket.org/2.0/repositories",
	} {
		if !bb.InAppAllowed(url) {
			t.Errorf("bitbucket InAppAllowed(%s) = false, want true", url)
		}
	}
	if bb.InAppAllowed("https://atlassian.net.evil.example/") {
		t.Error("bitbucket InAppAllowed allowed lookalike host")
	}
}
