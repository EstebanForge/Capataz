package adblock

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// Compiler is the seam between the adblock runtime and the content-rule
// engine. MyGoCompiler wraps mygo.CompileContentRules; tests use a fake.
type Compiler interface {
	Compile(id, data string) ([]*mygo.ContentRules, error)
}

type MyGoCompiler struct{}

func (MyGoCompiler) Compile(id, data string) ([]*mygo.ContentRules, error) {
	rules, err := mygo.CompileContentRules(id, data)
	if err != nil {
		return nil, err
	}
	return []*mygo.ContentRules{rules}, nil
}

// ListStatus is the per-list preparation result for the UI.
type ListStatus struct {
	ID      string
	Name    string
	Kept    int
	Dropped int
	Ready   bool
}

type ReloadCallbacks struct {
	OnStatus  func([]ListStatus)
	OnApplied func()
}

type RuntimeOptions struct {
	Compiler Compiler
	Sources  []Source
	Dir      string
	Timeout  time.Duration
	Run      func(func())
	Prepare  func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error)
}

// Runtime owns filter-list preparation, generation supersession, readiness,
// chunk pruning, and the compiled content rules.
type readyState struct {
	ch   chan struct{}
	once sync.Once
}

func (s *readyState) close() {
	if s == nil {
		return
	}
	s.once.Do(func() { close(s.ch) })
}

// Runtime owns filter-list preparation, generation supersession, readiness,
// chunk pruning, and the compiled content rules.
type Runtime struct {
	mu       sync.Mutex
	opts     RuntimeOptions
	rules    []*mygo.ContentRules
	ready    *readyState
	gen      uint64
	cancel   context.CancelFunc
	timedOut atomic.Bool
}

func NewRuntime(opts RuntimeOptions) *Runtime {
	if opts.Compiler == nil {
		opts.Compiler = MyGoCompiler{}
	}
	if len(opts.Sources) == 0 {
		opts.Sources = DefaultSources()
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 60 * time.Second
	}
	if opts.Run == nil {
		opts.Run = mygo.RunOnMain
	}
	return &Runtime{opts: opts, ready: &readyState{ch: make(chan struct{})}}
}

func (r *Runtime) ReadyChan() chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ready.ch
}

func (r *Runtime) MarkTimedOut(ready chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ready != nil && r.ready.ch == ready {
		r.timedOut.Store(true)
	}
}

// Close cancels in-flight preparation, invalidates the current generation, and
// closes the ready channel so waiting Services unblock at quit. It is
// idempotent and safe while a Reload goroutine is still running.
func (r *Runtime) Close() {
	r.mu.Lock()
	r.gen++
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	ready := r.ready
	r.mu.Unlock()
	ready.close()
}

func (r *Runtime) Pending() bool {
	if r.timedOut.Load() {
		return false
	}
	select {
	case <-r.ReadyChan():
		return false
	default:
		return true
	}
}

func (r *Runtime) Rules() []*mygo.ContentRules {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.rules) == 0 {
		return nil
	}
	out := make([]*mygo.ContentRules, len(r.rules))
	copy(out, r.rules)
	return out
}

// Reload cancels any in-flight preparation, starts a new generation, and
// reports status/application through callbacks. needed=false clears the rules.
func (r *Runtime) Reload(needed bool, disabledIDs []string, cb ReloadCallbacks) {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.gen++
	gen := r.gen
	ready := &readyState{ch: make(chan struct{})}
	r.ready = ready
	r.timedOut.Store(false)

	if !needed {
		r.rules = nil
		r.mu.Unlock()
		ready.close()
		r.run(func() {
			if cb.OnStatus != nil {
				cb.OnStatus(nil)
			}
			if cb.OnApplied != nil {
				cb.OnApplied()
			}
		})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), r.opts.Timeout)
	r.cancel = cancel
	disabled := make(map[string]bool, len(disabledIDs))
	for _, id := range disabledIDs {
		disabled[id] = true
	}
	r.mu.Unlock()

	go func() {
		defer cancel()
		defer ready.close()
		var sources []Source
		for _, src := range r.opts.Sources {
			if !disabled[src.ID] {
				sources = append(sources, src)
			}
		}
		if len(sources) == 0 {
			r.mu.Lock()
			if r.gen != gen {
				r.mu.Unlock()
				return
			}
			r.rules = nil
			r.mu.Unlock()
			log.Printf("adblock event=no_lists")
			r.run(func() {
				if !r.current(gen) {
					return
				}
				if cb.OnStatus != nil {
					cb.OnStatus(nil)
				}
				if cb.OnApplied != nil {
					cb.OnApplied()
				}
			})
			return
		}
		dir := r.cacheDir()
		lists, err := r.prepare(ctx, dir, sources)
		if err != nil {
			log.Printf("adblock event=prepare_error err=%v", err)
		}
		if ctx.Err() == context.Canceled || !r.current(gen) {
			return
		}
		byID := make(map[string]CompiledList, len(lists))
		for _, l := range lists {
			byID[l.ID] = l
		}
		statuses := make([]ListStatus, 0, len(r.opts.Sources))
		for _, src := range r.opts.Sources {
			st := ListStatus{ID: src.ID, Name: src.Name}
			if l, ok := byID[src.ID]; ok {
				st.Kept = l.Stats.Total - l.Stats.Dropped
				st.Dropped = l.Stats.Dropped
				st.Ready = true
			}
			statuses = append(statuses, st)
		}
		mgr := &Manager{Dir: dir}
		type chunkJob struct {
			listID     string
			chunkIndex int
			id         string
			raw        string
		}
		type chunkResult struct {
			listID     string
			chunkIndex int
			id         string
			rules      []*mygo.ContentRules
			keptRaw    []json.RawMessage
			pruned     bool
		}
		var jobs []chunkJob
		for _, list := range lists {
			log.Printf("adblock list=%s kept=%d dropped=%d network=%d cosmetic=%d exception=%d reasons=%v",
				list.ID, list.Stats.Total-list.Stats.Dropped, list.Stats.Dropped,
				list.Stats.Network, list.Stats.Cosmetic, list.Stats.Exception, list.Stats.Reasons)
			for i, raw := range list.Rules {
				jobs = append(jobs, chunkJob{
					listID:     list.ID,
					chunkIndex: i,
					id:         fmt.Sprintf("capataz-%s-%d", list.ID, i),
					raw:        raw,
				})
				list.Rules[i] = ""
			}
		}
		results := make([]chunkResult, len(jobs))
		workers := min(4, max(1, goruntime.GOMAXPROCS(0)))
		if workers > len(jobs) {
			workers = len(jobs)
		}
		var next atomic.Int64
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					idx := int(next.Add(1) - 1)
					if idx >= len(jobs) {
						return
					}
					if !r.current(gen) {
						return
					}
					job := &jobs[idx]
					rules, keptRaw, pruned := r.compileChunk(job.id, job.raw)
					job.raw = ""
					results[idx] = chunkResult{
						listID:     job.listID,
						chunkIndex: job.chunkIndex,
						id:         job.id,
						rules:      rules,
						keptRaw:    keptRaw,
						pruned:     pruned,
					}
				}
			}()
		}
		wg.Wait()
		var compiled []*mygo.ContentRules
		for _, res := range results {
			if !r.current(gen) {
				return
			}
			compiled = append(compiled, res.rules...)
			if res.pruned {
				keptRaw := res.keptRaw
				if keptRaw == nil {
					keptRaw = []json.RawMessage{}
				}
				if cleaned, err := json.Marshal(keptRaw); err == nil {
					if err := mgr.SaveChunk(res.listID, res.chunkIndex, cleaned); err != nil {
						log.Printf("adblock id=%s event=cache_prune_error err=%v", res.id, err)
					}
				}
			}
		}
		r.mu.Lock()
		if r.gen != gen {
			r.mu.Unlock()
			return
		}
		r.rules = compiled
		r.mu.Unlock()
		log.Printf("adblock event=ready lists=%d chunks=%d", len(lists), len(compiled))
		r.run(func() {
			if !r.current(gen) {
				return
			}
			if cb.OnStatus != nil {
				cb.OnStatus(statuses)
			}
			if cb.OnApplied != nil {
				cb.OnApplied()
			}
		})
	}()
}

func (r *Runtime) current(gen uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.gen == gen
}

func (r *Runtime) run(fn func()) {
	r.opts.Run(fn)
}

func (r *Runtime) cacheDir() string {
	if r.opts.Dir != "" {
		return r.opts.Dir
	}
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, "Capataz", "adblock")
	} else {
		log.Printf("adblock event=cache_dir_error err=%v", err)
		return filepath.Join(os.TempDir(), "capataz-adblock")
	}
}

func (r *Runtime) prepare(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
	if r.opts.Prepare != nil {
		return r.opts.Prepare(ctx, dir, sources)
	}
	mgr := &Manager{Dir: dir, Sources: sources}
	return mgr.Prepare(ctx)
}

// compileChunk compiles one JSON rule array. If the engine rejects it, the
// array is split in halves until the offending rule is isolated and dropped.
// When pruned is true, keptRaw holds the surviving rules so callers can persist
// the cleaned chunk back to disk and avoid bisecting on future launches.
func (r *Runtime) compileChunk(id, data string) (compiled []*mygo.ContentRules, keptRaw []json.RawMessage, pruned bool) {
	if strings.TrimSpace(data) == "[]" {
		return nil, nil, false
	}
	rules, err := r.opts.Compiler.Compile(id, data)
	if err == nil {
		return rules, nil, false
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
	leftRules, leftKept, leftPruned := r.compileChunk(id+".a", string(left))
	if !leftPruned {
		leftKept = raw[:mid]
	}
	rightRules, rightKept, rightPruned := r.compileChunk(id+".b", string(right))
	if !rightPruned {
		rightKept = raw[mid:]
	}
	out := append(leftRules, rightRules...)
	kept := make([]json.RawMessage, 0, len(leftKept)+len(rightKept))
	kept = append(kept, leftKept...)
	kept = append(kept, rightKept...)
	return out, kept, true
}
