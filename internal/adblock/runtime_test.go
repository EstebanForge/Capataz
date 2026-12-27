package adblock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

type fakeCompiler struct {
	mu     sync.Mutex
	calls  int
	reject string
}

func (f *fakeCompiler) Compile(id, data string) ([]*mygo.ContentRules, error) {
	f.mu.Lock()
	f.calls++
	reject := f.reject
	f.mu.Unlock()
	if reject != "" && strings.Contains(data, reject) {
		return nil, errors.New("rejected")
	}
	return nil, nil
}

type blockingCompiler struct {
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *blockingCompiler) Compile(id, data string) ([]*mygo.ContentRules, error) {
	if strings.Contains(data, `"bad"`) {
		f.once.Do(func() { close(f.entered) })
		<-f.release
		return nil, errors.New("rejected")
	}
	return nil, nil
}

func TestMarkTimedOutOnlyCurrentChannel(t *testing.T) {
	r := NewRuntime(RuntimeOptions{Run: func(fn func()) { fn() }})
	oldReady := r.ReadyChan()
	newReady := make(chan struct{})
	r.mu.Lock()
	r.ready = &readyState{ch: newReady}
	r.mu.Unlock()

	r.MarkTimedOut(oldReady)
	if r.timedOut.Load() {
		t.Fatal("stale ready channel marked the current run timed out")
	}
	r.MarkTimedOut(newReady)
	if !r.timedOut.Load() {
		t.Fatal("current ready channel did not mark timeout")
	}
}

func TestCompileChunkEmptyArrayIsNotPruned(t *testing.T) {
	r := NewRuntime(RuntimeOptions{Compiler: &fakeCompiler{}})
	rules, kept, pruned := r.compileChunk("empty", "[]")
	if pruned || len(rules) != 0 || len(kept) != 0 {
		t.Fatalf("compileChunk([]) = (%d rules, %d kept, pruned=%v), want empty and not pruned", len(rules), len(kept), pruned)
	}
}

func TestCompileChunkBisectsAndKeepsGoodRules(t *testing.T) {
	fc := &fakeCompiler{reject: `"bad"`}
	r := NewRuntime(RuntimeOptions{Compiler: fc})
	data := `[{"good":1},{"bad":2},{"good":3},{"good":4}]`
	rules, kept, pruned := r.compileChunk("chunk", data)
	if !pruned {
		t.Fatal("expected chunk to be pruned")
	}
	if len(rules) != 0 {
		t.Fatalf("rules = %d, want 0 from fake compiler", len(rules))
	}
	if len(kept) != 3 {
		t.Fatalf("kept = %d, want 3 good rules", len(kept))
	}
	for _, raw := range kept {
		if strings.Contains(string(raw), `"bad"`) {
			t.Fatalf("bad rule survived: %s", raw)
		}
	}
}

func TestRuntimeReloadSupersedesPrevious(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		n := calls.Add(1)
		if n == 1 {
			close(started)
			<-release
			return []CompiledList{{ID: "first", Name: "First", Rules: []string{"[]"}}}, nil
		}
		return []CompiledList{{ID: "second", Name: "Second", Rules: []string{"[]"}}}, nil
	}
	statusCh := make(chan []ListStatus, 2)
	var applied atomic.Int32
	r := NewRuntime(RuntimeOptions{
		Compiler: &fakeCompiler{},
		Sources:  []Source{{ID: "first", Name: "First"}, {ID: "second", Name: "Second"}},
		Dir:      t.TempDir(),
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	cb := ReloadCallbacks{
		OnStatus:  func(s []ListStatus) { statusCh <- s },
		OnApplied: func() { applied.Add(1) },
	}
	r.Reload(true, nil, cb)
	<-started
	r.Reload(true, nil, cb)
	select {
	case statuses := <-statusCh:
		if len(statuses) != 2 || statuses[0].Ready || !statuses[1].Ready {
			t.Fatalf("statuses = %+v, want only second ready", statuses)
		}
	case <-time.After(time.Second):
		t.Fatal("second reload did not publish status")
	}
	close(release)
	select {
	case extra := <-statusCh:
		t.Fatalf("stale generation published status: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}
	if got := applied.Load(); got != 1 {
		t.Fatalf("OnApplied calls = %d, want 1", got)
	}
}

func TestRuntimeReloadPersistsPrunedChunk(t *testing.T) {
	dir := t.TempDir()
	statusCh := make(chan []ListStatus, 1)
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{`[{"good":1},{"bad":2}]`}}}, nil
	}
	r := NewRuntime(RuntimeOptions{
		Compiler: &fakeCompiler{reject: `"bad"`},
		Sources:  []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:      dir,
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	r.Reload(true, nil, ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }})
	select {
	case <-statusCh:
	case <-time.After(time.Second):
		t.Fatal("reload did not publish status")
	}
	data, err := os.ReadFile(filepath.Join(dir, "easylist-0.json"))
	if err != nil {
		t.Fatalf("pruned chunk not saved: %v", err)
	}
	if !strings.Contains(string(data), `"good"`) || strings.Contains(string(data), `"bad"`) {
		t.Fatalf("saved chunk = %s, want good rule only", data)
	}
}

func TestRuntimeStaleGenerationDoesNotSaveChunk(t *testing.T) {
	dir := t.TempDir()
	compiler := &blockingCompiler{entered: make(chan struct{}), release: make(chan struct{})}
	var calls atomic.Int32
	statusCh := make(chan []ListStatus, 2)
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		if calls.Add(1) == 1 {
			return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{`[{"good":1},{"bad":2}]`}}}, nil
		}
		return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{`[{"good":9}]`}}}, nil
	}
	r := NewRuntime(RuntimeOptions{
		Compiler: compiler,
		Sources:  []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:      dir,
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	cb := ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }}
	r.Reload(true, nil, cb)
	<-compiler.entered
	r.Reload(true, nil, cb)
	select {
	case <-statusCh:
	case <-time.After(time.Second):
		t.Fatal("second reload did not publish status")
	}
	close(compiler.release)
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "easylist-0.json")); !os.IsNotExist(err) {
		t.Fatalf("stale generation wrote chunk: %v", err)
	}
}

func TestRuntimeReloadNotNeeded(t *testing.T) {
	var statuses []ListStatus
	applied := 0
	r := NewRuntime(RuntimeOptions{Run: func(fn func()) { fn() }})
	r.Reload(false, nil, ReloadCallbacks{
		OnStatus:  func(s []ListStatus) { statuses = s },
		OnApplied: func() { applied++ },
	})
	if statuses != nil || applied != 1 {
		t.Fatalf("not-needed: statuses=%v applied=%d", statuses, applied)
	}
	select {
	case <-r.ReadyChan():
	default:
		t.Fatal("ready channel not closed")
	}
	if rules := r.Rules(); rules != nil {
		t.Fatalf("rules = %v, want nil", rules)
	}
}

func TestRuntimeReloadNoLists(t *testing.T) {
	statusCh := make(chan []ListStatus, 1)
	var applied atomic.Int32
	r := NewRuntime(RuntimeOptions{
		Sources: []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:     t.TempDir(),
		Run:     func(fn func()) { fn() },
	})
	r.Reload(true, []string{"easylist"}, ReloadCallbacks{
		OnStatus:  func(s []ListStatus) { statusCh <- s },
		OnApplied: func() { applied.Add(1) },
	})
	select {
	case statuses := <-statusCh:
		if statuses != nil {
			t.Fatalf("statuses = %+v, want nil", statuses)
		}
	case <-time.After(time.Second):
		t.Fatal("no_lists did not publish status")
	}
	if applied.Load() != 1 {
		t.Fatalf("OnApplied = %d, want 1", applied.Load())
	}
}

func TestRuntimeReloadPublishesPartialOnDeadline(t *testing.T) {
	statusCh := make(chan []ListStatus, 1)
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		<-ctx.Done()
		return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{"[]"}}}, ctx.Err()
	}
	r := NewRuntime(RuntimeOptions{
		Compiler: &fakeCompiler{},
		Sources:  []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:      t.TempDir(),
		Timeout:  20 * time.Millisecond,
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	r.Reload(true, nil, ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }})
	select {
	case statuses := <-statusCh:
		if len(statuses) != 1 || !statuses[0].Ready {
			t.Fatalf("statuses = %+v, want partial easylist ready", statuses)
		}
	case <-time.After(time.Second):
		t.Fatal("deadline did not publish partial status")
	}
}

func TestRuntimeCloseCancelsInFlightAndIsIdempotent(t *testing.T) {
	started := make(chan struct{})
	statusCh := make(chan []ListStatus, 1)
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	r := NewRuntime(RuntimeOptions{
		Sources: []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:     t.TempDir(),
		Prepare: prepare,
		Run:     func(fn func()) { fn() },
	})
	r.Reload(true, nil, ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }})
	<-started
	ready := r.ReadyChan()
	r.Close()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("Close did not close the ready channel")
	}
	r.Close()
	if r.Pending() {
		t.Fatal("Pending should be false after Close")
	}
	select {
	case statuses := <-statusCh:
		t.Fatalf("cancelled run published status: %+v", statuses)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRuntimeParallelChunksCompileAll(t *testing.T) {
	dir := t.TempDir()
	statusCh := make(chan []ListStatus, 1)
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{
			`[{"ok":1}]`,
			`[{"ok":2}]`,
			`[{"ok":3}]`,
		}}}, nil
	}
	compiler := &fakeCompiler{}
	r := NewRuntime(RuntimeOptions{
		Compiler: compiler,
		Sources:  []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:      dir,
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	r.Reload(true, nil, ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }})
	select {
	case <-statusCh:
	case <-time.After(time.Second):
		t.Fatal("parallel chunk compile did not publish status")
	}
	compiler.mu.Lock()
	calls := compiler.calls
	compiler.mu.Unlock()
	if calls != 3 {
		t.Fatalf("compiler calls = %d, want 3", calls)
	}
}

func TestRuntimeParallelChunksPruneBadChunk(t *testing.T) {
	dir := t.TempDir()
	statusCh := make(chan []ListStatus, 1)
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{
			`[{"ok":1}]`,
			`[{"bad":2},{"good":3}]`,
			`[{"ok":4}]`,
		}}}, nil
	}
	compiler := &fakeCompiler{reject: `"bad"`}
	r := NewRuntime(RuntimeOptions{
		Compiler: compiler,
		Sources:  []Source{{ID: "easylist", Name: "EasyList"}},
		Dir:      dir,
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	r.Reload(true, nil, ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }})
	select {
	case <-statusCh:
	case <-time.After(time.Second):
		t.Fatal("parallel prune did not publish status")
	}
	data, err := os.ReadFile(filepath.Join(dir, "easylist-1.json"))
	if err != nil {
		t.Fatalf("pruned chunk not saved: %v", err)
	}
	if !strings.Contains(string(data), `"good"`) || strings.Contains(string(data), `"bad"`) {
		t.Fatalf("saved chunk = %s, want good rule only", data)
	}
}
