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
			name:     "wildcard popup host",
			manifest: `{"id":"ok","name":"Bad","popup_hosts":["*.example.com"]}`,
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
