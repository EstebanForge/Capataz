package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

func trayIconPNG() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fg := color.NRGBA{R: 37, G: 99, B: 235, A: 255}
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}

	for y := 2; y < size-2; y++ {
		for x := 2; x < size-2; x++ {
			img.SetNRGBA(x, y, fg)
		}
	}
	// Draw a minimal "H" mark for Capataz.
	for y := 8; y < size-8; y++ {
		for x := 8; x < 12; x++ {
			img.SetNRGBA(x, y, white)
		}
		for x := size - 12; x < size-8; x++ {
			img.SetNRGBA(x, y, white)
		}
	}
	for y := 14; y < 18; y++ {
		for x := 12; x < size-12; x++ {
			img.SetNRGBA(x, y, white)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
