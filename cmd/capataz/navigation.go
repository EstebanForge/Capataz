package main

import (
	"net/url"
	"strings"

	"github.com/EstebanForge/Capataz/internal/mods"
	"github.com/EstebanForge/Capataz/internal/services"
)

type navigationAction uint8

const (
	navAllow navigationAction = iota
	navLoadInPage
	navOpenPopup
	navOpenExternal
	navIgnore
)

func (a navigationAction) String() string {
	switch a {
	case navAllow:
		return "allow"
	case navLoadInPage:
		return "load_in_page"
	case navOpenPopup:
		return "open_popup"
	case navOpenExternal:
		return "open_external"
	case navIgnore:
		return "ignore"
	}
	return "unknown"
}

type navigationRequest struct {
	URL           string
	UserInitiated bool
	IsWindowOpen  bool
}

func isWebURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

func isAuthURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	return isAuthHost(strings.ToLower(u.Hostname()))
}

func isAuthHost(host string) bool {
	if isGoogleRegionalHost(host, "accounts.google.") || isGoogleRegionalHost(host, "consent.google.") {
		return true
	}
	switch host {
	case "myaccount.google.com",
		"gds.google.com",
		"ogs.google.com",
		"accounts.youtube.com",
		"id.atlassian.com",
		"auth.atlassian.com",
		"login.microsoftonline.com",
		"login.live.com",
		"account.microsoft.com",
		"appleid.apple.com",
		"id.getharvest.com":
		return true
	}
	for _, suffix := range []string{".auth0.com", ".okta.com", ".oktapreview.com"} {
		if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return true
		}
	}
	return false
}

// isGoogleRegionalHost matches Google auth hosts across country TLDs such as
// accounts.google.com, accounts.google.cl, accounts.google.co.uk, or
// accounts.google.com.ar, while rejecting spoofed suffixes like
// accounts.google.evil.example.
func isGoogleRegionalHost(host, prefix string) bool {
	if !strings.HasPrefix(host, prefix) {
		return false
	}
	tld := host[len(prefix):]
	if tld == "com" || isTwoLetterAlpha(tld) {
		return true
	}
	if strings.HasPrefix(tld, "co.") && isTwoLetterAlpha(tld[3:]) {
		return true
	}
	if strings.HasPrefix(tld, "com.") && isTwoLetterAlpha(tld[4:]) {
		return true
	}
	return false
}

func isTwoLetterAlpha(s string) bool {
	return len(s) == 2 && s[0] >= 'a' && s[0] <= 'z' && s[1] >= 'a' && s[1] <= 'z'
}

// decideNavigation resolves one navigation request against the Service's
// in-app hosts, common OAuth/SSO identity hosts, and its Mod's popup hosts.
func decideNavigation(spec services.Spec, mod *mods.Mod, req navigationRequest) navigationAction {
	if req.IsWindowOpen {
		if mod != nil && mod.PopupAllowed(req.URL) {
			return navOpenPopup
		}
		if spec.InAppAllowed(req.URL) || isAuthURL(req.URL) {
			return navLoadInPage
		}
		if req.UserInitiated && isWebURL(req.URL) {
			return navOpenExternal
		}
		return navIgnore
	}
	if !req.UserInitiated {
		return navAllow
	}
	if !isWebURL(req.URL) {
		return navAllow
	}
	if spec.InAppAllowed(req.URL) || isAuthURL(req.URL) {
		return navAllow
	}
	return navOpenExternal
}
