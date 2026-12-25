package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/EstebanForge/Capataz/internal/services"
)

type fakeViewFactory struct {
	calls int
	view  serviceView
}

func (f *fakeViewFactory) NewWebView(mygo.WebViewOptions) (serviceView, error) {
	f.calls++
	if f.view != nil {
		return f.view, nil
	}
	return fakeServiceView{}, nil
}

type fakeAdblockGate struct {
	pending  bool
	ready    chan struct{}
	timedOut bool
}

func (g *fakeAdblockGate) Pending(*serviceEntry, bool) bool { return g.pending }
func (g *fakeAdblockGate) ContentRulesFor(*serviceEntry, bool) []*mygo.ContentRules {
	return nil
}
func (g *fakeAdblockGate) ReadyChan() chan struct{}   { return g.ready }
func (g *fakeAdblockGate) MarkTimedOut(chan struct{}) { g.timedOut = true }

func TestRuntimeDoesNotLoadRemovedServiceAfterAdblockWait(t *testing.T) {
	ready := make(chan struct{})
	factory := &fakeViewFactory{}
	rt := newServiceRuntime([]services.Spec{{ID: "a", Name: "A", URL: "https://a.example.com/"}}, runtimeDeps{
		Views:     factory,
		Adblock:   &fakeAdblockGate{pending: true, ready: ready},
		RunOnMain: func(fn func()) { fn() },
	})
	entry := rt.ByID("a")
	rt.EnsureLoaded(entry)
	rt.Delete("a")
	close(ready)

	deadline := time.Now().Add(time.Second)
	for factory.calls == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if factory.calls != 0 {
		t.Fatalf("removed service was loaded after adblock wait: factory calls = %d", factory.calls)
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
	if factory.calls != 1 {
		t.Fatalf("factory calls = %d, want 1", factory.calls)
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
