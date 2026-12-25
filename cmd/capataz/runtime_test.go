package main

import (
	"sync"
	"testing"

	"github.com/egoist/mygo"

	"github.com/EstebanForge/Capataz/internal/services"
)

type fakeViewFactory struct {
	mu    sync.Mutex
	calls int
	view  serviceView
}

func (f *fakeViewFactory) NewWebView(mygo.WebViewOptions) (serviceView, error) {
	f.mu.Lock()
	f.calls++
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
	if !permissionGranted([]mygo.Permission{mygo.PermissionCamera}) {
		t.Fatal("camera should be granted")
	}
	if !permissionGranted([]mygo.Permission{mygo.PermissionMicrophone, mygo.PermissionNotifications}) {
		t.Fatal("microphone and notifications should be granted")
	}
	if permissionGranted([]mygo.Permission{mygo.PermissionGeolocation}) {
		t.Fatal("geolocation should not be granted")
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
