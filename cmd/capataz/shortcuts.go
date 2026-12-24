package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/egoist/mygo"
)

const quickSwitchPreload = `(function() {
  'use strict';
  var mac = /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent || '');
  if (mac) return;
  var send = function(e) {
    try {
      window.mygo.call('capatazui.SetModifierHeld', mac ? !!e.metaKey : !!e.ctrlKey);
    } catch (err) {}
  };
  window.addEventListener('keydown', function(e) {
    if (e.key === 'Meta' || e.key === 'Control') send(e);
  }, true);
  window.addEventListener('keyup', send, true);
  window.addEventListener('mousedown', send, true);
  window.addEventListener('blur', function() {
    try { window.mygo.call('capatazui.SetModifierHeld', false); } catch (err) {}
  });
})();
`

type shortcutAPI struct {
	app *spikeApp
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

func (a *spikeApp) quickServices() []*serviceEntry {
	entries := a.railEntries.Peek()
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

func (a *spikeApp) quickIndex(e *serviceEntry) int {
	n := 0
	for _, entry := range a.railEntries.Get() {
		if entry.spec.Disabled {
			continue
		}
		n++
		if n > 10 {
			return 0
		}
		if entry.spec.ID == e.spec.ID {
			return n
		}
	}
	return 0
}

func quickLabel(n int) string {
	if n == 10 {
		return "0"
	}
	return strconv.Itoa(n)
}

func (a *spikeApp) selectQuick(n int) {
	list := a.quickServices()
	if n < 1 || n > len(list) {
		return
	}
	a.cmdHeld.Set(false)
	a.selectService(list[n-1])
}

func (a *spikeApp) setupMenu() {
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
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Label: "Services", Submenu: items},
		{Label: "View", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleReload},
			{Role: mygo.RoleForceReload},
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleZoomIn},
			{Role: mygo.RoleZoomOut},
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	})
	mygo.App.SetMenu(menu)
	a.refreshMenuLabels()
}

func (a *spikeApp) refreshMenuLabels() {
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
