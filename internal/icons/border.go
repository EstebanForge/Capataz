package icons

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// WithWhiteBorder returns a PNG with a white outline of width pixels around
// the icon's alpha silhouette. The canvas grows by width on each side so the
// outline is not clipped.
func WithWhiteBorder(data []byte, width int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if width <= 0 {
		return data, nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return data, nil
	}

	outW := w + width*2
	outH := h + width*2
	alpha := make([]float32, outW*outH)
	for y := range h {
		for x := range w {
			_, _, _, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a == 0 {
				continue
			}
			v := float32(a) / 65535.0
			for dy := -width; dy <= width; dy++ {
				oy := y + width + dy
				if oy < 0 || oy >= outH {
					continue
				}
				for dx := -width; dx <= width; dx++ {
					if dx*dx+dy*dy > width*width {
						continue
					}
					ox := x + width + dx
					if ox < 0 || ox >= outW {
						continue
					}
					idx := oy*outW + ox
					if v > alpha[idx] {
						alpha[idx] = v
					}
				}
			}
		}
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	for i, a := range alpha {
		if a <= 0 {
			continue
		}
		canvas.SetNRGBA(i%outW, i/outW, color.NRGBA{R: 255, G: 255, B: 255, A: uint8(math.Round(float64(a) * 255))})
	}
	draw.Draw(canvas, image.Rect(width, width, width+w, width+h), src, b.Min, draw.Over)

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
