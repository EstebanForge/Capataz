package adblock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerFetchConvertAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte("||ads.example^\n"))
	}))
	defer srv.Close()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &Manager{
		Dir:     t.TempDir(),
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
		Now:     func() time.Time { return now },
	}
	lists, err := m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if len(lists) != 1 || len(lists[0].Rules) != 1 {
		t.Fatalf("lists = %+v", lists)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}

	// Within TTL: no request, cache serves the converted chunks.
	now = now.Add(time.Hour)
	lists, err = m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare cached: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1 within TTL", hits.Load())
	}
	if len(lists) != 1 || len(lists[0].Rules) != 1 {
		t.Fatalf("cached lists = %+v", lists)
	}

	// Stale: conditional GET returns 304, cached raw list is reused.
	now = now.Add(10 * 24 * time.Hour)
	lists, err = m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare stale: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2 after TTL", hits.Load())
	}
	if len(lists) != 1 || len(lists[0].Rules) != 1 {
		t.Fatalf("lists after 304 = %+v", lists)
	}
}

func TestManagerUsesCacheWhenOffline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("||ads.example^\n"))
	}))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &Manager{
		Dir:     t.TempDir(),
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
		Now:     func() time.Time { return now },
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv.Close()
	now = now.Add(10 * 24 * time.Hour)
	lists, err := m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare offline: %v", err)
	}
	if len(lists) != 1 || len(lists[0].Rules) != 1 {
		t.Fatalf("offline lists = %+v", lists)
	}
}

func TestManagerWritesCacheFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("||ads.example^\n"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	m := &Manager{
		Dir:     dir,
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "test.txt")); err != nil {
		t.Fatalf("raw cache missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "test-0.json")); err != nil {
		t.Fatalf("converted cache missing: %v", err)
	}
}

func TestManagerRejectsPoisonedDownloadAndKeepsCache(t *testing.T) {
	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode.Load() == 0 {
			_, _ = w.Write([]byte("||ads.example^\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>captive portal</body></html>"))
	}))
	defer srv.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	m := &Manager{
		Dir:     dir,
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
		Now:     func() time.Time { return now },
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	metaPath := filepath.Join(dir, "test.meta.json")
	before, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	mode.Store(1)
	now = now.Add(10 * 24 * time.Hour)
	lists, err := m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare poisoned: %v", err)
	}
	if len(lists) != 1 || len(lists[0].Rules) != 1 {
		t.Fatalf("lists = %+v, want cached good list", lists)
	}
	after, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("meta changed after poisoned download:\nbefore=%s\nafter=%s", before, after)
	}
}

func TestManagerRejectsHTMLOnFirstFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>portal</body></html>"))
	}))
	defer srv.Close()
	m := &Manager{
		Dir:     t.TempDir(),
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
	}
	if _, err := m.Prepare(context.Background()); err == nil {
		t.Fatalf("Prepare() = nil error, want error for html response")
	}
}

func TestManagerOfflineDoesNotResetTTL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("||ads.example^\n"))
	}))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	m := &Manager{
		Dir:     dir,
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
		Now:     func() time.Time { return now },
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	metaPath := filepath.Join(dir, "test.meta.json")
	before, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	now = now.Add(10 * 24 * time.Hour)
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare offline: %v", err)
	}
	after, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("offline run changed meta:\nbefore=%s\nafter=%s", before, after)
	}
}

func TestManagerPrepareConcurrentOrderAndSaveChunk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("||" + r.URL.Path[1:] + ".example.com^\n"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	m := &Manager{
		Dir:    dir,
		Client: srv.Client(),
		Sources: []Source{
			{ID: "first", Name: "First", URL: srv.URL + "/first"},
			{ID: "second", Name: "Second", URL: srv.URL + "/second"},
			{ID: "third", Name: "Third", URL: srv.URL + "/third"},
		},
	}
	lists, err := m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if len(lists) != 3 || lists[0].ID != "first" || lists[1].ID != "second" || lists[2].ID != "third" {
		t.Fatalf("unexpected list order: %+v", lists)
	}

	pruned := []byte(`[{"trigger":{"url-filter":".*"},"action":{"type":"block"}}]`)
	if err := m.SaveChunk("first", 0, pruned); err != nil {
		t.Fatalf("SaveChunk: %v", err)
	}
	reloaded, err := m.Prepare(context.Background())
	if err != nil {
		t.Fatalf("second Prepare: %v", err)
	}
	if reloaded[0].Rules[0] != string(pruned) {
		t.Fatalf("reloaded chunk = %q, want %q", reloaded[0].Rules[0], pruned)
	}
}

func TestManagerWarmCacheDoesNotRewriteMeta(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("||ads.example^\n"))
	}))
	defer srv.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &Manager{
		Dir:     t.TempDir(),
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
		Now:     func() time.Time { return now },
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	metaPath := filepath.Join(m.Dir, "test.meta.json")
	before, err := os.Stat(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare warm: %v", err)
	}
	after, err := os.Stat(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("warm cache rewrote meta: before=%v after=%v", before.ModTime(), after.ModTime())
	}
}

func TestManagerWarmCacheDetectsRawEditOn304(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte("||oldads.example^\n"))
	}))
	defer srv.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &Manager{
		Dir:     t.TempDir(),
		Client:  srv.Client(),
		Sources: []Source{{ID: "test", Name: "Test", URL: srv.URL}},
		Now:     func() time.Time { return now },
	}
	lists, err := m.Prepare(context.Background())
	if err != nil || len(lists) != 1 {
		t.Fatalf("first Prepare = (%+v, %v)", lists, err)
	}
	rawPath := filepath.Join(m.Dir, "test.txt")
	if err := os.WriteFile(rawPath, []byte("||newads.example^\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := now.Add(2 * time.Hour)
	if err := os.Chtimes(rawPath, future, future); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * 24 * time.Hour)
	lists, err = m.Prepare(context.Background())
	if err != nil || len(lists) != 1 {
		t.Fatalf("second Prepare = (%+v, %v)", lists, err)
	}
	joined := strings.Join(lists[0].Rules, "\n")
	if !strings.Contains(joined, "newads") {
		t.Fatalf("raw edit was not reconverted on 304: %s", joined)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2", hits.Load())
	}
}
