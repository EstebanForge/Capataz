package icons

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"testing"
	"time"

	"github.com/EstebanForge/Capataz/internal/netguard"
)

func TestParseIconLinks(t *testing.T) {
	html := `<html><head>
		<link rel="icon" href="/favicon.ico">
		<link rel='apple-touch-icon' sizes='180x180' href='/apple.png'>
		<link rel="stylesheet" href="/style.css">
		<LINK REL="shortcut icon" HREF="https://cdn.example.com/icon.png">
		<!-- <link rel="icon" href="/commented.png"> -->
	</head></html>`
	links := parseIconLinks(html)
	if len(links) != 3 {
		t.Fatalf("got %d links, want 3: %+v", len(links), links)
	}
	if links[0].href != "/favicon.ico" || links[0].apple {
		t.Fatalf("link 0 = %+v", links[0])
	}
	if links[1].href != "/apple.png" || !links[1].apple {
		t.Fatalf("link 1 = %+v", links[1])
	}
	if links[2].href != "https://cdn.example.com/icon.png" || links[2].apple {
		t.Fatalf("link 2 = %+v", links[2])
	}
}

func TestHostOf(t *testing.T) {
	tests := map[string]string{
		"https://mail.google.com/":     "mail.google.com",
		"https://example.com/path?q=1": "example.com",
		"":                             "",
		"not a url":                    "",
	}
	for raw, want := range tests {
		if got := hostOf(raw); got != want {
			t.Errorf("hostOf(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestIsPublicIP(t *testing.T) {
	private := []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.1.1", "::1", "fc00::1"}
	for _, raw := range private {
		if netguard.IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("IsPublicIP(%s) = true, want false", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !netguard.IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("IsPublicIP(%s) = false, want true", raw)
		}
	}
}

func TestCacheRoundTrip(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := save("svc", buf.Bytes()); err != nil {
		t.Fatalf("save() error: %v", err)
	}
	data, ok := Cached("svc")
	if !ok || !bytes.Equal(data, buf.Bytes()) {
		t.Fatalf("Cached() = (%d bytes, %v), want %d bytes", len(data), ok, buf.Len())
	}
	if _, ok := Cached("missing"); ok {
		t.Fatal("Cached(missing) = true, want false")
	}
}

func TestDecodeICOBMP(t *testing.T) {
	const w, h = 2, 2
	entry := make([]byte, 40+w*h*4)
	binary.LittleEndian.PutUint32(entry[0:4], 40)
	binary.LittleEndian.PutUint32(entry[4:8], w)
	binary.LittleEndian.PutUint32(entry[8:12], h*2)
	binary.LittleEndian.PutUint16(entry[14:16], 32)
	// Bottom-up rows: first row in file is bottom row.
	pix := entry[40:]
	pix[0], pix[1], pix[2], pix[3] = 0, 0, 255, 255
	img, err := decodeICOBMP(entry)
	if err != nil {
		t.Fatalf("decodeICOBMP() error: %v", err)
	}
	if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		t.Fatalf("bounds = %v", img.Bounds())
	}
	r, g, b, a := img.At(0, h-1).RGBA()
	if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 || a>>8 != 255 {
		t.Fatalf("pixel = %d,%d,%d,%d", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestHostAllowed(t *testing.T) {
	for _, host := range []string{"localhost", "foo.local", "bar.internal", "127.0.0.1", "10.0.0.5", "::1"} {
		if hostAllowed(host) {
			t.Errorf("hostAllowed(%q) = true, want false", host)
		}
	}
	for _, host := range []string{"mail.google.com", "8.8.8.8"} {
		if !hostAllowed(host) {
			t.Errorf("hostAllowed(%q) = false, want true", host)
		}
	}
}

func TestGoogleDomains(t *testing.T) {
	got := googleDomains("industrialagency.harvestapp.com")
	if len(got) != 2 || got[0] != "industrialagency.harvestapp.com" || got[1] != "harvestapp.com" {
		t.Fatalf("googleDomains() = %v", got)
	}
	if got := googleDomains("harvestapp.com"); len(got) != 1 || got[0] != "harvestapp.com" {
		t.Fatalf("googleDomains(base) = %v", got)
	}
}

func TestFetchShadowedUsesDiskCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	src.SetNRGBA(8, 8, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatal(err)
	}
	if err := save("cached-svc", raw.Bytes()); err != nil {
		t.Fatalf("save raw: %v", err)
	}

	first, err := FetchShadowed(context.Background(), "cached-svc", "https://example.com/")
	if err != nil {
		t.Fatalf("first FetchShadowed: %v", err)
	}
	shadowPath, err := ShadowedCachePath("cached-svc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(shadowPath); err != nil {
		t.Fatalf("expected shadowed cache file at %s: %v", shadowPath, err)
	}
	// Replace the shadowed cache with sentinel bytes; the raw cache still
	// exists and is older, so FetchShadowed must serve the cached shadow.
	sentinel := []byte("shadow-cache-sentinel")
	if err := os.WriteFile(shadowPath, sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := FetchShadowed(context.Background(), "cached-svc", "https://example.com/")
	if err != nil {
		t.Fatalf("second FetchShadowed: %v", err)
	}
	if !bytes.Equal(second, sentinel) {
		t.Fatal("second FetchShadowed did not serve cached shadowed bytes")
	}

	// A newer raw icon invalidates the shadow cache.
	rawPath, err := CachePath("cached-svc")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rawPath, raw.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	newer := time.Now().Add(time.Second)
	if err := os.Chtimes(rawPath, newer, newer); err != nil {
		t.Fatal(err)
	}
	refreshed, err := FetchShadowed(context.Background(), "cached-svc", "https://example.com/")
	if err != nil {
		t.Fatalf("refreshed FetchShadowed: %v", err)
	}
	if bytes.Equal(refreshed, sentinel) || !bytes.Equal(refreshed, first) {
		t.Fatal("newer raw icon did not invalidate the shadow cache")
	}
}
