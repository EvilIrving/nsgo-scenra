package scenraview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

type fakePrimitiveState struct {
	bools    map[string]bool
	strings  map[string]string
	floats   map[string]float64
	overlays map[string]bool
}

func newFakePrimitiveState() *fakePrimitiveState {
	return &fakePrimitiveState{
		bools:    map[string]bool{},
		strings:  map[string]string{},
		floats:   map[string]float64{},
		overlays: map[string]bool{},
	}
}

func (s *fakePrimitiveState) Bool(id string, fallback bool) bool {
	if v, ok := s.bools[id]; ok {
		return v
	}
	return fallback
}
func (s *fakePrimitiveState) SetBool(id string, v bool) { s.bools[id] = v }

func (s *fakePrimitiveState) String(id string, fallback string) string {
	if v, ok := s.strings[id]; ok {
		return v
	}
	return fallback
}
func (s *fakePrimitiveState) SetString(id string, v string) { s.strings[id] = v }

func (s *fakePrimitiveState) Float(id string, fallback float64) float64 {
	if v, ok := s.floats[id]; ok {
		return v
	}
	return fallback
}
func (s *fakePrimitiveState) SetFloat(id string, v float64) { s.floats[id] = v }

func (s *fakePrimitiveState) OverlayOpen(id string, fallback bool) bool {
	if v, ok := s.overlays[id]; ok {
		return v
	}
	return fallback
}
func (s *fakePrimitiveState) SetOverlayOpen(id string, open bool) { s.overlays[id] = open }

func TestRenderPrimitiveRejectsNonPrimitives(t *testing.T) {
	for _, kind := range []string{"box", "text", "image", "button", "unknown"} {
		node, ok := renderPrimitive(flowfile.Element{Kind: kind}, "", core.Style{}, primitiveEnv{}, nil)
		if ok || node != nil {
			t.Errorf("renderPrimitive(%q) = (%v, %v), want (nil, false)", kind, node, ok)
		}
	}
}

func TestRenderPrimitiveAll15KindsAnd14Charts(t *testing.T) {
	assetsMap := map[string][]byte{
		"assets/sales.csv": []byte("month,a,b\nJan,10,4\nFeb,18,7\nMar,14,9\n"),
		"assets/rows.csv":  []byte("Name,Score\nAda,99\nLin,88\n"),
	}
	readAsset := func(rel string) ([]byte, bool) {
		b, ok := assetsMap[rel]
		return b, ok
	}
	state := newFakePrimitiveState()
	state.SetOverlayOpen("ov-sheet", true)

	samples := []struct {
		name string
		el   flowfile.Element
		key  string
	}{
		{"scroll-y", flowfile.Element{Kind: "scroll", Attrs: map[string]string{"axis": "y", "snap": "page"}, Children: []flowfile.Element{{Kind: "text", Text: "Header", Attrs: map[string]string{"sticky": "true"}}, {Kind: "text", Text: "Row"}}}, "sc-y"},
		{"scroll-x", flowfile.Element{Kind: "scroll", Attrs: map[string]string{"axis": "x", "scrollbar": "hidden"}}, "sc-x"},
		{"scroll-both", flowfile.Element{Kind: "scroll", Attrs: map[string]string{"axis": "both"}}, "sc-both"},
		{"chart-src", flowfile.Element{Kind: "chart", Attrs: map[string]string{"type": "line", "src": "assets/sales.csv"}}, "ch-src"},
		{"chart-empty", flowfile.Element{Kind: "chart", Attrs: map[string]string{"type": "bar"}}, "ch-empty"},
		{"table-inline", flowfile.Element{Kind: "table", Attrs: map[string]string{"columns": `[{"key":"name","label":"Name"},{"key":"score","label":"Score","align":"right"}]`, "rows": `[{"name":"Ada","score":99},{"name":"Lin","score":88}]`, "striped": "true", "sortable": "true", "selectable": "row", "pinLeft": "1"}}, "tb-inline"},
		{"table-src", flowfile.Element{Kind: "table", Attrs: map[string]string{"src": "assets/rows.csv", "selectable": "multi", "pinRight": "1"}}, "tb-src"},
		{"calendar-single", flowfile.Element{Kind: "calendar", Attrs: map[string]string{"mode": "single", "selected": "2026-12-21", "weekStart": "mon"}}, "cal-s"},
		{"calendar-range", flowfile.Element{Kind: "calendar", Attrs: map[string]string{"mode": "range", "selected": "2026-12-10..2026-12-21", "months": "2", "weekStart": "sun"}}, "cal-r"},
		{"calendar-month", flowfile.Element{Kind: "calendar", Attrs: map[string]string{"mode": "month", "selected": "2026-12"}}, "cal-m"},
		{"map-light", flowfile.Element{Kind: "map", Attrs: map[string]string{"center": "37.7749,-122.4194", "zoom": "13", "theme": "light", "pins": "37.7749,-122.4194:HQ;37.78,-122.41:Cafe", "route": "37.7749,-122.4194;37.778,-122.415;37.78,-122.41"}}, "map-l"},
		{"map-dark", flowfile.Element{Kind: "map", Attrs: map[string]string{"theme": "dark", "pins": "31.2304,121.4737:Bund"}}, "map-d"},
		{"map-muted", flowfile.Element{Kind: "map", Attrs: map[string]string{"theme": "muted"}}, "map-m"},
		{"overlay-sheet", flowfile.Element{Kind: "overlay", Attrs: map[string]string{"kind": "sheet", "side": "bottom", "trigger": "open-btn"}, Children: []flowfile.Element{{Kind: "text", Text: "Sheet body"}}}, "ov-sheet"},
		{"overlay-dialog", flowfile.Element{Kind: "overlay", Attrs: map[string]string{"kind": "dialog", "open": "true", "side": "center"}}, "ov-dlg"},
		{"overlay-popover", flowfile.Element{Kind: "overlay", Attrs: map[string]string{"kind": "popover", "open": "false", "side": "top"}}, "ov-pop"},
		{"overlay-drawer", flowfile.Element{Kind: "overlay", Attrs: map[string]string{"kind": "drawer", "open": "true", "side": "left"}}, "ov-drw"},
		{"overlay-toast", flowfile.Element{Kind: "overlay", Attrs: map[string]string{"kind": "toast", "open": "true", "side": "bottom"}}, "ov-tst"},
		{"switch", flowfile.Element{Kind: "switch", Attrs: map[string]string{"label": "Dark mode", "checked": "true"}}, "ctl-sw"},
		{"slider", flowfile.Element{Kind: "slider", Attrs: map[string]string{"label": "Volume", "min": "0", "max": "100", "step": "5", "value": "40"}}, "ctl-sl"},
		{"input", flowfile.Element{Kind: "input", Attrs: map[string]string{"label": "Email", "placeholder": "you@example.com", "value": "a@b.c"}}, "ctl-in"},
		{"input-multiline", flowfile.Element{Kind: "input", Attrs: map[string]string{"label": "Bio", "multiline": "true", "placeholder": "Write..."}}, "ctl-inm"},
		{"select", flowfile.Element{Kind: "select", Attrs: map[string]string{"label": "City", "options": "SF|NYC|Tokyo", "value": "Tokyo"}}, "ctl-sel"},
		{"checkbox", flowfile.Element{Kind: "checkbox", Attrs: map[string]string{"label": "Accept", "checked": "true"}}, "ctl-cb"},
		{"radio", flowfile.Element{Kind: "radio", Attrs: map[string]string{"label": "Plan", "options": "Free,Pro,Team", "value": "Pro", "variant": "row"}}, "ctl-rd"},
		{"segmented", flowfile.Element{Kind: "segmented", Attrs: map[string]string{"label": "View", "options": "Day|Week|Month", "value": "Week"}}, "ctl-seg"},
		{"progress-bar", flowfile.Element{Kind: "progress", Attrs: map[string]string{"label": "Upload", "min": "0", "max": "200", "value": "120"}}, "ctl-pb"},
		{"progress-ring", flowfile.Element{Kind: "progress", Attrs: map[string]string{"label": "Sync", "ring": "true", "value": "68", "variant": "lg"}}, "ctl-pr"},
		{"avatar", flowfile.Element{Kind: "avatar", Attrs: map[string]string{"label": "Ada Lovelace", "variant": "online"}}, "ctl-av"},
	}

	chartDataByType := map[string]string{
		"line":      "month,a,b\nJan,10,4\nFeb,18,7\nMar,14,9",
		"area":      "month,a,b\nJan,10,4\nFeb,18,7\nMar,14,9",
		"bar":       "month,a\nJan,10\nFeb,18\nMar,14",
		"stacked":   "month,a,b\nJan,10,4\nFeb,18,7\nMar,14,9",
		"grouped":   "month,a,b\nJan,10,4\nFeb,18,7\nMar,14,9",
		"hbar":      "month,a\nJan,10\nFeb,18\nMar,14",
		"pie":       "name,value\nA,40\nB,35\nC,25",
		"donut":     "name,value\nA,40\nB,35\nC,25",
		"scatter":   "x,y,size\n1,10,4\n2,22,9\n3,15,6",
		"heatmap":   "day,a,b,c\nMon,1,4,7\nTue,2,5,8",
		"radar":     "axis,a,b\nSpeed,80,60\nQuality,90,75\nCost,70,85",
		"sankey":    "source,target,value\nIn,A,60\nIn,B,40\nA,Out,60\nB,Out,40",
		"treemap":   "id,parent,value\nRoot,,0\nDocs,Root,40\nMedia,Root,60",
		"sparkline": "[4, 9, 6, 12, 10, 16]",
	}
	for _, ct := range flowfile.ChartTypes {
		attrs := map[string]string{
			"type":   ct,
			"data":   chartDataByType[ct],
			"legend": "bottom",
		}
		if ct == "donut" {
			attrs["inner"] = "0.55"
		}
		samples = append(samples, struct {
			name string
			el   flowfile.Element
			key  string
		}{
			name: "chart-" + ct,
			el:   flowfile.Element{Kind: "chart", Attrs: attrs},
			key:  "ch-" + ct,
		})
	}

	if !isOverlayTrigger(flowfile.Element{Kind: "overlay", Attrs: map[string]string{"trigger": "open-btn"}}) {
		t.Fatal("isOverlayTrigger returned false for overlay with trigger=")
	}
	if isOverlayTrigger(flowfile.Element{Kind: "overlay"}) {
		t.Fatal("isOverlayTrigger returned true for overlay without trigger=")
	}

	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run(mode, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				children := make([]core.Node, 0, len(samples))
				for _, tc := range samples {
					env := primitiveEnv{
						CX:          cx,
						Key:         tc.key,
						Dark:        dark,
						Interactive: true,
						ArtboardW:   390,
						ReadAsset:   readAsset,
						State:       state,
						TestID:      "prim-" + tc.name,
					}
					node, ok := renderPrimitive(tc.el, "", core.Style{Width: core.Pt(320), Height: core.Pt(200)}, env, func(el flowfile.Element) []core.Node {
						out := make([]core.Node, len(el.Children))
						for i, ch := range el.Children {
							out[i] = core.Text{Content: ch.Text}
						}
						return out
					})
					if !ok || node == nil {
						t.Fatalf("renderPrimitive(%s) returned (%v, %v)", tc.name, node, ok)
					}
					if sum := renderPrimitiveSummary(tc.el); strings.TrimSpace(sum) == "" {
						t.Fatalf("renderPrimitiveSummary(%s) is empty", tc.name)
					}
					children = append(children, node)
				}
				return core.View{
					Style:    core.Style{Width: core.Pt(400), Height: core.Pt(4000)},
					Children: children,
				}
			}, nsgotest.Size(400, 4400))
			app.WaitFor("id:prim-avatar", 3*time.Second)
		})
	}
}

func TestPrimitiveStateBindings(t *testing.T) {
	st := newFakePrimitiveState()
	env := primitiveEnv{Key: "k1", Interactive: true, State: st}

	getB, setB := primitiveBoolBinding(flowfile.Element{Kind: "switch", Attrs: map[string]string{"checked": "false"}}, env, "checked", false)
	if getB() {
		t.Fatal("initial bool = true, want false")
	}
	setB(true)
	if !getB() || !st.Bool("k1", false) {
		t.Fatal("bool binding did not persist to PrimitiveState")
	}

	getS, setS := primitiveStringBinding(flowfile.Element{Kind: "input", Attrs: map[string]string{"value": "hi"}}, env, "value", "")
	if getS() != "hi" {
		t.Fatalf("initial string = %q, want hi", getS())
	}
	setS("hello")
	if getS() != "hello" || st.String("k1", "") != "hello" {
		t.Fatal("string binding did not persist to PrimitiveState")
	}

	getF, setF := primitiveFloatBinding(flowfile.Element{Kind: "slider", Attrs: map[string]string{"value": "25"}}, env, "value", 0)
	if getF() != 25 {
		t.Fatalf("initial float = %v, want 25", getF())
	}
	setF(72.5)
	if getF() != 72.5 || st.Float("k1", 0) != 72.5 {
		t.Fatal("float binding did not persist to PrimitiveState")
	}

	// Non-interactive bindings must not mutate state.
	readOnlyEnv := primitiveEnv{Key: "k2", Interactive: false, State: st}
	_, setRO := primitiveBoolBinding(flowfile.Element{Kind: "checkbox"}, readOnlyEnv, "checked", false)
	if setRO != nil {
		t.Fatal("expected nil setter when Interactive=false")
	}
}

func TestVectorMapDrawsNonEmptyOps(t *testing.T) {
	spec, err := flowfile.ParseMapSpec(flowfile.Element{
		Kind: "map",
		Attrs: map[string]string{
			"center": "37.7749,-122.4194",
			"zoom":   "13",
			"pins":   "37.7749,-122.4194:Origin;37.781,-122.411:Dest",
			"route":  "37.7749,-122.4194;37.778,-122.415;37.781,-122.411",
			"theme":  "dark",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := core.NewDrawing(nil)
	drawVectorMap(d, core.Size{Width: 360, Height: 220}, spec, true, false)
	if len(d.Ops) < 20 {
		t.Fatalf("drawVectorMap emitted only %d ops, want >= 20", len(d.Ops))
	}
	hasPath, hasOrigin, hasDest := false, false, false
	for _, op := range d.Ops {
		switch op.Kind {
		case core.DrawMoveTo:
			hasPath = true
		case core.DrawFillText:
			if op.Text == "Origin" {
				hasOrigin = true
			}
			if op.Text == "Dest" {
				hasDest = true
			}
		}
	}
	if !hasPath || !hasOrigin || !hasDest {
		t.Fatalf("map drawing missing geometry: path=%v origin=%v dest=%v", hasPath, hasOrigin, hasDest)
	}
}

func makeTestAvatarPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetNRGBA(x, y, color.NRGBA{R: 220, G: 80, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func walkViews(v *nsgotest.View, fn func(*nsgotest.View)) {
	if v == nil {
		return
	}
	fn(v)
	for _, ch := range v.Children {
		walkViews(ch, fn)
	}
}

func TestAvatarLoadsPNGSVGAndRespectsSizeClass(t *testing.T) {
	pngBytes := makeTestAvatarPNG(t)
	svgBytes := []byte(`<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="var(--accent, #2563eb)"/></svg>`)
	readAsset := func(rel string) ([]byte, bool) {
		switch rel {
		case "assets/user.png":
			return pngBytes, true
		case "assets/user.svg":
			return svgBytes, true
		}
		return nil, false
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		envPNG := primitiveEnv{CX: cx, Key: "av-png", ReadAsset: readAsset, TestID: "av-png"}
		pngNode, _ := renderPrimitive(flowfile.Element{
			Kind:  "avatar",
			Attrs: map[string]string{"src": "assets/user.png", "label": "Ada Lovelace"},
		}, "size-16 border-2 border-white rounded-full", core.Style{}, envPNG, nil)

		envSVG := primitiveEnv{CX: cx, Key: "av-svg", ReadAsset: readAsset, TestID: "av-svg"}
		svgNode, _ := renderPrimitive(flowfile.Element{
			Kind:  "avatar",
			Attrs: map[string]string{"src": "assets/user.svg", "label": "Grace Hopper"},
		}, "w-10 h-10 rounded-full", core.Style{}, envSVG, nil)

		return core.View{
			Style:    core.Style{Width: core.Pt(300), Height: core.Pt(200), Gap: 8},
			Children: []core.Node{pngNode, svgNode},
		}
	}, nsgotest.Size(300, 200))

	avPNG := app.WaitFor("id:av-png", 3*time.Second)
	app.Settle()
	avPNG = app.Find("id:av-png")
	if avPNG.Frame.Size.Width != 64 || avPNG.Frame.Size.Height != 64 {
		t.Fatalf("avatar size-16 frame = %+v, want 64x64", avPNG.Frame.Size)
	}
	foundImage := false
	foundInitials := false
	walkViews(avPNG, func(v *nsgotest.View) {
		if len(v.Image.Source.Data) > 0 {
			foundImage = true
		}
		if v.Text == "AL" {
			foundInitials = true
		}
	})
	if !foundImage {
		t.Fatal("avatar with PNG src did not render core.Image with asset bytes")
	}
	if foundInitials {
		t.Fatal("avatar with valid PNG src fell back to initials")
	}

	avSVG := app.Find("id:av-svg")
	if avSVG.Frame.Size.Width != 40 || avSVG.Frame.Size.Height != 40 {
		t.Fatalf("avatar w-10 h-10 frame = %+v, want 40x40", avSVG.Frame.Size)
	}
	foundSVGOps := false
	walkViews(avSVG, func(v *nsgotest.View) {
		if len(v.Ops) > 0 {
			foundSVGOps = true
		}
	})
	if !foundSVGOps {
		t.Fatal("avatar with SVG src did not render vector ops")
	}
}

func TestChartDonutRightLegendHasNonZeroBoundsAndOps(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		env := primitiveEnv{CX: cx, Key: "donut-r", TestID: "donut-r"}
		node, _ := renderPrimitive(flowfile.Element{
			Kind: "chart",
			Attrs: map[string]string{
				"type":   "donut",
				"inner":  "0.58",
				"legend": "right",
				"colors": "#2563eb,#10b981,#f59e0b,#ef4444",
				"data":   "name,value\nUS,38.6\nCA,22.5\nMX,30.8\nOther,8.1",
			},
		}, "w-[320px] h-[160px]", core.Style{}, env, nil)
		return core.View{
			Style:    core.Style{Width: core.Pt(360), Height: core.Pt(200)},
			Children: []core.Node{node},
		}
	}, nsgotest.Size(360, 200))

	donut := app.WaitFor("id:donut-r", 3*time.Second)
	app.Settle()
	donut = app.Find("id:donut-r")
	canvasOps := 0
	maxCanvasW, maxCanvasH := core.Points(0), core.Points(0)
	walkViews(donut, func(v *nsgotest.View) {
		if len(v.Ops) > 0 {
			canvasOps += len(v.Ops)
			if v.Frame.Size.Width > maxCanvasW {
				maxCanvasW = v.Frame.Size.Width
			}
			if v.Frame.Size.Height > maxCanvasH {
				maxCanvasH = v.Frame.Size.Height
			}
		}
	})
	if maxCanvasW <= 0 || maxCanvasH <= 0 || canvasOps == 0 {
		t.Fatalf("donut with right legend rendered empty canvas: maxSize=%vx%v ops=%d", maxCanvasW, maxCanvasH, canvasOps)
	}
}

func TestChartBarCyclesExplicitColors(t *testing.T) {
	wantColors := []core.Color{
		core.RGB(0xef4444),
		core.RGB(0x22c55e),
		core.RGB(0x3b82f6),
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		env := primitiveEnv{CX: cx, Key: "bar-colors", TestID: "bar-colors"}
		node, _ := renderPrimitive(flowfile.Element{
			Kind: "chart",
			Attrs: map[string]string{
				"type":   "bar",
				"colors": "#ef4444,#22c55e,#3b82f6",
				"data":   "month,value\nJan,10\nFeb,20\nMar,15\nApr,25",
			},
		}, "w-[320px] h-[200px]", core.Style{}, env, nil)
		return core.View{
			Style:    core.Style{Width: core.Pt(360), Height: core.Pt(240)},
			Children: []core.Node{node},
		}
	}, nsgotest.Size(360, 240))

	barView := app.WaitFor("id:bar-colors", 3*time.Second)
	app.Settle()
	barView = app.Find("id:bar-colors")
	seen := map[core.Color]bool{}
	walkViews(barView, func(v *nsgotest.View) {
		for _, op := range v.Ops {
			if op.Kind == core.DrawFillColor {
				seen[op.Color] = true
			}
		}
	})
	for _, c := range wantColors {
		if !seen[c] {
			t.Fatalf("bar chart missing cycled color %#x; saw %v", c, seen)
		}
	}
}

func TestDistributeTableColumnWidthsFillsAvailable(t *testing.T) {
	sum := func(ws []core.Points) float64 {
		total := 0.0
		for _, w := range ws {
			total += float64(w)
		}
		return total
	}
	auto := specDistributeTableColumnWidths([]core.Points{0, 0, 0, 0, 0}, 760)
	if total := sum(auto); total < 758 || total > 760 {
		t.Fatalf("auto widths = %v (sum=%.1f), want fill near 760", auto, total)
	}
	mixed := specDistributeTableColumnWidths([]core.Points{100, 0, 0}, 700)
	if mixed[0] != 100 {
		t.Fatalf("fixed col changed: %v", mixed)
	}
	if total := sum(mixed); total < 698 || total > 700 {
		t.Fatalf("mixed widths = %v (sum=%.1f), want fill near 700", mixed, total)
	}
	scaled := specDistributeTableColumnWidths([]core.Points{100, 200}, 600)
	if total := sum(scaled); total < 598 || total > 600 {
		t.Fatalf("scaled explicit widths = %v (sum=%.1f), want fill near 600", scaled, total)
	}
	if scaled[1] <= scaled[0] {
		t.Fatalf("scaled widths lost proportion: %v", scaled)
	}
}

func TestThemeAccentPrecedenceAndControlTinting(t *testing.T) {
	varsBrand, err := flowfile.ParseVariables([]byte("variables:\n  brand: \"#10b981\"\n  primary: \"#3b82f6\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	thBrand := themeOf(varsBrand, nil)
	if thBrand.Light.Accent != core.RGB(0x10b981) {
		t.Fatalf("brand Accent = %#x, want #10b981", thBrand.Light.Accent)
	}
	if thBrand.Light.Colors["accentFill"] != core.RGB(0x10b981) {
		t.Fatalf("brand accentFill = %#x, want #10b981", thBrand.Light.Colors["accentFill"])
	}

	varsAccent, err := flowfile.ParseVariables([]byte("variables:\n  accent: \"#f97316\"\n  brand: \"#10b981\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	thAccent := themeOf(varsAccent, nil)
	if thAccent.Light.Accent != core.RGB(0xf97316) || thAccent.Light.Colors["accentFill"] != core.RGB(0xf97316) {
		t.Fatalf("accent did not beat brand: accent=%#x fill=%#x", thAccent.Light.Accent, thAccent.Light.Colors["accentFill"])
	}

	// Vertical slider detection and progress ring center text.
	if !specSliderIsVertical("w-8 h-40", core.Style{}, 0, 0) {
		t.Fatal("expected w-8 h-40 slider to be vertical")
	}
	if !specSliderIsVertical("", core.Style{Width: core.Pt(32), Height: core.Pt(180)}, 0, 0) {
		t.Fatal("expected explicit 32x180 slider to be vertical")
	}
	if specSliderIsVertical("w-40 h-8", core.Style{}, 0, 0) {
		t.Fatal("expected w-40 h-8 slider to stay horizontal")
	}

	accent := core.RGB(0xf97316)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		pal := uiPaletteWithAccent(accent)
		env := func(key string) primitiveEnv {
			return primitiveEnv{CX: cx, Key: key, TestID: key, Palette: pal, Interactive: true}
		}
		sw, _ := renderPrimitive(flowfile.Element{Kind: "switch", Attrs: map[string]string{"checked": "true", "label": "Push"}}, "", core.Style{}, env("sw-ac"), nil)
		cb, _ := renderPrimitive(flowfile.Element{Kind: "checkbox", Attrs: map[string]string{"checked": "true", "label": "Agree"}}, "", core.Style{}, env("cb-ac"), nil)
		rd, _ := renderPrimitive(flowfile.Element{Kind: "radio", Attrs: map[string]string{"options": "A,B", "value": "A"}}, "", core.Style{}, env("rd-ac"), nil)
		sl, _ := renderPrimitive(flowfile.Element{Kind: "slider", Attrs: map[string]string{"value": "60", "label": "EQ"}}, "w-8 h-40", core.Style{}, env("sl-v"), nil)
		pb, _ := renderPrimitive(flowfile.Element{Kind: "progress", Attrs: map[string]string{"value": "55", "label": "Sync"}}, "w-[200px]", core.Style{}, env("pb-ac"), nil)
		return core.View{
			Style:    core.Style{Width: core.Pt(320), Height: core.Pt(420), Gap: 8},
			Children: []core.Node{sw, cb, rd, sl, pb},
		}
	}, nsgotest.Size(320, 420))
	app.WaitFor("id:pb-ac", 3*time.Second)
	app.Settle()

	slView := app.Find("id:sl-v")
	if slView.Frame.Size.Height <= slView.Frame.Size.Width {
		t.Fatalf("vertical slider frame = %+v, want taller than wide", slView.Frame.Size)
	}
	for _, id := range []string{"cb-ac", "rd-ac", "pb-ac"} {
		foundAccent := false
		walkViews(app.Find("id:"+id), func(v *nsgotest.View) {
			if v.Style.Background == accent {
				foundAccent = true
			}
		})
		if !foundAccent {
			t.Fatalf("control %s did not apply project accent %#x", id, accent)
		}
	}
}

func uiPaletteWithAccent(accent core.Color) ui.Palette {
	return ui.Palette{
		Background: core.RGB(0xffffff),
		Surface:    core.RGB(0xffffff),
		Text:       core.RGB(0x111114),
		Muted:      core.RGB(0x6b7280),
		Border:     core.RGBA(0x111114, 0.14),
		Accent:     accent,
		AccentFill: accent,
		OnAccent:   core.RGB(0xffffff),
	}
}

func TestProgressRingCenterLabelAndSegmentedAccent(t *testing.T) {
	accent := core.RGB(0xf97316)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		base := core.DefaultTheme()
		cp := base.Clone()
		cp.Light.Accent = accent
		cp.Light.SetColor("accentFill", accent)
		cx.SetTheme(cp)
		envRing := primitiveEnv{CX: cx, Key: "pr-72", TestID: "pr-72"}
		ringNode, _ := renderPrimitive(flowfile.Element{
			Kind:  "progress",
			Attrs: map[string]string{"ring": "true", "value": "72", "variant": "lg"},
		}, "", core.Style{}, envRing, nil)

		envEmpty := primitiveEnv{CX: cx, Key: "pr-empty", TestID: "pr-empty"}
		emptyNode, _ := renderPrimitive(flowfile.Element{
			Kind:  "progress",
			Attrs: map[string]string{"ring": "true", "value": "72", "label": ""},
		}, "", core.Style{}, envEmpty, nil)

		envSeg := primitiveEnv{CX: cx, Key: "seg-ac", TestID: "seg-ac"}
		segNode, _ := renderPrimitive(flowfile.Element{
			Kind:  "segmented",
			Attrs: map[string]string{"options": "Day|Week|Month", "value": "Week"},
		}, "w-[240px]", core.Style{}, envSeg, nil)

		return core.View{
			Style:    core.Style{Width: core.Pt(300), Height: core.Pt(300), Gap: 12},
			Children: []core.Node{ringNode, emptyNode, segNode},
		}
	}, nsgotest.Size(300, 300))

	app.WaitFor("id:pr-72", 3*time.Second)
	app.Settle()
	ring := app.Find("id:pr-72")
	found72 := false
	walkViews(ring, func(v *nsgotest.View) {
		if v.Text == "72%" {
			found72 = true
		}
	})
	if !found72 {
		t.Fatal("progress ring did not render centered 72% label")
	}

	empty := app.Find("id:pr-empty")
	walkViews(empty, func(v *nsgotest.View) {
		if v.Text == "72%" {
			t.Fatal("progress ring with explicit empty label=\"\" should omit center text")
		}
	})

	seg := app.Find("id:seg-ac")
	foundAccent := false
	walkViews(seg, func(v *nsgotest.View) {
		if v.Style.Background == accent {
			foundAccent = true
		}
	})
	if !foundAccent {
		t.Fatal("segmented control active indicator did not use project accent fill")
	}
}

func TestCalendarEnglishLabelsAndCheckHelpers(t *testing.T) {
	if got := specResolveCalendarLang(flowfile.Element{Kind: "calendar"}, primitiveEnv{}); got != "en" {
		t.Fatalf("specResolveCalendarLang default = %q, want en", got)
	}
	if got := specCalendarMonthTitle("en", 2026, 12, true); got != "December 2026" {
		t.Fatalf("specCalendarMonthTitle(en) = %q, want December 2026", got)
	}
	if got := specCalendarWeekdayLabel("en", 1); got != "Mon" {
		t.Fatalf("specCalendarWeekdayLabel(en, 1) = %q, want Mon", got)
	}
	if got := specCalendarWeekdayLabel("zh-Hans", 1); got != "一" {
		t.Fatalf("specCalendarWeekdayLabel(zh-Hans, 1) = %q, want 一", got)
	}

	files := []fileView{
		{
			path: "cal.scenra",
			file: flowfile.File{
				Screens: []flowfile.Screen{{
					UI: []flowfile.Element{
						{Kind: "calendar", Attrs: map[string]string{"mode": "range"}},
						{Kind: "icon", Text: "custom:missing-logo"},
						{Kind: "icon", Text: "sf:nonexistent.symbol"},
						{Kind: "icon", Text: "custom:present-logo"},
					},
				}},
			},
		},
	}
	keep := func(fileView) bool { return true }
	modeVars, err := flowfile.ParseVariables([]byte("variables: {}\n"))
	if err != nil {
		t.Fatalf("ParseVariables: %v", err)
	}
	modePics := assets{flowfile.VariablesFile: {vars: modeVars}}
	if report := problems(files, nil, modePics, nil, keep); strings.Contains(report, "there is no such mode") {
		t.Fatalf("calendar mode=\"range\" reported as unknown variable mode:\n%s", report)
	}
	// Non-calendar mode="range" must remain reported.
	mixed := []fileView{
		{
			path: "cal.scenra",
			file: flowfile.File{
				Screens: []flowfile.Screen{{
					UI: []flowfile.Element{
						{Kind: "calendar", Attrs: map[string]string{"mode": "range"}},
						{Kind: "box", Attrs: map[string]string{"mode": "range"}},
					},
				}},
			},
		},
	}
	if report := problems(mixed, nil, modePics, nil, keep); !strings.Contains(report, "there is no such mode") {
		t.Fatalf("non-calendar mode=\"range\" was not reported:\n%s", report)
	}

	pics := assets{
		"assets/icons/present-logo.svg": {data: []byte(`<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8"/></svg>`)},
	}
	iconReport := iconAssetProblems(files, pics, keep)
	if !strings.Contains(iconReport, `custom:missing-logo`) {
		t.Fatalf("expected missing custom:missing-logo in:\n%s", iconReport)
	}
	if !strings.Contains(iconReport, `sf:nonexistent.symbol`) {
		t.Fatalf("expected missing sf:nonexistent.symbol in:\n%s", iconReport)
	}
	if strings.Contains(iconReport, `custom:present-logo`) {
		t.Fatalf("present custom:present-logo falsely flagged:\n%s", iconReport)
	}
}

func TestMapAutoDarkAndOverlayChrome(t *testing.T) {
	darkAuto := resolveMapPalette("auto", true)
	darkExplicit := resolveMapPalette("dark", true)
	lightExplicit := resolveMapPalette("light", true)
	if darkAuto != darkExplicit {
		t.Fatalf("map theme=\"auto\" in dark mode = %+v, want dark %+v", darkAuto, darkExplicit)
	}
	if lightExplicit == darkExplicit {
		t.Fatal("explicit map theme=\"light\" should stay light in dark mode")
	}

	if !specSheetHasGrabber([]flowfile.Element{{Kind: "box", Attrs: map[string]string{"class": "w-9 h-1 rounded-full bg-border"}}}) {
		t.Fatal("expected direct thin rounded bar to be recognized as sheet grabber")
	}
	if !specSheetHasGrabber([]flowfile.Element{{
		Kind:     "box",
		Attrs:    map[string]string{"class": "items-center py-2"},
		Children: []flowfile.Element{{Kind: "box", Attrs: map[string]string{"class": "w-10 h-[4px] rounded-full bg-muted"}}},
	}}) {
		t.Fatal("expected wrapped thin rounded bar to be recognized as sheet grabber")
	}
	if !specElementHasOwnSurface(flowfile.Element{Kind: "box", Attrs: map[string]string{"class": "bg-card rounded-xl px-4 py-2"}}) {
		t.Fatal("expected toast child with bg-card to report own surface")
	}
	if specElementHasOwnSurface(flowfile.Element{Kind: "text", Text: "Saved", Attrs: map[string]string{"class": "bg-transparent"}}) {
		t.Fatal("bg-transparent should not count as own surface")
	}
}

func TestScrollStickyDoesNotHoistAboveBottomTabBar(t *testing.T) {
	// Verify renderScrollPrimitive itself does not set Position=Sticky on the container.
	scrollNode := renderScrollPrimitive(
		flowfile.Element{Kind: "scroll", Attrs: map[string]string{"axis": "y", "sticky": "true", "scrollbar": "hidden"}},
		"flex-1",
		core.Style{},
		primitiveEnv{},
		nil,
	)
	sc, ok := scrollNode.(core.Scroll)
	if !ok {
		t.Fatalf("renderScrollPrimitive returned %T, want core.Scroll", scrollNode)
	}
	if sc.Style.Position == core.Sticky {
		t.Fatalf("scroll container set Position=Sticky; would hoist above sibling absolute bottom-0 tab bar")
	}

	src := `design name="Feed" device=phone width=390 height=844 class="bg-background text-foreground"
box class="flex-1 relative"
  scroll axis=y sticky=true scrollbar=hidden class="flex-1"
    box class="h-[1100px] bg-white"
      text "Long Feed Content"
    end
  end
  box class="absolute bottom-0 left-0 right-0 h-[72px] bg-white border-t border-border"
    text "Home Tab"
  end
end
`
	file, err := flowfile.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel := stillSelection(cx, file.Screens, nil, nil)
		return screenView(cx, file, 0, sel)
	}, nsgotest.Size(390, 844))
	app.WaitFor("text:Home Tab", 3*time.Second)
	app.Settle()

	root := app.Find("id:frame-0")
	scrollIdx, tabIdx := -1, -1
	var parentFrame, tabFrame core.Bounds
	walkViews(root, func(v *nsgotest.View) {
		if v.Props.TestID != "element-0/0" {
			return
		}
		parentFrame = v.Frame
		for i, ch := range v.Children {
			if ch.Props.TestID == "element-0/0.0" {
				scrollIdx = i
			}
			if ch.Props.TestID == "element-0/0.1" {
				tabIdx = i
				tabFrame = ch.Frame
			}
		}
	})
	if scrollIdx < 0 || tabIdx < 0 {
		t.Fatalf("missing scroll/tabBar children: scrollIdx=%d tabIdx=%d", scrollIdx, tabIdx)
	}
	if tabIdx <= scrollIdx {
		t.Fatalf("tab bar index %d is not after scroll index %d (scroll would paint over tab bar)", tabIdx, scrollIdx)
	}
	if tabFrame.Origin.Y+tabFrame.Size.Height != parentFrame.Size.Height || tabFrame.Size.Width != parentFrame.Size.Width || tabFrame.Size.Height < 70 {
		t.Fatalf("tab bar frame = %+v inside parent %+v, want pinned flush to bottom and full width", tabFrame, parentFrame)
	}
}

func TestVerticalSliderCircularThumbContainmentAndNoWrapLabel(t *testing.T) {
	// Direct node check for WhiteSpaceNoWrap and MaxLines=1 on label and readout.
	rawNode := renderSliderPrimitive(flowfile.Element{
		Kind:  "slider",
		Attrs: map[string]string{"label": "3.6 kHz", "value": "66", "min": "0", "max": "100", "step": "1"},
	}, "h-28 w-8", core.Style{}, primitiveEnv{Key: "eq3600"})
	frameView, ok := rawNode.(core.View)
	if !ok || len(frameView.Children) != 1 {
		t.Fatalf("unexpected slider frame node: %T", rawNode)
	}
	colView, ok := frameView.Children[0].(core.View)
	if !ok || len(colView.Children) != 3 {
		t.Fatalf("unexpected vertical slider layout node: %T", frameView.Children[0])
	}
	lblNode, ok := colView.Children[0].(core.Text)
	if !ok || lblNode.Style.WhiteSpace != core.WhiteSpaceNoWrap || lblNode.MaxLines != 1 {
		t.Fatalf("vertical slider label = %+v, want WhiteSpaceNoWrap and MaxLines=1", colView.Children[0])
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		env := primitiveEnv{CX: cx, Key: "eq60", TestID: "eq-card", Interactive: true}
		sl, _ := renderPrimitive(flowfile.Element{
			Kind:  "slider",
			Attrs: map[string]string{"label": "60 Hz", "value": "72", "min": "0", "max": "100", "step": "1"},
		}, "h-28 w-8", core.Style{}, env, nil)
		return core.View{
			Style:    core.Style{Width: core.Pt(120), Height: core.Pt(160), Padding: core.All(12)},
			Children: []core.Node{sl},
		}
	}, nsgotest.Size(120, 160))

	card := app.WaitFor("id:eq-card", 3*time.Second)
	app.Settle()
	card = app.Find("id:eq-card")

	var foundLabel, foundValue, foundThumb bool
	walkViews(card, func(v *nsgotest.View) {
		if v.Text == "60 Hz" {
			foundLabel = true
			if v.MaxLines != 1 {
				t.Errorf("vertical slider label MaxLines = %d, want 1", v.MaxLines)
			}
			if v.Frame.Size.Height > 18 {
				t.Errorf("vertical slider label wrapped (height=%.1f > 18)", v.Frame.Size.Height)
			}
		}
		if v.Text == "72" {
			foundValue = true
			if v.Frame.Origin.Y+v.Frame.Size.Height > card.Frame.Size.Height+1 {
				t.Errorf("vertical slider value bottom %.1f overflows card height %.1f", v.Frame.Origin.Y+v.Frame.Size.Height, card.Frame.Size.Height)
			}
		}
		if v.Props.Role == core.RoleAdjustable {
			foundThumb = true
			if v.Frame.Size.Width != v.Frame.Size.Height {
				t.Errorf("vertical slider thumb = %.1fx%.1f, want 1:1 circle", v.Frame.Size.Width, v.Frame.Size.Height)
			}
			if v.Style.CornerRadius*2 < v.Frame.Size.Width {
				t.Errorf("vertical slider thumb corner radius %.1f is not circular for width %.1f", v.Style.CornerRadius, v.Frame.Size.Width)
			}
		}
	})
	if !foundLabel || !foundValue || !foundThumb {
		t.Fatalf("missing vertical slider parts: label=%v value=%v thumb=%v", foundLabel, foundValue, foundThumb)
	}
}

func TestSheetGrabberDedupNestedHeader(t *testing.T) {
	// Header column containing a grabber pill followed by a title row.
	commentsHeader := []flowfile.Element{
		{
			Kind:  "box",
			Attrs: map[string]string{"class": "items-center gap-2"},
			Children: []flowfile.Element{
				{Kind: "box", Attrs: map[string]string{"class": "w-9 h-1 rounded-full bg-border"}},
				{Kind: "box", Attrs: map[string]string{"class": "w-full flex-row items-center justify-between"}},
			},
		},
	}
	if !specSheetHasGrabber(commentsHeader) {
		t.Fatal("expected 2-child centered sheet header with grabber pill to be detected")
	}

	// Padded outer wrapper around centered header column.
	paddedHeader := []flowfile.Element{
		{
			Kind:     "box",
			Attrs:    map[string]string{"class": "px-4 pt-2 gap-3"},
			Children: commentsHeader,
		},
	}
	if !specSheetHasGrabber(paddedHeader) {
		t.Fatal("expected grabber inside padded sheet column to be detected")
	}

	// Negative case: horizontal flex-row holding a small rounded pill next to content.
	nonGrabberRow := []flowfile.Element{
		{
			Kind:  "box",
			Attrs: map[string]string{"class": "flex-row items-center gap-2"},
			Children: []flowfile.Element{
				{Kind: "box", Attrs: map[string]string{"class": "w-9 h-1 rounded-full bg-primary"}},
				{Kind: "text", Text: "Step 1"},
			},
		},
	}
	if specSheetHasGrabber(nonGrabberRow) {
		t.Fatal("horizontal flex-row pill should not be detected as sheet grabber")
	}
}

func TestChartDarkContrastLiftAndCamelCaseLegend(t *testing.T) {
	darkCard := core.RGB(0x1c1f26)
	lifted := specLiftChartSeriesColor(core.RGB(0x1c1c1c), darkCard, true)
	if lifted != core.RGB(0xe5e7eb) {
		t.Fatalf("near-black dark series lifted to %#x, want #e5e7eb", lifted)
	}
	// Light mode leaves explicit dark series untouched.
	if got := specLiftChartSeriesColor(core.RGB(0x1c1c1c), core.RGB(0xffffff), false); got != core.RGB(0x1c1c1c) {
		t.Fatalf("light mode altered #1c1c1c to %#x", got)
	}
	// High-contrast dark color stays untouched.
	if got := specLiftChartSeriesColor(core.RGB(0xbaedbd), darkCard, true); got != core.RGB(0xbaedbd) {
		t.Fatalf("high-contrast #baedbd altered to %#x", got)
	}
	// Chromatic dark blue is lifted to >= 3.0:1 while staying blue-dominant.
	darkBlue := core.RGB(0x172554)
	liftedBlue := specLiftChartSeriesColor(darkBlue, darkCard, true)
	if cr := colorContrastRatio(opaqueColor(liftedBlue), opaqueColor(darkCard)); cr < 3.0 {
		t.Fatalf("lifted chromatic blue %#x contrast %.2f < 3.0", liftedBlue, cr)
	}
	if ((liftedBlue >> 8) & 0xff) <= ((liftedBlue >> 24) & 0xff) {
		t.Fatalf("lifted chromatic blue %#x lost blue hue dominance", liftedBlue)
	}

	cases := map[string]string{
		"thisYear":      "This Year",
		"lastYear":      "Last Year",
		"avgOrderValue": "Avg Order Value",
		"iOS":           "iOS",
		"macOS":         "macOS",
		"YouTube":       "YouTube",
		"United States": "United States",
		"This year":     "This year",
		"US":            "US",
	}
	for in, want := range cases {
		if got := specHumanizeSeriesLabel(in); got != want {
			t.Errorf("specHumanizeSeriesLabel(%q) = %q, want %q", in, got, want)
		}
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		env := primitiveEnv{CX: cx, Key: "ch-dark", Dark: true, TestID: "ch-dark"}
		node, _ := renderPrimitive(flowfile.Element{
			Kind: "chart",
			Attrs: map[string]string{
				"type":   "line",
				"legend": "bottom",
				"colors": "#1c1c1c,#95a4fc",
				"data":   "month,thisYear,lastYear\nJan,10,8\nFeb,15,12",
			},
		}, "w-[320px] h-[180px]", core.Style{}, env, nil)
		return core.View{
			Style:    core.Style{Width: core.Pt(360), Height: core.Pt(220)},
			Children: []core.Node{node},
		}
	}, nsgotest.Size(360, 220))
	ch := app.WaitFor("id:ch-dark", 3*time.Second)
	app.Settle()
	ch = app.Find("id:ch-dark")
	var foundThis, foundLast, foundRaw bool
	walkViews(ch, func(v *nsgotest.View) {
		switch v.Text {
		case "This Year":
			foundThis = true
		case "Last Year":
			foundLast = true
		case "thisYear", "lastYear":
			foundRaw = true
		}
	})
	if !foundThis || !foundLast || foundRaw {
		t.Fatalf("legend humanization failed: ThisYear=%v LastYear=%v raw=%v", foundThis, foundLast, foundRaw)
	}
}
