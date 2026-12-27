//go:build linux && !android && (amd64 || arm64 || loong64)

package main

import (
	"context"
	"errors"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

type trayPtr = uintptr

var (
	trayHostOnce sync.Once
	trayHostErr  error

	gBusGetSync                    func(busType int32, cancellable trayPtr, gerr *trayPtr) trayPtr
	gDBusConnectionCallSync        func(conn trayPtr, name, path, iface, method *byte, params, replyType trayPtr, flags, timeout int32, cancellable trayPtr, gerr *trayPtr) trayPtr
	gDBusConnectionSignalSubscribe func(conn trayPtr, sender, iface, member, path, arg0 *byte, flags int32, cb, data, free trayPtr) uint32
	gDBusConnectionSignalUnsub     func(conn trayPtr, id uint32)
	gDBusConnectionIsClosed        func(conn trayPtr) bool
	gVariantNewString              func(s *byte) trayPtr
	gVariantNewTuple               func(children unsafe.Pointer, n uintptr) trayPtr
	gVariantTypeNew                func(s *byte) trayPtr
	gVariantTypeFree               func(typ trayPtr)
	gVariantGetChildValue          func(v trayPtr, i uintptr) trayPtr
	gVariantGetVariant             func(v trayPtr) trayPtr
	gVariantGetBoolean             func(v trayPtr) bool
	gVariantGetTypeString          func(v trayPtr) trayPtr
	gVariantUnref                  func(v trayPtr)
	gSignalConnectData             func(instance trayPtr, signal *byte, handler, data, destroy trayPtr, flags int32) uint64
	gSignalHandlerDisconnect       func(instance trayPtr, id uint64)
	gObjectUnref                   func(obj trayPtr)
	gErrorFree                     func(e trayPtr)
)

const trayWatcherName = "org.kde.StatusNotifierWatcher"

var (
	traySignalCB trayPtr
	trayClosedCB trayPtr
	trayWatchMu  sync.Mutex
	trayWatchCh  chan struct{}
)

func openTrayLib(name string) (trayPtr, error) {
	h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, err
	}
	return h, nil
}

func bindTrayFunc(lib trayPtr, fn any, name string) error {
	sym, err := purego.Dlsym(lib, name)
	if err != nil || sym == 0 {
		return errors.New("missing symbol " + name)
	}
	purego.RegisterFunc(fn, sym)
	return nil
}

func initTrayHost() error {
	trayHostOnce.Do(func() {
		glib, err := openTrayLib("libglib-2.0.so.0")
		if err != nil {
			trayHostErr = err
			return
		}
		gobject, err := openTrayLib("libgobject-2.0.so.0")
		if err != nil {
			trayHostErr = err
			return
		}
		gio, err := openTrayLib("libgio-2.0.so.0")
		if err != nil {
			trayHostErr = err
			return
		}
		bindings := []struct {
			lib trayPtr
			fn  any
			nm  string
		}{
			{gio, &gBusGetSync, "g_bus_get_sync"},
			{gio, &gDBusConnectionCallSync, "g_dbus_connection_call_sync"},
			{gio, &gDBusConnectionSignalSubscribe, "g_dbus_connection_signal_subscribe"},
			{gio, &gDBusConnectionSignalUnsub, "g_dbus_connection_signal_unsubscribe"},
			{gio, &gDBusConnectionIsClosed, "g_dbus_connection_is_closed"},
			{glib, &gVariantNewString, "g_variant_new_string"},
			{glib, &gVariantNewTuple, "g_variant_new_tuple"},
			{glib, &gVariantTypeNew, "g_variant_type_new"},
			{glib, &gVariantTypeFree, "g_variant_type_free"},
			{glib, &gVariantGetChildValue, "g_variant_get_child_value"},
			{glib, &gVariantGetVariant, "g_variant_get_variant"},
			{glib, &gVariantGetBoolean, "g_variant_get_boolean"},
			{glib, &gVariantGetTypeString, "g_variant_get_type_string"},
			{glib, &gVariantUnref, "g_variant_unref"},
			{glib, &gErrorFree, "g_error_free"},
			{gobject, &gObjectUnref, "g_object_unref"},
			{gobject, &gSignalConnectData, "g_signal_connect_data"},
			{gobject, &gSignalHandlerDisconnect, "g_signal_handler_disconnect"},
		}
		for _, b := range bindings {
			if err := bindTrayFunc(b.lib, b.fn, b.nm); err != nil {
				trayHostErr = err
				return
			}
		}
		traySignalCB = purego.NewCallback(func(conn, sender, path, iface, signal, params, data trayPtr) {
			notifyTrayWatch()
		})
		trayClosedCB = purego.NewCallback(func(conn, remote, gerr, data trayPtr) {
			notifyTrayWatch()
		})
	})
	return trayHostErr
}

func notifyTrayWatch() {
	trayWatchMu.Lock()
	ch := trayWatchCh
	trayWatchMu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func trayCStr(s string) *byte {
	if s == "" {
		return nil
	}
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

func trayGoStr(p trayPtr) string {
	if p == 0 {
		return ""
	}
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	n := 0
	for *(*byte)(unsafe.Add(base, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(base), n))
}

func trayErr(e trayPtr) error {
	if e == 0 {
		return nil
	}
	msg := trayGoStr(*(*trayPtr)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&e)), 8)))
	gErrorFree(e)
	if msg == "" {
		msg = "D-Bus error"
	}
	return errors.New(msg)
}

func trayTupleStrings(values ...string) trayPtr {
	children := make([]trayPtr, len(values))
	for i, v := range values {
		children[i] = gVariantNewString(trayCStr(v))
	}
	return gVariantNewTuple(unsafe.Pointer(&children[0]), uintptr(len(children)))
}

func trayCall(conn trayPtr, name, path, iface, method string, params trayPtr, replyType string) trayPtr {
	rt := gVariantTypeNew(trayCStr(replyType))
	defer gVariantTypeFree(rt)
	var gerr trayPtr
	res := gDBusConnectionCallSync(conn, trayCStr(name), trayCStr(path), trayCStr(iface), trayCStr(method), params, rt, 1, 2000, 0, &gerr)
	if res == 0 {
		_ = trayErr(gerr)
		return 0
	}
	return res
}

func trayTupleBool(conn trayPtr, name, path, iface, method string, params trayPtr, replyType string) bool {
	res := trayCall(conn, name, path, iface, method, params, replyType)
	if res == 0 {
		return false
	}
	defer gVariantUnref(res)
	child := gVariantGetChildValue(res, 0)
	if child == 0 {
		return false
	}
	defer gVariantUnref(child)
	if replyType == "(v)" {
		inner := gVariantGetVariant(child)
		if inner == 0 {
			return false
		}
		defer gVariantUnref(inner)
		if trayGoStr(gVariantGetTypeString(inner)) != "b" {
			return false
		}
		return gVariantGetBoolean(inner)
	}
	return gVariantGetBoolean(child)
}

func probeTrayHost(conn trayPtr) bool {
	if !trayTupleBool(conn, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "NameHasOwner",
		trayTupleStrings(trayWatcherName), "(b)") {
		return false
	}
	return trayTupleBool(conn, trayWatcherName, "/StatusNotifierWatcher", "org.freedesktop.DBus.Properties", "Get",
		trayTupleStrings(trayWatcherName, "IsStatusNotifierHostRegistered"), "(v)")
}

func connectTrayBus(ctx context.Context, timeout time.Duration) (trayPtr, error) {
	type result struct {
		conn trayPtr
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		var gerr trayPtr
		conn := gBusGetSync(2, 0, &gerr) // G_BUS_TYPE_SESSION
		if conn == 0 {
			ch <- result{err: trayErr(gerr)}
			return
		}
		ch <- result{conn: conn}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.conn, r.err
	case <-ctx.Done():
		go func() {
			r := <-ch
			if r.conn != 0 {
				gObjectUnref(r.conn)
			}
		}()
		return 0, ctx.Err()
	case <-timer.C:
		go func() {
			r := <-ch
			if r.conn != 0 {
				gObjectUnref(r.conn)
			}
		}()
		return 0, context.DeadlineExceeded
	}
}

func subscribeTraySignals(conn trayPtr) ([]uint32, error) {
	sub := func(sender, iface, member, path, arg0 string) (uint32, error) {
		id := gDBusConnectionSignalSubscribe(conn, trayCStr(sender), trayCStr(iface), trayCStr(member), trayCStr(path), trayCStr(arg0), 0, traySignalCB, 0, 0)
		if id == 0 {
			return 0, errors.New("trayhost: signal subscription failed")
		}
		return id, nil
	}
	specs := []struct{ sender, iface, member, path, arg0 string }{
		{"org.freedesktop.DBus", "org.freedesktop.DBus", "NameOwnerChanged", "/org/freedesktop/DBus", trayWatcherName},
		{"", trayWatcherName, "StatusNotifierHostRegistered", "", ""},
		{"", trayWatcherName, "StatusNotifierHostUnregistered", "", ""},
		{"", "org.freedesktop.DBus.Properties", "PropertiesChanged", "", trayWatcherName},
	}
	ids := make([]uint32, 0, len(specs))
	for _, sp := range specs {
		id, err := sub(sp.sender, sp.iface, sp.member, sp.path, sp.arg0)
		if err != nil {
			for _, old := range ids {
				gDBusConnectionSignalUnsub(conn, old)
			}
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func watchTrayHost(ctx context.Context, update func(trayHostState)) {
	update(trayHostUnknown)
	if err := initTrayHost(); err != nil {
		update(trayHostAbsent)
		return
	}
	conn, err := connectTrayBus(ctx, 2*time.Second)
	if err != nil {
		update(trayHostAbsent)
		return
	}
	defer gObjectUnref(conn)
	closedID := gSignalConnectData(conn, trayCStr("closed"), trayClosedCB, 0, 0, 0)
	if closedID != 0 {
		defer gSignalHandlerDisconnect(conn, closedID)
	}
	signals := make(chan struct{}, 1)
	trayWatchMu.Lock()
	trayWatchCh = signals
	trayWatchMu.Unlock()
	defer func() {
		trayWatchMu.Lock()
		if trayWatchCh == signals {
			trayWatchCh = nil
		}
		trayWatchMu.Unlock()
	}()
	ids, err := subscribeTraySignals(conn)
	if err != nil {
		update(trayHostAbsent)
		return
	}
	defer func() {
		for _, id := range ids {
			if id != 0 {
				gDBusConnectionSignalUnsub(conn, id)
			}
		}
	}()
	emit := func() bool {
		if ctx.Err() != nil {
			return false
		}
		if gDBusConnectionIsClosed(conn) {
			update(trayHostAbsent)
			return false
		}
		present := probeTrayHost(conn)
		if ctx.Err() != nil {
			return false
		}
		if present {
			update(trayHostPresent)
		} else {
			update(trayHostAbsent)
		}
		return true
	}
	if !emit() {
		return
	}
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
		case <-signals:
			if timerC == nil {
				timer = time.NewTimer(100 * time.Millisecond)
				timerC = timer.C
			}
		case <-timerC:
			timerC = nil
			if !emit() {
				return
			}
		}
	}
}
