package mods

import (
	"context"
)

// PageAPI is the page-facing surface of a Bridge. MyGo binds it for page
// JavaScript, so only the methods of this type are reachable from a page:
// the internal methods of Bridge, such as DoHTTP, stay out of reach.
//
// Every method takes the capability token of the mod as its first argument.
// The token lives in the closure of the preload script of the mod, where the
// scripts of the service page cannot read it, and Go checks the token
// against the mod that owns the calling page. A script of the service page
// that does not know the token of the mod gets nothing.
type PageAPI struct {
	bridge *Bridge
}

// NewPageAPI returns the page-facing API of b.
func NewPageAPI(b *Bridge) *PageAPI {
	return &PageAPI{bridge: b}
}

// HTTP performs an allowlisted HTTPS request for the mod of the token.
func (p *PageAPI) HTTP(ctx context.Context, token string, req HTTPRequest) (HTTPResponse, error) {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return HTTPResponse{}, err
	}
	return p.bridge.DoHTTP(ctx, mod, req)
}

// SecretNames returns the configured secret names of the mod of the token,
// never values.
func (p *PageAPI) SecretNames(ctx context.Context, token string) ([]string, error) {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return nil, err
	}
	return p.bridge.secretNames(mod)
}

// HasSecret reports whether a declared secret of the mod of the token is set.
func (p *PageAPI) HasSecret(ctx context.Context, token string, name string) (bool, error) {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return false, err
	}
	return p.bridge.hasSecret(mod, name)
}

// SetSecret writes a declared secret of the mod of the token.
func (p *PageAPI) SetSecret(ctx context.Context, token string, name string, value string) error {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return err
	}
	return p.bridge.setSecret(mod, name, value)
}

// DeleteSecret removes a declared secret of the mod of the token.
func (p *PageAPI) DeleteSecret(ctx context.Context, token string, name string) error {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return err
	}
	return p.bridge.deleteSecret(mod, name)
}

// StorageGet returns the stored value of a key of the mod of the token.
func (p *PageAPI) StorageGet(ctx context.Context, token string, key string) (string, error) {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return "", err
	}
	return p.bridge.storageGet(mod, key)
}

// StorageSet writes a key of the mod of the token.
func (p *PageAPI) StorageSet(ctx context.Context, token string, key string, value string) error {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return err
	}
	return p.bridge.storageSet(mod, key, value)
}

// StorageDelete removes a key of the mod of the token.
func (p *PageAPI) StorageDelete(ctx context.Context, token string, key string) error {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return err
	}
	return p.bridge.storageDelete(mod, key)
}

// StorageKeys returns the sorted keys of the mod of the token.
func (p *PageAPI) StorageKeys(ctx context.Context, token string) ([]string, error) {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return nil, err
	}
	return p.bridge.storageKeys(mod)
}

// SetBadge updates the unread badge of the service of the mod of the token.
func (p *PageAPI) SetBadge(ctx context.Context, token string, count int) error {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return err
	}
	return p.bridge.setBadge(mod, count)
}

// Notify raises a native notification for the service of the mod of the token.
func (p *PageAPI) Notify(ctx context.Context, token string, req NotifyRequest) error {
	mod, err := p.bridge.modForToken(ctx, token)
	if err != nil {
		return err
	}
	return p.bridge.notify(mod, req)
}
