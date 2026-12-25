package main

import (
	"slices"
	"testing"

	"github.com/EstebanForge/Capataz/internal/services"
)

func TestSettingsFormConfigRoundTrip(t *testing.T) {
	old := services.AppConfig{
		UserAgent:            "OldUA",
		GlobalMods:           []string{"dark-scrollbars"},
		CloseToTray:          true,
		IdleSuspendMinutes:   15,
		AdBlock:              boolPtrTest(false),
		AdBlockDisabledLists: []string{"easylist"},
	}
	form := newSettingsForm(old)
	got, err := form.Config()
	if err != nil {
		t.Fatal(err)
	}
	if got.UserAgent != old.UserAgent || got.CloseToTray != old.CloseToTray || got.IdleSuspendMinutes != old.IdleSuspendMinutes {
		t.Fatalf("Config = %+v, want %+v", got, old)
	}
	if !slices.Equal(got.GlobalMods, old.GlobalMods) || !slices.Equal(got.AdBlockDisabledLists, old.AdBlockDisabledLists) {
		t.Fatalf("Config lists = %+v, want %+v", got, old)
	}
	if got.AdBlockEnabled() != false {
		t.Fatal("AdBlockEnabled = true, want false")
	}

	form.userAgent.Set("NewUA")
	form.globalMods.Set("a, b")
	form.idleSuspend.Set("30")
	form.adBlock.Set(true)
	form.adListEnabled["easylist"].Set(true)
	form.adListEnabled["easyprivacy"].Set(false)
	got, err = form.Config()
	if err != nil {
		t.Fatal(err)
	}
	if got.UserAgent != "NewUA" || got.IdleSuspendMinutes != 30 || !got.AdBlockEnabled() {
		t.Fatalf("Config after edits = %+v", got)
	}
	if !slices.Equal(got.GlobalMods, []string{"a", "b"}) || !slices.Equal(got.AdBlockDisabledLists, []string{"easyprivacy"}) {
		t.Fatalf("lists after edits = %+v", got)
	}
}

func TestSettingsFormRejectsBadIdleMinutes(t *testing.T) {
	for _, raw := range []string{"abc", "-1", "10081"} {
		form := newSettingsForm(services.AppConfig{})
		form.idleSuspend.Set(raw)
		if _, err := form.Config(); err == nil {
			t.Fatalf("Config(%q) = nil error, want error", raw)
		}
	}
}

func TestSettingsFormDiff(t *testing.T) {
	base := services.AppConfig{UserAgent: "UA", GlobalMods: []string{"a"}, AdBlock: boolPtrTest(true)}

	if eff := settingsDiff(base, base); eff.ReloadServices || eff.AdblockChanged {
		t.Fatalf("identical config effects = %+v", eff)
	}

	ua := base
	ua.UserAgent = "OtherUA"
	if eff := settingsDiff(base, ua); !eff.ReloadServices || eff.AdblockChanged {
		t.Fatalf("UA change effects = %+v", eff)
	}

	ad := base
	ad.AdBlock = boolPtrTest(false)
	if eff := settingsDiff(base, ad); eff.ReloadServices || !eff.AdblockChanged {
		t.Fatalf("adblock change effects = %+v", eff)
	}

	lists := base
	lists.AdBlockDisabledLists = []string{"easylist"}
	if eff := settingsDiff(base, lists); !eff.AdblockChanged {
		t.Fatalf("list change effects = %+v", eff)
	}
}

func TestSettingsFormLoadResets(t *testing.T) {
	form := newSettingsForm(services.AppConfig{UserAgent: "A"})
	form.userAgent.Set("B")
	form.Load(services.AppConfig{UserAgent: "C", IdleSuspendMinutes: 45})
	if form.userAgent.Peek() != "C" || form.idleSuspend.Peek() != "45" {
		t.Fatalf("Load did not reset form: ua=%q idle=%q", form.userAgent.Peek(), form.idleSuspend.Peek())
	}
}

func TestSettingsDiffGlobalModsOnly(t *testing.T) {
	base := services.AppConfig{GlobalMods: []string{"a"}}
	next := base
	next.GlobalMods = []string{"a", "b"}
	eff := settingsDiff(base, next)
	if !eff.ReloadServices || eff.AdblockChanged {
		t.Fatalf("GlobalMods-only effects = %+v", eff)
	}
}

func TestSettingsDiffNoEffectFields(t *testing.T) {
	base := services.AppConfig{CloseToTray: false, IdleSuspendMinutes: 0}
	next := base
	next.CloseToTray = true
	next.IdleSuspendMinutes = 60
	if eff := settingsDiff(base, next); eff.ReloadServices || eff.AdblockChanged {
		t.Fatalf("no-effect fields changed effects = %+v", eff)
	}
}
