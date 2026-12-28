package icons

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestWithDropShadow(t *testing.T) {
	// Create a 32x32 transparent PNG with a centered opaque square.
	src := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 8; y < 24; y++ {
		for x := 8; x < 24; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}

	out, err := WithDropShadow(raw.Bytes())
	if err != nil {
		t.Fatalf("WithDropShadow() error: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode shadowed PNG: %v", err)
	}
	if img.Bounds().Dx() <= 32 || img.Bounds().Dy() <= 32 {
		t.Fatalf("bounds = %v, want padded larger than 32x32", img.Bounds())
	}

	// Just below the original square (offset by pad), alpha must be > 0 from the shadow.
	pad := (img.Bounds().Dx() - 32) / 2
	_, _, _, aBelow := img.At(pad+16, pad+24).RGBA()
	if aBelow == 0 {
		t.Fatal("expected non-zero shadow alpha below the icon glyph")
	}

	// Top-left corner stays transparent.
	_, _, _, aCorner := img.At(0, 0).RGBA()
	if aCorner != 0 {
		t.Fatalf("top-left corner alpha = %d, want 0", aCorner)
	}
}

func TestWithDropShadowInvalid(t *testing.T) {
	if _, err := WithDropShadow([]byte("not a png")); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
}

func TestGrayscale(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	src.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 255, B: 0, A: 128})
	src.SetNRGBA(2, 0, color.NRGBA{R: 0, G: 0, B: 255, A: 0})
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}

	out, err := Grayscale(raw.Bytes())
	if err != nil {
		t.Fatalf("Grayscale() error: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode grayscale PNG: %v", err)
	}

	r, g, b, a := img.At(0, 0).RGBA()
	if r != g || g != b {
		t.Fatalf("opaque red pixel not gray: r=%d g=%d b=%d", r, g, b)
	}
	if a != 0xffff {
		t.Fatalf("opaque alpha = %d, want 65535", a)
	}

	r, g, b, a = img.At(1, 0).RGBA()
	if r != g || g != b {
		t.Fatalf("semi-transparent green pixel not gray: r=%d g=%d b=%d", r, g, b)
	}
	if a == 0 || a == 0xffff {
		t.Fatalf("semi-transparent alpha lost: %d", a)
	}

	if _, _, _, a = img.At(2, 0).RGBA(); a != 0 {
		t.Fatalf("transparent pixel alpha = %d, want 0", a)
	}

	if _, err := Grayscale([]byte("not a png")); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
}

func BenchmarkWithDropShadow(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 8; y < 56; y++ {
		for x := 8; x < 56; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 255, G: 120, B: 40, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		b.Fatal(err)
	}
	data := raw.Bytes()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := WithDropShadow(data); err != nil {
			b.Fatal(err)
		}
	}
}
