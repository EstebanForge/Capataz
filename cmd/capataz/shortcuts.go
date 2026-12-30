package main

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const quickSwitchPreload = `(function() {
  'use strict';
  var mac = /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent || '');
  if (mac) return;
  var last = false;
  var send = function(held) {
    held = !!held;
    if (held === last) return;
    last = held;
    try {
      var p = window.mygo.call('capatazui.SetModifierHeld', held);
      if (p && typeof p.catch === 'function') p.catch(function() {});
    } catch (err) {}
  };
  var sync = function(e) { send(!!e.ctrlKey); };
  window.addEventListener('keydown', function(e) {
    if (e.key === 'Meta' || e.key === 'Control') sync(e);
  }, true);
  window.addEventListener('keyup', function(e) {
    if (last || e.key === 'Control' || e.key === 'Meta') sync(e);
  }, true);
  window.addEventListener('mousedown', function(e) {
    if (last || e.ctrlKey) sync(e);
  }, true);
  window.addEventListener('blur', function() { send(false); });
})();
`

type shortcutAPI struct {
	app *capatazApp
}

func (s *shortcutAPI) SetModifierHeld(_ context.Context, held bool) error {
	if s == nil || s.app == nil {
		return nil
	}
	mygo.RunOnMain(func() {
		s.app.cmdHeld.Set(held)
	})
	return nil
}

func (a *capatazApp) quickServices() []*serviceEntry {
	entries := a.runtime.RailSnapshot()
	out := make([]*serviceEntry, 0, 10)
	for _, e := range entries {
		if e.spec.Disabled {
			continue
		}
		out = append(out, e)
		if len(out) == 10 {
			break
		}
	}
	return out
}

func (a *capatazApp) quickIndex(e *serviceEntry) int {
	if e == nil {
		return 0
	}
	return e.quick.Get()
}

func quickLabel(n int) string {
	if n == 10 {
		return "0"
	}
	return strconv.Itoa(n)
}

func (a *capatazApp) selectQuick(n int) {
	list := a.quickServices()
	if n < 1 || n > len(list) {
		return
	}
	a.cmdHeld.Set(false)
	a.runtime.Activate(list[n-1])
}

func (a *capatazApp) setupMenu() {
	items := make([]*mygo.MenuItem, 10)
	for i := range items {
		idx := i + 1
		key := strconv.Itoa(idx)
		if idx == 10 {
			key = "0"
		}
		items[i] = &mygo.MenuItem{
			Label:       fmt.Sprintf("Service %d", idx),
			Accelerator: "CmdOrCtrl+" + key,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.selectQuick(idx)
			},
		}
	}
	a.menuServices = items
	navItems := []*mygo.MenuItem{
		{
			Label:       "Quick Switcher…",
			Accelerator: "CmdOrCtrl+K",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.toggleSwitcher()
			},
		},
		{
			Label:       "Settings…",
			Accelerator: "CmdOrCtrl+,",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.openSettings()
			},
		},
		mygo.Separator(),
	}
	navItems = append(navItems, items...)
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Label: "Services", Submenu: navItems},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{
				Label:       "Reload Service",
				Accelerator: "CmdOrCtrl+R",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					a.reloadActive()
				},
			},
			{Role: mygo.RoleForceReload},
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleZoomIn},
			{Role: mygo.RoleZoomOut},
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	})
	if runtime.GOOS == "darwin" {
		retargetPasteAndMatchStyle(menu)
	}
	mygo.App.SetMenu(menu)
	a.refreshMenuLabels()
}

// retargetPasteAndMatchStyle gives Paste and Match Style the Chrome chord on
// macOS: WKWebView leaves Cmd+Shift+V unbound, and the role's native
// Option+Shift+Cmd+V is the only key the default Edit menu offers.
func retargetPasteAndMatchStyle(menu *mygo.Menu) {
	for _, top := range menu.Items() {
		for _, item := range top.Submenu {
			if item.Role == mygo.RolePasteAndMatchStyle {
				item.SetAccelerator("Cmd+Shift+V")
			}
		}
	}
}

func (a *capatazApp) registerShortcuts() {
	for i, key := range digitKeys {
		slot := i + 1
		ui.Shortcut(ui.Cmd, key, func() {
			a.selectQuick(slot)
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, a.toggleSwitcher)
	ui.Shortcut(ui.Cmd, ui.KeyR, a.reloadActive)
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.openSettings)
	ui.Shortcut(0, ui.KeyEscape, a.handleEscape)
}

func (a *capatazApp) refreshMenuLabels() {
	list := a.quickServices()
	for i, item := range a.menuServices {
		if i < len(list) {
			item.SetLabel(list[i].spec.Name)
			item.SetEnabled(true)
		} else {
			item.SetLabel(fmt.Sprintf("Service %d", i+1))
			item.SetEnabled(false)
		}
	}
}

var (
	switcherDialogSt = s.Of(
		s.Width(440),
		s.Padding(16),
		s.Gap(10),
		s.Radius(12),
		s.Background(s.Hex("#20212b")),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(115, 118, 106, 0.65)),
	)
	switcherListSt = s.Of(
		s.Width(s.Fill),
		s.MaxHeight(320),
		s.Gap(4),
		s.Overflow(s.Scroll),
	)
	switcherHintSt = s.Of(
		s.Padding(2, 6),
		s.Radius(5),
		s.Background(s.RGBA(255, 255, 255, 0.06)),
		s.TextColor(s.Palette.TextMuted),
		s.FontSize(11),
	)
	switcherBadgeSt = s.Of(
		s.MinWidth(18),
		s.Height(18),
		s.Padding(0, 5),
		s.Radius(9),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.Palette.Danger),
	)

	digitKeys = [10]ui.Key{
		ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5,
		ui.Key6, ui.Key7, ui.Key8, ui.Key9, ui.Key0,
	}
)

type switcherState struct {
	open       *ui.Signal[bool]
	query      *ui.Signal[string]
	selected   *ui.Signal[int]
	filtered   *ui.Signal[[]switcherItem]
	selectedID *ui.Signal[string]
}

func newSwitcherState() *switcherState {
	return &switcherState{
		open:       ui.NewSignal(false),
		query:      ui.NewSignal(""),
		selected:   ui.NewSignal(0),
		filtered:   ui.NewSignalFunc[[]switcherItem](nil, nil),
		selectedID: ui.NewSignal(""),
	}
}

type switcherItem struct {
	Entry *serviceEntry
	Slot  int
}

func visibleEntries(entries []*serviceEntry) []*serviceEntry {
	out := make([]*serviceEntry, 0, len(entries))
	for _, e := range entries {
		if e != nil && !e.spec.Disabled {
			out = append(out, e)
		}
	}
	return out
}

func visibleServiceAt(entries []*serviceEntry, oneBased int) *serviceEntry {
	if oneBased < 1 {
		return nil
	}
	vis := visibleEntries(entries)
	if oneBased > len(vis) {
		return nil
	}
	return vis[oneBased-1]
}

func filterSwitcherItems(entries []*serviceEntry, rawQuery string) []switcherItem {
	vis := visibleEntries(entries)
	query := strings.ToLower(strings.TrimSpace(rawQuery))

	type scored struct {
		item switcherItem
		rank int
		pos  int
	}
	matches := make([]scored, 0, len(vis))
	for i, e := range vis {
		slot := 0
		if i < 10 {
			slot = i + 1
		}
		if query == "" {
			matches = append(matches, scored{item: switcherItem{Entry: e, Slot: slot}, rank: 0, pos: i})
			continue
		}
		rank := matchServiceRank(e.spec.Name, e.spec.ID, query)
		if rank < 0 {
			continue
		}
		matches = append(matches, scored{item: switcherItem{Entry: e, Slot: slot}, rank: rank, pos: i})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		return matches[i].pos < matches[j].pos
	})
	out := make([]switcherItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}

func matchServiceRank(name, id, query string) int {
	ln := strings.ToLower(name)
	li := strings.ToLower(id)
	switch {
	case ln == query || li == query:
		return 0
	case strings.HasPrefix(ln, query) || strings.HasPrefix(li, query):
		return 1
	case strings.Contains(ln, query) || strings.Contains(li, query):
		return 2
	case isSubsequence(ln, query) || isSubsequence(li, query):
		return 3
	default:
		return -1
	}
}

func isSubsequence(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	nr := []rune(needle)
	idx := 0
	for _, r := range haystack {
		if r == nr[idx] {
			idx++
			if idx == len(nr) {
				return true
			}
		}
	}
	return false
}

func (a *capatazApp) selectVisibleIndex(oneBased int) {
	e := visibleServiceAt(a.runtime.RailSnapshot(), oneBased)
	if e == nil {
		return
	}
	a.switcher.open.Set(false)
	a.runtime.Activate(e)
}

func (a *capatazApp) toggleSwitcher() {
	if a.switcher.open.Peek() {
		a.switcher.open.Set(false)
		return
	}
	a.switcher.query.Set("")
	a.switcher.selected.Set(0)
	a.switcher.open.Set(true)
}

func (a *capatazApp) reloadActive() {
	if a.panelMode.Peek() != panelService {
		return
	}
	a.runtime.ReloadActive()
}

func (a *capatazApp) handleEscape() {
	if a.aboutOpen.Peek() {
		a.aboutOpen.Set(false)
		return
	}
	if a.switcher.open.Peek() {
		a.switcher.open.Set(false)
	}
}

func (a *capatazApp) moveSwitcherSelection(delta int) {
	items := filterSwitcherItems(a.runtime.RailSnapshot(), a.switcher.query.Peek())
	if len(items) == 0 {
		a.switcher.selected.Set(0)
		return
	}
	cur := a.switcher.selected.Peek()
	next := (cur + delta) % len(items)
	if next < 0 {
		next += len(items)
	}
	a.switcher.selected.Set(next)
}

func (a *capatazApp) confirmSwitcherSelection() {
	items := filterSwitcherItems(a.runtime.RailSnapshot(), a.switcher.query.Peek())
	if len(items) == 0 {
		return
	}
	idx := a.switcher.selected.Peek()
	if idx < 0 || idx >= len(items) {
		idx = 0
	}
	a.switcher.open.Set(false)
	a.runtime.Activate(items[idx].Entry)
}

func (a *capatazApp) quickSwitcherDialog() {
	ui.Dialog(a.switcher.open, func(panel ui.Element) {
		panel.Style(switcherDialogSt).Children(func() {
			ui.Text("Quick Switcher").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.TextInput(a.switcher.query).
				Search().
				Placeholder("Jump to a Service…").
				OnSubmit(a.confirmSwitcherSelection).
				OnTextKey(func(k ui.TextKey) bool {
					switch k.Key {
					case ui.KeyUp:
						a.moveSwitcherSelection(-1)
						return true
					case ui.KeyDown:
						a.moveSwitcherSelection(1)
						return true
					case ui.KeyEscape:
						a.switcher.open.Set(false)
						return true
					}
					return false
				}).
				Style(inputSt)
			ui.Watch(a.switcher.query.Get, func(_, _ string) {
				a.switcher.selected.Set(0)
			})
			ui.WatchFunc(func() []switcherItem {
				return filterSwitcherItems(a.runtime.RailEntries()(), a.switcher.query.Get())
			}, func(items, _ []switcherItem) {
				a.switcher.filtered.Set(items)
			}, nil)
			ui.Watch(func() string {
				items := a.switcher.filtered.Get()
				idx := a.switcher.selected.Get()
				if idx >= 0 && idx < len(items) {
					return items[idx].Entry.spec.ID
				}
				return ""
			}, func(id, _ string) {
				a.switcher.selectedID.Set(id)
			})
			ui.Column().Style(switcherListSt).Children(func() {
				ui.Show(func() bool {
					return len(a.switcher.filtered.Get()) == 0
				}, func() {
					ui.Text("No matching Services").Style(mutedSt, s.Padding(8, 4))
				}, func() {
					ui.For(a.switcher.filtered, func(item switcherItem) string {
						return item.Entry.spec.ID
					}, func(item switcherItem) {
						e := item.Entry
						ui.Row().Style(s.Dynamic(func() s.Attr {
							if a.switcher.selectedID.Get() == e.spec.ID {
								return panelRowActiveSt
							}
							return panelRowSt
						})).OnClick(func() {
							a.switcher.open.Set(false)
							a.runtime.Activate(e)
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
								ui.Text(e.spec.ID).Style(metaSt)
							})
							ui.Show(func() bool { return e.unread.Get() > 0 }, func() {
								ui.Row().Style(switcherBadgeSt).Children(func() {
									ui.Textf("%d", e.unread).Style(smallBadgeTextSt)
								})
							})
							if item.Slot >= 1 && item.Slot <= 10 {
								ui.Text(ui.ShortcutText(ui.Cmd, digitKeys[item.Slot-1])).Style(switcherHintSt)
							}
						})
					})
				})
			})
		})
	})
}
