package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/adblock"
)

type adListStatus = adblock.ListStatus

type adblockController struct {
	runtime *adblock.Runtime
	status  *ui.Signal[[]adListStatus]
}

func newAdblockController() *adblockController {
	return &adblockController{
		runtime: adblock.NewRuntime(adblock.RuntimeOptions{}),
		status:  ui.NewSignalFunc[[]adListStatus](nil, nil),
	}
}

func (c *adblockController) ReadyChan() chan struct{} { return c.runtime.ReadyChan() }

func (c *adblockController) MarkTimedOut(ready chan struct{}) { c.runtime.MarkTimedOut(ready) }

func (c *adblockController) Pending(e *serviceEntry, globalEnabled bool) bool {
	if e == nil || !e.spec.EffectiveAdBlock(globalEnabled) {
		return false
	}
	return c.runtime.Pending()
}

func (c *adblockController) ContentRulesFor(e *serviceEntry, globalEnabled bool) []*mygo.ContentRules {
	if e == nil || !e.spec.EffectiveAdBlock(globalEnabled) {
		return nil
	}
	return c.runtime.Rules()
}

func (a *capatazApp) adBlockNeeded() bool {
	for _, e := range a.runtime.Snapshot() {
		if e.spec.EffectiveAdBlock(a.appCfg.AdBlockEnabled()) {
			return true
		}
	}
	return false
}

// startAdBlock fetches, converts, and compiles filter lists off the main
// thread at startup.
func (a *capatazApp) startAdBlock() {
	a.reloadAdBlock(false)
}

// reloadAdBlock cancels any in-flight list preparation, recompiles the active
// filter lists off the main thread, and applies them to loaded Services.
func (a *capatazApp) reloadAdBlock(applyExisting bool) {
	c := a.adblock
	disabledIDs := append([]string(nil), a.appCfg.AdBlockDisabledLists...)
	c.runtime.Reload(a.adBlockNeeded(), disabledIDs, applyExisting, adblock.ReloadCallbacks{
		OnStatus: func(statuses []adblock.ListStatus) {
			if statuses == nil {
				c.status.Set(nil)
				return
			}
			out := make([]adListStatus, len(statuses))
			copy(out, statuses)
			c.status.Set(out)
		},
		OnApplied: func(reload bool) {
			a.applyAdBlockToPages(reload)
		},
	})
}

func (a *capatazApp) applyAdBlockToPages(reload bool) {
	entries := a.runtime.Snapshot()
	for _, e := range entries {
		view := a.runtime.View(e)
		if view == nil {
			continue
		}
		page := view.Page()
		rules := a.adblock.ContentRulesFor(e, a.appCfg.AdBlockEnabled())
		mygo.RunOnMain(func() {
			page.SetContentRules(rules...)
			if reload && !page.IsSuspended() {
				page.Reload()
			}
		})
	}
}

func (a *capatazApp) applyAdblockChange(recompile bool) {
	if recompile {
		a.reloadAdBlock(true)
		return
	}
	a.applyAdBlockToPages(false)
}
