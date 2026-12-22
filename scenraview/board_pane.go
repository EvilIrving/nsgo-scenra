package scenraview

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// defaultBoardItems collects project screens, views, components, and flows with
// deterministic dimensions so loadOrInitBoard can initialize .scenra-board.yaml.
func (e *Editor) defaultBoardItems(root string, files []entry) []flowfile.BoardItem {
	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b entry) int {
		if a.path < b.path {
			return -1
		}
		if a.path > b.path {
			return 1
		}
		return 0
	})
	var items []flowfile.BoardItem
	for _, en := range sorted {
		if en.kind == "" || !inLayout(en.path) {
			continue
		}
		item := flowfile.BoardItem{Path: en.path}
		switch en.kind {
		case flowfile.Design:
			if en.head != nil {
				w, h := en.head.Width, en.head.Height
				if w == 0 || h == 0 {
					f := flowfile.File{Kind: flowfile.Design, Screens: []flowfile.Screen{*en.head}}
					dw, dh := sizeOf(f, 0, nil)
					if w == 0 {
						w = dw
					}
					if h == 0 {
						h = dh
					}
				}
				item.W, item.H = float64(w), float64(h)
			}
		case flowfile.Component:
			if en.head != nil && en.head.Width > 0 && en.head.Height > 0 {
				item.W, item.H = float64(en.head.Width), float64(en.head.Height)
			} else {
				item.W, item.H = boardCompDefaultW, boardCompDefaultH
			}
		case flowfile.Chart:
			item.W, item.H = boardFlowDefaultW, boardFlowDefaultH
		}
		if en.kind == flowfile.Chart && root != "" {
			if f, err := e.tree().readFlow(e.tree().joinRel(root, en.path)); err == nil && len(f.Flows) > 0 {
				sz := flowBoardRoutedSize(f, -1)
				if sz.Width > 0 && sz.Height > 0 {
					item.W, item.H = float64(sz.Width), float64(sz.Height)
				}
			}
		}
		items = append(items, item)
	}
	return items
}

func boardPane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	cam := core.NewSignal(cx, BoardCamera{Zoom: 1})
	selected := core.NewSignal(cx, "")
	viewSize := core.NewSignal(cx, core.Size{Width: 1280, Height: 800})
	localRev := core.NewSignal(cx, 0)

	loadBoard := func() (string, *flowfile.Board) {
		root := e.root.Get()
		files := e.files.Get()
		items := e.defaultBoardItems(root, files)
		return root, loadOrInitBoard(root, items)
	}

	commitBoard := func(root string, b *flowfile.Board, beforeYAML string) {
		if root == "" || e.opts.Files != nil {
			return
		}
		if err := saveBoard(root, b); err != nil {
			e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: err.Error()})
			return
		}
		afterYAML := boardSnapshotYAML(b)
		boardPath := filepath.Join(root, flowfile.BoardFile)
		e.recordHistory("board-move", boardPath, beforeYAML, afterYAML)
	}

	renderThumb := func(item flowfile.BoardItem, _ float64) core.Node {
		root := e.root.GetUntracked()
		if root == "" {
			return core.Group{}
		}
		fullPath := e.tree().joinRel(root, item.Path)
		f, err := e.tree().readFlow(fullPath)
		if err != nil {
			return core.View{
				Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{
					core.Text{Content: item.Path, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				},
			}
		}
		w, h := boardItemSize(item)
		if f.Kind == flowfile.Chart {
			return core.View{
				Style: core.Style{Width: core.Pt(core.Points(w)), Height: core.Pt(core.Points(h)), Overflow: core.Hidden, Padding: core.All(12), Gap: 8},
				Children: []core.Node{
					core.Text{Content: f.Title(), MaxLines: 1, Style: ui.TypeBody.Merge(core.Style{FontWeight: ui.Semibold}), StyleFunc: ui.Colored(colors.Text)},
					core.View{
						Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
						Children: []core.Node{
							ui.Icon(lucide.Workflow, 32, colors.Muted),
						},
					},
				},
			}
		}
		if len(f.Screens) == 0 {
			return core.Group{}
		}
		parts := e.parts.GetUntracked()
		pics := e.assets.GetUntracked()
		still := stillSelection(cx, f.Screens, parts, pics)
		still.bare = func() bool { return true }
		still.wireframe = e.Wireframe()
		still.locale = func() string { return e.shownLocale(cx) }
		still.appearance = e.DesignTheme()
		sw, sh := sizeOf(f, 0, nil)
		scale := 1.0
		if sw > 0 && sh > 0 && w > 0 && h > 0 {
			scale = min(w/float64(sw), h/float64(sh))
		}
		return core.View{
			PointerEvents: core.PointerEventsNone,
			Style: core.Style{
				Width: core.Pt(core.Points(w)), Height: core.Pt(core.Points(h)),
				Overflow: core.Hidden, AlignItems: core.AlignStart,
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{
						Transform:       core.Transform{Scale: float32(scale)},
						TransformOrigin: core.ObjectPosition{X: core.PositionAxis{Offset: core.Pt(0)}, Y: core.PositionAxis{Offset: core.Pt(0)}},
					},
					Children: []core.Node{screenView(cx, f, 0, still)},
				},
			},
		}
	}

	cx.OnKeyWith("mod+0", core.KeyOptions{When: core.KeyNotEditing}, func() {
		if e.BoardShown() {
			_, b := loadBoard()
			sz := viewSize.GetUntracked()
			fitBoardAll(b, cam, float64(sz.Width), float64(sz.Height), 64)
		}
	})

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		e.boardRev.Get()
		localRev.Get()
		root, b := loadBoard()
		if len(b.Items) == 0 {
			return core.View{
				TestID: "board-empty",
				Style:  core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 10},
				Children: []core.Node{
					ui.Icon(lucide.LayoutGrid, 28, colors.Muted),
					core.Text{Content: tr.BoardEmpty(), Style: ui.TypeBody, StyleFunc: ui.Colored(colors.Muted)},
				},
			}
		}
		beforeYAML := boardSnapshotYAML(b)
		if data, err := os.ReadFile(filepath.Join(root, flowfile.BoardFile)); err == nil {
			beforeYAML = string(data)
		}
		canvas := buildBoardCanvas(b, cam, selected, BoardCallbacks{
			RenderThumb: renderThumb,
			OnOpen: func(rel string) {
				e.OpenEntry(rel)
			},
			OnSave: func(updated *flowfile.Board) {
				commitBoard(root, updated, beforeYAML)
				beforeYAML = boardSnapshotYAML(updated)
			},
		})
		bar := canvasToolbar(cx, nil,
			ui.IconButton{
				Icon:  lucide.Scan,
				Label: tr.BoardFitAll(),
				OnPress: func() {
					sz := viewSize.GetUntracked()
					fitBoardAll(b, cam, float64(sz.Width), float64(sz.Height), 64)
				},
				TestID: "board-fit-all",
			},
			ui.IconButton{
				Icon:  lucide.LayoutGrid,
				Label: tr.BoardAutoLayout(),
				OnPress: func() {
					next := flowfile.AutoLayoutBoard(b.Items, 0, 80, 100)
					next.Sections = b.Sections
					commitBoard(root, next, beforeYAML)
					localRev.Update(func(n int) int { return n + 1 })
					sz := viewSize.GetUntracked()
					fitBoardAll(next, cam, float64(sz.Width), float64(sz.Height), 64)
				},
				TestID: "board-auto-layout",
			},
		)
		return core.View{
			TestID:   "board-pane",
			Style:    ui.FillRest,
			OnLayout: func(sz core.Bounds) { viewSize.Set(sz.Size) },
			Children: []core.Node{canvas, bar},
		}
	})

	return body
}
