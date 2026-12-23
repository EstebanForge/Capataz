package main

import _ "embed"

//go:embed tray.png
var trayIconData []byte

func trayIconPNG() []byte {
	return trayIconData
}
