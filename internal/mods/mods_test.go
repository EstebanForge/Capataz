package mods

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EstebanForge/Capataz/internal/netguard"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadFromDirValid(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "manifest.json"), `{
		"id": "asana-harvest",
		"name": "Asana Harvest",
		"version": "0.1.0",
		"preload": ["main.js"],
		"css": ["style.css"],
		"hosts": ["API.HarvestApp.com"],
		"popup_hosts": ["ID.GetHarvest.com"],
		"secrets": ["harvest_account_id", "harvest_token"],
		"inject_secrets": {
			"API.HarvestApp.com": {
				"headers": {
					"Harvest-Account-Id": "{{harvest_account_id}}",
					"Authorization": "Bearer {{harvest_token}}"
				}
			}
		}
	}`)
	writeFile(t, filepath.Join(dir, "main.js"), `capataz.storage.set("ready", "1");`)
	writeFile(t, filepath.Join(dir, "style.css"), `.timer { color: red; }`)

	r, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	if !r.HostAllowed("api.harvestapp.com") {
		t.Fatalf("expected api.harvestapp.com to be allowed")
	}
	if r.HostAllowed("evil.example") {
		t.Fatalf("expected evil.example to be denied")
	}
	if !r.SecretAllowed("harvest_token") || r.SecretAllowed("other") {
		t.Fatalf("unexpected secret allowlist behavior")
	}
	if !r.PopupAllowed("https://id.getharvest.com/oauth2/authorize") {
		t.Fatalf("expected https popup host to be allowed")
	}
	if r.PopupAllowed("http://id.getharvest.com/oauth2/authorize") {
		t.Fatalf("expected http popup host to be rejected")
	}
	if r.PopupAllowed("https://evil.example/login") {
		t.Fatalf("expected unlisted popup host to be rejected")
	}

	preload := r.BuildPreloadScript()
	if !strings.Contains(preload, "(function(capataz)") {
		t.Fatalf("preload missing closure wrapper")
	}
	if strings.Contains(preload, "window.capataz") {
		t.Fatalf("preload must not attach capataz to window")
	}
	if !strings.Contains(preload, `.timer { color: red; }`) {
		t.Fatalf("preload missing css injection")
	}
}

func TestModInAppHosts(t *testing.T) {
	dir := t.TempDir()
	modDir := filepath.Join(dir, "inapp")
	if err := os.MkdirAll(modDir, 0o700); err != nil {
		t.Fatalf("mkdir mod dir: %v", err)
	}
	manifest := `{
		"id": "inapp",
		"name": "InApp Test",
		"in_app_hosts": ["platform.example", "*.harvestapp.com"]
	}`
	if err := os.WriteFile(filepath.Join(modDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	r, err := LoadFromDir(modDir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	for _, u := range []string{
		"https://platform.example/platform/success",
		"https://id.harvestapp.com/oauth2/authorize",
	} {
		if !r.InAppAllowed(u) {
			t.Errorf("InAppAllowed(%q) = false, want true", u)
		}
	}
	if !r.InAppAllowed("https://wicket.harvestapp.com/platform/success") {
		t.Error("InAppAllowed(wildcard subdomain) = false, want true")
	}
	for _, u := range []string{
		"http://platform.example/",
		"https://evil.example/",
		"https://harvestapp.com.evil.example/",
	} {
		if r.InAppAllowed(u) {
			t.Errorf("InAppAllowed(%q) = true, want false", u)
		}
	}

	bad := filepath.Join(dir, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatalf("mkdir bad mod dir: %v", err)
	}
	badManifest := `{"id":"bad","name":"Bad","in_app_hosts":["https://platform.example/"]}`
	if err := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(badManifest), 0o600); err != nil {
		t.Fatalf("write bad manifest: %v", err)
	}
	if _, err := LoadFromDir(bad); err == nil {
		t.Fatal("LoadFromDir() accepted an in_app_hosts entry with a scheme")
	}
}

func TestLoadFromDirRejectsUnsafeManifest(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.js")
	writeFile(t, outside, "alert(1)")

	cases := []struct {
		name     string
		manifest string
		setup    func(t *testing.T, dir string)
	}{
		{
			name:     "bad id",
			manifest: `{"id":"../evil","name":"Bad"}`,
		},
		{
			name:     "wildcard host",
			manifest: `{"id":"ok","name":"Bad","hosts":["*.example.com"]}`,
		},
		{
			name:     "malformed wildcard popup host",
			manifest: `{"id":"ok","name":"Bad","popup_hosts":["*example.com"]}`,
		},
		{
			name:     "popup host with scheme",
			manifest: `{"id":"ok","name":"Bad","popup_hosts":["https://id.example.com"]}`,
		},
		{
			name:     "host with scheme",
			manifest: `{"id":"ok","name":"Bad","hosts":["https://api.example.com"]}`,
		},
		{
			name:     "inject host not allowlisted",
			manifest: `{"id":"ok","name":"Bad","hosts":["a.example"],"inject_secrets":{"b.example":{"headers":{"Authorization":"x"}}}}`,
		},
		{
			name:     "path traversal preload",
			manifest: `{"id":"ok","name":"Bad","preload":["../secret.js"]}`,
		},
		{
			name:     "absolute path css",
			manifest: `{"id":"ok","name":"Bad","css":["/etc/passwd"]}`,
		},
		{
			name:     "symlink escape",
			manifest: `{"id":"ok","name":"Bad","preload":["link.js"]}`,
			setup: func(t *testing.T, dir string) {
				if err := os.Symlink(outside, filepath.Join(dir, "link.js")); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "manifest.json"), tc.manifest)
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			if _, err := LoadFromDir(dir); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestStoreIsolationAndPerms(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	if err := store.Set("alpha", "k1", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("beta", "k1", "v2"); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := store.Get("alpha", "k1"); err != nil || !ok || got != "v1" {
		t.Fatalf("alpha get = (%q, %v, %v)", got, ok, err)
	}
	if got, ok, err := store.Get("beta", "k1"); err != nil || !ok || got != "v2" {
		t.Fatalf("beta get = (%q, %v, %v)", got, ok, err)
	}

	info, err := os.Stat(filepath.Join(dir, "alpha.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("store file mode = %o, want 0600", perm)
	}

	if err := store.Delete("alpha", "k1"); err != nil {
		t.Fatal(err)
	}
	keys, err := store.Keys("alpha")
	if err != nil || len(keys) != 0 {
		t.Fatalf("alpha keys after delete = %v, err=%v", keys, err)
	}
}

func TestDoHTTPHostAllowlistAndSecretInjection(t *testing.T) {
	var gotAuth, gotAccount string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect-out" {
			http.Redirect(w, r, "https://blocked.example/secret", http.StatusFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotAccount = r.Header.Get("Harvest-Account-Id")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Hostname()

	secrets := NewStore(t.TempDir())
	storage := NewStore(t.TempDir())
	if err := secrets.Set("asana-harvest", "harvest_token", "tok-123"); err != nil {
		t.Fatal(err)
	}
	if err := secrets.Set("asana-harvest", "harvest_account_id", "acct-99"); err != nil {
		t.Fatal(err)
	}

	r := &Mod{
		Manifest: Manifest{
			ID:      "asana-harvest",
			Hosts:   []string{host},
			Secrets: []string{"harvest_token", "harvest_account_id"},
			InjectSecrets: map[string]SecretInjection{
				host: {
					Headers: map[string]string{
						"Authorization":      "Bearer {{harvest_token}}",
						"Harvest-Account-Id": "{{harvest_account_id}}",
					},
				},
			},
		},
		allowed: map[string]struct{}{host: {}},
		secrets: map[string]struct{}{"harvest_token": {}, "harvest_account_id": {}},
	}

	bridge := NewBridge(secrets, storage, nil, nil)
	bridge.client = srv.Client()

	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{URL: "http://" + u.Host + "/ok"}); err == nil {
		t.Fatalf("expected http scheme to be rejected")
	}
	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{URL: "https://evil.example/ok"}); err == nil {
		t.Fatalf("expected disallowed host to be rejected")
	}
	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{URL: srv.URL + "/redirect-out"}); err == nil {
		t.Fatalf("expected redirect to disallowed host to be rejected")
	}

	resp, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{
		Method:  "GET",
		URL:     srv.URL + "/v2/time_entries",
		Headers: map[string]string{"Authorization": "Bearer spoofed"},
	})
	if err != nil {
		t.Fatalf("DoHTTP() error: %v", err)
	}
	if resp.Status != http.StatusOK || !strings.Contains(resp.Body, `"ok":true`) {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if gotAuth != "Bearer tok-123" || gotAccount != "acct-99" {
		t.Fatalf("injected headers = auth:%q acct:%q", gotAuth, gotAccount)
	}
}

func TestLoadFromDirCapabilitiesAndHTTPRules(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "manifest.json"), `{
		"id": "rules",
		"name": "Rules",
		"capabilities": ["http", "storage"],
		"hosts": ["api.example.com"],
		"host_methods": {"api.example.com": ["GET", "POST"]},
		"host_paths": {"api.example.com": ["/v2/"]}
	}`)
	r, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	if !r.HasCapability(CapabilityHTTP) || !r.HasCapability(CapabilityStorage) {
		t.Fatalf("declared capabilities missing")
	}
	if r.HasCapability(CapabilitySecrets) || r.HasCapability(CapabilityNotify) || r.HasCapability(CapabilityBadge) {
		t.Fatalf("undeclared capabilities must be denied")
	}
	if !r.MethodAllowed("api.example.com", "GET") || !r.MethodAllowed("api.example.com", "POST") {
		t.Fatalf("declared methods must be allowed")
	}
	if r.MethodAllowed("api.example.com", "DELETE") {
		t.Fatalf("undeclared method must be denied")
	}
	if !r.PathAllowed("api.example.com", "/v2/time_entries") || r.PathAllowed("api.example.com", "/v1/time_entries") {
		t.Fatalf("path prefixes not enforced")
	}
}

func TestLoadFromDirRejectsBadCapabilityAndHTTPRules(t *testing.T) {
	cases := map[string]string{
		"unknown capability":        `{"id":"ok","name":"Bad","capabilities":["root"]}`,
		"host_methods unknown host": `{"id":"ok","name":"Bad","hosts":["a.example"],"host_methods":{"b.example":["GET"]}}`,
		"host_methods bad method":   `{"id":"ok","name":"Bad","hosts":["a.example"],"host_methods":{"a.example":["TRACE"]}}`,
		"host_paths bad prefix":     `{"id":"ok","name":"Bad","hosts":["a.example"],"host_paths":{"a.example":["v2"]}}`,
		"host_paths dotdot":         `{"id":"ok","name":"Bad","hosts":["a.example"],"host_paths":{"a.example":["/v2/../"]}}`,
	}
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "manifest.json"), manifest)
			if _, err := LoadFromDir(dir); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}
}

func TestDoHTTPPathMethodAndLimits(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Hostname()

	r := &Mod{
		Manifest: Manifest{ID: "limits", Hosts: []string{host}},
		allowed:  map[string]struct{}{host: {}},
		hostMethods: map[string]map[string]struct{}{
			host: {"GET": {}},
		},
		hostPaths: map[string][]string{host: {"/v2/"}},
	}
	bridge := NewBridge(NewStore(t.TempDir()), NewStore(t.TempDir()), nil, nil)
	bridge.client = srv.Client()

	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{Method: "POST", URL: srv.URL + "/v2/x"}); err == nil {
		t.Fatalf("expected disallowed method to be rejected")
	}
	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{Method: "GET", URL: srv.URL + "/v1/x"}); err == nil {
		t.Fatalf("expected disallowed path to be rejected")
	}
	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{Method: "GET", URL: srv.URL + "/v2/x", Body: strings.Repeat("a", maxRequestBytes+1)}); err == nil {
		t.Fatalf("expected oversized body to be rejected")
	}
	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{Method: "GET", URL: srv.URL + "/v2/x"}); err != nil {
		t.Fatalf("expected allowed request to succeed: %v", err)
	}
}

func TestDoHTTPRedirectRecomputesInjectedHeaders(t *testing.T) {
	var gotAuth, gotOther string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/start":
			http.Redirect(w, r, "https://"+r.Host+"/v2/end", http.StatusFound)
		case "/v2/end":
			gotAuth = r.Header.Get("Authorization")
			gotOther = r.Header.Get("X-Other")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host := u.Hostname()

	secrets := NewStore(t.TempDir())
	if err := secrets.Set("redir", "tok", "secret-1"); err != nil {
		t.Fatal(err)
	}
	r := &Mod{
		Manifest: Manifest{
			ID:      "redir",
			Hosts:   []string{host},
			Secrets: []string{"tok"},
			InjectSecrets: map[string]SecretInjection{
				host: {Headers: map[string]string{"Authorization": "Bearer {{tok}}"}},
			},
		},
		allowed: map[string]struct{}{host: {}},
		secrets: map[string]struct{}{"tok": {}},
	}
	bridge := NewBridge(secrets, NewStore(t.TempDir()), nil, nil)
	bridge.client = srv.Client()

	if _, err := bridge.DoHTTP(context.Background(), r, HTTPRequest{Method: "GET", URL: srv.URL + "/v2/start", Headers: map[string]string{"X-Other": "keep"}}); err != nil {
		t.Fatalf("DoHTTP() error: %v", err)
	}
	if gotAuth != "Bearer secret-1" {
		t.Fatalf("redirect lost injected Authorization: %q", gotAuth)
	}
	if gotOther != "keep" {
		t.Fatalf("redirect lost non-reserved header: %q", gotOther)
	}
}

func TestBlockNonPublicIP(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "[::1]:443", "10.0.0.1:443", "192.168.1.1:443", "169.254.1.1:443", "0.0.0.0:443", "100.64.0.1:443"} {
		if err := netguard.BlockNonPublicIP("tcp", addr, nil); err == nil {
			t.Fatalf("expected %s to be blocked", addr)
		}
	}
	if err := netguard.BlockNonPublicIP("tcp", "93.184.216.34:443", nil); err != nil {
		t.Fatalf("expected public address to be allowed: %v", err)
	}
}

func TestNotifyPrefixAndSanitize(t *testing.T) {
	var got NotifyRequest
	bridge := NewBridge(NewStore(t.TempDir()), NewStore(t.TempDir()), nil, func(_ string, req NotifyRequest) {
		got = req
	})
	r := &Mod{Manifest: Manifest{ID: "demo", Name: "Demo Mod"}}
	if err := bridge.notify(r, NotifyRequest{Title: "Hi\x00 there", Body: strings.Repeat("b", 600)}); err != nil {
		t.Fatalf("notify() error: %v", err)
	}
	if !strings.HasPrefix(got.Title, "Demo Mod: Hi there") {
		t.Fatalf("title = %q", got.Title)
	}
	if strings.Contains(got.Title, "\x00") {
		t.Fatalf("control characters not stripped")
	}
	if len(got.Body) > 500 {
		t.Fatalf("body not truncated: %d", len(got.Body))
	}
}

func TestStoreLimits(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Set("demo", "", "v"); err == nil {
		t.Fatalf("expected empty key to be rejected")
	}
	if err := store.Set("demo", strings.Repeat("k", maxKeyBytes+1), "v"); err == nil {
		t.Fatalf("expected oversized key to be rejected")
	}
	if err := store.Set("demo", "k", strings.Repeat("v", maxValueBytes+1)); err == nil {
		t.Fatalf("expected oversized value to be rejected")
	}
}

func TestBuildGlobalPreloadScriptIsolation(t *testing.T) {
	m := &Mod{
		Manifest: Manifest{ID: "dark-scrollbars", Name: "Dark Scrollbars"},
		Styles:   []string{"body { scrollbar-color: #555 #222; }"},
		Scripts:  []string{"capataz.injectCSS('a { color: #fed7a5; }');"},
		token:    "secret-token-must-not-leak",
	}
	got := BuildGlobalPreloadScript([]*Mod{nil, m})
	if got == "" {
		t.Fatal("BuildGlobalPreloadScript() returned empty string")
	}
	if !strings.Contains(got, `"dark-scrollbars"`) {
		t.Fatalf("preload missing mod id: %s", got)
	}
	if !strings.Contains(got, "scrollbar-color") || !strings.Contains(got, "capataz.injectCSS") {
		t.Fatalf("preload missing CSS or script body: %s", got)
	}
	for _, forbidden := range []string{"window.mygo", "mygoCall", "secret-token-must-not-leak", "StorageGet", "HasSecret", "HTTP"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("global preload leaked forbidden bridge symbol %q", forbidden)
		}
	}
}

func TestLoadByID(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := LoadByID("../escape"); err == nil {
		t.Fatal("expected invalid mod id to fail")
	}
	m, err := LoadByID("missing-mod")
	if err != nil || m != nil {
		t.Fatalf("LoadByID(missing) = (%v, %v), want (nil, nil)", m, err)
	}
}

func TestStoreServesCachedMap(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := store.Set("alpha", "k1", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "alpha.json")); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := store.Get("alpha", "k1"); err != nil || !ok || got != "v1" {
		t.Fatalf("cached get = (%q, %v, %v), want v1", got, ok, err)
	}
}
