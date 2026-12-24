package mods

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// PageAPI is the page-facing surface of a Bridge. MyGo binds it for page
// JavaScript, so only the methods of this type are reachable from a page:
// the internal methods of Bridge, such as DoHTTP, stay out of reach.
//
// Every method takes the capability token of the mod as its first argument
// and requires the matching manifest capability. The token is best-effort
// hardening in a shared JS world, not a security boundary: Go enforces the
// manifest allowlists, capability grants and limits.
type PageAPI struct {
	bridge *Bridge
}

// NewPageAPI returns the page-facing API of b.
func NewPageAPI(b *Bridge) *PageAPI {
	return &PageAPI{bridge: b}
}

func (p *PageAPI) authorize(ctx context.Context, token string, capability Capability) (*Mod, error) {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if !mod.HasCapability(capability) {
		return nil, fmt.Errorf("mods: capability %q is not declared in manifest", capability)
	}
	return mod, nil
}

func hostOf(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// HTTP performs an allowlisted HTTPS request for the mod of the token.
func (p *PageAPI) HTTP(ctx context.Context, token string, req HTTPRequest) (HTTPResponse, error) {
	mod, err := p.authorize(ctx, token, CapabilityHTTP)
	if err != nil {
		return HTTPResponse{}, err
	}
	p.bridge.logCall(mod, "HTTP", hostOf(req.URL))
	return p.bridge.DoHTTP(ctx, mod, req)
}

// HasSecret reports whether a declared secret of the mod of the token is set.
func (p *PageAPI) HasSecret(ctx context.Context, token string, name string) (bool, error) {
	mod, err := p.authorize(ctx, token, CapabilitySecrets)
	if err != nil {
		return false, err
	}
	p.bridge.logCall(mod, "HasSecret", "")
	return p.bridge.HasSecret(mod, name)
}

// StorageGet returns the stored value of a key of the mod of the token.
func (p *PageAPI) StorageGet(ctx context.Context, token string, key string) (string, error) {
	mod, err := p.authorize(ctx, token, CapabilityStorage)
	if err != nil {
		return "", err
	}
	p.bridge.logCall(mod, "StorageGet", "")
	return p.bridge.storageGet(mod, key)
}

// StorageSet writes a key of the mod of the token.
func (p *PageAPI) StorageSet(ctx context.Context, token string, key string, value string) error {
	mod, err := p.authorize(ctx, token, CapabilityStorage)
	if err != nil {
		return err
	}
	p.bridge.logCall(mod, "StorageSet", "")
	return p.bridge.storageSet(mod, key, value)
}

// StorageDelete removes a key of the mod of the token.
func (p *PageAPI) StorageDelete(ctx context.Context, token string, key string) error {
	mod, err := p.authorize(ctx, token, CapabilityStorage)
	if err != nil {
		return err
	}
	p.bridge.logCall(mod, "StorageDelete", "")
	return p.bridge.storageDelete(mod, key)
}

// StorageKeys returns the sorted keys of the mod of the token.
func (p *PageAPI) StorageKeys(ctx context.Context, token string) ([]string, error) {
	mod, err := p.authorize(ctx, token, CapabilityStorage)
	if err != nil {
		return nil, err
	}
	p.bridge.logCall(mod, "StorageKeys", "")
	return p.bridge.storageKeys(mod)
}

// SetBadge updates the unread badge of the service of the mod of the token.
func (p *PageAPI) SetBadge(ctx context.Context, token string, count int) error {
	mod, err := p.authorize(ctx, token, CapabilityBadge)
	if err != nil {
		return err
	}
	p.bridge.logCall(mod, "SetBadge", "")
	return p.bridge.setBadge(mod, count)
}

// Notify raises a native notification for the service of the mod of the token.
func (p *PageAPI) Notify(ctx context.Context, token string, req NotifyRequest) error {
	mod, err := p.authorize(ctx, token, CapabilityNotify)
	if err != nil {
		return err
	}
	p.bridge.logCall(mod, "Notify", "")
	return p.bridge.notify(mod, req)
}
