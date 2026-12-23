package icons

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

const (
	shadowR = 0x20
	shadowG = 0x21
	shadowB = 0x2B
	// shadowAlpha scales the blurred glyph alpha for subtle lift on #8EB69B tiles.
	shadowAlpha = 0.48
)

// WithDropShadow returns a PNG with a subtle alpha-silhouette drop shadow
// composited beneath the decoded icon. Transparent padding is added so the
// shadow is not clipped at the image edges.
func WithDropShadow(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return data, nil
	}

	size := max(w, h)
	dy := max(1, int(math.Round(float64(size)*0.045)))
	radius := max(1, int(math.Round(float64(size)*0.045)))
	pad := max(2, dy+radius)

	outW := w + pad*2
	outH := h + pad*2

	// Extract source alpha offset vertically by dy into a full-canvas buffer.
	alpha := make([]float32, outW*outH)
	for y := range h {
		dstY := y + pad + dy
		if dstY < 0 || dstY >= outH {
			continue
		}
		row := dstY * outW
		for x := range w {
			_, _, _, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			alpha[row+x+pad] = float32(a) / 65535.0
		}
	}

	// Two-pass separable box blur approximates a soft Gaussian falloff.
	tmp := make([]float32, outW*outH)
	boxBlurH(alpha, tmp, outW, outH, radius)
	boxBlurV(tmp, alpha, outW, outH, radius)
	boxBlurH(alpha, tmp, outW, outH, radius)
	boxBlurV(tmp, alpha, outW, outH, radius)

	canvas := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	for i, a := range alpha {
		if a <= 0 {
			continue
		}
		v := uint8(math.Round(float64(a) * shadowAlpha * 255.0))
		if v == 0 {
			continue
		}
		canvas.SetNRGBA(i%outW, i/outW, color.NRGBA{R: shadowR, G: shadowG, B: shadowB, A: v})
	}

	draw.Draw(canvas, image.Rect(pad, pad, pad+w, pad+h), src, b.Min, draw.Over)

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func boxBlurH(src, dst []float32, w, h, r int) {
	norm := float32(2*r + 1)
	for y := range h {
		row := y * w
		for x := range w {
			var sum float32
			for k := -r; k <= r; k++ {
				ix := x + k
				if ix >= 0 && ix < w {
					sum += src[row+ix]
				}
			}
			dst[row+x] = sum / norm
		}
	}
}

func boxBlurV(src, dst []float32, w, h, r int) {
	norm := float32(2*r + 1)
	for y := range h {
		row := y * w
		for x := range w {
			var sum float32
			for k := -r; k <= r; k++ {
				iy := y + k
				if iy >= 0 && iy < h {
					sum += src[iy*w+x]
				}
			}
			dst[row+x] = sum / norm
		}
	}
}
