package scenraview

import (
	"bytes"
	"image/png"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestExtractExtendedStyle(t *testing.T) {
	vars, err := flowfile.ParseVariables([]byte(`variables:
  grain:
    light: "0.03"
    dark: "0.11"
`))
	if err != nil {
		t.Fatal(err)
	}

	ext, rest := extractExtendedStyle("p-4 rounded-2xl squircle stroke-outside noise-md bg-white", vars, nil, false, nil)
	if !ext.Squircle || ext.StrokeAlign != "outside" || math.Abs(ext.Noise-0.05) > 1e-6 {
		t.Fatalf("ext = %+v, want Squircle=true StrokeAlign=outside Noise=0.05", ext)
	}
	if rest != "p-4 rounded-2xl bg-white" {
		t.Fatalf("rest = %q, want %q", rest, "p-4 rounded-2xl bg-white")
	}

	// dark: overrides apply only in dark mode and are stripped in light mode.
	cls := "rounded-squircle stroke-inside dark:stroke-center dark:squircle-none noise-[var(--grain)]"
	lightExt, lightRest := extractExtendedStyle(cls, vars, nil, false, nil)
	if !lightExt.Squircle || lightExt.StrokeAlign != "inside" || math.Abs(lightExt.Noise-0.03) > 1e-6 || lightRest != "" {
		t.Fatalf("light ext=%+v rest=%q", lightExt, lightRest)
	}
	darkExt, darkRest := extractExtendedStyle(cls, vars, nil, true, nil)
	if darkExt.Squircle || darkExt.StrokeAlign != "center" || math.Abs(darkExt.Noise-0.11) > 1e-6 || darkRest != "" {
		t.Fatalf("dark ext=%+v rest=%q", darkExt, darkRest)
	}

	// Arbitrary noise values and presets.
	for _, tc := range []struct {
		cls  string
		want float64
	}{
		{"noise", noiseDefault},
		{"bg-noise", noiseDefault},
		{"noise-sm", noiseSmall},
		{"noise-lg", noiseLarge},
		{"noise-[0.08]", 0.08},
		{"noise-[12%]", 0.12},
		{"noise-none", 0},
	} {
		got, r := extractExtendedStyle(tc.cls, nil, nil, false, nil)
		if math.Abs(got.Noise-tc.want) > 1e-6 || r != "" {
			t.Errorf("%q: noise=%v rest=%q, want %v", tc.cls, got.Noise, r, tc.want)
		}
	}

	// Invalid tokens and non-dark state variants stay in rest.
	badCls := "noise-[bogus] noise-[2.5] hover:squircle"
	badExt, badRest := extractExtendedStyle(badCls, nil, nil, false, nil)
	if badExt != (extendedStyle{}) || badRest != badCls {
		t.Fatalf("invalid tokens altered: ext=%+v rest=%q", badExt, badRest)
	}
}

func TestExtStyleKnownClass(t *testing.T) {
	for _, okCls := range []string{
		"squircle", "rounded-squircle", "squircle-none", "dark:squircle",
		"stroke-inside", "stroke-center", "stroke-outside",
		"noise", "bg-noise", "noise-none", "noise-sm", "noise-md", "noise-lg",
		"noise-[0.08]", "noise-[6%]", "noise-[var(--grain)]",
	} {
		if !extStyleKnownClass(okCls) {
			t.Errorf("extStyleKnownClass(%q) = false, want true", okCls)
		}
	}
	for _, badCls := range []string{"noise-xl", "noise-[1.5]", "noise-[-0.1]", "noise-[abc]", "stroke-top", "squircle-lg"} {
		if extStyleKnownClass(badCls) {
			t.Errorf("extStyleKnownClass(%q) = true, want false", badCls)
		}
	}
}

func TestShouldUseContinuousCurve(t *testing.T) {
	cases := []struct {
		name  string
		style core.Style
		want  bool
	}{
		{"zero", core.Style{}, false},
		{"card radius", core.Style{CornerRadius: 16}, true},
		{"pill radius", core.Style{CornerRadius: 9999}, false},
		{"explicit circular", core.Style{CornerRadius: 16, BorderCurve: core.BorderCurveCircular}, false},
		{"explicit continuous", core.Style{BorderCurve: core.BorderCurveContinuous}, true},
		{"per-corner radius", core.Style{CornerRadii: core.Corners{TopLeft: 12}}, true},
		{"per-corner pill", core.Style{CornerRadii: core.Corners{TopLeft: 9999, TopRight: 9999}}, false},
	}
	for _, tc := range cases {
		if got := shouldUseContinuousCurve(tc.style); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestApplyStrokeAlign(t *testing.T) {
	const red core.Color = 0xff0000ff

	// Inside keeps border unchanged.
	inside := core.Style{BorderWidth: 2, BorderColor: red, BorderStyle: core.BorderDashed}
	applyStrokeAlign(&inside, "inside")
	if inside.BorderWidth != 2 || inside.OutlineWidth != 0 || inside.BorderColor != red {
		t.Fatalf("inside mutated border: %+v", inside)
	}

	// Center shifts outline inward by half the width and clears border.
	center := core.Style{BorderWidth: 4, BorderColor: red, BorderStyle: core.BorderSolid}
	applyStrokeAlign(&center, "center")
	if center.BorderWidth != 0 || center.BorderColor != 0 || center.OutlineWidth != 4 || center.OutlineOffset != -2 || center.OutlineColor != red || center.OutlineStyle != core.BorderSolid {
		t.Fatalf("center = %+v", center)
	}

	// Outside puts outline flush at offset 0 and clears uniform Borders.
	outside := core.Style{
		Borders:      core.Edges{Top: 3, Right: 3, Bottom: 3, Left: 3},
		BorderColors: core.EdgeColors{Top: red, Right: red, Bottom: red, Left: red},
		BorderStyle:  core.BorderDotted,
	}
	applyStrokeAlign(&outside, "outside")
	if outside.Borders != (core.Edges{}) || outside.OutlineWidth != 3 || outside.OutlineOffset != 0 || outside.OutlineColor != red || outside.OutlineStyle != core.BorderDotted {
		t.Fatalf("outside = %+v", outside)
	}

	// Non-uniform Borders stay untouched.
	nonUniform := core.Style{Borders: core.Edges{Top: 2, Bottom: 1}, BorderColor: red}
	applyStrokeAlign(&nonUniform, "outside")
	if nonUniform.Borders.Top != 2 || nonUniform.OutlineWidth != 0 {
		t.Fatalf("non-uniform mutated: %+v", nonUniform)
	}

	// DeferredColor border moves cleanly to OutlineColor.
	deferred := core.Style{
		BorderWidth:    2,
		DeferredColors: &core.DeferredColors{BorderColor: core.CurrentColor.WithAlpha(0.5)},
	}
	applyStrokeAlign(&deferred, "center")
	if deferred.OutlineWidth != 2 || deferred.OutlineOffset != -1 || !deferred.DeferredColors.OutlineColor.IsSet() || deferred.DeferredColors.BorderColor.IsSet() {
		t.Fatalf("deferred = %+v", deferred)
	}
}

func TestNoiseTilePNGDeterminismAndGrain(t *testing.T) {
	if got := noiseTilePNG(0); got != nil {
		t.Fatalf("alpha=0 returned %d bytes, want nil", len(got))
	}
	if got := noiseTilePNG(-0.2); got != nil {
		t.Fatalf("alpha<0 returned %d bytes, want nil", len(got))
	}

	a := noiseTilePNG(0.08)
	b := noiseTilePNG(0.08)
	if len(a) < 8 || !bytes.Equal(a[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatalf("invalid PNG header: %x", a[:min(len(a), 8)])
	}
	if !bytes.Equal(a, b) {
		t.Fatal("noiseTilePNG is not deterministic across calls")
	}

	img, err := png.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if img.Bounds().Dx() != noiseTileSize || img.Bounds().Dy() != noiseTileSize {
		t.Fatalf("dimensions = %v, want %dx%d", img.Bounds().Size(), noiseTileSize, noiseTileSize)
	}
	seenLuma := map[uint32]struct{}{}
	maxAlpha := uint32(0)
	for y := range 16 {
		for x := range 16 {
			r, g, bl, al := img.At(x, y).RGBA()
			if r != g || g != bl {
				t.Fatalf("pixel (%d,%d) is not monochrome: r=%d g=%d b=%d", x, y, r, g, bl)
			}
			seenLuma[r] = struct{}{}
			if al > maxAlpha {
				maxAlpha = al
			}
		}
	}
	if len(seenLuma) < 16 {
		t.Fatalf("expected varied grain luminance, got only %d distinct values", len(seenLuma))
	}
	if maxAlpha == 0 || maxAlpha > 0x3000 {
		t.Fatalf("unexpected alpha range for 0.08 grain: maxAlpha=%d", maxAlpha)
	}

	if noiseOverlay(0) != nil {
		t.Fatal("noiseOverlay(0) returned non-nil node")
	}
	if noiseOverlay(0.05) == nil {
		t.Fatal("noiseOverlay(0.05) returned nil node")
	}
}

func TestNoiseTileSourceSyncPixelsAndVisibleGrain(t *testing.T) {
	s1 := noiseTileSource(noiseSmall)
	s2 := noiseTileSource(noiseSmall)
	if s1.Pixels == nil {
		t.Fatal("noiseTileSource returned nil Pixels; expected synchronous *image.RGBA")
	}
	if s1.Pixels != s2.Pixels {
		t.Fatal("noiseTileSource did not reuse cached *image.RGBA pointer")
	}
	if s1.Size.Width != noiseTileSize || s1.Size.Height != noiseTileSize {
		t.Fatalf("noiseTileSource size = %+v, want %dx%d", s1.Size, noiseTileSize, noiseTileSize)
	}

	// Composite grain over a uniform mid-tone surface and measure real variance.
	const base = 148.0
	var sumDiff, maxDiff float64
	count := 0
	for y := range noiseTileSize {
		for x := range noiseTileSize {
			px := s1.Pixels.RGBAAt(x, y)
			if px.R != px.G || px.G != px.B {
				t.Fatalf("RGBA pixel (%d,%d) is not monochrome: %+v", x, y, px)
			}
			if px.R > px.A {
				t.Fatalf("RGBA pixel (%d,%d) is not premultiplied: %+v", x, y, px)
			}
			out := float64(px.R) + base*(1-float64(px.A)/255.0)
			diff := math.Abs(out - base)
			sumDiff += diff
			if diff > maxDiff {
				maxDiff = diff
			}
			count++
		}
	}
	meanDiff := sumDiff / float64(count)
	if meanDiff < 1.5 || maxDiff < 4.0 {
		t.Fatalf("noise-sm grain too faint over mid-tone surface: meanDiff=%.2f maxDiff=%.2f", meanDiff, maxDiff)
	}
}
