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
}

// settingsForm owns the settings panel fields and the pure diff of its effects.
type settingsForm struct {
	closeToTray   *ui.Signal[bool]
	userAgent     *ui.Signal[string]
	globalMods    *ui.Signal[string]
	idleSuspend   *ui.Signal[string]
	adBlock       *ui.Signal[bool]
	adListEnabled map[string]*ui.Signal[bool]
	adBlockGlobal bool
}

func newSettingsForm(cfg services.AppConfig) *settingsForm {
	f := &settingsForm{
		closeToTray:   ui.NewSignal(cfg.CloseToTray),
		userAgent:     ui.NewSignal(cfg.UserAgent),
		globalMods:    ui.NewSignal(strings.Join(cfg.GlobalMods, ", ")),
		idleSuspend:   ui.NewSignal(strconv.Itoa(cfg.IdleSuspendMinutes)),
		adBlock:       ui.NewSignal(cfg.AdBlockEnabled()),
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
	f.adBlock.Set(cfg.AdBlockEnabled())
	f.adBlockGlobal = cfg.AdBlockEnabled()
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

func (f *settingsForm) SetGlobalAdBlock(enabled bool) {
	f.adBlockGlobal = enabled
}

func (f *settingsForm) Config() (services.AppConfig, error) {
	idleRaw := strings.TrimSpace(f.idleSuspend.Peek())
	idleMins := 0
	if idleRaw != "" {
		n, err := strconv.Atoi(idleRaw)
		if err != nil || n < 0 || n > services.MaxIdleSuspendMinutes {
			return services.AppConfig{}, fmt.Errorf("auto-hibernate minutes must be 0..10080")
		}
		idleMins = n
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
		AdBlock:              &adBlock,
		AdBlockDisabledLists: disabledLists,
	}, nil
}

func (f *settingsForm) Diff(old, next services.AppConfig) settingsEffects {
	return settingsEffects{
		ReloadServices: !slices.Equal(old.GlobalMods, next.GlobalMods) || old.EffectiveUserAgent() != next.EffectiveUserAgent(),
		AdblockChanged: old.AdBlockEnabled() != next.AdBlockEnabled() || !slices.Equal(old.AdBlockDisabledLists, next.AdBlockDisabledLists),
	}
}
