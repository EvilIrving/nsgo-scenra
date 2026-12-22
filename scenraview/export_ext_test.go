package scenraview

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func testTransparentPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				img.SetNRGBA(x, y, color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x00})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: (uint8(x*7) ^ uint8(y*13)), G: uint8((x * 11) % 255), B: uint8((y * 17) % 255), A: 0xff})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func runExportImage(t *testing.T, app *nsgotest.App, e *Editor, opts ImageOptions) (string, bool) {
	t.Helper()
	done := make(chan struct{})
	var out string
	var failed bool
	app.Post(func() {
		e.exportImage(opts, func(text string, f bool) {
			out, failed = text, f
			close(done)
		})
	})
	app.WaitUntil(10*time.Second, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	return out, failed
}

func TestNormalizeImageFormat(t *testing.T) {
	for in, want := range map[string]string{
		"":     "png",
		"png":  "png",
		"PNG":  "png",
		"jpg":  "jpeg",
		"jpeg": "jpeg",
		"JPG":  "jpeg",
		"svg":  "svg",
		" SVG": "svg",
	} {
		got, err := normalizeImageFormat(in)
		if err != nil || got != want {
			t.Errorf("normalizeImageFormat(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}
	if _, err := normalizeImageFormat("webp"); err == nil {
		t.Fatal("expected error for unsupported format webp")
	}
}

func TestScaleCatmullRomAndJPEGComposite(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for y := range 10 {
		for x := range 20 {
			if x < 10 {
				src.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
			} else {
				src.SetNRGBA(x, y, color.NRGBA{R: 20, G: 120, B: 220, A: 255})
			}
		}
	}
	scaled := scaleCatmullRom(src, 40, 20)
	if scaled.Bounds().Dx() != 40 || scaled.Bounds().Dy() != 20 {
		t.Fatalf("scaled bounds = %v, want 40x20", scaled.Bounds())
	}

	lightJPG, err := encodeJPEGWithBudget(src, color.RGBA{R: 255, G: 255, B: 255, A: 255}, 92, 0)
	if err != nil {
		t.Fatal(err)
	}
	lightImg, err := jpeg.Decode(bytes.NewReader(lightJPG))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, a := lightImg.At(1, 5).RGBA()
	if a != 0xffff || r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Fatalf("light JPEG transparent pixel = (%d,%d,%d,%d), want opaque near-white", r>>8, g>>8, b>>8, a>>8)
	}

	darkJPG, err := encodeJPEGWithBudget(src, color.RGBA{R: 0x09, G: 0x09, B: 0x0b, A: 0xff}, 92, 0)
	if err != nil {
		t.Fatal(err)
	}
	darkImg, err := jpeg.Decode(bytes.NewReader(darkJPG))
	if err != nil {
		t.Fatal(err)
	}
	dr, dg, db, da := darkImg.At(1, 5).RGBA()
	if da != 0xffff || dr>>8 > 25 || dg>>8 > 25 || db>>8 > 25 {
		t.Fatalf("dark JPEG transparent pixel = (%d,%d,%d,%d), want opaque near-black", dr>>8, dg>>8, db>>8, da>>8)
	}
}

func TestExportImageExtended(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless captureFn test")
	}
	rawSVG := `<svg viewBox='0 0 24 24'><circle cx='12' cy='12' r='10' fill='#2563eb'/></svg>`
	b64SVG := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(rawSVG))
	dir := folderOfFiles(t, map[string]string{
		"main.scenra": "design device=desktop\n" +
			"box class=\"p-4 gap-3\"\n" +
			"  text \"Hello\" class=\"text-lg\"\n" +
			"  box class=\"w-[120px] h-[40px] bg-blue-500\"\n" +
			"    text \"Action\"\n" +
			"  end\n" +
			"  svg \"" + rawSVG + "\" class=\"size-6\"\n" +
			"  image \"Logo\" src=\"" + b64SVG + "\" class=\"size-6\"\n" +
			"end\n",
		"flows/checkout.scenra": "flow main\n" +
			"node a \"Start\"\n" +
			"node b \"Done\"\n" +
			"a -> b\n" +
			"\nflow alt\n" +
			"node c \"Retry\"\n",
		"locales/en.yaml":      "hello: Hello\n",
		"locales/zh-Hans.yaml": "hello: NiHao\n",
	})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		return Window{Editor: e}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(1280, 800))

	synthetic := testTransparentPNG(t, 120, 40)
	e.captureFn = func(_ *core.Scope, _ *core.Ref, _ core.Size, done func([]byte, error)) {
		done(synthetic, nil)
	}
	openPath(t, app, e, dir)

	// Record initial live view settings so overrides must leave them unchanged.
	app.Post(func() {
		e.SetDesignTheme(core.AppearanceLight)
		e.SetDesignLocale("en")
		e.SetWireframe(false)
	})
	app.Settle()

	// 1. Flow chart export (all flows and single flow by ID), plus SVG rejection.
	out, failed := runExportImage(t, app, e, ImageOptions{Path: "flows/checkout.scenra"})
	if failed {
		t.Fatalf("flow export failed: %s", out)
	}
	flowPNG := extractRenderedPath(t, out)
	t.Cleanup(func() { os.Remove(flowPNG) })

	out, failed = runExportImage(t, app, e, ImageOptions{Path: "flows/checkout", Design: "alt", Theme: "dark"})
	if failed {
		t.Fatalf("single flow export with dark override failed: %s", out)
	}
	flowAltPNG := extractRenderedPath(t, out)
	t.Cleanup(func() { os.Remove(flowAltPNG) })

	if out, failed = runExportImage(t, app, e, ImageOptions{Path: "flows/checkout.scenra", Design: "missing"}); !failed || !strings.Contains(out, "no flow") {
		t.Fatalf("missing flow = (%q, %v)", out, failed)
	}
	out, failed = runExportImage(t, app, e, ImageOptions{Path: "flows/checkout.scenra", Format: "svg"})
	if failed {
		t.Fatalf("flow svg export failed: %s", out)
	}
	flowSVG := exportDlgParseOutputPath(out)
	if flowSVG == "" {
		t.Fatalf("no svg path in %q", out)
	}
	t.Cleanup(func() { os.Remove(flowSVG) })
	if data, err := os.ReadFile(flowSVG); err != nil || !strings.Contains(string(data), "<svg") {
		t.Fatalf("flow svg export invalid: err=%v len=%d", err, len(data))
	}

	// 2. Per-call Theme/Lang/Mode/Wireframe overrides do not mutate Editor state.
	wf := true
	scaledOut := filepath.Join(t.TempDir(), "nested", "scaled.png")
	out, failed = runExportImage(t, app, e, ImageOptions{
		Path:      "main.scenra",
		Element:   "0.1",
		Theme:     "dark",
		Lang:      "zh-Hans",
		Mode:      "compact",
		Wireframe: &wf,
		Scale:     2,
		Output:    scaledOut,
	})
	if failed {
		t.Fatalf("scaled override export failed: %s", out)
	}
	if got := RenderedPNG(out); got != scaledOut {
		t.Fatalf("RenderedPNG(%q) = %q, want %q", out, got, scaledOut)
	}
	scaledBytes, err := os.ReadFile(scaledOut)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(scaledBytes))
	if err != nil || cfg.Width != 240 || cfg.Height != 80 {
		t.Fatalf("scaled PNG config = %+v err=%v, want 240x80", cfg, err)
	}
	var gotTheme core.Appearance
	var gotLang string
	var gotWire bool
	app.Post(func() {
		gotTheme = e.DesignTheme()
		gotLang = e.DesignLocale()
		gotWire = e.Wireframe()
	})
	app.Settle()
	if gotTheme != core.AppearanceLight || gotLang != "en" || gotWire {
		t.Fatalf("live editor view settings mutated: theme=%v lang=%q wireframe=%v", gotTheme, gotLang, gotWire)
	}

	// 3. JPEG export composites alpha onto dark/light opaque background and matches path regex.
	jpgOut := filepath.Join(t.TempDir(), "card.jpg")
	out, failed = runExportImage(t, app, e, ImageOptions{
		Path:    "main.scenra",
		Element: "0.1",
		Theme:   "dark",
		Format:  "jpeg",
		Quality: 90,
		Output:  jpgOut,
	})
	if failed {
		t.Fatalf("jpeg export failed: %s", out)
	}
	if !regexp.MustCompile(`(?i)\bto (/[^\r\n]+\.(?:png|jpe?g))`).MatchString(out) {
		t.Fatalf("jpeg output %q did not match MCP path regex", out)
	}
	jpgBytes, err := os.ReadFile(jpgOut)
	if err != nil {
		t.Fatal(err)
	}
	jimg, err := jpeg.Decode(bytes.NewReader(jpgBytes))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := jimg.At(1, 1).RGBA()
	if r>>8 > 30 || g>>8 > 30 || b>>8 > 30 {
		t.Fatalf("dark jpeg background pixel = (%d,%d,%d), want dark opaque", r>>8, g>>8, b>>8)
	}

	// 4. MaxBytes rejects oversized PNG cleanly and steps down JPEG quality.
	if out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Element: "0.1", MaxBytes: 10}); !failed || !strings.Contains(out, "exceeding max_bytes 10") {
		t.Fatalf("oversized png = (%q, %v)", out, failed)
	}
	if out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Element: "0.1", Format: "jpg", MaxBytes: 10}); !failed || !strings.Contains(out, "exceeding max_bytes 10") {
		t.Fatalf("oversized jpg = (%q, %v)", out, failed)
	}
	largeNoise := testTransparentPNG(t, 240, 80)
	e.captureFn = func(_ *core.Scope, _ *core.Ref, _ core.Size, done func([]byte, error)) {
		done(largeNoise, nil)
	}
	hiBytes, err := encodeJPEGWithBudget(func() image.Image {
		img, _ := png.Decode(bytes.NewReader(largeNoise))
		return img
	}(), color.RGBA{R: 255, G: 255, B: 255, A: 255}, 95, 0)
	if err != nil {
		t.Fatal(err)
	}
	loBytes, err := encodeJPEGWithBudget(func() image.Image {
		img, _ := png.Decode(bytes.NewReader(largeNoise))
		return img
	}(), color.RGBA{R: 255, G: 255, B: 255, A: 255}, 95, len(hiBytes)-1)
	if err != nil || len(loBytes) >= len(hiBytes) {
		t.Fatalf("expected JPEG budget step-down: hi=%d lo=%d err=%v", len(hiBytes), len(loBytes), err)
	}

	// 5. SVG export from svg element, svg image src, raw inline SVG, and rejection for non-SVG element.
	svgOut := filepath.Join(t.TempDir(), "icon.svg")
	out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Element: "0.2", Format: "svg", Output: svgOut})
	if failed {
		t.Fatalf("svg element export failed: %s", out)
	}
	gotSVG, err := os.ReadFile(svgOut)
	if err != nil || string(gotSVG) != rawSVG {
		t.Fatalf("exported svg = (%q, %v), want %q", string(gotSVG), err, rawSVG)
	}

	imgSVGOut := filepath.Join(t.TempDir(), "logo.svg")
	out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Element: "0.3", Format: "svg", Output: imgSVGOut})
	if failed {
		t.Fatalf("svg image export failed: %s", out)
	}
	gotImgSVG, err := os.ReadFile(imgSVGOut)
	if err != nil || string(gotImgSVG) != rawSVG {
		t.Fatalf("exported image svg = (%q, %v), want %q", string(gotImgSVG), err, rawSVG)
	}

	rawInline := `<svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`
	rawSVGOut := filepath.Join(t.TempDir(), "inline.svg")
	out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Element: rawInline, Format: "svg", Output: rawSVGOut})
	if failed {
		t.Fatalf("inline svg export failed: %s", out)
	}
	if got, _ := os.ReadFile(rawSVGOut); string(got) != rawInline {
		t.Fatalf("exported inline svg = %q, want %q", string(got), rawInline)
	}

	out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Element: "0.0", Format: "svg"})
	if failed {
		t.Fatalf("non-svg element svg export failed: %s", out)
	}
	nonSVGPath := exportDlgParseOutputPath(out)
	if nonSVGPath == "" {
		t.Fatalf("no svg path in %q", out)
	}
	t.Cleanup(func() { os.Remove(nonSVGPath) })
	if data, err := os.ReadFile(nonSVGPath); err != nil || !strings.Contains(string(data), "<svg") {
		t.Fatalf("non-svg element svg invalid: err=%v len=%d", err, len(data))
	}

	// 6. Unknown format rejected.
	if out, failed = runExportImage(t, app, e, ImageOptions{Path: "main.scenra", Format: "bmp"}); !failed || !strings.Contains(out, "unsupported image format") {
		t.Fatalf("unknown format = (%q, %v)", out, failed)
	}
}

func TestExportFlowTightBounds(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless captureFn test")
	}
	dir := folderOfFiles(t, map[string]string{
		"main.scenra": "design device=desktop\n" +
			"box class=\"p-4\"\n" +
			"  text \"Home\"\n" +
			"end\n",
		"flows/vertical.scenra": "flow steps\n" +
			"node a \"Step 1\"\n" +
			"node b \"Step 2\"\n" +
			"node c \"Step 3\"\n" +
			"node d \"Step 4\"\n" +
			"node e \"Step 5\"\n" +
			"a -> b\n" +
			"b -> c\n" +
			"c -> d\n" +
			"d -> e\n",
	})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		return Window{Editor: e}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(1280, 800))

	synthetic := testTransparentPNG(t, 288, 600)
	var captured core.Size
	var calls int
	e.captureFn = func(_ *core.Scope, _ *core.Ref, sz core.Size, done func([]byte, error)) {
		captured = sz
		calls++
		done(synthetic, nil)
	}
	openPath(t, app, e, dir)

	// Export the unopened 5-node vertical flow so useOpenCharts is false.
	out, failed := runExportImage(t, app, e, ImageOptions{Path: "flows/vertical.scenra"})
	if failed {
		t.Fatalf("unopened vertical flow export failed: %s", out)
	}
	pngPath := extractRenderedPath(t, out)
	t.Cleanup(func() { os.Remove(pngPath) })

	if calls != 1 {
		t.Fatalf("captureFn calls = %d, want 1", calls)
	}
	fallbackW := 800 + 2*exportFlowPadding
	if captured.Width == fallbackW {
		t.Fatalf("unopened vertical flow fell back to %v width (%v)", fallbackW, captured)
	}
	if captured.Width < flowCardWidth+2*exportFlowPadding || captured.Width >= 500 {
		t.Fatalf("unopened vertical flow width = %v, want tight single-column bounds in [%v, 500)", captured.Width, flowCardWidth+2*exportFlowPadding)
	}
	if captured.Height <= 400 {
		t.Fatalf("unopened vertical flow height = %v, want tall 5-node bounds (> 400)", captured.Height)
	}
}

func TestDrawingFromLaidOutToSVGRoundsWrapsAndKeepsVectors(t *testing.T) {
	inlineSVG := `<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9" fill="var(--brand, #ef4444)"/></svg>`
	vars, err := flowfile.ParseVariables([]byte("variables:\n  brand: \"#10b981\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	l := laidOut{
		layoutTarget: layoutTarget{
			file: flowfile.File{
				Screens: []flowfile.Screen{{Class: "bg-white"}},
			},
		},
		size: core.Size{Width: 320, Height: 240},
		els: []placed{
			{
				path:   "0.0",
				parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"class": "bg-slate-100 border border-slate-300 rounded-[14px]"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 16}, Size: core.Size{Width: 288, Height: 120}},
			},
			{
				path:   "0.1",
				parent: 0,
				el:     flowfile.Element{Kind: "text", Text: "This is a deliberately long message that must wrap cleanly across multiple tspan lines inside the exported card.", Attrs: map[string]string{"class": "text-sm text-slate-900"}},
				bounds: core.Bounds{Origin: core.Point{X: 28, Y: 28}, Size: core.Size{Width: 160, Height: 80}},
			},
			{
				path:   "0.2",
				parent: -1,
				el:     flowfile.Element{Kind: "svg", Text: inlineSVG, Attrs: map[string]string{"class": "size-6"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 156}, Size: core.Size{Width: 24, Height: 24}},
			},
			{
				path:   "0.3",
				parent: -1,
				el:     flowfile.Element{Kind: "icon", Text: "search", Attrs: map[string]string{"class": "size-5 text-slate-900"}},
				bounds: core.Bounds{Origin: core.Point{X: 52, Y: 156}, Size: core.Size{Width: 20, Height: 20}},
			},
		},
	}

	got := drawingFromLaidOutToSVG(l, "", vars, nil, false, assets{}, "en")
	if !strings.Contains(got, `rx="14"`) || !strings.Contains(got, `ry="14"`) {
		t.Fatalf("exported SVG missing rounded rect rx/ry=14:\n%s", got)
	}
	if !strings.Contains(got, `<tspan`) || !strings.Contains(got, `dy="`) {
		t.Fatalf("exported SVG did not wrap multi-line text with <tspan dy=...>:\n%s", got)
	}
	if !strings.Contains(got, `#10b981`) {
		t.Fatalf("exported SVG dropped inline <svg> vector or failed var(--brand) resolution:\n%s", got)
	}
	if !strings.Contains(got, `<ellipse`) && !strings.Contains(got, `<path`) && !strings.Contains(got, `<circle`) {
		t.Fatalf("exported SVG missing inline svg/icon vector geometry:\n%s", got)
	}
	if !strings.Contains(got, `<g id="box-0-0">`) || !strings.Contains(got, `<g id="text-0-1">`) {
		t.Fatalf("exported SVG missing semantic <g id=...> groups:\n%s", got)
	}
}

func TestExportVectorPrimitivesGroupsAndChipFit(t *testing.T) {
	csvChart := "month,thisYear,lastYear\nJan,120,90\nFeb,180,140\nMar,160,150\nApr,240,185\n"
	csvTable := "Name,Role,Status\nAlice,Lead,Active\nBob,Design,Review\n"
	pics := assets{
		"data/revenue.csv": {data: []byte(csvChart)},
		"data/users.csv":   {data: []byte(csvTable)},
	}
	l := laidOut{
		layoutTarget: layoutTarget{
			file: flowfile.File{
				Screens: []flowfile.Screen{{Class: "bg-slate-50"}},
			},
		},
		size: core.Size{Width: 960, Height: 900},
		els: []placed{
			{
				path:   "0.0",
				parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"name": "Dashboard Card", "class": "bg-white border border-slate-200 rounded-xl"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 16}, Size: core.Size{Width: 928, Height: 868}},
			},
			{
				path:   "0.1",
				parent: 0,
				el:     flowfile.Element{Kind: "text", Text: "Total Users", Attrs: map[string]string{"name": "KPI Title", "class": "text-sm font-semibold text-slate-900"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 32}, Size: core.Size{Width: 74, Height: 20}},
			},
			{
				path:   "0.2",
				parent: 0,
				el:     flowfile.Element{Kind: "text", Text: "quick preview", Attrs: map[string]string{"name": "Phrase Chip", "class": "px-2 text-sm text-slate-900 bg-slate-100 rounded-full text-center"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 544}, Size: core.Size{Width: 112, Height: 28}},
			},
			{
				path:   "0.3",
				parent: 0,
				el:     flowfile.Element{Kind: "chart", Attrs: map[string]string{"type": "line", "src": "data/revenue.csv"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 64}, Size: core.Size{Width: 280, Height: 160}},
			},
			{
				path:   "0.4",
				parent: 0,
				el:     flowfile.Element{Kind: "chart", Attrs: map[string]string{"type": "bar", "data": "cat,val\nA,40\nB,80\nC,60"}},
				bounds: core.Bounds{Origin: core.Point{X: 332, Y: 64}, Size: core.Size{Width: 280, Height: 160}},
			},
			{
				path:   "0.5",
				parent: 0,
				el:     flowfile.Element{Kind: "chart", Attrs: map[string]string{"type": "donut", "data": "label,val\nDirect,55\nOrganic,30\nReferral,15"}},
				bounds: core.Bounds{Origin: core.Point{X: 632, Y: 64}, Size: core.Size{Width: 280, Height: 160}},
			},
			{
				path:   "0.6",
				parent: 0,
				el:     flowfile.Element{Kind: "table", Attrs: map[string]string{"src": "data/users.csv", "striped": "true"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 244}, Size: core.Size{Width: 420, Height: 130}},
			},
			{
				path:   "0.7",
				parent: 0,
				el:     flowfile.Element{Kind: "calendar", Attrs: map[string]string{"mode": "range", "selected": "2026-12-08..2026-12-14"}},
				bounds: core.Bounds{Origin: core.Point{X: 472, Y: 244}, Size: core.Size{Width: 240, Height: 220}},
			},
			{
				path:   "0.8",
				parent: 0,
				el:     flowfile.Element{Kind: "map", Attrs: map[string]string{"pins": "37.77,-122.42:HQ"}},
				bounds: core.Bounds{Origin: core.Point{X: 732, Y: 244}, Size: core.Size{Width: 180, Height: 160}},
			},
			{
				path:   "0.9",
				parent: 0,
				el:     flowfile.Element{Kind: "progress", Attrs: map[string]string{"label": "Sync", "value": "68"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 396}, Size: core.Size{Width: 200, Height: 30}},
			},
			{
				path:   "0.10",
				parent: 0,
				el:     flowfile.Element{Kind: "progress", Attrs: map[string]string{"ring": "true", "value": "72"}},
				bounds: core.Bounds{Origin: core.Point{X: 252, Y: 390}, Size: core.Size{Width: 52, Height: 52}},
			},
			{
				path:   "0.11",
				parent: 0,
				el:     flowfile.Element{Kind: "avatar", Attrs: map[string]string{"label": "Ada Lovelace", "variant": "online"}},
				bounds: core.Bounds{Origin: core.Point{X: 324, Y: 394}, Size: core.Size{Width: 44, Height: 44}},
			},
			{
				path:   "0.12",
				parent: 0,
				el:     flowfile.Element{Kind: "switch", Attrs: map[string]string{"label": "Alerts", "checked": "true"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 460}, Size: core.Size{Width: 180, Height: 28}},
			},
			{
				path:   "0.13",
				parent: 0,
				el:     flowfile.Element{Kind: "slider", Attrs: map[string]string{"label": "Gain", "value": "60"}},
				bounds: core.Bounds{Origin: core.Point{X: 232, Y: 454}, Size: core.Size{Width: 180, Height: 38}},
			},
			{
				path:   "0.14",
				parent: 0,
				el:     flowfile.Element{Kind: "slider", Attrs: map[string]string{"value": "40", "class": "w-8 h-28"}},
				bounds: core.Bounds{Origin: core.Point{X: 432, Y: 454}, Size: core.Size{Width: 32, Height: 112}},
			},
			{
				path:   "0.15",
				parent: 0,
				el:     flowfile.Element{Kind: "input", Attrs: map[string]string{"label": "Query", "placeholder": "Search ⌘/"}},
				bounds: core.Bounds{Origin: core.Point{X: 484, Y: 484}, Size: core.Size{Width: 200, Height: 56}},
			},
			{
				path:   "0.16",
				parent: 0,
				el:     flowfile.Element{Kind: "select", Attrs: map[string]string{"options": "Day|Week|Month", "value": "Week"}},
				bounds: core.Bounds{Origin: core.Point{X: 704, Y: 484}, Size: core.Size{Width: 160, Height: 36}},
			},
			{
				path:   "0.17",
				parent: 0,
				el:     flowfile.Element{Kind: "checkbox", Attrs: map[string]string{"label": "Include archived", "checked": "true"}},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 500}, Size: core.Size{Width: 180, Height: 24}},
			},
			{
				path:   "0.18",
				parent: 0,
				el:     flowfile.Element{Kind: "radio", Attrs: map[string]string{"options": "Auto|Light|Dark", "value": "Dark", "variant": "row"}},
				bounds: core.Bounds{Origin: core.Point{X: 232, Y: 500}, Size: core.Size{Width: 200, Height: 24}},
			},
			{
				path:   "0.19",
				parent: 0,
				el:     flowfile.Element{Kind: "segmented", Attrs: map[string]string{"options": "7d|30d|90d", "value": "30d"}},
				bounds: core.Bounds{Origin: core.Point{X: 484, Y: 560}, Size: core.Size{Width: 200, Height: 32}},
			},
			{
				path:   "0.20",
				parent: 0,
				el:     flowfile.Element{Kind: "overlay", Attrs: map[string]string{"kind": "sheet", "open": "false"}},
				bounds: core.Bounds{Origin: core.Point{X: 0, Y: 600}, Size: core.Size{Width: 960, Height: 200}},
			},
			{
				path:   "0.21",
				parent: 20,
				el:     flowfile.Element{Kind: "text", Text: "CLOSED_OVERLAY_LEAK"},
				bounds: core.Bounds{Origin: core.Point{X: 32, Y: 620}, Size: core.Size{Width: 200, Height: 20}},
			},
		},
	}

	svg := drawingFromLaidOutToSVG(l, "", nil, nil, false, pics, "zh-Hans")
	assertValidXML(t, svg)

	for _, forbidden := range []string{
		"chart line (",
		"chart bar (",
		"chart donut (",
		"table (",
		"calendar range",
		"map auto",
		"progress ",
		"switch ",
		"slider ",
		"input ",
		"select ",
		"checkbox ",
		"radio ",
		"segmented ",
		"CLOSED_OVERLAY_LEAK",
	} {
		if strings.Contains(svg, forbidden) {
			t.Errorf("exported SVG contains wireframe placeholder or closed overlay %q", forbidden)
		}
	}
	for _, want := range []string{
		`data-name="Dashboard Card"`,
		`id="Dashboard-Card"`,
		`data-name="Phrase Chip"`,
		`id="Phrase-Chip"`,
		`id="chart-0-3"`,
		`id="table-0-6"`,
		`id="calendar-0-7"`,
		`id="map-0-8"`,
		`>quick preview</text>`,
		`>Total Users</text>`,
		`>This Year</text>`,
		`>Alice</text>`,
		`>2026年12月</text>`,
		`>AL</text>`,
		`>72%</text>`,
		`>HQ</text>`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("exported SVG missing expected semantic/vector fragment %q", want)
		}
	}
	// Ensure Phrase Chip baseline stays strictly within [544, 572] on 1 line.
	reChip := regexp.MustCompile(`<text[^>]*y="([^"]+)"[^>]*>quick preview</text>`)
	m := reChip.FindStringSubmatch(svg)
	if m == nil {
		t.Fatalf("expected single-line <text>quick preview</text> in SVG")
	}
	// Parse y and assert it stays inside chip bounds (544..572).
	yVal := 0.0
	for _, ch := range m[1] {
		if ch >= '0' && ch <= '9' {
			yVal = yVal*10 + float64(ch-'0')
		} else if ch == '.' {
			break
		}
	}
	if yVal < 544 || yVal > 572 {
		t.Fatalf("Phrase Chip baseline y=%q outside bounds [544, 572]", m[1])
	}

	d, w, h, bg, _, _, _, _ := buildLaidOutDrawing(l, "", nil, nil, false, pics, "zh-Hans", false)
	pdf, err := DrawingToPDF(d, w, h, &bg)
	if err != nil {
		t.Fatalf("DrawingToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)
	decodedText, _ := extractDecodedPDFText(t, parsePDFObjects(t, pdf))
	for _, forbidden := range []string{"chart line (", "table (", "progress ", "CLOSED_OVERLAY_LEAK"} {
		if strings.Contains(decodedText, forbidden) {
			t.Errorf("exported PDF contains placeholder/leaked string %q", forbidden)
		}
	}
	if !strings.Contains(decodedText, "Total Users") || !strings.Contains(decodedText, "quick preview") {
		t.Errorf("exported PDF missing expected single-line text runs; decoded=%q", decodedText)
	}
}

func TestExportVectorResponsiveAndVariantVisibility(t *testing.T) {
	part := flowfile.Part{
		UI: []flowfile.Element{
			{
				Kind:  "box",
				Attrs: map[string]string{"class": "flex-row items-center gap-1"},
				Children: []flowfile.Element{
					{Kind: "text", Text: "+", Attrs: map[string]string{"name": "chipIcon", "class": "hidden text-sm"}},
					{Kind: "text", Text: "active item", Attrs: map[string]string{"class": "text-sm text-white"}},
				},
			},
		},
		Variants: []flowfile.Variant{
			{ID: "chunk", Attrs: map[string]string{"chipIcon.class": "flex text-emerald-400"}},
		},
	}
	instanced := flowfile.Instance(flowfile.Element{
		Kind:  "use",
		Text:  "score-chip",
		Attrs: map[string]string{"variant": "chunk"},
	}, part)
	chipIconEl := instanced[0].Children[0]

	makeLayout := func(w float32) laidOut {
		return laidOut{
			layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-slate-950"}}}},
			size:         core.Size{Width: core.Points(w), Height: 600},
			els: []placed{
				{
					path:   "0.0",
					parent: -1,
					el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"name": "Sidebar", "class": "hidden lg:flex bg-slate-900"}},
					bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 220, Height: 600}},
				},
				{
					path:   "0.1",
					parent: 0,
					el:     flowfile.Element{Kind: "text", Text: "SIDEBAR_LINK", Attrs: map[string]string{"class": "text-sm text-white"}},
					bounds: core.Bounds{Origin: core.Point{X: 16, Y: 24}, Size: core.Size{Width: 160, Height: 24}},
				},
				{
					path:   "0.2",
					parent: -1,
					el:     chipIconEl,
					bounds: core.Bounds{Origin: core.Point{X: 240, Y: 24}, Size: core.Size{Width: 16, Height: 20}},
				},
				{
					path:   "0.3",
					parent: -1,
					el:     flowfile.Element{Kind: "text", Text: "TRULY_HIDDEN", Attrs: map[string]string{"class": "hidden text-sm text-white"}},
					bounds: core.Bounds{Origin: core.Point{X: 240, Y: 60}, Size: core.Size{Width: 120, Height: 20}},
				},
			},
		}
	}

	desktopSVG := drawingFromLaidOutToSVG(makeLayout(1280), "", nil, nil, true, assets{}, "en")
	assertValidXML(t, desktopSVG)
	for _, want := range []string{"SIDEBAR_LINK", ">+</text>", "id=\"Sidebar\""} {
		if !strings.Contains(desktopSVG, want) {
			t.Errorf("1280px SVG missing visible responsive/variant element %q:\n%s", want, desktopSVG)
		}
	}
	if strings.Contains(desktopSVG, "TRULY_HIDDEN") {
		t.Errorf("1280px SVG leaked genuinely hidden element")
	}

	dd, dw, dh, dbg, _, _, _, _ := buildLaidOutDrawing(makeLayout(1280), "", nil, nil, true, assets{}, "en", false)
	desktopPDF, err := DrawingToPDF(dd, dw, dh, &dbg)
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, desktopPDF)
	desktopText, _ := extractDecodedPDFText(t, parsePDFObjects(t, desktopPDF))
	if !strings.Contains(desktopText, "SIDEBAR_LINK") || !strings.Contains(desktopText, "+") {
		t.Errorf("1280px PDF missing sidebar or chipIcon; decoded=%q", desktopText)
	}
	if strings.Contains(desktopText, "TRULY_HIDDEN") {
		t.Errorf("1280px PDF leaked genuinely hidden element")
	}

	mobileSVG := drawingFromLaidOutToSVG(makeLayout(390), "", nil, nil, true, assets{}, "en")
	assertValidXML(t, mobileSVG)
	if strings.Contains(mobileSVG, "SIDEBAR_LINK") {
		t.Errorf("390px SVG should hide hidden lg:flex sidebar:\n%s", mobileSVG)
	}
	if !strings.Contains(mobileSVG, ">+</text>") {
		t.Errorf("390px SVG should keep variant-overridden chipIcon visible")
	}

	md, mw, mh, mbg, _, _, _, _ := buildLaidOutDrawing(makeLayout(390), "", nil, nil, true, assets{}, "en", false)
	mobilePDF, err := DrawingToPDF(md, mw, mh, &mbg)
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, mobilePDF)
	if strings.Contains(string(mobilePDF), "SIDEBAR_LINK") {
		t.Errorf("390px PDF should hide hidden lg:flex sidebar")
	}
}

func TestExportVectorRichTextTransformsMonoEQAndEffects(t *testing.T) {
	// Create a wide 200x100 PNG to verify object-cover crops horizontally into a 60x60 box.
	var imgBuf bytes.Buffer
	wideImg := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			wideImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y * 2), B: 180, A: 255})
		}
	}
	if err := png.Encode(&imgBuf, wideImg); err != nil {
		t.Fatal(err)
	}
	pics := assets{
		"assets/hero.png": {data: imgBuf.Bytes()},
	}

	l := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-slate-950"}}}},
		size:         core.Size{Width: 420, Height: 640},
		els: []placed{
			{
				path:   "0.0",
				parent: -1,
				el: flowfile.Element{
					Kind:  "box",
					Attrs: map[string]string{"name": "Ambient", "class": "bg-[radial-gradient(ellipse_at_top,rgba(196,248,42,0.35),transparent_70%)]"},
				},
				bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 420, Height: 220}},
			},
			{
				path:   "0.1",
				parent: -1,
				el: flowfile.Element{
					Kind:  "rich",
					Attrs: map[string]string{"name": "Transcript", "class": "text-[14px] text-slate-300 leading-relaxed"},
					Children: []flowfile.Element{
						{Kind: "span", Text: "Good ", Attrs: map[string]string{"class": "text-slate-300"}},
						{Kind: "span", Text: "pronunciation", Attrs: map[string]string{"class": "text-[#c4f82a] font-bold underline decoration-2 underline-offset-2 decoration-[#c4f82a]"}},
						{Kind: "span", Text: " feat. ", Attrs: map[string]string{"class": "text-[11px] font-mono text-sky-400 line-through"}},
						{Kind: "span", Text: "Hana", Attrs: map[string]string{"class": "text-white font-semibold"}},
					},
				},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 24}, Size: core.Size{Width: 380, Height: 60}},
			},
			{
				path:   "0.2",
				parent: 1, // child span must not double-draw
				el:     flowfile.Element{Kind: "span", Text: "DUPE_SPAN", Attrs: map[string]string{"class": "text-red-500"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 24}, Size: core.Size{Width: 80, Height: 20}},
			},
			{
				path:   "0.3",
				parent: -1,
				el:     flowfile.Element{Kind: "text", Text: "Liquid Glass Controls", Attrs: map[string]string{"class": "uppercase text-xs font-semibold text-white"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 100}, Size: core.Size{Width: 260, Height: 20}},
			},
			{
				path:   "0.4",
				parent: -1,
				el:     flowfile.Element{Kind: "text", Text: "Minor Revision", Attrs: map[string]string{"class": "font-mono text-xs text-sky-300"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 126}, Size: core.Size{Width: 200, Height: 20}},
			},
			{
				path:   "0.5",
				parent: -1,
				el:     flowfile.Element{Kind: "text", Text: "汇总 产品评审", Attrs: map[string]string{"class": "text-lg font-bold text-white"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 152}, Size: core.Size{Width: 240, Height: 28}},
			},
			{
				path:   "0.6",
				parent: -1,
				el:     flowfile.Element{Kind: "slider", Attrs: map[string]string{"label": "230 Hz", "value": "3", "min": "-12", "max": "12", "class": "w-7 h-32"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 240}, Size: core.Size{Width: 28, Height: 128}},
			},
			{
				path:   "0.7",
				parent: -1,
				el:     flowfile.Element{Kind: "slider", Attrs: map[string]string{"label": "14 kHz", "value": "-2", "min": "-12", "max": "12", "class": "w-7 h-32"}},
				bounds: core.Bounds{Origin: core.Point{X: 64, Y: 240}, Size: core.Size{Width: 28, Height: 128}},
			},
			{
				path:   "0.8",
				parent: -1,
				el:     flowfile.Element{Kind: "avatar", Attrs: map[string]string{"label": "Ada", "class": "size-10 border-2 border-white bg-slate-600"}},
				bounds: core.Bounds{Origin: core.Point{X: 120, Y: 240}, Size: core.Size{Width: 40, Height: 40}},
			},
			{
				path:   "0.9",
				parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"name": "GlowMic", "class": "rounded-full bg-[#c4f82a] glow-[#c4f82a]"}},
				bounds: core.Bounds{Origin: core.Point{X: 180, Y: 240}, Size: core.Size{Width: 56, Height: 56}},
			},
			{
				path:   "0.10",
				parent: -1,
				el:     flowfile.Element{Kind: "segmented", Attrs: map[string]string{"options": "Pop|Rock|Jazz|Bass", "value": "Rock"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 390}, Size: core.Size{Width: 280, Height: 34}},
			},
			{
				path:   "0.11",
				parent: -1,
				el:     flowfile.Element{Kind: "image", Attrs: map[string]string{"src": "assets/hero.png", "class": "object-cover rounded-lg"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 440}, Size: core.Size{Width: 60, Height: 60}},
			},
			{
				path:   "0.12",
				parent: -1,
				el:     flowfile.Element{Kind: "table", Attrs: map[string]string{"data": "Item,Score\nAlpha,92\nBeta,85", "sortable": "true"}},
				bounds: core.Bounds{Origin: core.Point{X: 100, Y: 440}, Size: core.Size{Width: 260, Height: 120}},
			},
		},
	}

	svg := drawingFromLaidOutToSVG(l, "", nil, nil, true, pics, "zh-Hans")
	assertValidXML(t, svg)
	for _, want := range []string{
		`<radialGradient `,
		`<tspan `,
		`fill="#c4f82a"`,
		`font-weight="700"`,
		`LIQUID GLASS CONTROLS`,
		`ui-monospace, SFMono-Regular, Menlo, monospace`,
		`>230 Hz</text>`,
		`>14 kHz</text>`,
		`<feGaussianBlur `,
		`viewBox="50 0 100 100"`, // object-cover horizontal center crop of 200x100 into 60x60
		`rx="17" ry="17"`,        // segmented track full pill radius = 34/2
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("SVG missing expected parity fragment %q", want)
		}
	}
	if strings.Contains(svg, "DUPE_SPAN") {
		t.Errorf("SVG double-rendered child span inside rich element")
	}
	if strings.Contains(svg, "230…") || strings.Contains(svg, "14 k…") {
		t.Errorf("SVG truncated EQ slider labels")
	}
	if !regexp.MustCompile(`<rect[^>]*height="40"[^>]*rx="20"[^>]*ry="20"[^>]*stroke="#ffffff"`).MatchString(svg) {
		t.Errorf("SVG avatar white border should use circular rx=20 ry=20:\n%s", svg)
	}

	d, w, h, bg, _, _, _, _ := buildLaidOutDrawing(l, "", nil, nil, true, pics, "zh-Hans", false)
	pdf, err := DrawingToPDF(d, w, h, &bg)
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, pdf)
	pdfStr := string(pdf)
	for _, want := range []string{
		"/ShadingType 3",
		"/SMask << /S /Luminosity",
	} {
		if !strings.Contains(pdfStr, want) {
			t.Errorf("PDF missing expected parity fragment %q", want)
		}
	}
	objs := parsePDFObjects(t, pdf)
	decodedText, _ := extractDecodedPDFText(t, objs)
	for _, want := range []string{
		"LIQUID GLASS CONTROLS",
		"Minor Revision",
		"230 Hz",
		"14 kHz",
		"pronunciation",
	} {
		if !strings.Contains(decodedText, want) {
			t.Errorf("decoded PDF text missing expected fragment %q; decoded=%q", want, decodedText)
		}
	}
	hasCourierType0 := false
	for _, obj := range objs {
		if strings.Contains(obj.dict, "/Subtype /Type0") && strings.Contains(obj.dict, "CourierNew") {
			hasCourierType0 = true
			break
		}
	}
	if !hasCourierType0 {
		t.Errorf("PDF missing Type0 CourierNew subset font")
	}
	if strings.Contains(decodedText, "DUPE_SPAN") {
		t.Errorf("PDF double-rendered child span inside rich element")
	}
	if strings.Contains(decodedText, "230…") || strings.Contains(decodedText, "14 k…") {
		t.Errorf("PDF truncated EQ slider labels")
	}
	if !strings.Contains(pdfStr, "0.7686 0.9725 0.1647 rg") {
		t.Errorf("PDF missing distinct lime fill color for rich span")
	}
}
