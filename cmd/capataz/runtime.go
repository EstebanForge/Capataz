package main

import (
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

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

type preparedService struct {
	Preload string
	After   func(page *mygo.Page)
}

type runtimeDeps struct {
	Views           webViewFactory
	Adblock         adblockGate
	Prepare         func(e *serviceEntry, url, origin string) preparedService
	UnregisterMod   func(e *serviceEntry, page *mygo.Page)
	Status          func(string)
	RunOnMain       func(func())
	Now             func() time.Time
	AdBlockEnabled  func() bool
	IdleSuspendMins func() int
	UserAgent       func() string
}

// serviceRuntime is the deep module that owns Service state: entries, the
// lifecycle FSM, view ownership, pending loads, suspend/resume, and activity.
type serviceRuntime struct {
	reg  *serviceRegistry
	deps runtimeDeps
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
	return &serviceRuntime{reg: newServiceRegistry(specs), deps: deps}
}

func (r *serviceRuntime) Snapshot() []*serviceEntry                { return r.reg.Snapshot() }
func (r *serviceRuntime) ByID(id string) *serviceEntry             { return r.reg.ByID(id) }
func (r *serviceRuntime) Active() *serviceEntry                    { return r.reg.Active() }
func (r *serviceRuntime) Add(spec services.Spec) *serviceEntry     { return r.reg.Add(spec) }
func (r *serviceRuntime) Delete(id string)                         { r.reg.Delete(id) }
func (r *serviceRuntime) ReplaceAll(list []*serviceEntry)          { r.reg.ReplaceAll(list) }
func (r *serviceRuntime) AllocID(base string) string               { return r.reg.AllocID(base) }
func (r *serviceRuntime) RailEntries() *ui.Signal[[]*serviceEntry] { return r.reg.railEntries }
func (r *serviceRuntime) Loaded() *ui.Signal[[]*serviceEntry]      { return r.reg.loaded }
func (r *serviceRuntime) ActiveID() *ui.Signal[string]             { return r.reg.activeID }
func (r *serviceRuntime) SetActiveID(id string)                    { r.reg.activeID.Set(id) }
func (r *serviceRuntime) Spec(e *serviceEntry) services.Spec {
	r.reg.mu.Lock()
	defer r.reg.mu.Unlock()
	if e == nil {
		return services.Spec{}
	}
	return e.spec
}

func (r *serviceRuntime) UpdateSpec(e *serviceEntry, spec services.Spec) {
	if e == nil {
		return
	}
	r.reg.mu.Lock()
	e.spec = spec
	r.reg.mu.Unlock()
}

func (r *serviceRuntime) View(e *serviceEntry) serviceView { return r.reg.View(e) }
func (r *serviceRuntime) HasView(e *serviceEntry) bool     { return r.reg.HasView(e) }
func (r *serviceRuntime) ViewKey(e *serviceEntry) uint64   { return r.reg.ViewKey(e) }

func (r *serviceRuntime) NativeView(e *serviceEntry) ui.NativeWebView {
	if v := r.reg.View(e); v != nil {
		return v.Native()
	}
	return nil
}

func (r *serviceRuntime) EnsureLoaded(e *serviceEntry) {
	if e == nil || r.deps.Views == nil {
		return
	}
	if r.reg.HasView(e) {
		return
	}

	if r.deps.Adblock != nil && r.deps.Adblock.Pending(e, r.deps.AdBlockEnabled()) {
		if !r.reg.BeginLoading(e.spec.ID) {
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
				r.reg.EndLoading(e.spec.ID)
				if r.reg.ByID(e.spec.ID) != e || e.spec.Disabled {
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
	var prepared preparedService
	if r.deps.Prepare != nil {
		prepared = r.deps.Prepare(e, url, origin)
	}
	if r.deps.Adblock != nil {
		pageOpts.ContentRules = r.deps.Adblock.ContentRulesFor(e, r.deps.AdBlockEnabled())
	}
	pageOpts.PreloadScript = prepared.Preload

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
	r.reg.SetView(e, view)
	r.TouchActivity(e, r.deps.Now())
	e.applyLifecycle(eventWebViewCreated)
	r.reg.MarkLoaded(e)
	if prepared.After != nil && page != nil {
		prepared.After(page)
	}
	r.deps.Status(fmt.Sprintf("Loaded %s (session %s)", e.spec.Name, e.spec.SessionName()))
	log.Printf("service=%s session=%s event=loaded url=%s", e.spec.ID, e.spec.SessionName(), url)
}

func (r *serviceRuntime) Unload(e *serviceEntry) {
	if e == nil {
		return
	}
	view := r.reg.TakeView(e)
	var page *mygo.Page
	if view != nil {
		page = view.Page()
	}
	if r.deps.UnregisterMod != nil {
		r.deps.UnregisterMod(e, page)
	}
	r.reg.MarkUnloaded(e)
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
	if prev := r.Active(); prev != nil && prev != e {
		r.TouchActivity(prev, now)
	}
	r.reg.activeID.Set(e.spec.ID)
	r.TouchActivity(e, now)
	if e.lifecycle.State() == serviceCrashed {
		r.Unload(e)
	}
	r.EnsureLoaded(e)
	view := r.reg.View(e)
	if view != nil && e.lifecycle.State() == serviceSuspended {
		view.Page().Resume()
		e.applyLifecycle(eventServiceResumed)
		r.deps.Status("Resumed " + e.spec.Name)
	}
	if view != nil {
		view.Focus()
	}
}

func (r *serviceRuntime) ReloadActive() {
	e := ui.Untrack(func() *serviceEntry { return r.Active() })
	if e == nil {
		return
	}
	view := r.reg.View(e)
	if e.lifecycle.State() == serviceCrashed || view == nil {
		r.Unload(e)
		r.EnsureLoaded(e)
		if v := r.reg.View(e); v != nil {
			v.Focus()
		}
		return
	}
	view.Page().Reload()
}

func (r *serviceRuntime) ToggleSuspend(e *serviceEntry) {
	view := r.reg.View(e)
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
	view := r.reg.View(e)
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
	r.reg.mu.Lock()
	e.lastActiveAt = now
	r.reg.mu.Unlock()
}

func (r *serviceRuntime) IdleSuspendCandidates(now time.Time, idleMinutes int) []*serviceEntry {
	if idleMinutes <= 0 {
		return nil
	}
	if idleMinutes > services.MaxIdleSuspendMinutes {
		idleMinutes = services.MaxIdleSuspendMinutes
	}
	threshold := time.Duration(idleMinutes) * time.Minute
	activeID := r.reg.activeID.Peek()
	entries := r.reg.Snapshot()
	var candidates []*serviceEntry
	r.reg.mu.Lock()
	defer r.reg.mu.Unlock()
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
	for _, e := range r.reg.Snapshot() {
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
		view := r.reg.View(entry)
		if view == nil || !r.reg.BeginSuspend(entry) {
			continue
		}
		view.Page().Suspend(func(err error) {
			defer r.reg.EndSuspend(entry)
			if err != nil {
				log.Printf("service=%s event=idle_suspend_failed err=%v", entry.spec.ID, err)
				return
			}
			if r.reg.View(entry) != view {
				return
			}
			if r.reg.activeID.Peek() == entry.spec.ID {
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
	loaded := append([]*serviceEntry(nil), r.reg.loaded.Peek()...)
	for _, e := range loaded {
		r.Unload(e)
	}
	for _, e := range loaded {
		if e.spec.Disabled {
			continue
		}
		r.EnsureLoaded(e)
		if view := r.reg.View(e); view != nil && r.reg.activeID.Peek() == e.spec.ID {
			view.Focus()
		}
	}
}

func (r *serviceRuntime) SetView(e *serviceEntry, view serviceView) { r.reg.SetView(e, view) }
func (r *serviceRuntime) MarkLoaded(e *serviceEntry)                { r.reg.MarkLoaded(e) }
func (r *serviceRuntime) MarkUnloaded(e *serviceEntry)              { r.reg.MarkUnloaded(e) }
func (r *serviceRuntime) BeginLoading(id string) bool               { return r.reg.BeginLoading(id) }
func (r *serviceRuntime) EndLoading(id string)                      { r.reg.EndLoading(id) }
