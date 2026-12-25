//go:build !darwin

package main

import "github.com/egoist/mygo/ui"

func watchUIModifiers(a *capatazApp) {
	ui.Watch(func() bool { return ui.Current().Modifiers()&ui.Cmd != 0 }, func(v, _ bool) {
		a.cmdHeld.Set(v)
	})
}

func watchNativeModifier(*capatazApp) {}
