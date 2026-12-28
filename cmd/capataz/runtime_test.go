package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/EstebanForge/Capataz/internal/services"
)

type fakeViewFactory struct {
	mu    sync.Mutex
	calls int
	view  serviceView
	opts  []mygo.WebViewOptions
}

func (f *fakeViewFactory) NewWebView(opts mygo.WebViewOptions) (serviceView, error) {
	f.mu.Lock()
	f.calls++
	f.opts = append(f.opts, opts)
	f.mu.Unlock()
	if f.view != nil {
		return f.view, nil
	}
	return fakeServiceView{}, nil
}

func (f *fakeViewFactory) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeAdblockGate struct {
	mu       sync.Mutex
	pending  bool
	ready    chan struct{}
	timedOut bool
}

func (g *fakeAdblockGate) Pending(*serviceEntry, bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.pending
}
func (g *fakeAdblockGate) ContentRulesFor(*serviceEntry, bool) []*mygo.ContentRules {
	return nil
}
func (g *fakeAdblockGate) ReadyChan() chan struct{} { return g.ready }
func (g *fakeAdblockGate) MarkTimedOut(chan struct{}) {
	g.mu.Lock()
	g.timedOut = true
	g.mu.Unlock()
}
func (g *fakeAdblockGate) SetPending(v bool) {
	g.mu.Lock()
	g.pending = v
	g.mu.Unlock()
}

func TestRuntimeDoesNotLoadRemovedServiceAfterAdblockWait(t *testing.T) {
	ready := make(chan struct{})
	gate := &fakeAdblockGate{pending: true, ready: ready}
	factory := &fakeViewFactory{}
	done := make(chan struct{}, 1)
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views:     factory,
		Adblock:   gate,
		RunOnMain: func(fn func()) { fn(); done <- struct{}{} },
	})
	entry := rt.ByID("a")
	rt.EnsureLoaded(entry)
	rt.Delete("a")
	gate.SetPending(false)
	close(ready)
	<-done

	if factory.Calls() != 0 {
		t.Fatalf("removed service was loaded after adblock wait: factory calls = %d", factory.Calls())
	}
}

func TestRuntimeEnsureLoadedUsesViewSeam(t *testing.T) {
	factory := &fakeViewFactory{}
	statuses := []string{}
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views:     factory,
		Adblock:   &fakeAdblockGate{ready: make(chan struct{})},
		RunOnMain: func(fn func()) { fn() },
		Status:    func(msg string) { statuses = append(statuses, msg) },
	})
	entry := rt.ByID("a")
	rt.Activate(entry)
	if factory.Calls() != 1 {
		t.Fatalf("factory calls = %d, want 1", factory.Calls())
	}
	if rt.Active() != entry {
		t.Fatal("Activate did not set active service")
	}
	if !rt.HasView(entry) {
		t.Fatal("view not registered")
	}
	if entry.lifecycle.State() != serviceActive {
		t.Fatalf("lifecycle = %s, want active", entry.lifecycle.State())
	}
	if len(statuses) == 0 {
		t.Fatal("no status update")
	}
}

func TestPermissionGranted(t *testing.T) {
	spec := services.Spec{ID: "mail", URL: "https://mail.example.com/", InAppHosts: []string{"accounts.example.com"}}
	if !permissionGranted(spec, "https://mail.example.com", []mygo.Permission{mygo.PermissionCamera}) {
		t.Fatal("camera should be granted on service origin")
	}
	if !permissionGranted(spec, "https://accounts.example.com", []mygo.Permission{mygo.PermissionMicrophone, mygo.PermissionNotifications}) {
		t.Fatal("microphone and notifications should be granted on in-app host")
	}
	if permissionGranted(spec, "https://mail.example.com", []mygo.Permission{mygo.PermissionGeolocation}) {
		t.Fatal("geolocation should not be granted")
	}
	if permissionGranted(spec, "https://evil.example", []mygo.Permission{mygo.PermissionCamera}) {
		t.Fatal("camera must not be granted to an external origin")
	}
	if permissionGranted(spec, "https://mail.example.com:8443", []mygo.Permission{mygo.PermissionCamera}) {
		t.Fatal("camera must not be granted to another port")
	}
	insecure := services.Spec{ID: "lan", URL: "http://192.168.1.10:8065/"}
	if permissionGranted(insecure, "http://192.168.1.10:8065", []mygo.Permission{mygo.PermissionCamera}) {
		t.Fatal("camera must not be granted to a plain HTTP LAN origin")
	}
	if permissionGranted(spec, "https://mail.example.com", []mygo.Permission{mygo.PermissionCamera, mygo.PermissionGeolocation}) {
		t.Fatal("compound request containing geolocation must be denied")
	}
	if !permissionGranted(spec, "https://mail.example.com", []mygo.Permission{mygo.PermissionCamera, mygo.PermissionMicrophone}) {
		t.Fatal("camera and microphone should both be granted")
	}
	if permissionGranted(spec, "https://accounts.example.com:8443", []mygo.Permission{mygo.PermissionCamera}) {
		t.Fatal("non-default port on an in-app host must not be granted")
	}
	if permissionGranted(spec, "https://mail.example.com", nil) {
		t.Fatal("empty permission request must be denied")
	}
}

func TestRuntimeLoadingKeyedByEntry(t *testing.T) {
	rt := newServiceRuntime(nil, runtimeDeps{})
	first := rt.Add(services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	if !rt.beginLoading(first) {
		t.Fatal("first entry should begin loading")
	}
	rt.Delete("a")
	second := rt.Add(services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	if !rt.beginLoading(second) {
		t.Fatal("re-added entry with same ID should begin loading")
	}
}

func TestRuntimeCanLoadFalseIsSilent(t *testing.T) {
	factory := &fakeViewFactory{}
	var statuses []string
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views:   factory,
		CanLoad: func() bool { return false },
		Status:  func(msg string) { statuses = append(statuses, msg) },
	})
	rt.EnsureLoaded(rt.ByID("a"))
	if factory.Calls() != 0 || len(statuses) != 0 {
		t.Fatalf("CanLoad false: calls=%d statuses=%v, want silent", factory.Calls(), statuses)
	}
}

func TestRuntimeDisabledDuringAdblockWaitResetsLifecycle(t *testing.T) {
	ready := make(chan struct{})
	gate := &fakeAdblockGate{pending: true, ready: ready}
	factory := &fakeViewFactory{}
	done := make(chan struct{}, 1)
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views:     factory,
		Adblock:   gate,
		RunOnMain: func(fn func()) { fn(); done <- struct{}{} },
	})
	entry := rt.ByID("a")
	rt.EnsureLoaded(entry)
	next := entry.spec
	next.Disabled = true
	rt.UpdateSpec(entry, next)
	gate.SetPending(false)
	close(ready)
	<-done
	if entry.lifecycle.State() != serviceUnloaded {
		t.Fatalf("lifecycle = %s, want unloaded", entry.lifecycle.State())
	}
	if factory.Calls() != 0 {
		t.Fatalf("disabled service loaded: calls = %d", factory.Calls())
	}
}

func TestFormatStatusLeft(t *testing.T) {
	cases := []struct {
		name     string
		pid      int
		svcRSSKB int64
		url      string
		want     string
	}{
		{"pid with service rss", 1234, 204800, "https://mail.google.com/", "PID 1234 (200 MB) | https://mail.google.com/"},
		{"pid without rss", 1234, 0, "https://mail.google.com/", "PID 1234 | https://mail.google.com/"},
		{"no pid hides PID n/a", 0, 0, "https://mail.google.com/", "https://mail.google.com/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatStatusLeft(tc.pid, tc.svcRSSKB, tc.url); got != tc.want {
				t.Fatalf("formatStatusLeft() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestActivateSyncsHiddenServiceAfterWindowResize(t *testing.T) {
	factory := &fakeViewFactory{}
	syncs := 0
	rt := newServiceRuntime([]services.Spec{
		{ID: "a", Name: "A", URL: "https://a.example.com/"},
		{ID: "b", Name: "B", URL: "https://b.example.com/"},
	}, runtimeDeps{
		Views:            factory,
		RunOnMain:        func(fn func()) { fn() },
		SyncHiddenResize: func(serviceView) { syncs++ },
	})

	a := rt.ByID("a")
	b := rt.ByID("b")
	rt.Activate(a)
	rt.Activate(b)
	if syncs != 0 {
		t.Fatalf("syncs before resize = %d, want 0", syncs)
	}

	rt.NoteWindowResized()
	rt.Activate(b)
	if syncs != 0 {
		t.Fatalf("active service should not need sync after resize, got %d", syncs)
	}

	rt.Activate(a)
	if syncs != 1 {
		t.Fatalf("hidden service should sync once after resize, got %d", syncs)
	}

	rt.Activate(b)
	rt.Activate(a)
	if syncs != 1 {
		t.Fatalf("second switch without new resize should not sync again, got %d", syncs)
	}
}

func TestHandleWillNavigatePreventsExternalAndDedupes(t *testing.T) {
	var mu sync.Mutex
	var external []string
	now := time.Unix(1000, 0)
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		OpenExternal: func(target string) {
			mu.Lock()
			external = append(external, target)
			mu.Unlock()
		},
		Now: func() time.Time { return now },
	})
	entry := rt.ByID("a")
	ev := &mygo.NavigateEvent{URL: "https://external.example/", UserInitiated: true}
	rt.handleWillNavigate(entry, nil, ev, "https://a.example.com/", false, false)
	if !ev.DefaultPrevented() {
		t.Fatal("external user navigation was not prevented")
	}
	rt.handleWillNavigate(entry, nil, &mygo.NavigateEvent{URL: "https://external.example/", UserInitiated: true}, "https://a.example.com/", false, false)
	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		n := len(external)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	got := append([]string(nil), external...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "https://external.example/" {
		t.Fatalf("external opens = %v, want one deduped open", got)
	}
	allowed := &mygo.NavigateEvent{URL: "https://a.example.com/settings", UserInitiated: true}
	rt.handleWillNavigate(entry, nil, allowed, "https://a.example.com/", false, false)
	if allowed.DefaultPrevented() {
		t.Fatal("in-app navigation was prevented")
	}
}

func TestRuntimeDoesNotLoadWaitingServiceAfterCanLoadFalse(t *testing.T) {
	ready := make(chan struct{})
	gate := &fakeAdblockGate{pending: true, ready: ready}
	factory := &fakeViewFactory{}
	done := make(chan struct{}, 1)
	canLoad := true
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views:     factory,
		Adblock:   gate,
		RunOnMain: func(fn func()) { fn(); done <- struct{}{} },
		CanLoad:   func() bool { return canLoad },
	})
	entry := rt.ByID("a")
	rt.EnsureLoaded(entry)
	canLoad = false
	gate.SetPending(false)
	close(ready)
	<-done
	if factory.Calls() != 0 {
		t.Fatalf("service loaded during teardown: calls=%d", factory.Calls())
	}
}

func TestPopupWindowOptionsUseServiceUAAndSession(t *testing.T) {
	spec := services.Spec{ID: "mail", Name: "Mail", URL: "https://mail.example.com/", UserAgent: "Own/2.0"}
	rt := newServiceRuntime([]services.Spec{spec}, runtimeDeps{
		UserAgent: func() string { return "Default/1.0" },
	})
	entry := rt.ByID("mail")
	opts := rt.popupWindowOptions(entry, 500, 700)
	if opts == nil || opts.Page.UserAgent != "Own/2.0" {
		t.Fatalf("popup user agent = %q, want Own/2.0", opts.Page.UserAgent)
	}
	if opts.Page.Session != entry.session {
		t.Fatal("popup did not inherit the service session")
	}
}

func TestIdleDelay(t *testing.T) {
	now := time.Unix(1000, 0)
	if got := idleDelay(now, now.Add(5*time.Minute)); got != 5*time.Minute {
		t.Fatalf("idleDelay future = %v, want 5m", got)
	}
	if got := idleDelay(now, now.Add(-5*time.Minute)); got != 0 {
		t.Fatalf("idleDelay past = %v, want 0", got)
	}
}

func TestIdleCandidatesSkipPendingAndFailed(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "active", Name: "Active", URL: "https://active.example.com/"},
		services.Spec{ID: "pending", Name: "Pending", URL: "https://pending.example.com/"},
		services.Spec{ID: "failed", Name: "Failed", URL: "https://failed.example.com/"},
		services.Spec{ID: "ready", Name: "Ready", URL: "https://ready.example.com/"},
	)
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	dummy := fakeServiceView{}
	for _, id := range []string{"active", "pending", "failed", "ready"} {
		e := app.runtime.ByID(id)
		app.runtime.setView(e, dummy)
		e.applyLifecycle(eventWebViewCreated)
		app.runtime.TouchActivity(e, now.Add(-60*time.Minute))
	}
	pending := app.runtime.ByID("pending")
	failed := app.runtime.ByID("failed")
	app.runtime.mu.Lock()
	pending.suspendPending = true
	failed.suspendFailed = true
	app.runtime.mu.Unlock()
	got := app.runtime.IdleSuspendCandidates(now, 30)
	if len(got) != 1 || got[0].spec.ID != "ready" {
		t.Fatalf("idle candidates = %v, want only ready", got)
	}
}

func TestStopIdleTimerBlocksReschedule(t *testing.T) {
	rt := newServiceRuntime([]services.Spec{
		{ID: "a", Name: "A", URL: "https://a.example.com/"},
		{ID: "b", Name: "B", URL: "https://b.example.com/"},
	}, runtimeDeps{
		IdleSuspendMins: func() int { return 30 },
	})
	background := rt.ByID("b")
	rt.setView(background, fakeServiceView{})
	background.applyLifecycle(eventWebViewCreated)
	rt.TouchActivity(background, time.Now())
	rt.RescheduleIdle()
	rt.mu.Lock()
	armed := rt.idleTimer
	rt.mu.Unlock()
	if armed == nil {
		t.Fatal("idle timer did not arm for background service")
	}
	rt.StopIdleTimer()
	rt.mu.Lock()
	stopped := rt.idleTimer
	rt.mu.Unlock()
	if stopped != nil {
		t.Fatal("idle timer still armed after StopIdleTimer")
	}
	rt.TouchActivity(background, time.Now().Add(-time.Hour))
	rt.RescheduleIdle()
	rt.mu.Lock()
	timer := rt.idleTimer
	rt.mu.Unlock()
	if timer != nil {
		t.Fatal("idle timer armed after StopIdleTimer")
	}
}

func TestZoomMatchesTolerance(t *testing.T) {
	base := 1.25
	nudged := base * 1.001
	rounded := (nudged * 1.75) / 1.75
	if !zoomMatches(rounded, nudged) {
		t.Fatalf("rounded zoom %.17g should match %.17g", rounded, nudged)
	}
	if zoomMatches(base*1.002, nudged) {
		t.Fatal("different zoom should not match")
	}
}

func TestNextAuthChain(t *testing.T) {
	if !nextAuthChain(false, "https://login.microsoftonline.com/", "https://sso.corp.example/", false) {
		t.Fatal("redirect from auth host should start chain")
	}
	if nextAuthChain(false, "https://login.microsoftonline.com/", "http://sso.corp.example/", false) {
		t.Fatal("http target must not enter auth chain")
	}
	if !nextAuthChain(true, "https://sso.corp.example/a", "https://sso.corp.example/b", false) {
		t.Fatal("same-origin navigation should preserve chain")
	}
	if nextAuthChain(true, "https://sso.corp.example/a", "https://other.example/", false) {
		t.Fatal("cross-origin redirect should clear chain")
	}
	if nextAuthChain(true, "https://sso.corp.example/a", "https://app.example/", true) {
		t.Fatal("service origin should clear chain")
	}
}

func TestOpenExternalDedupesAndPrunes(t *testing.T) {
	var mu sync.Mutex
	var opened []string
	now := time.Unix(2000, 0)
	rt := newServiceRuntime(nil, runtimeDeps{
		Now:          func() time.Time { return now },
		OpenExternal: func(u string) { mu.Lock(); opened = append(opened, u); mu.Unlock() },
	})
	rt.openExternal("https://a.example/")
	rt.openExternal("https://a.example/")
	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		n := len(opened)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	first := len(opened)
	mu.Unlock()
	if first != 1 {
		t.Fatalf("opened = %d, want 1 deduped open", first)
	}
	now = now.Add(2 * time.Second)
	rt.openExternal("https://b.example/")
	rt.mu.Lock()
	_, keptOld := rt.lastExternal["https://a.example/"]
	_, keptNew := rt.lastExternal["https://b.example/"]
	rt.mu.Unlock()
	if keptOld || !keptNew {
		t.Fatalf("prune state old=%v new=%v", keptOld, keptNew)
	}
}

func TestDecideNavigationAuthChainSameOrigin(t *testing.T) {
	spec := services.Spec{ID: "app", URL: "https://app.example.com/"}
	req := navigationRequest{
		URL:           "https://adfs.corp.example/adfs/ls/",
		CurrentURL:    "https://adfs.corp.example/adfs/ls/",
		UserInitiated: true,
		AuthChain:     true,
	}
	if got := decideNavigation(spec, nil, req); got != navAllow {
		t.Fatalf("same-origin auth chain navigation = %s, want allow", got)
	}
	req.URL = "https://other.example/"
	if got := decideNavigation(spec, nil, req); got != navOpenExternal {
		t.Fatalf("unrelated auth chain navigation = %s, want open_external", got)
	}
}

func TestCheckIdleDueMarksPageNilFailed(t *testing.T) {
	rt := newServiceRuntime([]services.Spec{
		{ID: "a", Name: "A", URL: "https://a.example.com/"},
		{ID: "b", Name: "B", URL: "https://b.example.com/"},
	}, runtimeDeps{
		IdleSuspendMins: func() int { return 30 },
		RunOnMain:       func(fn func()) { fn() },
	})
	background := rt.ByID("b")
	rt.setView(background, fakeServiceView{})
	background.applyLifecycle(eventWebViewCreated)
	rt.TouchActivity(background, time.Now().Add(-time.Hour))
	rt.RescheduleIdle()
	deadline := time.Now().Add(time.Second)
	for {
		rt.mu.Lock()
		failed := background.suspendFailed
		timer := rt.idleTimer
		rt.mu.Unlock()
		if failed && timer == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("idle check did not settle: failed=%v timer=%v", failed, timer != nil)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestQuickSlotsTrackRailOrderAndDisabled(t *testing.T) {
	rt := newServiceRuntime([]services.Spec{
		{ID: "a", Name: "A", URL: "https://a.example.com/"},
		{ID: "b", Name: "B", URL: "https://b.example.com/"},
		{ID: "c", Name: "C", URL: "https://c.example.com/"},
	}, runtimeDeps{})
	a, b, c := rt.ByID("a"), rt.ByID("b"), rt.ByID("c")
	if a.quick.Peek() != 1 || b.quick.Peek() != 2 || c.quick.Peek() != 3 {
		t.Fatalf("initial slots = %d,%d,%d", a.quick.Peek(), b.quick.Peek(), c.quick.Peek())
	}
	next := b.spec
	next.Disabled = true
	rt.UpdateSpec(b, next)
	if a.quick.Peek() != 1 || b.quick.Peek() != 0 || c.quick.Peek() != 2 {
		t.Fatalf("slots after disable = %d,%d,%d", a.quick.Peek(), b.quick.Peek(), c.quick.Peek())
	}
}

func TestQuickSwitchPreloadDedupesModifierState(t *testing.T) {
	if !strings.Contains(quickSwitchPreload, "if (held === last) return;") {
		t.Fatal("quickSwitchPreload does not dedupe modifier state")
	}
}

func TestModCacheAndRuntimeFreshTokens(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "alpha", Name: "Alpha", URL: "https://alpha.example.com/"})
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	modDir := filepath.Join(cfgDir, "Capataz", "mods", "alpha")
	if err := os.MkdirAll(modDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"alpha","name":"Alpha Mod","version":"0.1.0","hosts":["api.example"]}`
	if err := os.WriteFile(filepath.Join(modDir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := app.loadMod("alpha")
	if err != nil || first == nil {
		t.Fatalf("loadMod = (%v, %v)", first, err)
	}
	second, err := app.loadMod("alpha")
	if err != nil || second != first {
		t.Fatalf("panel mod cache did not reuse pointer: (%p, %p, %v)", first, second, err)
	}
	fresh1, err := app.runtime.deps.LoadMod("alpha")
	if err != nil || fresh1 == nil {
		t.Fatalf("runtime LoadMod = (%v, %v)", fresh1, err)
	}
	fresh2, err := app.runtime.deps.LoadMod("alpha")
	if err != nil || fresh2 == nil {
		t.Fatalf("runtime LoadMod second = (%v, %v)", fresh2, err)
	}
	if fresh1.Token() == fresh2.Token() {
		t.Fatal("runtime mod reload reused the cached token")
	}
	app.resetModCaches()
	third, err := app.loadMod("alpha")
	if err != nil || third == first {
		t.Fatalf("resetModCaches did not clear panel cache: (%p, %p, %v)", third, first, err)
	}
}

func TestEnsureLoadedRestoresHibernatedSessionState(t *testing.T) {
	factory := &fakeViewFactory{}
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views: factory,
	})
	entry := rt.ByID("a")
	entry.applyLifecycle(eventWebViewCreated)
	entry.applyLifecycle(eventServiceSuspended)
	rt.mu.Lock()
	entry.sessionState = []byte("saved-state")
	rt.mu.Unlock()
	rt.EnsureLoaded(entry)
	if entry.lifecycle.State() != serviceActive {
		t.Fatalf("lifecycle after hibernated load = %s, want active", entry.lifecycle.State())
	}
	factory.mu.Lock()
	opts := append([]mygo.WebViewOptions(nil), factory.opts...)
	factory.mu.Unlock()
	if len(opts) != 1 || string(opts[0].Page.SessionState) != "saved-state" {
		t.Fatalf("restored session state = %q, want saved-state", opts[0].Page.SessionState)
	}
	rt.mu.Lock()
	remaining := entry.sessionState
	rt.mu.Unlock()
	if remaining != nil {
		t.Fatal("session state was not cleared after load")
	}
}

func TestUpdateSpecDisablingHibernatedServiceClearsState(t *testing.T) {
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{})
	entry := rt.ByID("a")
	entry.applyLifecycle(eventWebViewCreated)
	entry.applyLifecycle(eventServiceSuspended)
	rt.mu.Lock()
	entry.sessionState = []byte("saved")
	rt.mu.Unlock()
	next := entry.spec
	next.Disabled = true
	rt.UpdateSpec(entry, next)
	if entry.lifecycle.State() != serviceUnloaded {
		t.Fatalf("lifecycle after disabling hibernated service = %s, want unloaded", entry.lifecycle.State())
	}
	rt.mu.Lock()
	state := entry.sessionState
	rt.mu.Unlock()
	if state != nil {
		t.Fatal("session state retained after disabling hibernated service")
	}
}

func TestToggleSuspendResumePreservesLoadErrorStatus(t *testing.T) {
	var statuses []string
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://{{missing}}.example/"}}, runtimeDeps{
		Views:  &fakeViewFactory{},
		Status: func(msg string) { statuses = append(statuses, msg) },
	})
	entry := rt.ByID("a")
	entry.applyLifecycle(eventWebViewCreated)
	entry.applyLifecycle(eventServiceSuspended)
	rt.ToggleSuspend(entry)
	if len(statuses) == 0 {
		t.Fatal("no status set")
	}
	last := statuses[len(statuses)-1]
	if strings.HasPrefix(last, "Resuming ") {
		t.Fatalf("load error status was overwritten: %q", last)
	}
	if !strings.Contains(last, "needs the missing option") {
		t.Fatalf("last status = %q, want missing options error", last)
	}
}

func TestConfigErrorTracksMissingOptions(t *testing.T) {
	rt := newServiceRuntime([]services.Spec{{ID: "jira", Name: "Jira", URL: "https://{{site}}.atlassian.net/"}}, runtimeDeps{
		Views: &fakeViewFactory{},
	})
	entry := rt.ByID("jira")
	if got := entry.configError.Peek(); !strings.Contains(got, "site") {
		t.Fatalf("configError = %q, want missing site option", got)
	}
	next := entry.spec
	next.Options = map[string]string{"site": "acme"}
	rt.UpdateSpec(entry, next)
	if got := entry.configError.Peek(); got != "" {
		t.Fatalf("configError after setting option = %q, want empty", got)
	}
}

func TestRuntimeAppliesEffectiveZoomFactor(t *testing.T) {
	factory := &fakeViewFactory{}
	rt := newServiceRuntime([]services.Spec{
		{ID: "inherit", Name: "Inherit", URL: "https://a.example.com/"},
		{ID: "override", Name: "Override", URL: "https://b.example.com/", ZoomPercent: 125},
		{ID: "reset", Name: "Reset", URL: "https://c.example.com/", ZoomPercent: 100},
	}, runtimeDeps{
		Views:       factory,
		Adblock:     &fakeAdblockGate{ready: make(chan struct{})},
		RunOnMain:   func(fn func()) { fn() },
		ZoomPercent: func() int { return 110 },
	})

	rt.EnsureLoaded(rt.ByID("inherit"))
	rt.EnsureLoaded(rt.ByID("override"))
	rt.EnsureLoaded(rt.ByID("reset"))

	if len(factory.opts) != 3 {
		t.Fatalf("factory calls = %d, want 3", len(factory.opts))
	}
	if !zoomMatches(factory.opts[0].Page.ZoomFactor, 1.1) {
		t.Fatalf("inherit ZoomFactor = %v, want 1.1", factory.opts[0].Page.ZoomFactor)
	}
	if !zoomMatches(factory.opts[1].Page.ZoomFactor, 1.25) {
		t.Fatalf("override ZoomFactor = %v, want 1.25", factory.opts[1].Page.ZoomFactor)
	}
	if !zoomMatches(factory.opts[2].Page.ZoomFactor, 1.0) {
		t.Fatalf("reset ZoomFactor = %v, want 1.0", factory.opts[2].Page.ZoomFactor)
	}

	popupOpts := rt.popupWindowOptions(rt.ByID("override"), 500, 700)
	if !zoomMatches(popupOpts.Page.ZoomFactor, 1.25) {
		t.Fatalf("popup ZoomFactor = %v, want 1.25", popupOpts.Page.ZoomFactor)
	}
}

func TestPerServiceAutoSuspendCandidatesAndTimer(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	rt := newServiceRuntime([]services.Spec{
		{ID: "active", Name: "Active", URL: "https://active.example.com/"},
		{ID: "off", Name: "Off", URL: "https://off.example.com/"},
		{ID: "due-soon", Name: "DueSoon", URL: "https://soon.example.com/", AutoSuspendEnabled: true, AutoSuspendMinutes: 5},
		{ID: "not-due", Name: "NotDue", URL: "https://later.example.com/", AutoSuspendEnabled: true, AutoSuspendMinutes: 10},
		{ID: "exact", Name: "Exact", URL: "https://exact.example.com/", AutoSuspendEnabled: true, AutoSuspendMinutes: 5},
	}, runtimeDeps{
		Now:             func() time.Time { return now },
		IdleSuspendMins: func() int { return 0 },
	})
	for _, id := range []string{"active", "off", "due-soon", "not-due", "exact"} {
		e := rt.ByID(id)
		rt.setView(e, fakeServiceView{})
		e.applyLifecycle(eventWebViewCreated)
		rt.TouchActivity(e, now.Add(-60*time.Minute))
	}
	rt.TouchActivity(rt.ByID("due-soon"), now.Add(-4*time.Minute))
	rt.TouchActivity(rt.ByID("not-due"), now.Add(-6*time.Minute))
	rt.TouchActivity(rt.ByID("exact"), now.Add(-5*time.Minute))

	got := rt.IdleSuspendCandidates(now, 0)
	if len(got) != 1 || got[0].spec.ID != "exact" {
		ids := make([]string, len(got))
		for i, e := range got {
			ids[i] = e.spec.ID
		}
		t.Fatalf("IdleSuspendCandidates(0) = %v, want [exact]", ids)
	}

	rt.RescheduleIdle()
	rt.mu.Lock()
	armed := rt.idleTimer
	rt.mu.Unlock()
	if armed == nil {
		t.Fatal("idle timer did not arm when global=0 and per-service auto-suspend is enabled")
	}
	rt.StopIdleTimer()

	// Per-service timeout overrides global default when enabled.
	gotGlobal := rt.IdleSuspendCandidates(now, 30)
	if len(gotGlobal) != 2 || gotGlobal[0].spec.ID != "off" || gotGlobal[1].spec.ID != "exact" {
		ids := make([]string, len(gotGlobal))
		for i, e := range gotGlobal {
			ids[i] = e.spec.ID
		}
		t.Fatalf("IdleSuspendCandidates(30) = %v, want [off exact]", ids)
	}
}
