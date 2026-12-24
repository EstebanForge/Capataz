package mods

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	httpTimeout      = 15 * time.Second
	maxResponseBytes = 2 << 20
)

// HTTPRequest describes an outbound request from a mod via Go.
type HTTPRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// HTTPResponse is returned to the mod after Go executes HTTPRequest.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// NotifyRequest describes a native notification raised by a mod.
type NotifyRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// NewToken returns a random capability token. The token of a mod lives in
// the closure of the preload script of the mod, where the scripts of the
// service page cannot read it, and every call of the mod carries it.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Bridge holds the capabilities of the mods of the app. Pages reach them
// through the PageAPI, which MyGo binds for page JavaScript: the methods of
// the Bridge itself stay out of reach of a page.
type Bridge struct {
	mu      sync.RWMutex
	pages   map[*mygo.Page]*Mod
	tokens  map[string]*Mod
	svcTok  map[string]string
	secrets *Store
	storage *Store
	client  *http.Client
	onBadge func(serviceID string, count int)
	onNotif func(serviceID string, req NotifyRequest)
}

// NewBridge creates a mod Bridge backed by secrets and storage stores.
func NewBridge(secrets, storage *Store, onBadge func(string, int), onNotif func(string, NotifyRequest)) *Bridge {
	return &Bridge{
		pages:   map[*mygo.Page]*Mod{},
		tokens:  map[string]*Mod{},
		svcTok:  map[string]string{},
		secrets: secrets,
		storage: storage,
		onBadge: onBadge,
		onNotif: onNotif,
	}
}

// RegisterPage associates a loaded webview page with its mod.
func (b *Bridge) RegisterPage(page *mygo.Page, mod *Mod) {
	if page == nil || mod == nil {
		return
	}
	b.mu.Lock()
	b.pages[page] = mod
	b.mu.Unlock()
}

// UnregisterPage drops the association of a page.
func (b *Bridge) UnregisterPage(page *mygo.Page) {
	if page == nil {
		return
	}
	b.mu.Lock()
	delete(b.pages, page)
	b.mu.Unlock()
}

// RegisterToken gives a capability token to a mod of a service. Only the
// pages that know the token reach the capabilities of the mod. The token of
// a service replaces the token it had before, so a reloaded service leaves
// no token behind that still grants its capabilities.
func (b *Bridge) RegisterToken(serviceID, token string, mod *Mod) {
	if token == "" || mod == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if old, ok := b.svcTok[serviceID]; ok && old != token {
		delete(b.tokens, old)
	}
	b.tokens[token] = mod
	b.svcTok[serviceID] = token
}

// UnregisterToken drops the capability token of a service.
func (b *Bridge) UnregisterToken(serviceID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if old, ok := b.svcTok[serviceID]; ok {
		delete(b.tokens, old)
		delete(b.svcTok, serviceID)
	}
}

// resolveToken returns the mod of the token, or an error when no mod holds
// it.
func (b *Bridge) resolveToken(token string) (*Mod, error) {
	if token == "" {
		return nil, errors.New("mods: missing capability token")
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	mod := b.tokens[token]
	if mod == nil {
		return nil, errors.New("mods: unknown capability token")
	}
	return mod, nil
}

// modForToken returns the mod of the token, when the caller may act as it.
// The token alone grants the capabilities of the mod. A caller whose page
// belongs to another mod is refused: the token of one mod cannot drive the
// capabilities of another.
func (b *Bridge) modForToken(ctx context.Context, token string) (*Mod, error) {
	mod, err := b.resolveToken(token)
	if err != nil {
		return nil, err
	}
	page := mygo.CallerPage(ctx)
	if page == nil {
		return nil, errors.New("mods: caller page unavailable")
	}
	return b.checkPageOwner(page, mod)
}

// checkPageOwner refuses a page that is registered to another mod: the token
// of one mod cannot drive the capabilities of another.
func (b *Bridge) checkPageOwner(page *mygo.Page, mod *Mod) (*Mod, error) {
	b.mu.RLock()
	owner := b.pages[page]
	b.mu.RUnlock()
	if owner != nil && owner != mod {
		return nil, errors.New("mods: capability token of another mod")
	}
	return mod, nil
}

// DoHTTP executes an allowlisted HTTPS request on behalf of r.
func (b *Bridge) DoHTTP(ctx context.Context, r *Mod, req HTTPRequest) (HTTPResponse, error) {
	if r == nil {
		return HTTPResponse{}, errors.New("mods: nil mod")
	}
	parsed, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("mods: invalid url: %w", err)
	}
	if parsed.Scheme != "https" {
		return HTTPResponse{}, errors.New("mods: only https urls are allowed")
	}
	host := strings.ToLower(parsed.Hostname())
	if !r.HostAllowed(host) {
		return HTTPResponse{}, fmt.Errorf("mods: host %q is not allowlisted", host)
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
	default:
		return HTTPResponse{}, fmt.Errorf("mods: unsupported method %q", method)
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = bytes.NewBufferString(req.Body)
	}
	outReq, err := http.NewRequestWithContext(ctx, method, parsed.String(), bodyReader)
	if err != nil {
		return HTTPResponse{}, err
	}

	inj, hasInj := r.Manifest.InjectSecrets[host]
	reserved := make(map[string]struct{}, len(inj.Headers))
	if hasInj {
		for k := range inj.Headers {
			reserved[strings.ToLower(k)] = struct{}{}
		}
	}
	for k, v := range req.Headers {
		lower := strings.ToLower(strings.TrimSpace(k))
		if lower == "host" || lower == "content-length" {
			continue
		}
		if _, blocked := reserved[lower]; blocked {
			continue
		}
		outReq.Header.Set(k, v)
	}

	if hasInj {
		for k, tmpl := range inj.Headers {
			val, err := b.expandSecrets(r, tmpl)
			if err != nil {
				return HTTPResponse{}, err
			}
			outReq.Header.Set(k, val)
		}
	}

	client := b.httpClient(r)
	resp, err := client.Do(outReq)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return HTTPResponse{}, err
	}
	if len(data) > maxResponseBytes {
		return HTTPResponse{}, fmt.Errorf("mods: response exceeds %d bytes", maxResponseBytes)
	}

	headers := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			headers[strings.ToLower(k)] = strings.Join(vals, ", ")
		}
	}
	return HTTPResponse{
		Status:  resp.StatusCode,
		Headers: headers,
		Body:    string(data),
	}, nil
}

func (b *Bridge) httpClient(r *Mod) *http.Client {
	base := b.client
	if base == nil {
		base = &http.Client{Timeout: httpTimeout}
	}
	c := *base
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("mods: too many redirects")
		}
		if next.URL.Scheme != "https" || !r.HostAllowed(next.URL.Hostname()) {
			return fmt.Errorf("mods: redirect to disallowed host %q", next.URL.Hostname())
		}
		return nil
	}
	return &c
}

func (b *Bridge) expandSecrets(r *Mod, tmpl string) (string, error) {
	out := tmpl
	for name := range r.secrets {
		placeholder := "{{" + name + "}}"
		if !strings.Contains(out, placeholder) {
			continue
		}
		val, ok, err := b.secrets.Get(r.Manifest.ID, name)
		if err != nil {
			return "", err
		}
		if !ok || val == "" {
			return "", fmt.Errorf("mods: secret %q is not configured", name)
		}
		out = strings.ReplaceAll(out, placeholder, val)
	}
	if strings.Contains(out, "{{") {
		return "", errors.New("mods: unresolved secret placeholder")
	}
	return out, nil
}

// secretNames returns the configured secret names of r, never values.
func (b *Bridge) secretNames(r *Mod) ([]string, error) {
	return b.secrets.Keys(r.Manifest.ID)
}

// hasSecret reports whether a declared secret of r is configured.
func (b *Bridge) hasSecret(r *Mod, name string) (bool, error) {
	if !r.SecretAllowed(name) {
		return false, fmt.Errorf("mods: secret %q is not declared in manifest", name)
	}
	v, ok, err := b.secrets.Get(r.Manifest.ID, name)
	return ok && v != "", err
}

// setSecret writes a declared secret value into Go storage for r.
func (b *Bridge) setSecret(r *Mod, name, value string) error {
	if !r.SecretAllowed(name) {
		return fmt.Errorf("mods: secret %q is not declared in manifest", name)
	}
	return b.secrets.Set(r.Manifest.ID, name, value)
}

// deleteSecret removes a declared secret value of r.
func (b *Bridge) deleteSecret(r *Mod, name string) error {
	if !r.SecretAllowed(name) {
		return fmt.Errorf("mods: secret %q is not declared in manifest", name)
	}
	return b.secrets.Delete(r.Manifest.ID, name)
}

// storageGet returns the stored string value of key of r, or empty string
// when missing.
func (b *Bridge) storageGet(r *Mod, key string) (string, error) {
	v, _, err := b.storage.Get(r.Manifest.ID, key)
	return v, err
}

// storageSet writes key=value into the per-mod storage of r.
func (b *Bridge) storageSet(r *Mod, key, value string) error {
	return b.storage.Set(r.Manifest.ID, key, value)
}

// storageDelete removes key from the per-mod storage of r.
func (b *Bridge) storageDelete(r *Mod, key string) error {
	return b.storage.Delete(r.Manifest.ID, key)
}

// storageKeys returns all sorted keys in the per-mod storage of r.
func (b *Bridge) storageKeys(r *Mod) ([]string, error) {
	return b.storage.Keys(r.Manifest.ID)
}

// setBadge updates the unread badge count of the service of r.
func (b *Bridge) setBadge(r *Mod, count int) error {
	if count < 0 {
		count = 0
	}
	if b.onBadge != nil {
		b.onBadge(r.Manifest.ID, count)
	}
	return nil
}

// notify displays a native desktop notification on behalf of r.
func (b *Bridge) notify(r *Mod, req NotifyRequest) error {
	if b.onNotif != nil {
		b.onNotif(r.Manifest.ID, req)
	}
	return nil
}
