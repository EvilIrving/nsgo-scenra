package scenraview

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestEditHistoryUndoRedoAndClearRedo(t *testing.T) {
	h := NewEditHistory(10)
	if h.CanUndo() || h.CanRedo() || h.UndoLabel() != "" || h.RedoLabel() != "" {
		t.Fatal("fresh history should be empty")
	}

	// No-op snapshot is ignored.
	h.Record(EditSnapshot{Label: "noop", Path: "a.scenra", Before: "x", After: "x"})
	if h.CanUndo() {
		t.Fatal("no-op snapshot pushed onto undo stack")
	}

	h.Record(EditSnapshot{Label: "Edit A", Path: "a.scenra", Before: "v0", After: "v1"})
	h.Record(EditSnapshot{Label: "Edit B", Path: "a.scenra", Before: "v1", After: "v2"})
	if h.UndoLabel() != "Edit B" {
		t.Fatalf("UndoLabel = %q, want Edit B", h.UndoLabel())
	}

	snap, ok := h.Undo()
	if !ok || snap.Before != "v1" || snap.After != "v2" {
		t.Fatalf("Undo = (%+v, %v)", snap, ok)
	}
	if !h.CanRedo() || h.RedoLabel() != "Edit B" {
		t.Fatalf("RedoLabel = %q, CanRedo = %v", h.RedoLabel(), h.CanRedo())
	}

	// New edit clears redo stack.
	h.Record(EditSnapshot{Label: "Edit C", Path: "a.scenra", Before: "v1", After: "v3"})
	if h.CanRedo() || h.RedoLabel() != "" {
		t.Fatal("new edit did not clear redo stack")
	}

	// Undo/redo round-trip.
	if snap, ok = h.Undo(); !ok || snap.Label != "Edit C" {
		t.Fatalf("Undo C = (%+v, %v)", snap, ok)
	}
	if snap, ok = h.Redo(); !ok || snap.Label != "Edit C" || snap.After != "v3" {
		t.Fatalf("Redo C = (%+v, %v)", snap, ok)
	}
}

func TestEditHistoryCoalesceAndWindow(t *testing.T) {
	h := NewEditHistory(20)
	h.BeginCoalesce("drag:card-1")
	h.Record(EditSnapshot{Label: "Move", Path: "home.scenra", Before: "x=0", After: "x=10"})
	h.Record(EditSnapshot{Label: "Move", Path: "home.scenra", Before: "x=10", After: "x=20"})
	h.Record(EditSnapshot{Label: "Move", Path: "home.scenra", Before: "x=20", After: "x=35"})
	h.EndCoalesce()

	// Next drag with the same key must start a distinct undo entry.
	h.BeginCoalesce("drag:card-1")
	h.Record(EditSnapshot{Label: "Move", Path: "home.scenra", Before: "x=35", After: "x=50"})
	h.EndCoalesce()

	s2, ok := h.Undo()
	if !ok || s2.Before != "x=35" || s2.After != "x=50" {
		t.Fatalf("second drag = (%+v, %v)", s2, ok)
	}
	s1, ok := h.Undo()
	if !ok || s1.Before != "x=0" || s1.After != "x=35" {
		t.Fatalf("first coalesced drag = (%+v, %v)", s1, ok)
	}
	if h.CanUndo() {
		t.Fatal("expected empty undo stack after undoing both drags")
	}

	// Coalescing back to Before removes the phantom undo entry.
	h.BeginCoalesce("drag:revert")
	h.Record(EditSnapshot{Label: "Move", Path: "home.scenra", Before: "x=0", After: "x=15"})
	h.Record(EditSnapshot{Label: "Move", Path: "home.scenra", Before: "x=15", After: "x=0"})
	h.EndCoalesce()
	if h.CanUndo() {
		t.Fatal("coalesced round-trip back to origin should drop entry")
	}

	// Time-window coalescing for repeated nudges.
	now := time.Unix(1000, 0)
	h.now = func() time.Time { return now }
	h.SetCoalesceWindow(500 * time.Millisecond)
	h.Record(EditSnapshot{Label: "Nudge", Path: "home.scenra", Before: "0", After: "1"})
	now = now.Add(200 * time.Millisecond)
	h.Record(EditSnapshot{Label: "Nudge", Path: "home.scenra", Before: "1", After: "2"})
	now = now.Add(600 * time.Millisecond)
	h.Record(EditSnapshot{Label: "Nudge", Path: "home.scenra", Before: "2", After: "3"})

	last, ok := h.Undo()
	if !ok || last.Before != "2" || last.After != "3" {
		t.Fatalf("after window = (%+v, %v)", last, ok)
	}
	prev, ok := h.Undo()
	if !ok || prev.Before != "0" || prev.After != "2" {
		t.Fatalf("within window = (%+v, %v)", prev, ok)
	}
}

func TestEditHistoryBoundedDepthClearAndPath(t *testing.T) {
	h := NewEditHistory(3)
	for i := range 6 {
		h.Record(EditSnapshot{
			Label:  fmt.Sprintf("e%d", i),
			Path:   fmt.Sprintf("f%d.scenra", i%2),
			Before: fmt.Sprintf("b%d", i),
			After:  fmt.Sprintf("a%d", i),
		})
	}
	var got []string
	for {
		s, ok := h.Undo()
		if !ok {
			break
		}
		got = append(got, s.Label)
	}
	if len(got) != 3 || got[0] != "e5" || got[1] != "e4" || got[2] != "e3" {
		t.Fatalf("eviction order = %v, want [e5 e4 e3]", got)
	}

	h.ClearPath("f1.scenra")
	// Redos held e3 (f1), e4 (f0), e5 (f1); only e4 should remain.
	r, ok := h.Redo()
	if !ok || r.Label != "e4" {
		t.Fatalf("after ClearPath redo = (%+v, %v), want e4", r, ok)
	}
	if h.CanRedo() {
		t.Fatal("expected no remaining f1 redo entries")
	}

	h.Clear()
	if h.CanUndo() || h.CanRedo() {
		t.Fatal("Clear left entries behind")
	}
}

func TestEditHistoryConcurrent(t *testing.T) {
	h := NewEditHistory(50)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 100 {
				h.Record(EditSnapshot{
					Label:  "concurrent",
					Path:   fmt.Sprintf("p%d.scenra", id),
					Before: fmt.Sprintf("%d", i),
					After:  fmt.Sprintf("%d", i+1),
				})
				if i%3 == 0 {
					_, _ = h.Undo()
				}
				if i%5 == 0 {
					_, _ = h.Redo()
				}
				_ = h.CanUndo()
				_ = h.CanRedo()
				_ = h.UndoLabel()
				_ = h.RedoLabel()
			}
		}(g)
	}
	wg.Wait()
}
