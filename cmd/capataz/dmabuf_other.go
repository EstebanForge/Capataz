//go:build !(linux && !android && (amd64 || arm64 || loong64))

package main

// setDMABUFRenderer does nothing: only mygo's Linux backend has the setting.
func setDMABUFRenderer() {}
