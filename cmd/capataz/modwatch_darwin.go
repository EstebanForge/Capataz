//go:build darwin

package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var modifierMonitor objc.Block

func watchUIModifiers(*capatazApp) {}

func watchNativeModifier(a *capatazApp) {
	if modifierMonitor != 0 || a == nil {
		return
	}
	const (
		flagsChangedMask    = 1 << 12 // NSEventMaskFlagsChanged
		commandModifierFlag = 1 << 20 // NSEventModifierFlagCommand
	)
	eventClass := objc.ID(objc.GetClass("NSEvent"))
	monitorSel := objc.RegisterName("addLocalMonitorForEventsMatchingMask:handler:")
	flagsSel := objc.RegisterName("modifierFlags")
	blk := objc.NewBlock(func(_ objc.Block, ev objc.ID) objc.ID {
		flags := objc.Send[uintptr](ev, flagsSel)
		held := flags&commandModifierFlag != 0
		mygo.RunOnMain(func() {
			a.cmdHeld.Set(held)
		})
		return ev
	})
	modifierMonitor = blk
	monitor := objc.Send[objc.ID](eventClass, monitorSel, uintptr(flagsChangedMask), blk)
	if monitor != 0 {
		monitor.Send(objc.RegisterName("retain"))
	}
}
