package scenraview

import (
	"bytes"
	"log"
	"math"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
	uiflow "github.com/nsgo-dev/nsgo/ui/flow"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func testUIPalette(dark bool) ui.Palette {
	if dark {
		return ui.Palette{
			Background: core.RGB(0x0f0f14),
			Surface:    core.RGB(0x1d1c25),
			Text:       core.RGB(0xf4f3f8),
			Muted:      core.RGBA(0xf4f3f8, 0.55),
			Border:     core.RGBA(0xf4f3f8, 0.16),
			Accent:     core.RGB(0xc8ff2e),
			Danger:     core.RGB(0xff5a5f),
		}
	}
	return ui.Palette{
		Background: core.RGB(0xf2f2f7),
		Surface:    core.RGB(0xffffff),
		Text:       core.RGB(0x111114),
		Muted:      core.RGBA(0x111114, 0.55),
		Border:     core.RGBA(0x111114, 0.16),
		Accent:     core.RGB(0x111114),
		Danger:     core.RGB(0xd12f3b),
	}
}

func testContrastRatio(a, b core.Color) float64 {
	lum := func(c core.Color) float64 {
		r, g, bl, _ := c.Components()
		lin := func(v float64) float64 {
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(bl)
	}
	l1, l2 := lum(a), lum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestFlowSemanticNodeThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := testUIPalette(dark)
		kinds := []string{"start", "end", "decision", "data", "note", "task", ""}
		gotAccent := map[string]core.Color{}
		for _, kind := range kinds {
			nt := flowNodeThemeFromPalette(kind, "", dark, p)
			if nt.icon == nil {
				t.Errorf("dark=%v kind=%q: nil icon", dark, kind)
			}
			if _, _, _, a := nt.bg.Components(); a < 0.99 {
				t.Errorf("dark=%v kind=%q: background alpha=%v, want opaque", dark, kind, a)
			}
			if _, _, _, a := nt.border.Components(); a < 0.99 {
				t.Errorf("dark=%v kind=%q: border alpha=%v, want opaque", dark, kind, a)
			}
			if nt.borderWidth <= 0 {
				t.Errorf("dark=%v kind=%q: borderWidth=%v, want > 0", dark, kind, nt.borderWidth)
			}
			if kind == "note" && nt.borderStyle != core.BorderDashed {
				t.Errorf("dark=%v note borderStyle=%v, want BorderDashed", dark, nt.borderStyle)
			}
			if kind != "note" && nt.borderStyle != core.BorderSolid {
				t.Errorf("dark=%v kind=%q borderStyle=%v, want BorderSolid", dark, kind, nt.borderStyle)
			}
			gotAccent[kind] = nt.accent
		}
		seen := map[core.Color]string{}
		for _, kind := range []string{"start", "end", "decision", "data", "note"} {
			c := gotAccent[kind]
			if prev, dup := seen[c]; dup {
				t.Errorf("dark=%v: kinds %q and %q share accent %#x", dark, prev, kind, c)
			}
			seen[c] = kind
		}
		wantEnd := core.RGB(0x16a34a)
		wantRose := core.RGB(0xe11d48)
		if dark {
			wantEnd = core.RGB(0x4ade80)
			wantRose = core.RGB(0xfb7185)
		}
		if gotAccent["end"] != wantEnd {
			t.Errorf("dark=%v positive end accent = %#x, want emerald-lime %#x", dark, gotAccent["end"], wantEnd)
		}
		if er, eg, eb, _ := gotAccent["end"].Components(); eg <= er || eg <= eb {
			t.Errorf("dark=%v end accent %#x is not green-dominant", dark, gotAccent["end"])
		}
		for _, negKind := range []string{"cancel", "discard", "error"} {
			nt := flowNodeThemeFromPalette(negKind, "", dark, p)
			if nt.accent != wantRose {
				t.Errorf("dark=%v kind=%q accent = %#x, want rose %#x", dark, negKind, nt.accent, wantRose)
			}
		}
		endBlocked := flowNodeThemeFromPalette("end", "blocked", dark, p)
		if endBlocked.accent != wantRose {
			t.Errorf("dark=%v end+blocked accent = %#x, want rose %#x", dark, endBlocked.accent, wantRose)
		}
		done := flowNodeThemeFromPalette("task", "done", dark, p)
		if done.accent != wantEnd {
			t.Errorf("dark=%v task+done accent = %#x, want emerald-lime %#x", dark, done.accent, wantEnd)
		}
		doing := flowNodeThemeFromPalette("task", "doing", dark, p)
		blocked := flowNodeThemeFromPalette("task", "blocked", dark, p)
		if blocked.accent != wantRose {
			t.Errorf("dark=%v task+blocked accent = %#x, want rose %#x", dark, blocked.accent, wantRose)
		}
		if _, _, _, a := blocked.border.Components(); a < 0.99 {
			t.Errorf("dark=%v task+blocked border alpha=%v, want opaque", dark, a)
		}
		if doing.borderWidth != 1.5 || blocked.borderWidth != 1.5 {
			t.Errorf("dark=%v: doing=%v blocked=%v, want 1.5 border width", dark, doing.borderWidth, blocked.borderWidth)
		}
		if doing.border == blocked.border {
			t.Errorf("dark=%v: doing and blocked share border %#x", dark, doing.border)
		}
	}
}

func TestFlowBoardRoutesThroughRouteFlow(t *testing.T) {
	fl := cyclicGestureFlow()
	file := flowfile.File{Kind: flowfile.Chart, Flows: []flowfile.Flow{fl}}
	want := RouteFlow(fl, flowRouteOptionsFor(fl))
	wantSize := flowBoardRoutedSize(file, 0)
	if float64(wantSize.Width) != want.Width || float64(wantSize.Height) != want.Height {
		t.Fatalf("flowBoardRoutedSize = %+v, want %gx%g", wantSize, want.Width, want.Height)
	}

	st := &uiflow.State{}
	selected := ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		board, _ := flowBoard(
			cx,
			func() flowfile.File { return file },
			func() assets { return nil },
			func(int) *uiflow.State { return st },
			func() float64 { return 1 },
			func(_ int, _ func() core.Point, d *uiflow.Diagram) {
				d.Selected = func() string { return selected }
				d.OnSelect = func(id string) { selected = id }
			},
			"routed-board",
		)
		return core.View{Style: core.Style{Width: core.Pt(1600), Height: core.Pt(1000)}, Children: []core.Node{board}}
	}, nsgotest.Size(1600, 1000))
	app.WaitFor("id:flow-canvas-0", 2*time.Second)

	rs := routedFlowStateFor(st)
	if rs == nil || !rs.Ready() {
		t.Fatalf("routedFlowStateFor returned %+v, want ready state", rs)
	}
	got := rs.Graph()
	if got == nil || len(got.Nodes) != 9 || len(got.Edges) != 18 {
		t.Fatalf("routed graph = %+v, want 9 nodes and 18 edges", got)
	}
	if got.Width != want.Width || got.Height != want.Height {
		t.Fatalf("board graph size = %gx%g, want %gx%g", got.Width, got.Height, want.Width, want.Height)
	}
	idle, ok := got.Node("idle")
	if !ok {
		t.Fatal("missing idle node in routed graph")
	}
	idlePt := core.Point{X: core.Points(idle.X + idle.W/2), Y: core.Points(idle.Y + idle.H/2)}
	if hit := rs.NodeAt(idlePt); hit != "idle" {
		t.Fatalf("NodeAt(idle center) = %q, want idle", hit)
	}
	if !rs.Press(idlePt, core.PressEvent{Clicks: 1}) || selected != "idle" {
		t.Fatalf("Press(idle center) selected=%q, want idle", selected)
	}
	rs.Hover(idlePt, true)
	if rs.Hovered() != "idle" || rs.HoveredEdge() != -1 {
		t.Fatalf("Hover(idle) got node=%q edge=%d", rs.Hovered(), rs.HoveredEdge())
	}
	var pillEdge *RoutedEdge
	for i := range got.Edges {
		if !got.Edges[i].LabelRect.empty() {
			pillEdge = &got.Edges[i]
			break
		}
	}
	if pillEdge == nil {
		t.Fatal("expected at least one routed edge with a label pill")
	}
	edgePt := core.Point{X: core.Points(pillEdge.LabelRect.X + 2), Y: core.Points(pillEdge.LabelRect.Y + 2)}
	rs.Hover(edgePt, true)
	if rs.Hovered() != "" || rs.HoveredEdge() != pillEdge.Index {
		t.Fatalf("Hover(edge pill) got node=%q edge=%d, want edge %d", rs.Hovered(), rs.HoveredEdge(), pillEdge.Index)
	}
	if sz := app.Find("id:flow-0").Bounds().Size; sz.Width != core.Points(want.Width) || sz.Height != core.Points(want.Height) {
		t.Fatalf("flow-0 bounds size = %vx%v, want %gx%g", sz.Width, sz.Height, want.Width, want.Height)
	}
}

func TestFlowLookEdgeLabelContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := testUIPalette(dark)
		look := flowLookFromPalette(dark, p)
		for name, c := range map[string]core.Color{
			"Line":            look.Line,
			"Emphasis":        look.Emphasis,
			"Label":           look.Label,
			"LabelBackground": look.LabelBackground,
			"LabelBorder":     look.LabelBorder,
		} {
			if _, _, _, a := c.Components(); a < 0.99 {
				t.Errorf("dark=%v %s alpha=%v, want opaque", dark, name, a)
			}
		}
		if ratio := testContrastRatio(look.Label, look.LabelBackground); ratio < 4.5 {
			t.Errorf("dark=%v edge label contrast=%v, want >= 4.5", dark, ratio)
		}
		if dark && look.LabelBackground == opaqueColor(p.Background) {
			t.Errorf("dark edge label background matches canvas background %#x", look.LabelBackground)
		}
		if look.LabelBorder == look.LabelBackground {
			t.Errorf("dark=%v edge label border matches pill background %#x", dark, look.LabelBorder)
		}
	}
}

func TestFlowBackEdgeIndices(t *testing.T) {
	nodes := []flowfile.Node{
		{ID: "idle"},
		{ID: "cart"},
		{ID: "pay"},
	}
	edges := []flowfile.Edge{
		{From: "idle", To: "cart"},
		{From: "cart", To: "pay"},
		{From: "pay", To: "cart", Dashed: true},
	}
	back := backEdgeIndices(nodes, edges)
	if len(back) != 1 || !back[2] {
		t.Fatalf("backEdgeIndices = %v, want only index 2", back)
	}
}

func TestSVGAssetScanningAndDimensions(t *testing.T) {
	const iconSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="18 18 72 72"><circle cx="54" cy="54" r="30"/></svg>`
	const viewBoxSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0, 0, 120.4, 60.6"></svg>`
	const aspectSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="200px" viewBox="0 0 100 50"></svg>`

	if w, h := decodeSVGSize([]byte(iconSVG)); w != 1024 || h != 1024 {
		t.Fatalf("iconSVG size = (%d, %d), want (1024, 1024)", w, h)
	}
	if w, h := decodeSVGSize([]byte(viewBoxSVG)); w != 120 || h != 61 {
		t.Fatalf("viewBoxSVG size = (%d, %d), want (120, 61)", w, h)
	}
	if w, h := decodeSVGSize([]byte(aspectSVG)); w != 200 || h != 100 {
		t.Fatalf("aspectSVG size = (%d, %d), want (200, 100)", w, h)
	}

	dir := folderOfFiles(t, map[string]string{
		"home.scenra":     "design\n",
		"assets/logo.svg": iconSVG,
	})
	_, _, diskPics, _, _, _ := scan(dir, nil)
	logo, ok := diskPics["assets/logo.svg"]
	if !ok || !logo.present() {
		t.Fatalf("disk scan missed assets/logo.svg: ok=%v asset=%+v", ok, logo)
	}
	if logo.blob == nil || len(logo.data) != 0 {
		t.Fatalf("disk svg should load lazily via blob, got blob=%v dataLen=%d", logo.blob, len(logo.data))
	}
	if w, h := logo.dimensions(); w != 1024 || h != 1024 {
		t.Fatalf("lazy disk svg dimensions = (%d, %d), want (1024, 1024)", w, h)
	}

	mem := fstest.MapFS{
		"home.scenra":     {Data: []byte("design\n")},
		"assets/mark.svg": {Data: []byte(viewBoxSVG)},
	}
	_, _, memPics, _, _, _ := tree{files: mem}.scan(".", nil)
	mark, ok := memPics["assets/mark.svg"]
	if !ok || !mark.present() {
		t.Fatalf("fs scan missed assets/mark.svg: ok=%v asset=%+v", ok, mark)
	}
	if w, h := mark.dimensions(); w != 120 || h != 61 {
		t.Fatalf("fs svg dimensions = (%d, %d), want (120, 61)", w, h)
	}
}

func TestVariablesColorTokensNoUnknownClassWarning(t *testing.T) {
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
	vars, err := flowfile.ParseVariables([]byte(varsYAML))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(prev)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			modal(cx, func(*core.Scope) core.Node {
				return core.View{TestID: "light-box", Class: "bg-surface-1 border border-focus-olive-stroke",
					Children: []core.Node{core.Text{TestID: "light-text", Content: "Hi", Class: "text-text-1"}}}
			}, vars, nil, "light", core.AppearanceSystem),
			modal(cx, func(*core.Scope) core.Node {
				return core.View{TestID: "dark-box", Class: "bg-surface-1 border border-focus-olive-stroke",
					Children: []core.Node{core.Text{TestID: "dark-text", Content: "Hi", Class: "text-text-1"}}}
			}, vars, nil, "dark", core.AppearanceSystem),
		}}
	}, nsgotest.Size(320, 200))
	app.WaitFor("id:dark-text", 2*time.Second)

	if strings.Contains(output.String(), "unknown class") {
		t.Fatalf("unexpected unknown class warning:\n%s", output.String())
	}
	if got := app.Find("id:light-box").Style.Background; got != core.RGB(0xffffff) {
		t.Errorf("light bg-surface-1 = %#x, want #ffffff", got)
	}
	if got := app.Find("id:dark-box").Style.Background; got != core.RGB(0x1d1c25) {
		t.Errorf("dark bg-surface-1 = %#x, want #1d1c25", got)
	}
	if got := app.Find("id:light-box").Style.BorderColor; got != core.Color(0x647a2080) {
		t.Errorf("light border-focus-olive-stroke = %#x, want #647a2080", got)
	}
	if got := app.Find("id:dark-box").Style.BorderColor; got != core.Color(0xaecb5bcc) {
		t.Errorf("dark border-focus-olive-stroke = %#x, want #aecb5bcc", got)
	}
	if got := app.Find("id:light-text").TextStyle.Color; got != core.RGB(0x111114) {
		t.Errorf("light text-text-1 = %#x, want #111114", got)
	}
	if got := app.Find("id:dark-text").TextStyle.Color; got != core.RGB(0xf4f3f8) {
		t.Errorf("dark text-text-1 = %#x, want #f4f3f8", got)
	}
}
