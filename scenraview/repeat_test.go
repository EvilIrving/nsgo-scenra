package scenraview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestImageObjectFitAndPositionClasses(t *testing.T) {
	fitAndPosClasses := []string{
		"object-cover",
		"object-contain",
		"object-fill",
		"object-none",
		"object-scale-down",
		"object-center",
		"object-top",
		"object-bottom",
		"object-left",
		"object-right",
		"object-top-left",
		"object-top-right",
		"object-bottom-left",
		"object-bottom-right",
		"object-[25%_75%]",
	}

	var b strings.Builder
	b.WriteString("design\nbox class=\"gap-2\"\n")
	for _, cls := range fitAndPosClasses {
		b.WriteString("  image \"Scene\" src=\"assets/bg.png\" class=\"w-64 h-32 " + cls + "\"\n")
	}
	b.WriteString("end\n")

	f, err := flowfile.Parse(b.String())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if unknown := unknownClasses(f.Screens[0], nil); len(unknown) > 0 {
		t.Fatalf("unknownClasses flagged valid object-* classes: %v", unknown)
	}

	// Check reports no problems for a folder using all object-* classes on images.
	dir := folderOfFiles(t, map[string]string{
		"scene.scenra": b.String(),
	})
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "bg.png"), encodeTestPNG(t, 64, 32), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report, "No problems found.") {
		t.Fatalf("Check reported problems for valid object-* classes:\n%s", report)
	}

	// elementBody passes object-* fit and position classes through to core.Image.
	sel := selection{
		assets: assets{
			"assets/bg.png": {data: encodeTestPNG(t, 64, 32), width: 64, height: 32},
		},
	}
	for i, cls := range fitAndPosClasses {
		el := f.Screens[0].UI[0].Children[i]
		node := elementBody(nil, el, []int{0, i}, sel)
		img, ok := node.(core.Image)
		if !ok {
			t.Fatalf("elementBody(%s) = %T, want core.Image", cls, node)
		}
		if !strings.Contains(img.Class, cls) {
			t.Fatalf("core.Image.Class = %q, want %q", img.Class, cls)
		}
	}

	// Sanity check: an invalid object-* class is still flagged by unknownClasses.
	badFile, err := flowfile.Parse("design\nimage \"Bad\" src=\"assets/bg.png\" class=\"object-bogus\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if unknown := unknownClasses(badFile.Screens[0], nil); len(unknown) != 1 || unknown[0] != "object-bogus" {
		t.Fatalf("unknownClasses(object-bogus) = %v, want [object-bogus]", unknown)
	}
}

func TestTileRegions(t *testing.T) {
	// repeat=both with exact multiples: 16x16 image, scale=1, dst=48x32 -> 3x2 = 6 tiles.
	regs := tileRegions(16, 16, flowfile.ImageRepeatBoth, 1, 48, 32)
	if len(regs) != 6 {
		t.Fatalf("len(regs) = %d, want 6", len(regs))
	}
	if regs[0] != (tileRegion{0, 0, 16, 16, 0, 0, 16, 16}) {
		t.Fatalf("regs[0] = %+v", regs[0])
	}
	if regs[5] != (tileRegion{0, 0, 16, 16, 32, 16, 16, 16}) {
		t.Fatalf("regs[5] = %+v", regs[5])
	}

	// repeat=both with tile-scale=2 and partial right/bottom edge cropping:
	// 16x16 image at scale=2 -> 32x32 tiles into 48x40 box -> 2x2 = 4 tiles.
	// Right column has dw=16 (sw=8), bottom row has dh=8 (sh=4).
	scaled := tileRegions(16, 16, flowfile.ImageRepeatBoth, 2, 48, 40)
	if len(scaled) != 4 {
		t.Fatalf("len(scaled) = %d, want 4", len(scaled))
	}
	if scaled[0] != (tileRegion{0, 0, 16, 16, 0, 0, 32, 32}) {
		t.Fatalf("scaled[0] = %+v", scaled[0])
	}
	if scaled[1] != (tileRegion{0, 0, 8, 16, 32, 0, 16, 32}) {
		t.Fatalf("scaled[1] = %+v", scaled[1])
	}
	if scaled[2] != (tileRegion{0, 0, 16, 4, 0, 32, 32, 8}) {
		t.Fatalf("scaled[2] = %+v", scaled[2])
	}
	if scaled[3] != (tileRegion{0, 0, 8, 4, 32, 32, 16, 8}) {
		t.Fatalf("scaled[3] = %+v", scaled[3])
	}

	// repeat=x tiles horizontally only (1 row) and crops vertically if tileH > dstH.
	rx := tileRegions(16, 20, flowfile.ImageRepeatX, 1, 40, 10)
	if len(rx) != 3 {
		t.Fatalf("len(rx) = %d, want 3", len(rx))
	}
	if rx[0] != (tileRegion{0, 0, 16, 10, 0, 0, 16, 10}) {
		t.Fatalf("rx[0] = %+v", rx[0])
	}
	if rx[2] != (tileRegion{0, 0, 8, 10, 32, 0, 8, 10}) {
		t.Fatalf("rx[2] = %+v", rx[2])
	}

	// repeat=y tiles vertically only (1 column) and crops horizontally if tileW > dstW.
	ry := tileRegions(20, 16, flowfile.ImageRepeatY, 1, 10, 40)
	if len(ry) != 3 {
		t.Fatalf("len(ry) = %d, want 3", len(ry))
	}
	if ry[0] != (tileRegion{0, 0, 10, 16, 0, 0, 10, 16}) {
		t.Fatalf("ry[0] = %+v", ry[0])
	}
	if ry[2] != (tileRegion{0, 0, 10, 8, 0, 32, 10, 8}) {
		t.Fatalf("ry[2] = %+v", ry[2])
	}

	// Zero dimensions or unknown repeat return empty.
	if got := tileRegions(16, 16, flowfile.ImageRepeatBoth, 1, 0, 32); len(got) != 0 {
		t.Fatalf("zero dstW = %+v, want empty", got)
	}
	if got := tileRegions(0, 16, flowfile.ImageRepeatBoth, 1, 32, 32); len(got) != 0 {
		t.Fatalf("zero srcW = %+v, want empty", got)
	}
	if got := tileRegions(16, 16, "none", 1, 32, 32); len(got) != 0 {
		t.Fatalf("invalid repeat = %+v, want empty", got)
	}
}

func TestTiledImageElementBodyAndCanvasDrawing(t *testing.T) {
	pngData := encodeTestPNG(t, 16, 16)
	sel := selection{
		assets: assets{
			"assets/stone.png": {data: pngData, width: 16, height: 16},
		},
	}

	el := flowfile.Element{
		Kind: "image",
		Text: "Stone wall",
		Attrs: map[string]string{
			"src":        "assets/stone.png",
			"rendering":  flowfile.ImageRenderingPixelated,
			"repeat":     flowfile.ImageRepeatBoth,
			"tile-scale": "2",
			"mask":       "bottom 50%",
			"class":      "w-64 h-32 rounded-xl",
		},
	}
	node := elementBody(nil, el, []int{0}, sel)
	canvas, ok := node.(core.Canvas)
	if !ok {
		t.Fatalf("elementBody(tiled) = %T, want core.Canvas", node)
	}
	if canvas.Label != "Stone wall" {
		t.Fatalf("canvas.Label = %q, want Stone wall", canvas.Label)
	}
	if canvas.TestID != "element-0" {
		t.Fatalf("canvas.TestID = %q, want element-0", canvas.TestID)
	}
	if !strings.Contains(canvas.Class, "overflow-hidden") || !strings.Contains(canvas.Class, "w-64 h-32 rounded-xl") {
		t.Fatalf("canvas.Class = %q, want overflow-hidden and w-64 h-32 rounded-xl", canvas.Class)
	}
	if canvas.Style.Mask == nil {
		t.Fatal("canvas.Style.Mask = nil, want mask gradient")
	}
	if canvas.OnPress == nil || canvas.OnLayout == nil {
		t.Fatal("canvas missing OnPress or OnLayout")
	}

	d := core.NewDrawing(nil)
	canvas.Draw(d, core.Size{Width: 48, Height: 40})
	// 16x16 at scale 2 = 32x32 tiles in 48x40 -> 2x2 = 4 DrawImageFrom ops, nearest-neighbor.
	if len(d.Ops) != 4 {
		t.Fatalf("len(d.Ops) = %d, want 4", len(d.Ops))
	}
	for i, op := range d.Ops {
		if op.Sampling != core.ImageSamplingNearest {
			t.Fatalf("op[%d].Sampling = %v, want ImageSamplingNearest", i, op.Sampling)
		}
	}
	last := d.Ops[3]
	if last.X1 != 0 || last.Y1 != 0 || last.X2 != 8 || last.Y2 != 4 ||
		last.X != 32 || last.Y != 32 || last.W != 16 || last.H != 8 {
		t.Fatalf("bottom-right tile DrawImageFrom = %+v", last)
	}

	// Smooth rendering sets ImageSamplingSmooth on all tile ops.
	smoothEl := flowfile.Element{
		Kind:  "image",
		Text:  "Smooth stone",
		Attrs: map[string]string{"src": "assets/stone.png", "repeat": flowfile.ImageRepeatX},
	}
	smoothCanvas, ok := elementBody(nil, smoothEl, []int{1}, sel).(core.Canvas)
	if !ok {
		t.Fatal("smooth tiled image did not return core.Canvas")
	}
	dSmooth := core.NewDrawing(nil)
	smoothCanvas.Draw(dSmooth, core.Size{Width: 48, Height: 32})
	if len(dSmooth.Ops) != 3 || dSmooth.Ops[0].Sampling != core.ImageSamplingSmooth {
		t.Fatalf("smooth repeat=x ops = %d, sampling = %v", len(dSmooth.Ops), dSmooth.Ops[0].Sampling)
	}

	// Wireframe mode draws wireImage (no image ops), not the tiled bitmap.
	wireSel := sel
	wireSel.wireframe = true
	wireSel.tone = wireComponent
	wireCanvas, ok := elementBody(nil, el, []int{0}, wireSel).(core.Canvas)
	if !ok {
		t.Fatal("wireframe tiled image did not return core.Canvas")
	}
	dWire := core.NewDrawing(nil)
	wireCanvas.Draw(dWire, core.Size{Width: 64, Height: 32})
	if len(dWire.Images) != 0 {
		t.Fatalf("wireframe tiled image drew %d images, want 0", len(dWire.Images))
	}

	// Component use override <name>.repeat and <name>.tile-scale reaches core.Canvas.
	part := flowfile.Part{
		UI: []flowfile.Element{
			{Kind: "image", Text: "Wall", Attrs: map[string]string{"name": "bg", "src": "assets/stone.png"}},
		},
	}
	useEl := flowfile.Element{
		Kind: "use",
		Text: "panel",
		Attrs: map[string]string{
			"bg.repeat":     flowfile.ImageRepeatY,
			"bg.tile-scale": "2",
		},
	}
	drawn := flowfile.Instance(useEl, part)
	overridden, ok := elementBody(nil, drawn[0], []int{2}, sel).(core.Canvas)
	if !ok {
		t.Fatal("overridden tiled image did not return core.Canvas")
	}
	dOver := core.NewDrawing(nil)
	overridden.Draw(dOver, core.Size{Width: 40, Height: 64})
	// 16x16 at scale 2 = 32x32 tiles, repeat=y in 40x64 -> 2 vertical tiles.
	if len(dOver.Ops) != 2 {
		t.Fatalf("overridden repeat=y ops = %d, want 2", len(dOver.Ops))
	}
	if op := dOver.Ops[1]; op.X != 0 || op.Y != 32 || op.W != 32 || op.H != 32 {
		t.Fatalf("overridden second tile = %+v", op)
	}
}

func TestCheckReportsInvalidImageRepeat(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"bad-repeat.scenra":      "design\nimage \"Wall\" src=\"assets/stone.png\" repeat=diagonal\n",
		"bad-scale.scenra":       "design\nimage \"Wall\" src=\"assets/stone.png\" repeat=both tile-scale=0\n",
		"bad-override.scenra":    "design\nuse card label.repeat=both\n",
		"bad-scale-ovr.scenra":   "design\nuse card label.tile-scale=2\n",
		"components/card.scenra": "component\ntext \"Hi\" name=label\n",
	})
	got, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`bad-repeat.scenra: line 2: unknown repeat "diagonal"`,
		`bad-scale.scenra: line 2: invalid tile-scale "0"`,
		`bad-override.scenra: use "card": label.repeat="both" sets the repeat of label, a text, which only images take`,
		`bad-scale-ovr.scenra: use "card": label.tile-scale="2" sets the tile-scale of label, a text, which only images take`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
