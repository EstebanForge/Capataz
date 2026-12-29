package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EstebanForge/Capataz/internal/services"
)

func TestCatalogUpdateRollsBackOnSaveFailure(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")
	old := entry.spec
	activeBefore := app.runtime.ActiveID().Peek()
	next := old
	next.Name = "Changed"
	next.URL = "https://b.example.com/"

	app.catalog.save = func([]services.Spec) error { return errors.New("disk full") }
	if _, err := app.catalog.Update(entry, next, true); err == nil {
		t.Fatal("expected save error")
	}
	if got := entry.spec; got.Name != old.Name || got.URL != old.URL {
		t.Fatalf("spec mutated on failed save: %+v", got)
	}
	if got := app.runtime.ActiveID().Peek(); got != activeBefore {
		t.Fatalf("active changed on failed save: %q", got)
	}

	app.catalog.save = services.Save
	if _, err := app.catalog.Update(entry, next, true); err != nil {
		t.Fatalf("Update after restore: %v", err)
	}
	if got := entry.spec; got.Name != "Changed" || got.URL != "https://b.example.com/" {
		t.Fatalf("spec not committed: %+v", got)
	}
}

func TestCatalogRejectsInvalidAuthPopupPaths(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")
	next := entry.spec
	next.AuthPopupPaths = []string{"/sso"}
	if _, err := app.catalog.Update(entry, next, true); err == nil {
		t.Fatal("expected Update to reject invalid auth_popup_paths")
	}
	if got := entry.spec.AuthPopupPaths; len(got) != 0 {
		t.Fatalf("spec mutated on rejected update: %v", got)
	}
	if _, _, err := app.catalog.Add(services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/", AuthPopupPaths: []string{"a/b"}}, true); err == nil {
		t.Fatal("expected Add to reject invalid auth_popup_paths")
	}
}

func TestCatalogUpdateEffectsAdblockAndReload(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/", AdBlock: boolPtrTest(false)})
	entry := app.runtime.ByID("a")
	old := entry.spec
	next := old
	next.URL = "https://b.example.com/"
	next.AdBlock = nil

	eff, err := app.catalog.Update(entry, next, true)
	if err != nil {
		t.Fatal(err)
	}
	if eff.RevokeTokenID != "a" || eff.ReloadID != "a" {
		t.Fatalf("effects = %+v, want revoke and reload", eff)
	}
	if !eff.RecompileAdblock {
		t.Fatal("expected RecompileAdblock when adblock goes from none to needed")
	}
}

func TestCatalogUpdateAdblockDoesNotRecompileWhenRulesExist(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"},
		services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/", AdBlock: boolPtrTest(false)},
	)
	entry := app.runtime.ByID("b")
	next := entry.spec
	next.AdBlock = nil
	eff, err := app.catalog.Update(entry, next, true)
	if err != nil {
		t.Fatal(err)
	}
	if eff.RecompileAdblock {
		t.Fatal("turning on adblock for one service must not recompile when another service already needs it")
	}
}

func TestCatalogAddAndRemovePersistList(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry, _, err := app.catalog.Add(services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(app.runtime.Snapshot()); got != 2 {
		t.Fatalf("snapshot length = %d, want 2", got)
	}
	path, err := services.ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	specs, err := services.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 2 || specs[1].ID != "b" {
		t.Fatalf("saved specs = %+v, want [a b]", specs)
	}
	eff, err := app.catalog.Remove("b", false)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Removed != entry {
		t.Fatal("remove did not return removed entry")
	}
	if got := len(app.runtime.Snapshot()); got != 1 {
		t.Fatalf("snapshot length after remove = %d, want 1", got)
	}
}

func boolPtrTest(v bool) *bool { return &v }

func TestCatalogRemoveDeletesDataAfterUnload(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	sessionDir := filepath.Join(cfgDir, "Capataz", "sessions", "svc-a")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	eff, err := app.catalog.Remove("a", true)
	if err != nil {
		t.Fatal(err)
	}
	if eff.DeleteDataID != "a" {
		t.Fatalf("effects = %+v, want DeleteDataID a", eff)
	}
	if _, err := os.Stat(sessionDir); err != nil {
		t.Fatalf("catalog removed session data before unload: %v", err)
	}
	app.catalog.Apply(eff, nil)
	if _, err := os.Stat(sessionDir); !os.IsNotExist(err) {
		t.Fatalf("session data still exists after apply: %v", err)
	}
}

func TestCatalogMutationsRollBackOnSaveFailure(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"},
		services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/"},
	)
	app.catalog.save = func([]services.Spec) error { return errors.New("disk full") }
	if _, _, err := app.catalog.Add(services.Spec{ID: "c", Name: "C", URL: "https://c.example.com/"}, true); err == nil {
		t.Fatal("Add: expected save error")
	}
	if got := len(app.runtime.Snapshot()); got != 2 {
		t.Fatalf("Add mutated list: len=%d", got)
	}
	if err := app.catalog.Move("a", 1); err == nil {
		t.Fatal("Move: expected save error")
	}
	got := app.runtime.Snapshot()
	if got[0].spec.ID != "a" || got[1].spec.ID != "b" {
		t.Fatalf("Move mutated order: %v", got)
	}
	if _, err := app.catalog.Remove("a", false); err == nil {
		t.Fatal("Remove: expected save error")
	}
	if got := len(app.runtime.Snapshot()); got != 2 {
		t.Fatalf("Remove mutated list: len=%d", got)
	}
}

func TestCatalogUpdateSignalsNameAndDisabled(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")
	next := entry.spec
	next.Name = "Renamed"
	next.Disabled = true
	if _, err := app.catalog.Update(entry, next, true); err != nil {
		t.Fatal(err)
	}
	if entry.name.Get() != "Renamed" || !entry.disabled.Get() {
		t.Fatalf("signals = name:%q disabled:%v, want Renamed/true", entry.name.Get(), entry.disabled.Get())
	}
}

func TestCatalogMoveReordersList(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"},
		services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/"},
	)
	if err := app.catalog.Move("a", 1); err != nil {
		t.Fatal(err)
	}
	got := app.runtime.Snapshot()
	if len(got) != 2 || got[0].spec.ID != "b" || got[1].spec.ID != "a" {
		t.Fatalf("order = %v, want [b a]", got)
	}
}

func TestCatalogAddRecompilesAdblockWhenFirstNeeded(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/", AdBlock: boolPtrTest(false)})
	_, eff, err := app.catalog.Add(services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !eff.RecompileAdblock {
		t.Fatal("expected RecompileAdblock when adding the first adblocked service")
	}
	var gotRecompile bool
	app.catalog.Apply(eff, func(recompile bool) { gotRecompile = recompile })
	if !gotRecompile {
		t.Fatal("Apply did not forward RecompileAdblock")
	}
}

func TestCatalogUpdateZoomPercentEffectsAndValidation(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")

	bad := entry.spec
	bad.ZoomPercent = 10
	if _, err := app.catalog.Update(entry, bad, true); err == nil {
		t.Fatal("Update accepted invalid zoom percent")
	}
	if entry.spec.ZoomPercent != 0 {
		t.Fatalf("spec mutated on invalid zoom: %d", entry.spec.ZoomPercent)
	}

	if _, _, err := app.catalog.Add(services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/", ZoomPercent: 600}, true); err == nil {
		t.Fatal("Add accepted invalid zoom percent")
	}

	next := entry.spec
	next.ZoomPercent = 120
	eff, err := app.catalog.Update(entry, next, true)
	if err != nil {
		t.Fatal(err)
	}
	if eff.ZoomChangedID != "a" {
		t.Fatalf("ZoomChangedID = %q, want a", eff.ZoomChangedID)
	}
	if eff.ReloadID != "" || eff.RevokeTokenID != "" {
		t.Fatalf("zoom-only edit should not reload or revoke token: %+v", eff)
	}
}

func TestCatalogUpdateAutoSuspendValidationAndEffect(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")

	bad := entry.spec
	bad.AutoSuspendEnabled = true
	bad.AutoSuspendMinutes = 0
	if _, err := app.catalog.Update(entry, bad, true); err == nil {
		t.Fatal("Update accepted enabled auto-suspend with 0 minutes")
	}
	if _, _, err := app.catalog.Add(services.Spec{
		ID:                 "b",
		Name:               "B",
		URL:                "https://b.example.com/",
		AutoSuspendEnabled: true,
		AutoSuspendMinutes: 61,
	}, true); err == nil {
		t.Fatal("Add accepted auto-suspend > 60 minutes")
	}

	next := entry.spec
	next.AutoSuspendEnabled = true
	next.AutoSuspendMinutes = 10
	eff, err := app.catalog.Update(entry, next, true)
	if err != nil {
		t.Fatal(err)
	}
	if !eff.AutoSuspendChanged {
		t.Fatal("AutoSuspendChanged = false, want true")
	}
	if eff.ReloadID != "" || eff.RevokeTokenID != "" {
		t.Fatalf("auto-suspend edit should not reload or revoke token: %+v", eff)
	}
}

func TestCatalogApplyAutoSuspendChangeArmsIdleTimer(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"},
		services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/"},
	)
	// The active Service is never suspended, so use a background one.
	app.runtime.activeID.Set("a")
	entry := app.runtime.ByID("b")
	app.runtime.setView(entry, fakeServiceView{})
	entry.applyLifecycle(eventWebViewCreated)
	app.runtime.TouchActivity(entry, time.Now())
	t.Cleanup(app.runtime.StopIdleTimer)

	next := entry.spec
	next.AutoSuspendEnabled = true
	next.AutoSuspendMinutes = 10
	eff, err := app.catalog.Update(entry, next, true)
	if err != nil {
		t.Fatal(err)
	}
	app.catalog.Apply(eff, nil)

	app.runtime.mu.Lock()
	armed := app.runtime.idleTimer != nil
	app.runtime.mu.Unlock()
	if !armed {
		t.Fatal("enabling auto-suspend did not arm the idle timer")
	}
}
