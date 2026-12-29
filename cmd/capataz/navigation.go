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
	URL              string
	CurrentURL       string
	UserInitiated    bool
	IsWindowOpen     bool
	CanOpenAuthPopup bool
	AuthChain        bool
	AllowModHosts    bool
	Matcher          *services.OriginMatcher
}

func (r navigationRequest) inAppAllowed(spec services.Spec) bool {
	if r.Matcher != nil {
		return r.Matcher.InAppAllowed(r.URL)
	}
	return spec.InAppAllowed(r.URL)
}

func isWebURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https")
}

func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		strings.EqualFold(ua.Hostname(), ub.Hostname()) &&
		effectiveURLPort(ua) == effectiveURLPort(ub)
}

func effectiveURLPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch u.Scheme {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}

func nextAuthChain(current bool, prev, next string, inApp bool) bool {
	if inApp || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(next)), "https://") {
		return false
	}
	if isAuthURL(next) || isAuthURL(prev) {
		return true
	}
	return current && sameOrigin(prev, next)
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
		"login.windows.net",
		"login.live.com",
		"account.microsoft.com",
		"appleid.apple.com",
		"idmsa.apple.com",
		"id.getharvest.com":
		return true
	}
	for _, suffix := range []string{".b2clogin.com", ".onelogin.com", ".duosecurity.com"} {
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

func isInAppAuthPopupURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	p := strings.ToLower(u.Path)
	for _, token := range []string{"sso", "/oauth", "/auth/", "/login", "/signin", "/sign_in"} {
		if strings.Contains(p, token) {
			return true
		}
	}
	return false
}

// decideNavigation resolves one navigation request against the Service's
// in-app hosts, common OAuth/SSO identity hosts, and its Mod's popup hosts.
func decideNavigation(spec services.Spec, mod *mods.Mod, req navigationRequest) navigationAction {
	modInApp := mod != nil && mod.InAppAllowed(req.URL)
	// Inside an in-app popup, keep every navigation there: OAuth and account
	// flows hop across hosts and the popup has no address bar to recover in
	// the OS browser. AllowModHosts is true only for popup pages.
	if !req.IsWindowOpen && req.AllowModHosts {
		return navAllow
	}
	targetHTTPS := strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.URL)), "https://")
	inAuthChain := isAuthURL(req.URL) || (targetHTTPS && req.AuthChain && sameOrigin(req.URL, req.CurrentURL))
	if req.IsWindowOpen {
		if !req.UserInitiated {
			return navIgnore
		}
		if mod != nil && mod.PopupAllowed(req.URL) {
			return navOpenPopup
		}
		if isAuthURL(req.URL) || (req.inAppAllowed(spec) && isInAppAuthPopupURL(req.URL)) {
			if !req.CanOpenAuthPopup {
				return navLoadInPage
			}
			return navOpenPopup
		}
		if req.inAppAllowed(spec) || modInApp {
			return navLoadInPage
		}
		if req.AllowModHosts && isWebURL(req.URL) {
			return navOpenPopup
		}
		if isWebURL(req.URL) {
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
	if req.inAppAllowed(spec) || inAuthChain || modInApp {
		return navAllow
	}
	return navOpenExternal
}
