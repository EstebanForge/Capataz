//go:build linux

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
}
