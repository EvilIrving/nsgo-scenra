package scenraview

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/base/camera"
	baseflow "github.com/nsgo-dev/nsgo/base/flow"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	uiflow "github.com/nsgo-dev/nsgo/ui/flow"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// nodeKey is the diagram's ID of the node with id of the flow at index
// flow of a file, and splitNode its parts.
func nodeKey(flow int, id string) string { return strconv.Itoa(flow) + "/" + id }

func splitNode(key string) (flow int, id string, ok bool) {
	head, id, ok := strings.Cut(key, "/")
	n, err := strconv.Atoi(head)
	if !ok || err != nil || n < 0 {
		return 0, "", false
	}
	return n, id, true
}

// nodeOf is the node of f's flows with the diagram's ID key.
func nodeOf(f flowfile.File, key string) (flowfile.Node, bool) {
	flow, id, ok := splitNode(key)
	if !ok || flow >= len(f.Flows) {
		return flowfile.Node{}, false
	}
	return f.Flows[flow].Node(id)
}

// flowCardWidth, flowNodeGap and flowRankGap keep multi-rank left-to-right
// flows compact while leaving room for orthogonal edge-label pills.
const (
	flowCardWidth core.Points = 196
	flowNodeGap   core.Points = 32
	flowRankGap   core.Points = 64
)

// opaqueColor returns c with full opacity, or 0 if unset.
func opaqueColor(c core.Color) core.Color {
	if c == 0 {
		return 0
	}
	return core.RGBA(uint32(c)>>8, 1)
}

// flowNodeTheme holds a node card's semantic colors and border styling.
type flowNodeTheme struct {
	accent      core.Color
	bg          core.Color
	border      core.Color
	borderWidth core.Points
	borderStyle core.BorderStyle
	icon        func() *core.SVG
}

func flowKindIcon(kind string) func() *core.SVG {
	switch kind {
	case "start":
		return lucide.Play
	case "end":
		return lucide.Flag
	case "decision":
		return lucide.Split
	case "data":
		return lucide.Database
	case "note":
		return lucide.StickyNote
	default:
		return lucide.ListChecks
	}
}

func flowNodeThemeFromPalette(kind, status string, dark bool, p ui.Palette) flowNodeTheme {
	surface := opaqueColor(p.Surface)
	text := opaqueColor(p.Text)
	bgBase := opaqueColor(p.Background)

	nt := flowNodeTheme{
		accent:      p.Accent,
		bg:          surface,
		border:      ui.Mix(surface, text, 0.18),
		borderWidth: 1,
		borderStyle: core.BorderSolid,
		icon:        flowKindIcon(kind),
	}
	if dark {
		nt.border = ui.Mix(surface, text, 0.22)
	}

	tinted := false
	switch kind {
	case "start":
		tinted = true
		if dark {
			nt.accent = core.RGB(0x2dd4bf) // teal
		} else {
			nt.accent = core.RGB(0x0d9488)
		}
	case "end":
		tinted = true
		if status == "blocked" {
			nt.icon = lucide.CircleSlash
			if dark {
				nt.accent = core.RGB(0xfb7185) // rose
			} else {
				nt.accent = core.RGB(0xe11d48)
			}
		} else {
			nt.icon = lucide.CircleCheck
			if dark {
				nt.accent = core.RGB(0x4ade80) // emerald-lime
			} else {
				nt.accent = core.RGB(0x16a34a)
			}
		}
	case "cancel", "discard", "error":
		tinted = true
		nt.icon = lucide.CircleSlash
		if dark {
			nt.accent = core.RGB(0xfb7185) // rose
		} else {
			nt.accent = core.RGB(0xe11d48)
		}
	case "decision":
		tinted = true
		if dark {
			nt.accent = core.RGB(0xfbbf24)
		} else {
			nt.accent = core.RGB(0xd97706)
		}
	case "data":
		tinted = true
		if dark {
			nt.accent = core.RGB(0x38bdf8)
		} else {
			nt.accent = core.RGB(0x0284c7)
		}
	case "note":
		nt.accent = p.Muted
		nt.borderStyle = core.BorderDashed
		if dark {
			nt.bg = ui.Mix(surface, bgBase, 0.35)
			nt.border = ui.Mix(surface, text, 0.3)
		} else {
			nt.bg = ui.Mix(surface, bgBase, 0.5)
			nt.border = ui.Mix(surface, text, 0.28)
		}
	}
	if tinted {
		if dark {
			nt.bg = ui.Mix(surface, nt.accent, 0.14)
			nt.border = ui.Mix(surface, nt.accent, 0.50)
		} else {
			nt.bg = ui.Mix(surface, nt.accent, 0.08)
			nt.border = ui.Mix(surface, nt.accent, 0.42)
		}
	}
	switch status {
	case "done":
		if kind == "" || kind == "task" {
			if dark {
				nt.accent = core.RGB(0x4ade80) // emerald-lime
			} else {
				nt.accent = core.RGB(0x16a34a)
			}
			nt.border = ui.Mix(surface, nt.accent, 0.48)
		}
	case "doing":
		doing := opaqueColor(p.Accent)
		if doing == 0 {
			doing = core.RGB(0x2563eb)
			if dark {
				doing = core.RGB(0xc8ff2e)
			}
		}
		nt.border = ui.Mix(surface, doing, 0.85)
		nt.borderWidth = 1.5
		nt.borderStyle = core.BorderSolid
	case "blocked":
		rose := core.RGB(0xe11d48)
		if dark {
			rose = core.RGB(0xfb7185)
		}
		nt.accent = rose
		nt.border = ui.Mix(surface, rose, 0.85)
		nt.borderWidth = 1.5
		nt.borderStyle = core.BorderSolid
	}
	return nt
}

func flowLookFromPalette(dark bool, p ui.Palette) baseflow.Look {
	bg := opaqueColor(p.Background)
	surface := opaqueColor(p.Surface)
	text := opaqueColor(p.Text)
	if dark {
		return baseflow.Look{
			Line:            ui.Mix(bg, text, 0.45),
			Emphasis:        p.Accent,
			Label:           text,
			LabelBackground: ui.Mix(surface, text, 0.1),
			LabelBorder:     ui.Mix(surface, text, 0.28),
		}
	}
	return baseflow.Look{
		Line:            ui.Mix(bg, text, 0.42),
		Emphasis:        p.Accent,
		Label:           text,
		LabelBackground: surface,
		LabelBorder:     ui.Mix(surface, text, 0.22),
	}
}

func flowBackEdgeColor(dark bool, p ui.Palette) core.Color {
	text := opaqueColor(p.Text)
	if dark {
		return ui.Mix(core.RGB(0xfbbf24), text, 0.2)
	}
	return ui.Mix(core.RGB(0xd97706), text, 0.25)
}

// backEdgeIndices finds edges that close a cycle using the same depth-first
// traversal order as base/flow's layout so reverse edges can be distinguished.
func backEdgeIndices(nodes []flowfile.Node, edges []flowfile.Edge) map[int]bool {
	index := make(map[string]int, len(nodes))
	for i, n := range nodes {
		if _, exists := index[n.ID]; !exists && n.ID != "" {
			index[n.ID] = i
		}
	}
	n := len(nodes)
	out := make([][]int, n)
	targets := make([]int, len(edges))
	for i, e := range edges {
		s, ok1 := index[e.From]
		t, ok2 := index[e.To]
		if !ok1 || !ok2 || s == t {
			targets[i] = -1
			continue
		}
		targets[i] = t
		out[s] = append(out[s], i)
	}
	back := map[int]bool{}
	state := make([]uint8, n)
	type frame struct{ node, next int }
	for root := range n {
		if state[root] != 0 {
			continue
		}
		stack := []frame{{root, 0}}
		state[root] = 1
		for len(stack) > 0 {
			f := &stack[len(stack)-1]
			if f.next == len(out[f.node]) {
				state[f.node] = 2
				stack = stack[:len(stack)-1]
				continue
			}
			ei := out[f.node][f.next]
			f.next++
			t := targets[ei]
			if t < 0 {
				continue
			}
			switch state[t] {
			case 1:
				back[ei] = true
			case 0:
				state[t] = 1
				stack = append(stack, frame{t, 0})
			}
		}
	}
	return back
}

// flowDataStyled maps the flow at index i of doc onto a diagram's data. Each
// node's face reads its node from doc, as the view keeps a face while its
// ID stays.
func flowDataStyled(cx *core.Scope, doc func() flowfile.File, i int) func() uiflow.Data {
	colors := ui.ColorsOf(cx)
	return func() uiflow.Data {
		var data uiflow.Data
		f := doc()
		if i >= len(f.Flows) {
			return data
		}
		fl := f.Flows[i]
		back := backEdgeIndices(fl.Nodes, fl.Edges)
		backColor := flowBackEdgeColor(cx.Dark(), colors.Now())
		for _, n := range fl.Nodes {
			data.Nodes = append(data.Nodes, uiflow.Node{ID: n.ID, Label: n.Label, Muted: n.Status == "skipped",
				Content: nodeCard{doc: doc, key: nodeKey(i, n.ID)}})
		}
		for idx, l := range fl.Edges {
			edge := uiflow.Edge{Source: l.From, Target: l.To, Label: l.Label, Dashed: l.Dashed}
			if back[idx] {
				edge.Color = backColor
			}
			data.Edges = append(data.Edges, edge)
		}
		return data
	}
}

// flowDirection is the way the flow at index i of doc points.
func flowDirection(doc func() flowfile.File, i int) func() uiflow.Direction {
	return func() uiflow.Direction {
		if f := doc(); i < len(f.Flows) && f.Flows[i].Direction == flowfile.Right {
			return uiflow.LeftToRight
		}
		return uiflow.TopToBottom
	}
}

// chart is the state of the diagram of the flow at index i, kept by the
// editor so a diagram at an index stays as files change.
func (e *Editor) chart(i int) *uiflow.State {
	for len(e.charts) <= i {
		e.charts = append(e.charts, &uiflow.State{})
	}
	return e.charts[i]
}

// flowRouteOptionsFor builds the shared RouteFlow options for fl so Canvas,
// SVG, and PDF output share identical geometry. Very wide left-to-right flows
// wrap into compact rows while compact cyclic flows stay on one band.
func flowRouteOptionsFor(fl flowfile.Flow) FlowRouteOptions {
	maxRanks := 0
	if fl.Direction == flowfile.Right && len(fl.Nodes) > 10 {
		maxRanks = 5
	}
	return FlowRouteOptions{
		Direction:      fl.Direction,
		NodeGap:        float64(flowNodeGap),
		RankGap:        float64(flowRankGap),
		Padding:        36,
		MaxRanksPerRow: maxRanks,
	}
}

// flowBoardRoutedSize returns the deterministic routed canvas size for f's
// flows (or one flow when flowIndex >= 0) without waiting for card measurement.
func flowBoardRoutedSize(f flowfile.File, flowIndex int) core.Size {
	if flowIndex >= 0 && flowIndex < len(f.Flows) {
		g := RouteFlow(f.Flows[flowIndex], flowRouteOptionsFor(f.Flows[flowIndex]))
		return core.Size{Width: core.Points(g.Width), Height: core.Points(g.Height)}
	}
	_, total := flowLayout(f, func(i int) core.Size {
		g := RouteFlow(f.Flows[i], flowRouteOptionsFor(f.Flows[i]))
		return core.Size{Width: core.Points(g.Width), Height: core.Points(g.Height)}
	})
	return total
}

// routedFlowState mirrors the live RoutedGraph, hit-testing, and hover/selection
// state for one flow diagram mounted by flowBoard.
type routedFlowState struct {
	mu          sync.RWMutex
	graph       *RoutedGraph
	hoveredNode *core.Signal[string]
	hoveredEdge *core.Signal[int]
	selected    func() string
	onSelect    func(id string)
	onOpen      func(id string)
	cam         *camera.State
	origin      func() core.Point
}

var (
	routedFlowStatesMu sync.RWMutex
	routedFlowStates   = map[*uiflow.State]*routedFlowState{}
)

func registerRoutedFlowState(key *uiflow.State, rs *routedFlowState) {
	if key == nil || rs == nil {
		return
	}
	routedFlowStatesMu.Lock()
	routedFlowStates[key] = rs
	routedFlowStatesMu.Unlock()
}

func unregisterRoutedFlowState(key *uiflow.State, rs *routedFlowState) {
	if key == nil {
		return
	}
	routedFlowStatesMu.Lock()
	if routedFlowStates[key] == rs {
		delete(routedFlowStates, key)
	}
	routedFlowStatesMu.Unlock()
}

func routedFlowStateFor(key *uiflow.State) *routedFlowState {
	if key == nil {
		return nil
	}
	routedFlowStatesMu.RLock()
	rs := routedFlowStates[key]
	routedFlowStatesMu.RUnlock()
	return rs
}

func (s *routedFlowState) setGraph(g *RoutedGraph) {
	s.mu.Lock()
	s.graph = g
	s.mu.Unlock()
}

func (s *routedFlowState) Graph() *RoutedGraph {
	s.mu.RLock()
	g := s.graph
	s.mu.RUnlock()
	return g
}

func (s *routedFlowState) Ready() bool {
	return s.Graph() != nil
}

func (s *routedFlowState) Size() core.Size {
	g := s.Graph()
	if g == nil {
		return core.Size{}
	}
	return core.Size{Width: core.Points(g.Width), Height: core.Points(g.Height)}
}

func (s *routedFlowState) Bounds(id string) (core.Bounds, bool) {
	g := s.Graph()
	if g == nil {
		return core.Bounds{}, false
	}
	rn, ok := g.Node(id)
	if !ok {
		return core.Bounds{}, false
	}
	return core.Bounds{
		Origin: core.Point{X: core.Points(rn.X), Y: core.Points(rn.Y)},
		Size:   core.Size{Width: core.Points(rn.W), Height: core.Points(rn.H)},
	}, true
}

func (s *routedFlowState) Position(id string) (x, y float32, ok bool) {
	b, ok := s.Bounds(id)
	return float32(b.Origin.X), float32(b.Origin.Y), ok
}

func (s *routedFlowState) NodeAt(p core.Point) string {
	g := s.Graph()
	if g == nil {
		return ""
	}
	if rn, ok := g.NodeAt(float64(p.X), float64(p.Y)); ok {
		return rn.ID
	}
	return ""
}

func (s *routedFlowState) EdgeAt(p core.Point) (RoutedEdge, bool) {
	g := s.Graph()
	if g == nil {
		return RoutedEdge{}, false
	}
	return g.EdgeAt(float64(p.X), float64(p.Y))
}

func (s *routedFlowState) Hovered() string {
	if s.hoveredNode == nil {
		return ""
	}
	return s.hoveredNode.Get()
}

func (s *routedFlowState) HoveredEdge() int {
	if s.hoveredEdge == nil {
		return -1
	}
	return s.hoveredEdge.Get()
}

func (s *routedFlowState) Hover(p core.Point, over bool) {
	g := s.Graph()
	if !over || g == nil {
		if s.hoveredNode != nil && s.hoveredNode.GetUntracked() != "" {
			s.hoveredNode.Set("")
		}
		if s.hoveredEdge != nil && s.hoveredEdge.GetUntracked() != -1 {
			s.hoveredEdge.Set(-1)
		}
		return
	}
	if rn, ok := g.NodeAt(float64(p.X), float64(p.Y)); ok {
		if s.hoveredNode != nil && s.hoveredNode.GetUntracked() != rn.ID {
			s.hoveredNode.Set(rn.ID)
		}
		if s.hoveredEdge != nil && s.hoveredEdge.GetUntracked() != -1 {
			s.hoveredEdge.Set(-1)
		}
		return
	}
	if s.hoveredNode != nil && s.hoveredNode.GetUntracked() != "" {
		s.hoveredNode.Set("")
	}
	edgeIdx := -1
	if re, ok := g.EdgeAt(float64(p.X), float64(p.Y)); ok {
		edgeIdx = re.Index
	}
	if s.hoveredEdge != nil && s.hoveredEdge.GetUntracked() != edgeIdx {
		s.hoveredEdge.Set(edgeIdx)
	}
}

func (s *routedFlowState) Press(p core.Point, ev core.PressEvent) bool {
	g := s.Graph()
	if g == nil {
		return false
	}
	if rn, ok := g.NodeAt(float64(p.X), float64(p.Y)); ok {
		if s.onSelect != nil {
			s.onSelect(rn.ID)
		}
		if ev.Clicks >= 2 && s.onOpen != nil {
			s.onOpen(rn.ID)
		}
		return true
	}
	if re, ok := g.EdgeAt(float64(p.X), float64(p.Y)); ok {
		if s.hoveredEdge != nil {
			s.hoveredEdge.Set(re.Index)
		}
		if s.onSelect != nil {
			s.onSelect("")
		}
		return true
	}
	if s.hoveredEdge != nil && s.hoveredEdge.GetUntracked() != -1 {
		s.hoveredEdge.Set(-1)
	}
	if s.onSelect != nil {
		s.onSelect("")
	}
	return false
}

func (s *routedFlowState) Reveal(id string) {
	if s.cam == nil {
		return
	}
	b, ok := s.Bounds(id)
	if !ok {
		return
	}
	if s.origin != nil {
		o := s.origin()
		b.Origin.X += o.X
		b.Origin.Y += o.Y
	}
	s.cam.Center(b)
}

// revealNode has the camera center the node with the key.
func (e *Editor) revealNode(key string) {
	if flow, id, ok := splitNode(key); ok {
		st := e.chart(flow)
		if rs := routedFlowStateFor(st); rs != nil {
			rs.Reveal(id)
			return
		}
		st.Reveal(id)
	}
}

// flowLayout is where each flow of f is in the plane, packed f.Spacing()
// apart at the sizes their diagrams laid out at, under their captions when
// there are several, and the size of the whole.
func flowLayout(f flowfile.File, size func(i int) core.Size) ([]core.Point, core.Size) {
	room := core.Points(0)
	if f.Several() {
		room = captionRoom
	}
	sizes := make([]core.Size, len(f.Flows))
	for i := range f.Flows {
		s := size(i)
		sizes[i] = core.Size{Width: s.Width, Height: s.Height + room}
	}
	at, total := pack(sizes, core.Points(f.Spacing()))
	for i := range at {
		at[i].Y += room
	}
	return at, total
}

// nodeCard is a node's face: its kind's icon tile, label and note, and
// its status above them.
type nodeCard struct {
	doc func() flowfile.File
	key string
}

// Render implements core.Node.
func (c nodeCard) Render(cx *core.Scope) core.Node {
	node := core.NewMemo(cx, func() flowfile.Node {
		n, _ := nodeOf(c.doc(), c.key)
		return n
	})
	return core.Dynamic(func(cx *core.Scope) core.Node { return card(cx, node.Get()) })
}

func card(cx *core.Scope, n flowfile.Node) core.Node {
	colors := ui.ColorsOf(cx)
	theme := func() flowNodeTheme { return flowNodeThemeFromPalette(n.Kind, n.Status, cx.Dark(), colors.Now()) }
	tile := func() core.Color { return theme().accent }
	icon := flowKindIcon(n.Kind)
	var rows []core.Node
	if n.Status != "" {
		tr := locales.For(cx)
		color, statusIcon, label := colors.Muted, lucide.CircleDashed, tr.StatusTodo()
		switch n.Status {
		case "doing":
			color, statusIcon, label = colors.Accent, lucide.LoaderCircle, tr.StatusDoing()
		case "done":
			color, statusIcon, label = colors.Up, lucide.CircleCheck, tr.StatusDone()
		case "blocked":
			color, statusIcon, label = colors.Danger, lucide.CircleAlert, tr.StatusBlocked()
		case "skipped":
			statusIcon, label = lucide.CircleSlash, tr.StatusSkipped()
		}
		rows = append(rows, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FontSize: 11, LineHeight: 15}, Children: []core.Node{
			ui.Icon(statusIcon, 12, color), ui.Text(label, 11, ui.Medium, color)}})
	}
	var lines core.Group
	lines = append(lines, core.Text{Content: n.Label, MaxLines: 2, Style: ui.TypeBody.Merge(core.Style{FontWeight: ui.Semibold}), StyleFunc: ui.Colored(colors.Text)})
	if n.Note != "" {
		lines = append(lines, core.Text{Content: n.Note, MaxLines: 3, Style: core.Style{FontSize: 11, LineHeight: 15}, StyleFunc: ui.Colored(colors.Muted)})
	}
	leading := core.View{Style: core.Style{Width: core.Pt(30), Height: core.Pt(30), CornerRadius: 8, FlexShrink: core.Shrink(0),
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
		StyleFunc: func() core.Style {
			alpha := float32(0.14)
			if cx.Dark() {
				alpha = 0.18
			}
			return core.Style{Background: tile().Faded(alpha)}
		},
		Children: []core.Node{ui.Icon(icon, 16, tile)}}
	body := core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 2}, Children: []core.Node{lines}}
	rows = append(rows, core.View{Style: core.Style{Direction: core.Row, Gap: 10}, Children: []core.Node{leading, body}})
	return core.View{
		Style: core.Style{Width: core.Pt(flowCardWidth), Padding: core.All(12), Gap: 8, CornerRadius: uiflow.CardRadius},
		StyleFunc: func() core.Style {
			nt := theme()
			shadow := ui.Shadow(0, 2, 10, 0, ui.Black(0.06))
			if cx.Dark() {
				shadow = ui.Shadow(0, 2, 12, 0, ui.Black(0.28))
			}
			return core.Style{
				Background:  nt.bg,
				BorderColor: nt.border,
				BorderWidth: nt.borderWidth,
				BorderStyle: nt.borderStyle,
				Shadows:     []core.BoxShadow{shadow},
			}
		},
		Children: rows,
	}
}

// flowBoard draws the flows of doc via Scenra's RouteFlow + DrawRoutedFlow on
// core.Canvas so Canvas, SVG, and PDF share one exact RoutedGraph layout. The
// chart signature is retained for caller compatibility; routedFlowStateFor
// exposes the live RoutedGraph, hit-testing, and hover/selection state.
func flowBoard(cx *core.Scope, doc func() flowfile.File, pics func() assets, chart func(i int) *uiflow.State, zoom func() float64,
	wire func(i int, origin func() core.Point, d *uiflow.Diagram), testID string) (core.Node, func() ([]core.Point, core.Size)) {
	graphs := core.NewMemoFunc(cx, func() []*RoutedGraph {
		f := doc()
		out := make([]*RoutedGraph, len(f.Flows))
		for i, fl := range f.Flows {
			out[i] = RouteFlow(fl, flowRouteOptionsFor(fl))
		}
		return out
	}, func(a, b []*RoutedGraph) bool { return false })
	layout := func() ([]core.Point, core.Size) {
		gs := graphs.Get()
		return flowLayout(doc(), func(i int) core.Size {
			if i < len(gs) && gs[i] != nil {
				return core.Size{Width: core.Points(gs[i].Width), Height: core.Points(gs[i].Height)}
			}
			return core.Size{}
		})
	}
	origin := func(i int) core.Point {
		if at, _ := layout(); i < len(at) {
			return at[i]
		}
		return core.Point{}
	}
	item := func(itemCX *core.Scope, i int) core.Node {
		var d uiflow.Diagram
		if wire != nil {
			wire(i, func() core.Point { return origin(i) }, &d)
		}
		st := chart(i)
		rs := &routedFlowState{
			hoveredNode: core.NewSignal(itemCX, ""),
			hoveredEdge: core.NewSignal(itemCX, -1),
			selected:    d.Selected,
			onSelect:    d.OnSelect,
			onOpen:      d.OnOpen,
			cam:         d.Camera,
			origin:      d.Origin,
		}
		graphFor := func() *RoutedGraph {
			gs := graphs.Get()
			if i < len(gs) {
				rs.setGraph(gs[i])
				return gs[i]
			}
			rs.setGraph(nil)
			return nil
		}
		// Seed immediately so Ready(), Size(), and Position() are valid on mount.
		graphFor()
		registerRoutedFlowState(st, rs)
		itemCX.Cleanup(func() { unregisterRoutedFlowState(st, rs) })

		colors := ui.ColorsOf(itemCX)
		empty := d.Empty
		if empty == nil {
			text := d.EmptyText
			if text == "" {
				text = "—"
			}
			empty = core.Text{Content: text, Style: ui.TypeBody, StyleFunc: ui.Colored(colors.Muted)}
		}
		canvas := core.Canvas{
			TestID: "flow-canvas-" + strconv.Itoa(i),
			StyleFunc: func() core.Style {
				g := graphFor()
				if g == nil {
					return core.Style{}
				}
				return core.Style{Width: core.Pt(core.Points(g.Width)), Height: core.Pt(core.Points(g.Height))}
			},
			Draw: func(dr *core.Drawing, _ core.Size) {
				g := graphFor()
				if g == nil || len(g.Nodes) == 0 {
					return
				}
				dark := itemCX.Dark()
				p := colors.Now()
				DrawRoutedFlow(dr, g, dark, p)

				// Highlight hovered edge with a translucent stroke halo.
				if ei := rs.HoveredEdge(); ei >= 0 {
					for _, e := range g.Edges {
						if e.Index != ei || len(e.Points) < 2 {
							continue
						}
						es := routedEdgePalette(e.Semantic, dark, p)
						dr.Save()
						dr.BeginPath()
						traceRoundedOrtho(dr, e.Points, routedCornerRadius)
						dr.SetStrokeColor(es.stroke.Faded(0.35))
						dr.SetLineWidth(6)
						dr.SetLineCap(core.CapRound)
						dr.SetLineJoin(core.JoinRound)
						dr.Stroke()
						dr.Restore()
						break
					}
				}

				// Highlight hovered and selected nodes with crisp accent rings.
				selID := ""
				if rs.selected != nil {
					selID = rs.selected()
				}
				hovID := rs.Hovered()
				if hovID != "" && hovID != selID {
					if rn, ok := g.Node(hovID); ok {
						accent := opaqueColor(p.Accent)
						if accent == 0 {
							accent = core.RGB(0x2563eb)
						}
						dr.BeginPath()
						dr.RoundRect(float32(rn.X-2), float32(rn.Y-2), float32(rn.W+4), float32(rn.H+4), routedCardRadius+2)
						dr.SetStrokeColor(accent.Faded(0.45))
						dr.SetLineWidth(2)
						dr.Stroke()
					}
				}
				if selID != "" {
					if rn, ok := g.Node(selID); ok {
						accent := opaqueColor(p.Accent)
						if accent == 0 {
							accent = core.RGB(0x2563eb)
						}
						dr.BeginPath()
						dr.RoundRect(float32(rn.X-3), float32(rn.Y-3), float32(rn.W+6), float32(rn.H+6), routedCardRadius+3)
						dr.SetStrokeColor(accent.Faded(0.80))
						dr.SetLineWidth(2)
						dr.Stroke()
					}
				}
			},
		}

		// Accessible label overlays positioned at exact routed card frames so
		// screen readers and tests locate nodes without altering canvas paint.
		a11yNodes := core.Dynamic(func(*core.Scope) core.Node {
			g := graphFor()
			if g == nil || len(g.Nodes) == 0 {
				return empty
			}
			children := make([]core.Node, 0, len(g.Nodes)+1)
			children = append(children, canvas)
			for _, rn := range g.Nodes {
				kids := []core.Node{
					core.Text{
						Content:       rn.Label,
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Opacity: core.Alpha(0), FontSize: 1},
					},
				}
				if rn.Note != "" {
					kids = append(kids, core.Text{
						Content:       rn.Note,
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Opacity: core.Alpha(0), FontSize: 1},
					})
				}
				children = append(children, core.View{
					Label:         rn.Label,
					PointerEvents: core.PointerEventsNone,
					Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(rn.X)),
						Top:      core.Pt(core.Points(rn.Y)),
						Width:    core.Pt(core.Points(rn.W)),
						Height:   core.Pt(core.Points(rn.H)),
					},
					Children: kids,
				})
			}
			return core.Group(children)
		})

		return core.Group{
			core.Show{When: func() bool { return doc().Several() }, Then: func(cx *core.Scope) core.Node {
				return core.Dynamic(func(cx *core.Scope) core.Node {
					f := doc()
					if i >= len(f.Flows) {
						return core.Group{}
					}
					name := pics().named(i18n.Language(cx), f.Flows[i].Key, f.Flows[i].Name)
					if name == "" {
						name = f.Flows[i].ID
					}
					width := 0
					if g := graphFor(); g != nil {
						width = int(g.Width)
					}
					return caption(cx, name, origin(i), width, captionRoom+core.Points(f.Spacing()), zoom)
				})
			}},
			core.View{TestID: "flow-" + strconv.Itoa(i), StyleFunc: func() core.Style {
				o := origin(i)
				st := core.Style{Position: core.Absolute, Left: core.Pt(o.X), Top: core.Pt(o.Y)}
				if g := graphFor(); g != nil && len(g.Nodes) > 0 {
					st.Width = core.Pt(core.Points(g.Width))
					st.Height = core.Pt(core.Points(g.Height))
				}
				return st
			}, Children: []core.Node{a11yNodes}},
		}
	}
	count := core.NewMemo(cx, func() int { return len(doc().Flows) })
	indices := func() []int {
		out := make([]int, count.Get())
		for i := range out {
			out[i] = i
		}
		return out
	}
	return core.View{TestID: testID, StyleFunc: func() core.Style {
		_, total := layout()
		return core.Style{Width: core.Pt(total.Width), Height: core.Pt(total.Height)}
	}, Children: []core.Node{core.Each(indices, func(i int) int { return i }, func(itemCX *core.Scope, i func() int, _ func() int) core.Node {
		return item(itemCX, core.Untracked(itemCX, i))
	})}}, layout
}

// flowPane is the flows shown, each a diagram of its own packed on one
// camera under its name when there are several, with the pane's tools
// over them. The camera hands the pointer to the diagram under it. The
// diagrams at each index follow the files shown instead of remounting
// per file, as remounting a chart is costly.
func flowPane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	full := func() bool {
		return slices.ContainsFunc(e.cur().doc.Get().Flows, func(d flowfile.Flow) bool { return len(d.Nodes) > 0 })
	}
	tool := func(icon func() *core.SVG, label string, enabled func() bool, press func(), testID string) core.Node {
		b := ui.IconButton{Icon: icon, Label: label, OnPress: press, TestID: testID}
		if enabled != nil {
			b.Disabled = func() bool { return !enabled() }
		}
		return b
	}
	pane := core.NewSignal(cx, core.Size{})
	pc := &paneCamera{state: e.camera, size: pane.GetUntracked}
	pc.mount(cx, &e.flowCanvas)
	tools := []core.Node{tool(lucide.ArrowRightLeft, tr.LeftToRight(), full, e.ToggleDirection, "direction")}
	tools = append(tools, zoomTools(cx, e, pc, "", full)...)
	toolbar := canvasToolbar(cx, nil, append(tools, tool(lucide.ImageDown, tr.ExportPNG(), full, e.ExportPNG, "flow-export-png"))...)
	doc := func() flowfile.File { return e.cur().doc.Get() }
	count := core.NewMemo(cx, func() int { return len(doc().Flows) })
	selectedIn := func(i int) func() string {
		return func() string {
			if flow, id, ok := splitNode(e.cur().selected.Get()); ok && flow == i {
				return id
			}
			return ""
		}
	}
	board, layout := flowBoard(cx, doc, e.assets.Get, e.chart, e.camera.Zoom, func(i int, origin func() core.Point, d *uiflow.Diagram) {
		d.Camera, d.Origin, d.Selected = e.camera, origin, selectedIn(i)
		d.OnSelect = func(id string) {
			if id == "" {
				e.shown().selected.Set("")
			} else {
				e.shown().selected.Set(nodeKey(i, id))
			}
		}
	}, "flows")
	// flowAt is the flow whose diagram is at a point of the plane, and the
	// point in the diagram's coordinates.
	flowAt := func(p core.Point) (int, core.Point, bool) {
		at, _ := layout()
		for i, o := range at {
			var size core.Size
			if rs := routedFlowStateFor(e.chart(i)); rs != nil {
				size = rs.Size()
			} else {
				size = e.chart(i).Size()
			}
			local := core.Point{X: p.X - o.X, Y: p.Y - o.Y}
			if local.X >= 0 && local.Y >= 0 && local.X < size.Width && local.Y < size.Height {
				return i, local, true
			}
		}
		return 0, core.Point{}, false
	}
	press := func(p core.Point, ev core.PressEvent) bool {
		if i, local, ok := flowAt(p); ok {
			if rs := routedFlowStateFor(e.chart(i)); rs != nil {
				return rs.Press(local, ev)
			}
			return e.chart(i).Press(local, ev)
		}
		if e.shown().selected.GetUntracked() != "" {
			e.shown().selected.Set("")
		}
		return false
	}
	pointAt := func(p core.Point, over bool) {
		i, local, ok := flowAt(p)
		for j := range count.GetUntracked() {
			if rs := routedFlowStateFor(e.chart(j)); rs != nil {
				rs.Hover(local, over && ok && i == j)
			} else {
				e.chart(j).Hover(local, over && ok && i == j)
			}
		}
	}
	canvas := camera.View{TestID: "flow", State: e.camera, Content: board, OnPress: press, OnHover: pointAt, MinZoom: minZoom, MaxZoom: maxZoom, Style: overflowing,
		LabelFunc: func() string {
			nodes, edges := 0, 0
			for _, d := range e.cur().doc.Get().Flows {
				nodes, edges = nodes+len(d.Nodes), edges+len(d.Edges)
			}
			return tr.DiagramLabel(nodes, edges)
		},
		Cursor: func() core.Cursor {
			for j := range count.Get() {
				if rs := routedFlowStateFor(e.chart(j)); rs != nil {
					if rs.Hovered() != "" || rs.HoveredEdge() >= 0 {
						return core.CursorDefault
					}
					continue
				}
				if e.chart(j).Hovered() != "" {
					// Nodes are pressables, which keep the platform's arrow.
					return core.CursorDefault
				}
			}
			return core.CursorAuto
		},
		Children: []core.Node{toolbar}}
	empty := core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(24)}, PointerEvents: core.PointerEventsNone,
		Children: []core.Node{core.Text{Content: tr.FlowEmpty(), Style: ui.TypeBody, StyleFunc: ui.Colored(colors.Muted)}}}
	var menu func(core.ContextMenuEvent)
	if e.opts.OnNodeMenu != nil {
		menu = func(ev core.ContextMenuEvent) {
			for i := range count.GetUntracked() {
				var id string
				if rs := routedFlowStateFor(e.chart(i)); rs != nil {
					id = core.Untracked(cx, rs.Hovered)
				} else {
					id = core.Untracked(cx, e.chart(i).Hovered)
				}
				if id != "" {
					e.opts.OnNodeMenu(NodeMenuEvent{Flow: i, Node: id, At: ev.PagePosition, Modifiers: ev.Modifiers})
					return
				}
			}
		}
	}
	return core.View{Style: ui.FillRest, OnLayout: func(b core.Bounds) { pane.Set(b.Size) }, Children: []core.Node{backdrop(e, colors.Background), withMenu(canvas, menu),
		core.Show{When: func() bool { return !full() }, Then: func(*core.Scope) core.Node { return empty }}}}
}

// toggled is the flows ToggleDirection turns: that of the selected node,
// or else all.
func toggled(f flowfile.File, selected string) []int {
	if flow, _, ok := splitNode(selected); ok && flow < len(f.Flows) {
		return []int{flow}
	}
	var all []int
	for i := range f.Flows {
		all = append(all, i)
	}
	return all
}

// ToggleDirection turns the flow of the selected node, or else every
// flow shown, between down and right as the first of them points,
// unless the agent works.
func (e *Editor) ToggleDirection() {
	d := e.shown()
	f := d.doc.GetUntracked().Clone()
	which := toggled(f, d.selected.GetUntracked())
	if e.locked() || f.Kind != flowfile.Chart || len(which) == 0 {
		return
	}
	to := flowfile.Right
	if f.Flows[which[0]].Direction == flowfile.Right {
		to = flowfile.Down
	}
	for _, i := range which {
		f.Flows[i].Direction = to
	}
	d.change(f, "")
	e.cx.Post(e.camera.Fit)
}
