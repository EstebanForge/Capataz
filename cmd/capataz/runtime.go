package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	neturl "net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/mods"
	"github.com/EstebanForge/Capataz/internal/services"
)

// serviceView is the seam between the Service runtime and the webview engine.
// The MyGo adapter wraps *mygo.WebView; tests use a fake adapter.
type serviceView interface {
	Page() *mygo.Page
	Focus()
	Destroy()
	Native() ui.NativeWebView
}

type mygoView struct{ *mygo.WebView }

func (v mygoView) Native() ui.NativeWebView { return v.WebView }

type webViewFactory interface {
	NewWebView(opts mygo.WebViewOptions) (serviceView, error)
}

type windowViewFactory struct {
	win func() *mygo.Window
}

func (f windowViewFactory) NewWebView(opts mygo.WebViewOptions) (serviceView, error) {
	w := f.win()
	if w == nil {
		return nil, fmt.Errorf("runtime: window unavailable")
	}
	v, err := w.NewWebView(opts)
	if err != nil {
		return nil, err
	}
	return mygoView{v}, nil
}

type adblockGate interface {
	Pending(e *serviceEntry, globalEnabled bool) bool
	ContentRulesFor(e *serviceEntry, globalEnabled bool) []*mygo.ContentRules
	ReadyChan() chan struct{}
	MarkTimedOut(ready chan struct{})
}

type modBridge interface {
	RegisterToken(serviceID, token string, mod *mods.Mod)
	UnregisterToken(serviceID string)
	RegisterPage(page *mygo.Page, mod *mods.Mod)
	UnregisterPage(page *mygo.Page)
}

type popupContext struct {
	entry     *serviceEntry
	mod       *mods.Mod
	url       string
	authChain bool
}

type runtimeDeps struct {
	Views            webViewFactory
	Adblock          adblockGate
	Bridge           func() modBridge
	LoadMod          func(serviceID string) (*mods.Mod, error)
	GlobalPreload    func(serviceURL string) string
	Status           func(string)
	RunOnMain        func(func())
	Now              func() time.Time
	AdBlockEnabled   func() bool
	IdleSuspendMins  func() int
	ZoomPercent      func() int
	UserAgent        func() string
	OnActivated      func()
	OnUnreadChanged  func()
	OnNavigated      func()
	OnUnloaded       func(serviceID string)
	OpenExternal     func(string)
	ParentWindow     func() *mygo.Window
	CanLoad          func() bool
	SyncHiddenResize func(view serviceView)
}

// serviceRuntime is the deep module that owns Service state: entries, the
// lifecycle FSM, view ownership, pending loads, suspend/resume, and activity.
type serviceRuntime struct {
	mu           sync.Mutex
	entries      []*serviceEntry
	byID         map[string]*serviceEntry
	loading      map[*serviceEntry]bool
	resizeGen    uint64
	railEntries  *ui.Signal[[]*serviceEntry]
	loaded       *ui.Signal[[]*serviceEntry]
	activeID     *ui.Signal[string]
	lastExternal map[string]time.Time
	idleTimer    *time.Timer
	idleStopped  bool
	popups       map[*mygo.Window]*serviceEntry
	pendingPopup *popupContext
	deps         runtimeDeps
}

func newServiceRuntime(specs []services.Spec, deps runtimeDeps) *serviceRuntime {
	if deps.RunOnMain == nil {
		deps.RunOnMain = mygo.RunOnMain
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Status == nil {
		deps.Status = func(string) {}
	}
	if deps.AdBlockEnabled == nil {
		deps.AdBlockEnabled = func() bool { return false }
	}
	if deps.IdleSuspendMins == nil {
		deps.IdleSuspendMins = func() int { return 0 }
	}
	if deps.ZoomPercent == nil {
		deps.ZoomPercent = func() int { return services.DefaultZoomPercent }
	}
	if deps.UserAgent == nil {
		deps.UserAgent = func() string { return "" }
	}
	if deps.LoadMod == nil {
		deps.LoadMod = mods.LoadForService
	}
	rt := &serviceRuntime{
		byID:         make(map[string]*serviceEntry, len(specs)),
		loading:      make(map[*serviceEntry]bool),
		loaded:       ui.NewSignalFunc[[]*serviceEntry](nil, nil),
		lastExternal: make(map[string]time.Time),
		popups:       make(map[*mygo.Window]*serviceEntry),
		deps:         deps,
	}
	entries := make([]*serviceEntry, 0, len(specs))
	for _, spec := range specs {
		entries = append(entries, rt.Add(spec))
	}
	rt.entries = entries
	rt.railEntries = ui.NewSignalFunc(append([]*serviceEntry(nil), entries...), nil)
	activeID := ""
	for _, e := range entries {
		if !e.spec.Disabled {
			activeID = e.spec.ID
			break
		}
	}
	rt.activeID = ui.NewSignal(activeID)
	rt.recomputeQuickSlots()
	return rt
}

func (r *serviceRuntime) RailEntries() func() []*serviceEntry { return r.railEntries.Get }
func (r *serviceRuntime) RailSnapshot() []*serviceEntry       { return r.railEntries.Peek() }
func (r *serviceRuntime) Loaded() func() []*serviceEntry      { return r.loaded.Get }
func (r *serviceRuntime) ActiveID() ui.Reader[string]         { return r.activeID }
func (r *serviceRuntime) SetActiveID(id string)               { r.activeID.Set(id) }

func (r *serviceRuntime) RevokeToken(id string) {
	if b := r.bridge(); b != nil {
		b.UnregisterToken(id)
	}
}

func (r *serviceRuntime) SetUnread(serviceID string, count int) {
	e := r.ByID(serviceID)
	if e == nil {
		return
	}
	e.unread.Set(count)
	r.TouchActivity(e, r.deps.Now())
	r.scheduleIdle()
	if r.deps.OnUnreadChanged != nil {
		r.deps.OnUnreadChanged()
	}
}

// UpdateSpec follows the main-thread ownership rule and refreshes the
// reactive name and disabled signals.
func (r *serviceRuntime) UpdateSpec(e *serviceEntry, spec services.Spec) {
	if e == nil {
		return
	}
	if spec.Disabled || e.spec.ResolvedURL() != spec.ResolvedURL() || e.spec.UserAgent != spec.UserAgent || e.spec.ModDisabled != spec.ModDisabled {
		r.mu.Lock()
		e.sessionState = nil
		r.mu.Unlock()
	}
	if spec.Disabled && e.lifecycle.State() == serviceSuspended && !r.HasView(e) {
		e.applyLifecycle(eventServiceUnloaded)
	}
	e.spec = spec
	e.origin = services.NewOriginMatcher(spec)
	e.name.Set(spec.Name)
	e.disabled.Set(spec.Disabled)
	e.configError.Set(missingOptionsMessage(spec))
	r.recomputeQuickSlots()
	r.scheduleIdle()
}

func (r *serviceRuntime) recomputeQuickSlots() {
	r.mu.Lock()
	entries := append([]*serviceEntry(nil), r.entries...)
	r.mu.Unlock()
	n := 0
	for _, e := range entries {
		if e == nil {
			continue
		}
		slot := 0
		if !e.spec.Disabled {
			n++
			if n <= 10 {
				slot = n
			}
		}
		if e.quick != nil {
			e.quick.Set(slot)
		}
	}
}

func (e *serviceEntry) originMatcher() *services.OriginMatcher {
	if e == nil {
		return nil
	}
	if e.origin != nil {
		return e.origin
	}
	return services.NewOriginMatcher(e.spec)
}

func (r *serviceRuntime) NativeView(e *serviceEntry) ui.NativeWebView {
	if v := r.View(e); v != nil {
		return v.Native()
	}
	return nil
}

// missingOptionsMessage explains why a Service URL cannot resolve, or returns
// "" when every placeholder has a value.
func missingOptionsMessage(spec services.Spec) string {
	missing := spec.MissingOptions()
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("%s needs the %s option in services.json", spec.Name, strings.Join(missing, ", "))
}

func (r *serviceRuntime) EnsureLoaded(e *serviceEntry) {
	if e == nil || r.deps.Views == nil {
		return
	}
	if r.deps.CanLoad != nil && !r.deps.CanLoad() {
		return
	}
	if r.HasView(e) {
		return
	}
	if e.lifecycle.State() == serviceSuspended {
		e.applyLifecycle(eventServiceUnloaded)
	}

	if r.deps.Adblock != nil && r.deps.Adblock.Pending(e, r.deps.AdBlockEnabled()) {
		if !r.beginLoading(e) {
			return
		}
		e.applyLifecycle(eventAdBlockWaitStarted)
		readyCh := r.deps.Adblock.ReadyChan()
		go func() {
			select {
			case <-readyCh:
			case <-time.After(10 * time.Second):
				r.deps.Adblock.MarkTimedOut(readyCh)
			}
			r.deps.RunOnMain(func() {
				r.endLoading(e)
				if r.ByID(e.spec.ID) != e {
					return
				}
				if e.spec.Disabled {
					e.applyLifecycle(eventServiceUnloaded)
					return
				}
				r.EnsureLoaded(e)
			})
		}()
		return
	}

	url := e.spec.ResolvedURL()
	if url == "" {
		msg := missingOptionsMessage(e.spec)
		if msg == "" {
			msg = fmt.Sprintf("%s needs service options in services.json", e.spec.Name)
		}
		log.Printf("service=%s event=missing_options", e.spec.ID)
		r.deps.Status(msg)
		e.applyLifecycle(eventServiceUnloaded)
		return
	}

	r.mu.Lock()
	sessionState := e.sessionState
	r.mu.Unlock()
	pageOpts := mygo.PageOptions{
		Session:              e.session,
		UserAgent:            e.spec.EffectiveUserAgent(r.deps.UserAgent()),
		ZoomFactor:           r.zoomFactor(e),
		DevTools:             mygo.DevToolsEnabled,
		BackgroundThrottling: mygo.ThrottlingOn,
		SessionState:         sessionState,
	}
	origin := serviceOrigin(url)
	if origin != "" {
		pageOpts.TrustedOrigins = []string{origin}
	}
	preload := ""
	if runtime.GOOS != "darwin" {
		preload = quickSwitchPreload
	}
	if origin != "" && permissionGrantedWith(e.originMatcher(), origin, []mygo.Permission{mygo.PermissionNotifications}) {
		preload += "\n" + buildNotificationPreload(origin)
	}
	var mod *mods.Mod
	if !e.spec.ModDisabled {
		var modErr error
		mod, modErr = r.deps.LoadMod(e.spec.ID)
		if modErr != nil {
			log.Printf("service=%s event=mod_error err=%v", e.spec.ID, modErr)
			r.deps.Status(fmt.Sprintf("%s mod error: %v", e.spec.Name, modErr))
		}
		if mod != nil && origin != "" {
			if modPreload := mod.BuildPreloadScript(); modPreload != "" {
				preload += "\n" + modPreload
				if b := r.bridge(); b != nil {
					b.RegisterToken(e.spec.ID, mod.Token(), mod)
				}
			}
		}
	}
	if r.deps.GlobalPreload != nil {
		if globalPreload := r.deps.GlobalPreload(url); globalPreload != "" {
			preload += "\n" + globalPreload
		}
	}
	pageOpts.PreloadScript = preload
	if r.deps.Adblock != nil {
		pageOpts.ContentRules = r.deps.Adblock.ContentRulesFor(e, r.deps.AdBlockEnabled())
	}

	view, err := r.deps.Views.NewWebView(mygo.WebViewOptions{
		URL:  url,
		Page: pageOpts,
	})
	if err != nil {
		msg := fmt.Sprintf("Failed to load %s: %v", e.spec.Name, err)
		log.Print(msg)
		r.deps.Status(msg)
		e.applyLifecycle(eventServiceUnloaded)
		return
	}

	r.mu.Lock()
	e.sessionState = nil
	r.mu.Unlock()
	page := view.Page()
	if page != nil {
		r.wirePage(e, page, mod)
	}
	r.setView(e, view)
	e.adblockOn = e.spec.EffectiveAdBlock(r.deps.AdBlockEnabled())
	r.TouchActivity(e, r.deps.Now())
	e.applyLifecycle(eventWebViewCreated)
	r.markLoaded(e)
	r.scheduleIdle()
	r.deps.Status(fmt.Sprintf("Loaded %s (session %s)", e.spec.Name, e.spec.SessionName()))
	log.Printf("service=%s session=%s event=loaded url=%s", e.spec.ID, e.spec.SessionName(), url)
}

func (r *serviceRuntime) bridge() modBridge {
	if r.deps.Bridge == nil {
		return nil
	}
	return r.deps.Bridge()
}

func (r *serviceRuntime) wirePage(e *serviceEntry, page *mygo.Page, mod *mods.Mod) {
	if b := r.bridge(); mod != nil && b != nil {
		b.RegisterPage(page, mod)
		log.Printf("service=%s event=mod_loaded id=%s version=%s", e.spec.ID, mod.Manifest.ID, mod.Manifest.Version)
	}
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		r.mu.Lock()
		authChain := e.authChain
		r.mu.Unlock()
		return r.handleWindowOpen(e, mod, page, req, e.url.Peek(), authChain, false, func() {
			r.mu.Lock()
			e.authChain = true
			r.mu.Unlock()
		})
	})
	page.OnWillNavigate(func(ev *mygo.NavigateEvent) {
		if isAuthURL(ev.URL) {
			r.mu.Lock()
			e.authChain = true
			r.mu.Unlock()
		}
		r.mu.Lock()
		authChain := e.authChain
		r.mu.Unlock()
		r.handleWillNavigate(e, mod, ev, e.url.Peek(), authChain, false)
	})
	page.SetPermissionHandler(func(req mygo.PermissionRequest) bool {
		grant := permissionGrantedWith(e.originMatcher(), req.Origin, req.Permissions)
		log.Printf("service=%s event=permission origin=%s kinds=%v granted=%v", e.spec.ID, req.Origin, req.Permissions, grant)
		r.deps.Status(fmt.Sprintf("%s permission %v from %s: %v", e.spec.Name, req.Permissions, req.Origin, grant))
		return grant
	})
	page.OnPageTitleUpdated(func(ev *mygo.TitleEvent) {
		e.title.Set(ev.Title)
		count := services.ParseUnreadCount(ev.Title)
		if count != e.unread.Peek() {
			e.unread.Set(count)
			r.TouchActivity(e, r.deps.Now())
			r.scheduleIdle()
			if r.deps.OnUnreadChanged != nil {
				r.deps.OnUnreadChanged()
			}
		}
	})
	page.OnDidNavigate(func(u string) {
		prev := e.url.Peek()
		e.url.Set(u)
		r.mu.Lock()
		e.authChain = nextAuthChain(e.authChain, prev, u, e.spec.InAppAllowed(u))
		r.mu.Unlock()
		if r.deps.OnNavigated != nil {
			r.deps.OnNavigated()
		}
	})
	page.OnDidFinishLoad(func() {
		e.pid.Set(page.ProcessID())
		r.RefreshServiceRSS(e)
		log.Printf("service=%s event=finish_load pid=%d gpu_pid=%d ua=%q", e.spec.ID, page.ProcessID(), page.GPUProcessID(), page.UserAgent())
	})
	page.OnDidFailLoad(func(err *mygo.LoadError) {
		msg := fmt.Sprintf("%s load error: %v", e.spec.Name, err)
		log.Printf("service=%s event=fail_load err=%v", e.spec.ID, err)
		r.deps.Status(msg)
	})
	page.OnRenderProcessGone(func(reason string) {
		e.applyLifecycle(eventRendererExited)
		msg := fmt.Sprintf("%s renderer exited (%s) — click Reload to recover", e.spec.Name, reason)
		log.Printf("service=%s event=renderer_gone reason=%s", e.spec.ID, reason)
		r.deps.Status(msg)
	})
	page.OnAudibleChanged(func(audible bool) {
		e.audible.Set(audible)
		r.TouchActivity(e, r.deps.Now())
		r.scheduleIdle()
	})
	page.OnCaptureStateChanged(func(kind mygo.CaptureKind, state mygo.CaptureState) {
		log.Printf("service=%s event=capture kind=%v state=%v", e.spec.ID, kind, state)
	})
}

func securePermissionOrigin(rawURL string) bool {
	u, err := neturl.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func permissionGranted(spec services.Spec, origin string, perms []mygo.Permission) bool {
	return permissionGrantedWith(services.NewOriginMatcher(spec), origin, perms)
}

func permissionGrantedWith(matcher *services.OriginMatcher, origin string, perms []mygo.Permission) bool {
	if len(perms) == 0 || matcher == nil || !matcher.OriginAllowed(origin) || !securePermissionOrigin(origin) {
		return false
	}
	for _, perm := range perms {
		switch perm {
		case mygo.PermissionCamera, mygo.PermissionMicrophone, mygo.PermissionNotifications:
		default:
			return false
		}
	}
	return true
}

func (r *serviceRuntime) handleWindowOpen(e *serviceEntry, mod *mods.Mod, page *mygo.Page, req mygo.WindowOpenRequest, currentURL string, authChain bool, allowModHosts bool, markAuth func()) *mygo.WindowOptions {
	spec := e.spec
	action := decideNavigation(spec, mod, navigationRequest{
		URL:              req.URL,
		CurrentURL:       currentURL,
		UserInitiated:    req.UserInitiated,
		IsWindowOpen:     true,
		CanOpenAuthPopup: runtime.GOOS != "linux",
		AuthChain:        authChain,
		AllowModHosts:    allowModHosts,
		Matcher:          e.originMatcher(),
	})
	switch action {
	case navOpenPopup:
		w, h := req.Width, req.Height
		if w <= 0 {
			w = 560
		}
		if h <= 0 {
			h = 720
		}
		r.mu.Lock()
		r.pendingPopup = &popupContext{entry: e, mod: mod, url: req.URL, authChain: authChain || isAuthURL(req.URL)}
		r.mu.Unlock()
		return r.popupWindowOptions(e, w, h)
	case navLoadInPage:
		target := req.URL
		if isAuthURL(target) && markAuth != nil {
			markAuth()
		}
		r.deps.RunOnMain(func() {
			if err := page.LoadURL(target); err != nil {
				log.Printf("service=%s event=in_app_nav_error url=%s err=%v", spec.ID, target, err)
			}
		})
	case navOpenExternal:
		log.Printf("service=%s event=open_external source=window_open user_initiated=%v url=%s", spec.ID, req.UserInitiated, req.URL)
		r.openExternal(req.URL)
	case navIgnore:
		log.Printf("service=%s event=window_open_ignored user_initiated=%v url=%s", spec.ID, req.UserInitiated, req.URL)
	}
	return nil
}

func (r *serviceRuntime) zoomFactor(e *serviceEntry) float64 {
	if e == nil {
		return 1.0
	}
	return e.spec.EffectiveZoomFactor(r.deps.ZoomPercent())
}

// ApplyZoom pushes the effective zoom factor to every loaded Service page and
// its open popups without reloading them.
func (r *serviceRuntime) ApplyZoom() {
	r.mu.Lock()
	entries := append([]*serviceEntry(nil), r.entries...)
	r.mu.Unlock()
	for _, e := range entries {
		r.ApplyServiceZoom(e)
	}
}

// ApplyServiceZoom pushes e's effective zoom factor to its live page and open
// popups without reloading them.
func (r *serviceRuntime) ApplyServiceZoom(e *serviceEntry) {
	if e == nil {
		return
	}
	z := r.zoomFactor(e)
	if view := r.View(e); view != nil {
		if page := view.Page(); page != nil {
			page.SetZoomFactor(z)
		}
	}
	r.mu.Lock()
	var popups []*mygo.Window
	for w, owner := range r.popups {
		if owner == e {
			popups = append(popups, w)
		}
	}
	r.mu.Unlock()
	for _, w := range popups {
		if page := w.Page(); page != nil {
			page.SetZoomFactor(z)
		}
	}
}

func (r *serviceRuntime) popupWindowOptions(e *serviceEntry, w, h int) *mygo.WindowOptions {
	pageOpts := mygo.PageOptions{
		Session:    e.session,
		UserAgent:  e.spec.EffectiveUserAgent(r.deps.UserAgent()),
		ZoomFactor: r.zoomFactor(e),
	}
	if r.deps.Adblock != nil {
		pageOpts.ContentRules = r.deps.Adblock.ContentRulesFor(e, r.deps.AdBlockEnabled())
	}
	return &mygo.WindowOptions{
		Parent: r.parentWindow(),
		Title:  e.spec.Name,
		Width:  w,
		Height: h,
		Page:   pageOpts,
	}
}

func (r *serviceRuntime) AttachPopup(w *mygo.Window) {
	if w == nil {
		return
	}
	r.mu.Lock()
	pc := r.pendingPopup
	r.pendingPopup = nil
	if pc == nil {
		r.mu.Unlock()
		return
	}
	r.popups[w] = pc.entry
	r.mu.Unlock()
	page := w.Page()
	if page == nil {
		r.removePopup(w)
		return
	}
	currentURL := pc.url
	authChain := pc.authChain || isAuthURL(currentURL)
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		return r.handleWindowOpen(pc.entry, pc.mod, page, req, currentURL, authChain, true, func() {
			authChain = true
		})
	})
	page.OnWillNavigate(func(ev *mygo.NavigateEvent) {
		if isAuthURL(ev.URL) {
			authChain = true
		}
		r.handleWillNavigate(pc.entry, pc.mod, ev, currentURL, authChain, true)
	})
	page.OnDidNavigate(func(u string) {
		prev := currentURL
		currentURL = u
		authChain = nextAuthChain(authChain, prev, u, pc.entry.spec.InAppAllowed(u))
	})
	page.SetPermissionHandler(func(req mygo.PermissionRequest) bool {
		grant := permissionGrantedWith(pc.entry.originMatcher(), req.Origin, req.Permissions)
		log.Printf("service=%s event=permission source=popup origin=%s kinds=%v granted=%v", pc.entry.spec.ID, req.Origin, req.Permissions, grant)
		return grant
	})
	w.OnClose(func(*mygo.CloseEvent) { r.removePopup(w) })
}

func (r *serviceRuntime) removePopup(w *mygo.Window) {
	r.mu.Lock()
	delete(r.popups, w)
	r.mu.Unlock()
}

func (r *serviceRuntime) closePopups(e *serviceEntry) {
	if e == nil {
		return
	}
	r.mu.Lock()
	var toClose []*mygo.Window
	for w, owner := range r.popups {
		if owner == e {
			toClose = append(toClose, w)
			delete(r.popups, w)
		}
	}
	r.mu.Unlock()
	for _, w := range toClose {
		if w != nil && !w.IsDestroyed() {
			w.Destroy()
		}
	}
}

func (r *serviceRuntime) handleWillNavigate(e *serviceEntry, mod *mods.Mod, ev *mygo.NavigateEvent, currentURL string, authChain bool, allowModHosts bool) {
	if ev == nil || e == nil {
		return
	}
	if decideNavigation(e.spec, mod, navigationRequest{
		URL:           ev.URL,
		CurrentURL:    currentURL,
		UserInitiated: ev.UserInitiated,
		AuthChain:     authChain,
		AllowModHosts: allowModHosts,
		Matcher:       e.originMatcher(),
	}) != navOpenExternal {
		return
	}
	ev.PreventDefault()
	log.Printf("service=%s event=open_external source=will_navigate user_initiated=%v url=%s", e.spec.ID, ev.UserInitiated, ev.URL)
	r.openExternal(ev.URL)
}

func (r *serviceRuntime) openExternal(target string) {
	if r.deps.OpenExternal == nil || target == "" {
		return
	}
	now := r.deps.Now()
	r.mu.Lock()
	for k, t := range r.lastExternal {
		if now.Sub(t) >= time.Second {
			delete(r.lastExternal, k)
		}
	}
	if last, ok := r.lastExternal[target]; ok && now.Sub(last) < time.Second {
		r.mu.Unlock()
		return
	}
	if len(r.lastExternal) >= 512 {
		r.lastExternal = make(map[string]time.Time)
	}
	r.lastExternal[target] = now
	r.mu.Unlock()
	go func() { r.deps.OpenExternal(target) }()
}

func (r *serviceRuntime) parentWindow() *mygo.Window {
	if r.deps.ParentWindow == nil {
		return nil
	}
	return r.deps.ParentWindow()
}

func (r *serviceRuntime) Unload(e *serviceEntry) {
	if e == nil {
		return
	}
	r.closePopups(e)
	view := r.takeView(e)
	var page *mygo.Page
	if view != nil {
		page = view.Page()
	}
	if b := r.bridge(); b != nil {
		b.UnregisterToken(e.spec.ID)
		if page != nil {
			b.UnregisterPage(page)
		}
	}
	if r.deps.OnUnloaded != nil {
		r.deps.OnUnloaded(e.spec.ID)
	}
	r.markUnloaded(e)
	r.mu.Lock()
	e.sessionState = nil
	r.mu.Unlock()
	e.pid.Set(0)
	e.rssKB.Set(0)
	e.audible.Set(false)
	e.adblockOn = false
	e.applyLifecycle(eventServiceUnloaded)
	if view != nil {
		view.Destroy()
	}
	r.scheduleIdle()
}

func (r *serviceRuntime) Activate(e *serviceEntry) {
	if e == nil {
		return
	}
	now := r.deps.Now()
	if prev := r.activePeek(); prev != nil && prev != e {
		r.TouchActivity(prev, now)
		if pv := r.View(prev); pv != nil && pv.Page() != nil {
			pv.Page().SetMemoryTarget(mygo.MemoryLow)
		}
	}
	r.activeID.Set(e.spec.ID)
	r.TouchActivity(e, now)
	if r.deps.OnActivated != nil {
		r.deps.OnActivated()
	}
	if e.lifecycle.State() == serviceCrashed {
		r.Unload(e)
	}
	r.EnsureLoaded(e)
	view := r.View(e)
	if view != nil && e.lifecycle.State() == serviceSuspended {
		view.Page().Resume()
		e.applyLifecycle(eventServiceResumed)
		r.deps.Status("Resumed " + e.spec.Name)
	}
	if view != nil {
		if view.Page() != nil {
			view.Page().SetMemoryTarget(mygo.MemoryNormal)
		}
		if r.consumeStaleResize(e) && r.deps.SyncHiddenResize != nil {
			r.deps.SyncHiddenResize(view)
		}
		view.Focus()
		r.RefreshServiceRSS(e)
	}
	r.scheduleIdle()
}

func (r *serviceRuntime) NoteWindowResized() {
	active := r.activePeek()
	r.mu.Lock()
	r.resizeGen++
	if active != nil {
		active.layoutGen = r.resizeGen
	}
	r.mu.Unlock()
}

func (r *serviceRuntime) consumeStaleResize(e *serviceEntry) bool {
	if e == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.layoutGen == r.resizeGen {
		return false
	}
	e.layoutGen = r.resizeGen
	return true
}

// syncHiddenWebViewResize nudges WebKitGTK on Linux when a hidden Service
// becomes visible after a window resize, forcing WebKit to relayout and
// repaint its viewport tiles at the new dimensions.
var (
	zoomNudgeMu     sync.Mutex
	zoomNudgeActive = map[*mygo.WebView]bool{}
)

func zoomMatches(current, expected float64) bool {
	return math.Abs(current-expected) <= 1e-6
}

func syncHiddenWebViewResize(wv *mygo.WebView) {
	if runtime.GOOS != "linux" || wv == nil || wv.IsDestroyed() {
		return
	}
	zoomNudgeMu.Lock()
	if zoomNudgeActive[wv] {
		zoomNudgeMu.Unlock()
		return
	}
	zoomNudgeActive[wv] = true
	zoomNudgeMu.Unlock()
	finish := func() {
		zoomNudgeMu.Lock()
		delete(zoomNudgeActive, wv)
		zoomNudgeMu.Unlock()
	}
	time.AfterFunc(30*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if wv.IsDestroyed() {
				finish()
				return
			}
			page := wv.Page()
			if page == nil {
				finish()
				return
			}
			base := page.ZoomFactor()
			if base <= 0 {
				base = 1.0
			}
			nudged := base * 1.001
			page.SetZoomFactor(nudged)
			time.AfterFunc(30*time.Millisecond, func() {
				mygo.RunOnMain(func() {
					defer finish()
					if !wv.IsDestroyed() && zoomMatches(page.ZoomFactor(), nudged) {
						page.SetZoomFactor(base)
					}
				})
			})
		})
	})
}

func (r *serviceRuntime) CanNav(fn func(*mygo.Page) bool) bool {
	e := r.activePeek()
	view := r.View(e)
	return e != nil && view != nil && fn(view.Page())
}

func (r *serviceRuntime) DoActive(fn func(*mygo.Page)) {
	e := r.activePeek()
	if view := r.View(e); view != nil {
		fn(view.Page())
	}
}

func (r *serviceRuntime) activePeek() *serviceEntry {
	return r.ByID(r.activeID.Peek())
}

func (r *serviceRuntime) ActivePeek() *serviceEntry { return r.activePeek() }

// FallbackActive switches to the next Service after the active one is removed
// or disabled, without leaving the current panel or focusing the page.
func (r *serviceRuntime) FallbackActive(next *serviceEntry) {
	if next == nil {
		r.activeID.Set("")
		return
	}
	now := r.deps.Now()
	r.activeID.Set(next.spec.ID)
	r.TouchActivity(next, now)
	if next.lifecycle.State() == serviceCrashed {
		r.Unload(next)
	}
	r.EnsureLoaded(next)
	r.scheduleIdle()
}

func (r *serviceRuntime) ReloadActive() {
	e := r.activePeek()
	if e == nil {
		return
	}
	view := r.View(e)
	if e.lifecycle.State() == serviceCrashed || view == nil {
		r.Unload(e)
		r.EnsureLoaded(e)
		if v := r.View(e); v != nil {
			v.Focus()
		}
		return
	}
	view.Page().Reload()
}

func (r *serviceRuntime) ToggleSuspend(e *serviceEntry) {
	if e == nil {
		return
	}
	if e.lifecycle.State() == serviceSuspended && !r.HasView(e) {
		r.EnsureLoaded(e)
		if view := r.View(e); view != nil {
			view.Focus()
			r.TouchActivity(e, r.deps.Now())
			r.deps.Status("Resumed " + e.spec.Name)
			log.Printf("service=%s event=resumed", e.spec.ID)
		} else if e.lifecycle.State() == serviceWaitingAdBlock {
			r.deps.Status("Resuming " + e.spec.Name)
		}
		r.scheduleIdle()
		return
	}
	view := r.View(e)
	if view == nil {
		return
	}
	page := view.Page()
	if page == nil {
		return
	}
	if page.IsSuspended() || e.lifecycle.State() == serviceSuspended {
		page.Resume()
		if e.lifecycle.State() == serviceSuspended {
			e.applyLifecycle(eventServiceResumed)
		}
		r.TouchActivity(e, r.deps.Now())
		r.deps.Status("Resumed " + e.spec.Name)
		log.Printf("service=%s event=resumed", e.spec.ID)
		r.scheduleIdle()
		return
	}
	if runtime.GOOS != "windows" {
		if r.hibernate(e, view) {
			r.deps.Status("Suspended " + e.spec.Name)
			log.Printf("service=%s event=hibernated", e.spec.ID)
		} else {
			msg := fmt.Sprintf("Suspend %s failed", e.spec.Name)
			r.deps.Status(msg)
		}
		r.scheduleIdle()
		return
	}
	page.Suspend(func(err error) {
		if err != nil {
			if errors.Is(err, errors.ErrUnsupported) {
				if r.hibernate(e, view) {
					r.deps.Status("Suspended " + e.spec.Name)
					log.Printf("service=%s event=hibernated", e.spec.ID)
				} else {
					msg := fmt.Sprintf("Suspend %s failed: %v", e.spec.Name, err)
					log.Print(msg)
					r.deps.Status(msg)
				}
				r.scheduleIdle()
				return
			}
			msg := fmt.Sprintf("Suspend %s failed: %v", e.spec.Name, err)
			log.Print(msg)
			r.deps.Status(msg)
			return
		}
		e.applyLifecycle(eventServiceSuspended)
		r.deps.Status("Suspended " + e.spec.Name)
		log.Printf("service=%s event=suspended", e.spec.ID)
		r.scheduleIdle()
	})
}

// hibernate saves the page's session state and destroys its WebView, freeing
// the renderer process and all page memory while preserving session data.
func (r *serviceRuntime) hibernate(e *serviceEntry, view serviceView) bool {
	if e == nil || view == nil || view.Page() == nil {
		return false
	}
	if e.lifecycle.State() != serviceActive {
		return false
	}
	state, err := view.Page().SessionState()
	if err != nil {
		log.Printf("service=%s event=hibernate_state_error err=%v", e.spec.ID, err)
		return false
	}
	r.mu.Lock()
	if e.view != view {
		r.mu.Unlock()
		return false
	}
	e.sessionState = append([]byte(nil), state...)
	r.mu.Unlock()
	r.closePopups(e)
	if r.takeView(e) != view {
		return false
	}
	page := view.Page()
	if b := r.bridge(); b != nil {
		b.UnregisterToken(e.spec.ID)
		if page != nil {
			b.UnregisterPage(page)
		}
	}
	if r.deps.OnUnloaded != nil {
		r.deps.OnUnloaded(e.spec.ID)
	}
	r.markUnloaded(e)
	e.pid.Set(0)
	e.rssKB.Set(0)
	e.audible.Set(false)
	e.adblockOn = false
	e.applyLifecycle(eventServiceSuspended)
	view.Destroy()
	r.scheduleIdle()
	return true
}

func (r *serviceRuntime) ToggleMute(e *serviceEntry) {
	view := r.View(e)
	if e == nil || view == nil {
		return
	}
	next := !e.muted.Peek()
	view.Page().SetAudioMuted(next)
	e.muted.Set(next)
}

func (r *serviceRuntime) TouchActivity(e *serviceEntry, now time.Time) {
	if e == nil {
		return
	}
	r.mu.Lock()
	e.lastActiveAt = now
	e.suspendFailed = false
	r.mu.Unlock()
}

func (r *serviceRuntime) IdleSuspendCandidates(now time.Time, idleMinutes int) []*serviceEntry {
	activeID := r.activeID.Peek()
	entries := r.Snapshot()
	var candidates []*serviceEntry
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range entries {
		if due, ok := idleDue(e, activeID, idleMinutes); ok && !now.Before(due) {
			candidates = append(candidates, e)
		}
	}
	return candidates
}

// idleDue reports when e becomes due for idle suspension, and whether it is
// eligible at all. The caller holds r.mu.
func idleDue(e *serviceEntry, activeID string, idleMinutes int) (time.Time, bool) {
	if e == nil || e.spec.ID == activeID || e.view == nil || e.suspendPending || e.suspendFailed {
		return time.Time{}, false
	}
	if e.lifecycle.State() != serviceActive || e.audible.Peek() || e.lastActiveAt.IsZero() {
		return time.Time{}, false
	}
	mins := min(e.spec.EffectiveAutoSuspendMinutes(idleMinutes), services.MaxIdleSuspendMinutes)
	if mins <= 0 {
		return time.Time{}, false
	}
	return e.lastActiveAt.Add(time.Duration(mins) * time.Minute), true
}

func (r *serviceRuntime) RefreshServiceRSS(e *serviceEntry) {
	if e == nil {
		return
	}
	pid := e.pid.Peek()
	if pid <= 0 {
		return
	}
	if kb, ok := services.ProcessRSSKB(pid); ok {
		e.rssKB.Set(kb)
	}
}

func (r *serviceRuntime) RefreshActiveRSS() {
	r.RefreshServiceRSS(r.activePeek())
}

func (r *serviceRuntime) LowMemory() {
	activeID := r.activeID.Peek()
	for _, e := range r.Snapshot() {
		if e == nil || e.spec.ID == activeID {
			continue
		}
		if view := r.View(e); view != nil && view.Page() != nil {
			view.Page().SetMemoryTarget(mygo.MemoryLow)
		}
	}
}

func idleDelay(now, earliest time.Time) time.Duration {
	d := earliest.Sub(now)
	if d < 0 {
		return 0
	}
	return d
}

func (r *serviceRuntime) scheduleIdle() {
	r.mu.Lock()
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	if r.idleStopped {
		r.mu.Unlock()
		return
	}
	idleMinutes := r.deps.IdleSuspendMins()
	activeID := r.activeID.Peek()
	var earliest time.Time
	for _, e := range r.entries {
		due, ok := idleDue(e, activeID, idleMinutes)
		if ok && (earliest.IsZero() || due.Before(earliest)) {
			earliest = due
		}
	}
	if earliest.IsZero() {
		r.mu.Unlock()
		return
	}
	delay := idleDelay(r.deps.Now(), earliest)
	r.idleTimer = time.AfterFunc(delay, func() {
		r.deps.RunOnMain(func() { r.checkIdleDue(r.deps.Now()) })
	})
	r.mu.Unlock()
}

func (r *serviceRuntime) RescheduleIdle() { r.scheduleIdle() }

func (r *serviceRuntime) StopIdleTimer() {
	r.mu.Lock()
	r.idleStopped = true
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	r.mu.Unlock()
}

func (r *serviceRuntime) checkIdleDue(now time.Time) {
	r.mu.Lock()
	stopped := r.idleStopped
	r.mu.Unlock()
	if stopped {
		return
	}
	for _, e := range r.IdleSuspendCandidates(now, r.deps.IdleSuspendMins()) {
		entry := e
		view := r.View(entry)
		if view == nil || !r.beginSuspend(entry) {
			continue
		}
		if view.Page() == nil {
			r.mu.Lock()
			entry.suspendFailed = true
			r.mu.Unlock()
			r.endSuspend(entry)
			continue
		}
		if runtime.GOOS != "windows" {
			r.endSuspend(entry)
			if r.activeID.Peek() == entry.spec.ID {
				r.scheduleIdle()
				continue
			}
			if r.hibernate(entry, view) {
				log.Printf("service=%s event=idle_hibernated", entry.spec.ID)
			} else {
				r.mu.Lock()
				entry.suspendFailed = true
				r.mu.Unlock()
				log.Printf("service=%s event=idle_hibernate_failed", entry.spec.ID)
				r.scheduleIdle()
			}
			continue
		}
		view.Page().Suspend(func(err error) {
			finish := func() {
				r.endSuspend(entry)
				r.scheduleIdle()
			}
			if r.View(entry) != view {
				finish()
				return
			}
			if err != nil {
				if errors.Is(err, errors.ErrUnsupported) {
					if r.activeID.Peek() == entry.spec.ID {
						view.Page().Resume()
						finish()
						return
					}
					r.endSuspend(entry)
					if r.hibernate(entry, view) {
						log.Printf("service=%s event=idle_hibernated", entry.spec.ID)
					} else {
						r.mu.Lock()
						entry.suspendFailed = true
						r.mu.Unlock()
						log.Printf("service=%s event=idle_hibernate_failed", entry.spec.ID)
						r.scheduleIdle()
					}
					return
				}
				r.mu.Lock()
				entry.suspendFailed = true
				r.mu.Unlock()
				log.Printf("service=%s event=idle_suspend_failed err=%v", entry.spec.ID, err)
				finish()
				return
			}
			if r.activeID.Peek() == entry.spec.ID {
				view.Page().Resume()
				finish()
				return
			}
			entry.applyLifecycle(eventServiceSuspended)
			log.Printf("service=%s event=idle_suspended", entry.spec.ID)
			finish()
		})
	}
	r.scheduleIdle()
}

func (r *serviceRuntime) ReloadLoaded() {
	loaded := append([]*serviceEntry(nil), r.loaded.Peek()...)
	for _, e := range loaded {
		r.Unload(e)
	}
	for _, e := range loaded {
		if e.spec.Disabled {
			continue
		}
		r.EnsureLoaded(e)
		if view := r.View(e); view != nil && r.activeID.Peek() == e.spec.ID {
			view.Focus()
		}
	}
}

func (r *serviceRuntime) Add(spec services.Spec) *serviceEntry {
	entry := &serviceEntry{
		spec:        spec,
		origin:      services.NewOriginMatcher(spec),
		session:     mygo.NewSession(spec.SessionName()),
		icon:        ui.NewSignal[ui.ImageSource](nil),
		iconGray:    ui.NewSignal[ui.ImageSource](nil),
		title:       ui.NewSignal(spec.Name),
		name:        ui.NewSignal(spec.Name),
		disabled:    ui.NewSignal(spec.Disabled),
		configError: ui.NewSignal(missingOptionsMessage(spec)),
		url:         ui.NewSignal(spec.ResolvedURL()),
		unread:      ui.NewSignal(0),
		suspended:   ui.NewSignal(false),
		crashed:     ui.NewSignal(false),
		muted:       ui.NewSignal(false),
		audible:     ui.NewSignal(false),
		pid:         ui.NewSignal(0),
		rssKB:       ui.NewSignal(int64(0)),
		quick:       ui.NewSignal(0),
	}
	r.mu.Lock()
	r.byID[spec.ID] = entry
	r.mu.Unlock()
	return entry
}

func (r *serviceRuntime) ByID(id string) *serviceEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byID[id]
}

func (r *serviceRuntime) Active() *serviceEntry {
	return r.ByID(r.activeID.Get())
}

func (r *serviceRuntime) Snapshot() []*serviceEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*serviceEntry(nil), r.entries...)
}

func (r *serviceRuntime) ReplaceAll(list []*serviceEntry) {
	r.mu.Lock()
	r.entries = append([]*serviceEntry(nil), list...)
	r.mu.Unlock()
	r.railEntries.Set(append([]*serviceEntry(nil), list...))
	r.recomputeQuickSlots()
}

func (r *serviceRuntime) Delete(id string) {
	r.mu.Lock()
	delete(r.byID, id)
	r.mu.Unlock()
}

func (r *serviceRuntime) AllocID(base string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := base
	for i := 2; ; i++ {
		if _, exists := r.byID[id]; !exists {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

func (r *serviceRuntime) beginLoading(e *serviceEntry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil || r.loading[e] {
		return false
	}
	r.loading[e] = true
	return true
}

func (r *serviceRuntime) endLoading(e *serviceEntry) {
	r.mu.Lock()
	delete(r.loading, e)
	r.mu.Unlock()
}

func (r *serviceRuntime) setView(e *serviceEntry, view serviceView) {
	r.mu.Lock()
	e.view = view
	e.viewGen++
	e.layoutGen = r.resizeGen
	r.mu.Unlock()
}

func (r *serviceRuntime) takeView(e *serviceEntry) serviceView {
	r.mu.Lock()
	view := e.view
	e.view = nil
	e.viewGen++
	r.mu.Unlock()
	return view
}

func (r *serviceRuntime) HasView(e *serviceEntry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return e != nil && e.view != nil
}

func (r *serviceRuntime) beginSuspend(e *serviceEntry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil || e.suspendPending {
		return false
	}
	e.suspendPending = true
	return true
}

func (r *serviceRuntime) endSuspend(e *serviceEntry) {
	if e == nil {
		return
	}
	r.mu.Lock()
	e.suspendPending = false
	r.mu.Unlock()
}

func (r *serviceRuntime) View(e *serviceEntry) serviceView {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil {
		return nil
	}
	return e.view
}

func (r *serviceRuntime) EntryForPage(page *mygo.Page) *serviceEntry {
	if page == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		if e != nil && e.view != nil && e.view.Page() == page {
			return e
		}
	}
	return nil
}

func (r *serviceRuntime) ViewKey(e *serviceEntry) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil {
		return 0
	}
	return e.viewGen
}

func (r *serviceRuntime) markLoaded(e *serviceEntry) {
	r.loaded.Update(func(cur []*serviceEntry) []*serviceEntry {
		out := make([]*serviceEntry, len(cur)+1)
		copy(out, cur)
		out[len(cur)] = e
		return out
	})
}

func (r *serviceRuntime) markUnloaded(e *serviceEntry) {
	r.loaded.Update(func(cur []*serviceEntry) []*serviceEntry {
		out := make([]*serviceEntry, 0, len(cur))
		for _, item := range cur {
			if item.spec.ID != e.spec.ID {
				out = append(out, item)
			}
		}
		return out
	})
}
