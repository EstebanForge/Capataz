package adblock

import (
	"context"
	"errors"
	"strings"
	"sync"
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

func TestMarkTimedOutOnlyCurrentChannel(t *testing.T) {
	r := NewRuntime(RuntimeOptions{Run: func(fn func()) { fn() }})
	oldReady := r.ReadyChan()
	newReady := make(chan struct{})
	r.mu.Lock()
	r.ready = newReady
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
	var calls int
	var mu sync.Mutex
	prepare := func(ctx context.Context, dir string, sources []Source) ([]CompiledList, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return []CompiledList{{ID: "easylist", Name: "EasyList", Rules: []string{"[]"}}}, nil
	}
	statusCh := make(chan []ListStatus, 2)
	r := NewRuntime(RuntimeOptions{
		Compiler: &fakeCompiler{},
		Sources:  []Source{{ID: "easylist", Name: "EasyList"}},
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	cb := ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }}
	r.Reload(true, nil, false, cb)
	<-started
	r.Reload(true, nil, false, cb)
	close(release)
	select {
	case statuses := <-statusCh:
		if len(statuses) != 1 || !statuses[0].Ready {
			t.Fatalf("statuses = %+v, want ready easylist", statuses)
		}
	case <-time.After(time.Second):
		t.Fatal("second reload did not publish status")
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
		Timeout:  20 * time.Millisecond,
		Prepare:  prepare,
		Run:      func(fn func()) { fn() },
	})
	r.Reload(true, nil, false, ReloadCallbacks{OnStatus: func(s []ListStatus) { statusCh <- s }})
	select {
	case statuses := <-statusCh:
		if len(statuses) != 1 || !statuses[0].Ready {
			t.Fatalf("statuses = %+v, want partial easylist ready", statuses)
		}
	case <-time.After(time.Second):
		t.Fatal("deadline did not publish partial status")
	}
}
