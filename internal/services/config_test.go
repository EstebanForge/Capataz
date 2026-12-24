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
