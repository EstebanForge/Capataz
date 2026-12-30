package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/services"
)

func TestRetargetPasteAndMatchStyle(t *testing.T) {
	menu := mygo.NewMenu([]*mygo.MenuItem{{
		Label: "Edit",
		Submenu: []*mygo.MenuItem{
			{Role: mygo.RolePaste},
			{Role: mygo.RolePasteAndMatchStyle},
		},
	}})
	retargetPasteAndMatchStyle(menu)

	found, pasteOK := false, false
	for _, top := range menu.Items() {
		for _, item := range top.Submenu {
			switch item.Role {
			case mygo.RolePasteAndMatchStyle:
				found = true
				if item.Accelerator != "Cmd+Shift+V" {
					t.Fatalf("pasteAndMatchStyle accelerator = %q, want Cmd+Shift+V", item.Accelerator)
				}
			case mygo.RolePaste:
				pasteOK = item.Accelerator == "CmdOrCtrl+V"
			}
		}
	}
	if !found {
		t.Fatal("edit menu has no pasteAndMatchStyle item")
	}
	if !pasteOK {
		t.Fatal("paste accelerator changed")
	}
}

func TestVisibleServiceAtSkipsDisabled(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"},
		services.Spec{ID: "whatsapp", Name: "WhatsApp", URL: "https://web.whatsapp.com/", Disabled: true},
		services.Spec{ID: "jira", Name: "Jira", URL: "https://acme.atlassian.net/"},
	)

	if got := visibleServiceAt(app.runtime.RailSnapshot(), 0); got != nil {
		t.Fatalf("slot 0 = %v, want nil", got.spec.ID)
	}
	if got := visibleServiceAt(app.runtime.RailSnapshot(), 1); got == nil || got.spec.ID != "gmail" {
		t.Fatalf("slot 1 = %v, want gmail", got)
	}
	if got := visibleServiceAt(app.runtime.RailSnapshot(), 2); got == nil || got.spec.ID != "jira" {
		t.Fatalf("slot 2 = %v, want jira (skipping disabled whatsapp)", got)
	}
	if got := visibleServiceAt(app.runtime.RailSnapshot(), 3); got != nil {
		t.Fatalf("slot 3 = %v, want nil", got.spec.ID)
	}
}

func TestFilterSwitcherItemsRankingAndDisabled(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"},
		services.Spec{ID: "google-calendar", Name: "Google Calendar", URL: "https://calendar.google.com/"},
		services.Spec{ID: "google-chat", Name: "Google Chat", URL: "https://chat.google.com/"},
		services.Spec{ID: "discord", Name: "Discord", URL: "https://discord.com/app", Disabled: true},
		services.Spec{ID: "jira", Name: "Jira", URL: "https://acme.atlassian.net/"},
	)
	entries := app.runtime.RailSnapshot()

	all := filterSwitcherItems(entries, "")
	if len(all) != 4 {
		t.Fatalf("empty query returned %d items, want 4 visible", len(all))
	}
	if all[3].Entry.spec.ID != "jira" || all[3].Slot != 4 {
		t.Fatalf("last visible item = %+v, want jira at slot 4", all[3])
	}

	exact := filterSwitcherItems(entries, "JIRA")
	if len(exact) != 1 || exact[0].Entry.spec.ID != "jira" {
		t.Fatalf("exact query = %+v, want [jira]", exact)
	}

	subseq := filterSwitcherItems(entries, "gch")
	if len(subseq) != 1 || subseq[0].Entry.spec.ID != "google-chat" {
		t.Fatalf("subsequence query = %+v, want [google-chat]", subseq)
	}

	none := filterSwitcherItems(entries, "discord")
	if len(none) != 0 {
		t.Fatalf("disabled service matched: %+v", none)
	}
}

func TestShortcutsSwitchAndEscape(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"},
		services.Spec{ID: "slack", Name: "Slack", URL: "https://app.slack.com/client"},
		services.Spec{ID: "jira", Name: "Jira", URL: "https://acme.atlassian.net/"},
	)
	tt := ui.NewTester(app.view, 1000, 700)
	t.Cleanup(tt.Close)

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads in view: %v", u)
	}

	tt.Key(ui.Cmd, ui.Key2)
	tt.Advance(50 * time.Millisecond)
	if got := app.runtime.ActiveID().Peek(); got != "slack" {
		t.Fatalf("Cmd+2 activeID = %q, want slack", got)
	}

	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Advance(50 * time.Millisecond)
	if got := app.panelMode.Peek(); got != panelSettings {
		t.Fatalf("Cmd+, panelMode = %q, want settings", got)
	}

	tt.Key(0, ui.KeyEscape)
	tt.Advance(50 * time.Millisecond)
	if got := app.panelMode.Peek(); got != panelSettings {
		t.Fatalf("Escape panelMode = %q, want settings preserved", got)
	}
}

func TestQuickSwitcherOpenFilterAndSelect(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"},
		services.Spec{ID: "slack", Name: "Slack", URL: "https://app.slack.com/client"},
		services.Spec{ID: "jira", Name: "Jira", URL: "https://acme.atlassian.net/"},
	)
	tt := ui.NewTester(app.view, 1000, 700)
	t.Cleanup(tt.Close)

	tt.Key(ui.Cmd, ui.KeyK)
	tt.Advance(50 * time.Millisecond)
	if !app.switcher.open.Peek() {
		t.Fatal("Cmd+K did not open quick switcher")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads with quick switcher open: %v", u)
	}

	app.moveSwitcherSelection(1)
	app.moveSwitcherSelection(1)
	app.confirmSwitcherSelection()
	tt.Advance(50 * time.Millisecond)

	if app.switcher.open.Peek() {
		t.Fatal("quick switcher remained open after confirm")
	}
	if got := app.runtime.ActiveID().Peek(); got != "jira" {
		t.Fatalf("activeID = %q, want jira", got)
	}
}

func TestFilterSwitcherItemsTenthSlot(t *testing.T) {
	specs := make([]services.Spec, 0, 10)
	for i := 0; i < 10; i++ {
		id := "svc" + string(rune('a'+i))
		specs = append(specs, services.Spec{ID: id, Name: id, URL: "https://" + id + ".example.com/"})
	}
	app := newTestApp(t, specs...)
	items := filterSwitcherItems(app.runtime.RailSnapshot(), "")
	if len(items) != 10 || items[9].Slot != 10 {
		t.Fatalf("tenth item = %+v, want slot 10", items[9])
	}
}

func BenchmarkFilterSwitcherItems(b *testing.B) {
	catalog := services.Catalog()
	entries := make([]*serviceEntry, 0, len(catalog))
	for _, spec := range catalog {
		entries = append(entries, &serviceEntry{spec: spec})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = filterSwitcherItems(entries, "gm")
	}
}
