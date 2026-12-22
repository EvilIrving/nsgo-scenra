package scenraview

import (
	"math"
	"strings"
	"testing"
)

func TestVectorShapeBuildersAndWrapSVG(t *testing.T) {
	rect := RectPath(10, 20, 100, 50, 0)
	if rect != "M 10 20 L 110 20 L 110 70 L 10 70 Z" {
		t.Fatalf("RectPath = %q", rect)
	}
	area, err := pathShapeArea(rect)
	if err != nil || math.Abs(area-5000) > 1e-4 {
		t.Fatalf("RectPath area = (%g, %v), want 5000", area, err)
	}

	rounded := RectPath(0, 0, 100, 100, 20)
	if !strings.Contains(rounded, " C ") || !strings.HasSuffix(rounded, " Z") {
		t.Fatalf("rounded RectPath missing cubic corners: %q", rounded)
	}
	rArea, err := pathShapeArea(rounded)
	wantRounded := 10000 - (4-math.Pi)*400
	if err != nil || math.Abs(rArea-wantRounded) > 30 {
		t.Fatalf("rounded RectPath area = (%g, %v), want ~%g", rArea, err, wantRounded)
	}

	ellipse := EllipsePath(50, 50, 40, 20)
	eArea, err := pathShapeArea(ellipse)
	wantEllipse := math.Pi * 40 * 20
	if err != nil || math.Abs(eArea-wantEllipse) > 30 {
		t.Fatalf("EllipsePath area = (%g, %v), want ~%g", eArea, err, wantEllipse)
	}

	if got := LinePath(1, 2, 3, 4); got != "M 1 2 L 3 4" {
		t.Fatalf("LinePath = %q", got)
	}
	poly := PolygonPath(0, 0, 10, 4)
	pArea, err := pathShapeArea(poly)
	if err != nil || math.Abs(pArea-200) > 1e-2 {
		t.Fatalf("diamond PolygonPath area = (%g, %v), want 200", pArea, err)
	}

	star := StarPath(50, 50, 40, 18, 5)
	subpaths, err := ParseSVGPath(star)
	if err != nil || len(subpaths) != 1 || len(subpaths[0].Cmds) != 9 || !subpaths[0].Closed {
		t.Fatalf("StarPath parsed = (%+v, %v)", subpaths, err)
	}

	wrapped := WrapSVGElement(rect, 120, 80, "#fff", "#000", 2)
	for _, want := range []string{`viewBox="0 0 120 80"`, `d="M 10 20 L 110 20 L 110 70 L 10 70 Z"`, `fill="#fff"`, `stroke="#000"`, `stroke-width="2"`} {
		if !strings.Contains(wrapped, want) {
			t.Fatalf("WrapSVGElement missing %q in %s", want, wrapped)
		}
	}
}

func TestParseAndFormatSVGPathRoundTrip(t *testing.T) {
	raw := "M10,20h30v40l-10-10q5-5,10,0c1,2 3,4 5,0z"
	parsed, err := ParseSVGPath(raw)
	if err != nil {
		t.Fatalf("ParseSVGPath: %v", err)
	}
	formatted := FormatSVGPath(parsed)
	reparsed, err := ParseSVGPath(formatted)
	if err != nil {
		t.Fatalf("re-parse formatted %q: %v", formatted, err)
	}
	if len(reparsed) != 1 || !reparsed[0].Closed || len(reparsed[0].Cmds) != len(parsed[0].Cmds) {
		t.Fatalf("round-trip mismatch: got %+v vs %+v", reparsed, parsed)
	}
	if formatted != FormatSVGPath(reparsed) {
		t.Fatalf("canonical format not idempotent: %q vs %q", formatted, FormatSVGPath(reparsed))
	}
	if _, err := ParseSVGPath("M 0 0 A 5 5 0 0 1 10 10"); err == nil {
		t.Fatal("expected error for unsupported command A")
	}
}

func TestVectorBooleanOpsAndNormalization(t *testing.T) {
	a := RectPath(0, 0, 100, 100, 0)
	b := RectPath(50, 0, 100, 100, 0)

	// Unite: 10000 + 10000 - 5000 = 15000.
	uPath, err := BoolUnite(a, b)
	if err != nil {
		t.Fatalf("BoolUnite: %v", err)
	}
	uArea, err := pathShapeArea(uPath)
	if err != nil || math.Abs(uArea-15000) > 1e-2 {
		t.Fatalf("unite area = (%g, %v), want 15000; path=%q", uArea, err, uPath)
	}

	// Subtract: 10000 - 5000 = 5000.
	sPath, err := BoolSubtract(a, b)
	if err != nil {
		t.Fatalf("BoolSubtract: %v", err)
	}
	sArea, err := pathShapeArea(sPath)
	if err != nil || math.Abs(sArea-5000) > 1e-2 {
		t.Fatalf("subtract area = (%g, %v), want 5000; path=%q", sArea, err, sPath)
	}
	sRings, _ := prepareNormalizedRings(sPath)
	if !pointInShape(VectorPoint{25, 50}, sRings) || pointInShape(VectorPoint{75, 50}, sRings) {
		t.Fatalf("subtract point-in-shape mismatch for %q", sPath)
	}

	// Intersect: overlap [50,100] x [0,100] = 5000.
	iPath, err := BoolIntersect(a, b)
	if err != nil {
		t.Fatalf("BoolIntersect: %v", err)
	}
	iArea, err := pathShapeArea(iPath)
	if err != nil || math.Abs(iArea-5000) > 1e-2 {
		t.Fatalf("intersect area = (%g, %v), want 5000; path=%q", iArea, err, iPath)
	}

	// Exclude: 5000 + 5000 = 10000, center overlap excluded.
	xPath, err := BoolExclude(a, b)
	if err != nil {
		t.Fatalf("BoolExclude: %v", err)
	}
	xArea, err := pathShapeArea(xPath)
	if err != nil || math.Abs(xArea-10000) > 1e-2 {
		t.Fatalf("exclude area = (%g, %v), want 10000; path=%q", xArea, err, xPath)
	}
	xRings, _ := prepareNormalizedRings(xPath)
	if !pointInShape(VectorPoint{25, 50}, xRings) || pointInShape(VectorPoint{75, 50}, xRings) || !pointInShape(VectorPoint{125, 50}, xRings) {
		t.Fatalf("exclude point-in-shape mismatch for %q", xPath)
	}

	// Concentric subtraction produces an outer ring + hole with exact net area.
	inner := RectPath(25, 25, 50, 50, 0)
	donut, err := BoolSubtract(a, inner)
	if err != nil {
		t.Fatalf("donut BoolSubtract: %v", err)
	}
	dArea, err := pathShapeArea(donut)
	if err != nil || math.Abs(dArea-7500) > 1e-2 {
		t.Fatalf("donut area = (%g, %v), want 7500; path=%q", dArea, err, donut)
	}
	dRings, _ := prepareNormalizedRings(donut)
	if !pointInShape(VectorPoint{10, 10}, dRings) || pointInShape(VectorPoint{50, 50}, dRings) {
		t.Fatalf("donut point-in-shape mismatch for %q", donut)
	}

	// Auto-close open subpaths + reversed winding must match normal closed ops.
	openA := "M 0 0 L 100 0 L 100 100 L 0 100"    // missing Z, CW
	revB := "M 50 0 L 50 100 L 150 100 L 150 0 Z" // reversed winding
	openUnite, err := BoolUnite(openA, revB)
	if err != nil {
		t.Fatalf("open/reversed BoolUnite: %v", err)
	}
	ouArea, err := pathShapeArea(openUnite)
	if err != nil || math.Abs(ouArea-15000) > 1e-2 {
		t.Fatalf("open/reversed unite area = (%g, %v), want 15000; path=%q", ouArea, err, openUnite)
	}
}
