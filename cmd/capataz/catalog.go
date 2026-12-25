package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/EstebanForge/Capataz/internal/icons"
	"github.com/EstebanForge/Capataz/internal/services"
)

// catalogEffects describes what the app must do after a committed catalog edit.
type catalogEffects struct {
	RevokeTokenID    string
	ReloadID         string
	DisabledActive   bool
	RecompileAdblock bool
	Removed          *serviceEntry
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

func (c *serviceCatalog) specs(list []*serviceEntry) []services.Spec {
	specs := make([]services.Spec, 0, len(list))
	for _, e := range list {
		specs = append(specs, c.runtime.Spec(e))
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
	old := c.runtime.Spec(e)
	list := c.runtime.Snapshot()
	specs := make([]services.Spec, 0, len(list))
	for _, item := range list {
		if item == e {
			specs = append(specs, next)
		} else {
			specs = append(specs, c.runtime.Spec(item))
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
	}
	if next.Disabled && c.runtime.ActiveID().Peek() == next.ID {
		eff.DisabledActive = true
	}
	if old.EffectiveAdBlock(globalAdblock) != next.EffectiveAdBlock(globalAdblock) {
		eff.RecompileAdblock = true
	}
	return eff, nil
}

func (c *serviceCatalog) Add(spec services.Spec) (*serviceEntry, catalogEffects, error) {
	if err := spec.ValidateOptions(); err != nil {
		return nil, catalogEffects{}, err
	}
	list := c.runtime.Snapshot()
	specs := c.specs(list)
	specs = append(specs, spec)
	if err := c.save(specs); err != nil {
		return nil, catalogEffects{}, err
	}
	entry := c.runtime.Add(spec)
	c.runtime.ReplaceAll(append(list, entry))
	return entry, catalogEffects{}, nil
}

func (c *serviceCatalog) Remove(id string, deleteData bool) (*serviceEntry, catalogEffects, error) {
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
		return nil, catalogEffects{}, fmt.Errorf("catalog: unknown service %q", id)
	}
	specs := c.specs(next)
	if err := c.save(specs); err != nil {
		return nil, catalogEffects{}, err
	}
	c.runtime.Delete(id)
	c.runtime.ReplaceAll(next)
	if deleteData {
		if dir, err := os.UserConfigDir(); err == nil {
			_ = os.RemoveAll(filepath.Join(dir, "Capataz", "sessions", "svc-"+id))
		}
		if dir, err := icons.CachePath(id); err == nil {
			_ = os.Remove(dir)
		}
		if dir, err := icons.ShadowedCachePath(id); err == nil {
			_ = os.Remove(dir)
		}
	}
	eff := catalogEffects{RevokeTokenID: id, Removed: removed}
	if c.runtime.ActiveID().Peek() == id {
		eff.DisabledActive = true
	}
	return removed, eff, nil
}

func (c *serviceCatalog) Move(id string, delta int) (catalogEffects, error) {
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
		return catalogEffects{}, nil
	}
	next := append([]*serviceEntry(nil), list...)
	next[idx], next[target] = next[target], next[idx]
	if err := c.save(c.specs(next)); err != nil {
		return catalogEffects{}, err
	}
	c.runtime.ReplaceAll(next)
	return catalogEffects{}, nil
}
