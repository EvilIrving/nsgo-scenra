package scenraview

import (
	"crypto/sha256"
	"maps"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// fontRegistry registers a project's font files with NSGo once per
// content hash, so rescans and re-renders do not register the same
// bytes again.
type fontRegistry struct {
	mu       sync.Mutex
	seen     map[[32]byte]struct{}
	register func(*core.Scope, []byte) error
}

// projectFonts tracks the font files registered for projects across the
// editor, Still and Cover.
var projectFonts fontRegistry

// registerFonts registers any newly discovered font files in pics with
// cx, deduplicating by content hash.
func registerFonts(cx *core.Scope, pics assets) {
	projectFonts.registerAll(cx, pics)
}

func (r *fontRegistry) registerAll(cx *core.Scope, pics assets) {
	if len(pics) == 0 {
		return
	}
	fn := r.register
	if fn == nil {
		if cx == nil {
			return
		}
		fn = func(cx *core.Scope, data []byte) error {
			_, err := cx.RegisterFont(data)
			return err
		}
	}
	for _, p := range slices.Sorted(maps.Keys(pics)) {
		if !flowfile.IsFont(p) {
			continue
		}
		a := pics[p]
		if len(a.data) == 0 {
			continue
		}
		sum := a.hash
		if sum == ([32]byte{}) {
			sum = sha256.Sum256(a.data)
		}
		r.mu.Lock()
		_, ok := r.seen[sum]
		if !ok {
			if r.seen == nil {
				r.seen = map[[32]byte]struct{}{}
			}
			r.seen[sum] = struct{}{}
		}
		r.mu.Unlock()
		if ok {
			continue
		}
		_ = fn(cx, a.data)
	}
}
