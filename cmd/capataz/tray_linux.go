//go:build linux

package main

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

func watchTrayHost(ctx context.Context, update func(trayHostState)) {
	update(trayHostUnknown)
	conn, err := dbus.ConnectSessionBus()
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

	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, "org.kde.StatusNotifierWatcher"),
	); err != nil {
		update(probeTrayHost(ctx, conn))
		return
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.kde.StatusNotifierWatcher"),
	); err != nil {
		update(probeTrayHost(ctx, conn))
		return
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	update(probeTrayHost(ctx, conn))
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-signals:
			if !ok {
				return
			}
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
