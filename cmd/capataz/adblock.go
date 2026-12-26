package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/adblock"
)

type adblockController struct {
	*adblock.Runtime
	status *ui.Signal[[]adblock.ListStatus]
}

func newAdblockController() *adblockController {
	return &adblockController{
		Runtime: adblock.NewRuntime(adblock.RuntimeOptions{}),
		status:  ui.NewSignalFunc[[]adblock.ListStatus](nil, nil),
	}
}

func (c *adblockController) Pending(e *serviceEntry, globalEnabled bool) bool {
	if e == nil || !e.spec.EffectiveAdBlock(globalEnabled) {
		return false
	}
	return c.Runtime.Pending()
}

func (c *adblockController) ContentRulesFor(e *serviceEntry, globalEnabled bool) []*mygo.ContentRules {
	if e == nil || !e.spec.EffectiveAdBlock(globalEnabled) {
		return nil
	}
	return c.Runtime.Rules()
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
	a.reloadAdBlock()
}

// reloadAdBlock cancels any in-flight list preparation, recompiles the active
// filter lists off the main thread, and applies them to loaded Services.
func (a *capatazApp) reloadAdBlock() {
	c := a.adblock
	disabledIDs := append([]string(nil), a.appCfg.AdBlockDisabledLists...)
	c.Runtime.Reload(a.adBlockNeeded(), disabledIDs, adblock.ReloadCallbacks{
		OnStatus: func(statuses []adblock.ListStatus) {
			c.status.Set(statuses)
		},
		OnApplied: func() {
			a.applyAdBlockToPages(true)
		},
	})
}

func (a *capatazApp) applyAdBlockToPages(reload bool) {
	globalEnabled := a.appCfg.AdBlockEnabled()
	for _, e := range a.runtime.Snapshot() {
		view := a.runtime.View(e)
		if view == nil {
			continue
		}
		enabled := e.spec.EffectiveAdBlock(globalEnabled)
		if !enabled && !e.adblockOn {
			continue
		}
		page := view.Page()
		rules := a.adblock.ContentRulesFor(e, globalEnabled)
		entry := e
		mygo.RunOnMain(func() {
			page.SetContentRules(rules...)
			entry.adblockOn = enabled
			if reload && !page.IsSuspended() {
				page.Reload()
			}
		})
	}
}

func (a *capatazApp) applyAdblockChange(recompile bool) {
	if recompile {
		a.reloadAdBlock()
		return
	}
	a.applyAdBlockToPages(false)
}
