package main

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/services"
)

type serviceRegistry struct {
	mu          sync.Mutex
	entries     []*serviceEntry
	byID        map[string]*serviceEntry
	loading     map[string]bool
	railEntries *ui.Signal[[]*serviceEntry]
	loaded      *ui.Signal[[]*serviceEntry]
	activeID    *ui.Signal[string]
}

func newServiceRegistry(specs []services.Spec) *serviceRegistry {
	reg := &serviceRegistry{
		byID:    make(map[string]*serviceEntry, len(specs)),
		loading: make(map[string]bool),
		loaded:  ui.NewSignalFunc[[]*serviceEntry](nil, nil),
	}
	entries := make([]*serviceEntry, 0, len(specs))
	for _, spec := range specs {
		entries = append(entries, reg.Add(spec))
	}
	reg.entries = entries
	reg.railEntries = ui.NewSignalFunc(append([]*serviceEntry(nil), entries...), nil)
	activeID := ""
	for _, e := range entries {
		if !e.spec.Disabled {
			activeID = e.spec.ID
			break
		}
	}
	reg.activeID = ui.NewSignal(activeID)
	return reg
}

func (r *serviceRegistry) Add(spec services.Spec) *serviceEntry {
	entry := &serviceEntry{
		spec:      spec,
		session:   mygo.NewSession(spec.SessionName()),
		icon:      ui.NewSignal[ui.ImageSource](nil),
		title:     ui.NewSignal(spec.Name),
		url:       ui.NewSignal(spec.ResolvedURL()),
		unread:    ui.NewSignal(0),
		suspended: ui.NewSignal(false),
		crashed:   ui.NewSignal(false),
		muted:     ui.NewSignal(false),
		audible:   ui.NewSignal(false),
		pid:       ui.NewSignal(0),
		rssKB:     ui.NewSignal(int64(0)),
	}
	r.mu.Lock()
	r.byID[spec.ID] = entry
	r.mu.Unlock()
	return entry
}

func (r *serviceRegistry) ByID(id string) *serviceEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byID[id]
}

func (r *serviceRegistry) Active() *serviceEntry {
	return r.ByID(r.activeID.Get())
}

func (r *serviceRegistry) Snapshot() []*serviceEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*serviceEntry(nil), r.entries...)
}

func (r *serviceRegistry) ReplaceAll(list []*serviceEntry) {
	r.mu.Lock()
	r.entries = append([]*serviceEntry(nil), list...)
	r.mu.Unlock()
	r.railEntries.Set(append([]*serviceEntry(nil), list...))
}

func (r *serviceRegistry) Delete(id string) {
	r.mu.Lock()
	delete(r.byID, id)
	r.mu.Unlock()
}

func (r *serviceRegistry) AllocID(base string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := base
	for i := 2; ; i++ {
		if _, exists := r.byID[id]; !exists {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

func (r *serviceRegistry) BeginLoading(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loading[id] {
		return false
	}
	r.loading[id] = true
	return true
}

func (r *serviceRegistry) EndLoading(id string) {
	r.mu.Lock()
	delete(r.loading, id)
	r.mu.Unlock()
}

func (r *serviceRegistry) SetView(e *serviceEntry, view serviceView) {
	r.mu.Lock()
	e.view = view
	e.viewGen++
	r.mu.Unlock()
}

func (r *serviceRegistry) TakeView(e *serviceEntry) serviceView {
	r.mu.Lock()
	view := e.view
	e.view = nil
	e.viewGen++
	r.mu.Unlock()
	return view
}

func (r *serviceRegistry) HasView(e *serviceEntry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return e != nil && e.view != nil
}

func (r *serviceRegistry) BeginSuspend(e *serviceEntry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil || e.suspendPending {
		return false
	}
	e.suspendPending = true
	return true
}

func (r *serviceRegistry) EndSuspend(e *serviceEntry) {
	if e == nil {
		return
	}
	r.mu.Lock()
	e.suspendPending = false
	r.mu.Unlock()
}

func (r *serviceRegistry) View(e *serviceEntry) serviceView {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil {
		return nil
	}
	return e.view
}

func (r *serviceRegistry) ViewKey(e *serviceEntry) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e == nil {
		return 0
	}
	return e.viewGen
}

func (r *serviceRegistry) MarkLoaded(e *serviceEntry) {
	r.loaded.Update(func(cur []*serviceEntry) []*serviceEntry {
		out := make([]*serviceEntry, len(cur)+1)
		copy(out, cur)
		out[len(cur)] = e
		return out
	})
}

func (r *serviceRegistry) MarkUnloaded(e *serviceEntry) {
	r.loaded.Update(func(cur []*serviceEntry) []*serviceEntry {
		out := make([]*serviceEntry, 0, len(cur))
		for _, item := range cur {
			if item.spec.ID != e.spec.ID {
				out = append(out, item)
			}
		}
		return out
	})
}
