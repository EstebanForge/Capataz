package main

import "testing"

func TestMarkTimedOutOnlyCurrentChannel(t *testing.T) {
	c := newAdblockController()
	oldReady := c.ReadyChan()
	newReady := make(chan struct{})
	c.mu.Lock()
	c.ready = newReady
	c.mu.Unlock()

	c.MarkTimedOut(oldReady)
	if c.timedOut.Load() {
		t.Fatal("stale ready channel marked the current run timed out")
	}
	c.MarkTimedOut(newReady)
	if !c.timedOut.Load() {
		t.Fatal("current ready channel did not mark timeout")
	}
}

func TestCompileChunkEmptyArrayIsNotPruned(t *testing.T) {
	rules, kept, pruned := compileChunk("empty", "[]")
	if pruned || len(rules) != 0 || len(kept) != 0 {
		t.Fatalf("compileChunk([]) = (%d rules, %d kept, pruned=%v), want empty and not pruned", len(rules), len(kept), pruned)
	}
}
