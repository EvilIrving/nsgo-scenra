package scenraview

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

type canvasAlignMode int

const (
	alignLeft canvasAlignMode = iota
	alignCenterH
	alignRight
	alignTop
	alignMiddleV
	alignBottom
	distributeH
	distributeV
)

type vectorShapeKind int

const (
	shapeRect vectorShapeKind = iota
	shapeEllipse
	shapeLine
	shapePolygon
	shapeStar
)

type vectorBoolKind int

const (
	boolUnite vectorBoolKind = iota
	boolSubtract
	boolIntersect
	boolExclude
)

// canvasSelectionKeys returns the ordered unique list of currently selected
// element keys (primary selection plus any Shift-clicked multi-selected keys).
func canvasSelectionKeys(e *Editor) []string {
	if e == nil || e.empty() {
		return nil
	}
	d := e.shown()
	var out []string
	if primary := d.element.GetUntracked(); primary != "" {
		out = append(out, primary)
	}
	if e.multiSelected != nil {
		for _, k := range e.multiSelected.GetUntracked() {
			if k != "" && !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

func canvasToggleMultiSelect(e *Editor, key string) {
	if e == nil || key == "" || e.empty() {
		return
	}
	d := e.shown()
	cur := canvasSelectionKeys(e)
	if slices.Contains(cur, key) {
		next := slices.DeleteFunc(cur, func(k string) bool { return k == key })
		if len(next) == 0 {
			e.multiSelected.Set(nil)
			d.element.Set("")
			return
		}
		d.element.Set(next[0])
		e.multiSelected.Set(next)
		return
	}
	cur = append(cur, key)
	if d.element.GetUntracked() == "" {
		d.element.Set(key)
	}
	e.multiSelected.Set(cur)
}

func canvasCopyStyle(e *Editor) bool {
	if e == nil || e.empty() {
		return false
	}
	d := e.shown()
	el, ok := elementOf(d.doc.GetUntracked(), d.element.GetUntracked())
	if !ok {
		return false
	}
	cls := strings.TrimSpace(el.Attr("class"))
	e.styleClipboard.Set(cls)
	return cls != ""
}

func canvasPasteStyle(e *Editor) bool {
	if e == nil || e.locked() || e.empty() {
		return false
	}
	cls := strings.TrimSpace(e.styleClipboard.GetUntracked())
	if cls == "" {
		return false
	}
	keys := canvasSelectionKeys(e)
	if len(keys) == 0 {
		return false
	}
	d := e.shown()
	f := d.doc.GetUntracked()
	changed := false
	for _, key := range keys {
		if _, _, _, ok := canvasEditableElement(f, key); !ok {
			continue
		}
		if next, ok := elementSetAttr(f, key, "class", cls); ok {
			f = next
			changed = true
		}
	}
	if !changed {
		return false
	}
	d.change(f, "")
	return true
}

func canvasSetAxisClass(class string, prefix string, px int) string {
	toks := strings.Fields(class)
	replacement := fmt.Sprintf("%s-[%dpx]", prefix, px)
	replaced := false
	for i, tok := range toks {
		if strings.Contains(tok, ":") {
			continue
		}
		if strings.HasPrefix(tok, prefix+"-") {
			toks[i] = replacement
			replaced = true
		}
	}
	if !replaced {
		toks = append(toks, replacement)
	}
	return strings.Join(toks, " ")
}

func canvasAlignSelection(e *Editor, sel selection, mode canvasAlignMode) bool {
	if e == nil || e.locked() || e.empty() {
		return false
	}
	keys := canvasSelectionKeys(e)
	if len(keys) < 2 {
		return false
	}
	type item struct {
		key string
		b   core.Bounds
		el  flowfile.Element
	}
	d := e.shown()
	f := d.doc.GetUntracked()
	var items []item
	for _, k := range keys {
		el, _, _, ok := canvasEditableElement(f, k)
		if !ok {
			continue
		}
		b, ok := sel.bounds(k)
		if !ok {
			continue
		}
		items = append(items, item{key: k, b: b, el: el})
	}
	if len(items) < 2 {
		return false
	}
	if (mode == distributeH || mode == distributeV) && len(items) < 3 {
		return false
	}
	minX, maxX := items[0].b.Origin.X, items[0].b.Origin.X+items[0].b.Size.Width
	minY, maxY := items[0].b.Origin.Y, items[0].b.Origin.Y+items[0].b.Size.Height
	for _, it := range items[1:] {
		minX = min(minX, it.b.Origin.X)
		maxX = max(maxX, it.b.Origin.X+it.b.Size.Width)
		minY = min(minY, it.b.Origin.Y)
		maxY = max(maxY, it.b.Origin.Y+it.b.Size.Height)
	}
	updates := map[string]struct{ dx, dy int }{}
	switch mode {
	case alignLeft:
		for _, it := range items {
			updates[it.key] = struct{ dx, dy int }{dx: int(math.Round(float64(minX - it.b.Origin.X)))}
		}
	case alignCenterH:
		mid := (minX + maxX) / 2
		for _, it := range items {
			curMid := it.b.Origin.X + it.b.Size.Width/2
			updates[it.key] = struct{ dx, dy int }{dx: int(math.Round(float64(mid - curMid)))}
		}
	case alignRight:
		for _, it := range items {
			curR := it.b.Origin.X + it.b.Size.Width
			updates[it.key] = struct{ dx, dy int }{dx: int(math.Round(float64(maxX - curR)))}
		}
	case alignTop:
		for _, it := range items {
			updates[it.key] = struct{ dx, dy int }{dy: int(math.Round(float64(minY - it.b.Origin.Y)))}
		}
	case alignMiddleV:
		mid := (minY + maxY) / 2
		for _, it := range items {
			curMid := it.b.Origin.Y + it.b.Size.Height/2
			updates[it.key] = struct{ dx, dy int }{dy: int(math.Round(float64(mid - curMid)))}
		}
	case alignBottom:
		for _, it := range items {
			curB := it.b.Origin.Y + it.b.Size.Height
			updates[it.key] = struct{ dx, dy int }{dy: int(math.Round(float64(maxY - curB)))}
		}
	case distributeH:
		slices.SortFunc(items, func(a, b item) int {
			if a.b.Origin.X < b.b.Origin.X {
				return -1
			}
			if a.b.Origin.X > b.b.Origin.X {
				return 1
			}
			return 0
		})
		totalW := core.Points(0)
		for _, it := range items {
			totalW += it.b.Size.Width
		}
		gap := float64(maxX-minX-totalW) / float64(len(items)-1)
		x := float64(minX)
		for _, it := range items {
			updates[it.key] = struct{ dx, dy int }{dx: int(math.Round(x - float64(it.b.Origin.X)))}
			x += float64(it.b.Size.Width) + gap
		}
	case distributeV:
		slices.SortFunc(items, func(a, b item) int {
			if a.b.Origin.Y < b.b.Origin.Y {
				return -1
			}
			if a.b.Origin.Y > b.b.Origin.Y {
				return 1
			}
			return 0
		})
		totalH := core.Points(0)
		for _, it := range items {
			totalH += it.b.Size.Height
		}
		gap := float64(maxY-minY-totalH) / float64(len(items)-1)
		y := float64(minY)
		for _, it := range items {
			updates[it.key] = struct{ dx, dy int }{dy: int(math.Round(y - float64(it.b.Origin.Y)))}
			y += float64(it.b.Size.Height) + gap
		}
	}
	changed := false
	for _, it := range items {
		u := updates[it.key]
		if u.dx == 0 && u.dy == 0 {
			continue
		}
		class := it.el.Attr("class")
		local, ok := sel.frames[it.key]
		if !ok {
			continue
		}
		if u.dx != 0 {
			class = canvasSetAxisClass(class, "left", int(math.Round(float64(local.Origin.X)))+u.dx)
		}
		if u.dy != 0 {
			class = canvasSetAxisClass(class, "top", int(math.Round(float64(local.Origin.Y)))+u.dy)
		}
		if !hasClass(class, "absolute", "fixed") {
			class = strings.TrimSpace("absolute " + class)
		}
		if next, ok := elementSetAttr(f, it.key, "class", class); ok {
			f = next
			changed = true
		}
	}
	if !changed {
		return false
	}
	d.change(f, "")
	return true
}

func canvasInsertVectorShape(e *Editor, shape vectorShapeKind) (string, bool) {
	if e == nil || e.locked() || e.empty() {
		return "", false
	}
	var pathD string
	w, h := 96.0, 96.0
	fill := "#3b82f6"
	stroke := ""
	strokeW := 0.0
	switch shape {
	case shapeRect:
		pathD = RectPath(0, 0, w, h, 12)
	case shapeEllipse:
		pathD = EllipsePath(w/2, h/2, w/2, h/2)
	case shapeLine:
		h = 24
		pathD = LinePath(0, h/2, w, h/2)
		fill, stroke, strokeW = "none", "#18181b", 2
	case shapePolygon:
		pathD = PolygonPath(w/2, h/2, 44, 6)
	case shapeStar:
		pathD = StarPath(w/2, h/2, 46, 20, 5)
	}
	svg := WrapSVGElement(pathD, w, h, fill, stroke, strokeW)
	el := flowfile.Element{
		Kind:  "svg",
		Text:  svg,
		Attrs: map[string]string{"class": fmt.Sprintf("w-[%dpx] h-[%dpx]", int(w), int(h))},
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return "", false
	}
	next, newKey, err := canvasInsertElement(d.doc.GetUntracked(), d.element.GetUntracked(), el)
	if err != nil {
		return "", false
	}
	d.change(next, "")
	d.element.Set(newKey)
	return newKey, true
}

func extractFirstSVGPathD(svgText string) (string, bool) {
	idx := strings.Index(svgText, ` d="`)
	if idx < 0 {
		idx = strings.Index(svgText, ` d='`)
		if idx < 0 {
			return "", false
		}
		rest := svgText[idx+4:]
		end := strings.IndexByte(rest, '\'')
		if end < 0 {
			return "", false
		}
		return rest[:end], true
	}
	rest := svgText[idx+4:]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

func canvasApplyVectorBool(e *Editor, op vectorBoolKind) bool {
	if e == nil || e.locked() || e.empty() {
		return false
	}
	keys := canvasSelectionKeys(e)
	if len(keys) < 2 {
		return false
	}
	d := e.shown()
	f := d.doc.GetUntracked()
	elA, _, _, okA := canvasEditableElement(f, keys[0])
	elB, _, _, okB := canvasEditableElement(f, keys[1])
	if !okA || !okB || elA.Kind != "svg" || elB.Kind != "svg" {
		return false
	}
	pathA, okA := extractFirstSVGPathD(elA.Text)
	pathB, okB := extractFirstSVGPathD(elB.Text)
	if !okA || !okB {
		return false
	}
	var outD string
	var err error
	switch op {
	case boolUnite:
		outD, err = BoolUnite(pathA, pathB)
	case boolSubtract:
		outD, err = BoolSubtract(pathA, pathB)
	case boolIntersect:
		outD, err = BoolIntersect(pathA, pathB)
	case boolExclude:
		outD, err = BoolExclude(pathA, pathB)
	}
	if err != nil {
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: err.Error()})
		return false
	}
	svg := WrapSVGElement(outD, 96, 96, "#3b82f6", "", 0)
	next, ok := elementSetText(f, keys[0], svg)
	if !ok {
		return false
	}
	if pruned, _, err := canvasDeleteElement(next, keys[1]); err == nil {
		next = pruned
	}
	d.change(next, "")
	d.element.Set(keys[0])
	e.multiSelected.Set(nil)
	return true
}

func canvasLayoutGridOverlay(cx *core.Scope, e *Editor, f flowfile.File, origins []core.Point, measured map[int]core.Size, hosted map[int]hosting) core.Node {
	mode := e.LayoutGrid()
	if mode == "" || f.Kind == flowfile.Chart {
		return core.Group{}
	}
	cols := 4
	if mode == "12" {
		cols = 12
	}
	var nodes []core.Node
	for i := range f.Screens {
		if i >= len(origins) {
			break
		}
		b := screenBounds(f, i, origins[i], measured, hosted)
		if b.Size.Width <= 0 || b.Size.Height <= 0 {
			continue
		}
		gutter := core.Points(12)
		margin := core.Points(16)
		if cols == 12 {
			gutter = 16
			margin = 24
		}
		colKids := make([]core.Node, 0, cols)
		for range cols {
			colKids = append(colKids, core.View{
				Style: core.Style{
					FlexGrow:   1,
					Height:     core.Pct(100),
					Background: core.RGBA(0xf43f5e, 0.08),
					Borders:    core.Edges{Left: 1, Right: 1},
					BorderColors: core.EdgeColors{
						Left:  core.RGBA(0xf43f5e, 0.16),
						Right: core.RGBA(0xf43f5e, 0.16),
					},
				},
			})
		}
		nodes = append(nodes, core.View{
			TestID:        fmt.Sprintf("layout-grid-%d", i),
			PointerEvents: core.PointerEventsNone,
			Style: core.Style{
				Position:  core.Absolute,
				Left:      core.Pt(b.Origin.X),
				Top:       core.Pt(b.Origin.Y),
				Width:     core.Pt(b.Size.Width),
				Height:    core.Pt(b.Size.Height),
				Direction: core.Row,
				Gap:       gutter,
				Padding:   core.Symmetric(0, margin),
			},
			Children: colKids,
		})
	}
	return core.Group(nodes)
}

func canvasSoloToolbar(cx *core.Scope, e *Editor, sel *selection) core.Node {
	tr := locales.For(cx)
	shapesOpen := core.NewSignal(cx, false)
	alignOpen := core.NewSignal(cx, false)
	return core.View{
		Style: core.Style{Direction: core.Row, Gap: 2},
		Children: []core.Node{
			ui.IconButton{
				Icon:     lucide.Play,
				Label:    tr.PreviewPlay(),
				Selected: e.PreviewMode,
				OnPress:  e.TogglePreview,
				TestID:   "design-preview",
			},
			core.Show{
				When: e.PreviewMode,
				Then: func(*core.Scope) core.Node {
					return ui.IconButton{
						Icon:    lucide.RotateCcw,
						Label:   tr.PreviewReset(),
						OnPress: e.ResetPreview,
						TestID:  "design-preview-reset",
					}
				},
			},
			ui.IconButton{
				Icon:     lucide.LayoutGrid,
				Label:    tr.Board(),
				Selected: e.BoardShown,
				OnPress:  e.ShowBoard,
				TestID:   "design-board",
			},
			ui.IconButton{
				Icon:     lucide.Columns3,
				Label:    tr.CanvasGrid(),
				Selected: func() bool { return e.LayoutGrid() != "" },
				OnPress:  e.CycleLayoutGrid,
				TestID:   "design-grid",
			},
			core.Show{
				When: func() bool {
					return !e.locked() && !e.empty() && !e.cur().unread() && e.cur().doc.Get().Kind != flowfile.Chart
				},
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, Gap: 2},
						Children: []core.Node{
							ui.Menu{
								Open:         shapesOpen.Get,
								OnOpenChange: func(o bool, _ base.Reason) { shapesOpen.Set(o) },
								Face:         toolbarMenuFace(cx, lucide.Shapes, tr.CanvasShapes(), nil),
								Label:        tr.CanvasShapes(),
								Placement:    core.PlaceBottom,
								Align:        core.AlignCenter,
								TestID:       "canvas-shapes",
								Children: []core.Node{
									ui.MenuItem{Text: tr.CanvasShapeRect(), Icon: lucide.Square, OnSelect: func() { canvasInsertVectorShape(e, shapeRect) }, TestID: "canvas-shape-rect"},
									ui.MenuItem{Text: tr.CanvasShapeEllipse(), Icon: lucide.Circle, OnSelect: func() { canvasInsertVectorShape(e, shapeEllipse) }, TestID: "canvas-shape-ellipse"},
									ui.MenuItem{Text: tr.CanvasShapeLine(), Icon: lucide.Minus, OnSelect: func() { canvasInsertVectorShape(e, shapeLine) }, TestID: "canvas-shape-line"},
									ui.MenuItem{Text: tr.CanvasShapePolygon(), Icon: lucide.Hexagon, OnSelect: func() { canvasInsertVectorShape(e, shapePolygon) }, TestID: "canvas-shape-polygon"},
									ui.MenuItem{Text: tr.CanvasShapeStar(), Icon: lucide.Star, OnSelect: func() { canvasInsertVectorShape(e, shapeStar) }, TestID: "canvas-shape-star"},
									ui.MenuSeparator{},
									ui.MenuItem{Text: tr.CanvasBoolUnite(), OnSelect: func() { canvasApplyVectorBool(e, boolUnite) }, TestID: "canvas-bool-unite"},
									ui.MenuItem{Text: tr.CanvasBoolSubtract(), OnSelect: func() { canvasApplyVectorBool(e, boolSubtract) }, TestID: "canvas-bool-subtract"},
									ui.MenuItem{Text: tr.CanvasBoolIntersect(), OnSelect: func() { canvasApplyVectorBool(e, boolIntersect) }, TestID: "canvas-bool-intersect"},
									ui.MenuItem{Text: tr.CanvasBoolExclude(), OnSelect: func() { canvasApplyVectorBool(e, boolExclude) }, TestID: "canvas-bool-exclude"},
								},
							},
							ui.Menu{
								Open:         alignOpen.Get,
								OnOpenChange: func(o bool, _ base.Reason) { alignOpen.Set(o) },
								Face:         toolbarMenuFace(cx, lucide.AlignHorizontalJustifyCenter, tr.InspAlign(), nil),
								Label:        tr.InspAlign(),
								Placement:    core.PlaceBottom,
								Align:        core.AlignCenter,
								TestID:       "canvas-align",
								Children: []core.Node{
									ui.MenuItem{Text: tr.CanvasAlignLeft(), OnSelect: func() { canvasAlignSelection(e, *sel, alignLeft) }, TestID: "canvas-align-left"},
									ui.MenuItem{Text: tr.CanvasAlignCenter(), OnSelect: func() { canvasAlignSelection(e, *sel, alignCenterH) }, TestID: "canvas-align-center"},
									ui.MenuItem{Text: tr.CanvasAlignRight(), OnSelect: func() { canvasAlignSelection(e, *sel, alignRight) }, TestID: "canvas-align-right"},
									ui.MenuSeparator{},
									ui.MenuItem{Text: tr.CanvasAlignTop(), OnSelect: func() { canvasAlignSelection(e, *sel, alignTop) }, TestID: "canvas-align-top"},
									ui.MenuItem{Text: tr.CanvasAlignMiddle(), OnSelect: func() { canvasAlignSelection(e, *sel, alignMiddleV) }, TestID: "canvas-align-middle"},
									ui.MenuItem{Text: tr.CanvasAlignBottom(), OnSelect: func() { canvasAlignSelection(e, *sel, alignBottom) }, TestID: "canvas-align-bottom"},
									ui.MenuSeparator{},
									ui.MenuItem{Text: tr.CanvasDistributeH(), OnSelect: func() { canvasAlignSelection(e, *sel, distributeH) }, TestID: "canvas-distribute-h"},
									ui.MenuItem{Text: tr.CanvasDistributeV(), OnSelect: func() { canvasAlignSelection(e, *sel, distributeV) }, TestID: "canvas-distribute-v"},
									ui.MenuSeparator{},
									ui.MenuItem{Text: tr.CanvasCopyStyle(), OnSelect: func() { canvasCopyStyle(e) }, TestID: "canvas-copy-style"},
									ui.MenuItem{Text: tr.CanvasPasteStyle(), OnSelect: func() { canvasPasteStyle(e) }, TestID: "canvas-paste-style"},
								},
							},
						},
					}
				},
			},
		},
	}
}

func readProjectMotion(e *Editor) *flowfile.Motion {
	root := e.root.GetUntracked()
	if root == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, flowfile.MotionFile))
	if err != nil {
		return nil
	}
	m, err := flowfile.ParseMotion(data)
	if err != nil {
		return nil
	}
	return m
}
