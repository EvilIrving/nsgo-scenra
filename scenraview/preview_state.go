package scenraview

import (
	"math"
	"sort"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

type previewNavEntry struct {
	path       string
	transition string
}

// PreviewState stores live interactive control values, overlay visibility, and
// navigation history for design previews. All getters track rev when created
// with a non-nil scope so core.Func views re-render on updates.
type PreviewState struct {
	rev      *core.Signal[int]
	mu       sync.RWMutex
	bools    map[string]bool
	strings  map[string]string
	floats   map[string]float64
	overlays map[string]bool
	history  []previewNavEntry
}

// NewPreviewState returns an initialized PreviewState bound to cx. Passing a
// nil cx creates a headless state instance suitable for non-UI unit tests.
func NewPreviewState(cx *core.Scope) *PreviewState {
	var rev *core.Signal[int]
	if cx != nil {
		rev = core.NewSignal(cx, 0)
	}
	return &PreviewState{
		rev:      rev,
		bools:    map[string]bool{},
		strings:  map[string]string{},
		floats:   map[string]float64{},
		overlays: map[string]bool{},
	}
}

func (s *PreviewState) ensureMaps() {
	if s.bools == nil {
		s.bools = map[string]bool{}
	}
	if s.strings == nil {
		s.strings = map[string]string{}
	}
	if s.floats == nil {
		s.floats = map[string]float64{}
	}
	if s.overlays == nil {
		s.overlays = map[string]bool{}
	}
}

func (s *PreviewState) track() {
	if s != nil && s.rev != nil {
		s.rev.Get()
	}
}

func (s *PreviewState) bump() {
	if s != nil && s.rev != nil {
		s.rev.Set(s.rev.GetUntracked() + 1)
	}
}

// Revision returns the reactive mutation counter, subscribing the caller.
func (s *PreviewState) Revision() int {
	if s == nil || s.rev == nil {
		return 0
	}
	return s.rev.Get()
}

// Bool returns the stored boolean for id, or fallback when unset.
func (s *PreviewState) Bool(id string, fallback bool) bool {
	if s == nil {
		return fallback
	}
	s.track()
	s.mu.RLock()
	v, ok := s.bools[id]
	s.mu.RUnlock()
	if !ok {
		return fallback
	}
	return v
}

// SetBool updates the boolean value for id and notifies subscribers on change.
func (s *PreviewState) SetBool(id string, v bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.ensureMaps()
	prev, ok := s.bools[id]
	if ok && prev == v {
		s.mu.Unlock()
		return
	}
	s.bools[id] = v
	s.mu.Unlock()
	s.bump()
}

// String returns the stored string for id, or fallback when unset.
func (s *PreviewState) String(id string, fallback string) string {
	if s == nil {
		return fallback
	}
	s.track()
	s.mu.RLock()
	v, ok := s.strings[id]
	s.mu.RUnlock()
	if !ok {
		return fallback
	}
	return v
}

// SetString updates the string value for id and notifies subscribers on change.
func (s *PreviewState) SetString(id string, v string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.ensureMaps()
	prev, ok := s.strings[id]
	if ok && prev == v {
		s.mu.Unlock()
		return
	}
	s.strings[id] = v
	s.mu.Unlock()
	s.bump()
}

// Float returns the stored float64 for id, or fallback when unset.
func (s *PreviewState) Float(id string, fallback float64) float64 {
	if s == nil {
		return fallback
	}
	s.track()
	s.mu.RLock()
	v, ok := s.floats[id]
	s.mu.RUnlock()
	if !ok {
		return fallback
	}
	return v
}

// SetFloat updates the float64 value for id and notifies subscribers on change.
func (s *PreviewState) SetFloat(id string, v float64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.ensureMaps()
	prev, ok := s.floats[id]
	if ok && (prev == v || (math.IsNaN(prev) && math.IsNaN(v))) {
		s.mu.Unlock()
		return
	}
	s.floats[id] = v
	s.mu.Unlock()
	s.bump()
}

// OverlayOpen returns whether overlay id is open, or fallback when unset.
func (s *PreviewState) OverlayOpen(id string, fallback bool) bool {
	if s == nil {
		return fallback
	}
	s.track()
	s.mu.RLock()
	v, ok := s.overlays[id]
	s.mu.RUnlock()
	if !ok {
		return fallback
	}
	return v
}

// SetOverlayOpen sets overlay id's open state and notifies subscribers on change.
func (s *PreviewState) SetOverlayOpen(id string, open bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.ensureMaps()
	prev, ok := s.overlays[id]
	if ok && prev == open {
		s.mu.Unlock()
		return
	}
	s.overlays[id] = open
	s.mu.Unlock()
	s.bump()
}

// ToggleOverlay flips overlay id's open state, treating unset overlays as closed.
func (s *PreviewState) ToggleOverlay(id string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.ensureMaps()
	s.overlays[id] = !s.overlays[id]
	s.mu.Unlock()
	s.bump()
}

// CloseAllOverlays marks every currently open overlay as closed.
func (s *PreviewState) CloseAllOverlays() {
	if s == nil {
		return
	}
	s.mu.Lock()
	changed := false
	for id, open := range s.overlays {
		if open {
			s.overlays[id] = false
			changed = true
		}
	}
	s.mu.Unlock()
	if changed {
		s.bump()
	}
}

// Reset clears all control values, overlays, and navigation history.
func (s *PreviewState) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	changed := len(s.bools) > 0 || len(s.strings) > 0 || len(s.floats) > 0 || len(s.overlays) > 0 || len(s.history) > 0
	clear(s.bools)
	clear(s.strings)
	clear(s.floats)
	clear(s.overlays)
	s.history = nil
	s.mu.Unlock()
	if changed {
		s.bump()
	}
}

// Push appends a navigation entry for a tap transition.
func (s *PreviewState) Push(path, transition string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.history = append(s.history, previewNavEntry{path: path, transition: transition})
	s.mu.Unlock()
	s.bump()
}

// Pop removes and returns the most recently pushed navigation path.
func (s *PreviewState) Pop() (path string, ok bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	n := len(s.history)
	if n == 0 {
		s.mu.Unlock()
		return "", false
	}
	top := s.history[n-1]
	s.history = s.history[:n-1]
	s.mu.Unlock()
	s.bump()
	return top.path, true
}

// CanGoBack reports whether the navigation history stack is non-empty.
func (s *PreviewState) CanGoBack() bool {
	if s == nil {
		return false
	}
	s.track()
	s.mu.RLock()
	ok := len(s.history) > 0
	s.mu.RUnlock()
	return ok
}

// CurrentTransition returns the transition name of the top navigation entry, or
// "" when history is empty.
func (s *PreviewState) CurrentTransition() string {
	if s == nil {
		return ""
	}
	s.track()
	s.mu.RLock()
	var tr string
	if n := len(s.history); n > 0 {
		tr = s.history[n-1].transition
	}
	s.mu.RUnlock()
	return tr
}

// SpringFromMotion resolves spring name from m into a core.SpringConfig,
// falling back to GestureGuide defaults when m or name is missing.
func SpringFromMotion(m *flowfile.Motion, name string) core.SpringConfig {
	defaults := flowfile.DefaultMotionPresets()
	var spec flowfile.SpringSpec
	found := false
	if m != nil && len(m.Springs) > 0 {
		if name != "" {
			spec, found = m.Springs[name]
		}
		if !found {
			spec, found = m.Springs["snap"]
		}
	}
	if !found {
		if name != "" {
			spec, found = defaults.Springs[name]
		}
		if !found {
			spec = defaults.Springs["snap"]
		}
	}
	k, d, mass, _ := spec.Resolved()
	if k <= 0 {
		k = 200
	}
	if mass <= 0 {
		mass = 1
	}
	if d <= 0 {
		d = 2 * math.Sqrt(k*mass)
	}
	return core.SpringConfig{
		Stiffness: k,
		Damping:   d,
		Mass:      mass,
	}
}

// DecayFromMotion resolves decay name from m into a core.DecayConfig, falling
// back to GestureGuide defaults when m or name is missing.
func DecayFromMotion(m *flowfile.Motion, name string) core.DecayConfig {
	defaults := flowfile.DefaultMotionPresets()
	var spec flowfile.DecaySpec
	found := false
	if m != nil && len(m.Decays) > 0 {
		if name != "" {
			spec, found = m.Decays[name]
		}
		if !found {
			spec, found = m.Decays["default"]
		}
	}
	if !found {
		spec = defaults.Decays["default"]
	}
	cfg := core.DecayConfig{
		Deceleration: spec.Resolved(),
		Clamp:        spec.Clamp,
		Bounce:       spec.Bounce,
	}
	if spec.Min != nil {
		cfg.Min = *spec.Min
	}
	if spec.Max != nil {
		cfg.Max = *spec.Max
	}
	return cfg
}

// ApplyRubberBand applies the project's rubber-band overscroll curve past
// [-limit, +limit]. Inside bounds it returns offset unchanged.
func ApplyRubberBand(offset, limit float64, m *flowfile.Motion) float64 {
	if math.IsNaN(offset) || math.IsInf(offset, 0) {
		return 0
	}
	if limit < 0 || math.IsNaN(limit) || math.IsInf(limit, 0) {
		limit = math.Abs(limit)
		if math.IsNaN(limit) || math.IsInf(limit, 0) {
			limit = 0
		}
	}
	spec := resolveRubberBandSpec(m)
	return motionLabRubberBand(offset, limit, spec)
}

func resolveRubberBandSpec(m *flowfile.Motion) flowfile.RubberBandSpec {
	if m != nil && len(m.RubberBands) > 0 {
		if spec, ok := m.RubberBands["default"]; ok {
			return spec
		}
		keys := make([]string, 0, len(m.RubberBands))
		for k := range m.RubberBands {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return m.RubberBands[keys[0]]
	}
	return flowfile.DefaultMotionPresets().RubberBands["default"]
}

// ShouldDismissSwipe reports whether a drag distance or aligned release velocity
// clears the dismiss thresholds.
func ShouldDismissSwipe(delta, velocity, threshold, velThreshold float64) bool {
	if threshold > 0 && math.Abs(delta) >= threshold {
		return true
	}
	if velThreshold > 0 && math.Abs(velocity) >= velThreshold {
		return delta == 0 || (delta > 0) == (velocity > 0)
	}
	return false
}
