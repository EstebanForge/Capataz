package recipes

import (
	"bytes"
	"context"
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

// HTTPRequest describes an outbound request from a recipe via Go.
type HTTPRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// HTTPResponse is returned to the recipe after Go executes HTTPRequest.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// NotifyRequest describes a native notification raised by a recipe.
type NotifyRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Bridge exposes recipe capabilities to MyGo pages bound via mygo.BindAs.
type Bridge struct {
	mu      sync.RWMutex
	pages   map[*mygo.Page]*Recipe
	secrets *Store
	storage *Store
	client  *http.Client
	onBadge func(serviceID string, count int)
	onNotif func(serviceID string, req NotifyRequest)
}

// NewBridge creates a recipe Bridge backed by secrets and storage stores.
func NewBridge(secrets, storage *Store, onBadge func(string, int), onNotif func(string, NotifyRequest)) *Bridge {
	return &Bridge{
		pages:   map[*mygo.Page]*Recipe{},
		secrets: secrets,
		storage: storage,
		onBadge: onBadge,
		onNotif: onNotif,
	}
}

// RegisterPage associates a loaded webview page with its recipe.
func (b *Bridge) RegisterPage(page *mygo.Page, recipe *Recipe) {
	if page == nil || recipe == nil {
		return
	}
	b.mu.Lock()
	b.pages[page] = recipe
	b.mu.Unlock()
}

// UnregisterPage removes a page association from the bridge.
func (b *Bridge) UnregisterPage(page *mygo.Page) {
	if page == nil {
		return
	}
	b.mu.Lock()
	delete(b.pages, page)
	b.mu.Unlock()
}

func (b *Bridge) recipeFor(ctx context.Context) (*Recipe, error) {
	page := mygo.CallerPage(ctx)
	if page == nil {
		return nil, errors.New("recipes: caller page unavailable")
	}
	b.mu.RLock()
	r := b.pages[page]
	b.mu.RUnlock()
	if r == nil {
		return nil, errors.New("recipes: no recipe registered for this page")
	}
	return r, nil
}

// HTTP performs an allowlisted HTTPS request and injects manifest secrets in Go.
func (b *Bridge) HTTP(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return HTTPResponse{}, err
	}
	return b.DoHTTP(ctx, r, req)
}

// DoHTTP executes an allowlisted HTTPS request on behalf of r.
func (b *Bridge) DoHTTP(ctx context.Context, r *Recipe, req HTTPRequest) (HTTPResponse, error) {
	if r == nil {
		return HTTPResponse{}, errors.New("recipes: nil recipe")
	}
	parsed, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("recipes: invalid url: %w", err)
	}
	if parsed.Scheme != "https" {
		return HTTPResponse{}, errors.New("recipes: only https urls are allowed")
	}
	host := strings.ToLower(parsed.Hostname())
	if !r.HostAllowed(host) {
		return HTTPResponse{}, fmt.Errorf("recipes: host %q is not allowlisted", host)
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
	default:
		return HTTPResponse{}, fmt.Errorf("recipes: unsupported method %q", method)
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
		return HTTPResponse{}, fmt.Errorf("recipes: response exceeds %d bytes", maxResponseBytes)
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

func (b *Bridge) httpClient(r *Recipe) *http.Client {
	base := b.client
	if base == nil {
		base = &http.Client{Timeout: httpTimeout}
	}
	c := *base
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("recipes: too many redirects")
		}
		if next.URL.Scheme != "https" || !r.HostAllowed(next.URL.Hostname()) {
			return fmt.Errorf("recipes: redirect to disallowed host %q", next.URL.Hostname())
		}
		return nil
	}
	return &c
}

func (b *Bridge) expandSecrets(r *Recipe, tmpl string) (string, error) {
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
			return "", fmt.Errorf("recipes: secret %q is not configured", name)
		}
		out = strings.ReplaceAll(out, placeholder, val)
	}
	if strings.Contains(out, "{{") {
		return "", errors.New("recipes: unresolved secret placeholder")
	}
	return out, nil
}

// SecretNames returns configured secret names for the caller recipe, never values.
func (b *Bridge) SecretNames(ctx context.Context) ([]string, error) {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return nil, err
	}
	return b.secrets.Keys(r.Manifest.ID)
}

// HasSecret reports whether a declared secret is configured for the caller recipe.
func (b *Bridge) HasSecret(ctx context.Context, name string) (bool, error) {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return false, err
	}
	if !r.SecretAllowed(name) {
		return false, fmt.Errorf("recipes: secret %q is not declared in manifest", name)
	}
	v, ok, err := b.secrets.Get(r.Manifest.ID, name)
	return ok && v != "", err
}

// SetSecret writes a declared secret value into Go storage for the caller recipe.
func (b *Bridge) SetSecret(ctx context.Context, name, value string) error {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return err
	}
	if !r.SecretAllowed(name) {
		return fmt.Errorf("recipes: secret %q is not declared in manifest", name)
	}
	return b.secrets.Set(r.Manifest.ID, name, value)
}

// DeleteSecret removes a declared secret value for the caller recipe.
func (b *Bridge) DeleteSecret(ctx context.Context, name string) error {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return err
	}
	if !r.SecretAllowed(name) {
		return fmt.Errorf("recipes: secret %q is not declared in manifest", name)
	}
	return b.secrets.Delete(r.Manifest.ID, name)
}

// StorageGet returns the stored string value for key, or empty string if missing.
func (b *Bridge) StorageGet(ctx context.Context, key string) (string, error) {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return "", err
	}
	v, _, err := b.storage.Get(r.Manifest.ID, key)
	return v, err
}

// StorageSet writes key=value into per-recipe storage.
func (b *Bridge) StorageSet(ctx context.Context, key, value string) error {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return err
	}
	return b.storage.Set(r.Manifest.ID, key, value)
}

// StorageDelete removes key from per-recipe storage.
func (b *Bridge) StorageDelete(ctx context.Context, key string) error {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return err
	}
	return b.storage.Delete(r.Manifest.ID, key)
}

// StorageKeys returns all sorted keys in per-recipe storage.
func (b *Bridge) StorageKeys(ctx context.Context) ([]string, error) {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return nil, err
	}
	return b.storage.Keys(r.Manifest.ID)
}

// SetBadge updates the caller service's unread badge count.
func (b *Bridge) SetBadge(ctx context.Context, count int) error {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return err
	}
	if count < 0 {
		count = 0
	}
	if b.onBadge != nil {
		b.onBadge(r.Manifest.ID, count)
	}
	return nil
}

// Notify displays a native desktop notification on behalf of the caller recipe.
func (b *Bridge) Notify(ctx context.Context, req NotifyRequest) error {
	r, err := b.recipeFor(ctx)
	if err != nil {
		return err
	}
	if b.onNotif != nil {
		b.onNotif(r.Manifest.ID, req)
	}
	return nil
}
