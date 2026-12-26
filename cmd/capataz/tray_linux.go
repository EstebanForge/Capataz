//go:build linux

package main

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

func watchTrayHost(ctx context.Context, update func(trayHostState)) {
	update(trayHostUnknown)
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		update(trayHostAbsent)
		return
	}
	defer conn.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	matchCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	matches := [][]dbus.MatchOption{
		{
			dbus.WithMatchInterface("org.freedesktop.DBus"),
			dbus.WithMatchMember("NameOwnerChanged"),
			dbus.WithMatchArg(0, "org.kde.StatusNotifierWatcher"),
		},
		{
			dbus.WithMatchInterface("org.kde.StatusNotifierWatcher"),
			dbus.WithMatchMember("StatusNotifierHostRegistered"),
		},
		{
			dbus.WithMatchInterface("org.kde.StatusNotifierWatcher"),
			dbus.WithMatchMember("StatusNotifierHostUnregistered"),
		},
		{
			dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
			dbus.WithMatchMember("PropertiesChanged"),
			dbus.WithMatchArg(0, "org.kde.StatusNotifierWatcher"),
		},
	}
	for _, match := range matches {
		if err := conn.AddMatchSignalContext(matchCtx, match...); err != nil {
			update(trayHostAbsent)
			return
		}
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	update(probeTrayHost(ctx, conn))
	var timer *time.Timer
	var timerC <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-signals:
			if !ok {
				if ctx.Err() == nil {
					update(trayHostAbsent)
				}
				return
			}
			if timerC == nil {
				timer = time.NewTimer(100 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timerC = nil
			update(probeTrayHost(ctx, conn))
		}
	}
}

func probeTrayHost(ctx context.Context, conn *dbus.Conn) trayHostState {
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	bus := conn.Object("org.freedesktop.DBus", "/org/freedesktop/DBus")
	var hasWatcher bool
	if err := bus.CallWithContext(callCtx, "org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&hasWatcher); err != nil || !hasWatcher {
		return trayHostAbsent
	}
	watcher := conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher")
	var registered bool
	if err := watcher.CallWithContext(callCtx, "org.freedesktop.DBus.Properties.Get", 0, "org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered").Store(&registered); err != nil || !registered {
		return trayHostAbsent
	}
	return trayHostPresent
}
