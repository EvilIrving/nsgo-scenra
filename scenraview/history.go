package scenraview

import (
	"slices"
	"sync"
	"time"
)

const defaultEditHistoryDepth = 200

// EditSnapshot represents one reversible document edit.
type EditSnapshot struct {
	Label  string
	Path   string
	Before string
	After  string
}

type historyEntry struct {
	snap        EditSnapshot
	coalesceKey string
	at          time.Time
}

// EditHistory is a concurrency-safe, bounded undo/redo stack supporting
// explicit transaction coalescing (BeginCoalesce/EndCoalesce) and optional
// time-window coalescing for rapid repeated edits such as drags, sliders, and
// keyboard nudges.
type EditHistory struct {
	mu             sync.Mutex
	maxDepth       int
	coalesceWindow time.Duration
	coalesceKey    string
	undos          []historyEntry
	redos          []historyEntry
	now            func() time.Time
}

// NewEditHistory returns an EditHistory capped at maxDepth undo entries.
// Non-positive maxDepth falls back to defaultEditHistoryDepth (200).
func NewEditHistory(maxDepth int) *EditHistory {
	if maxDepth <= 0 {
		maxDepth = defaultEditHistoryDepth
	}
	return &EditHistory{
		maxDepth: maxDepth,
		now:      time.Now,
	}
}

// SetCoalesceWindow configures an optional time window within which consecutive
// non-transactional edits with the same Path and Label merge into one undo
// entry. Zero disables time-window coalescing.
func (h *EditHistory) SetCoalesceWindow(d time.Duration) {
	if d < 0 {
		d = 0
	}
	h.mu.Lock()
	h.coalesceWindow = d
	h.mu.Unlock()
}

// BeginCoalesce starts coalescing subsequent Record calls for the same Path
// into a single undo entry until EndCoalesce is called.
func (h *EditHistory) BeginCoalesce(key string) {
	h.mu.Lock()
	h.coalesceKey = key
	h.mu.Unlock()
}

// EndCoalesce closes the active coalesce transaction so later edits (even with
// the same key) start a fresh undo entry.
func (h *EditHistory) EndCoalesce() {
	h.mu.Lock()
	if h.coalesceKey != "" && len(h.undos) > 0 && h.undos[len(h.undos)-1].coalesceKey == h.coalesceKey {
		h.undos[len(h.undos)-1].coalesceKey = ""
	}
	h.coalesceKey = ""
	h.mu.Unlock()
}

// Record pushes snap onto the undo stack, clearing the redo stack. No-op
// snapshots (Before == After) are ignored. When coalescing merges an edit back
// to its starting Before content, the resulting no-op entry is removed.
func (h *EditHistory) Record(snap EditSnapshot) {
	if snap.Before == snap.After {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.maxDepth <= 0 {
		h.maxDepth = defaultEditHistoryDepth
	}
	clock := h.now
	if clock == nil {
		clock = time.Now
	}
	now := clock()

	if n := len(h.undos); n > 0 {
		top := &h.undos[n-1]
		mergeByKey := h.coalesceKey != "" && top.coalesceKey == h.coalesceKey && top.snap.Path == snap.Path
		mergeByWindow := h.coalesceKey == "" && h.coalesceWindow > 0 &&
			top.coalesceKey == "" && top.snap.Path == snap.Path && top.snap.Label == snap.Label &&
			now.Sub(top.at) <= h.coalesceWindow
		if mergeByKey || mergeByWindow {
			top.snap.After = snap.After
			if snap.Label != "" {
				top.snap.Label = snap.Label
			}
			top.at = now
			if top.snap.Before == top.snap.After {
				h.undos[n-1] = historyEntry{}
				h.undos = h.undos[:n-1]
			}
			clear(h.redos)
			h.redos = h.redos[:0]
			return
		}
	}

	h.undos = append(h.undos, historyEntry{
		snap:        snap,
		coalesceKey: h.coalesceKey,
		at:          now,
	})
	if over := len(h.undos) - h.maxDepth; over > 0 {
		copy(h.undos, h.undos[over:])
		clear(h.undos[len(h.undos)-over:])
		h.undos = h.undos[:h.maxDepth]
	}
	clear(h.redos)
	h.redos = h.redos[:0]
}

// Undo pops the most recent undo snapshot, moves it to the redo stack, and
// returns it. Any active coalesce target is sealed.
func (h *EditHistory) Undo() (EditSnapshot, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.undos)
	if n == 0 {
		return EditSnapshot{}, false
	}
	entry := h.undos[n-1]
	h.undos[n-1] = historyEntry{}
	h.undos = h.undos[:n-1]
	entry.coalesceKey = ""
	h.coalesceKey = ""
	h.redos = append(h.redos, entry)
	return entry.snap, true
}

// Redo pops the most recent redo snapshot, moves it back to the undo stack,
// and returns it. Any active coalesce target is sealed.
func (h *EditHistory) Redo() (EditSnapshot, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.redos)
	if n == 0 {
		return EditSnapshot{}, false
	}
	entry := h.redos[n-1]
	h.redos[n-1] = historyEntry{}
	h.redos = h.redos[:n-1]
	entry.coalesceKey = ""
	h.coalesceKey = ""
	h.undos = append(h.undos, entry)
	if over := len(h.undos) - h.maxDepth; h.maxDepth > 0 && over > 0 {
		copy(h.undos, h.undos[over:])
		clear(h.undos[len(h.undos)-over:])
		h.undos = h.undos[:h.maxDepth]
	}
	return entry.snap, true
}

// CanUndo reports whether at least one undo snapshot is available.
func (h *EditHistory) CanUndo() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.undos) > 0
}

// CanRedo reports whether at least one redo snapshot is available.
func (h *EditHistory) CanRedo() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.redos) > 0
}

// UndoLabel returns the label of the next undo entry, or "" when empty.
func (h *EditHistory) UndoLabel() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.undos) == 0 {
		return ""
	}
	return h.undos[len(h.undos)-1].snap.Label
}

// RedoLabel returns the label of the next redo entry, or "" when empty.
func (h *EditHistory) RedoLabel() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.redos) == 0 {
		return ""
	}
	return h.redos[len(h.redos)-1].snap.Label
}

// Clear removes all undo and redo entries and resets coalescing state.
func (h *EditHistory) Clear() {
	h.mu.Lock()
	clear(h.undos)
	clear(h.redos)
	h.undos = nil
	h.redos = nil
	h.coalesceKey = ""
	h.mu.Unlock()
}

// ClearPath removes all undo and redo entries matching path.
func (h *EditHistory) ClearPath(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.undos = slices.DeleteFunc(h.undos, func(e historyEntry) bool { return e.snap.Path == path })
	h.redos = slices.DeleteFunc(h.redos, func(e historyEntry) bool { return e.snap.Path == path })
	if h.coalesceKey != "" && (len(h.undos) == 0 || h.undos[len(h.undos)-1].coalesceKey != h.coalesceKey) {
		h.coalesceKey = ""
	}
}
