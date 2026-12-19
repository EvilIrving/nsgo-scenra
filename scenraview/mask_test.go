package scenraview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo/core"
)

func TestMaskGradientMapping(t *testing.T) {
	opaque := core.RGB(0xffffff)
	transparent := core.Transparent

	t.Run("linear directions", func(t *testing.T) {
		cases := []struct {
			mask  string
			angle float32
			pct   float32
		}{
			{"bottom 65%", 0, 65},
			{"top 40%", 180, 40},
			{"left 80%", 90, 80},
			{"right 25%", 270, 25},
		}
		for _, tc := range cases {
			el := flowfile.Element{Kind: "box", Attrs: map[string]string{"mask": tc.mask}}
			g := maskGradient(el)
			if g == nil {
				t.Fatalf("maskGradient(%q) = nil", tc.mask)
			}
			if g.Kind != core.GradientLinear || g.Angle != tc.angle {
				t.Fatalf("maskGradient(%q) = kind %v angle %v, want linear %v", tc.mask, g.Kind, g.Angle, tc.angle)
			}
			if len(g.Stops) != 4 {
				t.Fatalf("maskGradient(%q) stops = %d, want 4", tc.mask, len(g.Stops))
			}
			wantStops := []core.ColorStop{
				{Color: opaque, At: core.Pct(0)},
				{Color: opaque, At: core.Pct(tc.pct)},
				{Color: transparent, At: core.Pct(tc.pct)},
				{Color: transparent, At: core.Pct(100)},
			}
			for i, want := range wantStops {
				if g.Stops[i] != want {
					t.Errorf("maskGradient(%q) stop[%d] = %+v, want %+v", tc.mask, i, g.Stops[i], want)
				}
			}
		}
	})

	t.Run("radial sweep cw and ccw", func(t *testing.T) {
		cw := maskGradient(flowfile.Element{Kind: "box", Attrs: map[string]string{"mask": "sweep-cw 35% from 90deg"}})
		if cw == nil || cw.Kind != core.GradientConic || cw.Angle != 90 {
			t.Fatalf("cw = %+v, want conic angle 90", cw)
		}
		wantCW := []core.ColorStop{
			{Color: opaque, At: core.Pct(0)},
			{Color: opaque, At: core.Pct(35)},
			{Color: transparent, At: core.Pct(35)},
			{Color: transparent, At: core.Pct(100)},
		}
		for i, want := range wantCW {
			if cw.Stops[i] != want {
				t.Errorf("cw stop[%d] = %+v, want %+v", i, cw.Stops[i], want)
			}
		}

		ccw := maskGradient(flowfile.Element{Kind: "box", Attrs: map[string]string{"mask": "sweep-ccw 90deg from 180deg"}})
		if ccw == nil || ccw.Kind != core.GradientConic || ccw.Angle != 180 {
			t.Fatalf("ccw = %+v, want conic angle 180", ccw)
		}
		wantCCW := []core.ColorStop{
			{Color: transparent, At: core.Pct(0)},
			{Color: transparent, At: core.Pct(75)},
			{Color: opaque, At: core.Pct(75)},
			{Color: opaque, At: core.Pct(100)},
		}
		for i, want := range wantCCW {
			if ccw.Stops[i] != want {
				t.Errorf("ccw stop[%d] = %+v, want %+v", i, ccw.Stops[i], want)
			}
		}
	})

	t.Run("boundary values and none", func(t *testing.T) {
		zero := maskGradient(flowfile.Element{Kind: "box", Attrs: map[string]string{"mask": "bottom 0%"}})
		if zero == nil || len(zero.Stops) != 2 || zero.Stops[0].Color != transparent || zero.Stops[1].Color != transparent {
			t.Fatalf("0%% mask = %+v, want all transparent", zero)
		}
		full := maskGradient(flowfile.Element{Kind: "box", Attrs: map[string]string{"mask": "sweep-cw 100%"}})
		if full == nil || len(full.Stops) != 2 || full.Stops[0].Color != opaque || full.Stops[1].Color != opaque {
			t.Fatalf("100%% mask = %+v, want all opaque", full)
		}
		if g := maskGradient(flowfile.Element{Kind: "box", Attrs: map[string]string{"mask": "none"}}); g != nil {
			t.Fatalf("none mask = %+v, want nil", g)
		}
		if g := maskGradient(flowfile.Element{Kind: "box"}); g != nil {
			t.Fatalf("unset mask = %+v, want nil", g)
		}
	})
}

func TestMaskElementRenderingAndComposition(t *testing.T) {
	// Build a real transparent PNG asset to verify composition with rounded-full / overflow-hidden.
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(1, 1, color.NRGBA{R: 220, G: 38, B: 38, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	sel := selection{
		assets: assets{
			"assets/hp-liquid.png": {data: buf.Bytes()},
		},
	}

	// Box with rounded-full, overflow-hidden, glass, and sweep mask.
	boxEl := flowfile.Element{
		Kind: "box",
		Attrs: map[string]string{
			"class": "size-20 rounded-full overflow-hidden bg-black/60",
			"glass": "regular",
			"mask":  "sweep-cw 35%",
		},
	}
	boxNode := elementBody(nil, boxEl, []int{0}, sel)
	view, ok := boxNode.(core.View)
	if !ok {
		t.Fatalf("elementBody(box) = %T, want core.View", boxNode)
	}
	if view.Style.Mask == nil || view.Style.Mask.Kind != core.GradientConic {
		t.Fatalf("box view.Style.Mask = %+v, want conic gradient", view.Style.Mask)
	}
	if view.Style.GlassEffect != core.GlassRegular {
		t.Fatalf("box view.Style.GlassEffect = %v, want GlassRegular", view.Style.GlassEffect)
	}
	if !strings.Contains(view.Class, "rounded-full") || !strings.Contains(view.Class, "overflow-hidden") {
		t.Fatalf("box view.Class = %q, want rounded-full and overflow-hidden", view.Class)
	}

	// Image with transparent PNG and linear bottom mask.
	imgEl := flowfile.Element{
		Kind: "image",
		Text: "HP liquid",
		Attrs: map[string]string{
			"src":   "assets/hp-liquid.png",
			"class": "size-24 rounded-full",
			"mask":  "bottom 65%",
		},
	}
	imgNode := elementBody(nil, imgEl, []int{1}, sel)
	imgView, ok := imgNode.(core.Image)
	if !ok {
		t.Fatalf("elementBody(image) = %T, want core.Image", imgNode)
	}
	if imgView.Style.Mask == nil || imgView.Style.Mask.Kind != core.GradientLinear || imgView.Style.Mask.Angle != 0 {
		t.Fatalf("imgView.Style.Mask = %+v, want linear gradient angle 0", imgView.Style.Mask)
	}
	if !strings.Contains(imgView.Class, "overflow-hidden") || !strings.Contains(imgView.Class, "rounded-full") {
		t.Fatalf("imgView.Class = %q, want overflow-hidden and rounded-full", imgView.Class)
	}

	// Wireframe mode omits mask.
	wireSel := sel
	wireSel.wireframe = true
	wireBox := elementBody(nil, boxEl, []int{2}, wireSel).(core.View)
	if wireBox.Style.Mask != nil {
		t.Fatalf("wireframe box Style.Mask = %+v, want nil", wireBox.Style.Mask)
	}

	// Component use override <name>.mask= reaches core.Image.Style.Mask.
	part := flowfile.Part{
		UI: []flowfile.Element{
			{Kind: "image", Text: "Orb", Attrs: map[string]string{"name": "liquid", "src": "assets/hp-liquid.png"}},
		},
	}
	useEl := flowfile.Element{
		Kind:  "use",
		Text:  "orb",
		Attrs: map[string]string{"liquid.mask": "bottom 42%"},
	}
	drawn := flowfile.Instance(useEl, part)
	overridden := elementBody(nil, drawn[0], []int{3}, sel).(core.Image)
	if overridden.Style.Mask == nil || overridden.Style.Mask.Kind != core.GradientLinear || overridden.Style.Mask.Stops[1].At != core.Pct(42) {
		t.Fatalf("overridden Style.Mask = %+v, want bottom 42%% linear mask", overridden.Style.Mask)
	}
}

func TestCheckReportsInvalidMask(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"bad-range.scenra":        "design\nbox mask=\"bottom 120%\"\nend\n",
		"bad-angle.scenra":        "design\nimage \"Skill\" src=\"assets/skill.png\" mask=\"sweep-cw 400deg\"\n",
		"bad-override.scenra":     "design\nuse badge label.mask=\"bottom 50%\"\n",
		"components/badge.scenra": "component\ntext \"Hi\" name=label\n",
	})
	got, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`bad-range.scenra: line 2:`,
		`out of range`,
		`bad-angle.scenra: line 2:`,
		`bad-override.scenra: use "badge": label.mask="bottom 50%" sets the mask of label, a text, which only boxes and images take`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
