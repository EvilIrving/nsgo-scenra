package scenraview

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestGlowExtractShadowsArbitraryAndMultiLayer(t *testing.T) {
	vars := parseTestVars(t, `modes:
  brand: [coffee, tea]
variables:
  lime:
    light: "#84cc16"
    dark: "#c8ff2e"
  hairline:
    light: "#e5e5e5"
    dark: "#333333"
`)

	// Fast path keeps standard Tailwind shadows untouched.
	sh, rest := glowExtractShadows("p-4 rounded-xl bg-card shadow-md", vars, nil, false, nil)
	if sh != nil || rest != "p-4 rounded-xl bg-card shadow-md" {
		t.Fatalf("standard shadow changed: sh=%+v rest=%q", sh, rest)
	}

	// 8-digit hex shadow.
	sh, rest = glowExtractShadows("rounded-full shadow-[0_0_27px_#C8FF2E8C] bg-black", vars, nil, false, nil)
	if len(sh) != 1 || sh[0].Blur != 27 || sh[0].Color != core.Color(0xc8ff2e8c) || sh[0].Offset != (core.Point{}) {
		t.Fatalf("hex8 shadow = %+v", sh)
	}
	if rest != "rounded-full bg-black" {
		t.Fatalf("hex8 rest = %q", rest)
	}

	// rgba() shadow.
	sh, rest = glowExtractShadows("shadow-[0_0_27px_rgba(200,255,46,0.55)] p-2", vars, nil, false, nil)
	if len(sh) != 1 || sh[0].Blur != 27 || sh[0].Color != core.RGBA(0xc8ff2e, 0.55) {
		t.Fatalf("rgba shadow = %+v", sh)
	}
	if rest != "p-2" {
		t.Fatalf("rgba rest = %q", rest)
	}

	// var(--token) shadow follows light/dark mode.
	sh, rest = glowExtractShadows("shadow-[0_4px_16px_0_var(--lime)]", vars, nil, false, nil)
	if len(sh) != 1 || sh[0].Offset != (core.Point{X: 0, Y: 4}) || sh[0].Blur != 16 || sh[0].Spread != 0 || sh[0].Color != core.RGB(0x84cc16) {
		t.Fatalf("light var shadow = %+v", sh)
	}
	sh, _ = glowExtractShadows("shadow-[0_4px_16px_0_var(--lime)]", vars, nil, true, nil)
	if len(sh) != 1 || sh[0].Color != core.RGB(0xc8ff2e) {
		t.Fatalf("dark var shadow = %+v", sh)
	}

	// Comma-separated multi-layer shadow.
	sh, rest = glowExtractShadows("shadow-[0_0_12px_#c8ff2e80,0_0_27px_rgba(200,255,46,0.25)]", vars, nil, false, nil)
	if len(sh) != 2 || sh[0].Blur != 12 || sh[0].Color != core.Color(0xc8ff2e80) || sh[1].Blur != 27 || sh[1].Color != core.RGBA(0xc8ff2e, 0.25) {
		t.Fatalf("multi-layer shadow = %+v", sh)
	}
	if rest != "" {
		t.Fatalf("multi-layer rest = %q", rest)
	}

	// Opacity modifier on arbitrary shadow.
	sh, _ = glowExtractShadows("shadow-[0_0_20px_#c8ff2e]/50", vars, nil, false, nil)
	if len(sh) != 1 || sh[0].Color != core.RGB(0xc8ff2e).Faded(0.5) {
		t.Fatalf("opacity shadow = %+v", sh)
	}

	// glow-<color>/<opacity> produces a 2-layer bloom.
	sh, rest = glowExtractShadows("rounded-2xl glow-lime/55 p-4", vars, nil, true, nil)
	wantInner := core.RGB(0xc8ff2e).Faded(0.55)
	if len(sh) != 2 || sh[0].Blur != 12 || sh[0].Color != wantInner || sh[1].Blur != 27 || sh[1].Color != wantInner.Faded(0.55) {
		t.Fatalf("glow-lime/55 = %+v", sh)
	}
	if rest != "rounded-2xl p-4" {
		t.Fatalf("glow-lime/55 rest = %q", rest)
	}

	// Unknown var leaves token in rest so unknownClasses still reports it.
	sh, rest = glowExtractShadows("shadow-[0_4px_16px_0_var(--missing)]", vars, nil, false, nil)
	if sh != nil || rest != "shadow-[0_4px_16px_0_var(--missing)]" {
		t.Fatalf("missing var shadow = %+v rest=%q", sh, rest)
	}
}

func TestGlowExtractShadowsDarkAndInsetOverrides(t *testing.T) {
	vars := parseTestVars(t, `variables:
  hairline:
    light: "#e5e5e5"
    dark: "#333333"
`)

	// dark: arbitrary shadow activates only in dark mode; standard shadow-sm remains in light mode.
	cls := "rounded-xl shadow-sm dark:shadow-[0_0_27px_#C8FF2E8C]"
	sh, rest := glowExtractShadows(cls, vars, nil, false, nil)
	if sh != nil || rest != "rounded-xl shadow-sm" {
		t.Fatalf("light override = %+v rest=%q", sh, rest)
	}
	sh, rest = glowExtractShadows(cls, vars, nil, true, nil)
	if len(sh) != 1 || sh[0].Color != core.Color(0xc8ff2e8c) || rest != "rounded-xl" {
		t.Fatalf("dark override = %+v rest=%q", sh, rest)
	}

	// dark:shadow-sm overrides a base arbitrary shadow in dark mode.
	cls2 := "shadow-[0_0_27px_#C8FF2E8C] dark:shadow-sm"
	sh, rest = glowExtractShadows(cls2, vars, nil, false, nil)
	if len(sh) != 1 || sh[0].Color != core.Color(0xc8ff2e8c) {
		t.Fatalf("light base arbitrary = %+v", sh)
	}
	sh, rest = glowExtractShadows(cls2, vars, nil, true, nil)
	if sh != nil || rest != "dark:shadow-sm" {
		t.Fatalf("dark standard override = %+v rest=%q", sh, rest)
	}

	// Sibling inset-shadow-[...] merges before outer glow so Style.Shadows keeps both.
	cls3 := "shadow-[0_0_27px_#C8FF2E8C] inset-shadow-[0_1px_0_#ffffff]"
	sh, rest = glowExtractShadows(cls3, vars, nil, false, nil)
	if len(sh) != 2 || !sh[0].Inset || sh[0].Color != core.RGB(0xffffff) || sh[1].Inset || sh[1].Color != core.Color(0xc8ff2e8c) {
		t.Fatalf("merged inset+outer = %+v", sh)
	}
	if rest != "" {
		t.Fatalf("merged rest = %q", rest)
	}

	// var-bearing inset-shadow-[...] extracts even without an outer glow.
	sh, rest = glowExtractShadows("inset-shadow-[0_1px_0_var(--hairline)]", vars, nil, true, nil)
	if len(sh) != 1 || !sh[0].Inset || sh[0].Color != core.RGB(0x333333) || rest != "" {
		t.Fatalf("var inset = %+v rest=%q", sh, rest)
	}

	// Non-dark state variants stay untouched in rest.
	sh, rest = glowExtractShadows("hover:shadow-[0_0_27px_#C8FF2E8C]", vars, nil, true, nil)
	if sh != nil || rest != "hover:shadow-[0_0_27px_#C8FF2E8C]" {
		t.Fatalf("hover variant = %+v rest=%q", sh, rest)
	}
}

func TestGlowKnownClass(t *testing.T) {
	vars := parseTestVars(t, `variables:
  lime: "#c8ff2e"
`)
	known := []string{
		"shadow-[0_0_27px_#C8FF2E8C]",
		"shadow-[0_0_27px_rgba(200,255,46,0.55)]",
		"shadow-[0_4px_16px_0_var(--lime)]",
		"dark:shadow-[0_0_12px_#c8ff2e80,0_0_27px_#c8ff2e40]",
		"inset-shadow-[0_1px_0_var(--lime)]",
		"glow-lime",
		"glow-lime/55",
		"dark:glow-warning/40",
		"glow-orange-500",
		"glow-[#C8FF2E8C]",
		"glow-(--lime)/55",
		"glow-none",
	}
	for _, cls := range known {
		if !glowKnownClass(cls, vars) {
			t.Errorf("glowKnownClass(%q) = false, want true", cls)
		}
	}

	unknown := []string{
		"glow-bogus",
		"shadow-[not_a_shadow]",
		"shadow-[0_4px_16px_0_var(--missing)]",
		"shadow-lime-400/50",
		"bg-lime",
	}
	for _, cls := range unknown {
		if glowKnownClass(cls, vars) {
			t.Errorf("glowKnownClass(%q) = true, want false", cls)
		}
	}
}
