//go:build !linux

package main

import "context"

func watchTrayHost(ctx context.Context, update func(trayHostState)) {
	update(trayHostPresent)
}
