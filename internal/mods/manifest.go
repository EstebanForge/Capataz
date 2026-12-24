package mods

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var validNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// SecretInjection declares outbound headers populated by Go from mod secrets.
type SecretInjection struct {
	Headers map[string]string `json:"headers"`
}

// Manifest describes a Capataz service mod loaded from manifest.json.
type Manifest struct {
	ID            string                     `json:"id"`
	Name          string                     `json:"name"`
	Version       string                     `json:"version,omitempty"`
	Preload       []string                   `json:"preload,omitempty"`
	CSS           []string                   `json:"css,omitempty"`
	Hosts         []string                   `json:"hosts,omitempty"`
	PopupHosts    []string                   `json:"popup_hosts,omitempty"`
	Secrets       []string                   `json:"secrets,omitempty"`
	InjectSecrets map[string]SecretInjection `json:"inject_secrets,omitempty"`
}

// Mod is a validated mod loaded from disk.
type Mod struct {
	Manifest   Manifest
	Dir        string
	Scripts    []string
	Styles     []string
	allowed    map[string]struct{}
	popupHosts map[string]struct{}
	secrets    map[string]struct{}
	token      string
}

// Token returns the capability token of the mod. The token authorizes the
// calls of the mod: it stays in the closure of the preload script of the
// mod, where the scripts of the service page cannot read it.
func (r *Mod) Token() string {
	if r == nil {
		return ""
	}
	return r.token
}

// BaseDir returns the per-user mods directory.
func BaseDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "mods"), nil
}

// LoadForService loads the mod for serviceID if its directory exists.
// It returns (nil, nil) when no mod is installed for that service.
func LoadForService(serviceID string) (*Mod, error) {
	if !validNameRe.MatchString(serviceID) {
		return nil, fmt.Errorf("mods: invalid service id %q", serviceID)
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
		return nil, fmt.Errorf("mods: %s is not a directory", dir)
	}
	return LoadFromDir(dir)
}

// LoadFromDir reads and validates a mod directory containing manifest.json.
func LoadFromDir(dir string) (*Mod, error) {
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
		return nil, fmt.Errorf("mods: manifest.json: %w", err)
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("mods: %s: %w", manifestPath, err)
	}
	if !validNameRe.MatchString(m.ID) {
		return nil, fmt.Errorf("mods: invalid manifest id %q", m.ID)
	}

	allowed := make(map[string]struct{}, len(m.Hosts))
	for i, raw := range m.Hosts {
		h := strings.ToLower(strings.TrimSpace(raw))
		if err := validateHost(h); err != nil {
			return nil, fmt.Errorf("mods: host %q: %w", raw, err)
		}
		m.Hosts[i] = h
		allowed[h] = struct{}{}
	}

	popupHosts := make(map[string]struct{}, len(m.PopupHosts))
	for i, raw := range m.PopupHosts {
		h := strings.ToLower(strings.TrimSpace(raw))
		if err := validateHost(h); err != nil {
			return nil, fmt.Errorf("mods: popup_host %q: %w", raw, err)
		}
		m.PopupHosts[i] = h
		popupHosts[h] = struct{}{}
	}

	secrets := make(map[string]struct{}, len(m.Secrets))
	for _, name := range m.Secrets {
		if !validNameRe.MatchString(name) {
			return nil, fmt.Errorf("mods: invalid secret name %q", name)
		}
		secrets[name] = struct{}{}
	}

	normalizedInject := make(map[string]SecretInjection, len(m.InjectSecrets))
	for rawHost, inj := range m.InjectSecrets {
		h := strings.ToLower(strings.TrimSpace(rawHost))
		if _, ok := allowed[h]; !ok {
			return nil, fmt.Errorf("mods: inject_secrets host %q is not in hosts allowlist", rawHost)
		}
		normalizedInject[h] = inj
	}
	m.InjectSecrets = normalizedInject

	scripts, err := readAssets(realDir, m.Preload)
	if err != nil {
		return nil, fmt.Errorf("mods: preload: %w", err)
	}
	styles, err := readAssets(realDir, m.CSS)
	if err != nil {
		return nil, fmt.Errorf("mods: css: %w", err)
	}

	token, err := NewToken()
	if err != nil {
		return nil, fmt.Errorf("mods: token: %w", err)
	}

	return &Mod{
		Manifest:   m,
		Dir:        realDir,
		Scripts:    scripts,
		Styles:     styles,
		allowed:    allowed,
		popupHosts: popupHosts,
		secrets:    secrets,
		token:      token,
	}, nil
}

// HostAllowed reports whether host is in the mod's exact allowlist.
func (r *Mod) HostAllowed(host string) bool {
	if r == nil {
		return false
	}
	_, ok := r.allowed[strings.ToLower(strings.TrimSpace(host))]
	return ok
}

// PopupAllowed reports whether rawURL may open in an in-app popup window.
func (r *Mod) PopupAllowed(rawURL string) bool {
	if r == nil || len(r.popupHosts) == 0 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	_, ok := r.popupHosts[strings.ToLower(u.Hostname())]
	return ok
}

// SecretAllowed reports whether name is declared in the mod manifest.
func (r *Mod) SecretAllowed(name string) bool {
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
		return "", errors.New("path escapes mod directory")
	}
	candidate := filepath.Join(realDir, clean)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	prefix := realDir + string(os.PathSeparator)
	if !strings.HasPrefix(resolved, prefix) {
		return "", errors.New("symlink escapes mod directory")
	}
	return resolved, nil
}
