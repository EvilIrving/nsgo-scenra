package scenraview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

type toolReply struct {
	text   string
	failed bool
}

func runSyncUI(t *testing.T, app *nsgotest.App, fn func() (string, bool)) toolReply {
	t.Helper()
	ch := make(chan toolReply, 1)
	app.Post(func() {
		text, failed := fn()
		ch <- toolReply{text, failed}
	})
	var r toolReply
	app.WaitUntil(5*time.Second, func() bool {
		select {
		case r = <-ch:
			return true
		default:
			return false
		}
	})
	return r
}

func runAsyncUI(t *testing.T, app *nsgotest.App, fn func(done func(string, bool))) toolReply {
	t.Helper()
	ch := make(chan toolReply, 1)
	app.Post(func() {
		fn(func(text string, failed bool) {
			ch <- toolReply{text, failed}
		})
	})
	var r toolReply
	app.WaitUntil(5*time.Second, func() bool {
		select {
		case r = <-ch:
			return true
		default:
			return false
		}
	})
	return r
}

func TestMetadataJSONAndLiveUnsaved(t *testing.T) {
	pngBytes := testPNG(t, 12, 8)
	dir := folderOfFiles(t, map[string]string{
		"assets/hero.png":      string(pngBytes),
		"locales/en.yaml":      "greeting: Hello\nsub: World\n",
		"locales/zh-Hans.yaml": "greeting: 你好\n",
		"variables.yaml":       "modes:\n  brand: [coffee, tea]\nvariables:\n  brand:\n    light: \"#442211\"\n    dark: \"#ccaa88\"\n",
		"motion.yaml":          "version: 1\nsprings:\n  card:\n    stiffness: 240\n    ratio: 0.9\n",
		".scenra-map.yaml":     "components:\n  primary-btn:\n    swiftui:\n      symbol: PrimaryButton\n",
		"components/primary-btn.scenra": `component
box class="px-4 py-2 rounded-lg bg-brand"
  text "Go" name=label class="text-white"
  slot icon
  end
end
variant compact label.class="text-sm"
`,
		"home.scenra": `design name="Home" device=phone
box class="p-4 gap-3"
  text "Original" key=greeting
  use primary-btn label="Start"
end
`,
		"views/tab.scenra": `design in="home#main"
text "Tab body"
`,
		"flows/auth.scenra": `flow sign-in name="Auth"
node a "Start" kind=start
node b "Done" kind=end
a -> b
`,
	})

	app, e := startEditor(t)
	// No folder open yet.
	if r := runSyncUI(t, app, e.metadataJSON); !r.failed || !strings.HasPrefix(r.text, "error: ") {
		t.Fatalf("expected error without folder, got failed=%v text=%q", r.failed, r.text)
	}

	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:design", 5*time.Second)

	// Make an unsaved in-memory edit and select element 0.0.
	app.Post(func() {
		f, err := flowfile.Parse("design name=\"Home\" device=phone\nbox class=\"p-4 gap-3\"\n  text \"Edited\" key=greeting\n  use primary-btn label=\"Start\"\nend\n")
		if err != nil {
			t.Fatal(err)
		}
		e.shown().change(f, "")
		e.shown().element.Set(elementKey(0, "0.0"))
	})
	app.Settle()

	r := runSyncUI(t, app, e.metadataJSON)
	if r.failed {
		t.Fatalf("metadataJSON failed: %s", r.text)
	}
	var got metadataResponse
	if err := json.Unmarshal([]byte(r.text), &got); err != nil {
		t.Fatalf("invalid metadata JSON: %v\n%s", err, r.text)
	}
	if got.ShownFile != "home.scenra" || !got.ShownUnsaved {
		t.Fatalf("unexpected shown state: file=%q unsaved=%v", got.ShownFile, got.ShownUnsaved)
	}
	if got.Selection == nil || got.Selection.Kind != "element" || got.Selection.Path != "0.0" {
		t.Fatalf("unexpected selection: %+v", got.Selection)
	}
	if len(got.Screens) != 1 || got.Screens[0].Path != "home.scenra" {
		t.Fatalf("unexpected screens: %+v", got.Screens)
	}
	if len(got.Views) != 1 || got.Views[0].Path != "views/tab.scenra" {
		t.Fatalf("unexpected views: %+v", got.Views)
	}
	if len(got.Flows) != 1 || got.Flows[0].NodeCount != 2 || got.Flows[0].EdgeCount != 1 {
		t.Fatalf("unexpected flows: %+v", got.Flows)
	}
	if len(got.Components) != 1 || got.Components[0].Name != "primary-btn" {
		t.Fatalf("unexpected components: %+v", got.Components)
	}
	comp := got.Components[0]
	if !slices.Equal(comp.Variants, []string{"compact"}) || !slices.Equal(comp.Slots, []string{"icon"}) || !slices.Equal(comp.Overrides, []string{"label"}) {
		t.Fatalf("unexpected component metadata: %+v", comp)
	}
	if len(got.Assets.Images) != 1 || got.Assets.Images[0].Width != 12 || got.Assets.Images[0].Height != 8 {
		t.Fatalf("unexpected image assets: %+v", got.Assets.Images)
	}
	if len(got.Locales) != 2 || got.Locales[0].Language != "en" || got.Locales[0].Keys != 2 || got.Locales[1].Language != "zh-Hans" || got.Locales[1].Keys != 1 {
		t.Fatalf("unexpected locales: %+v", got.Locales)
	}
	if !got.HasVariables || !got.HasMotion || !got.HasCodeMap {
		t.Fatalf("expected hasVariables/hasMotion/hasCodeMap all true, got %v/%v/%v", got.HasVariables, got.HasMotion, got.HasCodeMap)
	}
}

func TestDesignContextAndElementDepthFilters(t *testing.T) {
	pngBytes := testPNG(t, 20, 10)
	dir := folderOfFiles(t, map[string]string{
		"assets/hero.png":      string(pngBytes),
		"locales/en.yaml":      "greeting: Welcome\n",
		"locales/zh-Hans.yaml": "greeting: 欢迎\n",
		"variables.yaml": `modes:
  brand: [coffee, tea]
variables:
  brand:
    coffee:
      light: "#663311"
      dark: "#ddaa77"
    tea:
      light: "#116633"
      dark: "#77ddaa"
  gutter:
    coffee: 16px
    tea: 12px
`,
		".scenra-map.yaml": `screens:
  home:
    swiftui:
      symbol: HomeView
components:
  primary-btn:
    swiftui:
      symbol: PrimaryButton
variables:
  brand:
    swiftui: Color.brand
`,
		"components/primary-btn.scenra": `component
box class="px-4 py-2 bg-brand rounded-lg"
  text "Go" name=label class="text-white"
end
`,
		"home.scenra": `design name="Home" device=phone
box class="p-(--gutter) gap-3 bg-background"
  text "Welcome" key=greeting class="text-lg text-foreground" note="Greeting banner"
  image "Hero" src="assets/hero.png" class="w-[100px] h-[50px]"
  svg "<svg viewBox='0 0 10 10'><circle cx='5' cy='5' r='4'/></svg>" class="size-4"
  use primary-btn label="Open" tap="open detail"
end
`,
		"detail.scenra":  "design\ntext \"Detail\"\n",
		"flows/f.scenra": "flow\nnode a \"A\"\n",
	})

	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:design", 5*time.Second)

	r := runAsyncUI(t, app, func(done func(string, bool)) {
		e.designContextOf(DesignContextOptions{
			Path:  "home",
			Mode:  "tea",
			Theme: "dark",
			Lang:  "zh-Hans",
			Depth: -1,
		}, done)
	})
	if r.failed {
		t.Fatalf("designContextOf failed: %s", r.text)
	}
	var ctx designContextResponse
	if err := json.Unmarshal([]byte(r.text), &ctx); err != nil {
		t.Fatalf("invalid design context JSON: %v\n%s", err, r.text)
	}
	if !ctx.LaidOut || ctx.TargetCount != 1 || ctx.Path != "home.scenra" {
		t.Fatalf("unexpected header: laidOut=%v targetCount=%d path=%q", ctx.LaidOut, ctx.TargetCount, ctx.Path)
	}
	if !strings.Contains(ctx.CanonicalSource, "design name=\"Home\"") {
		t.Fatalf("missing canonicalSource: %q", ctx.CanonicalSource)
	}
	tgt := ctx.Targets[0]
	if tgt.Theme != "dark" || tgt.Mode != "tea" || tgt.Lang != "zh-Hans" {
		t.Fatalf("unexpected target settings: theme=%q mode=%q lang=%q", tgt.Theme, tgt.Mode, tgt.Lang)
	}
	if tgt.Size.Width != 390 || tgt.Size.Height != 800 {
		t.Fatalf("unexpected size: %+v", tgt.Size)
	}

	var foundRoot, foundText, foundUse bool
	for _, el := range tgt.Elements {
		switch el.Path {
		case "0":
			foundRoot = true
			if el.ResolvedClass != "p-[12px] gap-3 bg-background" {
				t.Fatalf("expected tea gutter token resolved, got %q", el.ResolvedClass)
			}
			if el.Bounds == nil || el.Bounds.Width <= 0 {
				t.Fatalf("expected laid out bounds on root, got %+v", el.Bounds)
			}
		case "0.0":
			foundText = true
			if el.LocalizedText != "欢迎" || el.Note != "Greeting banner" {
				t.Fatalf("unexpected text element: %+v", el)
			}
		case "0.3":
			foundUse = true
			if el.Tap == nil || el.Tap.Action != "open" || el.Tap.Target != "detail" {
				t.Fatalf("unexpected tap: %+v", el.Tap)
			}
			if el.Component == nil || el.Component.Name != "primary-btn" || el.Component.CodeMap["swiftui"].Symbol != "PrimaryButton" {
				t.Fatalf("unexpected component info: %+v", el.Component)
			}
		}
	}
	if !foundRoot || !foundText || !foundUse {
		t.Fatalf("missing expected elements: root=%v text=%v use=%v", foundRoot, foundText, foundUse)
	}

	var sawBrand, sawGutter bool
	for _, v := range tgt.Variables {
		if v.Name == "brand" {
			sawBrand = true
			if v.Value != "#77ddaa" || v.CodeMap["swiftui"] != "Color.brand" {
				t.Fatalf("unexpected brand variable: %+v", v)
			}
		}
		if v.Name == "gutter" {
			sawGutter = true
			if v.Value != "12px" {
				t.Fatalf("unexpected gutter variable: %+v", v)
			}
		}
	}
	if !sawBrand || !sawGutter {
		t.Fatalf("missing variables: brand=%v gutter=%v (%+v)", sawBrand, sawGutter, tgt.Variables)
	}
	if tgt.Locales["greeting"].Value != "欢迎" || tgt.Locales["greeting"].Catalogs["en"] != "Welcome" {
		t.Fatalf("unexpected locales: %+v", tgt.Locales)
	}
	if len(tgt.Assets) != 1 || tgt.Assets[0].Path != "assets/hero.png" || tgt.Assets[0].Width != 20 || tgt.Assets[0].Height != 10 {
		t.Fatalf("unexpected assets: %+v", tgt.Assets)
	}
	if len(tgt.SVGs) != 1 || !strings.Contains(tgt.SVGs[0].SVG, "<circle") {
		t.Fatalf("unexpected svgs: %+v", tgt.SVGs)
	}
	if len(tgt.Notes) != 1 || tgt.Notes[0].Text != "Greeting banner" {
		t.Fatalf("unexpected notes: %+v", tgt.Notes)
	}
	if ctx.CodeMap == nil || ctx.CodeMap.Screens["home"]["swiftui"].Symbol != "HomeView" {
		t.Fatalf("unexpected file codeMap: %+v", ctx.CodeMap)
	}

	// Subtree + depth filter.
	rSub := runAsyncUI(t, app, func(done func(string, bool)) {
		e.designContextOf(DesignContextOptions{Path: "home.scenra", Element: "0", Depth: 0}, done)
	})
	if rSub.failed {
		t.Fatalf("subtree designContextOf failed: %s", rSub.text)
	}
	var sub designContextResponse
	if err := json.Unmarshal([]byte(rSub.text), &sub); err != nil {
		t.Fatal(err)
	}
	if len(sub.Targets[0].Elements) != 1 || sub.Targets[0].Elements[0].Path != "0" || sub.Targets[0].Elements[0].HiddenChildren == 0 {
		t.Fatalf("unexpected subtree result: %+v", sub.Targets[0].Elements)
	}

	// Error cases.
	for name, opts := range map[string]DesignContextOptions{
		"missing": {Path: "nope.scenra", Depth: -1},
		"flow":    {Path: "flows/f.scenra", Depth: -1},
		"theme":   {Path: "home.scenra", Theme: "sepia", Depth: -1},
		"element": {Path: "home.scenra", Element: "9.9", Depth: -1},
	} {
		re := runAsyncUI(t, app, func(done func(string, bool)) {
			e.designContextOf(opts, done)
		})
		if !re.failed {
			t.Fatalf("case %s expected failure, got %s", name, re.text)
		}
	}
}

func TestVariablesAndLocalesJSON(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":          "design\ntext \"Hi\"\n",
		"locales/en.yaml":      "navHome: Home\nnavSettings: Settings\nheroTitle: Welcome\n",
		"locales/zh-Hans.yaml": "navHome: 首页\n",
		"variables.yaml": `modes:
  brand: [coffee, tea]
variables:
  accent:
    coffee:
      light: "#884422"
      dark: "#eeaa88"
    tea:
      light: "#228844"
      dark: "#88eeaa"
  space:
    sm: 8px
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)

	rVars := runSyncUI(t, app, func() (string, bool) { return e.variablesJSON("tea", "dark") })
	if rVars.failed {
		t.Fatalf("variablesJSON failed: %s", rVars.text)
	}
	var vr variablesResponse
	if err := json.Unmarshal([]byte(rVars.text), &vr); err != nil {
		t.Fatal(err)
	}
	if !vr.Exists || !slices.Equal(vr.ActiveModes, []string{"tea"}) || vr.Theme != "dark" {
		t.Fatalf("unexpected variables header: %+v", vr)
	}
	var foundAccent bool
	for _, v := range vr.Variables {
		if v.Name == "accent" {
			foundAccent = true
			if v.Dark != "#88eeaa" || v.Light != "" || v.DarkSource != "#88eeaa" {
				t.Fatalf("unexpected filtered accent var: %+v", v)
			}
		}
	}
	if !foundAccent {
		t.Fatalf("accent variable missing: %+v", vr.Variables)
	}

	rLoc := runSyncUI(t, app, func() (string, bool) { return e.localesJSON("", "nav") })
	if rLoc.failed {
		t.Fatalf("localesJSON failed: %s", rLoc.text)
	}
	var lr localesResponse
	if err := json.Unmarshal([]byte(rLoc.text), &lr); err != nil {
		t.Fatal(err)
	}
	if lr.Counts["en"] != 2 || lr.Counts["zh-Hans"] != 1 || lr.Catalogs["zh-Hans"]["navHome"] != "首页" {
		t.Fatalf("unexpected locales response: %+v", lr)
	}
	if rBad := runSyncUI(t, app, func() (string, bool) { return e.localesJSON("fr", "") }); !rBad.failed {
		t.Fatalf("expected error for missing locale fr, got %s", rBad.text)
	}
}

func TestMotionJSONPresetsAndInheritance(t *testing.T) {
	// Project without motion.yaml returns GestureGuide presets.
	bareDir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\ntext \"Bare\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, bareDir)
	rPreset := runSyncUI(t, app, func() (string, bool) { return e.motionJSON("swiftui") })
	if rPreset.failed {
		t.Fatalf("motionJSON failed: %s", rPreset.text)
	}
	var mp motionResponse
	if err := json.Unmarshal([]byte(rPreset.text), &mp); err != nil {
		t.Fatal(err)
	}
	if mp.Exists || mp.Presets == nil || len(mp.Targets) != 1 || mp.Targets["swiftui"] == nil {
		t.Fatalf("unexpected motion preset response: %+v", mp)
	}

	// Nested project inherits parent motion.yaml.
	parentDir := folderOfFiles(t, map[string]string{
		"home.scenra":    "design\ntext \"Parent\"\n",
		"motion.yaml":    "version: 1\nsprings:\n  sheet:\n    stiffness: 300\n    damping: 26\n",
		"ios/app.scenra": "design\ntext \"Child\"\n",
	})
	openPath(t, app, e, filepath.Join(parentDir, "ios", "app.scenra"))
	rChild := runSyncUI(t, app, func() (string, bool) { return e.motionJSON("compose") })
	if rChild.failed {
		t.Fatalf("inherited motionJSON failed: %s", rChild.text)
	}
	var mc motionResponse
	if err := json.Unmarshal([]byte(rChild.text), &mc); err != nil {
		t.Fatal(err)
	}
	if !mc.Exists || mc.Path != "../motion.yaml" || mc.Motion == nil || mc.Motion.Springs["sheet"].Stiffness != 300 {
		t.Fatalf("unexpected inherited motion: %+v", mc)
	}
	if len(mc.Targets) != 1 || mc.Targets["compose"] == nil {
		t.Fatalf("expected only compose target, got %+v", mc.Targets)
	}
	if rBad := runSyncUI(t, app, func() (string, bool) { return e.motionJSON("flutter") }); !rBad.failed {
		t.Fatalf("expected invalid target error, got %s", rBad.text)
	}
}

func TestFlowJSON(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\ntext \"Home\"\n",
		"flows/auth.scenra": `flow sign-in name="Sign in" direction=right
node start "Start" kind=start
node end "Done" kind=end
start -> end "ok"

flow reset name="Reset"
node ask "Email"
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)

	rAll := runSyncUI(t, app, func() (string, bool) { return e.flowJSON("flows/auth", "") })
	if rAll.failed {
		t.Fatalf("flowJSON failed: %s", rAll.text)
	}
	var fr flowResponse
	if err := json.Unmarshal([]byte(rAll.text), &fr); err != nil {
		t.Fatal(err)
	}
	if len(fr.Flows) != 2 || fr.Flows[0].Direction != "right" || fr.Flows[1].Direction != "down" {
		t.Fatalf("unexpected flows: %+v", fr.Flows)
	}

	rOne := runSyncUI(t, app, func() (string, bool) { return e.flowJSON("flows/auth.scenra", "reset") })
	if rOne.failed {
		t.Fatalf("filtered flowJSON failed: %s", rOne.text)
	}
	var one flowResponse
	if err := json.Unmarshal([]byte(rOne.text), &one); err != nil {
		t.Fatal(err)
	}
	if len(one.Flows) != 1 || one.Flows[0].ID != "reset" {
		t.Fatalf("unexpected single flow: %+v", one)
	}
	if rMissing := runSyncUI(t, app, func() (string, bool) { return e.flowJSON("flows/auth.scenra", "missing") }); !rMissing.failed {
		t.Fatalf("expected missing flow error, got %s", rMissing.text)
	}
	if rDesign := runSyncUI(t, app, func() (string, bool) { return e.flowJSON("home.scenra", "") }); !rDesign.failed {
		t.Fatalf("expected non-flow error, got %s", rDesign.text)
	}
}

func TestExportAssetsJSONAndSafety(t *testing.T) {
	heroBytes := testPNG(t, 16, 10)
	unusedBytes := testPNG(t, 8, 8)
	svgDoc := "<svg viewBox='0 0 24 24'><path d='M0 0 L24 24'/></svg>"
	dir := folderOfFiles(t, map[string]string{
		"assets/hero.png":   string(heroBytes),
		"assets/unused.png": string(unusedBytes),
		"home.scenra": "design\n" +
			"box\n" +
			"  image \"Hero\" src=\"assets/hero.png\" class=\"w-16 h-10\"\n" +
			"  svg \"" + svgDoc + "\" class=\"size-6\"\n" +
			"end\n",
	})
	dest := t.TempDir()
	app, e := startEditor(t)
	openPath(t, app, e, dir)

	r := runSyncUI(t, app, func() (string, bool) {
		return e.exportAssetsJSON(dest, nil, []string{"home.scenra"}, true)
	})
	if r.failed {
		t.Fatalf("exportAssetsJSON failed: %s", r.text)
	}
	var er exportAssetsResponse
	if err := json.Unmarshal([]byte(r.text), &er); err != nil {
		t.Fatal(err)
	}
	if er.Count != 2 {
		t.Fatalf("expected 2 exported entries (hero + svg), got %+v", er)
	}
	wantHeroSum := sha256.Sum256(heroBytes)
	wantSVGSum := sha256.Sum256([]byte(svgDoc))
	var sawHero, sawSVG bool
	for _, item := range er.Exported {
		diskBytes, err := os.ReadFile(item.Path)
		if err != nil {
			t.Fatalf("missing exported file %s: %v", item.Path, err)
		}
		switch item.Kind {
		case "image":
			sawHero = true
			if item.RelPath != "assets/hero.png" || item.SHA256 != hex.EncodeToString(wantHeroSum[:]) || item.Width != 16 || item.Height != 10 || string(diskBytes) != string(heroBytes) {
				t.Fatalf("unexpected exported image: %+v", item)
			}
		case "svg":
			sawSVG = true
			if item.RelPath != "svg/home-0.1.svg" || item.SHA256 != hex.EncodeToString(wantSVGSum[:]) || string(diskBytes) != svgDoc {
				t.Fatalf("unexpected exported svg: %+v", item)
			}
		}
	}
	if !sawHero || !sawSVG {
		t.Fatalf("missing exported items: hero=%v svg=%v", sawHero, sawSVG)
	}

	// Reject relative path escape.
	if rEsc := runSyncUI(t, app, func() (string, bool) {
		return e.exportAssetsJSON("../outside", nil, nil, false)
	}); !rEsc.failed {
		t.Fatalf("expected path escape error, got %s", rEsc.text)
	}

	// Reject symlink destination dir.
	outside := t.TempDir()
	linkDest := filepath.Join(t.TempDir(), "link-out")
	if err := os.Symlink(outside, linkDest); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if rSym := runSyncUI(t, app, func() (string, bool) {
		return e.exportAssetsJSON(linkDest, nil, nil, false)
	}); !rSym.failed {
		t.Fatalf("expected symlink destDir error, got %s", rSym.text)
	}

	// Reject symlink inside destDir for an exported path.
	trickyDest := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(trickyDest, "assets")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if rInner := runSyncUI(t, app, func() (string, bool) {
		return e.exportAssetsJSON(trickyDest, []string{"images"}, nil, false)
	}); !rInner.failed {
		t.Fatalf("expected inner symlink error, got %s", rInner.text)
	}
}
