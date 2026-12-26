package adblock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/EstebanForge/Capataz/internal/fsutil"
)

const (
	cacheTTL     = 4 * 24 * time.Hour
	maxListBytes = 32 << 20
)

// Source describes one remote filter list.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// DefaultSources returns the filter lists Capataz ships with.
func DefaultSources() []Source {
	return []Source{
		{ID: "easylist", Name: "EasyList", URL: "https://easylist.to/easylist/easylist.txt"},
		{ID: "easyprivacy", Name: "EasyPrivacy", URL: "https://easylist.to/easylist/easyprivacy.txt"},
		{ID: "peterlowes", Name: "Peter Lowe's Ad and tracking server list", URL: "https://pgl.yoyo.org/adservers/serverlist.php?hostformat=adblockplus&showintro=0&mimetype=plaintext"},
	}
}

// CompiledList is one filter list converted and split into JSON chunks.
type CompiledList struct {
	ID    string
	Name  string
	Rules []string
	Stats Stats
}

type meta struct {
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
	FetchedAt    time.Time `json:"fetched_at"`
	SHA256       string    `json:"sha256,omitempty"`
	Converter    string    `json:"converter,omitempty"`
	Chunks       int       `json:"chunks,omitempty"`
	RawSize      int64     `json:"raw_size,omitempty"`
	RawModTime   int64     `json:"raw_mtime,omitempty"`
	Stats        Stats     `json:"stats,omitempty"`
}

// Manager fetches, converts, and caches filter lists.
type Manager struct {
	Dir      string
	Client   *http.Client
	Sources  []Source
	MaxRules int
	Now      func() time.Time
}

// Prepare returns compiled chunks for every source, using cache when fresh
// or when the network fails. Errors for single sources do not stop others.
func (m *Manager) Prepare(ctx context.Context) ([]CompiledList, error) {
	sources := m.Sources
	if len(sources) == 0 {
		sources = DefaultSources()
	}
	if m.MaxRules <= 0 {
		m.MaxRules = MaxRulesPerList
	}
	if m.Client == nil {
		m.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if m.Now == nil {
		m.Now = time.Now
	}
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return nil, err
	}
	results := make([]CompiledList, len(sources))
	okFlags := make([]bool, len(sources))
	errs := make([]error, len(sources))

	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func(idx int, s Source) {
			defer wg.Done()
			list, err := m.prepareSource(ctx, s)
			if err != nil {
				errs[idx] = fmt.Errorf("%s: %w", s.ID, err)
				return
			}
			results[idx] = list
			okFlags[idx] = true
		}(i, src)
	}
	wg.Wait()

	lists := make([]CompiledList, 0, len(sources))
	var joined []error
	for i := range sources {
		if okFlags[i] {
			lists = append(lists, results[i])
		} else if errs[i] != nil {
			joined = append(joined, errs[i])
		}
	}
	return lists, errors.Join(joined...)
}

// SaveChunk atomically replaces a cached compiled chunk on disk, allowing the
// runtime compiler to persist pruned rule arrays after dropping rejected rules.
func (m *Manager) SaveChunk(id string, index int, raw []byte) error {
	if id == "" || strings.ContainsAny(id, `/\\.`) || index < 0 {
		return fmt.Errorf("invalid chunk target %q[%d]", id, index)
	}
	return fsutil.WriteFileAtomic(m.chunkPath(id, index), raw, 0o600)
}

func (m *Manager) prepareSource(ctx context.Context, src Source) (CompiledList, error) {
	if src.ID == "" || strings.ContainsAny(src.ID, `/\\.`) {
		return CompiledList{}, fmt.Errorf("invalid source id %q", src.ID)
	}
	rawPath := filepath.Join(m.Dir, src.ID+".txt")
	metaPath := filepath.Join(m.Dir, src.ID+".meta.json")

	var md meta
	if data, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(data, &md)
	}
	rawInfo, statErr := os.Stat(rawPath)
	now := m.Now()
	needFetch := statErr != nil || md.FetchedAt.IsZero() || now.Sub(md.FetchedAt) > cacheTTL
	if needFetch {
		body, etag, lastMod, fetched, err := m.fetch(ctx, src, md, statErr == nil)
		switch {
		case err == nil && !fetched:
			md.FetchedAt = now
			if statErr == nil {
				md.RawSize = rawInfo.Size()
				md.RawModTime = rawInfo.ModTime().UnixNano()
			}
			_ = writeMeta(metaPath, md)
		case err == nil:
			if list, ok := m.compileAndStore(src, body, etag, lastMod, md, rawPath, metaPath); ok {
				return list, nil
			}
			// Invalid body: fall back to cache without refreshing the TTL.
		case statErr != nil && !m.cachedChunksAvailable(src.ID, md):
			return CompiledList{}, err
		}
		rawInfo, statErr = os.Stat(rawPath)
	}
	if statErr == nil && md.Converter == ConverterVersion && md.Chunks > 0 &&
		md.RawSize == rawInfo.Size() && md.RawModTime == rawInfo.ModTime().UnixNano() &&
		m.chunksExist(src.ID, md.Chunks) {
		if rules, err := m.readChunks(src.ID, md.Chunks); err == nil {
			return CompiledList{ID: src.ID, Name: src.Name, Rules: rules, Stats: md.Stats}, nil
		}
	}
	if statErr == nil {
		raw, readErr := os.ReadFile(rawPath)
		if readErr == nil {
			sum := sha256.Sum256(raw)
			hash := hex.EncodeToString(sum[:])
			if md.Converter == ConverterVersion && md.SHA256 == hash && md.Chunks > 0 && m.chunksExist(src.ID, md.Chunks) {
				if rules, err := m.readChunks(src.ID, md.Chunks); err == nil {
					if md.RawSize != rawInfo.Size() || md.RawModTime != rawInfo.ModTime().UnixNano() {
						md.RawSize = rawInfo.Size()
						md.RawModTime = rawInfo.ModTime().UnixNano()
						_ = writeMeta(metaPath, md)
					}
					return CompiledList{ID: src.ID, Name: src.Name, Rules: rules, Stats: md.Stats}, nil
				}
			}
			converted, _ := Convert(string(raw))
			chunks, err := converted.Chunks(m.MaxRules)
			if err == nil && len(converted.Rules) > 0 {
				rules := make([]string, 0, len(chunks))
				for i, data := range chunks {
					if err := fsutil.WriteFileAtomic(m.chunkPath(src.ID, i), data, 0o600); err != nil {
						return CompiledList{}, err
					}
					rules = append(rules, string(data))
				}
				m.removeExtraChunks(src.ID, len(chunks))
				md.SHA256 = hash
				md.Converter = ConverterVersion
				md.Chunks = len(chunks)
				md.RawSize = rawInfo.Size()
				md.RawModTime = rawInfo.ModTime().UnixNano()
				md.Stats = converted.Stats
				if err := writeMeta(metaPath, md); err != nil {
					return CompiledList{}, err
				}
				return CompiledList{ID: src.ID, Name: src.Name, Rules: rules, Stats: converted.Stats}, nil
			}
		}
	}
	if m.cachedChunksAvailable(src.ID, md) {
		if rules, err := m.readChunks(src.ID, md.Chunks); err == nil {
			return CompiledList{ID: src.ID, Name: src.Name, Rules: rules, Stats: md.Stats}, nil
		}
	}
	if statErr != nil {
		return CompiledList{}, statErr
	}
	return CompiledList{}, fmt.Errorf("convert: no usable rules")
}

func (m *Manager) cachedChunksAvailable(id string, md meta) bool {
	return md.Chunks > 0 && m.chunksExist(id, md.Chunks)
}

// compileAndStore validates a downloaded list before replacing any cache file.
func (m *Manager) compileAndStore(src Source, body []byte, etag, lastMod string, md meta, rawPath, metaPath string) (CompiledList, bool) {
	converted, _ := Convert(string(body))
	if len(converted.Rules) == 0 {
		return CompiledList{}, false
	}
	chunks, err := converted.Chunks(m.MaxRules)
	if err != nil {
		return CompiledList{}, false
	}
	if err := fsutil.WriteFileAtomic(rawPath, body, 0o600); err != nil {
		return CompiledList{}, false
	}
	rawInfo, err := os.Stat(rawPath)
	if err != nil {
		return CompiledList{}, false
	}
	rules := make([]string, 0, len(chunks))
	for i, data := range chunks {
		if err := fsutil.WriteFileAtomic(m.chunkPath(src.ID, i), data, 0o600); err != nil {
			return CompiledList{}, false
		}
		rules = append(rules, string(data))
	}
	m.removeExtraChunks(src.ID, len(chunks))
	sum := sha256.Sum256(body)
	md.ETag = etag
	md.LastModified = lastMod
	md.FetchedAt = m.Now()
	md.SHA256 = hex.EncodeToString(sum[:])
	md.Converter = ConverterVersion
	md.Chunks = len(chunks)
	md.RawSize = rawInfo.Size()
	md.RawModTime = rawInfo.ModTime().UnixNano()
	md.Stats = converted.Stats
	if err := writeMeta(metaPath, md); err != nil {
		return CompiledList{}, false
	}
	return CompiledList{ID: src.ID, Name: src.Name, Rules: rules, Stats: converted.Stats}, true
}

func (m *Manager) fetch(ctx context.Context, src Source, md meta, haveRaw bool) ([]byte, string, string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return nil, "", "", false, err
	}
	if haveRaw {
		if md.ETag != "" {
			req.Header.Set("If-None-Match", md.ETag)
		}
		if md.LastModified != "" {
			req.Header.Set("If-Modified-Since", md.LastModified)
		}
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, "", "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, "", "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", false, fmt.Errorf("http %s", resp.Status)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); strings.Contains(ct, "text/html") {
		return nil, "", "", false, errors.New("unexpected html response")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListBytes+1))
	if err != nil {
		return nil, "", "", false, err
	}
	if len(body) > maxListBytes {
		return nil, "", "", false, fmt.Errorf("list exceeds %d bytes", maxListBytes)
	}
	trimmed := strings.TrimSpace(string(body))
	lower := strings.ToLower(trimmed)
	if trimmed == "" || strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html") {
		return nil, "", "", false, errors.New("response is not a filter list")
	}
	return body, resp.Header.Get("ETag"), resp.Header.Get("Last-Modified"), true, nil
}

func (m *Manager) chunkPath(id string, i int) string {
	return filepath.Join(m.Dir, fmt.Sprintf("%s-%d.json", id, i))
}

func (m *Manager) chunksExist(id string, n int) bool {
	for i := 0; i < n; i++ {
		if _, err := os.Stat(m.chunkPath(id, i)); err != nil {
			return false
		}
	}
	return true
}

func (m *Manager) readChunks(id string, n int) ([]string, error) {
	rules := make([]string, 0, n)
	for i := 0; i < n; i++ {
		data, err := os.ReadFile(m.chunkPath(id, i))
		if err != nil {
			return nil, err
		}
		rules = append(rules, string(data))
	}
	return rules, nil
}

func (m *Manager) removeExtraChunks(id string, keep int) {
	for i := keep; ; i++ {
		if err := os.Remove(m.chunkPath(id, i)); err != nil {
			return
		}
	}
}

func writeMeta(path string, md meta) error {
	data, err := json.MarshalIndent(md, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'), 0o600)
}
