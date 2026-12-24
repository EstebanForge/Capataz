package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"github.com/EstebanForge/Capataz/internal/adblock"
)

type adListStatus struct {
	ID      string
	Name    string
	Kept    int
	Dropped int
	Ready   bool
}

func (a *spikeApp) adBlockNeeded() bool {
	for _, e := range a.entries {
		if e.spec.EffectiveAdBlock(a.appCfg.AdBlockEnabled()) {
			return true
		}
	}
	return false
}

func (a *spikeApp) adBlockPending(e *serviceEntry) bool {
	if e == nil || !e.spec.EffectiveAdBlock(a.appCfg.AdBlockEnabled()) || a.adTimedOut.Load() {
		return false
	}
	select {
	case <-a.adReady:
		return false
	default:
		return true
	}
}

func (a *spikeApp) contentRulesFor(e *serviceEntry) []*mygo.ContentRules {
	if e == nil || !e.spec.EffectiveAdBlock(a.appCfg.AdBlockEnabled()) {
		return nil
	}
	a.adMu.Lock()
	defer a.adMu.Unlock()
	if len(a.adRules) == 0 {
		return nil
	}
	out := make([]*mygo.ContentRules, len(a.adRules))
	copy(out, a.adRules)
	return out
}

// startAdBlock fetches, converts, and compiles filter lists off the main
// thread. It runs once and closes adReady when done.
func (a *spikeApp) startAdBlock() {
	a.adOnce.Do(func() {
		if !a.adBlockNeeded() {
			close(a.adReady)
			return
		}
		disabledIDs := append([]string(nil), a.appCfg.AdBlockDisabledLists...)
		go func() {
			defer close(a.adReady)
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
				log.Printf("adblock event=no_lists")
				return
			}
			mgr := &adblock.Manager{Dir: cacheDir, Sources: sources}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			lists, err := mgr.Prepare(ctx)
			if err != nil {
				log.Printf("adblock event=prepare_error err=%v", err)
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
			mygo.RunOnMain(func() { a.adStatus.Set(statuses) })
			var compiled []*mygo.ContentRules
			for _, list := range lists {
				log.Printf("adblock list=%s kept=%d dropped=%d network=%d cosmetic=%d exception=%d reasons=%v",
					list.ID, list.Stats.Total-list.Stats.Dropped, list.Stats.Dropped,
					list.Stats.Network, list.Stats.Cosmetic, list.Stats.Exception, list.Stats.Reasons)
				for i, raw := range list.Rules {
					id := fmt.Sprintf("capataz-%s-%d", list.ID, i)
					compiled = append(compiled, compileChunk(id, raw)...)
				}
			}
			a.adMu.Lock()
			a.adRules = compiled
			a.adMu.Unlock()
			log.Printf("adblock event=ready lists=%d chunks=%d", len(lists), len(compiled))
			mygo.RunOnMain(func() { a.applyAdBlockToPages(true) })
		}()
	})
}

// compileChunk compiles one JSON rule array. If the engine rejects it, the
// array is split in halves until the offending rule is isolated and dropped.
func compileChunk(id, data string) []*mygo.ContentRules {
	rules, err := mygo.CompileContentRules(id, data)
	if err == nil {
		return []*mygo.ContentRules{rules}
	}
	var raw []json.RawMessage
	if jerr := json.Unmarshal([]byte(data), &raw); jerr != nil || len(raw) <= 1 {
		log.Printf("adblock id=%s event=compile_error dropped_rules=1 err=%v", id, err)
		return nil
	}
	mid := len(raw) / 2
	left, lerr := json.Marshal(raw[:mid])
	right, rerr := json.Marshal(raw[mid:])
	if lerr != nil || rerr != nil {
		log.Printf("adblock id=%s event=compile_error err=%v", id, err)
		return nil
	}
	out := compileChunk(id+".a", string(left))
	out = append(out, compileChunk(id+".b", string(right))...)
	return out
}

func (a *spikeApp) applyAdBlockToPages(reload bool) {
	a.mu.Lock()
	entries := append([]*serviceEntry(nil), a.entries...)
	views := make(map[string]*mygo.WebView, len(entries))
	for _, e := range entries {
		if e.view != nil {
			views[e.spec.ID] = e.view
		}
	}
	a.mu.Unlock()
	for _, e := range entries {
		view := views[e.spec.ID]
		if view == nil {
			continue
		}
		page := view.Page()
		rules := a.contentRulesFor(e)
		mygo.RunOnMain(func() {
			page.SetContentRules(rules...)
			if reload && len(rules) > 0 {
				page.Reload()
			}
		})
	}
}
