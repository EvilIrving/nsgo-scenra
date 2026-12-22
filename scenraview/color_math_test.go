package scenraview

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestClampF(t *testing.T) {
	cases := []struct {
		v, lo, hi, want float64
	}{
		{-2, 0, 1, 0},
		{0.5, 0, 1, 0.5},
		{5, 0, 1, 1},
		{math.NaN(), 0.25, 1, 0.25},
	}
	for _, tc := range cases {
		if got := clampF(tc.v, tc.lo, tc.hi); got != tc.want {
			t.Fatalf("clampF(%v, %v, %v) = %v, want %v", tc.v, tc.lo, tc.hi, got, tc.want)
		}
	}
}

func TestColorLookupTailwindAndNeutralHues(t *testing.T) {
	if got, ok := colorLookupTailwind("blue-500"); !ok || got != core.Color(0x2b7fffff) {
		t.Fatalf("colorLookupTailwind(blue-500) = (%#x, %v), want (0x2b7fffff, true)", got, ok)
	}
	if got, ok := colorLookupTailwind("white"); !ok || got != core.Color(0xffffffff) {
		t.Fatalf("colorLookupTailwind(white) = (%#x, %v), want (0xffffffff, true)", got, ok)
	}
	if got, ok := colorLookupTailwind("black"); !ok || got != core.Color(0x000000ff) {
		t.Fatalf("colorLookupTailwind(black) = (%#x, %v), want (0x000000ff, true)", got, ok)
	}
	if got, ok := colorLookupTailwind("transparent"); !ok || got != core.Transparent {
		t.Fatalf("colorLookupTailwind(transparent) = (%#x, %v), want (core.Transparent, true)", got, ok)
	}
	if _, ok := colorLookupTailwind("notacolor-500"); ok {
		t.Fatal("colorLookupTailwind(notacolor-500) = true, want false")
	}
	if !flowfile.IsNeutralTailwindHue("slate") || !flowfile.IsNeutralTailwindHue("taupe") {
		t.Fatal("expected slate and taupe to be neutral Tailwind hues")
	}
	if flowfile.IsNeutralTailwindHue("blue") {
		t.Fatal("blue must not be a neutral Tailwind hue")
	}
}

func TestColorWCAGAndCompositing(t *testing.T) {
	white := core.RGB(0xffffff)
	black := core.RGB(0x000000)
	if lum := colorLuminance(white); math.Abs(lum-1) > 1e-6 {
		t.Fatalf("colorLuminance(white) = %v, want 1", lum)
	}
	if lum := colorLuminance(black); math.Abs(lum) > 1e-6 {
		t.Fatalf("colorLuminance(black) = %v, want 0", lum)
	}
	if ratio := colorContrastRatio(white, black); math.Abs(ratio-21) > 1e-6 {
		t.Fatalf("colorContrastRatio(white, black) = %v, want 21", ratio)
	}
	if ratio := colorContrastRatio(black, white); math.Abs(ratio-21) > 1e-6 {
		t.Fatalf("colorContrastRatio(black, white) = %v, want 21", ratio)
	}

	halfBlack := core.RGBA(0x000000, 0.5)
	comp := colorCompositeOver(halfBlack, white)
	r, g, b, a := comp.Components()
	if math.Abs(r-0.5) > 0.01 || math.Abs(g-0.5) > 0.01 || math.Abs(b-0.5) > 0.01 || math.Abs(a-1) > 0.001 {
		t.Fatalf("colorCompositeOver(halfBlack, white) = (%v,%v,%v,%v), want ~(0.5,0.5,0.5,1)", r, g, b, a)
	}
	if got := colorCompositeOver(core.Transparent, core.Transparent); got != core.Transparent {
		t.Fatalf("colorCompositeOver(transparent, transparent) = %#x, want core.Transparent", got)
	}

	if got := colorBestInk(black); got != white {
		t.Fatalf("colorBestInk(black) = %#x, want white %#x", got, white)
	}
	if got := colorBestInk(white); got != core.RGB(0x111827) {
		t.Fatalf("colorBestInk(white) = %#x, want #111827", got)
	}

	lifted := ensureContrast(core.RGB(0x777777), core.RGB(0x666666), 4.5)
	if ratio := colorContrastRatio(lifted, core.RGB(0x666666)); ratio < 4.5 {
		t.Fatalf("ensureContrast ratio = %.2f, want >= 4.5", ratio)
	}
}

func TestColorParseOpacity(t *testing.T) {
	cases := []struct {
		raw  string
		want float64
		ok   bool
	}{
		{"50", 0.5, true},
		{"0", 0, true},
		{"125", 1, true},
		{"[0.5]", 0.5, true},
		{"[50%]", 0.5, true},
		{"[150%]", 1, true},
		{"[-0.1]", 0, false},
		{"[bad]", 0, false},
		{"[50", 0, false},
		{"", 0, false},
	}
	for _, tc := range cases {
		got, ok := colorParseOpacity(tc.raw)
		if ok != tc.ok || (ok && math.Abs(got-tc.want) > 1e-6) {
			t.Fatalf("colorParseOpacity(%q) = (%v, %v), want (%v, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestColorParseCSSAndResolveToken(t *testing.T) {
	vars, err := flowfile.ParseVariables([]byte(`
variables:
  brand:
    light: "#10b981"
    dark: "#34d399"
`))
	if err != nil {
		t.Fatalf("ParseVariables: %v", err)
	}

	// Hex 3/4/6/8
	hexCases := []struct {
		in   string
		want core.Color
	}{
		{"#f0a", 0xff00aaff},
		{"#f0a8", 0xff00aa88},
		{"#112233", 0x112233ff},
		{"#11223380", 0x11223380},
	}
	for _, tc := range hexCases {
		got, cur, ok := colorParseCSS(tc.in, nil, nil, false, nil)
		if !ok || cur || got != tc.want {
			t.Fatalf("colorParseCSS(%q) = (%#x, cur=%v, ok=%v), want %#x", tc.in, got, cur, ok, tc.want)
		}
	}

	// rgb/rgba and hsl/hsla
	if got, _, ok := colorParseCSS("rgb(255,0,0)", nil, nil, false, nil); !ok || got != 0xff0000ff {
		t.Fatalf("colorParseCSS(rgb) = (%#x, %v), want 0xff0000ff", got, ok)
	}
	if got, _, ok := colorParseCSS("rgba(0,0,255,0.5)", nil, nil, false, nil); !ok || (got&0xffffff00) != 0x0000ff00 || (got&0xff) < 127 || (got&0xff) > 128 {
		t.Fatalf("colorParseCSS(rgba) = (%#x, %v)", got, ok)
	}
	if got, _, ok := colorParseCSS("hsl(120,100%,50%)", nil, nil, false, nil); !ok || got != 0x00ff00ff {
		t.Fatalf("colorParseCSS(hsl) = (%#x, %v), want 0x00ff00ff", got, ok)
	}
	if got, _, ok := colorParseCSS("hsla(0,100%,50%,0.5)", nil, nil, false, nil); !ok || (got&0xffffff00) != 0xff000000 || (got&0xff) < 127 || (got&0xff) > 128 {
		t.Fatalf("colorParseCSS(hsla) = (%#x, %v)", got, ok)
	}

	// var(--token) in light and dark modes
	if got, _, ok := colorParseCSS("var(--brand)", vars, nil, false, nil); !ok || got != 0x10b981ff {
		t.Fatalf("colorParseCSS(var(--brand) light) = (%#x, %v), want 0x10b981ff", got, ok)
	}
	if got, _, ok := colorParseCSS("var(--brand)", vars, nil, true, nil); !ok || got != 0x34d399ff {
		t.Fatalf("colorParseCSS(var(--brand) dark) = (%#x, %v), want 0x34d399ff", got, ok)
	}
	if _, cur, ok := colorParseCSS("currentColor", nil, nil, false, nil); !ok || !cur {
		t.Fatalf("colorParseCSS(currentColor) = (cur=%v, ok=%v), want (true, true)", cur, ok)
	}

	// colorResolveToken with opacity modifiers
	if got, _, ok := colorResolveToken("blue-500/50", vars, nil, false, nil); !ok || (got&0xffffff00) != 0x2b7fff00 || (got&0xff) != 128 {
		t.Fatalf("colorResolveToken(blue-500/50) = (%#x, %v)", got, ok)
	}
	if got, _, ok := colorResolveToken("blue-500/[0.5]", vars, nil, false, nil); !ok || (got&0xff) != 128 {
		t.Fatalf("colorResolveToken(blue-500/[0.5]) = (%#x, %v)", got, ok)
	}
	if got, _, ok := colorResolveToken("blue-500/[50%]", vars, nil, false, nil); !ok || (got&0xff) != 128 {
		t.Fatalf("colorResolveToken(blue-500/[50%%]) = (%#x, %v)", got, ok)
	}
	if got, _, ok := colorResolveToken("(--brand)", vars, nil, true, nil); !ok || got != 0x34d399ff {
		t.Fatalf("colorResolveToken((--brand) dark) = (%#x, %v), want 0x34d399ff", got, ok)
	}
	if _, cur, ok := colorResolveToken("current", vars, nil, false, nil); !ok || !cur {
		t.Fatalf("colorResolveToken(current) = (cur=%v, ok=%v), want (true, true)", cur, ok)
	}
	if got := colorFormatCSS(core.Transparent); got != "rgba(0,0,0,0)" {
		t.Fatalf("colorFormatCSS(transparent) = %q", got)
	}
	if got := colorFormatCSS(core.RGB(0x10b981)); got != "#10b981" {
		t.Fatalf("colorFormatCSS(#10b981) = %q", got)
	}
}
