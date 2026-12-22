package scenraview

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func parseTestVars(t *testing.T, yaml string) *flowfile.Variables {
	t.Helper()
	v, err := flowfile.ParseVariables([]byte(yaml))
	if err != nil {
		t.Fatalf("ParseVariables: %v", err)
	}
	return v
}

func TestSVGResolveVarsFastPathAndModes(t *testing.T) {
	plain := `<svg viewBox="0 0 24 24"><rect width="24" height="24" fill="#112233"/></svg>`
	if got := svgResolveVars(plain, nil, nil, false, nil); got != plain {
		t.Fatalf("fast path changed markup: %q", got)
	}

	vars := parseTestVars(t, `modes:
  brand: [coffee, tea]
variables:
  lime:
    light: "#84cc16"
    dark: "#c8ff2e"
  accent-soft:
    coffee: "rgba(217, 119, 6, 0.55)"
    tea: "rgba(22, 163, 74, 0.4)"
  stroke-w: 3px
  heat-3: "#22c55e"
`)

	raw := `<svg viewBox="0 0 100 40">
  <defs>
    <linearGradient id="g">
      <stop offset="0%" stop-color="var(--lime)"/>
      <stop offset="100%" stop-color="var(--accent-soft)"/>
    </linearGradient>
  </defs>
  <rect x="0" y="0" width="100" height="40" fill="url(#g)" stroke="var(--text-muted)" stroke-width="var(--stroke-w, 1px)"/>
  <rect x="2" y="2" width="10" height="10" fill="var(--heat-3)"/>
  <rect x="14" y="2" width="10" height="10" fill="var(--missing, var(--primary, #fff))"/>
  <rect x="26" y="2" width="10" height="10" fill="var(--still-missing)"/>
  <rect x="38" y="2" width="10" height="10" fill="var(--missing-rgb, rgba(10, 20, 30, 0.5))"/>
  <rect x="50" y="2" width="10" height="10" fill="myvar(--lime)"/>
</svg>`

	light := svgResolveVars(raw, vars, []string{"coffee"}, false, nil)
	for _, want := range []string{
		`stop-color="#84cc16"`,
		`stop-color="rgba(217,119,6,0.55)"`,
		`stroke-width="3px"`,
		`fill="#22c55e"`,
		`fill="#171717"`,
		`fill="var(--still-missing)"`,
		`fill="rgba(10, 20, 30, 0.5)"`,
		`fill="myvar(--lime)"`,
	} {
		if !strings.Contains(light, want) {
			t.Errorf("light SVG missing %q:\n%s", want, light)
		}
	}
	wantMutedLight := colorFormatCSS(core.DefaultTheme().Light.TextMuted)
	if !strings.Contains(light, `stroke="`+wantMutedLight+`"`) {
		t.Errorf("light SVG missing text-muted stroke %q:\n%s", wantMutedLight, light)
	}

	dark := svgResolveVars(raw, vars, []string{"tea"}, true, nil)
	for _, want := range []string{
		`stop-color="#c8ff2e"`,
		`stop-color="rgba(22,163,74,0.4)"`,
		`fill="#e5e5e5"`,
	} {
		if !strings.Contains(dark, want) {
			t.Errorf("dark SVG missing %q:\n%s", want, dark)
		}
	}
	wantMutedDark := colorFormatCSS(core.DefaultTheme().Dark.TextMuted)
	if !strings.Contains(dark, `stroke="`+wantMutedDark+`"`) {
		t.Errorf("dark SVG missing text-muted stroke %q:\n%s", wantMutedDark, dark)
	}

	if _, err := core.ParseSVG([]byte(strings.ReplaceAll(light, `fill="var(--still-missing)"`, `fill="#000"`))); err != nil {
		t.Fatalf("resolved SVG failed core.ParseSVG: %v", err)
	}
}

func TestSVGResolveVarsNestedFallbackAndCustomTheme(t *testing.T) {
	base := core.DefaultTheme().Clone()
	base.Light.SetColor("card", core.RGB(0xfefefe))
	base.Dark.SetColor("card", core.RGB(0x111111))
	base.Tokens = map[string]string{"chart-radius": "6px"}

	raw := `<rect fill="var(--nope, var(--card, #000))" rx="var(--chart-radius)"/>`
	if got := svgResolveVars(raw, nil, nil, false, base); got != `<rect fill="#fefefe" rx="6px"/>` {
		t.Fatalf("light = %q", got)
	}
	if got := svgResolveVars(raw, nil, nil, true, base); got != `<rect fill="#111111" rx="6px"/>` {
		t.Fatalf("dark = %q", got)
	}
}

func TestSVGApplyIconFillOnLucideFlame(t *testing.T) {
	flame := lucide.Flame()
	base := core.DefaultTheme()

	// Unfilled and fill-none return the original shared pointer untouched.
	if got := svgApplyIconFill(flame, "size-6 text-warning", nil, nil, false, base); got != flame {
		t.Fatalf("no fill-* class replaced icon pointer")
	}
	if got := svgApplyIconFill(flame, "size-6 fill-none", nil, nil, false, base); got != flame {
		t.Fatalf("fill-none replaced icon pointer")
	}
	if got := svgApplyIconFill(flame, "size-6 fill-warning dark:fill-none", nil, nil, true, base); got != flame {
		t.Fatalf("dark:fill-none did not disable fill in dark mode")
	}
	if got := svgApplyIconFill(flame, "size-6 hover:fill-warning", nil, nil, false, base); got != flame {
		t.Fatalf("hover:fill-warning should not apply statically")
	}
	if got := svgApplyIconFill(nil, "fill-warning", nil, nil, false, base); got != nil {
		t.Fatalf("nil src returned non-nil")
	}

	// Verify reconstructed XML contains resolved fill and never fill="none".
	wantLight := colorFormatCSS(base.Light.Warning)
	xmlBytes, ok := svgDrawToXML(flame, wantLight)
	if !ok {
		t.Fatal("svgDrawToXML(lucide.Flame()) returned ok=false")
	}
	xmlStr := string(xmlBytes)
	if !strings.Contains(xmlStr, `fill="`+wantLight+`"`) {
		t.Fatalf("flame XML missing fill=%q:\n%s", wantLight, xmlStr)
	}
	if strings.Contains(xmlStr, `fill="none"`) {
		t.Fatalf("flame XML still contains fill=\"none\":\n%s", xmlStr)
	}
	if !strings.Contains(xmlStr, `stroke="currentColor"`) {
		t.Fatalf("flame XML lost stroke=\"currentColor\":\n%s", xmlStr)
	}

	// Light fill-warning produces a real DrawFillColor(base.Light.Warning) + DrawFill op.
	filledLight := svgApplyIconFill(flame, "size-6 fill-warning", nil, nil, false, base)
	if filledLight == nil || filledLight == flame {
		t.Fatal("fill-warning returned original or nil SVG")
	}
	d := core.NewDrawing(nil)
	filledLight.Draw(d, core.Size{Width: 24, Height: 24}, core.RGB(0xffffff))
	hasFill, hasFillColor, hasStrokeCurrent := false, false, false
	for _, op := range d.Ops {
		switch op.Kind {
		case core.DrawFill:
			hasFill = true
		case core.DrawFillColor:
			if op.Color == base.Light.Warning {
				hasFillColor = true
			}
		case core.DrawStrokeColor:
			if op.Color == core.RGB(0xffffff) {
				hasStrokeCurrent = true
			}
		}
	}
	if !hasFill || !hasFillColor || !hasStrokeCurrent {
		t.Fatalf("filled flame ops missing expected paint: fill=%v fillColor=%v strokeCurrent=%v ops=%v",
			hasFill, hasFillColor, hasStrokeCurrent, d.Ops)
	}

	// Dark fill-warning uses dark warning color; dark:fill-orange-500 overrides it.
	filledDark := svgApplyIconFill(flame, "size-6 fill-warning", nil, nil, true, base)
	dd := core.NewDrawing(nil)
	filledDark.Draw(dd, core.Size{Width: 24, Height: 24}, core.RGB(0x111111))
	foundDarkWarning := false
	for _, op := range dd.Ops {
		if op.Kind == core.DrawFillColor && op.Color == base.Dark.Warning {
			foundDarkWarning = true
		}
	}
	if !foundDarkWarning {
		t.Fatalf("dark fill-warning did not emit %#x", base.Dark.Warning)
	}

	vars := parseTestVars(t, `variables:
  brand:
    light: "#16a34a"
    dark: "#c8ff2e"
`)
	if got, ok := svgIconFillColor("fill-brand/50 dark:fill-brand", vars, nil, false, base); !ok || !strings.HasPrefix(got, "rgba(22,163,74,") {
		t.Fatalf("light fill-brand/50 = %q (ok=%v)", got, ok)
	}
	if got, ok := svgIconFillColor("fill-brand/50 dark:fill-brand", vars, nil, true, base); !ok || got != "#c8ff2e" {
		t.Fatalf("dark fill-brand = %q (ok=%v)", got, ok)
	}
	if got, ok := svgIconFillColor("fill-[#C8FF2E8C]", nil, nil, false, base); !ok || !strings.HasPrefix(got, "rgba(200,255,46,") {
		t.Fatalf("arbitrary hex8 fill = %q (ok=%v)", got, ok)
	}
	if got, ok := svgIconFillColor("fill-(--brand)", vars, nil, true, base); !ok || got != "#c8ff2e" {
		t.Fatalf("fill-(--brand) = %q (ok=%v)", got, ok)
	}
	if got, ok := svgIconFillColor("fill-current text-warning", nil, nil, false, base); !ok || got != "currentColor" {
		t.Fatalf("fill-current = %q (ok=%v)", got, ok)
	}
	if got, ok := svgIconFillColor("fill-orange-500", nil, nil, false, base); !ok || got != "#ff6900" {
		t.Fatalf("fill-orange-500 = %q (ok=%v)", got, ok)
	}
}
