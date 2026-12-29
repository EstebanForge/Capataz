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
			name: "OAuth identity host opens popup when platform supports opener",
			spec: services.Spec{ID: "discord", URL: "https://discord.com/app"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.com/o/oauth2/auth", UserInitiated: true, IsWindowOpen: true, CanOpenAuthPopup: true},
			want: navOpenPopup,
		},
		{
			name: "OAuth identity host loads in page without opener support",
			spec: services.Spec{ID: "discord", URL: "https://discord.com/app"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.com/o/oauth2/auth", UserInitiated: true, IsWindowOpen: true},
			want: navLoadInPage,
		},
		{
			name: "script-opened auth popup is ignored",
			spec: services.Spec{ID: "discord", URL: "https://discord.com/app"}, mod: nil,
			req:  navigationRequest{URL: "https://accounts.google.com/o/oauth2/auth", UserInitiated: false, IsWindowOpen: true, CanOpenAuthPopup: true},
			want: navIgnore,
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
			name: "configured Okta tenant stays in app",
			spec: services.Spec{ID: "jira", URL: "https://acme.atlassian.net/", InAppHosts: []string{"acme.okta.com"}}, mod: nil,
			req:  navigationRequest{URL: "https://acme.okta.com/app/sso/saml", UserInitiated: true},
			want: navAllow,
		},
		{
			name: "unconfigured Okta tenant opens external",
			spec: services.Spec{ID: "jira", URL: "https://acme.atlassian.net/"}, mod: nil,
			req:  navigationRequest{URL: "https://acme.okta.com/app/sso/saml", UserInitiated: true},
			want: navOpenExternal,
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

func TestDecideNavigationHTTPOwnHost(t *testing.T) {
	spec := services.Spec{ID: "mattermost", URL: "http://192.168.1.10:8065/"}
	if got := decideNavigation(spec, nil, navigationRequest{URL: "http://192.168.1.10:8065/channels/town-square", UserInitiated: true}); got != navAllow {
		t.Fatalf("http own host navigation = %s, want allow", got)
	}
	if got := decideNavigation(spec, nil, navigationRequest{URL: "http://evil.example/", UserInitiated: true}); got != navOpenExternal {
		t.Fatalf("external http navigation = %s, want open_external", got)
	}
}

func TestDecideNavigationAuthChain(t *testing.T) {
	spec := services.Spec{ID: "app", URL: "https://app.example.com/"}
	if got := decideNavigation(spec, nil, navigationRequest{URL: "https://sso.corp.example/saml", CurrentURL: "https://login.microsoftonline.com/common", UserInitiated: true}); got != navOpenExternal {
		t.Fatalf("user-initiated unknown host from auth page = %s, want open_external", got)
	}
	if got := decideNavigation(spec, nil, navigationRequest{URL: "https://sso.corp.example/saml", CurrentURL: "https://login.microsoftonline.com/common", UserInitiated: false}); got != navAllow {
		t.Fatalf("auth redirect navigation = %s, want allow", got)
	}
	if got := decideNavigation(spec, nil, navigationRequest{URL: "https://id.atlassian.com/login", CurrentURL: "https://login.microsoftonline.com/common", UserInitiated: true}); got != navAllow {
		t.Fatalf("user-initiated auth host navigation = %s, want allow", got)
	}
	if got := decideNavigation(spec, nil, navigationRequest{URL: "https://sso.corp.example/saml", CurrentURL: "https://app.example.com/", UserInitiated: true}); got != navOpenExternal {
		t.Fatalf("non-auth chain navigation = %s, want open_external", got)
	}
}

func TestCatalogServiceURLsAreInApp(t *testing.T) {
	for _, spec := range services.Catalog() {
		if spec.ResolvedURL() == "" {
			continue
		}
		if !spec.InAppAllowed(spec.URL) {
			t.Fatalf("catalog preset %s URL %s is not in-app allowed", spec.ID, spec.URL)
		}
	}
}

func TestDecideNavigationPopupPolicy(t *testing.T) {
	mod := writePopupMod(t)
	spec := navSpec()
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://pop.example/callback",
		CurrentURL:    "https://pop.example/login",
		UserInitiated: true,
		AllowModHosts: true,
	}); got != navAllow {
		t.Fatalf("popup mod host navigation = %s, want allow", got)
	}
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://pop.example/oauth2/authorize",
		UserInitiated: true,
		IsWindowOpen:  true,
		AllowModHosts: true,
	}); got != navOpenPopup {
		t.Fatalf("window.open to mod popup host = %s, want open_popup", got)
	}
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://adfs.corp.example/adfs/ls/",
		CurrentURL:    "https://accounts.google.com/o/oauth2/auth",
		UserInitiated: false,
	}); got != navAllow {
		t.Fatalf("popup auth redirect navigation = %s, want allow", got)
	}
}

func TestDecideNavigationModInAppHosts(t *testing.T) {
	dir := t.TempDir()
	modDir := filepath.Join(dir, "harvest")
	if err := os.MkdirAll(modDir, 0o700); err != nil {
		t.Fatalf("mkdir mod dir: %v", err)
	}
	manifest := `{
		"id": "harvest",
		"name": "Harvest",
		"in_app_hosts": ["platform.harvestapp.com", "*.harvestapp.com"]
	}`
	if err := os.WriteFile(filepath.Join(modDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	mod, err := mods.LoadFromDir(modDir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	spec := services.Spec{ID: "asana-harvest", Name: "Asana", URL: "https://app.asana.com/"}

	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://platform.harvestapp.com/platform/success",
		CurrentURL:    "https://platform.harvestapp.com/platform/timer",
		UserInitiated: true,
	}); got != navAllow {
		t.Fatalf("mod in-app host will-navigate = %s, want allow", got)
	}
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://platform.harvestapp.com/platform/timer?service=app.asana.com",
		CurrentURL:    "https://app.asana.com/",
		UserInitiated: true,
		IsWindowOpen:  true,
	}); got != navLoadInPage {
		t.Fatalf("mod in-app host window.open = %s, want load_in_page", got)
	}
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://platform.harvestapp.com/platform/success",
		CurrentURL:    "https://id.getharvest.com/accounts",
		UserInitiated: true,
		AllowModHosts: true,
	}); got != navAllow {
		t.Fatalf("mod in-app host popup navigation = %s, want allow", got)
	}
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://example.com/",
		CurrentURL:    "https://app.asana.com/",
		UserInitiated: true,
	}); got != navOpenExternal {
		t.Fatalf("unlisted host = %s, want open_external", got)
	}
}

func TestDecideNavigationPopupKeepsRedirectsInApp(t *testing.T) {
	mod := writePopupMod(t)
	spec := navSpec()
	for _, target := range []string{
		"https://wicket.harvestapp.com/platform/success",
		"http://platform.harvestapp.com/platform/success",
		"https://unlisted.example/",
	} {
		if got := decideNavigation(spec, mod, navigationRequest{
			URL:           target,
			CurrentURL:    "https://pop.example/login",
			UserInitiated: true,
			AllowModHosts: true,
		}); got != navAllow {
			t.Errorf("popup navigation to %s = %s, want allow", target, got)
		}
		if got := decideNavigation(spec, mod, navigationRequest{
			URL:           target,
			CurrentURL:    "https://mail.example.com/",
			UserInitiated: true,
		}); got != navOpenExternal {
			t.Errorf("main page navigation to %s = %s, want open_external", target, got)
		}
	}
	if got := decideNavigation(spec, mod, navigationRequest{
		URL:           "https://other.example/popup",
		CurrentURL:    "https://pop.example/login",
		UserInitiated: true,
		IsWindowOpen:  true,
		AllowModHosts: true,
	}); got != navOpenPopup {
		t.Fatalf("popup window.open to unlisted host = %s, want open_popup", got)
	}
}

func TestDecideNavigationAuthChainRejectsHTTP(t *testing.T) {
	spec := services.Spec{ID: "app", URL: "https://app.example.com/"}
	req := navigationRequest{
		URL:           "http://adfs.corp.example/adfs/ls/",
		CurrentURL:    "https://accounts.google.com/o/oauth2/auth",
		UserInitiated: true,
	}
	if got := decideNavigation(spec, nil, req); got != navOpenExternal {
		t.Fatalf("http auth-chain navigation = %s, want open_external", got)
	}
}

func TestDecideNavigationWindowOpenRequiresUserGesture(t *testing.T) {
	mod := writePopupMod(t)
	spec := navSpec()
	if got := decideNavigation(spec, mod, navigationRequest{
		URL: "https://pop.example/oauth2/authorize", IsWindowOpen: true,
	}); got != navIgnore {
		t.Fatalf("script mod popup = %s, want ignore", got)
	}
	if got := decideNavigation(spec, nil, navigationRequest{
		URL: "https://mail.example.com/settings", IsWindowOpen: true,
	}); got != navIgnore {
		t.Fatalf("script in-app window.open = %s, want ignore", got)
	}
}

func TestDecideNavigationAuthChainHTTPDenied(t *testing.T) {
	spec := services.Spec{ID: "app", URL: "https://app.example.com/"}
	req := navigationRequest{
		URL:           "http://evil.example/a",
		CurrentURL:    "http://evil.example/a",
		UserInitiated: true,
		AuthChain:     true,
	}
	if got := decideNavigation(spec, nil, req); got != navOpenExternal {
		t.Fatalf("http auth-chain navigation = %s, want open_external", got)
	}
}

func TestDecideNavigationInAppSSOPopup(t *testing.T) {
	figma := services.Spec{
		ID:             "figma",
		URL:            "https://www.figma.com/",
		InAppHosts:     []string{"figma.com", "*.figma.com", "accounts.google.com"},
		AuthPopupPaths: []string{"sso"},
	}
	github := services.Spec{
		ID:             "github",
		URL:            "https://github.com/",
		InAppHosts:     []string{"github.com"},
		AuthPopupPaths: []string{"oauth", "auth"},
	}
	noPaths := services.Spec{
		ID:         "figma",
		URL:        "https://www.figma.com/",
		InAppHosts: []string{"figma.com", "*.figma.com", "accounts.google.com"},
	}

	cases := []struct {
		name     string
		spec     services.Spec
		url      string
		canPopup bool
		want     navigationAction
	}{
		{"figma sso popup", figma, "https://www.figma.com/start_google_sso?origin=web", true, navOpenPopup},
		{"figma sso without popup support", figma, "https://www.figma.com/start_google_sso?origin=web", false, navLoadInPage},
		{"figma hyphenated sso", figma, "https://www.figma.com/start-google-sso", true, navOpenPopup},
		{"figma normal file", figma, "https://www.figma.com/file/abc123/Design", true, navLoadInPage},
		{"figma lesson path is not sso", figma, "https://www.figma.com/file/x/Lesson-Plan", true, navLoadInPage},
		{"figma associations path is not sso", figma, "https://www.figma.com/acme/associations", true, navLoadInPage},
		{"figma without configured paths", noPaths, "https://www.figma.com/start_google_sso", true, navLoadInPage},
		{"github oauth authorize", github, "https://github.com/login/oauth/authorize", true, navOpenPopup},
		{"github bare auth segment", github, "https://github.com/auth", true, navOpenPopup},
		{"github nested auth path stays in page", github, "https://github.com/acme/app/tree/main/src/auth/x.go", true, navLoadInPage},
		{"off-list host with sso path stays external", figma, "https://evil.example/sso", true, navOpenExternal},
	}
	for _, tc := range cases {
		req := navigationRequest{
			URL:              tc.url,
			UserInitiated:    true,
			IsWindowOpen:     true,
			CanOpenAuthPopup: tc.canPopup,
		}
		if got := decideNavigation(tc.spec, nil, req); got != tc.want {
			t.Errorf("%s: decideNavigation(%s) = %s, want %s", tc.name, tc.url, got, tc.want)
		}
	}
}
