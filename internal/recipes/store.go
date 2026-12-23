package recipes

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

const maxStoreBytes = 256 << 10

// Store persists small per-recipe string maps as 0600 JSON files.
type Store struct {
	mu      sync.Mutex
	baseDir string
}

// NewStore creates a Store rooted at baseDir.
func NewStore(baseDir string) *Store {
	return &Store{baseDir: baseDir}
}

func (s *Store) filePath(recipeID string) (string, error) {
	if !validNameRe.MatchString(recipeID) {
		return "", fmt.Errorf("recipes: invalid recipe id %q", recipeID)
	}
	return filepath.Join(s.baseDir, recipeID+".json"), nil
}

func (s *Store) readLocked(recipeID string) (map[string]string, error) {
	path, err := s.filePath(recipeID)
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

func (s *Store) writeLocked(recipeID string, m map[string]string) error {
	path, err := s.filePath(recipeID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxStoreBytes {
		return fmt.Errorf("recipes: store exceeds %d bytes", maxStoreBytes)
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
func (s *Store) Get(recipeID, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(recipeID)
	if err != nil {
		return "", false, err
	}
	v, ok := m[key]
	return v, ok, nil
}

// Set writes key=value for recipeID.
func (s *Store) Set(recipeID, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(recipeID)
	if err != nil {
		return err
	}
	m[key] = value
	return s.writeLocked(recipeID, m)
}

// Delete removes key for recipeID.
func (s *Store) Delete(recipeID, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(recipeID)
	if err != nil {
		return err
	}
	delete(m, key)
	return s.writeLocked(recipeID, m)
}

// Keys returns the sorted key names stored for recipeID.
func (s *Store) Keys(recipeID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readLocked(recipeID)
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
