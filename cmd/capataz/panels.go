package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/adblock"
	"github.com/EstebanForge/Capataz/internal/icons"
	"github.com/EstebanForge/Capataz/internal/mods"
	"github.com/EstebanForge/Capataz/internal/services"
)

type panelMode string

const (
	panelService  panelMode = "service"
	panelServices panelMode = "services"
	panelSettings panelMode = "settings"
)

// addPresetCustom is the add-service dialog preset value for manual entry.
const addPresetCustom = "custom"

var (
	slugStripRe = regexp.MustCompile(`[^a-z0-9_-]+`)

	panelBodySt = s.Of(
		s.Grow(1),
		s.Width(s.Fill),
		s.Padding(18, 22),
		s.Gap(14),
		s.Background(s.Hex("#263846")),
		s.Overflow(s.Scroll),
	)
	panelSplitSt = s.Of(
		s.Grow(1),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Hex("#263846")),
		s.Overflow(s.Clip),
	)
	panelListSt = s.Of(
		s.Width(256),
		s.Shrink(0),
		s.Height(s.Fill),
		s.Padding(12),
		s.Gap(6),
		s.Background(s.Hex("#20212b")),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(frameBorderColor),
		s.Overflow(s.Scroll),
	)
	panelDetailSt = s.Of(
		s.Grow(1),
		s.Height(s.Fill),
		s.Padding(20, 24),
		s.Gap(14),
		s.Overflow(s.Scroll),
	)
	panelRowSt = s.Of(
		s.Width(s.Fill),
		s.Padding(8, 10),
		s.Radius(8),
		s.Gap(8),
		s.Align(s.Center),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.RGBA(254, 215, 165, 0.08))),
	)
	panelRowActiveSt = s.Of(
		panelRowSt,
		s.Background(s.Hex("#534145")),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(254, 215, 165, 0.35)),
	)
	miniTileSt = s.Of(
		s.Width(28),
		s.Height(28),
		s.Radius(8),
		s.Shrink(0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(tileBg),
		s.TextColor(tileTextColor),
		s.Overflow(s.Clip),
	)
	fieldLabelSt = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Hex("#dedcdc")),
	)
	inputSt = s.Of(
		s.Width(s.Fill),
		s.Padding(7, 10),
		s.Radius(6),
		s.Background(s.Hex("#2d4354")),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(115, 118, 106, 0.65)),
		s.TextColor(s.Hex("#dedcdc")),
		s.FontSize(13),
	)
	primaryBtnSt = s.Of(
		s.Padding(7, 14),
		s.Radius(7),
		s.Background(s.Hex("#fed7a5")),
		s.TextColor(s.Hex("#20212b")),
		s.FontSize(13),
		s.FontWeight(s.Semibold),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Hex("#f5c689"))),
	)
	dangerBtnSt = s.Of(
		s.Padding(6, 12),
		s.Radius(7),
		s.Background(s.RGBA(180, 24, 45, 0.18)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(180, 24, 45, 0.65)),
		s.TextColor(s.Hex("#dedcdc")),
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.RGBA(180, 24, 45, 0.35))),
	)
	smallIconBtnSt = s.Of(
		s.Width(22),
		s.Height(22),
		s.Radius(5),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.RGBA(255, 255, 255, 0.06)),
		s.TextColor(s.Hex("#dedcdc")),
		s.FontSize(11),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.RGBA(254, 215, 165, 0.16))),
	)
	dialogCardSt = s.Of(
		s.Width(420),
		s.Padding(20),
		s.Gap(12),
		s.Radius(12),
		s.Background(s.Hex("#20212b")),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(115, 118, 106, 0.65)),
	)
)

type panelState struct {
	selectedID *ui.Signal[string]
	svcList    *ui.Signal[[]*serviceEntry]

	// Selected service editor fields.
	secretInputs   map[string]*ui.Signal[string]
	editName       *ui.Signal[string]
	editURL        *ui.Signal[string]
	editUA         *ui.Signal[string]
	editHosts      *ui.Signal[string]
	editEnabled    *ui.Signal[bool]
	editModEnabled *ui.Signal[bool]
	editAdBlock    *ui.Signal[bool]
	editOpts       map[string]*ui.Signal[string]

	// Add-service dialog fields.
	addOpen         *ui.Signal[bool]
	addPreset       *ui.Signal[string]
	addName         *ui.Signal[string]
	addURL          *ui.Signal[string]
	addHosts        *ui.Signal[string]
	addPlaceholders *ui.Signal[[]string]
	addOpts         map[string]*ui.Signal[string]

	// Remove-service confirmation dialog fields.
	removeOpen        *ui.Signal[bool]
	removeDeleteData  *ui.Signal[bool]
	removeTargetID    *ui.Signal[string]
	removeTargetLabel *ui.Signal[string]

	// Settings editor fields.
	setUA          *ui.Signal[string]
	setGlobalMods  *ui.Signal[string]
	setCloseToTray *ui.Signal[bool]
	setIdleSuspend *ui.Signal[string]
	setAdBlock     *ui.Signal[bool]
	adListEnabled  map[string]*ui.Signal[bool]

	adBlockGlobal bool
}

func newPanelState(entries []*serviceEntry, cfg services.AppConfig) *panelState {
	firstID := ""
	if len(entries) > 0 {
		firstID = entries[0].spec.ID
	}
	list := make([]*serviceEntry, len(entries))
	copy(list, entries)
	ps := &panelState{
		selectedID:        ui.NewSignal(firstID),
		svcList:           ui.NewSignalFunc(list, nil),
		secretInputs:      make(map[string]*ui.Signal[string]),
		editName:          ui.NewSignal(""),
		editURL:           ui.NewSignal(""),
		editUA:            ui.NewSignal(""),
		editHosts:         ui.NewSignal(""),
		editEnabled:       ui.NewSignal(true),
		editModEnabled:    ui.NewSignal(true),
		editAdBlock:       ui.NewSignal(cfg.AdBlockEnabled()),
		editOpts:          make(map[string]*ui.Signal[string]),
		addOpen:           ui.NewSignal(false),
		addPreset:         ui.NewSignal(addPresetCustom),
		addName:           ui.NewSignal(""),
		addURL:            ui.NewSignal("https://"),
		addHosts:          ui.NewSignal(""),
		addPlaceholders:   ui.NewSignalFunc[[]string](nil, nil),
		addOpts:           make(map[string]*ui.Signal[string]),
		removeOpen:        ui.NewSignal(false),
		removeDeleteData:  ui.NewSignal(false),
		removeTargetID:    ui.NewSignal(""),
		removeTargetLabel: ui.NewSignal(""),
		setUA:             ui.NewSignal(cfg.UserAgent),
		setGlobalMods:     ui.NewSignal(strings.Join(cfg.GlobalMods, ", ")),
		setCloseToTray:    ui.NewSignal(cfg.CloseToTray),
		setIdleSuspend:    ui.NewSignal(strconv.Itoa(cfg.IdleSuspendMinutes)),
		setAdBlock:        ui.NewSignal(cfg.AdBlockEnabled()),
		adBlockGlobal:     cfg.AdBlockEnabled(),
		adListEnabled:     make(map[string]*ui.Signal[bool]),
	}
	disabled := make(map[string]bool, len(cfg.AdBlockDisabledLists))
	for _, id := range cfg.AdBlockDisabledLists {
		disabled[id] = true
	}
	for _, src := range adblock.DefaultSources() {
		ps.adListEnabled[src.ID] = ui.NewSignal(!disabled[src.ID])
	}
	if len(entries) > 0 {
		ps.loadEntry(entries[0])
	}
	return ps
}

func (ps *panelState) loadEntry(e *serviceEntry) {
	if e == nil {
		return
	}
	ps.selectedID.Set(e.spec.ID)
	ps.editName.Set(e.spec.Name)
	ps.editURL.Set(e.spec.URL)
	ps.editUA.Set(e.spec.UserAgent)
	ps.editHosts.Set(strings.Join(e.spec.InAppHosts, ", "))
	ps.editEnabled.Set(!e.spec.Disabled)
	ps.editModEnabled.Set(!e.spec.ModDisabled)
	ps.editAdBlock.Set(e.spec.EffectiveAdBlock(ps.adBlockGlobal))
	for _, sig := range ps.editOpts {
		sig.Set("")
	}
	for _, name := range e.spec.Placeholders() {
		ps.editOptionSignal(name).Set(e.spec.Options[name])
	}
}

// editOptionSignal returns the editor signal for one URL placeholder,
// making it on first use so its input can bind to it.
func (ps *panelState) editOptionSignal(name string) *ui.Signal[string] {
	if sig, ok := ps.editOpts[name]; ok {
		return sig
	}
	sig := ui.NewSignal("")
	ps.editOpts[name] = sig
	return sig
}

// editedOptions collects the option values for the placeholders of
// rawURL, falling back to prev where no editor signal exists.
func (ps *panelState) editedOptions(rawURL string, prev map[string]string) map[string]string {
	names := services.Placeholders(rawURL)
	if len(names) == 0 {
		return nil
	}
	opts := make(map[string]string, len(names))
	for _, name := range names {
		if sig, ok := ps.editOpts[name]; ok {
			if v := strings.TrimSpace(sig.Peek()); v != "" {
				opts[name] = v
			}
			continue
		}
		if v, ok := prev[name]; ok && strings.TrimSpace(v) != "" {
			opts[name] = v
		}
	}
	if len(opts) == 0 {
		return nil
	}
	return opts
}

// addOptionSignal returns the add-dialog signal for one URL placeholder,
// making it on first use so its input can bind to it.
func (ps *panelState) addOptionSignal(name string) *ui.Signal[string] {
	if sig, ok := ps.addOpts[name]; ok {
		return sig
	}
	sig := ui.NewSignal("")
	ps.addOpts[name] = sig
	return sig
}

func (ps *panelState) addOptionValue(name string) string {
	if sig, ok := ps.addOpts[name]; ok {
		return strings.TrimSpace(sig.Peek())
	}
	return ""
}

// resetAddDialog returns the add-service dialog to its blank state: the
// preset back to Custom Service, the fields to manual-entry defaults.
func (ps *panelState) resetAddDialog() {
	ps.addPreset.Set(addPresetCustom)
	ps.applyAddPreset(addPresetCustom)
}

// applyAddPreset pre-fills the add-service dialog with the preset's
// values, or with the manual-entry defaults for Custom Service.
func (ps *panelState) applyAddPreset(presetID string) {
	ps.addName.Set("")
	ps.addURL.Set("https://")
	ps.addHosts.Set("")
	ps.addPlaceholders.Set(nil)
	for _, sig := range ps.addOpts {
		sig.Set("")
	}
	if presetID == addPresetCustom {
		return
	}
	if spec, ok := catalogPreset(presetID); ok {
		ps.addName.Set(spec.Name)
		ps.addURL.Set(spec.URL)
		ps.addHosts.Set(strings.Join(spec.InAppHosts, ", "))
		ps.addPlaceholders.Set(spec.Placeholders())
	}
}

func catalogPreset(id string) (services.Spec, bool) {
	for _, spec := range services.Catalog() {
		if spec.ID == id {
			return spec, true
		}
	}
	return services.Spec{}, false
}

func addPresetOptions() []string {
	opts := []string{addPresetCustom}
	for _, spec := range services.Catalog() {
		opts = append(opts, spec.ID)
	}
	return opts
}

func addPresetName(id string) string {
	if id == addPresetCustom {
		return "Custom Service"
	}
	if spec, ok := catalogPreset(id); ok {
		return spec.Name
	}
	return id
}

func (ps *panelState) secretInput(serviceID, name string) *ui.Signal[string] {
	key := serviceID + "/" + name
	if sig, ok := ps.secretInputs[key]; ok {
		return sig
	}
	sig := ui.NewSignal("")
	ps.secretInputs[key] = sig
	return sig
}

func (a *capatazApp) openServices() {
	if e := a.selectedPanelEntry(); e != nil {
		a.panels.loadEntry(e)
	}
	a.panelMode.Set(panelServices)
	a.status.Set("Services & Mods")
}

func (a *capatazApp) openSettings() {
	a.panels.setUA.Set(a.appCfg.UserAgent)
	a.panels.setGlobalMods.Set(strings.Join(a.appCfg.GlobalMods, ", "))
	a.panels.setCloseToTray.Set(a.appCfg.CloseToTray)
	a.panels.setIdleSuspend.Set(strconv.Itoa(a.appCfg.IdleSuspendMinutes))
	a.panels.setAdBlock.Set(a.appCfg.AdBlockEnabled())
	a.panels.adBlockGlobal = a.appCfg.AdBlockEnabled()
	disabled := make(map[string]bool, len(a.appCfg.AdBlockDisabledLists))
	for _, id := range a.appCfg.AdBlockDisabledLists {
		disabled[id] = true
	}
	for _, src := range adblock.DefaultSources() {
		if sig := a.panels.adListEnabled[src.ID]; sig != nil {
			sig.Set(!disabled[src.ID])
		}
	}
	a.panelMode.Set(panelSettings)
	a.status.Set("Settings")
}

func (a *capatazApp) selectedPanelEntry() *serviceEntry {
	id := a.panels.selectedID.Peek()
	for _, e := range a.panels.svcList.Peek() {
		if e.spec.ID == id {
			return e
		}
	}
	list := a.panels.svcList.Peek()
	if len(list) > 0 {
		return list[0]
	}
	return nil
}

func (a *capatazApp) saveAllSpecs(msg string) {
	list := a.panels.svcList.Peek()
	specs := make([]services.Spec, 0, len(list))
	for _, e := range list {
		specs = append(specs, e.spec)
	}
	if err := services.Save(specs); err != nil {
		a.status.Set("Save failed: " + err.Error())
		log.Printf("services save: %v", err)
		return
	}
	a.registry.ReplaceAll(list)
	a.refreshMenuLabels()
	a.status.Set(msg)
}

func (a *capatazApp) moveService(id string, delta int) {
	cur := a.panels.svcList.Peek()
	idx := -1
	for i, e := range cur {
		if e.spec.ID == id {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(cur) {
		return
	}
	next := make([]*serviceEntry, len(cur))
	copy(next, cur)
	next[idx], next[target] = next[target], next[idx]
	a.panels.svcList.Set(next)
	a.saveAllSpecs("Reordered services (saved to services.json)")
}

func (a *capatazApp) saveSelectedService() {
	e := a.selectedPanelEntry()
	if e == nil {
		return
	}
	oldSpec := e.spec
	nextSpec := e.spec
	nextSpec.Name = strings.TrimSpace(a.panels.editName.Peek())
	if nextSpec.Name == "" {
		nextSpec.Name = nextSpec.ID
	}
	nextSpec.URL = strings.TrimSpace(a.panels.editURL.Peek())
	nextSpec.UserAgent = strings.TrimSpace(a.panels.editUA.Peek())
	nextSpec.InAppHosts = splitCSV(a.panels.editHosts.Peek())
	nextSpec.Options = a.panels.editedOptions(nextSpec.URL, oldSpec.Options)
	nextSpec.Disabled = !a.panels.editEnabled.Peek()
	nextSpec.ModDisabled = !a.panels.editModEnabled.Peek()
	adBlock := a.panels.editAdBlock.Peek()
	if adBlock == a.appCfg.AdBlockEnabled() {
		nextSpec.AdBlock = nil
	} else {
		v := adBlock
		nextSpec.AdBlock = &v
	}
	if err := nextSpec.ValidateOptions(); err != nil {
		a.status.Set("Save failed: " + err.Error())
		return
	}
	e.spec = nextSpec
	a.panels.svcList.Set(append([]*serviceEntry(nil), a.panels.svcList.Peek()...))
	a.saveAllSpecs("Saved " + e.spec.Name + " to services.json")
	if a.bridge != nil && revokeTokenOnSave(oldSpec, e.spec) {
		a.bridge.UnregisterToken(e.spec.ID)
	}
	if e.spec.Disabled && a.registry.activeID.Peek() == e.spec.ID {
		a.registry.activeID.Set(firstEnabledID(a.panels.svcList.Peek()))
	}
	if a.registry.HasView(e) && (e.spec.Disabled || needsReloadOnSave(oldSpec, e.spec)) {
		a.unloadService(e)
		if !e.spec.Disabled && a.registry.activeID.Peek() == e.spec.ID {
			a.ensureLoaded(e)
		}
	}
	a.applyAdBlockToPages(false)
}

func needsReloadOnSave(old, cur services.Spec) bool {
	return old.URL != cur.URL ||
		old.ResolvedURL() != cur.ResolvedURL() ||
		old.UserAgent != cur.UserAgent ||
		old.ModDisabled != cur.ModDisabled
}

func firstEnabledID(entries []*serviceEntry) string {
	for _, e := range entries {
		if e != nil && !e.spec.Disabled {
			return e.spec.ID
		}
	}
	return ""
}

// revokeTokenOnSave reports whether saving cur in place of old must drop
// the service's capability token. The resolved URL must be compared as
// well as the template: an option value can move the page to another
// origin while the URL template stays byte-identical.
func revokeTokenOnSave(old, cur services.Spec) bool {
	return old.URL != cur.URL ||
		old.ResolvedURL() != cur.ResolvedURL() ||
		(cur.Disabled && !old.Disabled) ||
		(cur.ModDisabled && !old.ModDisabled)
}

func (a *capatazApp) confirmAddService() {
	presetID := a.panels.addPreset.Peek()
	name := strings.TrimSpace(a.panels.addName.Peek())
	rawURL := strings.TrimSpace(a.panels.addURL.Peek())
	if name == "" || rawURL == "" {
		a.status.Set("Name and URL are required")
		return
	}
	base := slugify(name)
	if _, ok := catalogPreset(presetID); ok {
		// The canonical preset ID keeps the mods/<id>/ directory attached
		// for the first instance; later instances get a -N suffix and their
		// own svc-<id> session.
		base = presetID
	}
	spec := services.Spec{
		ID:         a.registry.AllocID(base),
		Name:       name,
		URL:        rawURL,
		InAppHosts: splitCSV(a.panels.addHosts.Peek()),
	}
	if names := services.Placeholders(rawURL); len(names) > 0 {
		opts := make(map[string]string, len(names))
		for _, n := range names {
			if v := a.panels.addOptionValue(n); v != "" {
				opts[n] = v
			}
		}
		if len(opts) > 0 {
			spec.Options = opts
		}
	}
	if err := spec.ValidateOptions(); err != nil {
		a.status.Set("Add failed: " + err.Error())
		return
	}
	entry := a.registry.Add(spec)
	next := append(append([]*serviceEntry(nil), a.panels.svcList.Peek()...), entry)
	a.panels.svcList.Set(next)
	a.panels.loadEntry(entry)
	a.panels.addOpen.Set(false)
	a.saveAllSpecs("Added " + spec.Name + " (saved to services.json)")
	a.startLoadIcon(entry)
}

func (a *capatazApp) confirmRemoveService() {
	id := a.panels.removeTargetID.Peek()
	delData := a.panels.removeDeleteData.Peek()
	if id == "" {
		return
	}
	cur := a.panels.svcList.Peek()
	next := make([]*serviceEntry, 0, len(cur))
	var removed *serviceEntry
	for _, e := range cur {
		if e.spec.ID == id {
			removed = e
			continue
		}
		next = append(next, e)
	}
	a.registry.Delete(id)
	if removed != nil {
		a.unloadService(removed)
	}
	a.panels.svcList.Set(next)
	a.panels.removeOpen.Set(false)
	a.panels.removeDeleteData.Set(false)
	if delData {
		if dir, err := os.UserConfigDir(); err == nil {
			_ = os.RemoveAll(filepath.Join(dir, "Capataz", "sessions", "svc-"+id))
		}
		if dir, err := icons.CachePath(id); err == nil {
			_ = os.Remove(dir)
		}
		if dir, err := icons.ShadowedCachePath(id); err == nil {
			_ = os.Remove(dir)
		}
	}
	if len(next) > 0 {
		a.panels.loadEntry(next[0])
	} else {
		a.panels.selectedID.Set("")
	}
	if a.registry.activeID.Peek() == id {
		a.registry.activeID.Set(firstEnabledID(next))
	}
	msg := "Removed " + id + " from services.json"
	if delData {
		msg += " (session data deleted)"
	}
	a.saveAllSpecs(msg)
}

func (a *capatazApp) panelHeader(title string, right func()) {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(toolbarSt, s.Dynamic(func() s.Attr {
		b := bar.Get()
		rightPad := float32(12)
		if b.Right > 0 {
			rightPad = max(rightPad, b.Right)
		}
		return s.Padding(8, rightPad, 8, 12)
	})).Children(func() {
		ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
			a.panelMode.Set(panelService)
		}).Children(func() {
			ui.Icon(backSVG).Style(s.Width(14), s.Height(14))
			ui.Text("Back")
		})
		ui.Text(title).Style(serviceTitleSt, s.Padding(0, 0, 0, 8))
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

func (a *capatazApp) servicesPanel() {
	ui.Row().Style(panelSplitSt).Children(func() {
		// Left service list pane.
		ui.Column().Style(panelListSt).Children(func() {
			ui.For(a.panels.svcList, func(e *serviceEntry) string { return e.spec.ID }, func(e *serviceEntry) {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if a.panels.selectedID.Get() == e.spec.ID {
						return panelRowActiveSt
					}
					return panelRowSt
				})).OnClick(func() {
					a.panels.loadEntry(e)
				}).Children(func() {
					ui.Box().Style(miniTileSt).Children(func() {
						ui.Show(func() bool { return e.icon.Get() != nil }, func() {
							ui.Image(func() ui.ImageSource { return e.icon.Get() }).Style(s.Width(22), s.Height(22))
						}, func() {
							ui.Text(initial(e.spec.Name)).Style(s.FontSize(12), s.FontWeight(s.Bold))
						})
					})
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(e.spec.Name).Style(s.FontSize(13), s.FontWeight(s.Medium))
						if e.spec.Disabled {
							ui.Text("Hidden").Style(metaSt)
						}
					})
					ui.ButtonBase().Label("Move up").Style(smallIconBtnSt).OnClick(func() {
						a.moveService(e.spec.ID, -1)
					}).Children(func() { ui.Text("↑") })
					ui.ButtonBase().Label("Move down").Style(smallIconBtnSt).OnClick(func() {
						a.moveService(e.spec.ID, 1)
					}).Children(func() { ui.Text("↓") })
				})
			})
		})

		// Right service detail pane. The detail is shown inside the row of
		// the selected service, so it is rebuilt from that row's entry on
		// every selection change rather than captured once at build time.
		ui.Column().Style(panelDetailSt).Children(func() {
			ui.For(a.panels.svcList, func(e *serviceEntry) string { return e.spec.ID }, func(e *serviceEntry) {
				ui.Show(func() bool { return a.panels.selectedID.Get() == e.spec.ID }, func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Box().Style(miniTileSt, s.Width(40), s.Height(40), s.Radius(10)).Children(func() {
							ui.Show(func() bool { return e.icon.Get() != nil }, func() {
								ui.Image(func() ui.ImageSource { return e.icon.Get() }).Style(s.Width(30), s.Height(30))
							}, func() {
								ui.Text(initial(e.spec.Name)).Style(s.FontSize(16), s.FontWeight(s.Bold))
							})
						})
						ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
							ui.Text(e.spec.Name).Style(s.FontSize(18), s.FontWeight(s.Bold))
							ui.Text("Session: " + e.spec.SessionName()).Style(metaSt)
						})
						ui.ButtonBase().Style(dangerBtnSt).OnClick(func() {
							a.panels.removeTargetID.Set(e.spec.ID)
							a.panels.removeTargetLabel.Set(e.spec.Name)
							a.panels.removeDeleteData.Set(false)
							a.panels.removeOpen.Set(true)
						}).Children(func() { ui.Text("Remove") })
					})

					ui.Column().Style(settingsCardSt).Children(func() {
						ui.Text("Connection").Style(s.FontSize(14), s.FontWeight(s.Semibold))
						ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
							ui.Switch(a.panels.editEnabled, "Show on Rail")
						})
						ui.Text("Display name").Style(fieldLabelSt)
						ui.TextInput(a.panels.editName).Style(inputSt)
						ui.Text("URL (supports {{option}} placeholders)").Style(fieldLabelSt)
						ui.TextInput(a.panels.editURL).Style(inputSt)
						ui.Text("User-Agent override (blank uses app default)").Style(fieldLabelSt)
						ui.TextInput(a.panels.editUA).Placeholder(a.appCfg.EffectiveUserAgent()).Style(inputSt)
						ui.Text("In-app hosts (comma-separated HTTPS hostnames)").Style(fieldLabelSt)
						ui.TextInput(a.panels.editHosts).Placeholder("accounts.google.com, workspace.google.com").Style(inputSt)
						ui.Switch(a.panels.editAdBlock, "Block ads and trackers")
					})

					ui.Show(func() bool { return len(services.Placeholders(a.panels.editURL.Get())) > 0 }, func() {
						ui.Column().Style(settingsCardSt).Children(func() {
							ui.Text("Options").Style(s.FontSize(14), s.FontWeight(s.Semibold))
							ui.For(func() []string { return services.Placeholders(a.panels.editURL.Get()) }, func(name string) string { return name }, func(name string) {
								ui.Text(name).Style(fieldLabelSt)
								ui.TextInput(a.panels.editOptionSignal(name)).Style(inputSt)
							})
						})
					})

					ui.Column().Style(settingsCardSt).Children(func() {
						ui.Text("Mod").Style(s.FontSize(14), s.FontWeight(s.Semibold))
						m, err := mods.LoadForService(e.spec.ID)
						switch {
						case err != nil:
							ui.Text("Mod error: " + err.Error()).Style(mutedSt)
						case m != nil:
							label := m.Manifest.Name
							if m.Manifest.Version != "" {
								label += " (v" + m.Manifest.Version + ")"
							}
							ui.Row().Style(s.Align(s.Center)).Children(func() {
								ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Semibold))
								ui.Spacer()
								ui.Switch(a.panels.editModEnabled, "Enabled")
							})
							if len(m.Manifest.Hosts) > 0 {
								ui.Text("Hosts: " + strings.Join(m.Manifest.Hosts, ", ")).Style(metaSt)
							}
							if len(m.Manifest.PopupHosts) > 0 {
								ui.Text("Popups: " + strings.Join(m.Manifest.PopupHosts, ", ")).Style(metaSt)
							}
							if len(m.Manifest.Capabilities) > 0 {
								ui.Text("Capabilities: " + strings.Join(m.Manifest.Capabilities, ", ")).Style(metaSt)
							}
							if len(m.Manifest.Secrets) > 0 && a.bridge != nil {
								ui.Text("Secrets (stored by Capataz, never exposed to page JS)").Style(fieldLabelSt)
								for _, name := range m.Manifest.Secrets {
									sig := a.panels.secretInput(e.spec.ID, name)
									status := "not set"
									if has, err := a.bridge.HasSecret(m, name); err == nil && has {
										status = "set"
									}
									ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
										ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
											ui.Text(name + " (" + status + ")").Style(metaSt)
											ui.TextInput(sig).Password(true).Placeholder("New value").Style(inputSt)
										})
										ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
											val := strings.TrimSpace(sig.Peek())
											if val == "" {
												a.status.Set(name + ": enter a value")
												return
											}
											if err := a.bridge.SetSecret(m, name, val); err != nil {
												a.status.Set(name + ": " + err.Error())
												return
											}
											sig.Set("")
											a.status.Set(name + " saved")
										}).Children(func() { ui.Text("Save") })
										ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
											if err := a.bridge.DeleteSecret(m, name); err != nil {
												a.status.Set(name + ": " + err.Error())
												return
											}
											a.status.Set(name + " cleared")
										}).Children(func() { ui.Text("Clear") })
									})
								}
							}
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
									_ = mygo.Shell.OpenPath(m.Dir)
								}).Children(func() { ui.Text("Open Mod Folder") })
							})
						default:
							ui.Text("No mod installed for " + e.spec.ID + ".").Style(mutedSt)
							if modsDir, derr := mods.BaseDir(); derr == nil {
								ui.Row().Style(s.Gap(8)).Children(func() {
									ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
										_ = os.MkdirAll(modsDir, 0o700)
										_ = mygo.Shell.OpenPath(modsDir)
									}).Children(func() { ui.Text("Open Mods Folder") })
								})
							}
						}
					})

					ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
						ui.ButtonBase().Style(primaryBtnSt).OnClick(a.saveSelectedService).Children(func() {
							ui.Text("Save Changes")
						})
					})
				})
			})
		})
	})

	// Add-service modal dialog.
	ui.Dialog(a.panels.addOpen, func(panel ui.Element) {
		panel.Style(dialogCardSt).Children(func() {
			ui.Text("Add Service").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text("Preset").Style(fieldLabelSt)
			ui.SelectNamed(a.panels.addPreset, addPresetOptions(), addPresetName).Label("Preset").Style(inputSt)
			ui.Watch(a.panels.addPreset.Get, func(id, _ string) {
				a.panels.applyAddPreset(id)
			})
			ui.Text("Display name").Style(fieldLabelSt)
			ui.TextInput(a.panels.addName).Placeholder("Linear").Style(inputSt)
			ui.Text("URL").Style(fieldLabelSt)
			ui.TextInput(a.panels.addURL).Placeholder("https://linear.app/").Style(inputSt)
			ui.Text("In-app hosts (comma-separated HTTPS hostnames)").Style(fieldLabelSt)
			ui.TextInput(a.panels.addHosts).Placeholder("accounts.google.com, workspace.google.com").Style(inputSt)
			ui.For(a.panels.addPlaceholders, func(name string) string { return name }, func(name string) {
				ui.Text(name).Style(fieldLabelSt)
				ui.TextInput(a.panels.addOptionSignal(name)).Style(inputSt)
			})
			ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
					a.panels.addOpen.Set(false)
				}).Children(func() { ui.Text("Cancel") })
				ui.ButtonBase().Style(primaryBtnSt).OnClick(a.confirmAddService).Children(func() { ui.Text("Add") })
			})
		})
	})

	// Remove-service confirmation dialog (delete session data off by default).
	ui.Dialog(a.panels.removeOpen, func(panel ui.Element) {
		panel.Style(dialogCardSt).Children(func() {
			ui.Text(func() string {
				return "Remove " + a.panels.removeTargetLabel.Get() + "?"
			}).Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text("This removes the service from services.json.").Style(mutedSt)
			ui.Checkbox(a.panels.removeDeleteData, "Delete session data (clean slate)")
			ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
					a.panels.removeOpen.Set(false)
				}).Children(func() { ui.Text("Cancel") })
				ui.ButtonBase().Style(dangerBtnSt).OnClick(a.confirmRemoveService).Children(func() {
					ui.Text("Remove")
				})
			})
		})
	})
}

func (a *capatazApp) settingsPanel() {
	servicesPath, _ := services.ConfigPath()
	appPath, _ := services.AppConfigPath()
	modsDir, _ := mods.BaseDir()
	iconsDir, _ := icons.CacheDir()

	ui.Column().Style(panelBodySt).Children(func() {
		ui.Text("Capataz " + mygo.App.Version()).Style(mutedSt)

		ui.Column().Style(settingsCardSt).Children(func() {
			ui.Text("General").Style(s.FontSize(14), s.FontWeight(s.Semibold))
			ui.Switch(a.panels.setCloseToTray, "Close window to system tray")
			ui.Text("Default User-Agent").Style(fieldLabelSt)
			ui.TextInput(a.panels.setUA).Placeholder(services.DefaultUserAgent()).Style(inputSt)
			ui.Text("Global mods (comma-separated mod IDs enabled for all services)").Style(fieldLabelSt)
			ui.TextInput(a.panels.setGlobalMods).Placeholder("dark-scrollbars").Style(inputSt)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
					a.panels.setUA.Set("")
				}).Children(func() { ui.Text("Reset User-Agent to Default") })
			})
			ui.Text("Auto-hibernate idle Services (minutes, 0 = off)").Style(fieldLabelSt)
			ui.TextInput(a.panels.setIdleSuspend).Placeholder("0").Style(inputSt)
		})

		ui.Column().Style(settingsCardSt).Children(func() {
			ui.Text("Ad Blocking").Style(s.FontSize(14), s.FontWeight(s.Semibold))
			ui.Switch(a.panels.setAdBlock, "Block ads and trackers")
			ui.Text("Filter lists (reloaded live on save)").Style(fieldLabelSt)
			for _, src := range adblock.DefaultSources() {
				sig := a.panels.adListEnabled[src.ID]
				if sig == nil {
					continue
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(src.Name).Style(s.FontSize(13), s.FontWeight(s.Medium))
						ui.Text(func() string {
							for _, st := range a.adblock.status.Get() {
								if st.ID == src.ID && st.Ready {
									return fmt.Sprintf("%d filters kept, %d dropped", st.Kept, st.Dropped)
								}
							}
							return "Not loaded yet"
						}).Style(metaSt)
					})
					ui.Switch(sig, "")
				})
			}
			ui.Text("Lists refresh every 4 days. Scriptlets, procedural hiding, and redirects are not supported. Changes apply immediately on save.").Style(metaSt)
		})

		ui.Column().Style(settingsCardSt).Children(func() {
			ui.Text("Updates").Style(s.FontSize(14), s.FontWeight(s.Semibold))
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text("Current version: " + mygo.App.Version()).Style(mutedSt)
				ui.Spacer()
				ui.ButtonBase().Style(toolBtnSt).OnClick(updater.CheckForUpdates).Children(func() {
					ui.Text("Check for Updates…")
				})
			})
		})

		ui.Column().Style(settingsCardSt).Children(func() {
			ui.Text("Storage & Config").Style(s.FontSize(14), s.FontWeight(s.Semibold))
			a.pathRow("App config", appPath)
			a.pathRow("Services config", servicesPath)
			a.pathRow("Mods directory", modsDir)
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
					ui.Text("Icon cache").Style(fieldLabelSt)
					ui.Text(iconsDir).Style(metaSt)
				})
				ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
					if iconsDir != "" {
						_ = os.RemoveAll(iconsDir)
						a.status.Set("Cleared icon cache")
					}
				}).Children(func() { ui.Text("Clear Cache") })
			})
		})

		ui.Column().Style(settingsCardSt).Children(func() {
			ui.Text("About").Style(s.FontSize(14), s.FontWeight(s.Semibold))
			ui.Text("Desktop container for web services. MIT OR Apache-2.0").Style(mutedSt)
			ui.Text("https://github.com/EstebanForge/Capataz").Style(metaSt)
		})

		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.ButtonBase().Style(primaryBtnSt).OnClick(func() {
				adBlock := a.panels.setAdBlock.Peek()
				var disabledLists []string
				for _, src := range adblock.DefaultSources() {
					if sig := a.panels.adListEnabled[src.ID]; sig != nil && !sig.Peek() {
						disabledLists = append(disabledLists, src.ID)
					}
				}
				idleRaw := strings.TrimSpace(a.panels.setIdleSuspend.Peek())
				idleMins := 0
				if idleRaw != "" {
					n, err := strconv.Atoi(idleRaw)
					if err != nil || n < 0 || n > services.MaxIdleSuspendMinutes {
						a.status.Set("Save failed: auto-hibernate minutes must be 0..10080")
						return
					}
					idleMins = n
				}
				cfg := services.AppConfig{
					UserAgent:            strings.TrimSpace(a.panels.setUA.Peek()),
					GlobalMods:           splitCSV(a.panels.setGlobalMods.Peek()),
					CloseToTray:          a.panels.setCloseToTray.Peek(),
					IdleSuspendMinutes:   idleMins,
					AdBlock:              &adBlock,
					AdBlockDisabledLists: disabledLists,
				}
				if err := services.SaveAppConfig(cfg); err != nil {
					a.status.Set("Save failed: " + err.Error())
					return
				}
				prevAdBlock := a.appCfg.AdBlockEnabled()
				prevDisabled := strings.Join(a.appCfg.AdBlockDisabledLists, ",")
				prevGlobal := strings.Join(a.appCfg.GlobalMods, ",")
				prevUA := a.appCfg.EffectiveUserAgent()
				a.appCfg = cfg
				a.panels.adBlockGlobal = cfg.AdBlockEnabled()
				a.userAgent = cfg.EffectiveUserAgent()
				reloaded := prevGlobal != strings.Join(cfg.GlobalMods, ",") || prevUA != cfg.EffectiveUserAgent()
				adblockChanged := prevAdBlock != cfg.AdBlockEnabled() || prevDisabled != strings.Join(cfg.AdBlockDisabledLists, ",")
				if reloaded && adblockChanged {
					a.reloadAdBlock(false)
					a.reloadLoadedServices()
					a.status.Set("Saved config.json and reloading services and ad blocking")
				} else if reloaded {
					a.reloadLoadedServices()
					a.status.Set("Saved config.json and reloaded services")
				} else if adblockChanged {
					a.reloadAdBlock(true)
					a.status.Set("Saved config.json and reloading ad blocking")
				} else {
					a.status.Set("Saved config.json")
				}
			}).Children(func() { ui.Text("Save Changes") })
		})
	})
}

func (a *capatazApp) pathRow(label, path string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			ui.Text(label).Style(fieldLabelSt)
			ui.Text(path).Style(metaSt)
		})
		ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
			mygo.Clipboard.WriteText(path)
			a.status.Set("Copied " + label)
		}).Children(func() { ui.Text("Copy") })
		ui.ButtonBase().Style(toolBtnSt).OnClick(func() {
			_ = mygo.Shell.OpenPath(path)
		}).Children(func() { ui.Text("Open") })
	})
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = slugStripRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		return "service"
	}
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}
