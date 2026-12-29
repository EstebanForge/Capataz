package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/adblock"
	"github.com/EstebanForge/Capataz/internal/services"
)

// newTestApp builds the app against a throwaway user configuration
// directory so no test reads or writes the user's real services.json,
// sessions, or mods.
func newTestApp(t *testing.T, specs ...services.Spec) *capatazApp {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := newCapatazApp(specs, services.AppConfig{})
	app.iconLoader = nil
	return app
}

func alphaBeta() []services.Spec {
	return []services.Spec{
		{ID: "alpha", Name: "Alpha", URL: "https://alpha.example.com/"},
		{ID: "beta", Name: "Beta", URL: "https://beta.example.com/"},
	}
}

func mustShow(t *testing.T, texts []string, want string) {
	t.Helper()
	if !slices.Contains(texts, want) {
		t.Fatalf("text %q not shown; got %q", want, texts)
	}
}

func mustNotShow(t *testing.T, texts []string, unwanted string) {
	t.Helper()
	if slices.Contains(texts, unwanted) {
		t.Fatalf("text %q still shown; got %q", unwanted, texts)
	}
}

func TestServicesPanelTracksSignalReads(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestSettingsPanelTracksSignalReads(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.settingsPanel, 900, 700)
	t.Cleanup(tt.Close)
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
}

func TestServiceDetailPaneFollowsSelection(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	mustShow(t, tt.Texts(), "Session: svc-alpha")
	mustNotShow(t, tt.Texts(), "Session: svc-beta")

	app.panels.loadEntry(app.panels.svcList()[1], true)
	tt.Advance(100 * time.Millisecond)

	texts := tt.Texts()
	mustShow(t, texts, "Beta")
	mustShow(t, texts, "Session: svc-beta")
	mustNotShow(t, texts, "Session: svc-alpha")
}

func TestAdBlockStatusTextFollowsSignal(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.settingsPanel, 900, 700)
	t.Cleanup(tt.Close)

	mustShow(t, tt.Texts(), "Not loaded yet")

	app.adblock.status.Set([]adblock.ListStatus{
		{ID: "easylist", Name: "EasyList", Kept: 41, Dropped: 7, Ready: true},
	})
	tt.Advance(100 * time.Millisecond)

	mustShow(t, tt.Texts(), "41 filters kept, 7 dropped")
}

func TestServiceDetailPaneOptionsEditor(t *testing.T) {
	app := newTestApp(t, services.Spec{
		ID:      "harvest",
		Name:    "Harvest",
		URL:     "https://{{workspace}}.harvestapp.com/",
		Options: map[string]string{"workspace": "acme"},
	})
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	texts := tt.Texts()
	mustShow(t, texts, "Options")
	mustShow(t, texts, "workspace")
	mustShow(t, texts, "acme")
}

func TestServiceDetailPaneHidesOptionsWithoutPlaceholders(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	mustNotShow(t, tt.Texts(), "Options")
}

func TestAddServiceDialogPresetPrefill(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	app.panels.resetAddDialog()
	app.panels.addOpen.Set(true)
	tt.Advance(100 * time.Millisecond)

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}
	mustShow(t, tt.Texts(), "Custom Service")
	mustShow(t, tt.Texts(), "https://")

	app.panels.addPreset.Set("harvest")
	tt.Advance(100 * time.Millisecond)

	texts := tt.Texts()
	mustShow(t, texts, "workspace")
	mustShow(t, texts, "Harvest")
	mustShow(t, texts, "https://{{workspace}}.harvestapp.com/")
	mustShow(t, texts, "id.getharvest.com")

	app.panels.addPreset.Set("jira")
	tt.Advance(100 * time.Millisecond)

	texts = tt.Texts()
	mustShow(t, texts, "site")
	mustShow(t, texts, "https://{{site}}.atlassian.net/")
	mustNotShow(t, texts, "workspace")

	app.panels.addPreset.Set(addPresetCustom)
	tt.Advance(100 * time.Millisecond)

	texts = tt.Texts()
	mustShow(t, texts, "https://")
	mustNotShow(t, texts, "workspace")
	mustNotShow(t, texts, "Harvest")
}

func TestResetAddDialog(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	app.panels.addPreset.Set("harvest")
	app.panels.addName.Set("Stale")
	app.panels.addURL.Set("https://stale.example.com/")
	app.panels.addHosts.Set("stale.example.com")
	app.panels.addOptionSignal("workspace").Set("stale")

	app.panels.resetAddDialog()

	if got := app.panels.addPreset.Peek(); got != addPresetCustom {
		t.Errorf("preset = %q, want %q", got, addPresetCustom)
	}
	if got := app.panels.addName.Peek(); got != "" {
		t.Errorf("name = %q, want empty", got)
	}
	if got := app.panels.addURL.Peek(); got != "https://" {
		t.Errorf("URL = %q, want https://", got)
	}
	if got := app.panels.addHosts.Peek(); got != "" {
		t.Errorf("hosts = %q, want empty", got)
	}
	if got := app.panels.addOptionValue("workspace"); got != "" {
		t.Errorf("workspace = %q, want empty", got)
	}
	if got := app.panels.addPlaceholders.Peek(); got != nil {
		t.Errorf("placeholders = %v, want none", got)
	}
}

func TestAllocServiceID(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"})

	if got := app.runtime.AllocID("gmail"); got != "gmail-2" {
		t.Errorf("allocServiceID(gmail) = %q, want gmail-2", got)
	}
	e := app.runtime.Add(services.Spec{ID: "gmail-2", Name: "Gmail", URL: "https://mail.google.com/"})
	if got := app.runtime.AllocID("gmail"); got != "gmail-3" {
		t.Errorf("allocServiceID(gmail) = %q, want gmail-3", got)
	}
	if got := app.runtime.AllocID("whatsapp"); got != "whatsapp" {
		t.Errorf("allocServiceID(whatsapp) = %q, want whatsapp", got)
	}
	if got := e.session.Name(); got != "svc-gmail-2" {
		t.Errorf("session name = %q, want svc-gmail-2", got)
	}
	if got := e.spec.SessionName(); got != "svc-gmail-2" {
		t.Errorf("spec.SessionName() = %q, want svc-gmail-2", got)
	}
}

func TestEditedOptions(t *testing.T) {
	app := newTestApp(t, services.Spec{
		ID:  "harvest",
		URL: "https://{{workspace}}.harvestapp.com/",
	})
	ps := app.panels
	ps.editOptionSignal("workspace").Set("  acme ")

	opts := ps.editedOptions("https://{{workspace}}.harvestapp.com/", nil)
	if got := opts["workspace"]; got != "acme" {
		t.Errorf("workspace = %q, want acme", got)
	}
	if opts := ps.editedOptions("https://plain.example.com/", opts); opts != nil {
		t.Errorf("editedOptions without placeholders = %v, want nil", opts)
	}
	prev := map[string]string{"keep": "me"}
	opts = ps.editedOptions("https://{{keep}}.example.com/", prev)
	if got := opts["keep"]; got != "me" {
		t.Errorf("keep = %q, want me (previous value kept without a signal)", got)
	}
	ps.editOptionSignal("workspace").Set("   ")
	if opts := ps.editedOptions("https://{{workspace}}.harvestapp.com/", nil); opts != nil {
		t.Errorf("empty option = %v, want nil", opts)
	}
}

func TestConfirmAddServiceAllocatesPresetIDs(t *testing.T) {
	// The icon loader runs as a goroutine and writes to the cache dir on
	// fetch success, so keep it off the user's real cache.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	addPreset := func(presetID, optionValue string) {
		app.panels.resetAddDialog()
		app.panels.addOpen.Set(true)
		tt.Advance(100 * time.Millisecond)
		app.panels.addPreset.Set(presetID)
		tt.Advance(100 * time.Millisecond)
		if optionValue != "" {
			for _, name := range app.panels.addPlaceholders.Peek() {
				app.panels.addOptionSignal(name).Set(optionValue)
			}
		}
		app.confirmAddService()
		tt.Advance(100 * time.Millisecond)
	}

	addPreset("gmail", "")
	addPreset("gmail", "")
	addPreset("asana-harvest", "")
	addPreset("harvest", "acme")

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads: %v", u)
	}

	gmail := app.runtime.ByID("gmail")
	if gmail == nil {
		t.Fatalf("first gmail add did not use the canonical preset ID; list: %v", app.panels.svcList())
	}
	if got := gmail.session.Name(); got != "svc-gmail" {
		t.Errorf("gmail session = %q, want svc-gmail", got)
	}
	harvest := app.runtime.ByID("harvest")
	if harvest == nil {
		t.Fatalf("harvest add did not use the canonical preset ID; list: %v", app.panels.svcList())
	}
	if got := harvest.session.Name(); got != "svc-harvest" {
		t.Errorf("harvest session = %q, want svc-harvest", got)
	}
	if got := harvest.spec.ResolvedURL(); got != "https://acme.harvestapp.com/" {
		t.Errorf("harvest resolved URL = %q, want https://acme.harvestapp.com/", got)
	}
	if !slices.Equal(harvest.spec.InAppHosts, []string{"id.getharvest.com"}) {
		t.Errorf("harvest in-app hosts = %v, want [id.getharvest.com]", harvest.spec.InAppHosts)
	}

	if got := app.runtime.ByID("gmail-2").session.Name(); got != "svc-gmail-2" {
		t.Errorf("gmail-2 session = %q, want svc-gmail-2", got)
	}
	// asana-harvest differs from its display name, so it only lands on
	// the canonical preset ID when the preset wins over slugify(name).
	asana := app.runtime.ByID("asana-harvest")
	if asana == nil {
		t.Fatalf("asana add did not use the canonical preset ID; list: %v", app.panels.svcList())
	}
	if got := asana.session.Name(); got != "svc-asana-harvest" {
		t.Errorf("asana session = %q, want svc-asana-harvest", got)
	}

	path, err := services.ConfigPath()
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	specs, err := services.LoadFrom(path)
	if err != nil {
		t.Fatalf("reload services: %v", err)
	}
	ids := make([]string, 0, len(specs))
	for _, spec := range specs {
		ids = append(ids, spec.ID)
	}
	if want := []string{"alpha", "beta", "gmail", "gmail-2", "asana-harvest", "harvest"}; !slices.Equal(ids, want) {
		t.Errorf("services.json IDs = %v, want %v", ids, want)
	}

	// The detail pane follows the newly added service, and the harvest
	// URL template brings up its Options editor with the value just set.
	mustShow(t, tt.Texts(), "Session: svc-harvest")
	mustShow(t, tt.Texts(), "workspace")
	mustShow(t, tt.Texts(), "acme")
}

func TestConfirmAddServiceInheritsPresetAuthPopupPaths(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	app.panels.resetAddDialog()
	app.panels.addOpen.Set(true)
	tt.Advance(100 * time.Millisecond)
	app.panels.addPreset.Set("figma")
	tt.Advance(100 * time.Millisecond)
	app.confirmAddService()
	tt.Advance(100 * time.Millisecond)

	figma := app.runtime.ByID("figma")
	if figma == nil {
		t.Fatalf("figma not added; list: %v", app.panels.svcList())
	}
	preset, ok := catalogPreset("figma")
	if !ok {
		t.Fatal("figma preset missing from catalog")
	}
	if !slices.Equal(figma.spec.AuthPopupPaths, preset.AuthPopupPaths) {
		t.Errorf("figma auth_popup_paths = %v, want preset %v", figma.spec.AuthPopupPaths, preset.AuthPopupPaths)
	}
}

func TestConfirmAddServiceRequiresPlaceholderOption(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.servicesPanel, 900, 700)
	t.Cleanup(tt.Close)

	app.panels.resetAddDialog()
	app.panels.addOpen.Set(true)
	tt.Advance(100 * time.Millisecond)
	app.panels.addPreset.Set("jira")
	tt.Advance(100 * time.Millisecond)

	app.confirmAddService()
	tt.Advance(100 * time.Millisecond)
	if app.runtime.ByID("jira") != nil {
		t.Fatalf("jira was added without its site option")
	}
	if got := app.status.Peek(); !strings.Contains(got, "site") {
		t.Errorf("status = %q, want a missing site option message", got)
	}
	if !app.panels.addOpen.Peek() {
		t.Errorf("add dialog closed after a rejected add")
	}

	app.panels.addOptionSignal("site").Set("acme")
	app.confirmAddService()
	tt.Advance(100 * time.Millisecond)
	jira := app.runtime.ByID("jira")
	if jira == nil {
		t.Fatalf("jira add with site option failed: %q", app.status.Peek())
	}
	if got := jira.spec.ResolvedURL(); got != "https://acme.atlassian.net/" {
		t.Errorf("jira resolved URL = %q", got)
	}
}

func TestServiceSetupErrorShownInView(t *testing.T) {
	app := newTestApp(t, services.Spec{
		ID:   "jira",
		Name: "Jira",
		URL:  "https://{{site}}.atlassian.net/",
	})
	tt := ui.NewTester(func() { app.serviceSetupError() }, 700, 500)
	t.Cleanup(tt.Close)

	texts := tt.Texts()
	mustShow(t, texts, "Jira needs setup")
	mustShow(t, texts, "Jira needs the site option in services.json")
	mustShow(t, texts, "URL template: https://{{site}}.atlassian.net/")
	mustShow(t, texts, "Open Services & Mods")

	entry := app.runtime.ByID("jira")
	next := entry.spec
	next.Options = map[string]string{"site": "acme"}
	app.runtime.UpdateSpec(entry, next)
	tt.Advance(100 * time.Millisecond)
	mustNotShow(t, tt.Texts(), "Jira needs the site option in services.json")
}

func TestRevokeTokenOnSave(t *testing.T) {
	harvest := func(opts map[string]string) services.Spec {
		return services.Spec{
			ID:      "harvest",
			URL:     "https://{{workspace}}.harvestapp.com/",
			Options: opts,
		}
	}
	cases := []struct {
		name string
		old  services.Spec
		cur  services.Spec
		want bool
	}{
		{
			name: "unchanged",
			old:  harvest(map[string]string{"workspace": "acme"}),
			cur:  harvest(map[string]string{"workspace": "acme"}),
			want: false,
		},
		{
			name: "option edit moves the resolved origin while the template is identical",
			old:  harvest(map[string]string{"workspace": "acme"}),
			cur:  harvest(map[string]string{"workspace": "x@evil.com/"}),
			want: true,
		},
		{
			name: "option resolved after being unset",
			old:  harvest(nil),
			cur:  harvest(map[string]string{"workspace": "acme"}),
			want: true,
		},
		{
			name: "URL template change",
			old:  harvest(nil),
			cur:  services.Spec{ID: "harvest", URL: "https://example.com/"},
			want: true,
		},
		{
			name: "service disabled",
			old:  services.Spec{ID: "a", URL: "https://a.example.com/"},
			cur:  services.Spec{ID: "a", URL: "https://a.example.com/", Disabled: true},
			want: true,
		},
		{
			name: "mod disabled",
			old:  services.Spec{ID: "a", URL: "https://a.example.com/"},
			cur:  services.Spec{ID: "a", URL: "https://a.example.com/", ModDisabled: true},
			want: true,
		},
		{
			name: "name only",
			old:  services.Spec{ID: "a", Name: "A", URL: "https://a.example.com/"},
			cur:  services.Spec{ID: "a", Name: "B", URL: "https://a.example.com/"},
			want: false,
		},
	}
	for _, tc := range cases {
		if got := revokeTokenOnSave(tc.old, tc.cur); got != tc.want {
			t.Errorf("%s: revokeTokenOnSave = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSaveSelectedServicePersistsOptions(t *testing.T) {
	app := newTestApp(t, services.Spec{
		ID:      "harvest",
		Name:    "Harvest",
		URL:     "https://{{workspace}}.harvestapp.com/",
		Options: map[string]string{"workspace": "old"},
	})

	app.panels.editOptionSignal("workspace").Set("acme")
	app.saveSelectedService()

	e := app.runtime.ByID("harvest")
	if got := e.spec.Options["workspace"]; got != "acme" {
		t.Fatalf("spec option = %q, want acme", got)
	}
	if got := e.spec.ResolvedURL(); got != "https://acme.harvestapp.com/" {
		t.Fatalf("resolved URL = %q, want https://acme.harvestapp.com/", got)
	}

	path, err := services.ConfigPath()
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	specs, err := services.LoadFrom(path)
	if err != nil {
		t.Fatalf("reload services: %v", err)
	}
	var saved *services.Spec
	for i := range specs {
		if specs[i].ID == "harvest" {
			saved = &specs[i]
		}
	}
	if saved == nil {
		t.Fatalf("harvest missing from %v", specs)
	}
	if got := saved.Options["workspace"]; got != "acme" {
		t.Errorf("services.json option = %q, want acme", got)
	}
	if got := saved.ResolvedURL(); got != "https://acme.harvestapp.com/" {
		t.Errorf("services.json resolved URL = %q, want https://acme.harvestapp.com/", got)
	}
}

func TestSaveSelectedServiceRejectsInvalidAuthPopupPath(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "figma", Name: "Figma", URL: "https://www.figma.com/", AuthPopupPaths: []string{"sso"}})
	app.panels.editAuthPopupPaths.Set("/sso")
	app.saveSelectedService()

	if got := app.status.Peek(); !strings.Contains(got, "Save failed") {
		t.Fatalf("status = %q, want save failure", got)
	}
	if got := app.runtime.ByID("figma").spec.AuthPopupPaths; !slices.Equal(got, []string{"sso"}) {
		t.Fatalf("auth_popup_paths mutated on rejected save: %v", got)
	}
}

func TestSaveSelectedServicePersistsAuthPopupPaths(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "figma", Name: "Figma", URL: "https://www.figma.com/", AuthPopupPaths: []string{"sso"}})
	app.panels.editAuthPopupPaths.Set("SSO, oauth")
	app.saveSelectedService()

	if got := app.runtime.ByID("figma").spec.AuthPopupPaths; !slices.Equal(got, []string{"sso", "oauth"}) {
		t.Fatalf("auth_popup_paths = %v, want normalized [sso oauth]", got)
	}
}

func TestNeedsReloadOnSave(t *testing.T) {
	base := services.Spec{
		ID:      "harvest",
		Name:    "Harvest",
		URL:     "https://{{workspace}}.harvestapp.com/",
		Options: map[string]string{"workspace": "one"},
	}
	renamed := base
	renamed.Name = "Harvest Work"
	if needsReloadOnSave(base, renamed) {
		t.Fatal("rename alone should not trigger reload")
	}
	optChanged := base
	optChanged.Options = map[string]string{"workspace": "two"}
	if !needsReloadOnSave(base, optChanged) {
		t.Fatal("option change should trigger reload")
	}
	uaChanged := base
	uaChanged.UserAgent = "CustomUA/1.0"
	if !needsReloadOnSave(base, uaChanged) {
		t.Fatal("user agent change should trigger reload")
	}
	modToggled := base
	modToggled.ModDisabled = true
	if !needsReloadOnSave(base, modToggled) {
		t.Fatal("mod toggle should trigger reload")
	}
}

func TestHideOrRemoveActiveSwitchesToNextEnabled(t *testing.T) {
	app := newTestApp(t,
		services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"},
		services.Spec{ID: "hidden", Name: "Hidden", URL: "https://hidden.example.com/", Disabled: true},
		services.Spec{ID: "jira", Name: "Jira", URL: "https://acme.atlassian.net/"},
	)
	app.runtime.SetActiveID("gmail")
	app.panelMode.Set(panelServices)
	app.panels.loadEntry(app.runtime.ByID("gmail"), true)
	app.panels.editEnabled.Set(false)
	app.saveSelectedService()

	if got := app.runtime.ActiveID().Peek(); got != "jira" {
		t.Fatalf("after hiding active, activeID = %q, want jira", got)
	}
	if got := app.panelMode.Peek(); got != panelServices {
		t.Fatalf("hiding active service changed panelMode to %q", got)
	}

	app.panels.removeTargetID.Set("jira")
	app.confirmRemoveService()
	if got := app.runtime.ActiveID().Peek(); got != "" {
		t.Fatalf("after removing last enabled service, activeID = %q, want empty", got)
	}
	if got := app.panelMode.Peek(); got != panelServices {
		t.Fatalf("removing active service changed panelMode to %q", got)
	}
}

func TestAboutDialogRendersWithoutUntrackedReads(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.view, 900, 700)
	t.Cleanup(tt.Close)

	app.openAbout()
	tt.Advance(50 * time.Millisecond)
	if !app.aboutOpen.Peek() {
		t.Fatal("openAbout() did not open dialog")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked reads with about dialog open: %v", u)
	}
	mustShow(t, tt.Texts(), "About Capataz")

	tt.Key(0, ui.KeyEscape)
	tt.Advance(50 * time.Millisecond)
	if app.aboutOpen.Peek() {
		t.Fatal("Escape did not close about dialog")
	}
}

func TestMainViewResizeKeepsCleanLayout(t *testing.T) {
	app := newTestApp(t, alphaBeta()...)
	tt := ui.NewTester(app.view, 1280, 820)
	t.Cleanup(tt.Close)

	for _, sz := range [][2]float32{{720, 480}, {1440, 900}, {960, 640}} {
		tt.Resize(sz[0], sz[1])
		tt.Advance(50 * time.Millisecond)
		if u := tt.Untracked(); len(u) > 0 {
			t.Fatalf("untracked reads after resize to %.0fx%.0f: %v", sz[0], sz[1], u)
		}
	}
}

func TestSaveSelectedServicePersistsAndValidatesZoom(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"})
	entry := app.runtime.ByID("gmail")
	app.panels.loadEntry(entry, true)

	app.panels.editZoom.Set("15")
	app.saveSelectedService()
	if entry.spec.ZoomPercent != 0 {
		t.Fatalf("invalid zoom saved: %d", entry.spec.ZoomPercent)
	}
	if !strings.Contains(app.status.Peek(), "Save failed:") {
		t.Fatalf("status = %q, want Save failed", app.status.Peek())
	}

	app.panels.editZoom.Set("120")
	app.saveSelectedService()
	if entry.spec.ZoomPercent != 120 {
		t.Fatalf("entry ZoomPercent = %d, want 120", entry.spec.ZoomPercent)
	}

	path, err := services.ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := services.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded[0].ZoomPercent != 120 {
		t.Fatalf("persisted ZoomPercent = %d, want 120", loaded[0].ZoomPercent)
	}

	app.panels.editZoom.Set("")
	app.saveSelectedService()
	if entry.spec.ZoomPercent != 0 {
		t.Fatalf("cleared ZoomPercent = %d, want 0", entry.spec.ZoomPercent)
	}
}

func TestSaveSelectedServicePersistsAndValidatesAutoSuspend(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"})
	entry := app.runtime.ByID("gmail")
	app.panels.loadEntry(entry, true)

	app.panels.editAutoSuspend.Set(true)
	app.panels.editAutoSuspendMins.Set("0")
	app.saveSelectedService()
	if entry.spec.AutoSuspendEnabled {
		t.Fatal("invalid auto-suspend saved as enabled")
	}
	if !strings.Contains(app.status.Peek(), "Save failed:") {
		t.Fatalf("status = %q, want Save failed", app.status.Peek())
	}

	app.panels.editAutoSuspendMins.Set("61")
	app.saveSelectedService()
	if entry.spec.AutoSuspendEnabled {
		t.Fatal("out-of-range auto-suspend saved as enabled")
	}

	app.panels.editAutoSuspendMins.Set("15")
	app.saveSelectedService()
	if !entry.spec.AutoSuspendEnabled || entry.spec.AutoSuspendMinutes != 15 {
		t.Fatalf("entry auto-suspend = (%v, %d), want (true, 15)", entry.spec.AutoSuspendEnabled, entry.spec.AutoSuspendMinutes)
	}

	path, err := services.ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := services.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded[0].AutoSuspendEnabled || loaded[0].AutoSuspendMinutes != 15 {
		t.Fatalf("persisted auto-suspend = (%v, %d), want (true, 15)", loaded[0].AutoSuspendEnabled, loaded[0].AutoSuspendMinutes)
	}

	app.panels.editAutoSuspend.Set(false)
	app.panels.editAutoSuspendMins.Set("999")
	app.saveSelectedService()
	if entry.spec.AutoSuspendEnabled || entry.spec.AutoSuspendMinutes != 15 {
		t.Fatalf("disabled entry auto-suspend = (%v, %d), want (false, 15)", entry.spec.AutoSuspendEnabled, entry.spec.AutoSuspendMinutes)
	}

	app.panels.editAutoSuspend.Set(true)
	app.panels.editAutoSuspendMins.Set("")
	app.saveSelectedService()
	if !entry.spec.AutoSuspendEnabled || entry.spec.AutoSuspendMinutes != services.DefaultServiceAutoSuspendMinutes {
		t.Fatalf("blank minutes auto-suspend = (%v, %d), want (true, default)", entry.spec.AutoSuspendEnabled, entry.spec.AutoSuspendMinutes)
	}
}

func TestDisplayIconUsesGrayscaleWhenSuspended(t *testing.T) {
	app := newTestApp(t, services.Spec{ID: "gmail", Name: "Gmail", URL: "https://mail.google.com/"})
	e := app.runtime.ByID("gmail")
	colorSrc := &ui.Bitmap{}
	graySrc := &ui.Bitmap{}
	e.icon.Set(colorSrc)
	e.iconGray.Set(graySrc)

	if got := e.displayIcon(); got != colorSrc {
		t.Fatal("active entry did not return color icon")
	}
	e.applyLifecycle(eventWebViewCreated)
	e.applyLifecycle(eventServiceSuspended)
	if got := e.displayIcon(); got != graySrc {
		t.Fatal("suspended entry did not return grayscale icon")
	}
	e.applyLifecycle(eventServiceResumed)
	if got := e.displayIcon(); got != colorSrc {
		t.Fatal("resumed entry did not return color icon")
	}
}
