package mods

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

const (
	httpTimeout      = 15 * time.Second
	maxResponseBytes = 2 << 20
	maxRequestBytes  = 1 << 20
	maxHeaderCount   = 64
	maxHeaderName    = 128
	maxHeaderValue   = 4096
	httpPerMinute    = 60
	notifyPerMinute  = 10
	badgePerMinute   = 30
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
	limits  *rateLimiter
	onBadge func(serviceID string, count int)
	onNotif func(serviceID string, req NotifyRequest)
}

type rateBucket struct {
	start time.Time
	count int
}

type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: map[string]*rateBucket{}}
}

func (l *rateLimiter) allow(key string, limit int, window time.Duration) bool {
	if l == nil {
		return true
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil || now.Sub(b.start) >= window {
		l.buckets[key] = &rateBucket{start: now, count: 1}
		return true
	}
	if b.count >= limit {
		return false
	}
	b.count++
	return true
}

// NewBridge creates a mod Bridge backed by secrets and storage stores.
func NewBridge(secrets, storage *Store, onBadge func(string, int), onNotif func(string, NotifyRequest)) *Bridge {
	return &Bridge{
		pages:   map[*mygo.Page]*Mod{},
		tokens:  map[string]*Mod{},
		svcTok:  map[string]string{},
		secrets: secrets,
		storage: storage,
		limits:  newRateLimiter(),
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

// modForToken returns the mod of the token when the calling page belongs to
// it. Both the token and the page owner must match.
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

// checkPageOwner requires the calling page to be registered to mod. A page
// with no registered owner is refused.
func (b *Bridge) checkPageOwner(page *mygo.Page, mod *Mod) (*Mod, error) {
	b.mu.RLock()
	owner := b.pages[page]
	b.mu.RUnlock()
	if owner == nil {
		return nil, errors.New("mods: no mod registered for this page")
	}
	if owner != mod {
		return nil, errors.New("mods: capability token of another mod")
	}
	return mod, nil
}

func (b *Bridge) logCall(mod *Mod, method, host string) {
	if mod == nil {
		return
	}
	if host == "" {
		log.Printf("mod=%s event=bridge_call method=%s", mod.Manifest.ID, method)
		return
	}
	log.Printf("mod=%s event=bridge_call method=%s host=%s", mod.Manifest.ID, method, host)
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
	if !r.PathAllowed(host, parsed.Path) {
		return HTTPResponse{}, fmt.Errorf("mods: path %q is not allowed for host %q", parsed.Path, host)
	}
	if strings.Contains(parsed.Path, "/../") || strings.HasSuffix(parsed.Path, "/..") {
		return HTTPResponse{}, errors.New("mods: path must not contain ..")
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !r.MethodAllowed(host, method) {
		return HTTPResponse{}, fmt.Errorf("mods: method %q is not allowed for host %q", method, host)
	}
	if len(req.Body) > maxRequestBytes {
		return HTTPResponse{}, fmt.Errorf("mods: request body exceeds %d bytes", maxRequestBytes)
	}
	if len(req.Headers) > maxHeaderCount {
		return HTTPResponse{}, fmt.Errorf("mods: too many headers (max %d)", maxHeaderCount)
	}
	if !b.limits.allow("http:"+r.Manifest.ID, httpPerMinute, time.Minute) {
		return HTTPResponse{}, errors.New("mods: http rate limit exceeded")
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
		if lower == "" || len(k) > maxHeaderName || len(v) > maxHeaderValue {
			return HTTPResponse{}, fmt.Errorf("mods: invalid header %q", k)
		}
		if isBlockedHeader(lower) {
			continue
		}
		if _, blocked := reserved[lower]; blocked {
			continue
		}
		outReq.Header.Set(k, v)
	}

	if hasInj {
		if err := b.applyInjections(r, host, outReq.Header); err != nil {
			return HTTPResponse{}, err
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

func isBlockedHeader(lower string) bool {
	switch lower {
	case "host", "content-length", "connection", "transfer-encoding", "upgrade",
		"proxy-authorization", "proxy-connection", "te", "trailer", "keep-alive":
		return true
	}
	return false
}

func (b *Bridge) applyInjections(r *Mod, host string, h http.Header) error {
	inj, ok := r.Manifest.InjectSecrets[host]
	if !ok {
		return nil
	}
	for k, tmpl := range inj.Headers {
		val, err := b.expandSecrets(r, tmpl)
		if err != nil {
			return err
		}
		h.Set(k, val)
	}
	return nil
}

func (b *Bridge) httpClient(r *Mod) *http.Client {
	base := b.client
	if base == nil {
		base = defaultHTTPClient()
	}
	c := *base
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("mods: too many redirects")
		}
		host := strings.ToLower(next.URL.Hostname())
		if next.URL.Scheme != "https" || !r.HostAllowed(host) {
			return fmt.Errorf("mods: redirect to disallowed host %q", next.URL.Hostname())
		}
		if !r.PathAllowed(host, next.URL.Path) {
			return fmt.Errorf("mods: redirect to disallowed path %q", next.URL.Path)
		}
		if !r.MethodAllowed(host, next.Method) {
			return fmt.Errorf("mods: redirect method %q is not allowed for host %q", next.Method, host)
		}
		for _, inj := range r.Manifest.InjectSecrets {
			for k := range inj.Headers {
				next.Header.Del(k)
			}
		}
		if len(via) > 0 && !strings.EqualFold(via[len(via)-1].URL.Hostname(), host) {
			next.Header.Del("Cookie")
			next.Header.Del("Authorization")
		}
		return b.applyInjections(r, host, next.Header)
	}
	return &c
}

func defaultHTTPClient() *http.Client {
	d := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   blockNonPublicIP,
	}
	return &http.Client{
		Timeout:   httpTimeout,
		Transport: &http.Transport{DialContext: d.DialContext},
	}
}

func blockNonPublicIP(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("mods: invalid address %q", address)
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return fmt.Errorf("mods: address %q is not allowed", ip)
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 0 || (v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) {
			return fmt.Errorf("mods: address %q is not allowed", ip)
		}
	}
	return nil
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

// HasSecret reports whether a declared secret of r is configured.
func (b *Bridge) HasSecret(r *Mod, name string) (bool, error) {
	if r == nil || !r.SecretAllowed(name) {
		return false, fmt.Errorf("mods: secret %q is not declared in manifest", name)
	}
	v, ok, err := b.secrets.Get(r.Manifest.ID, name)
	return ok && v != "", err
}

// SetSecret writes a declared secret value into Go storage for r. It is for
// the native Capataz panel, never exposed to page JavaScript.
func (b *Bridge) SetSecret(r *Mod, name, value string) error {
	if r == nil || !r.SecretAllowed(name) {
		return fmt.Errorf("mods: secret %q is not declared in manifest", name)
	}
	return b.secrets.Set(r.Manifest.ID, name, value)
}

// DeleteSecret removes a declared secret value of r. It is for the native
// Capataz panel, never exposed to page JavaScript.
func (b *Bridge) DeleteSecret(r *Mod, name string) error {
	if r == nil || !r.SecretAllowed(name) {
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
	if count > 9999 {
		count = 9999
	}
	if !b.limits.allow("badge:"+r.Manifest.ID, badgePerMinute, time.Minute) {
		return errors.New("mods: badge rate limit exceeded")
	}
	if b.onBadge != nil {
		b.onBadge(r.Manifest.ID, count)
	}
	return nil
}

// notify displays a native desktop notification on behalf of r.
func (b *Bridge) notify(r *Mod, req NotifyRequest) error {
	if !b.limits.allow("notify:"+r.Manifest.ID, notifyPerMinute, time.Minute) {
		return errors.New("mods: notify rate limit exceeded")
	}
	title := strings.TrimSpace(sanitizeText(req.Title, 120))
	body := strings.TrimSpace(sanitizeText(req.Body, 500))
	if title == "" {
		title = r.Manifest.Name
	} else {
		title = r.Manifest.Name + ": " + title
	}
	title = sanitizeText(title, 140)
	if b.onNotif != nil {
		b.onNotif(r.Manifest.ID, NotifyRequest{Title: title, Body: body})
	}
	return nil
}

func sanitizeText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 0x20 {
			return r
		}
		return -1
	}, s)
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}
