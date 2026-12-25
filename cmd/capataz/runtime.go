package main

import (
	"fmt"
	"log"
	"runtime"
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
	UserAgent        func() string
	OnActivated      func()
	OnUnreadChanged  func()
	OnNavigated      func()
	OpenExternal     func(string)
	ParentWindow     func() *mygo.Window
	CanLoad          func() bool
	SyncHiddenResize func(view serviceView)
}

// serviceRuntime is the deep module that owns Service state: entries, the
// lifecycle FSM, view ownership, pending loads, suspend/resume, and activity.
type serviceRuntime struct {
	mu          sync.Mutex
	entries     []*serviceEntry
	byID        map[string]*serviceEntry
	loading     map[*serviceEntry]bool
	resizeGen   uint64
	railEntries *ui.Signal[[]*serviceEntry]
	loaded      *ui.Signal[[]*serviceEntry]
	activeID    *ui.Signal[string]
	deps        runtimeDeps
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
	if deps.UserAgent == nil {
		deps.UserAgent = func() string { return "" }
	}
	if deps.LoadMod == nil {
		deps.LoadMod = mods.LoadForService
	}
	rt := &serviceRuntime{
		byID:    make(map[string]*serviceEntry, len(specs)),
		loading: make(map[*serviceEntry]bool),
		loaded:  ui.NewSignalFunc[[]*serviceEntry](nil, nil),
		deps:    deps,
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
	e.spec = spec
	e.name.Set(spec.Name)
	e.disabled.Set(spec.Disabled)
}

func (r *serviceRuntime) NativeView(e *serviceEntry) ui.NativeWebView {
	if v := r.View(e); v != nil {
		return v.Native()
	}
	return nil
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
		msg := fmt.Sprintf("%s needs service options in services.json", e.spec.Name)
		log.Printf("service=%s event=missing_options", e.spec.ID)
		r.deps.Status(msg)
		e.applyLifecycle(eventServiceUnloaded)
		return
	}

	pageOpts := mygo.PageOptions{
		Session:              e.session,
		UserAgent:            e.spec.EffectiveUserAgent(r.deps.UserAgent()),
		DevTools:             mygo.DevToolsEnabled,
		BackgroundThrottling: mygo.ThrottlingOn,
	}
	origin := serviceOrigin(url)
	if origin != "" {
		pageOpts.TrustedOrigins = []string{origin}
	}
	preload := quickSwitchPreload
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

	page := view.Page()
	if page != nil {
		r.wirePage(e, page, mod)
	}
	r.setView(e, view)
	r.TouchActivity(e, r.deps.Now())
	e.applyLifecycle(eventWebViewCreated)
	r.markLoaded(e)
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
		spec := e.spec
		switch decideNavigation(spec, mod, navigationRequest{URL: req.URL, UserInitiated: req.UserInitiated, IsWindowOpen: true}) {
		case navOpenPopup:
			w, h := req.Width, req.Height
			if w <= 0 {
				w = 560
			}
			if h <= 0 {
				h = 720
			}
			return &mygo.WindowOptions{
				Parent: r.parentWindow(),
				Title:  spec.Name,
				Width:  w,
				Height: h,
			}
		case navLoadInPage:
			target := req.URL
			r.deps.RunOnMain(func() {
				if err := page.LoadURL(target); err != nil {
					log.Printf("service=%s event=in_app_nav_error url=%s err=%v", spec.ID, target, err)
				}
			})
		case navOpenExternal:
			log.Printf("service=%s event=open_external source=window_open user_initiated=%v url=%s", spec.ID, req.UserInitiated, req.URL)
			if r.deps.OpenExternal != nil {
				target := req.URL
				go func() { r.deps.OpenExternal(target) }()
			}
		case navIgnore:
			log.Printf("service=%s event=window_open_ignored user_initiated=%v url=%s", spec.ID, req.UserInitiated, req.URL)
		}
		return nil
	})
	page.OnWillNavigate(func(ev *mygo.NavigateEvent) {
		spec := e.spec
		if decideNavigation(spec, mod, navigationRequest{URL: ev.URL, UserInitiated: ev.UserInitiated}) != navOpenExternal {
			return
		}
		ev.PreventDefault()
		log.Printf("service=%s event=open_external source=will_navigate user_initiated=%v url=%s", spec.ID, ev.UserInitiated, ev.URL)
		if r.deps.OpenExternal != nil {
			target := ev.URL
			go func() { r.deps.OpenExternal(target) }()
		}
	})
	page.SetPermissionHandler(func(req mygo.PermissionRequest) bool {
		grant := permissionGranted(req.Permissions)
		log.Printf("service=%s event=permission origin=%s kinds=%v granted=%v", e.spec.ID, req.Origin, req.Permissions, grant)
		r.deps.Status(fmt.Sprintf("%s permission %v from %s: %v", e.spec.Name, req.Permissions, req.Origin, grant))
		return grant
	})
	page.OnPageTitleUpdated(func(ev *mygo.TitleEvent) {
		e.title.Set(ev.Title)
		count := services.ParseUnreadCount(ev.Title)
		if count != e.unread.Peek() {
			e.unread.Set(count)
			if r.deps.OnUnreadChanged != nil {
				r.deps.OnUnreadChanged()
			}
		}
	})
	page.OnDidNavigate(func(u string) {
		e.url.Set(u)
		if r.deps.OnNavigated != nil {
			r.deps.OnNavigated()
		}
	})
	page.OnDidFinishLoad(func() {
		e.pid.Set(page.ProcessID())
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
	})
	page.OnCaptureStateChanged(func(kind mygo.CaptureKind, state mygo.CaptureState) {
		log.Printf("service=%s event=capture kind=%v state=%v", e.spec.ID, kind, state)
	})
}

func permissionGranted(perms []mygo.Permission) bool {
	for _, perm := range perms {
		switch perm {
		case mygo.PermissionCamera, mygo.PermissionMicrophone, mygo.PermissionNotifications:
			return true
		}
	}
	return false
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
	r.markUnloaded(e)
	e.pid.Set(0)
	e.rssKB.Set(0)
	e.audible.Set(false)
	e.applyLifecycle(eventServiceUnloaded)
	if view != nil {
		view.Destroy()
	}
}

func (r *serviceRuntime) Activate(e *serviceEntry) {
	if e == nil {
		return
	}
	now := r.deps.Now()
	if prev := r.activePeek(); prev != nil && prev != e {
		r.TouchActivity(prev, now)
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
		if r.consumeStaleResize(e) && r.deps.SyncHiddenResize != nil {
			r.deps.SyncHiddenResize(view)
		}
		view.Focus()
	}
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
func syncHiddenWebViewResize(wv *mygo.WebView) {
	if runtime.GOOS != "linux" || wv == nil || wv.IsDestroyed() {
		return
	}
	time.AfterFunc(30*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if wv.IsDestroyed() {
				return
			}
			page := wv.Page()
			if page == nil {
				return
			}
			z := page.ZoomFactor()
			if z <= 0 {
				z = 1.0
			}
			page.SetZoomFactor(z * 1.001)
			time.AfterFunc(30*time.Millisecond, func() {
				mygo.RunOnMain(func() {
					if !wv.IsDestroyed() {
						page.SetZoomFactor(z)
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
	view := r.View(e)
	if e == nil || view == nil {
		return
	}
	page := view.Page()
	if page.IsSuspended() || e.lifecycle.State() == serviceSuspended {
		page.Resume()
		if e.lifecycle.State() == serviceSuspended {
			e.applyLifecycle(eventServiceResumed)
		}
		r.deps.Status("Resumed " + e.spec.Name)
		log.Printf("service=%s event=resumed", e.spec.ID)
		return
	}
	page.Suspend(func(err error) {
		if err != nil {
			msg := fmt.Sprintf("Suspend %s failed: %v", e.spec.Name, err)
			log.Print(msg)
			r.deps.Status(msg)
			return
		}
		e.applyLifecycle(eventServiceSuspended)
		r.deps.Status("Suspended " + e.spec.Name)
		log.Printf("service=%s event=suspended", e.spec.ID)
	})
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
	r.mu.Unlock()
}

func (r *serviceRuntime) IdleSuspendCandidates(now time.Time, idleMinutes int) []*serviceEntry {
	if idleMinutes <= 0 {
		return nil
	}
	if idleMinutes > services.MaxIdleSuspendMinutes {
		idleMinutes = services.MaxIdleSuspendMinutes
	}
	threshold := time.Duration(idleMinutes) * time.Minute
	activeID := r.activeID.Peek()
	entries := r.Snapshot()
	var candidates []*serviceEntry
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range entries {
		if e == nil || e.spec.ID == activeID || e.view == nil {
			continue
		}
		if e.lifecycle.State() != serviceActive || e.audible.Peek() {
			continue
		}
		if !e.lastActiveAt.IsZero() && now.Sub(e.lastActiveAt) >= threshold {
			candidates = append(candidates, e)
		}
	}
	return candidates
}

func (r *serviceRuntime) PollResourcesAndIdle(now time.Time) {
	for _, e := range r.Snapshot() {
		pid := e.pid.Peek()
		if pid <= 0 {
			continue
		}
		if kb, ok := services.ProcessRSSKB(pid); ok {
			e.rssKB.Set(kb)
		}
	}
	for _, e := range r.IdleSuspendCandidates(now, r.deps.IdleSuspendMins()) {
		entry := e
		view := r.View(entry)
		if view == nil || !r.beginSuspend(entry) {
			continue
		}
		view.Page().Suspend(func(err error) {
			defer r.endSuspend(entry)
			if err != nil {
				log.Printf("service=%s event=idle_suspend_failed err=%v", entry.spec.ID, err)
				return
			}
			if r.View(entry) != view {
				return
			}
			if r.activeID.Peek() == entry.spec.ID {
				view.Page().Resume()
				return
			}
			entry.applyLifecycle(eventServiceSuspended)
			log.Printf("service=%s event=idle_suspended", entry.spec.ID)
		})
	}
}

func (r *serviceRuntime) StartResourceMonitor(stop <-chan struct{}) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				r.deps.RunOnMain(func() {
					r.PollResourcesAndIdle(now)
				})
			}
		}
	}()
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
		spec:      spec,
		session:   mygo.NewSession(spec.SessionName()),
		icon:      ui.NewSignal[ui.ImageSource](nil),
		title:     ui.NewSignal(spec.Name),
		name:      ui.NewSignal(spec.Name),
		disabled:  ui.NewSignal(spec.Disabled),
		url:       ui.NewSignal(spec.ResolvedURL()),
		unread:    ui.NewSignal(0),
		suspended: ui.NewSignal(false),
		crashed:   ui.NewSignal(false),
		muted:     ui.NewSignal(false),
		audible:   ui.NewSignal(false),
		pid:       ui.NewSignal(0),
		rssKB:     ui.NewSignal(int64(0)),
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
