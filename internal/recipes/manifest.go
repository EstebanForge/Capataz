package recipes

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var validNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// SecretInjection declares outbound headers populated by Go from recipe secrets.
type SecretInjection struct {
	Headers map[string]string `json:"headers"`
}

// Manifest describes a Capataz service recipe loaded from manifest.json.
type Manifest struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name"`
	Version       string                     `json:"version,omitempty"`
	Preload       []string                   `json:"preload,omitempty"`
	CSS           []string                   `json:"css,omitempty"`
	Hosts         []string                   `json:"hosts,omitempty"`
	Secrets       []string                   `json:"secrets,omitempty"`
	InjectSecrets map[string]SecretInjection `json:"inject_secrets,omitempty"`
}

// Recipe is a validated recipe loaded from disk.
type Recipe struct {
	Manifest Manifest
	Dir      string
	Scripts  []string
	Styles   []string
	allowed  map[string]struct{}
	secrets  map[string]struct{}
}

// BaseDir returns the per-user recipes directory.
func BaseDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "recipes"), nil
}

// LoadForService loads the recipe for serviceID if its directory exists.
// It returns (nil, nil) when no recipe is installed for that service.
func LoadForService(serviceID string) (*Recipe, error) {
	if !validNameRe.MatchString(serviceID) {
		return nil, fmt.Errorf("recipes: invalid service id %q", serviceID)
	}
	base, err := BaseDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, serviceID)
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("recipes: %s is not a directory", dir)
	}
	return LoadFromDir(dir)
}

// LoadFromDir reads and validates a recipe directory containing manifest.json.
func LoadFromDir(dir string) (*Recipe, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, err
	}
	manifestPath, err := resolveInside(realDir, "manifest.json")
	if err != nil {
		return nil, fmt.Errorf("recipes: manifest.json: %w", err)
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("recipes: %s: %w", manifestPath, err)
	}
	if !validNameRe.MatchString(m.ID) {
		return nil, fmt.Errorf("recipes: invalid manifest id %q", m.ID)
	}

	allowed := make(map[string]struct{}, len(m.Hosts))
	for i, raw := range m.Hosts {
		h := strings.ToLower(strings.TrimSpace(raw))
		if err := validateHost(h); err != nil {
			return nil, fmt.Errorf("recipes: host %q: %w", raw, err)
		}
		m.Hosts[i] = h
		allowed[h] = struct{}{}
	}

	secrets := make(map[string]struct{}, len(m.Secrets))
	for _, name := range m.Secrets {
		if !validNameRe.MatchString(name) {
			return nil, fmt.Errorf("recipes: invalid secret name %q", name)
		}
		secrets[name] = struct{}{}
	}

	normalizedInject := make(map[string]SecretInjection, len(m.InjectSecrets))
	for rawHost, inj := range m.InjectSecrets {
		h := strings.ToLower(strings.TrimSpace(rawHost))
		if _, ok := allowed[h]; !ok {
			return nil, fmt.Errorf("recipes: inject_secrets host %q is not in hosts allowlist", rawHost)
		}
		normalizedInject[h] = inj
	}
	m.InjectSecrets = normalizedInject

	scripts, err := readAssets(realDir, m.Preload)
	if err != nil {
		return nil, fmt.Errorf("recipes: preload: %w", err)
	}
	styles, err := readAssets(realDir, m.CSS)
	if err != nil {
		return nil, fmt.Errorf("recipes: css: %w", err)
	}

	return &Recipe{
		Manifest: m,
		Dir:      realDir,
		Scripts:  scripts,
		Styles:   styles,
		allowed:  allowed,
		secrets:  secrets,
	}, nil
}

// HostAllowed reports whether host is in the recipe's exact allowlist.
func (r *Recipe) HostAllowed(host string) bool {
	if r == nil {
		return false
	}
	_, ok := r.allowed[strings.ToLower(strings.TrimSpace(host))]
	return ok
}

// SecretAllowed reports whether name is declared in the recipe manifest.
func (r *Recipe) SecretAllowed(name string) bool {
	if r == nil {
		return false
	}
	_, ok := r.secrets[name]
	return ok
}

func validateHost(host string) error {
	if host == "" {
		return errors.New("empty host")
	}
	if strings.ContainsAny(host, "*:/\\?#@ \t") {
		return errors.New("must be an exact hostname without scheme, port, path, or wildcard")
	}
	return nil
}

func readAssets(realDir string, relPaths []string) ([]string, error) {
	out := make([]string, 0, len(relPaths))
	for _, rel := range relPaths {
		p, err := resolveInside(realDir, rel)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", rel, err)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, string(data))
	}
	return out, nil
}

func resolveInside(realDir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.New("path must be relative")
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("path escapes recipe directory")
	}
	candidate := filepath.Join(realDir, clean)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	prefix := realDir + string(os.PathSeparator)
	if !strings.HasPrefix(resolved, prefix) {
		return "", errors.New("symlink escapes recipe directory")
	}
	return resolved, nil
}
