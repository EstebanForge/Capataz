package icons

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestWithWhiteBorder(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 4; y < 12; y++ {
		for x := 4; x < 12; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}

	out, err := WithWhiteBorder(raw.Bytes(), 2)
	if err != nil {
		t.Fatalf("WithWhiteBorder() error: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode bordered PNG: %v", err)
	}
	if got := img.Bounds().Dx(); got != 20 {
		t.Fatalf("width = %d, want 20", got)
	}

	r, g, bl, a := img.At(2+4-1, 2+8).RGBA()
	if a == 0 || r != 0xffff || g != 0xffff || bl != 0xffff {
		t.Fatalf("border pixel = (%d,%d,%d,%d), want opaque white", r, g, bl, a)
	}
	r, g, bl, a = img.At(2+8, 2+8).RGBA()
	if a == 0 || r == 0xffff {
		t.Fatalf("center pixel = (%d,%d,%d,%d), want original red", r, g, bl, a)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("corner alpha = %d, want 0", a)
	}
}

func TestWithWhiteBorderInvalid(t *testing.T) {
	if _, err := WithWhiteBorder([]byte("not a png"), 2); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
}
