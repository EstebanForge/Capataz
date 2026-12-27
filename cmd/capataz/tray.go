package main

import (
	"context"
	"log"
	goruntime "runtime"

	"github.com/egoist/mygo"
)

type trayHostState uint8

const (
	trayHostUnknown trayHostState = iota
	trayHostPresent
	trayHostAbsent
)

func shouldHideOnClose(quitting, closeToTray, trayReady bool, state trayHostState) bool {
	return !quitting && closeToTray && trayReady && state == trayHostPresent
}

func trayStateNeedsShow(prev, next trayHostState, hidden bool) bool {
	return hidden && prev == trayHostPresent && next != trayHostPresent
}

func (a *capatazApp) startTrayProbe() {
	if a.trayProbeCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.trayProbeCancel = cancel
	go func() {
		var last trayHostState = 255
		watchTrayHost(ctx, func(state trayHostState) {
			if ctx.Err() != nil || state == last {
				return
			}
			last = state
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				prev := a.trayHost.Peek()
				a.trayHost.Set(state)
				hidden := a.win != nil && !a.win.IsDestroyed() && !a.win.IsVisible()
				if trayStateNeedsShow(prev, state, hidden) {
					a.win.Show()
				}
			})
			if state == trayHostAbsent {
				log.Printf("tray event=host_unavailable state=%d close_to_tray_disabled", state)
			}
		})
	}()
}

func (a *capatazApp) stopTrayProbe() {
	if a.trayProbeCancel != nil {
		a.trayProbeCancel()
		a.trayProbeCancel = nil
	}
	if a.trayHost != nil {
		a.trayHost.Set(trayHostUnknown)
	}
}

func (a *capatazApp) syncTrayProbe() {
	if goruntime.GOOS != "linux" {
		return
	}
	if a.appCfg.CloseToTray {
		a.startTrayProbe()
		return
	}
	a.stopTrayProbe()
}
