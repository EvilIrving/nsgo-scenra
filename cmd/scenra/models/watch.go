package models

import (
	"os"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// watchEvery is how often a model drawn looks whether the files it is built from changed.
const watchEvery = 400 * time.Millisecond

// stamp tells a file's versions apart, zero for one not there, whose making may be what a source waits for.
type stamp struct {
	size int64
	mod  time.Time
}

func stampOf(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{info.Size(), info.ModTime()}
}

// watch follows the files a model is built from on the local disk, which each build tells, and has changed run on the UI's goroutine as one of them changes.
type watch struct {
	mu      sync.Mutex
	seen    map[string]stamp
	started time.Time
}

func newWatch(cx *core.Scope, m scenraview.Model, changed func()) *watch {
	w := &watch{seen: map[string]stamp{}, started: time.Now()}
	if m.Files != nil {
		return w
	}
	w.seen[m.File] = stampOf(m.File)
	done := cx.Context().Done()
	go func() {
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			if w.look() {
				cx.Post(func() {
					if !cx.Disposed() {
						changed()
					}
				})
			}
		}
	}()
	return w
}

// look says whether a file followed changed since it was last looked at.
func (w *watch) look() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	changed := false
	for path, was := range w.seen {
		if now := stampOf(path); now != was {
			w.seen[path], changed = now, true
		}
	}
	if changed {
		w.started = time.Now()
	}
	return changed
}

// built follows files, those the build that ended read or looked for, too. One it names first that was written since the build started may have been read before that, so it counts as changed.
func (w *watch) built(files []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, path := range files {
		if _, ok := w.seen[path]; ok {
			continue
		}
		now := stampOf(path)
		if now.mod.After(w.started) {
			now = stamp{size: -1}
		}
		w.seen[path] = now
	}
}
