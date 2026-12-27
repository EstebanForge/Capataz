//go:build !linux || android || (!amd64 && !arm64 && !loong64)

package main

import "context"

func watchTrayHost(ctx context.Context, update func(trayHostState)) {
	update(trayHostPresent)
}
