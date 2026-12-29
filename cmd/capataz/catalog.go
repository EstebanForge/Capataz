package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/EstebanForge/Capataz/internal/icons"
	"github.com/EstebanForge/Capataz/internal/services"
)

// catalogEffects describes what the app must do after a committed catalog edit.
type catalogEffects struct {
	RevokeTokenID      string
	ReloadID           string
	ZoomChangedID      string
	AutoSuspendChanged bool
	NeedsFallback      bool
	RecompileAdblock   bool
	Removed            *serviceEntry
	DeleteDataID       string
}

// serviceCatalog is the transaction module for configured Services: it
// persists first, commits to the runtime once, and returns the effects the
// app must apply.
type serviceCatalog struct {
	runtime *serviceRuntime
	save    func([]services.Spec) error
}

func newServiceCatalog(runtime *serviceRuntime) *serviceCatalog {
	return &serviceCatalog{runtime: runtime, save: services.Save}
}

func needsReloadOnSave(old, cur services.Spec) bool {
	return old.URL != cur.URL ||
		old.ResolvedURL() != cur.ResolvedURL() ||
		old.UserAgent != cur.UserAgent ||
		old.ModDisabled != cur.ModDisabled
}

// revokeTokenOnSave reports whether saving cur in place of old must drop
// the service's capability token. The resolved URL must be compared as
// well as the template: an option value can move the page to another
// origin while the URL template stays byte-identical.
func revokeTokenOnSave(old, cur services.Spec) bool {
	return old.URL != cur.URL ||
		old.ResolvedURL() != cur.ResolvedURL() ||
		(cur.Disabled && !old.Disabled) ||
		(cur.ModDisabled && !old.ModDisabled)
}

func (c *serviceCatalog) specs(list []*serviceEntry) []services.Spec {
	specs := make([]services.Spec, 0, len(list))
	for _, e := range list {
		specs = append(specs, e.spec)
	}
	return specs
}

func (c *serviceCatalog) Update(e *serviceEntry, next services.Spec, globalAdblock bool) (catalogEffects, error) {
	if e == nil {
		return catalogEffects{}, fmt.Errorf("catalog: nil service")
	}
	if err := next.ValidateOptions(); err != nil {
		return catalogEffects{}, err
	}
	if err := services.ValidateZoomPercent(next.ZoomPercent); err != nil {
		return catalogEffects{}, err
	}
	if err := services.ValidateAutoSuspend(next.AutoSuspendEnabled, next.AutoSuspendMinutes); err != nil {
		return catalogEffects{}, err
	}
	if err := services.ValidateAuthPopupPaths(next.AuthPopupPaths); err != nil {
		return catalogEffects{}, err
	}
	old := e.spec
	list := c.runtime.Snapshot()
	specs := make([]services.Spec, 0, len(list))
	oldNeeded, newNeeded := false, false
	for _, item := range list {
		oldSpec := item.spec
		if oldSpec.EffectiveAdBlock(globalAdblock) {
			oldNeeded = true
		}
		if item == e {
			specs = append(specs, next)
			if next.EffectiveAdBlock(globalAdblock) {
				newNeeded = true
			}
		} else {
			specs = append(specs, oldSpec)
			if oldSpec.EffectiveAdBlock(globalAdblock) {
				newNeeded = true
			}
		}
	}
	if err := c.save(specs); err != nil {
		return catalogEffects{}, err
	}
	c.runtime.UpdateSpec(e, next)
	eff := catalogEffects{}
	if revokeTokenOnSave(old, next) {
		eff.RevokeTokenID = next.ID
	}
	if needsReloadOnSave(old, next) || (next.Disabled && !old.Disabled) {
		eff.ReloadID = next.ID
	} else if old.ZoomPercent != next.ZoomPercent {
		eff.ZoomChangedID = next.ID
	}
	if old.AutoSuspendEnabled != next.AutoSuspendEnabled || old.AutoSuspendMinutes != next.AutoSuspendMinutes {
		eff.AutoSuspendChanged = true
	}
	if next.Disabled && c.runtime.ActiveID().Peek() == next.ID {
		eff.NeedsFallback = true
	}
	if !oldNeeded && newNeeded {
		eff.RecompileAdblock = true
	}
	return eff, nil
}

func (c *serviceCatalog) Add(spec services.Spec, globalAdblock bool) (*serviceEntry, catalogEffects, error) {
	if err := spec.ValidateOptions(); err != nil {
		return nil, catalogEffects{}, err
	}
	if err := services.ValidateZoomPercent(spec.ZoomPercent); err != nil {
		return nil, catalogEffects{}, err
	}
	if err := services.ValidateAutoSuspend(spec.AutoSuspendEnabled, spec.AutoSuspendMinutes); err != nil {
		return nil, catalogEffects{}, err
	}
	if err := services.ValidateAuthPopupPaths(spec.AuthPopupPaths); err != nil {
		return nil, catalogEffects{}, err
	}
	list := c.runtime.Snapshot()
	oldNeeded := false
	for _, e := range list {
		if e.spec.EffectiveAdBlock(globalAdblock) {
			oldNeeded = true
			break
		}
	}
	newNeeded := oldNeeded || spec.EffectiveAdBlock(globalAdblock)
	specs := c.specs(list)
	specs = append(specs, spec)
	if err := c.save(specs); err != nil {
		return nil, catalogEffects{}, err
	}
	entry := c.runtime.Add(spec)
	c.runtime.ReplaceAll(append(list, entry))
	eff := catalogEffects{}
	if !oldNeeded && newNeeded {
		eff.RecompileAdblock = true
	}
	return entry, eff, nil
}

func (c *serviceCatalog) Remove(id string, deleteData bool) (catalogEffects, error) {
	list := c.runtime.Snapshot()
	next := make([]*serviceEntry, 0, len(list))
	var removed *serviceEntry
	for _, e := range list {
		if e.spec.ID == id {
			removed = e
			continue
		}
		next = append(next, e)
	}
	if removed == nil {
		return catalogEffects{}, fmt.Errorf("catalog: unknown service %q", id)
	}
	specs := c.specs(next)
	if err := c.save(specs); err != nil {
		return catalogEffects{}, err
	}
	c.runtime.Delete(id)
	c.runtime.ReplaceAll(next)
	eff := catalogEffects{Removed: removed}
	if deleteData {
		eff.DeleteDataID = id
	}
	if c.runtime.ActiveID().Peek() == id {
		eff.NeedsFallback = true
	}
	return eff, nil
}

func (c *serviceCatalog) Move(id string, delta int) error {
	list := c.runtime.Snapshot()
	idx := -1
	for i, e := range list {
		if e.spec.ID == id {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(list) {
		return nil
	}
	next := append([]*serviceEntry(nil), list...)
	next[idx], next[target] = next[target], next[idx]
	if err := c.save(c.specs(next)); err != nil {
		return err
	}
	c.runtime.ReplaceAll(next)
	return nil
}

func firstEnabledEntry(entries []*serviceEntry) *serviceEntry {
	for _, e := range entries {
		if e != nil && !e.spec.Disabled {
			return e
		}
	}
	return nil
}

// Apply performs the side effects of a committed catalog edit. The only
// external policy it delegates is whether ad blocking must recompile.
func (c *serviceCatalog) Apply(eff catalogEffects, applyAdblock func(recompile bool)) {
	if eff.RevokeTokenID != "" {
		c.runtime.RevokeToken(eff.RevokeTokenID)
	}
	if eff.Removed != nil {
		c.runtime.Unload(eff.Removed)
	}
	if eff.DeleteDataID != "" {
		// Unload calls view.Destroy on the main thread; MyGo closes the native
		// view and detaches the session before this deletion runs.
		id := eff.DeleteDataID
		if dir, err := os.UserConfigDir(); err == nil {
			if err := os.RemoveAll(filepath.Join(dir, "Capataz", "sessions", "svc-"+id)); err != nil {
				log.Printf("service=%s event=session_delete_error err=%v", id, err)
			}
		}
		if dir, err := icons.CachePath(id); err == nil {
			if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
				log.Printf("service=%s event=icon_delete_error err=%v", id, err)
			}
		}
		if dir, err := icons.ShadowedCachePath(id); err == nil {
			if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
				log.Printf("service=%s event=shadow_delete_error err=%v", id, err)
			}
		}
	}
	if eff.NeedsFallback {
		c.runtime.FallbackActive(firstEnabledEntry(c.runtime.Snapshot()))
	}
	if applyAdblock != nil {
		applyAdblock(eff.RecompileAdblock)
	}
	if eff.ReloadID != "" {
		if e := c.runtime.ByID(eff.ReloadID); e != nil && c.runtime.HasView(e) {
			c.runtime.Unload(e)
			if !e.spec.Disabled && c.runtime.ActiveID().Peek() == e.spec.ID {
				c.runtime.EnsureLoaded(e)
			}
		}
	} else if eff.ZoomChangedID != "" {
		if e := c.runtime.ByID(eff.ZoomChangedID); e != nil {
			c.runtime.ApplyServiceZoom(e)
		}
	}
	if eff.AutoSuspendChanged {
		c.runtime.RescheduleIdle()
	}
}
