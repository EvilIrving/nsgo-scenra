package scenraview

import (
	"crypto/sha256"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// FontLoadError records a font file that failed to register with NSGo.
type FontLoadError struct {
	Path string
	Err  string
}

// fontRegistry registers a project's font files with NSGo once per
// content hash, so rescans and re-renders do not register the same
// bytes again.
type fontRegistry struct {
	mu       sync.Mutex
	seen     map[[32]byte]struct{}
	failed   map[[32]byte]string
	errs     map[string]FontLoadError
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

// fontLoadErrors returns a sorted snapshot of font registration failures
// recorded across scanned projects.
func fontLoadErrors() []FontLoadError {
	return projectFonts.loadErrors()
}

func (r *fontRegistry) loadErrors() []FontLoadError {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.errs) == 0 {
		return nil
	}
	out := make([]FontLoadError, 0, len(r.errs))
	for _, p := range slices.Sorted(maps.Keys(r.errs)) {
		out = append(out, r.errs[p])
	}
	return out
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
		if ok {
			if msg, wasFailed := r.failed[sum]; wasFailed {
				if r.errs == nil {
					r.errs = map[string]FontLoadError{}
				}
				r.errs[p] = FontLoadError{Path: p, Err: msg}
			} else if r.errs != nil {
				delete(r.errs, p)
			}
		} else {
			if r.seen == nil {
				r.seen = map[[32]byte]struct{}{}
			}
			r.seen[sum] = struct{}{}
		}
		r.mu.Unlock()
		if ok {
			continue
		}
		err := fn(cx, a.data)
		r.mu.Lock()
		if err == nil || isDuplicateFontErr(err) {
			delete(r.failed, sum)
			delete(r.errs, p)
			r.mu.Unlock()
			continue
		}
		msg := err.Error()
		if r.failed == nil {
			r.failed = map[[32]byte]string{}
		}
		if r.errs == nil {
			r.errs = map[string]FontLoadError{}
		}
		r.failed[sum] = msg
		r.errs[p] = FontLoadError{Path: p, Err: msg}
		r.mu.Unlock()
		log.Printf("scenraview: register font %s: %v", p, err)
	}
}

func isDuplicateFontErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "already registered") ||
		strings.Contains(msg, "already exists") ||
		strings.Contains(msg, "duplicate font")
}
