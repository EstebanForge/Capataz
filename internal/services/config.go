package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AppConfig holds general settings for the whole app.
type AppConfig struct {
	UserAgent            string   `json:"user_agent,omitempty"`
	GlobalMods           []string `json:"global_mods,omitempty"`
	CloseToTray          bool     `json:"close_to_tray,omitempty"`
	AdBlock              *bool    `json:"adblock,omitempty"`
	AdBlockDisabledLists []string `json:"adblock_disabled_lists,omitempty"`
}

// AppConfigPath returns the per-user general app configuration path.
func AppConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "config.json"), nil
}

// LoadAppConfig returns the general app configuration, or defaults when absent.
func LoadAppConfig() (AppConfig, error) {
	path, err := AppConfigPath()
	if err != nil {
		return AppConfig{}, err
	}
	return LoadAppConfigFrom(path)
}

// LoadAppConfigFrom reads app configuration from path, returning defaults when absent.
func LoadAppConfigFrom(path string) (AppConfig, error) {
	var cfg AppConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// SaveAppConfig persists the general app configuration to config.json.
func SaveAppConfig(cfg AppConfig) error {
	path, err := AppConfigPath()
	if err != nil {
		return err
	}
	return SaveAppConfigTo(path, cfg)
}

// SaveAppConfigTo atomically writes cfg as indented JSON to path.
func SaveAppConfigTo(path string, cfg AppConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

// AdBlockEnabled reports whether ad blocking is on. It defaults to true when
// config.json does not set adblock.
func (c AppConfig) AdBlockEnabled() bool {
	if c.AdBlock != nil {
		return *c.AdBlock
	}
	return true
}

// EffectiveUserAgent returns the app default user agent, or the Safari default.
func (c AppConfig) EffectiveUserAgent() string {
	if c.UserAgent != "" {
		return c.UserAgent
	}
	return SafariMacUserAgent
}

type fileConfig struct {
	Services []serviceOverride `json:"services"`
}

type serviceOverride struct {
	ID         string            `json:"id"`
	Name       string            `json:"name,omitempty"`
	URL        string            `json:"url,omitempty"`
	UserAgent  string            `json:"user_agent,omitempty"`
	Options    map[string]string `json:"options,omitempty"`
	InAppHosts []string          `json:"in_app_hosts,omitempty"`
	Enabled    *bool             `json:"enabled,omitempty"`
	ModEnabled *bool             `json:"mod_enabled,omitempty"`
	AdBlock    *bool             `json:"adblock,omitempty"`
}

// ConfigPath returns the per-user service configuration file path.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "services.json"), nil
}

// Load returns the built-in services merged with the user's services.json overrides.
func Load() ([]Spec, error) {
	path, err := ConfigPath()
	if err != nil {
		return Default(), err
	}
	return LoadFrom(path)
}

// LoadFrom returns the built-in services merged with overrides and custom
// services from path. A missing file is not an error.
func LoadFrom(path string) ([]Spec, error) {
	defaults := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	var cfg fileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return defaults, fmt.Errorf("%s: %w", path, err)
	}

	byID := make(map[string]Spec, len(defaults))
	for _, spec := range defaults {
		byID[spec.ID] = spec
	}

	seen := make(map[string]struct{}, len(cfg.Services))
	out := make([]Spec, 0, max(len(defaults), len(cfg.Services)))

	for _, o := range cfg.Services {
		id := strings.TrimSpace(o.ID)
		if id == "" {
			return defaults, fmt.Errorf("%s: service entry missing id", path)
		}
		base, known := byID[id]
		if !known {
			if strings.TrimSpace(o.URL) == "" {
				return defaults, fmt.Errorf("%s: unknown service %q", path, id)
			}
			base = Spec{ID: id, Name: id}
		}
		if o.Name != "" {
			base.Name = o.Name
		}
		if o.URL != "" {
			base.URL = o.URL
		}
		if o.UserAgent != "" {
			base.UserAgent = o.UserAgent
		}
		if len(o.Options) > 0 {
			opts := make(map[string]string, len(base.Options)+len(o.Options))
			for k, v := range base.Options {
				opts[k] = v
			}
			for k, v := range o.Options {
				opts[k] = v
			}
			base.Options = opts
		}
		if o.InAppHosts != nil {
			hosts := make([]string, len(o.InAppHosts))
			copy(hosts, o.InAppHosts)
			base.InAppHosts = hosts
		}
		if o.Enabled != nil {
			base.Disabled = !*o.Enabled
		}
		if o.ModEnabled != nil {
			base.ModDisabled = !*o.ModEnabled
		}
		if o.AdBlock != nil {
			v := *o.AdBlock
			base.AdBlock = &v
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, base)
	}

	// Keep built-in services that were not explicitly overridden.
	for _, spec := range defaults {
		if _, ok := seen[spec.ID]; !ok {
			out = append(out, spec)
		}
	}
	return out, nil
}

// Save persists specs in order to services.json.
func Save(specs []Spec) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	return SaveTo(path, specs)
}

// SaveTo atomically writes specs as indented JSON to path.
func SaveTo(path string, specs []Spec) error {
	cfg := fileConfig{Services: make([]serviceOverride, 0, len(specs))}
	for _, spec := range specs {
		id := strings.TrimSpace(spec.ID)
		if id == "" {
			continue
		}
		enabled := !spec.Disabled
		modEnabled := !spec.ModDisabled
		o := serviceOverride{
			ID:         id,
			Name:       strings.TrimSpace(spec.Name),
			URL:        strings.TrimSpace(spec.URL),
			UserAgent:  strings.TrimSpace(spec.UserAgent),
			Enabled:    &enabled,
			ModEnabled: &modEnabled,
		}
		if len(spec.Options) > 0 {
			o.Options = make(map[string]string, len(spec.Options))
			for k, v := range spec.Options {
				o.Options[k] = v
			}
		}
		if len(spec.InAppHosts) > 0 {
			o.InAppHosts = make([]string, len(spec.InAppHosts))
			copy(o.InAppHosts, spec.InAppHosts)
		}
		if spec.AdBlock != nil {
			v := *spec.AdBlock
			o.AdBlock = &v
		}
		cfg.Services = append(cfg.Services, o)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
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
