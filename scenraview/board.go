package scenraview

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

const (
	boardMinZoom          = 0.08
	boardMaxZoom          = 6.0
	boardGridBaseStep     = 24.0
	boardGridMinScreenPx  = 14.0
	boardGridMaxScreenPx  = 80.0
	boardCullMinPad       = 200.0
	boardDefaultCols      = 4
	boardDefaultGapX      = 80.0
	boardDefaultGapY      = 100.0
	boardScreenDefaultW   = 390.0
	boardScreenDefaultH   = 844.0
	boardCompDefaultW     = 320.0
	boardCompDefaultH     = 180.0
	boardFlowDefaultW     = 640.0
	boardFlowDefaultH     = 420.0
	boardWheelZoomDist    = 180.0
	boardPinchZoomDist    = 90.0
	boardLabelFontSize    = 12.0
	boardLabelHeight      = 22.0
	boardLabelGap         = 6.0
	boardSectionLabelSize = 13.0
)

// BoardRect is an axis-aligned rectangle in board world coordinates.
type BoardRect struct {
	X, Y, W, H float64
}

// BoardCamera maps between infinite board world space and viewport screen space:
// screen = world*Zoom + (X, Y).
type BoardCamera struct {
	X, Y, Zoom float64
}

func boardZoom(z float64) float64 {
	if z <= 0 || math.IsNaN(z) || math.IsInf(z, 0) {
		return 1
	}
	return clampBoardZoom(z)
}

func clampBoardZoom(z float64) float64 {
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return 1
	}
	if z < boardMinZoom {
		return boardMinZoom
	}
	if z > boardMaxZoom {
		return boardMaxZoom
	}
	return z
}

// ScreenToWorld converts viewport coordinates (sx, sy) into world coordinates.
func (c BoardCamera) ScreenToWorld(sx, sy float64) (float64, float64) {
	z := boardZoom(c.Zoom)
	return (sx - c.X) / z, (sy - c.Y) / z
}

// WorldToScreen converts world coordinates (wx, wy) into viewport coordinates.
func (c BoardCamera) WorldToScreen(wx, wy float64) (float64, float64) {
	z := boardZoom(c.Zoom)
	return wx*z + c.X, wy*z + c.Y
}

// FitRect positions and zooms the camera so the world rectangle (0, 0, w, h)
// fits centered inside a (viewW, viewH) viewport with pad points around each edge.
func (c *BoardCamera) FitRect(w, h, viewW, viewH, pad float64) {
	c.FitBounds(BoardRect{X: 0, Y: 0, W: w, H: h}, viewW, viewH, pad)
}

// FitBounds positions and zooms the camera so world rectangle r fits centered
// inside a (viewW, viewH) viewport with pad points around each edge.
func (c *BoardCamera) FitBounds(r BoardRect, viewW, viewH, pad float64) {
	if c == nil {
		return
	}
	if viewW <= 0 || viewH <= 0 || r.W <= 0 || r.H <= 0 {
		c.X, c.Y, c.Zoom = 0, 0, 1
		return
	}
	if pad < 0 {
		pad = 0
	}
	availW := math.Max(viewW-2*pad, 1)
	availH := math.Max(viewH-2*pad, 1)
	z := clampBoardZoom(math.Min(availW/r.W, availH/r.H))
	c.Zoom = z
	c.X = (viewW-r.W*z)/2 - r.X*z
	c.Y = (viewH-r.H*z)/2 - r.Y*z
}

// ZoomAt multiplies the camera zoom by factor (clamped to [0.08, 6.0]) while
// keeping the world point under viewport coordinates (cx, cy) fixed.
func (c *BoardCamera) ZoomAt(cx, cy, factor float64) {
	if c == nil || factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return
	}
	wx, wy := c.ScreenToWorld(cx, cy)
	newZ := clampBoardZoom(boardZoom(c.Zoom) * factor)
	c.Zoom = newZ
	c.X = cx - wx*newZ
	c.Y = cy - wy*newZ
}

// VisibleWorldRect returns the world-space rectangle currently visible inside
// a (viewW, viewH) viewport.
func (c BoardCamera) VisibleWorldRect(viewW, viewH float64) BoardRect {
	if viewW < 0 {
		viewW = 0
	}
	if viewH < 0 {
		viewH = 0
	}
	x0, y0 := c.ScreenToWorld(0, 0)
	x1, y1 := c.ScreenToWorld(viewW, viewH)
	return BoardRect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// BoardCallbacks connects a spatial board canvas to host thumbnail rendering,
// document opening, move notifications, and persistence.
type BoardCallbacks struct {
	RenderThumb func(item flowfile.BoardItem, scale float64) core.Node
	OnOpen      func(path string)
	OnMove      func(path string, x, y float64)
	OnSave      func(b *flowfile.Board)
}

func boardItemSize(item flowfile.BoardItem) (float64, float64) {
	w, h := item.W, item.H
	if w > 0 && h > 0 {
		return w, h
	}
	p := cleanBoardPath(item.Path)
	dw, dh := boardScreenDefaultW, boardScreenDefaultH
	switch {
	case strings.HasPrefix(p, "components/"):
		dw, dh = boardCompDefaultW, boardCompDefaultH
	case strings.HasPrefix(p, "flows/"):
		dw, dh = boardFlowDefaultW, boardFlowDefaultH
	}
	if w <= 0 {
		w = dw
	}
	if h <= 0 {
		h = dh
	}
	return w, h
}

func cleanBoardPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" {
		return ""
	}
	return path.Clean(strings.TrimPrefix(p, "./"))
}

// visibleBoardItems returns the non-hidden items intersecting view expanded by
// pad world units on each side, preserving board order.
func visibleBoardItems(b *flowfile.Board, view BoardRect, pad float64) []flowfile.BoardItem {
	if b == nil || len(b.Items) == 0 {
		return nil
	}
	if pad < 0 {
		pad = 0
	}
	minX := view.X - pad
	minY := view.Y - pad
	maxX := view.X + view.W + pad
	maxY := view.Y + view.H + pad
	var out []flowfile.BoardItem
	for _, item := range b.Items {
		if item.Hidden {
			continue
		}
		w, h := boardItemSize(item)
		if item.X+w >= minX && item.X <= maxX && item.Y+h >= minY && item.Y <= maxY {
			out = append(out, item)
		}
	}
	return out
}

func boardBounds(b *flowfile.Board) (BoardRect, bool) {
	if b == nil {
		return BoardRect{}, false
	}
	found := false
	var minX, minY, maxX, maxY float64
	grow := func(x, y, w, h float64) {
		if !found {
			minX, minY, maxX, maxY = x, y, x+w, y+h
			found = true
			return
		}
		if x < minX {
			minX = x
		}
		if y < minY {
			minY = y
		}
		if x+w > maxX {
			maxX = x + w
		}
		if y+h > maxY {
			maxY = y + h
		}
	}
	for _, sec := range b.Sections {
		if sec.W > 0 && sec.H > 0 {
			grow(sec.X, sec.Y, sec.W, sec.H)
		}
	}
	for _, item := range b.Items {
		if item.Hidden {
			continue
		}
		w, h := boardItemSize(item)
		grow(item.X, item.Y, w, h)
	}
	if !found {
		return BoardRect{}, false
	}
	return BoardRect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}, true
}

func fitBoardAll(b *flowfile.Board, cam *core.Signal[BoardCamera], viewW, viewH, pad float64) {
	if cam == nil {
		return
	}
	r, ok := boardBounds(b)
	if !ok {
		cam.Set(BoardCamera{X: 0, Y: 0, Zoom: 1})
		return
	}
	var next BoardCamera
	next.FitBounds(r, viewW, viewH, pad)
	cam.Set(next)
}

// boardSnapshotYAML returns canonical YAML text for EditHistory snapshots.
func boardSnapshotYAML(b *flowfile.Board) string {
	if b == nil {
		return ""
	}
	data, err := b.Format()
	if err != nil {
		return ""
	}
	return string(data)
}

// loadOrInitBoard reads .scenra-board.yaml from root when present and valid,
// merging any newly added items below existing content without shifting saved
// positions. When missing or invalid, it creates a non-overlapping auto-layout.
func loadOrInitBoard(root string, items []flowfile.BoardItem) *flowfile.Board {
	if root != "" {
		boardPath := filepath.Join(root, flowfile.BoardFile)
		if data, err := os.ReadFile(boardPath); err == nil {
			if existing, err := flowfile.ParseBoard(data); err == nil {
				if existing.Version == 0 {
					existing.Version = 1
				}
				return mergeBoardItems(existing, items)
			}
		}
	}
	return flowfile.AutoLayoutBoard(items, boardDefaultCols, boardDefaultGapX, boardDefaultGapY)
}

func mergeBoardItems(existing *flowfile.Board, items []flowfile.BoardItem) *flowfile.Board {
	if existing == nil {
		return flowfile.AutoLayoutBoard(items, boardDefaultCols, boardDefaultGapX, boardDefaultGapY)
	}
	known := make(map[string]int, len(existing.Items))
	for i, item := range existing.Items {
		known[cleanBoardPath(item.Path)] = i
	}
	knownSections := make(map[string]bool, len(existing.Sections))
	for _, sec := range existing.Sections {
		knownSections[sec.Name] = true
	}

	var missing []flowfile.BoardItem
	seenMissing := make(map[string]bool)
	for _, raw := range items {
		clean := cleanBoardPath(raw.Path)
		if clean == "" {
			continue
		}
		if idx, exists := known[clean]; exists {
			// Fill missing dimensions without disturbing saved coordinates or flags.
			if existing.Items[idx].W <= 0 && raw.W > 0 {
				existing.Items[idx].W = raw.W
			}
			if existing.Items[idx].H <= 0 && raw.H > 0 {
				existing.Items[idx].H = raw.H
			}
			continue
		}
		if seenMissing[clean] {
			continue
		}
		seenMissing[clean] = true
		item := raw
		item.Path = clean
		missing = append(missing, item)
	}
	if len(missing) == 0 {
		return existing
	}

	startY := 0.0
	if bounds, ok := boardBounds(existing); ok {
		startY = bounds.Y + bounds.H + boardDefaultGapY
	}
	laid := flowfile.AutoLayoutBoard(missing, boardDefaultCols, boardDefaultGapX, boardDefaultGapY)
	canAddSections := true
	if len(existing.Sections) == 0 {
		for _, it := range existing.Items {
			if it.Section != "" {
				canAddSections = false
				break
			}
		}
	}
	if canAddSections {
		for _, sec := range laid.Sections {
			if knownSections[sec.Name] {
				continue
			}
			sec.Y += startY
			existing.Sections = append(existing.Sections, sec)
			knownSections[sec.Name] = true
		}
	}
	hasSections := len(existing.Sections) > 0
	for _, item := range laid.Items {
		item.Y += startY
		if hasSections && item.Section != "" && !knownSections[item.Section] {
			item.Section = ""
		}
		existing.UpsertItem(item)
	}
	return existing
}

// saveBoard validates and atomically writes b to root/.scenra-board.yaml.
func saveBoard(root string, b *flowfile.Board) error {
	if b == nil {
		b = &flowfile.Board{Version: 1}
	}
	if err := b.Validate(); err != nil {
		return fmt.Errorf("validate board: %w", err)
	}
	data, err := b.Format()
	if err != nil {
		return fmt.Errorf("format board: %w", err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("mkdir board root: %w", err)
	}
	tmp, err := os.CreateTemp(root, ".scenra-board-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp board: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write temp board: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("sync temp board: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close temp board: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp board: %w", err)
	}
	target := filepath.Join(root, flowfile.BoardFile)
	if err := os.Rename(tmpPath, target); err != nil {
		cleanup()
		return fmt.Errorf("rename board: %w", err)
	}
	return nil
}

type boardDragState struct {
	panning       bool
	panButtonHeld bool
	panStartX     float64
	panStartY     float64
	camStartX     float64
	camStartY     float64

	itemPath       string
	itemStartX     float64
	itemStartY     float64
	itemLastX      float64
	itemLastY      float64
	itemMoved      bool
	itemPanningCam bool
}

func drawBoardDotGrid(d *core.Drawing, size core.Size, colors ui.Colors, cam BoardCamera) {
	pal := colors.Now()
	d.SetFillColor(pal.Inset)
	d.FillRect(0, 0, float32(size.Width), float32(size.Height))

	w := float64(size.Width)
	h := float64(size.Height)
	if w <= 0 || h <= 0 {
		return
	}
	z := boardZoom(cam.Zoom)
	step := boardGridBaseStep
	for step*z < boardGridMinScreenPx {
		step *= 2
	}
	for step*z > boardGridMaxScreenPx && step > 1 {
		step /= 2
	}
	// Guard dot density against extreme aspect ratios or sizes.
	for (w/(step*z))*(h/(step*z)) > 12000 {
		step *= 2
	}

	view := cam.VisibleWorldRect(w, h)
	startX := math.Floor(view.X/step) * step
	startY := math.Floor(view.Y/step) * step
	endX := view.X + view.W + step
	endY := view.Y + view.H + step

	dotR := float32(math.Max(1.0, math.Min(1.6, 1.1+0.25*math.Log2(z))))
	d.SetFillColor(pal.Border.Faded(0.65))
	d.BeginPath()
	for wy := startY; wy <= endY; wy += step {
		sy := float32(wy*z + cam.Y)
		for wx := startX; wx <= endX; wx += step {
			sx := float32(wx*z + cam.X)
			d.Ellipse(sx, sy, dotR, dotR)
		}
	}
	d.Fill()
}

// buildBoardCanvas renders an interactive infinite multi-screen spatial board
// with an adaptive dot grid, wheel zoom-to-cursor, touchpad/middle-drag/space-drag
// pan, viewport-culled artboard cards, section frames, drag-to-reposition, and
// double-click open callbacks.
func buildBoardCanvas(b *flowfile.Board, cam *core.Signal[BoardCamera], selected *core.Signal[string], cb BoardCallbacks) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		if cam == nil {
			initCam := BoardCamera{Zoom: 1}
			cam = core.NewSignal(cx, initCam)
		}
		if selected == nil {
			selected = core.NewSignal(cx, "")
		}

		viewSize := core.NewSignal(cx, core.Size{Width: 1280, Height: 800})
		rev := core.NewSignal(cx, 0)
		panningSig := core.NewSignal(cx, false)
		drag := &boardDragState{}

		// Compute visible paths via a memo keyed on the slice so thumbnail nodes
		// stay mounted across small camera pans.
		visiblePaths := core.NewMemoFunc(cx, func() []string {
			rev.Get()
			c := cam.Get()
			sz := viewSize.Get()
			pad := math.Max(boardCullMinPad/boardZoom(c.Zoom), boardCullMinPad)
			vis := visibleBoardItems(b, c.VisibleWorldRect(float64(sz.Width), float64(sz.Height)), pad)
			paths := make([]string, len(vis))
			for i, it := range vis {
				paths[i] = it.Path
			}
			return paths
		}, slices.Equal[[]string])

		spaceHeld := func() bool {
			return core.Untracked(cx, func() bool { return core.KeyHeld(cx, "space") })
		}

		findItem := func(itemPath string) (flowfile.BoardItem, bool) {
			if b == nil {
				return flowfile.BoardItem{}, false
			}
			clean := cleanBoardPath(itemPath)
			for _, it := range b.Items {
				if cleanBoardPath(it.Path) == clean {
					return it, true
				}
			}
			return flowfile.BoardItem{}, false
		}

		beginCamPan := func(pageX, pageY float64) {
			c := cam.GetUntracked()
			drag.panning = true
			drag.panStartX = pageX
			drag.panStartY = pageY
			drag.camStartX = c.X
			drag.camStartY = c.Y
			panningSig.Set(true)
		}

		updateCamPan := func(pageX, pageY float64) {
			c := cam.GetUntracked()
			c.X = drag.camStartX + (pageX - drag.panStartX)
			c.Y = drag.camStartY + (pageY - drag.panStartY)
			cam.Set(c)
		}

		endCamPan := func() {
			drag.panning = false
			drag.panButtonHeld = false
			panningSig.Set(false)
		}

		fitAll := func() {
			sz := viewSize.GetUntracked()
			fitBoardAll(b, cam, float64(sz.Width), float64(sz.Height), 48)
		}

		grid := core.Canvas{
			TestID: "board-dot-grid",
			Style:  core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
			Draw: func(d *core.Drawing, size core.Size) {
				drawBoardDotGrid(d, size, colors, cam.Get())
			},
		}

		backdrop := core.View{
			TestID:  "board-backdrop",
			NoFocus: true,
			Style:   core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
			OnPress: func(ev core.PressEvent) {
				selected.Set("")
			},
		}

		sectionsLayer := core.Dynamic(func(cx *core.Scope) core.Node {
			rev.Get()
			if b == nil || len(b.Sections) == 0 {
				return nil
			}
			nodes := make([]core.Node, 0, len(b.Sections))
			for _, sec := range b.Sections {
				if sec.W <= 0 || sec.H <= 0 {
					continue
				}
				secCopy := sec
				nodes = append(nodes, core.View{
					TestID: "board-section-" + secCopy.Name,
					Style: core.Style{
						Position:      core.Absolute,
						Left:          core.Pt(core.Points(secCopy.X)),
						Top:           core.Pt(core.Points(secCopy.Y)),
						Width:         core.Pt(core.Points(secCopy.W)),
						Height:        core.Pt(core.Points(secCopy.H)),
						CornerRadius:  14,
						BorderWidth:   1,
						BorderStyle:   core.BorderDashed,
						PointerEvents: core.PointerEventsNone,
					},
					StyleFunc: func() core.Style {
						base := colors.Accent()
						if secCopy.Color != "" {
							if parsed, err := core.ParseColor(secCopy.Color); err == nil {
								base = parsed
							}
						}
						return core.Style{
							Background:  base.Faded(0.06),
							BorderColor: base.Faded(0.35),
						}
					},
					Children: []core.Node{
						core.Text{
							Content:       secCopy.Name,
							MaxLines:      1,
							PointerEvents: core.PointerEventsNone,
							StyleFunc: func() core.Style {
								z := boardZoom(cam.Get().Zoom)
								k := math.Min(1/z, 3.5)
								return core.Style{
									Position:        core.Absolute,
									Left:            core.Pt(16),
									Top:             core.Pt(12),
									FontSize:        boardSectionLabelSize,
									FontWeight:      ui.Semibold,
									Color:           colors.Muted(),
									Transform:       core.Transform{Scale: float32(k)},
									TransformOrigin: core.ObjectPosition{X: core.PositionAxis{Offset: core.Pt(0)}, Y: core.PositionAxis{Offset: core.Pt(0)}},
								}
							},
						},
					},
				})
			}
			return core.Group(nodes)
		})

		itemsLayer := core.Dynamic(func(cx *core.Scope) core.Node {
			paths := visiblePaths.Get()
			if len(paths) == 0 {
				return nil
			}
			nodes := make([]core.Node, 0, len(paths))
			for _, itemPath := range paths {
				it, ok := findItem(itemPath)
				if !ok || it.Hidden {
					continue
				}
				nodes = append(nodes, buildBoardItemCard(cx, b, it, cam, selected, rev, colors, drag, spaceHeld, beginCamPan, updateCamPan, endCamPan, findItem, cb))
			}
			return core.Group(nodes)
		})

		world := core.View{
			TestID: "board-world",
			Style: core.Style{
				Position:        core.Absolute,
				Left:            core.Pt(0),
				Top:             core.Pt(0),
				PointerEvents:   core.PointerEventsBoxNone,
				TransformOrigin: core.ObjectPosition{X: core.PositionAxis{Offset: core.Pt(0)}, Y: core.PositionAxis{Offset: core.Pt(0)}},
			},
			StyleFunc: func() core.Style {
				c := cam.Get()
				z := boardZoom(c.Zoom)
				return core.Style{
					Transform: core.Transform{
						TranslateX: core.Points(c.X),
						TranslateY: core.Points(c.Y),
						Scale:      float32(z),
					},
				}
			},
			Children: []core.Node{sectionsLayer, itemsLayer},
		}

		toolbar := core.View{
			TestID: "board-controls",
			Style: core.Style{
				Position:     core.Absolute,
				Right:        core.Pt(12),
				Bottom:       core.Pt(12),
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          4,
				Padding:      core.All(4),
				CornerRadius: ui.RadiusControl + 4,
				BorderWidth:  1,
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Background:  colors.Surface().Faded(0.92),
					BorderColor: colors.Border(),
				}
			},
			Children: []core.Node{
				ui.IconButton{
					Icon:   lucide.Minus,
					Label:  "Zoom Out",
					TestID: "board-zoom-out",
					OnPress: func() {
						sz := viewSize.GetUntracked()
						c := cam.GetUntracked()
						c.ZoomAt(float64(sz.Width)/2, float64(sz.Height)/2, 1/1.25)
						cam.Set(c)
					},
				},
				core.Text{
					TestID: "board-zoom-label",
					Style:  core.Style{MinWidth: core.Pt(44), TextAlign: core.TextAlignCenter, FontSize: 12, FontWeight: ui.Medium},
					StyleFunc: func() core.Style {
						return core.Style{Color: colors.Muted()}
					},
					ContentFunc: func() string {
						return fmt.Sprintf("%d%%", int(math.Round(boardZoom(cam.Get().Zoom)*100)))
					},
				},
				ui.IconButton{
					Icon:   lucide.Plus,
					Label:  "Zoom In",
					TestID: "board-zoom-in",
					OnPress: func() {
						sz := viewSize.GetUntracked()
						c := cam.GetUntracked()
						c.ZoomAt(float64(sz.Width)/2, float64(sz.Height)/2, 1.25)
						cam.Set(c)
					},
				},
				ui.IconButton{
					Icon:    lucide.Scan,
					Label:   "Fit All",
					TestID:  "board-fit-all",
					OnPress: fitAll,
				},
			},
		}

		return core.View{
			TestID:  "board-canvas",
			NoFocus: true,
			Style: ui.FillRest.Merge(core.Style{
				Overflow: core.Hidden,
			}),
			StyleFunc: func() core.Style {
				cursor := core.CursorDefault
				if panningSig.Get() {
					cursor = core.CursorGrabbing
				} else if core.KeyHeld(cx, "space") {
					cursor = core.CursorGrab
				}
				return core.Style{Cursor: cursor}
			},
			OnLayout: func(bounds core.Bounds) {
				if bounds.Size.Width > 0 && bounds.Size.Height > 0 {
					viewSize.Set(bounds.Size)
				}
			},
			OnWheel: func(ev core.WheelEvent) {
				modified := ev.Modifiers.Control || ev.Modifiers.Platform
				c := cam.GetUntracked()
				switch {
				case ev.Phase == core.GestureEnded || ev.Phase == core.GestureCancelled:
					return
				case ev.Touchpad && !modified:
					c.X += float64(ev.Delta.X)
					c.Y += float64(ev.Delta.Y)
					cam.Set(c)
				case !ev.Touchpad && !modified && ev.Delta.Y == 0:
					c.X += float64(ev.Delta.X)
					cam.Set(c)
				default:
					dist := boardWheelZoomDist
					if ev.Touchpad {
						dist = boardPinchZoomDist
					}
					factor := math.Exp(float64(ev.Delta.Y) * math.Log(1.5) / dist)
					c.ZoomAt(float64(ev.Position.X), float64(ev.Position.Y), factor)
					cam.Set(c)
				}
			},
			OnMouseDown: func(ev core.MouseButtonEvent) {
				if ev.Button == core.MouseButtonMiddle || (ev.Button == core.MouseButtonLeft && spaceHeld()) {
					drag.panButtonHeld = true
					beginCamPan(float64(ev.PagePosition.X), float64(ev.PagePosition.Y))
				}
			},
			OnMouseMove: func(ev core.MouseEvent) {
				if drag.panButtonHeld && drag.panning {
					updateCamPan(float64(ev.PagePosition.X), float64(ev.PagePosition.Y))
				}
			},
			OnMouseUp: func(ev core.MouseButtonEvent) {
				if drag.panButtonHeld {
					endCamPan()
				}
			},
			PanActivation: core.PanActivation{ActiveOffsetX: 2, ActiveOffsetY: 2},
			OnPan: func(ev core.PanEvent) {
				switch ev.Phase {
				case core.GestureBegan:
					if !drag.panning {
						beginCamPan(float64(ev.PagePosition.X), float64(ev.PagePosition.Y))
					}
				case core.GestureChanged:
					if drag.panning && !drag.panButtonHeld {
						updateCamPan(float64(ev.PagePosition.X), float64(ev.PagePosition.Y))
					}
				case core.GestureEnded, core.GestureCancelled:
					if drag.panning && !drag.panButtonHeld {
						endCamPan()
					}
				}
			},
			Children: []core.Node{grid, backdrop, world, toolbar},
		}
	})
}

func buildBoardItemCard(
	cx *core.Scope,
	b *flowfile.Board,
	initial flowfile.BoardItem,
	cam *core.Signal[BoardCamera],
	selected *core.Signal[string],
	rev *core.Signal[int],
	colors ui.Colors,
	drag *boardDragState,
	spaceHeld func() bool,
	beginCamPan func(pageX, pageY float64),
	updateCamPan func(pageX, pageY float64),
	endCamPan func(),
	findItem func(itemPath string) (flowfile.BoardItem, bool),
	cb BoardCallbacks,
) core.Node {
	itemPath := initial.Path
	w, h := boardItemSize(initial)
	label := path.Base(cleanBoardPath(itemPath))
	if label == "" || label == "." {
		label = itemPath
	}

	current := func() flowfile.BoardItem {
		rev.Get()
		if it, ok := findItem(itemPath); ok {
			return it
		}
		return initial
	}

	var thumb core.Node
	if cb.RenderThumb != nil {
		scale := boardZoom(cam.GetUntracked().Zoom)
		thumb = cb.RenderThumb(initial, scale)
	} else {
		thumb = core.View{
			Style: core.Style{
				Width:          core.Pct(100),
				Height:         core.Pct(100),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Gap:            6,
				Padding:        core.All(16),
			},
			Children: []core.Node{
				core.Text{
					Content:  label,
					MaxLines: 2,
					Style:    core.Style{FontSize: 14, FontWeight: ui.Semibold, TextAlign: core.TextAlignCenter},
					StyleFunc: func() core.Style {
						return core.Style{Color: colors.Text()}
					},
				},
				core.Text{
					Content: fmt.Sprintf("%g × %g", math.Round(w), math.Round(h)),
					Style:   core.Style{FontSize: 12},
					StyleFunc: func() core.Style {
						return core.Style{Color: colors.Muted()}
					},
				},
			},
		}
	}

	header := core.View{
		Style: core.Style{
			Position:        core.Absolute,
			Left:            core.Pt(0),
			Top:             core.Pt(-boardLabelHeight - boardLabelGap),
			Height:          core.Pt(boardLabelHeight),
			Direction:       core.Row,
			AlignItems:      core.AlignCenter,
			Gap:             6,
			PointerEvents:   core.PointerEventsNone,
			TransformOrigin: core.ObjectPosition{X: core.PositionAxis{Offset: core.Pt(0)}, Y: core.PositionAxis{Offset: core.Pct(100)}},
		},
		StyleFunc: func() core.Style {
			z := boardZoom(cam.Get().Zoom)
			k := math.Min(1/z, 4.0)
			return core.Style{
				Top:       core.Pt(core.Points(-boardLabelGap*k - boardLabelHeight)),
				Transform: core.Transform{Scale: float32(k)},
			}
		},
		Children: []core.Node{
			core.Text{
				Content:  label,
				MaxLines: 1,
				Style:    core.Style{FontSize: boardLabelFontSize, FontWeight: ui.Medium},
				StyleFunc: func() core.Style {
					if selected.Get() == itemPath {
						return core.Style{Color: colors.Accent()}
					}
					return core.Style{Color: colors.Muted()}
				},
			},
			core.Show{
				When: func() bool { return current().Locked },
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						TestID: "board-locked-" + label,
						Style: core.Style{
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Gap:          3,
							Padding:      core.Symmetric(1, 6),
							CornerRadius: 999,
						},
						StyleFunc: func() core.Style {
							return core.Style{Background: colors.Raised()}
						},
						Children: []core.Node{
							ui.Icon(lucide.Lock, 10, colors.Muted),
							core.Text{
								Content: "Locked",
								Style:   core.Style{FontSize: 10, FontWeight: ui.Medium},
								StyleFunc: func() core.Style {
									return core.Style{Color: colors.Muted()}
								},
							},
						},
					}
				},
			},
		},
	}

	card := core.View{
		TestID: "board-item-card-" + label,
		Style: core.Style{
			Width:        core.Pt(core.Points(w)),
			Height:       core.Pt(core.Points(h)),
			CornerRadius: 6,
			Overflow:     core.Hidden,
		},
		StyleFunc: func() core.Style {
			pal := colors.Now()
			isSelected := selected.Get() == itemPath
			z := boardZoom(cam.Get().Zoom)
			shadows := []core.BoxShadow{
				{Offset: core.Point{Y: core.Points(4 / math.Max(z, 0.5))}, Blur: core.Points(16 / math.Max(z, 0.5)), Color: core.RGBA(0x000000, 0.14)},
			}
			if isSelected {
				ringW := core.Points(math.Max(1.5, 2.0/z))
				shadows = append([]core.BoxShadow{{Spread: ringW, Color: pal.Accent}}, shadows...)
			}
			return core.Style{
				Background: pal.Surface,
				Shadows:    shadows,
			}
		},
		Children: []core.Node{thumb},
	}

	return core.View{
		TestID:  "board-item-" + itemPath,
		NoFocus: true,
		StyleFunc: func() core.Style {
			it := current()
			cursor := core.CursorMove
			if it.Locked {
				cursor = core.CursorDefault
			}
			return core.Style{
				Position: core.Absolute,
				Left:     core.Pt(core.Points(it.X)),
				Top:      core.Pt(core.Points(it.Y)),
				Width:    core.Pt(core.Points(w)),
				Height:   core.Pt(core.Points(h)),
				Cursor:   cursor,
			}
		},
		OnPress: func(ev core.PressEvent) {
			selected.Set(itemPath)
			if ev.Clicks >= 2 && cb.OnOpen != nil {
				cb.OnOpen(itemPath)
			}
		},
		PanActivation: core.PanActivation{ActiveOffsetX: 3, ActiveOffsetY: 3},
		OnPan: func(ev core.PanEvent) {
			switch ev.Phase {
			case core.GestureBegan:
				if spaceHeld() {
					drag.itemPanningCam = true
					beginCamPan(float64(ev.PagePosition.X), float64(ev.PagePosition.Y))
					return
				}
				drag.itemPanningCam = false
				selected.Set(itemPath)
				it, ok := findItem(itemPath)
				if !ok || it.Locked {
					drag.itemPath = ""
					return
				}
				drag.itemPath = itemPath
				drag.panStartX = float64(ev.PagePosition.X)
				drag.panStartY = float64(ev.PagePosition.Y)
				drag.itemStartX = it.X
				drag.itemStartY = it.Y
				drag.itemLastX = it.X
				drag.itemLastY = it.Y
				drag.itemMoved = false
			case core.GestureChanged:
				if drag.itemPanningCam {
					updateCamPan(float64(ev.PagePosition.X), float64(ev.PagePosition.Y))
					return
				}
				if drag.itemPath != itemPath || b == nil {
					return
				}
				z := boardZoom(cam.GetUntracked().Zoom)
				newX := drag.itemStartX + (float64(ev.PagePosition.X)-drag.panStartX)/z
				newY := drag.itemStartY + (float64(ev.PagePosition.Y)-drag.panStartY)/z
				if newX == drag.itemLastX && newY == drag.itemLastY {
					return
				}
				b.MoveItem(itemPath, newX, newY)
				drag.itemLastX = newX
				drag.itemLastY = newY
				drag.itemMoved = true
				rev.Set(rev.GetUntracked() + 1)
				if cb.OnMove != nil {
					cb.OnMove(itemPath, newX, newY)
				}
			case core.GestureEnded, core.GestureCancelled:
				if drag.itemPanningCam {
					drag.itemPanningCam = false
					endCamPan()
					return
				}
				if drag.itemPath != itemPath {
					return
				}
				moved := drag.itemMoved && (drag.itemLastX != drag.itemStartX || drag.itemLastY != drag.itemStartY)
				drag.itemPath = ""
				drag.itemMoved = false
				if moved && cb.OnSave != nil {
					cb.OnSave(b)
				}
			}
		},
		Children: []core.Node{header, card},
	}
}
