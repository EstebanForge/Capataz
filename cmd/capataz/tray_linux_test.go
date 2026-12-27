//go:build linux && !android && (amd64 || arm64 || loong64)

package main

import (
	"context"
	"testing"
	"time"
)

func TestTrayHostProbeSmoke(t *testing.T) {
	if err := initTrayHost(); err != nil {
		t.Skipf("GIO unavailable: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := connectTrayBus(ctx, 500*time.Millisecond)
	if err != nil {
		t.Skipf("session bus unavailable: %v", err)
	}
	defer gObjectUnref(conn)
	_ = probeTrayHost(conn)
	ids, err := subscribeTraySignals(conn)
	if err != nil {
		t.Fatalf("subscribeTraySignals: %v", err)
	}
	for _, id := range ids {
		if id == 0 {
			t.Fatal("zero subscription id")
		}
		gDBusConnectionSignalUnsub(conn, id)
	}
}
