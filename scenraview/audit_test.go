package scenraview

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestContrastMathHelpers(t *testing.T) {
	white := core.RGB(0xffffff)
	black := core.RGB(0x000000)
	if got := colorContrastRatio(white, black); math.Abs(got-21.0) > 1e-6 {
		t.Fatalf("expected black/white contrast 21.0, got %v", got)
	}
	halfWhite := core.RGBA(0xffffff, 0.5)
	blended := colorCompositeOver(halfWhite, black)
	r, _, _, a := blended.Components()
	if math.Abs(r-0.5) > 0.01 || math.Abs(a-1.0) > 1e-6 {
		t.Fatalf("unexpected colorCompositeOver result: %#08x (r=%v a=%v)", blended, r, a)
	}
}

func TestAuditContrastAA(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"variables.yaml": `variables:
  surface-note:
    light: "#ffffff"
    dark: "#18181b"
  ink-subtle:
    light: "#d4d4d8"
    dark: "#fafafa"
`,
		"contrast.scenra": `design name="Contrast" device=phone
box class="bg-white dark:bg-zinc-900 p-4 gap-3"
  text "Low light" class="text-zinc-300 dark:text-zinc-100"
  text "Low dark" class="text-zinc-900 dark:text-zinc-700"
  text "Large bold ok" class="text-sm font-bold text-[#8a8a8a] dark:text-zinc-100"
  text "Hex fail" class="bg-[#101010] text-[#1a1a1a]"
  box class="bg-surface-note p-2"
    text "Var fail light" class="text-ink-subtle"
  end
end
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "contrast.scenra"))
	app.WaitFor("design >> text:Low light", 5*time.Second)

	r := runAsyncUI(t, app, func(done func(string, bool)) {
		e.auditOf(AuditOptions{Path: "contrast.scenra"}, done)
	})
	if r.failed {
		t.Fatalf("auditOf failed: %s", r.text)
	}
	var resp auditResponse
	if err := json.Unmarshal([]byte(r.text), &resp); err != nil {
		t.Fatalf("invalid audit JSON: %v\n%s", err, r.text)
	}

	contrastByEl := map[string]int{}
	for _, iss := range resp.Issues {
		if iss.Rule == "contrast-aa" {
			contrastByEl[iss.Element]++
		}
	}
	// 0.0: fails light mode.
	if contrastByEl["0.0"] == 0 {
		t.Fatalf("expected contrast-aa issue for 0.0 (Low light), got %+v", resp.Issues)
	}
	// 0.1: fails dark mode.
	if contrastByEl["0.1"] == 0 {
		t.Fatalf("expected contrast-aa issue for 0.1 (Low dark), got %+v", resp.Issues)
	}
	// 0.2: #8a8a8a on white is ~3.48:1 (passes 3.0 large-bold threshold, would fail 4.5 normal).
	if contrastByEl["0.2"] != 0 {
		t.Fatalf("expected no contrast-aa issue for 0.2 (Large bold ok), got %+v", resp.Issues)
	}
	// 0.3: #1a1a1a on #101010 fails in both light and dark.
	if contrastByEl["0.3"] < 2 {
		t.Fatalf("expected light and dark contrast-aa issues for 0.3 (Hex fail), got %+v", resp.Issues)
	}
	// 0.4.0: variable color fails light mode, passes dark mode.
	if contrastByEl["0.4.0"] != 1 {
		t.Fatalf("expected 1 contrast-aa issue for 0.4.0 (Var fail light), got count=%d issues=%+v", contrastByEl["0.4.0"], resp.Issues)
	}
}

func TestAuditTouchTargetLayoutAndUnknownClass(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": `design name="Home" device=phone width=390 height=400
box class="p-4 gap-2"
  box class="w-[24px] h-[24px] bg-primary" tap="open target"
  end
  box class="w-[48px] h-[48px] bg-primary" tap="open target"
  end
  text "Unknown" class="bogus-utility-xyz text-foreground"
  box class="w-[500px] h-[20px] bg-primary"
  end
end
`,
		"target.scenra": "design\ntext \"Target\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Unknown", 5*time.Second)

	r := runAsyncUI(t, app, func(done func(string, bool)) {
		e.auditOf(AuditOptions{Path: "home.scenra"}, done)
	})
	if r.failed {
		t.Fatalf("auditOf failed: %s", r.text)
	}
	var resp auditResponse
	if err := json.Unmarshal([]byte(r.text), &resp); err != nil {
		t.Fatal(err)
	}
	var smallTap, okTap, unknownCls, layoutErr bool
	for _, iss := range resp.Issues {
		switch iss.Rule {
		case "touch-target":
			if iss.Element == "0.0" {
				smallTap = true
			}
			if iss.Element == "0.1" {
				okTap = true
			}
		case "unknown-class":
			if iss.Actual == "bogus-utility-xyz" {
				unknownCls = true
			}
		case "layout":
			layoutErr = true
		}
	}
	if !smallTap || okTap || !unknownCls || !layoutErr {
		t.Fatalf("unexpected audit issues: smallTap=%v okTap=%v unknownCls=%v layoutErr=%v all=%+v", smallTap, okTap, unknownCls, layoutErr, resp.Issues)
	}
}

func TestAuditDarkModeAndAssetBudget(t *testing.T) {
	bigPNG := testPNG(t, 64, 64)
	if len(bigPNG) <= 32 {
		t.Fatalf("unexpectedly small test PNG: %d bytes", len(bigPNG))
	}
	dir := folderOfFiles(t, map[string]string{
		"assets/big.png": string(bigPNG),
		"bad.scenra": `design name="Bad"
box class="bg-white p-4"
  text "Fixed" class="text-black"
  image "Big" src="assets/big.png" class="w-16 h-16"
end
`,
		"good.scenra": `design name="Good"
box class="bg-white dark:bg-zinc-950 p-4"
  text "Adaptive" class="text-black dark:text-zinc-50"
end
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)

	r := runAsyncUI(t, app, func(done func(string, bool)) {
		e.auditOf(AuditOptions{MaxAssetBytes: 32}, done)
	})
	if r.failed {
		t.Fatalf("auditOf failed: %s", r.text)
	}
	var resp auditResponse
	if err := json.Unmarshal([]byte(r.text), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.CheckedFiles != 2 {
		t.Fatalf("expected 2 checked files, got %d", resp.CheckedFiles)
	}
	var badBG, badText, goodDark, assetBudget bool
	for _, iss := range resp.Issues {
		switch iss.Rule {
		case "dark-mode":
			if iss.File == "bad.scenra" && iss.Actual == "bg-white" {
				badBG = true
			}
			if iss.File == "bad.scenra" && iss.Actual == "text-black" {
				badText = true
			}
			if iss.File == "good.scenra" {
				goodDark = true
			}
		case "asset-budget":
			if iss.File == "bad.scenra" {
				assetBudget = true
			}
		}
	}
	if !badBG || !badText || goodDark || !assetBudget {
		t.Fatalf("unexpected dark-mode/asset-budget issues: badBG=%v badText=%v goodDark=%v assetBudget=%v all=%+v", badBG, badText, goodDark, assetBudget, resp.Issues)
	}

	// With MaxAssetBytes == 0, no asset-budget issue is emitted.
	rNoBudget := runAsyncUI(t, app, func(done func(string, bool)) {
		e.auditOf(AuditOptions{Path: "bad.scenra", MaxAssetBytes: 0}, done)
	})
	if rNoBudget.failed {
		t.Fatalf("auditOf failed: %s", rNoBudget.text)
	}
	var noBudgetResp auditResponse
	if err := json.Unmarshal([]byte(rNoBudget.text), &noBudgetResp); err != nil {
		t.Fatal(err)
	}
	for _, iss := range noBudgetResp.Issues {
		if iss.Rule == "asset-budget" {
			t.Fatalf("unexpected asset-budget issue when MaxAssetBytes=0: %+v", iss)
		}
	}
}

func TestAuditControlDefaultAssetBudget(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 480, 360))
	for y := range 360 {
		for x := range 480 {
			img.SetRGBA(x, y, color.RGBA{R: 0x33, G: 0x88, B: 0xdd, A: 0xff})
		}
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	bigPNG := buf.Bytes()
	if len(bigPNG) <= auditPaneDefaultBudget {
		t.Fatalf("expected test PNG > %d bytes, got %d", auditPaneDefaultBudget, len(bigPNG))
	}
	dir := folderOfFiles(t, map[string]string{
		"assets/hero.png": string(bigPNG),
		"hero.scenra": `design name="Hero"
box class="p-4"
  image "Hero" src="assets/hero.png" class="w-16 h-16"
end
`,
	})
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	var e *Editor
	var ctl *Control
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		srv.Attach(e)
		ctl, err = srv.Control(cx, ControlOptions{Shown: func() *Editor { return e }})
		if err != nil {
			t.Fatal(err)
		}
		return core.View{}
	})
	openPath(t, app, e, dir)

	callAudit := func(args map[string]any) auditResponse {
		t.Helper()
		type result struct {
			text   string
			failed bool
			err    error
		}
		r := await(app, func() result {
			text, failed, err := mcp.CallTool(context.Background(), ctl.Endpoint(), ToolAudit, args)
			return result{text, failed, err}
		})
		if r.err != nil {
			t.Fatalf("%s %v: %v", ToolAudit, args, r.err)
		}
		if r.failed {
			t.Fatalf("%s %v failed: %s", ToolAudit, args, r.text)
		}
		var resp auditResponse
		if err := json.Unmarshal([]byte(r.text), &resp); err != nil {
			t.Fatalf("invalid audit JSON: %v\n%s", err, r.text)
		}
		return resp
	}

	// Omitting max_asset_bytes defaults to auditPaneDefaultBudget (491520).
	defaultResp := callAudit(map[string]any{"path": "hero.scenra"})
	var flagged bool
	for _, iss := range defaultResp.Issues {
		if iss.Rule == "asset-budget" && iss.File == "hero.scenra" && iss.Expected == "<= 491520" {
			flagged = true
		}
	}
	if !flagged {
		t.Fatalf("expected asset-budget issue with omitted max_asset_bytes (budget 491520), got %+v", defaultResp.Issues)
	}

	// Passing max_asset_bytes: 0 explicitly disables the asset-budget check.
	disabledResp := callAudit(map[string]any{"path": "hero.scenra", "max_asset_bytes": 0})
	for _, iss := range disabledResp.Issues {
		if iss.Rule == "asset-budget" {
			t.Fatalf("unexpected asset-budget issue when max_asset_bytes=0: %+v", iss)
		}
	}
}

func TestAuditMediaBackdropNoFalsePositiveAndChartContrast(t *testing.T) {
	backdropPNG := testPNG(t, 64, 64)
	dir := folderOfFiles(t, map[string]string{
		"assets/backdrop.png": string(backdropPNG),
		"hero.scenra": `design name="Hero" device=tablet width=768 height=600 class="bg-background text-foreground"
box class="flex-1 p-5 gap-4"
  box class="relative h-[132px] overflow-hidden rounded-3xl"
    image "Backdrop" src="assets/backdrop.png" class="absolute inset-0 w-full h-full object-cover"
    box class="flex-1 flex-row items-center justify-between px-6"
      box glass=regular class="bg-white/15 px-5 py-3"
        text "Glass Heading" class="text-xs text-white/90"
        text "Glass Title" class="text-2xl font-bold text-white"
      end
      box class="bg-white px-3 py-2"
        text "Opaque Card Low" class="text-xs text-[#0ea5e9]"
      end
    end
  end
  box class="bg-card p-4 gap-2"
    text "Solid Low" class="text-xs text-[#0ea5e9]"
    chart type=bar colors="#95a4fc,#1c1c1c" data="device,visits\niOS,22\nMac,28" class="w-full h-[140px]"
  end
end
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "hero.scenra"))
	app.WaitFor("design >> text:Solid Low", 5*time.Second)

	r := runAsyncUI(t, app, func(done func(string, bool)) {
		e.auditOf(AuditOptions{Path: "hero.scenra"}, done)
	})
	if r.failed {
		t.Fatalf("auditOf failed: %s", r.text)
	}
	var resp auditResponse
	if err := json.Unmarshal([]byte(r.text), &resp); err != nil {
		t.Fatalf("invalid audit JSON: %v\n%s", err, r.text)
	}

	var solidLowErr, opaqueNestedErr, chartWarn bool
	for _, iss := range resp.Issues {
		switch iss.Rule {
		case "contrast-aa":
			switch iss.Element {
			case "0.0.1.0.0", "0.0.1.0.1":
				t.Fatalf("false-positive contrast-aa over image+glass backdrop: %+v", iss)
			case "0.0.1.1.0":
				opaqueNestedErr = true
			case "0.1.0":
				solidLowErr = true
			}
		case "chart-contrast":
			if iss.Element == "0.1.1" && iss.Severity == "warning" {
				chartWarn = true
			}
		}
	}
	if !solidLowErr || !opaqueNestedErr || !chartWarn {
		t.Fatalf("missing expected audit findings: solidLow=%v opaqueNested=%v chartWarn=%v all=%+v", solidLowErr, opaqueNestedErr, chartWarn, resp.Issues)
	}
}
