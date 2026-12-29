package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/EstebanForge/Capataz/internal/fsutil"
)

// AppConfig holds general settings for the whole app.
type AppConfig struct {
	UserAgent            string   `json:"user_agent,omitempty"`
	GlobalMods           []string `json:"global_mods,omitempty"`
	CloseToTray          bool     `json:"close_to_tray,omitempty"`
	IdleSuspendMinutes   int      `json:"idle_suspend_minutes,omitempty"`
	ZoomPercent          int      `json:"zoom_percent,omitempty"`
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
	if err := ValidateZoomPercent(cfg.ZoomPercent); err != nil {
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
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

// AdBlockEnabled reports whether ad blocking is on. It defaults to true when
// config.json does not set adblock.
func (c AppConfig) AdBlockEnabled() bool {
	if c.AdBlock != nil {
		return *c.AdBlock
	}
	return true
}

// EffectiveUserAgent returns the app default user agent, or the platform default.
func (c AppConfig) EffectiveUserAgent() string {
	if c.UserAgent != "" {
		return c.UserAgent
	}
	return DefaultUserAgent()
}

// EffectiveZoomPercent returns the app default zoom percentage (100 when unset).
func (c AppConfig) EffectiveZoomPercent() int {
	if c.ZoomPercent > 0 {
		return c.ZoomPercent
	}
	return DefaultZoomPercent
}

// EffectiveZoomFactor returns the app default zoom factor (1.0 when unset).
func (c AppConfig) EffectiveZoomFactor() float64 {
	return float64(c.EffectiveZoomPercent()) / 100.0
}

// legacyPresetInAppHosts records earlier built-in in_app_hosts lists that
// SaveTo wrote out verbatim before the preset grew more hosts. A saved list
// identical to the old default was never customized, so the current preset
// wins instead of pinning the stale list.
var legacyPresetInAppHosts = map[string][]string{
	"bitbucket": {"id.atlassian.com", "auth.atlassian.com"},
}

func isLegacyPresetInAppHosts(id string, hosts []string) bool {
	preset := presetFor(id)
	if preset.ID == "" {
		return false
	}
	legacy, ok := legacyPresetInAppHosts[preset.ID]
	if !ok {
		return false
	}
	return slices.Equal(NormalizeInAppHosts(hosts), legacy)
}

type fileConfig struct {
	Services []serviceOverride `json:"services"`
}

type serviceOverride struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name,omitempty"`
	URL                string            `json:"url,omitempty"`
	UserAgent          *string           `json:"user_agent,omitempty"`
	Options            map[string]string `json:"options,omitempty"`
	InAppHosts         *[]string         `json:"in_app_hosts,omitempty"`
	AuthPopupPaths     *[]string         `json:"auth_popup_paths,omitempty"`
	Enabled            *bool             `json:"enabled,omitempty"`
	ModEnabled         *bool             `json:"mod_enabled,omitempty"`
	AdBlock            *bool             `json:"adblock,omitempty"`
	ZoomPercent        *int              `json:"zoom_percent,omitempty"`
	AutoSuspendEnabled *bool             `json:"auto_suspend_enabled,omitempty"`
	AutoSuspendMinutes *int              `json:"auto_suspend_minutes,omitempty"`
}

// ConfigPath returns the per-user service configuration file path.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Capataz", "services.json"), nil
}

// Load returns the configured services from the user's services.json, or the
// starter pair when the file is absent.
func Load() ([]Spec, error) {
	path, err := ConfigPath()
	if err != nil {
		return Default(), err
	}
	return LoadFrom(path)
}

// LoadFrom returns the configured services from path. The file is the sole
// source of truth: every listed entry becomes a configured service, inheriting
// omitted fields from the matching Catalog preset. A missing file is not an
// error and yields Default().
func LoadFrom(path string) ([]Spec, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	var cfg fileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}

	seen := make(map[string]struct{}, len(cfg.Services))
	out := make([]Spec, 0, len(cfg.Services))

	for _, o := range cfg.Services {
		id := strings.TrimSpace(o.ID)
		if id == "" {
			return Default(), fmt.Errorf("%s: service entry missing id", path)
		}
		base := presetFor(id)
		known := base.ID != ""
		if !known {
			if strings.TrimSpace(o.URL) == "" {
				return Default(), fmt.Errorf("%s: unknown service %q", path, id)
			}
			base = Spec{ID: id, Name: id}
		}
		// Second instances ("<preset>-N") keep their own id but inherit the base preset.
		base.ID = id
		if o.Name != "" {
			base.Name = o.Name
		}
		if o.URL != "" {
			base.URL = o.URL
		}
		if o.UserAgent != nil {
			base.UserAgent = strings.TrimSpace(*o.UserAgent)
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
		if o.InAppHosts != nil && !isLegacyPresetInAppHosts(id, *o.InAppHosts) {
			hosts := make([]string, len(*o.InAppHosts))
			copy(hosts, *o.InAppHosts)
			base.InAppHosts = hosts
		}
		if o.AuthPopupPaths != nil {
			base.AuthPopupPaths = NormalizeAuthPopupPaths(*o.AuthPopupPaths)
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
		if o.ZoomPercent != nil {
			base.ZoomPercent = *o.ZoomPercent
		}
		if o.AutoSuspendEnabled != nil {
			base.AutoSuspendEnabled = *o.AutoSuspendEnabled
		}
		if o.AutoSuspendMinutes != nil {
			base.AutoSuspendMinutes = *o.AutoSuspendMinutes
		}
		if err := base.ValidateOptions(); err != nil {
			return Default(), fmt.Errorf("%s: %s: %w", path, id, err)
		}
		if err := ValidateZoomPercent(base.ZoomPercent); err != nil {
			return Default(), fmt.Errorf("%s: %s: %w", path, id, err)
		}
		if err := ValidateAutoSuspend(base.AutoSuspendEnabled, base.AutoSuspendMinutes); err != nil {
			return Default(), fmt.Errorf("%s: %s: %w", path, id, err)
		}
		if err := ValidateAuthPopupPaths(base.AuthPopupPaths); err != nil {
			return Default(), fmt.Errorf("%s: %s: %w", path, id, err)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, base)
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
		ua := strings.TrimSpace(spec.UserAgent)
		// Fields still equal to the preset stay out of services.json so later
		// preset fixes reach existing users; only real overrides are pinned.
		preset := presetFor(id)
		o := serviceOverride{
			ID:         id,
			Name:       strings.TrimSpace(spec.Name),
			URL:        strings.TrimSpace(spec.URL),
			UserAgent:  &ua,
			Enabled:    &enabled,
			ModEnabled: &modEnabled,
		}
		if hosts := NormalizeInAppHosts(spec.InAppHosts); !slices.Equal(hosts, NormalizeInAppHosts(preset.InAppHosts)) {
			o.InAppHosts = &hosts
		}
		if paths := NormalizeAuthPopupPaths(spec.AuthPopupPaths); !slices.Equal(paths, NormalizeAuthPopupPaths(preset.AuthPopupPaths)) {
			o.AuthPopupPaths = &paths
		}
		if len(spec.Options) > 0 {
			o.Options = make(map[string]string, len(spec.Options))
			for k, v := range spec.Options {
				o.Options[k] = v
			}
		}
		if spec.AdBlock != nil {
			v := *spec.AdBlock
			o.AdBlock = &v
		}
		if spec.ZoomPercent > 0 {
			z := spec.ZoomPercent
			o.ZoomPercent = &z
		}
		if spec.AutoSuspendEnabled {
			v := true
			o.AutoSuspendEnabled = &v
		}
		if spec.AutoSuspendMinutes > 0 {
			m := spec.AutoSuspendMinutes
			o.AutoSuspendMinutes = &m
		}
		cfg.Services = append(cfg.Services, o)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(path, data, 0o600)
}
