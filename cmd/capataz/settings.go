package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/adblock"
	"github.com/EstebanForge/Capataz/internal/services"
)

type settingsEffects struct {
	ReloadServices bool
	AdblockChanged bool
	ZoomChanged    bool
}

// settingsForm owns the settings panel fields and the pure diff of its effects.
type settingsForm struct {
	closeToTray   *ui.Signal[bool]
	userAgent     *ui.Signal[string]
	globalMods    *ui.Signal[string]
	idleSuspend   *ui.Signal[string]
	zoomPercent   *ui.Signal[string]
	adBlock       *ui.Signal[bool]
	adListEnabled map[string]*ui.Signal[bool]
}

func newSettingsForm(cfg services.AppConfig) *settingsForm {
	f := &settingsForm{
		closeToTray:   ui.NewSignal(false),
		userAgent:     ui.NewSignal(""),
		globalMods:    ui.NewSignal(""),
		idleSuspend:   ui.NewSignal(""),
		zoomPercent:   ui.NewSignal(""),
		adBlock:       ui.NewSignal(true),
		adListEnabled: make(map[string]*ui.Signal[bool]),
	}
	for _, src := range adblock.DefaultSources() {
		f.adListEnabled[src.ID] = ui.NewSignal(true)
	}
	f.Load(cfg)
	return f
}

func (f *settingsForm) Load(cfg services.AppConfig) {
	f.closeToTray.Set(cfg.CloseToTray)
	f.userAgent.Set(cfg.UserAgent)
	f.globalMods.Set(strings.Join(cfg.GlobalMods, ", "))
	f.idleSuspend.Set(strconv.Itoa(cfg.IdleSuspendMinutes))
	f.zoomPercent.Set(formatZoomPercent(cfg.ZoomPercent))
	f.adBlock.Set(cfg.AdBlockEnabled())
	disabled := make(map[string]bool, len(cfg.AdBlockDisabledLists))
	for _, id := range cfg.AdBlockDisabledLists {
		disabled[id] = true
	}
	for _, src := range adblock.DefaultSources() {
		if sig := f.adListEnabled[src.ID]; sig != nil {
			sig.Set(!disabled[src.ID])
		}
	}
}

func formatZoomPercent(pct int) string {
	if pct <= 0 {
		return ""
	}
	return strconv.Itoa(pct)
}

func parseZoomPercent(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("zoom percent must be %d..%d (or blank for default)", services.MinZoomPercent, services.MaxZoomPercent)
	}
	if err := services.ValidateZoomPercent(n); err != nil {
		return 0, fmt.Errorf("zoom percent must be %d..%d (or blank for default)", services.MinZoomPercent, services.MaxZoomPercent)
	}
	return n, nil
}

func (f *settingsForm) Config() (services.AppConfig, error) {
	idleRaw := strings.TrimSpace(f.idleSuspend.Peek())
	idleMins := 0
	if idleRaw != "" {
		n, err := strconv.Atoi(idleRaw)
		if err != nil || n < 0 || n > services.MaxIdleSuspendMinutes {
			return services.AppConfig{}, fmt.Errorf("auto-hibernate minutes must be 0..%d", services.MaxIdleSuspendMinutes)
		}
		idleMins = n
	}
	zoomPct, err := parseZoomPercent(f.zoomPercent.Peek())
	if err != nil {
		return services.AppConfig{}, err
	}
	adBlock := f.adBlock.Peek()
	var disabledLists []string
	for _, src := range adblock.DefaultSources() {
		if sig := f.adListEnabled[src.ID]; sig != nil && !sig.Peek() {
			disabledLists = append(disabledLists, src.ID)
		}
	}
	return services.AppConfig{
		UserAgent:            strings.TrimSpace(f.userAgent.Peek()),
		GlobalMods:           splitCSV(f.globalMods.Peek()),
		CloseToTray:          f.closeToTray.Peek(),
		IdleSuspendMinutes:   idleMins,
		ZoomPercent:          zoomPct,
		AdBlock:              &adBlock,
		AdBlockDisabledLists: disabledLists,
	}, nil
}

func settingsDiff(old, next services.AppConfig) settingsEffects {
	return settingsEffects{
		ReloadServices: !slices.Equal(old.GlobalMods, next.GlobalMods) || old.EffectiveUserAgent() != next.EffectiveUserAgent(),
		AdblockChanged: old.AdBlockEnabled() != next.AdBlockEnabled() || !slices.Equal(old.AdBlockDisabledLists, next.AdBlockDisabledLists),
		ZoomChanged:    old.EffectiveZoomPercent() != next.EffectiveZoomPercent(),
	}
}
