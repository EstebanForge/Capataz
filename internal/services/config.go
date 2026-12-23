package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// AppConfig holds general settings for the whole app.
type AppConfig struct {
	Theme            string `json:"theme,omitempty"`
	SidebarCollapsed *bool  `json:"sidebar_collapsed,omitempty"`
	UserAgent        string `json:"user_agent,omitempty"`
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
	cfg := AppConfig{}
	path, err := AppConfigPath()
	if err != nil {
		return cfg, err
	}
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
	switch cfg.Theme {
	case "", "system", "light", "dark":
	default:
		return cfg, fmt.Errorf("%s: unknown theme %q", path, cfg.Theme)
	}
	return cfg, nil
}

// ThemeValue returns the configured theme or "system".
func (c AppConfig) ThemeValue() string {
	if c.Theme == "" {
		return "system"
	}
	return c.Theme
}

// SidebarCollapsedValue returns the configured sidebar default (true when unset).
func (c AppConfig) SidebarCollapsedValue() bool {
	if c.SidebarCollapsed == nil {
		return true
	}
	return *c.SidebarCollapsed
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
	ID        string            `json:"id"`
	Name      string            `json:"name,omitempty"`
	URL       string            `json:"url,omitempty"`
	UserAgent string            `json:"user_agent,omitempty"`
	Options   map[string]string `json:"options,omitempty"`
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

// LoadFrom returns the built-in services merged with overrides from path.
// A missing file is not an error.
func LoadFrom(path string) ([]Spec, error) {
	specs := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return specs, nil
	}
	if err != nil {
		return specs, err
	}
	var cfg fileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return specs, fmt.Errorf("%s: %w", path, err)
	}

	byID := make(map[string]int, len(specs))
	for i := range specs {
		byID[specs[i].ID] = i
	}
	for _, o := range cfg.Services {
		i, ok := byID[o.ID]
		if !ok {
			return specs, fmt.Errorf("%s: unknown service %q", path, o.ID)
		}
		if o.Name != "" {
			specs[i].Name = o.Name
		}
		if o.URL != "" {
			specs[i].URL = o.URL
		}
		if o.UserAgent != "" {
			specs[i].UserAgent = o.UserAgent
		}
		if len(o.Options) > 0 {
			if specs[i].Options == nil {
				specs[i].Options = make(map[string]string, len(o.Options))
			}
			for k, v := range o.Options {
				specs[i].Options[k] = v
			}
		}
	}
	return specs, nil
}
