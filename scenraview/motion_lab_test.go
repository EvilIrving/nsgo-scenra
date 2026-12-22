package scenraview

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

func TestMotionLabPhysicsSimulation(t *testing.T) {
	// Critically damped GestureGuide "snap" spring should settle with minimal overshoot.
	snap := flowfile.SpringSpec{Stiffness: 200, Mass: 1, Ratio: 1}
	resSnap := motionLabSimulateSpring(110, 0, 0, snap, motionLabSimDuration)
	if math.Abs(resSnap.critical-2*math.Sqrt(200)) > 1e-6 {
		t.Fatalf("snap critical damping = %v, want %v", resSnap.critical, 2*math.Sqrt(200))
	}
	if resSnap.overshootPct > 0.5 {
		t.Fatalf("snap overshoot = %.3f%%, want <= 0.5%%", resSnap.overshootPct)
	}
	if !resSnap.settled || resSnap.settledMs <= 0 || resSnap.settledMs >= 1000 {
		t.Fatalf("snap settled = (%v, %.1f ms), want settled under 1000 ms", resSnap.settled, resSnap.settledMs)
	}
	if got := len(resSnap.samples); got != int(math.Round(motionLabSimDuration/motionLabStepSec))+1 {
		t.Fatalf("sample count = %d, want 4ms fixed-step grid", got)
	}

	// Underdamped "elastic" spring must overshoot measurably.
	elastic := flowfile.SpringSpec{Stiffness: 320, Damping: 16, Mass: 1}
	resElastic := motionLabSimulateSpring(110, 0, 0, elastic, motionLabSimDuration)
	if resElastic.overshootPct < 10 {
		t.Fatalf("elastic overshoot = %.2f%%, want > 10%%", resElastic.overshootPct)
	}
	if want := locales.In("en").MotionRegimeUnderdamped(); motionLabRegime(resElastic.ratio) != want {
		t.Fatalf("elastic regime = %q, want %q", motionLabRegime(resElastic.ratio), want)
	}

	// Rubber-band resistance stays identity inside bounds and compresses beyond bounds.
	defaultBand := flowfile.RubberBandSpec{Coefficient: 0.55, Range: 200, VelocityScale: 0.2}
	if got := motionLabRubberBand(80, 110, defaultBand); got != 80 {
		t.Fatalf("inside band = %v, want 80", got)
	}
	resisted := motionLabRubberBand(210, 110, defaultBand)
	if resisted <= 110 || resisted >= 210 {
		t.Fatalf("resisted offset = %v, want strictly between 110 and 210", resisted)
	}
	customBand := flowfile.RubberBandSpec{Coefficient: 0.8, Range: 120, VelocityScale: 0.3}
	customOut := motionLabRubberBand(-210, 110, customBand)
	if customOut >= -110 || customOut <= -210 {
		t.Fatalf("negative custom resisted offset = %v, want strictly between -210 and -110", customOut)
	}
}

func TestMotionLabFormatExport(t *testing.T) {
	m := flowfile.DefaultMotionPresets()
	m.Gestures["card"] = flowfile.GestureSpec{
		TouchSlop:        8,
		VelocityWindowMs: 100,
		AxisLock:         "single",
		Arbitration:      "exclusive",
	}
	targets := m.ExportTargets()
	for target, want := range map[string]string{
		"nsgo":    "Spring(stiffness: 200",
		"swiftui": ".spring(response:",
		"compose": "spring(dampingRatio =",
		"css":     "transition: transform",
	} {
		out := motionLabFormatExport(targets, target)
		if !strings.Contains(out, want) {
			t.Errorf("export(%q) missing %q:\n%s", target, want, out)
		}
		if !strings.Contains(out, "axisLock=single") {
			t.Errorf("export(%q) missing gesture summary:\n%s", target, out)
		}
	}
}

func TestMotionLabPaneCreateAndSave(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"main.scenra": "design device=desktop\nbox\n  text \"Hi\"\nend\n",
	})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		return motionLabPane(cx, e)
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(1280, 860))

	openPath(t, app, e, dir)
	app.Settle()

	if !app.Exists("id:motion-missing-banner") {
		t.Fatal("expected missing motion.yaml banner before creation")
	}
	if !app.Exists("id:motion-create") {
		t.Fatal("expected Create motion.yaml button")
	}

	app.Press("id:motion-pulse")
	app.Settle()
	if !app.Exists("id:motion-metric-overshoot") {
		t.Fatal("expected overshoot metric readout")
	}

	app.Press("id:motion-create")
	app.Settle()

	data, err := os.ReadFile(filepath.Join(dir, flowfile.MotionFile))
	if err != nil {
		t.Fatalf("motion.yaml not created: %v", err)
	}
	parsed, err := flowfile.ParseMotion(data)
	if err != nil {
		t.Fatalf("created motion.yaml failed validation: %v", err)
	}
	if parsed.Springs["snap"].Stiffness != 200 || parsed.Springs["elastic"].Damping != 16 {
		t.Fatalf("unexpected GestureGuide presets in created motion.yaml: %+v", parsed.Springs)
	}
	if app.Exists("id:motion-missing-banner") {
		t.Fatal("missing banner remained visible after creating motion.yaml")
	}

	// Switch export tabs and confirm code updates.
	app.Press("id:motion-export-swiftui")
	app.Settle()
	if !app.Exists("id:motion-export-code") {
		t.Fatal("expected export code container")
	}
	gotCode := app.Find("id:motion-export-text").Text
	if !strings.Contains(gotCode, ".spring(response:") {
		t.Fatalf("expected SwiftUI spring snippet in export code block, got:\n%s", gotCode)
	}
}
