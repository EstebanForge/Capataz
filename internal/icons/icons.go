package icons

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/EstebanForge/Capataz/internal/fsutil"
	"github.com/EstebanForge/Capataz/internal/netguard"
)

const (
	maxIconBytes = 512 << 10
	maxPageBytes = 256 << 10
)

var (
	commentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	linkTagRe = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRe    = regexp.MustCompile(`(?is)\b(rel|href)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// CacheDir returns the per-user icon cache directory.
func CacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "icons"), nil
}

// CachePath returns the cached PNG path for a service id.
func CachePath(id string) (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, id+".png"), nil
}

// ShadowedCachePath returns the cached drop-shadowed PNG path for a service id.
func ShadowedCachePath(id string) (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, id+".shadow-v1.png"), nil
}

// Cached returns the cached icon bytes for id when present.
func Cached(id string) ([]byte, bool) {
	path, err := CachePath(id)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

// FetchShadowed returns the drop-shadowed PNG for id, serving the shadowed
// disk cache when available so startup avoids repeated blur and PNG encoding.
func FetchShadowed(ctx context.Context, id, pageURL string) ([]byte, error) {
	if shadowPath, err := ShadowedCachePath(id); err == nil {
		if rawPath, rawErr := CachePath(id); rawErr == nil {
			shadowInfo, shadowErr := os.Stat(shadowPath)
			rawInfo, rawInfoErr := os.Stat(rawPath)
			if shadowErr == nil && rawInfoErr == nil && shadowInfo.Size() > 0 && !rawInfo.ModTime().After(shadowInfo.ModTime()) {
				if data, readErr := os.ReadFile(shadowPath); readErr == nil && len(data) > 0 {
					return data, nil
				}
			}
		}
	}
	raw, err := Fetch(ctx, id, pageURL)
	if err != nil {
		return nil, err
	}
	shadowed, err := WithDropShadow(raw)
	if err != nil {
		return raw, nil
	}
	if path, pathErr := ShadowedCachePath(id); pathErr == nil {
		_ = fsutil.WriteFileAtomicDir(path, shadowed, 0o644, 0o755)
	}
	return shadowed, nil
}

// Fetch returns a PNG icon for the service, using the cache when present.
func Fetch(ctx context.Context, id, pageURL string) ([]byte, error) {
	if data, ok := Cached(id); ok {
		return data, nil
	}
	host := hostOf(pageURL)
	if host == "" {
		return nil, fmt.Errorf("icons: no host in %q", pageURL)
	}
	client := netguard.NewPublicHTTPClient(5 * time.Second)
	client.CheckRedirect = checkRedirect

	direct := []string{
		"https://" + host + "/favicon.ico",
		"https://" + host + "/favicon.png",
		"https://" + host + "/favicon.jpg",
	}
	if data, ok := fetchFirstPNG(ctx, client, id, direct); ok {
		return data, nil
	}
	if scraped := scrapeIconLinks(ctx, client, "https://"+host+"/"); len(scraped) > 0 {
		if data, ok := fetchFirstPNG(ctx, client, id, scraped); ok {
			return data, nil
		}
	}
	fallback := make([]string, 0, 2)
	for _, domain := range googleDomains(host) {
		fallback = append(fallback, "https://www.google.com/s2/favicons?domain="+url.QueryEscape(domain)+"&sz=64")
	}
	if data, ok := fetchFirstPNG(ctx, client, id, fallback); ok {
		return data, nil
	}
	return nil, errors.New("icons: no icon found")
}

func fetchFirstPNG(ctx context.Context, client *http.Client, id string, urls []string) ([]byte, bool) {
	for _, u := range urls {
		data, err := fetchPNG(ctx, client, u)
		if err != nil {
			continue
		}
		_ = save(id, data)
		return data, true
	}
	return nil, false
}

func save(id string, data []byte) error {
	path, err := CachePath(id)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomicDir(path, data, 0o644, 0o755); err != nil {
		return err
	}
	if shadowPath, err := ShadowedCachePath(id); err == nil {
		_ = os.Remove(shadowPath)
	}
	return nil
}

func hostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return u.Hostname()
}

func googleDomains(host string) []string {
	parts := strings.Split(host, ".")
	if len(parts) <= 2 {
		return []string{host}
	}
	base := strings.Join(parts[len(parts)-2:], ".")
	if base == host {
		return []string{host}
	}
	return []string{host, base}
}

func scrapeIconLinks(ctx context.Context, client *http.Client, pageURL string) []string {
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return nil
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil
	}
	var plain, apple []string
	for _, link := range parseIconLinks(string(body)) {
		if len(plain)+len(apple) >= 3 {
			break
		}
		abs, err := base.Parse(link.href)
		if err != nil || abs.Scheme != "https" {
			continue
		}
		if link.apple {
			apple = append(apple, abs.String())
			continue
		}
		plain = append(plain, abs.String())
	}
	return append(plain, apple...)
}

type iconLink struct {
	href  string
	apple bool
}

func parseIconLinks(html string) []iconLink {
	html = commentRe.ReplaceAllString(html, "")
	var out []iconLink
	for _, tag := range linkTagRe.FindAllString(html, -1) {
		attrs := map[string]string{}
		for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			attrs[strings.ToLower(m[1])] = strings.TrimSpace(val)
		}
		rel := strings.ToLower(attrs["rel"])
		href := attrs["href"]
		if href == "" || !strings.Contains(rel, "icon") {
			continue
		}
		out = append(out, iconLink{href: href, apple: strings.Contains(rel, "apple")})
	}
	return out
}

func fetchPNG(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, errors.New("icons: non-https url")
	}
	if !hostAllowed(u.Hostname()) {
		return nil, errors.New("icons: blocked host")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("icons: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxIconBytes {
		return nil, errors.New("icons: bad size")
	}
	img, err := decodeIcon(data)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeIcon(data []byte) (image.Image, error) {
	if len(data) >= 6 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0 {
		return decodeICO(data)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

func decodeICO(data []byte) (image.Image, error) {
	if len(data) < 6 {
		return nil, errors.New("ico: short header")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 {
		return nil, errors.New("ico: no entries")
	}
	bestOff, bestSize, bestArea := -1, 0, 0
	for i := 0; i < count; i++ {
		off := 6 + i*16
		if off+16 > len(data) {
			break
		}
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		size := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		offset := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if size <= 0 || offset < 0 || offset+size > len(data) {
			continue
		}
		if area := w * h; area > bestArea {
			bestArea, bestOff, bestSize = area, offset, size
		}
	}
	if bestOff < 0 {
		return nil, errors.New("ico: no valid entry")
	}
	entry := data[bestOff : bestOff+bestSize]
	if bytes.HasPrefix(entry, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		img, _, err := image.Decode(bytes.NewReader(entry))
		return img, err
	}
	return decodeICOBMP(entry)
}

func decodeICOBMP(entry []byte) (image.Image, error) {
	if len(entry) < 40 {
		return nil, errors.New("ico: short dib")
	}
	hdrSize := int(binary.LittleEndian.Uint32(entry[0:4]))
	if hdrSize < 40 || hdrSize > len(entry) {
		return nil, errors.New("ico: bad dib header")
	}
	width := int(int32(binary.LittleEndian.Uint32(entry[4:8])))
	height := int(int32(binary.LittleEndian.Uint32(entry[8:12]))) / 2
	bpp := int(binary.LittleEndian.Uint16(entry[14:16]))
	compression := binary.LittleEndian.Uint32(entry[16:20])
	if width <= 0 || height <= 0 || width > 1024 || height > 1024 {
		return nil, errors.New("ico: bad dimensions")
	}
	if bpp != 32 || compression != 0 {
		return nil, fmt.Errorf("ico: unsupported bpp %d", bpp)
	}
	rowSize := width * 4
	if hdrSize+rowSize*height > len(entry) {
		return nil, errors.New("ico: truncated pixels")
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	allZeroAlpha := true
	for y := 0; y < height; y++ {
		row := entry[hdrSize+(height-1-y)*rowSize : hdrSize+(height-y)*rowSize]
		for x := 0; x < width; x++ {
			b := row[x*4]
			g := row[x*4+1]
			r := row[x*4+2]
			a := row[x*4+3]
			if a != 0 {
				allZeroAlpha = false
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	if allZeroAlpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	return img, nil
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("icons: too many redirects")
	}
	if req.URL.Scheme != "https" || !hostAllowed(req.URL.Hostname()) {
		return errors.New("icons: blocked redirect")
	}
	return nil
}

func hostAllowed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return netguard.IsPublicIP(ip)
	}
	return true
}
