package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/EstebanForge/Capataz/internal/mods"
	"github.com/EstebanForge/Capataz/internal/services"
)

func writePopupMod(t *testing.T) *mods.Mod {
	t.Helper()
	dir := t.TempDir()
	modDir := filepath.Join(dir, "popups")
	if err := os.MkdirAll(modDir, 0o700); err != nil {
		t.Fatalf("mkdir mod dir: %v", err)
	}
	manifest := `{
		"id": "popups",
		"name": "Popup Test",
		"version": "0.1.0",
		"hosts": ["api.example"],
		"popup_hosts": ["pop.example"]
	}`
	if err := os.WriteFile(filepath.Join(modDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	m, err := mods.LoadFromDir(modDir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	return m
}

func navSpec() services.Spec {
	return services.Spec{
		ID:         "mail",
		Name:       "Mail",
		URL:        "https://mail.example.com/",
		InAppHosts: []string{"accounts.example.com", "*.atlassian.net"},
	}
}

func TestDecideNavigationWindowOpen(t *testing.T) {
	spec := navSpec()
	mod := writePopupMod(t)

	cases := []struct {
		name string
		spec services.Spec
		mod  *mods.Mod
		req  navigationRequest
		want navigationAction
	}{
		{
			name: "mod popup host opens popup",
			spec: spec, mod: mod,
			req:  navigationRequest{URL: "https://pop.example/oauth2/authorize", UserInitiated: true, IsWindowOpen: true},
			want: navOpenPopup,
		},
		{
			name: "mod popup host beats in-app host",
			spec: services.Spec{
				ID: "mail", Name: "Mail", URL: "https://mail.example.com/",
				InAppHosts: []string{"pop.example"},
			},
			mod:  mod,
			req:  navigationRequest{URL: "https://pop.example/oauth2/authorize", UserInitiated: true, IsWindowOpen: true},
			want: navOpenPopup,
		},
		{
			name: "own service host loads in page",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://mail.example.com/settings", UserInitiated: true, IsWindowOpen: true},
			want: navLoadInPage,
		},
		{
			name: "in-app host loads in page",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://accounts.example.com/signin", UserInitiated: true, IsWindowOpen: true},
			want: navLoadInPage,
		},
		{
			name: "wildcard in-app host loads in page",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://acme.atlassian.net/browse/CAP-1", UserInitiated: true, IsWindowOpen: true},
			want: navLoadInPage,
		},
		{
			name: "wildcard prefix spoof is external",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://acme.atlassian.net.evil.example/", UserInitiated: true, IsWindowOpen: true},
			want: navOpenExternal,
		},
		{
			name: "external http link opens browser",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "http://example.com/", UserInitiated: true, IsWindowOpen: true},
			want: navOpenExternal,
		},
		{
			name: "external https link opens browser despite mod",
			spec: spec, mod: mod,
			req:  navigationRequest{URL: "https://example.com/", UserInitiated: true, IsWindowOpen: true},
			want: navOpenExternal,
		},
		{
			name: "external link without user gesture is ignored",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://example.com/", IsWindowOpen: true},
			want: navIgnore,
		},
		{
			name: "OAuth identity host loads in page on window.open",
			spec: services.Spec{ID: "discord", URL: "https://discord.com/app"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.com/o/oauth2/auth", UserInitiated: true, IsWindowOpen: true},
			want: navLoadInPage,
		},
		{
			name: "non-web scheme is ignored",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "about:blank", UserInitiated: true, IsWindowOpen: true},
			want: navIgnore,
		},
		{
			name: "unparseable URL is ignored",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://exa\x07mple.com/", UserInitiated: true, IsWindowOpen: true},
			want: navIgnore,
		},
		{
			name: "empty spec sends window.open to browser",
			spec: services.Spec{}, mod: nil,
			req:  navigationRequest{URL: "https://example.com/", UserInitiated: true, IsWindowOpen: true},
			want: navOpenExternal,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decideNavigation(tc.spec, tc.mod, tc.req); got != tc.want {
				t.Fatalf("decideNavigation() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestDecideNavigationWillNavigate(t *testing.T) {
	spec := navSpec()
	mod := writePopupMod(t)

	cases := []struct {
		name string
		spec services.Spec
		mod  *mods.Mod
		req  navigationRequest
		want navigationAction
	}{
		{
			name: "automatic redirect is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://idp.example.com/sso?continue=https://mail.example.com/"},
			want: navAllow,
		},
		{
			name: "automatic redirect off service is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://example.com/ads"},
			want: navAllow,
		},
		{
			name: "user click on external link opens browser",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://example.com/", UserInitiated: true},
			want: navOpenExternal,
		},
		{
			name: "user click on in-app host is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://accounts.example.com/signin", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "user click on wildcard in-app host is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://acme.atlassian.net/browse/CAP-1", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "user click on own host is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://mail.example.com/settings", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "about:blank is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "about:blank", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "blob URL is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "blob:https://mail.example.com/abc-123", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "data URL is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "data:text/html,hello", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "mod popup host does not intercept will-navigate",
			spec: spec, mod: mod,
			req:  navigationRequest{URL: "https://pop.example/oauth2/authorize", UserInitiated: true},
			want: navOpenExternal,
		},
		{
			name: "unparseable URL is allowed",
			spec: spec, mod: nil,
			req:  navigationRequest{URL: "https://exa\x07mple.com/", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "empty spec sends user clicks to browser",
			spec: services.Spec{}, mod: nil,
			req:  navigationRequest{URL: "https://example.com/", UserInitiated: true},
			want: navOpenExternal,
		},
		{
			name: "OAuth login click stays in app even without in_app_hosts",
			spec: services.Spec{ID: "discord", URL: "https://discord.com/app"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.com/v3/signin", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "regional Google SetSID host stays in app",
			spec: services.Spec{ID: "google-calendar", URL: "https://calendar.google.com/"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.cl/accounts/SetSID?ssdc=1", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "regional Google co.uk host stays in app",
			spec: services.Spec{ID: "google-calendar", URL: "https://calendar.google.com/"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.co.uk/accounts/SetSID", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "spoofed Google regional suffix opens external",
			spec: services.Spec{ID: "google-calendar", URL: "https://calendar.google.com/"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.evil.example/accounts/SetSID", UserInitiated: true},
			want: navOpenExternal,
		},
		{
			name: "Okta SSO click stays in app",
			spec: services.Spec{ID: "jira", URL: "https://acme.atlassian.net/"}, mod: nil,
			req:  navigationRequest{URL: "https://acme.okta.com/app/sso/saml", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "auth host spoof suffix opens external",
			spec: services.Spec{ID: "discord", URL: "https://discord.com/app"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.com.evil.example/", UserInitiated: true},
			want: navOpenExternal,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			req.IsWindowOpen = false
			if got := decideNavigation(tc.spec, tc.mod, req); got != tc.want {
				t.Fatalf("decideNavigation() = %s, want %s", got, tc.want)
			}
		})
	}
}
