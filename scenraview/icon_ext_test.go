package scenraview

import (
	"bytes"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func svgStrokeWidths(src *core.SVG) []float32 {
	if src == nil {
		return nil
	}
	w, h := src.Size()
	d := core.NewDrawing(nil)
	src.Draw(d, core.Size{Width: w, Height: h}, 0x112233ff)
	var widths []float32
	cur := float32(1)
	for _, op := range d.Ops {
		switch op.Kind {
		case core.DrawLineWidth:
			cur = op.W
		case core.DrawStroke:
			widths = append(widths, cur)
		}
	}
	return widths
}

func svgHasFillColor(src *core.SVG, want core.Color) bool {
	if src == nil {
		return false
	}
	w, h := src.Size()
	d := core.NewDrawing(nil)
	src.Draw(d, core.Size{Width: w, Height: h}, 0x112233ff)
	cur := core.Color(0)
	for _, op := range d.Ops {
		switch op.Kind {
		case core.DrawFillColor:
			cur = op.Color
		case core.DrawFill:
			if cur == want {
				return true
			}
		}
	}
	return false
}

func TestResolveIconSVGCustomAndPacks(t *testing.T) {
	vars, err := flowfile.ParseVariables([]byte(`variables:
  accent: "#ff5500"
`))
	if err != nil {
		t.Fatal(err)
	}
	customSVGs := map[string][]byte{
		"assets/icons/brand-mark.svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="var(--accent)" stroke-width="2"><circle cx="12" cy="12" r="8"/></svg>`),
		"assets/icons/sf/star.fill.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="var(--accent)"><path d="M12 2l3 7h7l-5.5 4.5 2 7L12 16l-6.5 4.5 2-7L2 9h7z"/></svg>`),
		"assets/icons/broken.svg":       []byte(`not valid svg`),
	}

	// custom: namespace finds assets/icons/<name>.svg and resolves var(--accent) + stroke-[1.5].
	customDoc, ok := resolveIconSVG("custom:brand-mark", "size-6 stroke-[1.5]", customSVGs, vars, nil, false, nil)
	if !ok || customDoc == nil {
		t.Fatal("expected custom:brand-mark to resolve")
	}
	widths := svgStrokeWidths(customDoc)
	if len(widths) == 0 || math.Abs(float64(widths[0])-1.5) > 1e-3 {
		t.Fatalf("custom:brand-mark stroke widths = %v, want [1.5]", widths)
	}
	d := core.NewDrawing(nil)
	customDoc.Draw(d, core.Size{Width: 24, Height: 24}, 0x112233ff)
	foundAccent := false
	for _, op := range d.Ops {
		if op.Kind == core.DrawStrokeColor && op.Color == 0xff5500ff {
			foundAccent = true
		}
	}
	if !foundAccent {
		t.Fatal("custom:brand-mark did not resolve var(--accent) to #ff5500")
	}

	// sf: namespace finds assets/icons/sf/star.fill.svg.
	sfDoc, ok := resolveIconSVG("sf:star.fill", "size-5", customSVGs, vars, nil, false, nil)
	if !ok || sfDoc == nil {
		t.Fatal("expected sf:star.fill to resolve")
	}
	if !svgHasFillColor(sfDoc, 0xff5500ff) {
		t.Fatal("sf:star.fill did not resolve fill var(--accent) to #ff5500")
	}

	// custom: never silently falls back to a Lucide icon of the same name.
	if doc, ok := resolveIconSVG("custom:heart", "", customSVGs, vars, nil, false, nil); ok || doc != nil {
		t.Fatalf("custom:heart unexpectedly fell back to Lucide: %v %v", doc, ok)
	}

	// Broken custom SVG returns (nil, false).
	if doc, ok := resolveIconSVG("custom:broken", "", customSVGs, vars, nil, false, nil); ok || doc != nil {
		t.Fatalf("custom:broken returned (%v, %v), want (nil, false)", doc, ok)
	}
}

func TestResolveIconSVGLucideFillAndStroke(t *testing.T) {
	vars, err := flowfile.ParseVariables([]byte(`variables:
  warning: "#f59e0b"
`))
	if err != nil {
		t.Fatal(err)
	}

	// Lucide icon with fill-warning and stroke-[1.5].
	doc, ok := resolveIconSVG("lucide:flame", "size-6 text-warning fill-warning stroke-[1.5]", nil, vars, nil, false, nil)
	if !ok || doc == nil {
		t.Fatal("expected lucide:flame to resolve")
	}
	if !svgHasFillColor(doc, 0xf59e0bff) {
		t.Fatal("lucide:flame missing resolved fill-warning color #f59e0b")
	}
	widths := svgStrokeWidths(doc)
	if len(widths) == 0 || math.Abs(float64(widths[0])-1.5) > 1e-3 {
		t.Fatalf("lucide:flame stroke widths = %v, want 1.5", widths)
	}

	// Lucide icon with stroke-3 only (no fill-*).
	strokeOnly, ok := resolveIconSVG("heart", "size-6 stroke-3", nil, nil, nil, false, nil)
	if !ok || strokeOnly == nil {
		t.Fatal("expected heart to resolve")
	}
	widths2 := svgStrokeWidths(strokeOnly)
	if len(widths2) == 0 || math.Abs(float64(widths2[0])-3) > 1e-3 {
		t.Fatalf("heart stroke-3 widths = %v, want 3", widths2)
	}

	// Unknown icon returns (nil, false).
	if doc, ok := resolveIconSVG("nonexistent-glyph-xyz", "", nil, nil, nil, false, nil); ok || doc != nil {
		t.Fatalf("unknown icon returned (%v, %v), want (nil, false)", doc, ok)
	}
}

func TestSVGApplyStrokeWidthXMLPreservesZeroAndDataAttr(t *testing.T) {
	raw := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" data-stroke-width="9"><path d="M0 0h10" stroke-width="2"/><path d="M0 0h5" stroke-width="0"/><line style="stroke:#000;stroke-width:2px" x1="0" y1="0" x2="10" y2="10"/></svg>`
	got := svgApplyStrokeWidthXML(raw, 1.5)
	for _, want := range []string{
		`<svg stroke-width="1.5"`,
		`data-stroke-width="9"`,
		`stroke-width="1.5"`,
		`stroke-width="0"`,
		`style="stroke:#000;stroke-width:1.5"`,
	} {
		if !bytes.Contains([]byte(got), []byte(want)) {
			t.Errorf("result missing %q:\n%s", want, got)
		}
	}
}
