package icons

import (
	"bytes"
	"image"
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
	extractAlpha(src, b, alpha, outW, outH, pad, dy)

	// Two-pass separable box blur approximates a soft Gaussian falloff.
	tmp := make([]float32, outW*outH)
	boxBlurH(alpha, tmp, outW, outH, radius)
	boxBlurV(tmp, alpha, outW, outH, radius)
	boxBlurH(alpha, tmp, outW, outH, radius)
	boxBlurV(tmp, alpha, outW, outH, radius)

	canvas := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	for y := range outH {
		row := y * outW
		dst := y * canvas.Stride
		for x := range outW {
			a := alpha[row+x]
			if a <= 0 {
				continue
			}
			v := uint8(math.Round(float64(a) * shadowAlpha * 255.0))
			if v == 0 {
				continue
			}
			i := dst + x*4
			canvas.Pix[i] = shadowR
			canvas.Pix[i+1] = shadowG
			canvas.Pix[i+2] = shadowB
			canvas.Pix[i+3] = v
		}
	}

	draw.Draw(canvas, image.Rect(pad, pad, pad+w, pad+h), src, b.Min, draw.Over)

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Grayscale returns a PNG with RGB channels converted to Rec. 709 luma
// (weights applied to the gamma-encoded values) while preserving the source alpha channel.
func Grayscale(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return data, nil
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a == 0 {
				continue
			}
			// Convert premultiplied 16-bit RGBA to non-premultiplied luminance.
			rn := float64(r) / float64(a)
			gn := float64(g) / float64(a)
			bn := float64(bl) / float64(a)
			lum := uint8(math.Round((0.2126*rn + 0.7152*gn + 0.0722*bn) * 255.0))
			i := y*dst.Stride + x*4
			dst.Pix[i] = lum
			dst.Pix[i+1] = lum
			dst.Pix[i+2] = lum
			dst.Pix[i+3] = uint8(a >> 8)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func extractAlpha(src image.Image, b image.Rectangle, alpha []float32, outW, outH, pad, dy int) {
	w, h := b.Dx(), b.Dy()
	fill := func(px func(x, y int) uint8) {
		for y := range h {
			dstY := y + pad + dy
			if dstY < 0 || dstY >= outH {
				continue
			}
			row := dstY * outW
			for x := range w {
				alpha[row+x+pad] = float32(px(x, y)) / 255.0
			}
		}
	}
	switch img := src.(type) {
	case *image.NRGBA:
		fill(func(x, y int) uint8 {
			return img.Pix[(y+b.Min.Y-img.Rect.Min.Y)*img.Stride+(x+b.Min.X-img.Rect.Min.X)*4+3]
		})
	case *image.RGBA:
		fill(func(x, y int) uint8 {
			return img.Pix[(y+b.Min.Y-img.Rect.Min.Y)*img.Stride+(x+b.Min.X-img.Rect.Min.X)*4+3]
		})
	case *image.Alpha:
		fill(func(x, y int) uint8 {
			return img.Pix[(y+b.Min.Y-img.Rect.Min.Y)*img.Stride+(x+b.Min.X-img.Rect.Min.X)]
		})
	case *image.Gray:
		fill(func(int, int) uint8 { return 255 })
	default:
		fill(func(x, y int) uint8 {
			_, _, _, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			return uint8(a >> 8)
		})
	}
}

func boxBlurH(src, dst []float32, w, h, r int) {
	norm := float32(2*r + 1)
	for y := range h {
		row := y * w
		var sum float32
		for k := 0; k <= r && k < w; k++ {
			sum += src[row+k]
		}
		for x := range w {
			dst[row+x] = sum / norm
			if add := x + r + 1; add < w {
				sum += src[row+add]
			}
			if sub := x - r; sub >= 0 {
				sum -= src[row+sub]
			}
		}
	}
}

func boxBlurV(src, dst []float32, w, h, r int) {
	norm := float32(2*r + 1)
	for x := range w {
		var sum float32
		for k := 0; k <= r && k < h; k++ {
			sum += src[k*w+x]
		}
		for y := range h {
			dst[y*w+x] = sum / norm
			if add := y + r + 1; add < h {
				sum += src[add*w+x]
			}
			if sub := y - r; sub >= 0 {
				sum -= src[sub*w+x]
			}
		}
	}
}
