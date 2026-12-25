package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/services"
)

type fakeServiceView struct{}

func (fakeServiceView) Page() *mygo.Page         { return nil }
func (fakeServiceView) Focus()                   {}
func (fakeServiceView) Destroy()                 {}
func (fakeServiceView) Native() ui.NativeWebView { return nil }

func TestServiceLifecycleTransitionMatrix(t *testing.T) {
	allStates := []serviceLifecycleState{
		serviceUnloaded,
		serviceWaitingAdBlock,
		serviceActive,
		serviceSuspended,
		serviceCrashed,
	}
	allEvents := []serviceLifecycleEvent{
		eventAdBlockWaitStarted,
		eventWebViewCreated,
		eventServiceSuspended,
		eventServiceResumed,
		eventRendererExited,
		eventServiceUnloaded,
	}

	type key struct {
		s serviceLifecycleState
		e serviceLifecycleEvent
	}
	legal := map[key]serviceLifecycleState{
		{serviceUnloaded, eventAdBlockWaitStarted}:       serviceWaitingAdBlock,
		{serviceUnloaded, eventWebViewCreated}:           serviceActive,
		{serviceUnloaded, eventServiceUnloaded}:          serviceUnloaded,
		{serviceWaitingAdBlock, eventAdBlockWaitStarted}: serviceWaitingAdBlock,
		{serviceWaitingAdBlock, eventWebViewCreated}:     serviceActive,
		{serviceWaitingAdBlock, eventServiceUnloaded}:    serviceUnloaded,
		{serviceActive, eventServiceSuspended}:           serviceSuspended,
		{serviceActive, eventRendererExited}:             serviceCrashed,
		{serviceActive, eventServiceUnloaded}:            serviceUnloaded,
		{serviceSuspended, eventServiceResumed}:          serviceActive,
		{serviceSuspended, eventRendererExited}:          serviceCrashed,
		{serviceSuspended, eventServiceUnloaded}:         serviceUnloaded,
		{serviceCrashed, eventAdBlockWaitStarted}:        serviceWaitingAdBlock,
		{serviceCrashed, eventWebViewCreated}:            serviceActive,
		{serviceCrashed, eventServiceUnloaded}:           serviceUnloaded,
	}

	for _, st := range allStates {
		for _, ev := range allEvents {
			want, ok := legal[key{st, ev}]
			got, err := transitionServiceState(st, ev)
			if ok {
				if err != nil {
					t.Errorf("transition(%s, %s) unexpected error: %v", st, ev, err)
				}
				if got != want {
					t.Errorf("transition(%s, %s) = %s, want %s", st, ev, got, want)
				}
				continue
			}
			if err == nil {
				t.Errorf("transition(%s, %s) = %s, want error", st, ev, got)
			}
			if got != st {
				t.Errorf("illegal transition(%s, %s) mutated state to %s", st, ev, got)
			}
		}
	}
}

func TestServiceLifecycleGuardPreservesStateOnError(t *testing.T) {
	var lc serviceLifecycle
	if lc.State() != serviceUnloaded {
		t.Fatalf("initial state = %s, want unloaded", lc.State())
	}
	if _, err := lc.TransitionTo(eventServiceResumed); err == nil {
		t.Fatal("expected error resuming unloaded service")
	}
	if lc.State() != serviceUnloaded {
		t.Fatalf("state after illegal event = %s, want unloaded", lc.State())
	}
	if next, err := lc.TransitionTo(eventWebViewCreated); err != nil || next != serviceActive {
		t.Fatalf("TransitionTo(webview_created) = (%s, %v), want (active, nil)", next, err)
	}
	if next, err := lc.TransitionTo(eventRendererExited); err != nil || next != serviceCrashed {
		t.Fatalf("TransitionTo(renderer_exited) = (%s, %v), want (crashed, nil)", next, err)
	}
}

func TestIdleSuspendCandidates(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "active", Name: "Active", URL: "https://active.example.com/"},
		services.Spec{ID: "idle-below", Name: "IdleBelow", URL: "https://below.example.com/"},
		services.Spec{ID: "idle-exact", Name: "IdleExact", URL: "https://exact.example.com/"},
		services.Spec{ID: "idle-over", Name: "IdleOver", URL: "https://over.example.com/"},
		services.Spec{ID: "audible", Name: "Audible", URL: "https://audible.example.com/"},
		services.Spec{ID: "suspended", Name: "Suspended", URL: "https://suspended.example.com/"},
	)

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	dummyView := fakeServiceView{}
	for _, id := range []string{"active", "idle-below", "idle-exact", "idle-over", "audible", "suspended"} {
		e := app.runtime.ByID(id)
		app.runtime.SetView(e, dummyView)
		e.applyLifecycle(eventWebViewCreated)
		app.runtime.TouchActivity(e, now.Add(-60*time.Minute))
	}
	app.runtime.TouchActivity(app.runtime.ByID("idle-below"), now.Add(-29*time.Minute))
	app.runtime.TouchActivity(app.runtime.ByID("idle-exact"), now.Add(-30*time.Minute))
	app.runtime.TouchActivity(app.runtime.ByID("idle-over"), now.Add(-31*time.Minute))
	app.runtime.ByID("audible").audible.Set(true)
	app.runtime.ByID("suspended").applyLifecycle(eventServiceSuspended)

	// Opt-in default (0 minutes) returns no candidates.
	if got := app.runtime.IdleSuspendCandidates(now, 0); len(got) != 0 {
		t.Fatalf("idleSuspendCandidates(0) = %d, want 0", len(got))
	}

	got := app.runtime.IdleSuspendCandidates(now, 30)
	if len(got) != 2 || got[0].spec.ID != "idle-exact" || got[1].spec.ID != "idle-over" {
		ids := make([]string, len(got))
		for i, e := range got {
			ids[i] = e.spec.ID
		}
		t.Fatalf("idleSuspendCandidates(30) = %v, want [idle-exact idle-over]", ids)
	}
}

func TestSelectServiceTouchesPreviousActivity(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "alpha", Name: "Alpha", URL: "https://alpha.example.com/"},
		services.Spec{ID: "beta", Name: "Beta", URL: "https://beta.example.com/"},
	)
	old := time.Now().Add(-2 * time.Hour)
	alpha := app.runtime.ByID("alpha")
	app.runtime.TouchActivity(alpha, old)
	app.runtime.Activate(app.runtime.ByID("beta"))
	app.runtime.reg.mu.Lock()
	got := alpha.lastActiveAt
	app.runtime.reg.mu.Unlock()
	if !got.After(old) {
		t.Fatalf("previous service activity was not refreshed: %v", got)
	}
}
