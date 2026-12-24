package mods

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const (
	maxStoreBytes = 256 << 10
	maxKeyBytes   = 128
	maxValueBytes = 64 << 10
	maxStoreKeys  = 512
)

// Store persists small per-mod string maps as 0600 JSON files.
type Store struct {
	mu      sync.Mutex
	baseDir string
}

// NewStore creates a Store rooted at baseDir.
func NewStore(baseDir string) *Store {
	return &Store{baseDir: baseDir}
}

func (s *Store) filePath(modID string) (string, error) {
	if !validNameRe.MatchString(modID) {
		return "", fmt.Errorf("mods: invalid mod id %q", modID)
	}
	return filepath.Join(s.baseDir, modID+".json"), nil
}

func (s *Store) readLocked(modID string) (map[string]string, error) {
	path, err := s.filePath(modID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if m == nil {
		m = map[string]string{}
	}
	return m, nil
}

func (s *Store) writeLocked(modID string, m map[string]string) error {
	path, err := s.filePath(modID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxStoreBytes {
		return fmt.Errorf("mods: store exceeds %d bytes", maxStoreBytes)
	}
	if err := os.MkdirAll(s.baseDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.baseDir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// Get returns the value for key and whether it exists.
func (s *Store) Get(modID, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(modID)
	if err != nil {
		return "", false, err
	}
	v, ok := m[key]
	return v, ok, nil
}

// Set writes key=value for modID.
func (s *Store) Set(modID, key, value string) error {
	if key == "" || len(key) > maxKeyBytes {
		return fmt.Errorf("mods: key must be 1..%d bytes", maxKeyBytes)
	}
	if len(value) > maxValueBytes {
		return fmt.Errorf("mods: value exceeds %d bytes", maxValueBytes)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(modID)
	if err != nil {
		return err
	}
	if _, exists := m[key]; !exists && len(m) >= maxStoreKeys {
		return fmt.Errorf("mods: store exceeds %d keys", maxStoreKeys)
	}
	m[key] = value
	return s.writeLocked(modID, m)
}

// Delete removes key for modID.
func (s *Store) Delete(modID, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(modID)
	if err != nil {
		return err
	}
	delete(m, key)
	return s.writeLocked(modID, m)
}

// Keys returns the sorted key names stored for modID.
func (s *Store) Keys(modID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(modID)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, nil
}
