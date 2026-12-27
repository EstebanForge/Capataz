package main

import "testing"

func TestShouldHideOnClose(t *testing.T) {
	cases := []struct {
		name        string
		quitting    bool
		closeToTray bool
		trayReady   bool
		state       trayHostState
		want        bool
	}{
		{"present and enabled", false, true, true, trayHostPresent, true},
		{"unknown fails closed", false, true, true, trayHostUnknown, false},
		{"absent fails closed", false, true, true, trayHostAbsent, false},
		{"quitting", true, true, true, trayHostPresent, false},
		{"close to tray off", false, false, true, trayHostPresent, false},
		{"no tray instance", false, true, false, trayHostPresent, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldHideOnClose(tc.quitting, tc.closeToTray, tc.trayReady, tc.state); got != tc.want {
				t.Fatalf("shouldHideOnClose = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTrayStateNeedsShow(t *testing.T) {
	if !trayStateNeedsShow(trayHostPresent, trayHostAbsent, true) {
		t.Fatal("lost tray host should restore a hidden window")
	}
	if trayStateNeedsShow(trayHostAbsent, trayHostAbsent, true) {
		t.Fatal("unchanged absent tray host should not show the window")
	}
	if trayStateNeedsShow(trayHostPresent, trayHostAbsent, false) {
		t.Fatal("visible window should not be shown again")
	}
}

func TestStopTrayProbeResetsState(t *testing.T) {
	app := newTestApp(t)
	app.trayHost.Set(trayHostPresent)
	app.stopTrayProbe()
	if got := app.trayHost.Peek(); got != trayHostUnknown {
		t.Fatalf("tray host after stop = %v, want unknown", got)
	}
}
