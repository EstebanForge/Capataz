package main

import (
	"errors"
	"testing"

	"github.com/EstebanForge/Capataz/internal/services"
)

func TestCatalogUpdateRollsBackOnSaveFailure(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")
	old := app.runtime.Spec(entry)
	activeBefore := app.runtime.ActiveID().Peek()
	next := old
	next.Name = "Changed"
	next.URL = "https://b.example.com/"

	app.catalog.save = func([]services.Spec) error { return errors.New("disk full") }
	if _, err := app.catalog.Update(entry, next, true); err == nil {
		t.Fatal("expected save error")
	}
	if got := app.runtime.Spec(entry); got.Name != old.Name || got.URL != old.URL {
		t.Fatalf("spec mutated on failed save: %+v", got)
	}
	if got := app.runtime.ActiveID().Peek(); got != activeBefore {
		t.Fatalf("active changed on failed save: %q", got)
	}

	app.catalog.save = services.Save
	if _, err := app.catalog.Update(entry, next, true); err != nil {
		t.Fatalf("Update after restore: %v", err)
	}
	if got := app.runtime.Spec(entry); got.Name != "Changed" || got.URL != "https://b.example.com/" {
		t.Fatalf("spec not committed: %+v", got)
	}
}

func TestCatalogUpdateEffectsAdblockAndReload(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry := app.runtime.ByID("a")
	old := app.runtime.Spec(entry)
	next := old
	next.URL = "https://b.example.com/"
	next.AdBlock = boolPtrTest(false)

	eff, err := app.catalog.Update(entry, next, true)
	if err != nil {
		t.Fatal(err)
	}
	if eff.RevokeTokenID != "a" || eff.ReloadID != "a" {
		t.Fatalf("effects = %+v, want revoke and reload", eff)
	}
	if !eff.RecompileAdblock {
		t.Fatal("expected RecompileAdblock when effective adblock changes")
	}
}

func TestCatalogAddAndRemovePersistList(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"})
	entry, _, err := app.catalog.Add(services.Spec{ID: "b", Name: "B", URL: "https://b.example.com/"})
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
	removed, eff, err := app.catalog.Remove("b", false)
	if err != nil {
		t.Fatal(err)
	}
	if removed != entry || eff.Removed != entry {
		t.Fatal("remove did not return removed entry")
	}
	if got := len(app.runtime.Snapshot()); got != 1 {
		t.Fatalf("snapshot length after remove = %d, want 1", got)
	}
}

func boolPtrTest(v bool) *bool { return &v }
