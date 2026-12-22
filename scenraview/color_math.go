package scenraview

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// clampF clamps v into [lo, hi]. If v is NaN, lo is returned.
func clampF(v, lo, hi float64) float64 {
	if math.IsNaN(v) || v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// colorFromFlow converts a flowfile.Color to core.Color, preserving explicit
// transparency as core.Transparent rather than zero (unset).
func colorFromFlow(c flowfile.Color) core.Color {
	v := c.RGBA()
	if v&0xff == 0 {
		return core.Transparent
	}
	return core.Color(v)
}

// colorToFlow converts a core.Color to flowfile.Color.
func colorToFlow(c core.Color) flowfile.Color {
	if c == core.Transparent {
		return flowfile.Color{}
	}
	return flowfile.Color{
		R: float64((c>>24)&0xff) / 255.0,
		G: float64((c>>16)&0xff) / 255.0,
		B: float64((c>>8)&0xff) / 255.0,
		A: float64(c&0xff) / 255.0,
	}
}

// srgbToLinearChannel linearizes a single normalized sRGB channel in [0, 1].
func srgbToLinearChannel(c float64) float64 {
	c = clampF(c, 0, 1)
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// colorLuminance computes WCAG 2.x relative luminance for c.
func colorLuminance(c core.Color) float64 {
	r, g, b, _ := c.Components()
	return 0.2126*srgbToLinearChannel(r) + 0.7152*srgbToLinearChannel(g) + 0.0722*srgbToLinearChannel(b)
}

// colorContrastRatio computes the WCAG contrast ratio between a and b in [1, 21].
func colorContrastRatio(a, b core.Color) float64 {
	l1, l2 := colorLuminance(a), colorLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// colorCompositeOver composites fg over bg using Porter-Duff source-over alpha
// blending, supporting translucent bg colors as well as opaque ones.
func colorCompositeOver(fg, bg core.Color) core.Color {
	f := colorToFlow(fg)
	b := colorToFlow(bg)
	a := f.A + b.A*(1-f.A)
	if a <= 0 {
		return core.Transparent
	}
	return colorFromFlow(flowfile.Color{
		R: (f.R*f.A + b.R*b.A*(1-f.A)) / a,
		G: (f.G*f.A + b.G*b.A*(1-f.A)) / a,
		B: (f.B*f.A + b.B*b.A*(1-f.A)) / a,
		A: a,
	})
}

// colorScaleAlpha multiplies c's alpha by f clamped to [0, 1].
func colorScaleAlpha(c core.Color, f float64) core.Color {
	f = clampF(f, 0, 1)
	if f >= 1 {
		return c
	}
	if f <= 0 || c == core.Transparent || c&0xff == 0 {
		return core.Transparent
	}
	out := c.Faded(float32(f))
	if out == 0 || out&0xff == 0 {
		return core.Transparent
	}
	return out
}

// colorBestInk picks #ffffff or #111827 based on which achieves the higher WCAG
// contrast ratio against opaque bg. Ties choose #ffffff.
func colorBestInk(bg core.Color) core.Color {
	bgOp := opaqueColor(bg)
	light := core.RGB(0xffffff)
	darkInk := core.RGB(0x111827)
	if colorContrastRatio(light, bgOp) >= colorContrastRatio(darkInk, bgOp) {
		return light
	}
	return darkInk
}

// ensureContrast mixes fg toward pure black or white until its WCAG contrast
// ratio against bg reaches minRatio.
func ensureContrast(fg, bg core.Color, minRatio float64) core.Color {
	fg = opaqueColor(fg)
	bg = opaqueColor(bg)
	if colorContrastRatio(fg, bg) >= minRatio {
		return fg
	}
	target := core.RGB(0x000000)
	if bg.Dark() {
		target = core.RGB(0xffffff)
	}
	for i := 1; i <= 10; i++ {
		cand := ui.Mix(fg, target, float32(i)/10)
		if colorContrastRatio(cand, bg) >= minRatio {
			return cand
		}
	}
	return target
}

// colorLookupTailwind resolves a Tailwind v4 palette color name directly from
// flowfile's generated palette table (including white, black and transparent).
func colorLookupTailwind(name string) (core.Color, bool) {
	fc, ok := flowfile.LookupTailwindColor(name)
	if !ok {
		return 0, false
	}
	return colorFromFlow(fc), true
}

// colorParseOpacity parses a Tailwind opacity modifier such as "50", "[0.5]",
// or "[50%]" into a unit alpha in [0, 1].
func colorParseOpacity(raw string) (float64, bool) {
	if inner, ok := svgArbitrary(raw); ok {
		inner = strings.TrimSpace(inner)
		if inner == "" {
			return 0, false
		}
		if pct, isPct := strings.CutSuffix(inner, "%"); isPct {
			n, err := strconv.ParseFloat(strings.TrimSpace(pct), 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
				return 0, false
			}
			return clampF(n/100, 0, 1), true
		}
		n, err := strconv.ParseFloat(inner, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return 0, false
		}
		return clampF(n, 0, 1), true
	}
	if strings.ContainsAny(raw, "[]") || raw == "" {
		return 0, false
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0, false
	}
	return clampF(n/100, 0, 1), true
}

// colorParseCSS parses a CSS color expression (hex 3/4/6/8, rgb/rgba, hsl/hsla,
// oklab/oklch, color-mix, named CSS color, transparent, currentColor) with
// optional var(--token) substitution resolved in the active modes.
func colorParseCSS(raw string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (color core.Color, isCurrent bool, ok bool) {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "color:"))
	if s == "" || strings.HasPrefix(s, "length:") || strings.HasPrefix(s, "number:") {
		return 0, false, false
	}
	s = svgUnescapeArbitrary(s)
	if strings.Contains(s, "var(") {
		theme := svgThemeOrDefault(base)
		s = svgResolveVarsWith(s, svgNewVarLookup(vars, modes, dark, theme))
		if strings.Contains(s, "var(") {
			return 0, false, false
		}
	}
	cv, err := core.ParseColorValue(s)
	if err != nil {
		return 0, false, false
	}
	if cv.Deferred.IsSet() {
		return 0, true, true
	}
	c := cv.Color
	if c == 0 {
		c = core.Transparent
	}
	return c, false, true
}

// colorResolveToken resolves a Tailwind color operand (such as blue-500/50,
// primary/[0.2], [#C8FF2E8C], [rgba(0,0,0,0.4)], [var(--brand)], (--accent),
// or current) in the active modes and appearance.
func colorResolveToken(raw string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (color core.Color, isCurrent bool, ok bool) {
	name, mod, hasMod := svgCutModifier(raw)
	alpha := 1.0
	if hasMod {
		a, valid := colorParseOpacity(mod)
		if !valid {
			return 0, false, false
		}
		alpha = a
	}
	if name == "current" {
		return 0, true, true
	}
	theme := svgThemeOrDefault(base)
	pal := &theme.Light
	if dark {
		pal = &theme.Dark
	}
	if inner, isArb := svgArbitrary(name); isArb {
		c, cur, valid := colorParseCSS(inner, vars, modes, dark, theme)
		if !valid {
			return 0, false, false
		}
		if cur {
			return 0, true, true
		}
		if hasMod {
			c = colorScaleAlpha(c, alpha)
		}
		return c, false, true
	}
	if inner, isVar := strings.CutPrefix(name, "(--"); isVar && strings.HasSuffix(inner, ")") {
		varName := strings.TrimPrefix(strings.TrimSuffix(inner, ")"), "color:")
		return colorLookupNamed(varName, hasMod, alpha, vars, modes, dark, theme, pal)
	}
	if c, hit := colorLookupTailwind(name); hit {
		if hasMod {
			c = colorScaleAlpha(c, alpha)
		}
		return c, false, true
	}
	return colorLookupNamed(name, hasMod, alpha, vars, modes, dark, theme, pal)
}

func colorLookupNamed(name string, hasMod bool, alpha float64, vars *flowfile.Variables, modes []string, dark bool, theme *core.Theme, pal *core.Palette) (core.Color, bool, bool) {
	if name == "" {
		return 0, false, false
	}
	if vars != nil && vars.Has(name) {
		r := vars.Resolve(svgActiveModes(modes, dark), svgThemeLookup(theme, dark))
		if v, ok := r.Values[name]; ok && v.Kind == flowfile.ColorValue {
			c := colorFromFlow(v.Color)
			if hasMod {
				c = colorScaleAlpha(c, alpha)
			}
			return c, false, true
		}
	}
	if c, ok := svgPaletteColor(pal, name); ok {
		if hasMod {
			c = colorScaleAlpha(c, alpha)
		}
		return c, false, true
	}
	return 0, false, false
}

// colorFormatCSS formats c as #rrggbb (opaque) or rgba(r,g,b,a) (translucent).
func colorFormatCSS(c core.Color) string {
	if c == core.Transparent || c&0xff == 0 {
		return "rgba(0,0,0,0)"
	}
	r, g, b, a := c>>24&0xff, c>>16&0xff, c>>8&0xff, c&0xff
	if a == 0xff {
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	alpha := math.Round(float64(a)/255*1000) / 1000
	return fmt.Sprintf("rgba(%d,%d,%d,%s)", r, g, b, strconv.FormatFloat(alpha, 'f', -1, 64))
}
