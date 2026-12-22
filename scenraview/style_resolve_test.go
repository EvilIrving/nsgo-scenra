package scenraview

import (
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestSplitClassVariantTokens(t *testing.T) {
	variants, util := splitClassVariantTokens("lg:dark:hover:bg-[url(https://a.test:8080/x.png)]")
	if !slices.Equal(variants, []string{"lg", "dark", "hover"}) {
		t.Fatalf("variants = %v, want [lg dark hover]", variants)
	}
	if util != "bg-[url(https://a.test:8080/x.png)]" {
		t.Fatalf("util = %q", util)
	}
}

func TestResolveNodeStyleDisplayCascade(t *testing.T) {
	if st := resolveNodeStyle("hidden lg:flex", nil, nil, false, nil, 390); !st.DisplayHidden {
		t.Fatal("hidden lg:flex at 390 should be hidden")
	}
	if st := resolveNodeStyle("hidden lg:flex", nil, nil, false, nil, 1280); st.DisplayHidden {
		t.Fatal("hidden lg:flex at 1280 should be visible")
	}
	if st := resolveNodeStyle("hidden p-2 flex", nil, nil, false, nil, 390); st.DisplayHidden {
		t.Fatal("hidden p-2 flex should be visible")
	}
	if st := resolveNodeStyle("flex dark:hidden", nil, nil, false, nil, 390); st.DisplayHidden {
		t.Fatal("flex dark:hidden in light mode should be visible")
	}
	if st := resolveNodeStyle("flex dark:hidden", nil, nil, true, nil, 390); !st.DisplayHidden {
		t.Fatal("flex dark:hidden in dark mode should be hidden")
	}
	if st := resolveNodeStyle("!flex dark:hidden", nil, nil, true, nil, 390); st.DisplayHidden {
		t.Fatal("!flex dark:hidden in dark mode should remain visible")
	}
}

func TestResolveNodeStyleBoxAndTypography(t *testing.T) {
	cls := "rounded-t-lg rounded-br-[6px] p-4 px-2 pt-[10px] pb-0 border border-dashed border-red-500 border-t-2 opacity-50 " +
		"bg-blue-500/50 dark:bg-slate-900 text-lg font-mono font-bold italic uppercase text-center leading-tight " +
		"text-[#112233] ring-2 ring-inset ring-emerald-500/50 truncate line-clamp-2 backdrop-blur-lg " +
		"squircle stroke-outside noise-md"

	light := resolveNodeStyle(cls, nil, nil, false, nil, 390)
	if light.Radii != [4]float64{8, 8, 6, 0} {
		t.Fatalf("Radii = %v, want [8 8 6 0]", light.Radii)
	}
	if light.Padding != [4]float64{10, 8, 0, 8} {
		t.Fatalf("Padding = %v, want [10 8 0 8]", light.Padding)
	}
	if light.BorderWidths != [4]float64{2, 1, 1, 1} || !light.BorderDashed || !light.HasBorderColor || light.BorderColor != 0xfb2c36ff {
		t.Fatalf("Border = (w=%v dashed=%v col=%#x ok=%v)", light.BorderWidths, light.BorderDashed, light.BorderColor, light.HasBorderColor)
	}
	if !light.HasOpacity || math.Abs(light.Opacity-0.5) > 1e-6 {
		t.Fatalf("Opacity = (%v, %v), want (0.5, true)", light.Opacity, light.HasOpacity)
	}
	if !light.HasBackground || (light.Background&0xffffff00) != 0x2b7fff00 || (light.Background&0xff) != 128 {
		t.Fatalf("light Background = (%#x, %v)", light.Background, light.HasBackground)
	}
	if !light.HasFontFamily || light.FontFamily != core.FontMonospace {
		t.Fatalf("FontFamily = (%q, %v), want monospace", light.FontFamily, light.HasFontFamily)
	}
	if !light.HasFontSize || light.FontSizePt != 18 {
		t.Fatalf("FontSizePt = (%v, %v), want (18, true)", light.FontSizePt, light.HasFontSize)
	}
	if !light.HasFontWeight || light.FontWeight != core.FontWeightBold {
		t.Fatalf("FontWeight = (%v, %v), want bold", light.FontWeight, light.HasFontWeight)
	}
	if !light.HasItalic || !light.Italic {
		t.Fatalf("Italic = (%v, %v), want (true, true)", light.Italic, light.HasItalic)
	}
	if !light.HasTextTransform || light.TextTransform != "uppercase" {
		t.Fatalf("TextTransform = (%q, %v), want uppercase", light.TextTransform, light.HasTextTransform)
	}
	if !light.HasTextAlign || light.TextAlign != core.TextAlignCenter {
		t.Fatalf("TextAlign = (%v, %v), want center", light.TextAlign, light.HasTextAlign)
	}
	if !light.HasLineHeight || math.Abs(light.LineHeight-22.5) > 1e-6 {
		t.Fatalf("LineHeight = (%v, %v), want 22.5", light.LineHeight, light.HasLineHeight)
	}
	if !light.HasColor || light.Color != 0x112233ff {
		t.Fatalf("Color = (%#x, %v), want 0x112233ff", light.Color, light.HasColor)
	}
	if !light.Ring.Set || light.Ring.Width != 2 || !light.Ring.Inset || (light.Ring.Color&0xffffff00) != 0x00bc7d00 {
		t.Fatalf("Ring = %+v", light.Ring)
	}
	if !light.WhiteSpaceNoWrap || !light.Truncate || !light.OverflowHidden || light.MaxLines != 2 {
		t.Fatalf("truncation = (nowrap=%v truncate=%v overflow=%v maxLines=%d)", light.WhiteSpaceNoWrap, light.Truncate, light.OverflowHidden, light.MaxLines)
	}
	if !light.HasBackdropBlur || light.BackdropBlurPx != 16 {
		t.Fatalf("BackdropBlur = (%v, %v), want (16, true)", light.BackdropBlurPx, light.HasBackdropBlur)
	}
	if !light.Ext.Squircle || light.Ext.StrokeAlign != "outside" || math.Abs(light.Ext.Noise-noiseMedium) > 1e-6 {
		t.Fatalf("Ext = %+v", light.Ext)
	}

	dark := resolveNodeStyle(cls, nil, nil, true, nil, 390)
	if !dark.HasBackground || dark.Background != 0x0f172bff {
		t.Fatalf("dark Background = (%#x, %v), want slate-900 0x0f172bff", dark.Background, dark.HasBackground)
	}
}

func TestResolveNodeStyleShadowsGradientsAndGlass(t *testing.T) {
	vars, err := flowfile.ParseVariables([]byte("variables:\n  brand: \"#10b981\"\n"))
	if err != nil {
		t.Fatalf("ParseVariables: %v", err)
	}

	std := resolveNodeStyle("shadow-md shadow-blue-500/50", vars, nil, false, nil, 390)
	if len(std.Shadows) != 2 || (std.Shadows[0].Color&0xffffff00) != 0x2b7fff00 {
		t.Fatalf("std Shadows = %+v", std.Shadows)
	}

	glow := resolveNodeStyle("shadow-lg glow-emerald-500/60", vars, nil, false, nil, 390)
	if len(glow.Shadows) != 2 || glow.Shadows[0].Blur != 12 || (glow.Shadows[0].Color&0xffffff00) != 0x00bc7d00 {
		t.Fatalf("glow Shadows = %+v", glow.Shadows)
	}

	grad := resolveNodeStyle("bg-linear-to-r from-blue-500 to-emerald-500", vars, nil, false, nil, 390)
	if !grad.HasGradient || len(grad.Gradients) != 1 || len(grad.Gradients[0].Stops) != 2 {
		t.Fatalf("grad = (has=%v, grads=%+v)", grad.HasGradient, grad.Gradients)
	}

	arbGrad := resolveNodeStyle("bg-[linear-gradient(90deg,var(--brand),#000000)]", vars, nil, false, nil, 390)
	if !arbGrad.HasGradient || len(arbGrad.Gradients) != 1 {
		t.Fatalf("arbGrad = (has=%v, grads=%+v)", arbGrad.HasGradient, arbGrad.Gradients)
	}

	cleared := resolveNodeStyle("bg-linear-to-r from-blue-500 to-emerald-500 bg-none", vars, nil, false, nil, 390)
	if cleared.HasGradient || len(cleared.Gradients) != 0 {
		t.Fatalf("cleared gradient = (has=%v, grads=%+v)", cleared.HasGradient, cleared.Gradients)
	}

	if g, ok := resolveGlassAttr("regular interactive"); !ok || g != "regular" {
		t.Fatalf("resolveGlassAttr(regular interactive) = (%q, %v)", g, ok)
	}
	if g, ok := resolveGlassAttr("clear"); !ok || g != "clear" {
		t.Fatalf("resolveGlassAttr(clear) = (%q, %v)", g, ok)
	}
	if _, ok := resolveGlassAttr("none"); ok {
		t.Fatal("resolveGlassAttr(none) = true, want false")
	}
}
