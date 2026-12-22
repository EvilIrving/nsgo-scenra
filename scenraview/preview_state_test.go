package scenraview

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestPreviewStateControlsOverlaysAndReset(t *testing.T) {
	st := NewPreviewState(nil)

	// Defaults when unset.
	if !st.Bool("toggle", true) || st.Bool("toggle", false) {
		t.Fatal("Bool fallback mismatch")
	}
	if got := st.String("tab", "overview"); got != "overview" {
		t.Fatalf("String fallback = %q, want overview", got)
	}
	if got := st.Float("slider", 0.4); got != 0.4 {
		t.Fatalf("Float fallback = %g, want 0.4", got)
	}
	if st.OverlayOpen("sheet", false) || !st.OverlayOpen("sheet", true) {
		t.Fatal("OverlayOpen fallback mismatch")
	}

	// Mutators override fallbacks.
	st.SetBool("toggle", true)
	st.SetString("tab", "settings")
	st.SetFloat("slider", 0.85)
	st.SetOverlayOpen("sheet", true)
	if !st.Bool("toggle", false) {
		t.Fatal("SetBool did not persist")
	}
	if got := st.String("tab", "other"); got != "settings" {
		t.Fatalf("SetString = %q, want settings", got)
	}
	if got := st.Float("slider", 0); got != 0.85 {
		t.Fatalf("SetFloat = %g, want 0.85", got)
	}
	if !st.OverlayOpen("sheet", false) {
		t.Fatal("SetOverlayOpen did not open overlay")
	}

	st.ToggleOverlay("dialog")
	if !st.OverlayOpen("dialog", false) {
		t.Fatal("ToggleOverlay should open unset overlay")
	}
	st.ToggleOverlay("dialog")
	if st.OverlayOpen("dialog", true) {
		t.Fatal("ToggleOverlay should close open overlay")
	}

	st.SetOverlayOpen("dialog", true)
	st.CloseAllOverlays()
	if st.OverlayOpen("sheet", true) || st.OverlayOpen("dialog", true) {
		t.Fatal("CloseAllOverlays left an overlay open")
	}

	st.Push("home.scenra", "slide")
	st.Reset()
	if st.Bool("toggle", false) || st.String("tab", "default") != "default" || st.Float("slider", 0.1) != 0.1 {
		t.Fatal("Reset did not clear control state")
	}
	if st.CanGoBack() {
		t.Fatal("Reset did not clear navigation history")
	}
}

func TestPreviewStateNavigationStack(t *testing.T) {
	st := NewPreviewState(nil)
	if st.CanGoBack() || st.CurrentTransition() != "" {
		t.Fatal("fresh history should be empty")
	}
	if p, ok := st.Pop(); ok || p != "" {
		t.Fatalf("Pop on empty = (%q, %v)", p, ok)
	}

	st.Push("home.scenra", "push")
	st.Push("detail.scenra", "modal")
	if !st.CanGoBack() {
		t.Fatal("expected CanGoBack after Push")
	}
	if got := st.CurrentTransition(); got != "modal" {
		t.Fatalf("CurrentTransition = %q, want modal", got)
	}

	p, ok := st.Pop()
	if !ok || p != "detail.scenra" {
		t.Fatalf("first Pop = (%q, %v), want (detail.scenra, true)", p, ok)
	}
	if got := st.CurrentTransition(); got != "push" {
		t.Fatalf("CurrentTransition after pop = %q, want push", got)
	}
	p, ok = st.Pop()
	if !ok || p != "home.scenra" {
		t.Fatalf("second Pop = (%q, %v), want (home.scenra, true)", p, ok)
	}
	if st.CanGoBack() || st.CurrentTransition() != "" {
		t.Fatal("stack should be empty after popping all entries")
	}
}

func TestMotionPhysicsHelpers(t *testing.T) {
	m := flowfile.DefaultMotionPresets()
	snap := SpringFromMotion(m, "snap")
	wantDamp := 2 * math.Sqrt(200)
	if snap.Stiffness != 200 || snap.Mass != 1 || math.Abs(snap.Damping-wantDamp) > 1e-6 {
		t.Fatalf("SpringFromMotion(snap) = %+v", snap)
	}
	fallback := SpringFromMotion(nil, "missing")
	if fallback.Stiffness != 200 || fallback.Mass != 1 {
		t.Fatalf("SpringFromMotion(nil, missing) = %+v", fallback)
	}

	minV, maxV := 0.0, 500.0
	m.Decays["sheet"] = flowfile.DecaySpec{Deceleration: 0.992, Clamp: true, Min: &minV, Max: &maxV, Bounce: 0.3}
	decay := DecayFromMotion(m, "sheet")
	if decay.Deceleration != 0.992 || !decay.Clamp || decay.Min != 0 || decay.Max != 500 || decay.Bounce != 0.3 {
		t.Fatalf("DecayFromMotion(sheet) = %+v", decay)
	}
	defaultDecay := DecayFromMotion(nil, "unknown")
	if defaultDecay.Deceleration != 0.998 {
		t.Fatalf("DecayFromMotion default = %+v", defaultDecay)
	}

	// Rubber band is identity within bounds and compresses beyond bounds.
	if got := ApplyRubberBand(50, 100, m); got != 50 {
		t.Fatalf("ApplyRubberBand inside = %g, want 50", got)
	}
	pos := ApplyRubberBand(200, 100, m)
	neg := ApplyRubberBand(-200, 100, m)
	if pos <= 100 || pos >= 200 {
		t.Fatalf("ApplyRubberBand(+200, 100) = %g, want in (100, 200)", pos)
	}
	if math.Abs(pos+neg) > 1e-9 {
		t.Fatalf("ApplyRubberBand not symmetric: pos=%g neg=%g", pos, neg)
	}

	// Swipe dismiss checks distance and aligned release velocity.
	if !ShouldDismissSwipe(120, 0, 100, 500) {
		t.Fatal("expected distance dismiss")
	}
	if !ShouldDismissSwipe(-120, 0, 100, 500) {
		t.Fatal("expected negative distance dismiss")
	}
	if !ShouldDismissSwipe(20, 600, 100, 500) {
		t.Fatal("expected velocity dismiss")
	}
	if !ShouldDismissSwipe(0, 600, 100, 500) {
		t.Fatal("expected pure flick dismiss")
	}
	if ShouldDismissSwipe(40, -600, 100, 500) {
		t.Fatal("opposing flick back should not dismiss")
	}
	if ShouldDismissSwipe(40, 200, 100, 500) {
		t.Fatal("sub-threshold swipe should not dismiss")
	}
}
