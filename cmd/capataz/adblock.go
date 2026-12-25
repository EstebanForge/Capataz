package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EstebanForge/Capataz/internal/adblock"
)

type adListStatus struct {
	ID      string
	Name    string
	Kept    int
	Dropped int
	Ready   bool
}

type adblockController struct {
	mu       sync.Mutex
	rules    []*mygo.ContentRules
	ready    chan struct{}
	gen      uint64
	cancel   context.CancelFunc
	status   *ui.Signal[[]adListStatus]
	timedOut atomic.Bool
}

func newAdblockController() *adblockController {
	return &adblockController{
		ready:  make(chan struct{}),
		status: ui.NewSignalFunc[[]adListStatus](nil, nil),
	}
}

func (c *adblockController) ReadyChan() chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ready
}

func (c *adblockController) MarkTimedOut(ready chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready == ready {
		c.timedOut.Store(true)
	}
}

func (c *adblockController) Pending(e *serviceEntry, globalEnabled bool) bool {
	if e == nil || !e.spec.EffectiveAdBlock(globalEnabled) || c.timedOut.Load() {
		return false
	}
	select {
	case <-c.ReadyChan():
		return false
	default:
		return true
	}
}

func (c *adblockController) ContentRulesFor(e *serviceEntry, globalEnabled bool) []*mygo.ContentRules {
	if e == nil || !e.spec.EffectiveAdBlock(globalEnabled) {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.rules) == 0 {
		return nil
	}
	out := make([]*mygo.ContentRules, len(c.rules))
	copy(out, c.rules)
	return out
}

func (a *capatazApp) adBlockNeeded() bool {
	for _, e := range a.runtime.Snapshot() {
		if e.spec.EffectiveAdBlock(a.appCfg.AdBlockEnabled()) {
			return true
		}
	}
	return false
}

// startAdBlock fetches, converts, and compiles filter lists off the main
// thread at startup.
func (a *capatazApp) startAdBlock() {
	a.reloadAdBlock(false)
}

// reloadAdBlock cancels any in-flight list preparation, recompiles the active
// filter lists off the main thread, and applies them to loaded Services.
func (a *capatazApp) reloadAdBlock(applyExisting bool) {
	c := a.adblock
	c.mu.Lock()
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.gen++
	gen := c.gen
	ready := make(chan struct{})
	c.ready = ready
	c.timedOut.Store(false)

	if !a.adBlockNeeded() {
		c.rules = nil
		c.mu.Unlock()
		close(ready)
		mygo.RunOnMain(func() {
			c.status.Set(nil)
			if applyExisting {
				a.applyAdBlockToPages(true)
			}
		})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	c.cancel = cancel
	disabledIDs := append([]string(nil), a.appCfg.AdBlockDisabledLists...)
	c.mu.Unlock()

	go func() {
		defer cancel()
		defer close(ready)
		cacheDir := ""
		if dir, err := os.UserCacheDir(); err == nil {
			cacheDir = filepath.Join(dir, "Capataz", "adblock")
		} else {
			log.Printf("adblock event=cache_dir_error err=%v", err)
			cacheDir = filepath.Join(os.TempDir(), "capataz-adblock")
		}
		disabled := make(map[string]bool, len(disabledIDs))
		for _, id := range disabledIDs {
			disabled[id] = true
		}
		var sources []adblock.Source
		for _, src := range adblock.DefaultSources() {
			if !disabled[src.ID] {
				sources = append(sources, src)
			}
		}
		if len(sources) == 0 {
			c.mu.Lock()
			if c.gen != gen {
				c.mu.Unlock()
				return
			}
			c.rules = nil
			c.mu.Unlock()
			log.Printf("adblock event=no_lists")
			mygo.RunOnMain(func() {
				c.mu.Lock()
				current := c.gen == gen
				c.mu.Unlock()
				if !current {
					return
				}
				c.status.Set(nil)
				if applyExisting {
					a.applyAdBlockToPages(true)
				}
			})
			return
		}
		mgr := &adblock.Manager{Dir: cacheDir, Sources: sources}
		lists, err := mgr.Prepare(ctx)
		if err != nil {
			log.Printf("adblock event=prepare_error err=%v", err)
		}
		if ctx.Err() == context.Canceled {
			return
		}
		c.mu.Lock()
		superseded := c.gen != gen
		c.mu.Unlock()
		if superseded {
			return
		}
		byID := make(map[string]adblock.CompiledList, len(lists))
		for _, l := range lists {
			byID[l.ID] = l
		}
		statuses := make([]adListStatus, 0, len(adblock.DefaultSources()))
		for _, src := range adblock.DefaultSources() {
			st := adListStatus{ID: src.ID, Name: src.Name}
			if l, ok := byID[src.ID]; ok {
				st.Kept = l.Stats.Total - l.Stats.Dropped
				st.Dropped = l.Stats.Dropped
				st.Ready = true
			}
			statuses = append(statuses, st)
		}
		var compiled []*mygo.ContentRules
		for _, list := range lists {
			log.Printf("adblock list=%s kept=%d dropped=%d network=%d cosmetic=%d exception=%d reasons=%v",
				list.ID, list.Stats.Total-list.Stats.Dropped, list.Stats.Dropped,
				list.Stats.Network, list.Stats.Cosmetic, list.Stats.Exception, list.Stats.Reasons)
			for i, raw := range list.Rules {
				id := fmt.Sprintf("capataz-%s-%d", list.ID, i)
				chunkRules, keptRaw, pruned := compileChunk(id, raw)
				compiled = append(compiled, chunkRules...)
				if pruned {
					if keptRaw == nil {
						keptRaw = []json.RawMessage{}
					}
					c.mu.Lock()
					current := c.gen == gen
					c.mu.Unlock()
					if !current {
						return
					}
					if cleaned, err := json.Marshal(keptRaw); err == nil {
						if err := mgr.SaveChunk(list.ID, i, cleaned); err != nil {
							log.Printf("adblock id=%s event=cache_prune_error err=%v", id, err)
						}
					}
				}
			}
		}
		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			return
		}
		c.rules = compiled
		c.mu.Unlock()
		log.Printf("adblock event=ready lists=%d chunks=%d", len(lists), len(compiled))
		mygo.RunOnMain(func() {
			c.mu.Lock()
			current := c.gen == gen
			c.mu.Unlock()
			if !current {
				return
			}
			c.status.Set(statuses)
			a.applyAdBlockToPages(true)
		})
	}()
}

// compileChunk compiles one JSON rule array. If the engine rejects it, the
// array is split in halves until the offending rule is isolated and dropped.
// When pruned is true, keptRaw holds the surviving rules so callers can persist
// the cleaned chunk back to disk and avoid bisecting on future launches.
func compileChunk(id, data string) (compiled []*mygo.ContentRules, keptRaw []json.RawMessage, pruned bool) {
	if strings.TrimSpace(data) == "[]" {
		return nil, nil, false
	}
	rules, err := mygo.CompileContentRules(id, data)
	if err == nil {
		return []*mygo.ContentRules{rules}, nil, false
	}
	var raw []json.RawMessage
	if jerr := json.Unmarshal([]byte(data), &raw); jerr != nil {
		log.Printf("adblock id=%s event=compile_error dropped_rules=1 err=%v", id, err)
		return nil, nil, true
	}
	if len(raw) == 0 {
		return nil, nil, false
	}
	if len(raw) == 1 {
		log.Printf("adblock id=%s event=compile_error dropped_rules=1 err=%v", id, err)
		return nil, nil, true
	}
	mid := len(raw) / 2
	left, lerr := json.Marshal(raw[:mid])
	right, rerr := json.Marshal(raw[mid:])
	if lerr != nil || rerr != nil {
		log.Printf("adblock id=%s event=compile_error err=%v", id, err)
		return nil, nil, true
	}
	leftRules, leftKept, leftPruned := compileChunk(id+".a", string(left))
	if !leftPruned {
		leftKept = raw[:mid]
	}
	rightRules, rightKept, rightPruned := compileChunk(id+".b", string(right))
	if !rightPruned {
		rightKept = raw[mid:]
	}
	out := append(leftRules, rightRules...)
	kept := make([]json.RawMessage, 0, len(leftKept)+len(rightKept))
	kept = append(kept, leftKept...)
	kept = append(kept, rightKept...)
	return out, kept, true
}

func (a *capatazApp) applyAdBlockToPages(reload bool) {
	entries := a.runtime.Snapshot()
	for _, e := range entries {
		view := a.runtime.View(e)
		if view == nil {
			continue
		}
		page := view.Page()
		rules := a.adblock.ContentRulesFor(e, a.appCfg.AdBlockEnabled())
		mygo.RunOnMain(func() {
			page.SetContentRules(rules...)
			if reload && !page.IsSuspended() {
				page.Reload()
			}
		})
	}
}

func (a *capatazApp) applyAdblockChange(recompile bool) {
	if recompile {
		a.reloadAdBlock(true)
		return
	}
	a.applyAdBlockToPages(false)
}
