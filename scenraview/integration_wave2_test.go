package scenraview

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestSVGAssetRenderDimensionsMetadataAndExport(t *testing.T) {
	const varsYAML = `variables:
  lime:
    light: "#84cc16"
    dark: "#c8ff2e"
`
	const badgeSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 60"><rect width="120" height="60" fill="var(--lime)"/></svg>`
	const inlineSVG = `<svg viewBox='0 0 40 20'><rect width='40' height='20' fill='var(--lime)'/></svg>`

	if w, h := decodeImageSize([]byte(badgeSVG)); w != 120 || h != 60 {
		t.Fatalf("decodeImageSize(svg) = (%d, %d), want (120, 60)", w, h)
	}

	dir := folderOfFiles(t, map[string]string{
		"variables.yaml":   varsYAML,
		"assets/badge.svg": badgeSVG,
		"home.scenra": `design name="Home"
box class="p-4 gap-2"
  image "Badge" src="assets/badge.svg" class="w-[120px] h-[60px]"
  svg "` + inlineSVG + `" class="w-[40px] h-[20px]"
end
`,
	})

	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> id:element-0/0.0", 2*time.Second)
	waitForScan := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitForScan) {
		var hasBadge bool
		app.Post(func() { _, hasBadge = e.assets.GetUntracked()["assets/badge.svg"] })
		app.Settle()
		if hasBadge {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify metadataJSON reports SVG dimensions via decodeImageSize.
	var metaRaw string
	var metaFailed bool
	app.Post(func() { metaRaw, metaFailed = e.metadataJSON() })
	app.Settle()
	if metaFailed {
		t.Fatalf("metadataJSON failed: %s", metaRaw)
	}
	var meta metadataResponse
	if err := json.Unmarshal([]byte(metaRaw), &meta); err != nil {
		t.Fatalf("unmarshal metadataJSON: %v\n%s", err, metaRaw)
	}
	foundBadge := false
	for _, img := range meta.Assets.Images {
		if img.Path == "assets/badge.svg" {
			foundBadge = true
			if img.Width != 120 || img.Height != 60 {
				t.Fatalf("metadata assets/badge.svg size = (%d, %d), want (120, 60)", img.Width, img.Height)
			}
		}
	}
	if !foundBadge {
		t.Fatalf("metadata assets missing assets/badge.svg: %+v", meta.Assets.Images)
	}

	// Verify exportAssetsJSON copies .svg with dimensions and exports inline SVG.
	destDir := filepath.Join(t.TempDir(), "exported")
	var expRaw string
	var expFailed bool
	app.Post(func() { expRaw, expFailed = e.exportAssetsJSON(destDir, nil, []string{"home.scenra"}, true) })
	app.Settle()
	if expFailed {
		t.Fatalf("exportAssetsJSON failed: %s", expRaw)
	}
	var er exportAssetsResponse
	if err := json.Unmarshal([]byte(expRaw), &er); err != nil {
		t.Fatalf("unmarshal exportAssetsJSON: %v", err)
	}
	sawAssetSVG, sawInlineSVG := false, false
	for _, item := range er.Exported {
		if item.Source == "assets/badge.svg" {
			sawAssetSVG = true
			if item.Width != 120 || item.Height != 60 {
				t.Fatalf("exported badge.svg size = (%d, %d), want (120, 60)", item.Width, item.Height)
			}
		}
		if item.Kind == "svg" && item.Source == "home.scenra:0.1" {
			sawInlineSVG = true
		}
	}
	if !sawAssetSVG || !sawInlineSVG {
		t.Fatalf("exportAssetsJSON missing expected entries: asset=%v inline=%v all=%+v", sawAssetSVG, sawInlineSVG, er.Exported)
	}

	// Verify exportSVGElement resolves var(--lime) for light and dark themes.
	extractExportedPath := func(msg string) string {
		_, rest, ok := strings.Cut(msg, " to ")
		if !ok {
			t.Fatalf("no output path in %q", msg)
		}
		return strings.TrimSuffix(strings.TrimSpace(rest), ".")
	}
	outLight, failed := runExportImage(t, app, e, ImageOptions{Path: "home.scenra", Element: "0.0", Format: "svg", Theme: "light"})
	if failed {
		t.Fatalf("export light SVG failed: %s", outLight)
	}
	lightPath := extractExportedPath(outLight)
	t.Cleanup(func() { os.Remove(lightPath) })
	lightBytes, err := os.ReadFile(lightPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lightBytes), `fill="#84cc16"`) {
		t.Fatalf("light exported SVG did not substitute var(--lime):\n%s", string(lightBytes))
	}

	outDark, failed := runExportImage(t, app, e, ImageOptions{Path: "home.scenra", Element: "0.0", Format: "svg", Theme: "dark"})
	if failed {
		t.Fatalf("export dark SVG failed: %s", outDark)
	}
	darkPath := extractExportedPath(outDark)
	t.Cleanup(func() { os.Remove(darkPath) })
	darkBytes, err := os.ReadFile(darkPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(darkBytes), `fill="#c8ff2e"`) {
		t.Fatalf("dark exported SVG did not substitute var(--lime):\n%s", string(darkBytes))
	}

	// Verify rasterized light vs dark SVG produce distinct center pixel colors.
	vars, err := flowfile.ParseVariables([]byte(varsYAML))
	if err != nil {
		t.Fatal(err)
	}
	pics := assets{
		flowfile.VariablesFile: asset{vars: vars},
		"assets/badge.svg":     asset{data: []byte(badgeSVG)},
	}
	lightDoc, ok := parseSVGSourceFor("assets/badge.svg", pics, nil, false)
	if !ok {
		t.Fatal("parseSVGSourceFor light failed")
	}
	darkDoc, ok := parseSVGSourceFor("assets/badge.svg", pics, nil, true)
	if !ok {
		t.Fatal("parseSVGSourceFor dark failed")
	}
	lightImg, err := core.RasterizeSVG(lightDoc, 24, 12, core.RGB(0))
	if err != nil {
		t.Fatal(err)
	}
	darkImg, err := core.RasterizeSVG(darkDoc, 24, 12, core.RGB(0))
	if err != nil {
		t.Fatal(err)
	}
	lc := lightImg.RGBAAt(12, 6)
	dc := darkImg.RGBAAt(12, 6)
	if lc == dc || lc.R != 0x84 || lc.G != 0xcc || lc.B != 0x16 || dc.R != 0xc8 || dc.G != 0xff || dc.B != 0x2e {
		t.Fatalf("SVG theme pixels light=%+v dark=%+v, want #84cc16 and #c8ff2e", lc, dc)
	}
}

func TestRichSpansWrappingAndFlexWrapTextOverflow(t *testing.T) {
	const src = `design width=390 height=800
box class="w-[180px] gap-2"
  rich class="text-sm leading-5 text-foreground"
    span "Hello " key=greet
    span "this is a long inline rich paragraph with styled runs " class="font-bold text-emerald-700"
    span "that should wrap onto multiple lines cleanly." class="underline"
  end
end
box class="w-[200px] flex-row flex-wrap gap-2"
  text "A very long unwrapped sentence inside a flex-row flex-wrap container must wrap instead of overflowing past 200pt." class="text-sm"
  rich class="text-sm"
    span "Another very long rich run sentence inside a flex-row flex-wrap container " class="font-semibold"
    span "that must stay within 200pt."
  end
end
box class="w-[200px] flex-row flex-wrap gap-2"
  box class="w-[70px] h-6 bg-muted"
  end
  box class="w-[70px] h-6 bg-muted"
  end
  box class="w-[100px] h-6 bg-muted"
  end
end
box class="w-[200px] flex-row flex-wrap gap-2"
  text "Unshrunk explicit nowrap text that intentionally exceeds two hundred points wide" class="text-sm whitespace-nowrap shrink-0"
end
`
	f, err := flowfile.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := flowfile.ParseLocale([]byte("greet: \"Welcome \"\n"))
	if err != nil {
		t.Fatal(err)
	}
	pics := assets{
		localePath("en"): asset{msgs: msgs},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel := stillSelection(cx, f.Screens, nil, pics)
		sel.locale = func() string { return "en" }
		return screenView(cx, f, 0, sel)
	}, nsgotest.Size(420, 820))
	app.WaitFor("id:element-0/0.0", 2*time.Second)

	richV := app.Find("id:element-0/0.0")
	if richV == nil {
		t.Fatal("rich element not found")
	}
	if len(richV.Spans) != 3 {
		t.Fatalf("rich spans count = %d, want 3", len(richV.Spans))
	}
	if !strings.HasPrefix(richV.Text, "Welcome ") {
		t.Fatalf("rich localized text = %q, want prefix %q", richV.Text, "Welcome ")
	}
	rb := richV.Bounds()
	if rb.Size.Width > 181 || rb.Size.Height <= 24 {
		t.Fatalf("rich bounds = %+v, want width <= 181 and wrapped height > 24", rb)
	}

	wrapText := app.Find("id:element-0/1.0").Bounds()
	wrapRich := app.Find("id:element-0/1.1").Bounds()
	if wrapText.Size.Width > 201 || wrapText.Size.Height <= 24 {
		t.Fatalf("flex-wrap long text bounds = %+v, want width <= 201 and wrapped height > 24", wrapText)
	}
	if wrapRich.Size.Width > 201 || wrapRich.Size.Height <= 24 {
		t.Fatalf("flex-wrap long rich bounds = %+v, want width <= 201 and wrapped height > 24", wrapRich)
	}

	chip0 := app.Find("id:element-0/2.0").Bounds()
	chip1 := app.Find("id:element-0/2.1").Bounds()
	chip2 := app.Find("id:element-0/2.2").Bounds()
	if chip0.Origin.Y != chip1.Origin.Y || chip2.Origin.Y <= chip0.Origin.Y {
		t.Fatalf("chips wrap wrong: c0=%+v c1=%+v c2=%+v", chip0, chip1, chip2)
	}

	locked := app.Find("id:element-0/3.0").Bounds()
	if locked.Size.Width <= 200 {
		t.Fatalf("explicit shrink-0 whitespace-nowrap text shrunk to %v, want > 200", locked.Size.Width)
	}

	// Verify auditContrastForTarget inspects rich/span runs inheriting parent background.
	auditFile, err := flowfile.Parse(`design width=300 height=200
box class="bg-white p-4"
  rich class="text-sm text-black"
    span "Readable "
    span "Faint" class="text-zinc-200"
  end
end
`)
	if err != nil {
		t.Fatal(err)
	}
	auditTargets, auditMetas := filterTargetsWithMeta(auditFile, targetsOf("a.scenra", auditFile, nil), "", "")
	l := staticLaidOutTargets(auditTargets, auditMetas, nil)[0]
	issues := auditContrastForTarget(l, auditFile.Screens[0], flowfile.Design, nil, false)
	foundSpanContrast := false
	for _, iss := range issues {
		if iss.Rule == "contrast-aa" && iss.Element == "0.0.1" {
			foundSpanContrast = true
		}
	}
	if !foundSpanContrast {
		t.Fatalf("expected contrast-aa issue on rich span 0.0.1, got: %+v", issues)
	}

	// Verify flowfile.ApplyDesignPatch and OverrideProblems for rich/span.
	patched, err := flowfile.ApplyDesignPatch(f, "", []flowfile.DesignPatchOp{
		{Op: "insert_child", Path: "0.0", Content: `span " Extra"`},
	})
	if err != nil {
		t.Fatalf("insert span into rich failed: %v", err)
	}
	if len(patched.Screens[0].UI[0].Children[0].Spans()) != 4 {
		t.Fatalf("expected 4 spans after insert_child, got %d", len(patched.Screens[0].UI[0].Children[0].Spans()))
	}
	if _, err := flowfile.ApplyDesignPatch(f, "", []flowfile.DesignPatchOp{
		{Op: "insert_child", Path: "0.0", Content: `text "nope"`},
	}); err == nil {
		t.Fatal("expected inserting text into rich to fail")
	}
	if _, err := flowfile.ApplyDesignPatch(f, "", []flowfile.DesignPatchOp{
		{Op: "insert_child", Path: "0", Content: `span "nope"`},
	}); err == nil {
		t.Fatal("expected inserting span into box to fail")
	}

	part := flowfile.Part{UI: []flowfile.Element{{
		Kind:  "rich",
		Attrs: map[string]string{"name": "para"},
		Children: []flowfile.Element{
			{Kind: "span", Text: "Hi", Attrs: map[string]string{"name": "lead"}},
		},
	}}}
	parts := func(name string) (flowfile.Part, bool) {
		if name == "p" {
			return part, true
		}
		return flowfile.Part{}, false
	}
	if probs := flowfile.OverrideProblems(flowfile.Element{Kind: "use", Text: "p", Attrs: map[string]string{"lead.key": "hiKey"}}, parts); len(probs) != 0 {
		t.Fatalf("span key override rejected: %v", probs)
	}
	if probs := flowfile.OverrideProblems(flowfile.Element{Kind: "use", Text: "p", Attrs: map[string]string{"para": "oops"}}, parts); len(probs) == 0 {
		t.Fatal("expected text override on rich to be rejected")
	}
}

func TestLucideFlameFillWarningRendersFilledPixels(t *testing.T) {
	vars := parseTestVars(t, `variables:
  warning: "#f59e0b"
`)
	base := themeOf(vars, nil)
	src := lucide.Flame()
	hollow := svgApplyIconFill(src, "size-12 text-warning", vars, nil, false, base)
	filled := svgApplyIconFill(src, "size-12 text-warning fill-warning", vars, nil, false, base)
	if filled == hollow {
		t.Fatal("svgApplyIconFill returned unmodified flame SVG for fill-warning")
	}
	countOpaque := func(s *core.SVG) int {
		img, err := core.RasterizeSVG(s, 48, 48, core.RGB(0xf59e0b))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for y := range 48 {
			for x := range 48 {
				if img.RGBAAt(x, y).A > 128 {
					n++
				}
			}
		}
		return n
	}
	hollowPx := countOpaque(hollow)
	filledPx := countOpaque(filled)
	if filledPx <= hollowPx+100 {
		t.Fatalf("filled flame opaque pixels = %d, hollow = %d; want substantial fill area", filledPx, hollowPx)
	}
}

func TestGlowShadowsAndUnknownClasses(t *testing.T) {
	vars := parseTestVars(t, `variables:
  lime:
    light: "#84cc16"
    dark: "#c8ff2e"
`)
	const src = `design class="glow-lime/40"
box class="size-12 rounded-full shadow-[0_0_27px_#C8FF2E8C]"
end
box class="size-12 rounded-full glow-lime/55"
end
svg "<svg viewBox='0 0 24 24'><circle cx='12' cy='12' r='10' fill='var(--lime)'/></svg>" class="size-12 glow-lime/30"
use "chip" class="glow-lime/50"
`
	f, err := flowfile.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if unknown := unknownClasses(f.Screens[0], vars); len(unknown) != 0 {
		t.Fatalf("unknownClasses = %v, want empty", unknown)
	}

	chipPart := flowfile.Part{UI: []flowfile.Element{
		{Kind: "text", Text: "A"},
		{Kind: "text", Text: "B"},
	}}
	pics := assets{flowfile.VariablesFile: asset{vars: vars}}
	var sel selection
	sel.assets = pics
	sel.parts = components{"chip": chipPart}
	sel.frames = map[string]frame{}
	sel.appearance = core.AppearanceDark
	sel.modes = []string{"dark"}

	frameNode := screenFrame(nil, f, 0, sel)
	frameView, ok := frameNode.(core.View)
	if !ok || len(frameView.Style.Shadows) != 2 {
		t.Fatalf("screenFrame shadows = %+v, want 2 glow layers", frameView.Style.Shadows)
	}

	arbBox, ok := elementBody(nil, f.Screens[0].UI[0], []int{0}, sel).(core.View)
	if !ok || len(arbBox.Style.Shadows) != 1 || arbBox.Style.Shadows[0].Color != core.Color(0xc8ff2e8c) {
		t.Fatalf("arbBox shadows = %+v", arbBox.Style.Shadows)
	}

	glowBox, ok := elementBody(nil, f.Screens[0].UI[1], []int{1}, sel).(core.View)
	if !ok || len(glowBox.Style.Shadows) != 2 {
		t.Fatalf("glowBox shadows = %+v, want 2", glowBox.Style.Shadows)
	}

	svgNode, ok := elementBody(nil, f.Screens[0].UI[2], []int{2}, sel).(core.SVGView)
	if !ok || len(svgNode.Style.Shadows) != 2 {
		t.Fatalf("svgNode shadows = %+v, want 2", svgNode.Style.Shadows)
	}

	useNode, ok := elementBody(nil, f.Screens[0].UI[3], []int{3}, sel).(core.View)
	if !ok || len(useNode.Style.Shadows) != 2 {
		t.Fatalf("unrooted use shadows = %+v, want 2", useNode.Style.Shadows)
	}

	sel.wireframe = true
	wireBox, ok := elementBody(nil, f.Screens[0].UI[0], []int{0}, sel).(core.View)
	if !ok || len(wireBox.Style.Shadows) != 0 {
		t.Fatalf("wireframe box retained shadows = %+v", wireBox.Style.Shadows)
	}
}

func TestOpenPathWithVariablesNoUnknownClassWarning(t *testing.T) {
	const varsYAML = `variables:
  surface-1:
    light: "#FFFFFF"
    dark: "#1D1C25"
  text-1:
    light: "#111114"
    dark: "#F4F3F8"
  focus-olive-stroke:
    light: "#647A2080"
    dark: "#AECB5BCC"
`
	dir := folderOfFiles(t, map[string]string{
		"variables.yaml": varsYAML,
		"home.scenra": `design mode=dark
box class="bg-surface-1 border border-focus-olive-stroke p-4"
  text "Hi" class="text-text-1"
end
`,
	})

	var output bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(prev)

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		return Window{Editor: e}
	}, nsgotest.Size(800, 600))
	app.Post(func() {
		if err := e.OpenPath(filepath.Join(dir, "home.scenra")); err != nil {
			t.Errorf("OpenPath: %v", err)
		}
	})
	app.WaitFor("design >> id:element-0/0.0", 2*time.Second)
	if strings.Contains(output.String(), "unknown class") {
		t.Fatalf("unexpected unknown class warning on OpenPath frame 0:\n%s", output.String())
	}
	box := app.Find("design >> id:element-0/0")
	if got := box.Style.Background; got != core.RGB(0x1d1c25) {
		t.Fatalf("box bg-surface-1 = %#x, want #1d1c25", got)
	}
	if got := box.Style.BorderColor; got != core.Color(0xaecb5bcc) {
		t.Fatalf("box border-focus-olive-stroke = %#x, want #aecb5bcc", got)
	}
	txt := app.Find("design >> id:element-0/0.0")
	if got := txt.TextStyle.Color; got != core.RGB(0xf4f3f8) {
		t.Fatalf("text text-text-1 = %#x, want #f4f3f8", got)
	}

	// Verify Still.Render with s.wait == false also seeds variables.yaml before frame 0.
	mem := fstest.MapFS{
		"variables.yaml": {Data: []byte(varsYAML)},
		"home.scenra": {Data: []byte(`design mode=light
box class="bg-surface-1 border border-focus-olive-stroke p-4"
  text "Hi" class="text-text-1"
end
`)},
	}
	output.Reset()
	stillApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s := Still{Source: string(mem["home.scenra"].Data), Project: ".", Files: mem}
		return s.Render(cx)
	}, nsgotest.Size(420, 820))
	stillApp.WaitFor("text:Hi", 2*time.Second)
	if strings.Contains(output.String(), "unknown class") {
		t.Fatalf("unexpected unknown class warning on Still async frame 0:\n%s", output.String())
	}
	if !slices.Contains(e.assets.GetUntracked().variables().Names, "surface-1") {
		t.Fatal("editor assets missing surface-1 variable")
	}
}
