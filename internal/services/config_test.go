package services

import (
	"path/filepath"
	"testing"
)

func TestSaveAndLoadAppConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := AppConfig{
		UserAgent:   "CustomAgent/1.0",
		GlobalMods:  []string{"dark-scrollbars"},
		CloseToTray: true,
		AdBlock:     boolPtr(true),
	}
	if err := SaveAppConfigTo(path, want); err != nil {
		t.Fatalf("SaveAppConfigTo() error: %v", err)
	}
	got, err := LoadAppConfigFrom(path)
	if err != nil {
		t.Fatalf("LoadAppConfigFrom() error: %v", err)
	}
	if got.UserAgent != want.UserAgent {
		t.Fatalf("UserAgent = %q, want %q", got.UserAgent, want.UserAgent)
	}
	if len(got.GlobalMods) != 1 || got.GlobalMods[0] != "dark-scrollbars" {
		t.Fatalf("GlobalMods = %v, want %v", got.GlobalMods, want.GlobalMods)
	}
	if !got.CloseToTray {
		t.Fatalf("CloseToTray = false, want true")
	}
	if got.AdBlock == nil || !*got.AdBlock {
		t.Fatalf("AdBlock = %v, want true", got.AdBlock)
	}
	if !got.AdBlockEnabled() {
		t.Fatalf("AdBlockEnabled() = false, want true")
	}
}

func TestSaveAndLoadServicesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "services.json")
	input := []Spec{
		{
			ID:          "linear",
			Name:        "Linear",
			URL:         "https://linear.app/",
			InAppHosts:  []string{"accounts.google.com"},
			ModDisabled: true,
		},
		{
			ID:       "gmail",
			Name:     "Work Gmail",
			URL:      "https://mail.google.com/",
			Disabled: true,
		},
		{
			ID:      "slack",
			Name:    "Slack",
			URL:     "https://app.slack.com/client",
			AdBlock: boolPtr(false),
		},
	}
	if err := SaveTo(path, input); err != nil {
		t.Fatalf("SaveTo() error: %v", err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom() error: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want exactly the 3 listed services", len(got))
	}
	if got[0].ID != "linear" || got[0].Name != "Linear" || !got[0].ModDisabled {
		t.Fatalf("got[0] = %+v, want custom linear with ModDisabled=true", got[0])
	}
	if got[1].ID != "gmail" || got[1].Name != "Work Gmail" || !got[1].Disabled {
		t.Fatalf("got[1] = %+v, want disabled gmail", got[1])
	}
	if got[2].ID != "slack" || got[2].AdBlock == nil || *got[2].AdBlock {
		t.Fatalf("got[2] = %+v, want slack with adblock=false override", got[2])
	}
	if got[2].EffectiveAdBlock(true) {
		t.Fatalf("EffectiveAdBlock(true) = true, want override false")
	}
}

func boolPtr(v bool) *bool { return &v }

func TestAdBlockDefaultsOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	got, err := LoadAppConfigFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.AdBlockEnabled() {
		t.Fatalf("AdBlockEnabled() = false, want true when adblock is absent")
	}
}

func TestZoomPercentDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	defaults, err := LoadAppConfigFrom(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.EffectiveZoomPercent() != 100 || defaults.EffectiveZoomFactor() != 1.0 {
		t.Fatalf("default zoom = %d (%v), want 100 (1.0)", defaults.EffectiveZoomPercent(), defaults.EffectiveZoomFactor())
	}

	wantCfg := AppConfig{ZoomPercent: 115}
	if err := SaveAppConfigTo(cfgPath, wantCfg); err != nil {
		t.Fatal(err)
	}
	gotCfg, err := LoadAppConfigFrom(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if gotCfg.ZoomPercent != 115 || gotCfg.EffectiveZoomFactor() != 1.15 {
		t.Fatalf("loaded cfg zoom = %d (%v), want 115 (1.15)", gotCfg.ZoomPercent, gotCfg.EffectiveZoomFactor())
	}

	svcPath := filepath.Join(dir, "services.json")
	input := []Spec{
		{ID: "inherit", Name: "Inherit", URL: "https://a.example.com/"},
		{ID: "override", Name: "Override", URL: "https://b.example.com/", ZoomPercent: 125},
		{ID: "reset", Name: "Reset", URL: "https://c.example.com/", ZoomPercent: 100},
	}
	if err := SaveTo(svcPath, input); err != nil {
		t.Fatal(err)
	}
	gotSvc, err := LoadFrom(svcPath)
	if err != nil {
		t.Fatal(err)
	}
	if gotSvc[0].ZoomPercent != 0 || gotSvc[0].EffectiveZoomPercent(115) != 115 {
		t.Fatalf("inherit zoom = %d (eff %d), want 0 (eff 115)", gotSvc[0].ZoomPercent, gotSvc[0].EffectiveZoomPercent(115))
	}
	if gotSvc[1].ZoomPercent != 125 || gotSvc[1].EffectiveZoomFactor(115) != 1.25 {
		t.Fatalf("override zoom = %d (eff %v), want 125 (1.25)", gotSvc[1].ZoomPercent, gotSvc[1].EffectiveZoomFactor(115))
	}
	if gotSvc[2].ZoomPercent != 100 || gotSvc[2].EffectiveZoomPercent(115) != 100 {
		t.Fatalf("explicit 100 zoom = %d (eff %d), want 100 (eff 100)", gotSvc[2].ZoomPercent, gotSvc[2].EffectiveZoomPercent(115))
	}
}

func TestZoomPercentRejectsOutOfRange(t *testing.T) {
	for _, bad := range []int{-10, 1, 24, 501} {
		if err := ValidateZoomPercent(bad); err == nil {
			t.Fatalf("ValidateZoomPercent(%d) = nil, want error", bad)
		}
	}
	for _, good := range []int{0, 25, 100, 110, 500} {
		if err := ValidateZoomPercent(good); err != nil {
			t.Fatalf("ValidateZoomPercent(%d) = %v, want nil", good, err)
		}
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := SaveAppConfigTo(cfgPath, AppConfig{ZoomPercent: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAppConfigFrom(cfgPath); err == nil {
		t.Fatal("LoadAppConfigFrom accepted out-of-range zoom_percent")
	}

	svcPath := filepath.Join(dir, "services.json")
	if err := SaveTo(svcPath, []Spec{{ID: "a", Name: "A", URL: "https://a.example.com/", ZoomPercent: 600}}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(svcPath); err == nil {
		t.Fatal("LoadFrom accepted out-of-range zoom_percent")
	}
}

func TestAutoSuspendDefaultsRoundTripAndValidation(t *testing.T) {
	for _, bad := range []struct {
		enabled bool
		mins    int
	}{
		{true, 0},
		{true, -5},
		{true, 61},
		{false, -1},
		{false, 61},
	} {
		if err := ValidateAutoSuspend(bad.enabled, bad.mins); err == nil {
			t.Fatalf("ValidateAutoSuspend(%v, %d) = nil, want error", bad.enabled, bad.mins)
		}
	}
	for _, good := range []struct {
		enabled bool
		mins    int
	}{
		{false, 0},
		{false, 15},
		{true, 1},
		{true, 15},
		{true, 60},
	} {
		if err := ValidateAutoSuspend(good.enabled, good.mins); err != nil {
			t.Fatalf("ValidateAutoSuspend(%v, %d) = %v, want nil", good.enabled, good.mins, err)
		}
	}

	dir := t.TempDir()
	svcPath := filepath.Join(dir, "services.json")
	input := []Spec{
		{ID: "off", Name: "Off", URL: "https://a.example.com/"},
		{ID: "on", Name: "On", URL: "https://b.example.com/", AutoSuspendEnabled: true, AutoSuspendMinutes: 15},
		{ID: "kept", Name: "Kept", URL: "https://c.example.com/", AutoSuspendEnabled: false, AutoSuspendMinutes: 20},
	}
	if err := SaveTo(svcPath, input); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(svcPath)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].AutoSuspendEnabled || got[0].AutoSuspendMinutes != 0 {
		t.Fatalf("default auto-suspend = (%v, %d), want (false, 0)", got[0].AutoSuspendEnabled, got[0].AutoSuspendMinutes)
	}
	if got[0].EffectiveAutoSuspendMinutes(0) != 0 || got[0].EffectiveAutoSuspendMinutes(30) != 30 {
		t.Fatalf("off EffectiveAutoSuspendMinutes mismatch")
	}
	if !got[1].AutoSuspendEnabled || got[1].AutoSuspendMinutes != 15 {
		t.Fatalf("enabled auto-suspend = (%v, %d), want (true, 15)", got[1].AutoSuspendEnabled, got[1].AutoSuspendMinutes)
	}
	if got[1].EffectiveAutoSuspendMinutes(0) != 15 || got[1].EffectiveAutoSuspendMinutes(30) != 15 {
		t.Fatalf("on EffectiveAutoSuspendMinutes mismatch")
	}
	if got[2].AutoSuspendEnabled || got[2].AutoSuspendMinutes != 20 {
		t.Fatalf("disabled-with-mins = (%v, %d), want (false, 20)", got[2].AutoSuspendEnabled, got[2].AutoSuspendMinutes)
	}
	if got[2].EffectiveAutoSuspendMinutes(0) != 0 || got[2].EffectiveAutoSuspendMinutes(30) != 30 {
		t.Fatalf("kept EffectiveAutoSuspendMinutes mismatch")
	}

	if err := SaveTo(svcPath, []Spec{{ID: "bad", Name: "Bad", URL: "https://d.example.com/", AutoSuspendEnabled: true, AutoSuspendMinutes: 0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(svcPath); err == nil {
		t.Fatal("LoadFrom accepted enabled auto-suspend with 0 minutes")
	}
}
