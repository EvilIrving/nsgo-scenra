package flowfile

import (
	"math"
	"strings"
	"testing"
)

func almostEqual(got, want, eps float64) bool {
	return math.Abs(got-want) <= eps
}

func TestDefaultMotionPresetsAndMath(t *testing.T) {
	m := DefaultMotionPresets()
	if m.Version != 1 {
		t.Fatalf("Version = %d, want 1", m.Version)
	}

	// Verify snap: k=200, ratio=1, mass=1.
	snap, ok := m.Springs["snap"]
	if !ok {
		t.Fatal("missing snap spring preset")
	}
	k, b, mass, ratio := snap.Resolved()
	wantSnapDamping := 2 * math.Sqrt(200)
	if !almostEqual(k, 200, 1e-9) || !almostEqual(mass, 1, 1e-9) || !almostEqual(ratio, 1, 1e-9) || !almostEqual(b, wantSnapDamping, 1e-9) {
		t.Fatalf("snap.Resolved() = (%g, %g, %g, %g), want (200, %g, 1, 1)", k, b, mass, ratio, wantSnapDamping)
	}
	swResp, swDamp := snap.SwiftUI()
	wantSnapResp := 2 * math.Pi * math.Sqrt(1.0/200.0)
	if !almostEqual(swResp, wantSnapResp, 1e-9) || !almostEqual(swDamp, 1, 1e-9) {
		t.Fatalf("snap.SwiftUI() = (%g, %g), want (%g, 1)", swResp, swDamp, wantSnapResp)
	}
	cDamp, cStiff := snap.Compose()
	if !almostEqual(cDamp, 1, 1e-9) || !almostEqual(cStiff, 200, 1e-9) {
		t.Fatalf("snap.Compose() = (%g, %g), want (1, 200)", cDamp, cStiff)
	}

	// Verify bounce: k=80, b=18, mass=1.
	bounce, ok := m.Springs["bounce"]
	if !ok {
		t.Fatal("missing bounce spring preset")
	}
	k, b, mass, ratio = bounce.Resolved()
	wantBounceRatio := 18 / (2 * math.Sqrt(80))
	if !almostEqual(k, 80, 1e-9) || !almostEqual(b, 18, 1e-9) || !almostEqual(mass, 1, 1e-9) || !almostEqual(ratio, wantBounceRatio, 1e-9) {
		t.Fatalf("bounce.Resolved() = (%g, %g, %g, %g), want (80, 18, 1, %g)", k, b, mass, ratio, wantBounceRatio)
	}
	swResp, swDamp = bounce.SwiftUI()
	wantBounceResp := 2 * math.Pi * math.Sqrt(1.0/80.0)
	if !almostEqual(swResp, wantBounceResp, 1e-9) || !almostEqual(swDamp, wantBounceRatio, 1e-9) {
		t.Fatalf("bounce.SwiftUI() = (%g, %g), want (%g, %g)", swResp, swDamp, wantBounceResp, wantBounceRatio)
	}
	cDamp, cStiff = bounce.Compose()
	if !almostEqual(cDamp, wantBounceRatio, 1e-9) || !almostEqual(cStiff, 80, 1e-9) {
		t.Fatalf("bounce.Compose() = (%g, %g), want (%g, 80)", cDamp, cStiff, wantBounceRatio)
	}

	// Verify reveal and elastic presets exist with expected parameters.
	reveal := m.Springs["reveal"]
	if reveal.Stiffness != 110 || reveal.Ratio != 1 {
		t.Fatalf("reveal = %+v, want stiffness=110 ratio=1", reveal)
	}
	elastic := m.Springs["elastic"]
	if elastic.Stiffness != 320 || elastic.Damping != 16 {
		t.Fatalf("elastic = %+v, want stiffness=320 damping=16", elastic)
	}

	if d := m.Decays["default"].Resolved(); !almostEqual(d, 0.998, 1e-9) {
		t.Fatalf("default decay = %g, want 0.998", d)
	}
	c, rng, vs := m.RubberBands["default"].Resolved()
	if !almostEqual(c, 0.55, 1e-9) || !almostEqual(rng, 200, 1e-9) || !almostEqual(vs, 0.2, 1e-9) {
		t.Fatalf("default rubberBand = (%g, %g, %g), want (0.55, 200, 0.2)", c, rng, vs)
	}

	// Format and round-trip through ParseMotion.
	formatted, err := m.Format()
	if err != nil {
		t.Fatalf("Format error: %v", err)
	}
	parsed, err := ParseMotion(formatted)
	if err != nil {
		t.Fatalf("ParseMotion round-trip error: %v\n%s", err, formatted)
	}
	if len(parsed.Springs) != len(m.Springs) || parsed.Decays["default"].Deceleration != 0.998 {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}
}

func TestMotionParseValidAndDefaults(t *testing.T) {
	src := `
version: 1
reducedMotion: crossfade
springs:
  snappy:
    stiffness: 200
    ratio: 1
  fromResponse:
    response: 0.5
    ratio: 0.8
decays:
  scroll:
    clamp: true
    min: 0
    max: 100
rubberBands:
  edge: {}
timings:
  fade:
    durationMs: 250
    delayMs: 20
    bezier: [0.2, 0.0, 0.4, 1.0]
    staggerMs: 30
gestures:
  sheetDrag:
    touchSlop: 8
    velocityWindowMs: 100
    flingMinVelocity: 200
    flingVelocityClamp: 2400
    swipeVelocity: 600
    swipeThreshold: 0.35
    holdMs: 500
    doubleTouchMs: 300
    axisLock: y
    cancelSpan: 24px
    lockSpan: 12px
    arbitration: require-failure
    thresholds:
      dismiss: 160
machines:
  sheet:
    initial: closed
    states: [closed, dragging, open]
    transitions:
      - from: closed
        event: drag
        to: dragging
        physics: snappy
      - from: dragging
        event: release
        to: open
        physics: snappy
        reducedMotion: instant
`
	m, err := ParseMotion([]byte(src))
	if err != nil {
		t.Fatalf("ParseMotion failed: %v", err)
	}
	if m.Decays["scroll"].Deceleration != 0.998 {
		t.Fatalf("scroll default deceleration = %g, want 0.998", m.Decays["scroll"].Deceleration)
	}
	rb := m.RubberBands["edge"]
	if rb.Coefficient != 0.55 || rb.Range != 200 || rb.VelocityScale != 0.2 {
		t.Fatalf("edge default rubberBand = %+v, want 0.55/200/0.2", rb)
	}
	resp, ratio := m.Springs["fromResponse"].SwiftUI()
	if !almostEqual(resp, 0.5, 1e-9) || !almostEqual(ratio, 0.8, 1e-9) {
		t.Fatalf("fromResponse.SwiftUI() = (%g, %g), want (0.5, 0.8)", resp, ratio)
	}
	if m.Gestures["sheetDrag"].Arbitration != "require-failure" {
		t.Fatalf("Arbitration = %q, want require-failure", m.Gestures["sheetDrag"].Arbitration)
	}

	// Empty document yields empty Motion.
	empty, err := ParseMotion([]byte("  # comment only\n"))
	if err != nil || empty == nil {
		t.Fatalf("empty ParseMotion = (%v, %v)", empty, err)
	}
}

func TestMotionParseInvalid(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"unknown field", "unknownKey: true\n"},
		{"non-mapping root", "- a\n- b\n"},
		{"zero stiffness", "springs:\n  bad:\n    stiffness: 0\n"},
		{"negative stiffness", "springs:\n  bad:\n    stiffness: -10\n"},
		{"explicit zero mass", "springs:\n  bad:\n    stiffness: 100\n    mass: 0\n"},
		{"negative mass", "springs:\n  bad:\n    stiffness: 100\n    mass: -1\n"},
		{"deceleration zero", "decays:\n  bad:\n    deceleration: 0\n"},
		{"deceleration one", "decays:\n  bad:\n    deceleration: 1\n"},
		{"deceleration above one", "decays:\n  bad:\n    deceleration: 1.05\n"},
		{"deceleration negative", "decays:\n  bad:\n    deceleration: -0.5\n"},
		{"decay min gt max", "decays:\n  bad:\n    deceleration: 0.998\n    min: 10\n    max: 5\n"},
		{"bezier len 3", "timings:\n  bad:\n    durationMs: 200\n    bezier: [0.2, 0.0, 0.4]\n"},
		{"bezier len 5", "timings:\n  bad:\n    durationMs: 200\n    bezier: [0.2, 0.0, 0.4, 1.0, 0.5]\n"},
		{"bezier x out of range", "timings:\n  bad:\n    durationMs: 200\n    bezier: [-0.1, 0.0, 0.4, 1.0]\n"},
		{"invalid axisLock", "gestures:\n  bad:\n    axisLock: diagonal\n"},
		{"invalid arbitration", "gestures:\n  bad:\n    arbitration: race\n"},
		{"machine initial not in states", "machines:\n  m:\n    initial: missing\n    states: [a, b]\n"},
		{"machine from not in states", "machines:\n  m:\n    states: [a, b]\n    transitions:\n      - from: c\n        event: go\n        to: b\n"},
		{"machine to not in states", "machines:\n  m:\n    states: [a, b]\n    transitions:\n      - from: a\n        event: go\n        to: c\n"},
		{"machine duplicate state", "machines:\n  m:\n    states: [a, a]\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseMotion([]byte(tc.yaml)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestMotionExportTargetsAndNil(t *testing.T) {
	m := DefaultMotionPresets()
	m.Timings["ease"] = TimingSpec{DurationMs: 200, DelayMs: 10, Bezier: [4]float64{0.2, 0, 0.4, 1}, StaggerMs: 25}
	m.Gestures["pan"] = GestureSpec{TouchSlop: 6, AxisLock: "x", Arbitration: "exclusive"}

	targets := m.ExportTargets()
	for _, key := range []string{"nsgo", "swiftui", "compose", "css"} {
		target, ok := targets[key].(map[string]any)
		if !ok {
			t.Fatalf("missing target %q", key)
		}
		for _, section := range []string{"springs", "decays", "rubberBands", "timings", "gestures"} {
			if _, exists := target[section]; !exists {
				t.Fatalf("target %q missing section %q", key, section)
			}
		}
	}

	nsgoSprings := targets["nsgo"].(map[string]any)["springs"].(map[string]any)
	nsgoSnap := nsgoSprings["snap"].(map[string]any)
	if !almostEqual(nsgoSnap["damping"].(float64), 2*math.Sqrt(200), 1e-9) {
		t.Fatalf("nsgo snap damping = %v", nsgoSnap["damping"])
	}

	swiftSprings := targets["swiftui"].(map[string]any)["springs"].(map[string]any)
	swiftBounce := swiftSprings["bounce"].(map[string]any)
	if !almostEqual(swiftBounce["response"].(float64), 2*math.Pi*math.Sqrt(1.0/80.0), 1e-9) {
		t.Fatalf("swiftui bounce response = %v", swiftBounce["response"])
	}
	if !almostEqual(swiftBounce["dampingFraction"].(float64), 18/(2*math.Sqrt(80)), 1e-9) {
		t.Fatalf("swiftui bounce dampingFraction = %v", swiftBounce["dampingFraction"])
	}

	composeSprings := targets["compose"].(map[string]any)["springs"].(map[string]any)
	composeSnap := composeSprings["snap"].(map[string]any)
	if !almostEqual(composeSnap["dampingRatio"].(float64), 1, 1e-9) || !almostEqual(composeSnap["stiffness"].(float64), 200, 1e-9) {
		t.Fatalf("compose snap = %v", composeSnap)
	}

	cssSprings := targets["css"].(map[string]any)["springs"].(map[string]any)
	cssElastic := cssSprings["elastic"].(map[string]any)
	if easing, ok := cssElastic["easing"].(string); !ok || !strings.HasPrefix(easing, "linear(0,") || !strings.HasSuffix(easing, ", 1)") {
		t.Fatalf("css elastic easing = %v", cssElastic["easing"])
	}
	if cssElastic["durationMs"].(int) <= 0 {
		t.Fatalf("css elastic durationMs = %v", cssElastic["durationMs"])
	}

	cssTimings := targets["css"].(map[string]any)["timings"].(map[string]any)
	if got := cssTimings["ease"].(map[string]any)["easing"].(string); got != "cubic-bezier(0.2, 0, 0.4, 1)" {
		t.Fatalf("css timing easing = %q", got)
	}

	// Nil receiver safety.
	var nilMotion *Motion
	if _, err := nilMotion.Format(); err != nil {
		t.Fatalf("(*Motion)(nil).Format() error: %v", err)
	}
	if got := nilMotion.ExportTargets(); len(got) != 4 {
		t.Fatalf("(*Motion)(nil).ExportTargets() len = %d, want 4", len(got))
	}
}
