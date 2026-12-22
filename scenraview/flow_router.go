package scenraview

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// FlowPoint is a 2D point in flow layout coordinates (top-left origin, points).
type FlowPoint struct {
	X, Y float64
}

// FlowRect is an axis-aligned rectangle in flow layout coordinates.
type FlowRect struct {
	X, Y, W, H float64
}

func (r FlowRect) empty() bool { return r.W <= 0 || r.H <= 0 }

func (r FlowRect) contains(x, y float64) bool {
	return !r.empty() && x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

func (r FlowRect) inflate(m float64) FlowRect {
	if r.empty() {
		return r
	}
	return FlowRect{X: r.X - m, Y: r.Y - m, W: r.W + 2*m, H: r.H + 2*m}
}

func (r FlowRect) overlapArea(o FlowRect) float64 {
	if r.empty() || o.empty() {
		return 0
	}
	ix := math.Min(r.X+r.W, o.X+o.W) - math.Max(r.X, o.X)
	iy := math.Min(r.Y+r.H, o.Y+o.H) - math.Max(r.Y, o.Y)
	if ix <= 0 || iy <= 0 {
		return 0
	}
	return ix * iy
}

// FlowRouteOptions configures Scenra's orthogonal Sugiyama flow router.
type FlowRouteOptions struct {
	// Direction overrides flowfile.Flow.Direction when non-empty.
	Direction flowfile.Direction
	// NodeGap is the minimum cross-axis gap between sibling nodes in a rank.
	NodeGap float64
	// RankGap is the minimum gap along the flow axis between adjacent ranks.
	RankGap float64
	// Padding is the outer margin around the routed graph bounds.
	Padding float64
	// MaxRanksPerRow wraps wide graphs into multiple horizontal rows (LR) or
	// vertical columns (TB) when the rank count exceeds MaxRanksPerRow.
	MaxRanksPerRow int
	// MinCardWidth and MaxCardWidth clamp auto-sized node card widths.
	MinCardWidth float64
	MaxCardWidth float64
	// NodeLanes optionally assigns node IDs to named swimlanes/subgraphs.
	NodeLanes map[string]string
	// LaneOrder optionally specifies the display order of swimlanes.
	LaneOrder []string
	// OverridePos optionally pins specific node IDs to manual top-left (X, Y) coordinates.
	OverridePos map[string]FlowPoint
}

// RoutedNode is a positioned, auto-sized node card inside a RoutedGraph.
type RoutedNode struct {
	ID         string
	Label      string
	Note       string
	Kind       string
	Status     string
	Lane       string
	Rank       int
	Order      int
	Row        int
	X, Y, W, H float64
	LabelLines []string
	NoteLines  []string
	semantic   string // "start", "end-positive", "end-negative", "decision", "data", "note", "task"
}

// Rect returns the node's bounding rectangle.
func (n RoutedNode) Rect() FlowRect {
	return FlowRect{X: n.X, Y: n.Y, W: n.W, H: n.H}
}

// RoutedEdge is a routed orthogonal edge with collision-free label pill bounds.
type RoutedEdge struct {
	Index         int
	From, To      string
	Label         string
	Dashed        bool
	IsBack        bool
	IsSelfLoop    bool
	ParallelIndex int
	ParallelCount int
	Points        []FlowPoint
	LabelLines    []string
	LabelRect     FlowRect
	Semantic      string // "normal", "back", "cancel", "positive", "dashed"
}

// RoutedLane is a swimlane/subgraph container behind nodes belonging to Name.
type RoutedLane struct {
	Name       string
	X, Y, W, H float64
	NodeIDs    []string
}

// FlowJump marks a proper orthogonal crossing where a horizontal edge segment
// bridges over a vertical segment from a different edge.
type FlowJump struct {
	EdgeIndex int     // slice index into RoutedGraph.Edges
	SegIndex  int     // horizontal segment index (Points[SegIndex] -> Points[SegIndex+1])
	X, Y      float64 // crossing center in final graph coordinates
	Radius    float64 // semicircle bridge radius in points
}

// RoutedGraph is the single shared layout produced by RouteFlow and consumed by
// core.Canvas (DrawRoutedFlow), SVG export (RoutedGraphToSVG), and PDF export
// (RoutedFlowToPDF).
type RoutedGraph struct {
	ID, Name  string
	Direction flowfile.Direction
	Width     float64
	Height    float64
	Nodes     []RoutedNode
	Edges     []RoutedEdge
	Lanes     []RoutedLane
	Crossings int
	Jumps     []FlowJump
	nodeIndex map[string]int
}

// JumpPoints returns the center points of all line-jump bridges in g.
func (g *RoutedGraph) JumpPoints() []FlowPoint {
	if g == nil || len(g.Jumps) == 0 {
		return nil
	}
	pts := make([]FlowPoint, len(g.Jumps))
	for i, j := range g.Jumps {
		pts[i] = FlowPoint{X: j.X, Y: j.Y}
	}
	return pts
}

// Node returns the routed node with id.
func (g *RoutedGraph) Node(id string) (RoutedNode, bool) {
	if g == nil {
		return RoutedNode{}, false
	}
	if i, ok := g.nodeIndex[id]; ok && i >= 0 && i < len(g.Nodes) {
		return g.Nodes[i], true
	}
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return RoutedNode{}, false
}

// NodeAt returns the topmost routed node containing (x, y).
func (g *RoutedGraph) NodeAt(x, y float64) (RoutedNode, bool) {
	if g == nil {
		return RoutedNode{}, false
	}
	for i := len(g.Nodes) - 1; i >= 0; i-- {
		if g.Nodes[i].Rect().contains(x, y) {
			return g.Nodes[i], true
		}
	}
	return RoutedNode{}, false
}

// EdgeAt returns the edge whose label pill contains (x, y) or whose polyline
// passes within 6 points of (x, y).
func (g *RoutedGraph) EdgeAt(x, y float64) (RoutedEdge, bool) {
	if g == nil {
		return RoutedEdge{}, false
	}
	for i := len(g.Edges) - 1; i >= 0; i-- {
		if g.Edges[i].LabelRect.contains(x, y) {
			return g.Edges[i], true
		}
	}
	const hitRadius = 6.0
	bestIdx := -1
	bestDist := hitRadius + 0.001
	for i, e := range g.Edges {
		for j := 0; j+1 < len(e.Points); j++ {
			dist := pointToSegDist(x, y, e.Points[j], e.Points[j+1])
			if dist < bestDist {
				bestDist = dist
				bestIdx = i
			}
		}
	}
	if bestIdx >= 0 {
		return g.Edges[bestIdx], true
	}
	return RoutedEdge{}, false
}

const (
	routedCardPadX        = 12.0
	routedCardPadY        = 10.0
	routedIconBox         = 26.0
	routedIconGap         = 10.0
	routedStatusFontSize  = 10.0
	routedStatusLineH     = 14.0
	routedStatusGap       = 2.0
	routedLabelFontSize   = 13.0
	routedLabelLineH      = 17.0
	routedNoteFontSize    = 10.5
	routedNoteLineH       = 14.5
	routedNoteGap         = 3.0
	routedEdgeFontSize    = 10.5
	routedEdgeLineH       = 13.5
	routedPillPadX        = 7.0
	routedPillPadY        = 4.0
	routedLanePad         = 24.0
	routedLaneHeaderH     = 26.0
	routedLaneGap         = 24.0
	routedChannelStep     = 32.0
	routedChannelBasePad  = 30.0
	routedSelfLoopStep    = 28.0
	routedSelfLoopBaseGap = 28.0
	routedCornerRadius    = 6.0
	routedCardRadius      = 10.0
	routedArrowLen        = 8.0
	routedArrowHalfW      = 4.0
	routedJumpRadius      = 4.5
	routedJumpHaloWidth   = 4.0
)

func normalizeFlowRouteOptions(f flowfile.Flow, opts FlowRouteOptions) FlowRouteOptions {
	if opts.Direction == "" {
		opts.Direction = f.Direction
	}
	if opts.Direction != flowfile.Right {
		opts.Direction = flowfile.Down
	}
	if opts.NodeGap <= 0 {
		opts.NodeGap = 36
	}
	if opts.RankGap <= 0 {
		opts.RankGap = 76
	}
	if opts.Padding <= 0 {
		opts.Padding = 36
	}
	if opts.MinCardWidth <= 0 {
		opts.MinCardWidth = 156
	}
	if opts.MaxCardWidth <= 0 {
		opts.MaxCardWidth = 300
	}
	if opts.MaxCardWidth < opts.MinCardWidth {
		opts.MaxCardWidth = opts.MinCardWidth
	}
	return opts
}

// RouteFlow runs Scenra's pure-Go Sugiyama layering, crossing minimization,
// auto-sizing, swimlane placement, orthogonal port/channel routing, and
// collision-free edge label placement to produce one shared RoutedGraph.
func RouteFlow(f flowfile.Flow, opts FlowRouteOptions) *RoutedGraph {
	opts = normalizeFlowRouteOptions(f, opts)
	g := &RoutedGraph{
		ID:        f.ID,
		Name:      f.Name,
		Direction: opts.Direction,
		nodeIndex: map[string]int{},
	}

	// Collect unique nodes in stable declaration order and synthesize any
	// undeclared endpoints referenced by edges.
	rawNodes := make([]flowfile.Node, 0, len(f.Nodes))
	addNode := func(n flowfile.Node) {
		if n.ID == "" {
			return
		}
		if _, exists := g.nodeIndex[n.ID]; exists {
			return
		}
		if n.Label == "" {
			n.Label = n.ID
		}
		g.nodeIndex[n.ID] = len(rawNodes)
		rawNodes = append(rawNodes, n)
	}
	for _, n := range f.Nodes {
		addNode(n)
	}
	for _, e := range f.Edges {
		addNode(flowfile.Node{ID: e.From, Label: e.From})
		addNode(flowfile.Node{ID: e.To, Label: e.To})
	}
	if len(rawNodes) == 0 {
		g.Width = 2 * opts.Padding
		g.Height = 2 * opts.Padding
		return g
	}

	// Size every card dynamically while keeping expressions like
	// "doubleTouchMs = 400ms" and "cancel < 0.45" intact on one line.
	g.Nodes = make([]RoutedNode, len(rawNodes))
	for i, n := range rawNodes {
		rn := buildRoutedNode(n, opts)
		g.Nodes[i] = rn
	}

	back := backEdgeIndices(rawNodes, f.Edges)
	g.Edges = make([]RoutedEdge, 0, len(f.Edges))
	for i, e := range f.Edges {
		u, okU := g.nodeIndex[e.From]
		v, okV := g.nodeIndex[e.To]
		if !okU || !okV {
			continue
		}
		re := RoutedEdge{
			Index:      i,
			From:       e.From,
			To:         e.To,
			Label:      e.Label,
			Dashed:     e.Dashed,
			IsBack:     back[i],
			IsSelfLoop: u == v,
		}
		re.Semantic = classifyEdgeSemantic(re, g.Nodes[u], g.Nodes[v])
		if re.Label != "" {
			labelDisplay := formatFlowDisplayText(re.Label)
			re.LabelLines, _ = wrapExpressionAware(labelDisplay, 148, routedEdgeFontSize, false)
			if len(re.LabelLines) == 0 {
				re.LabelLines = []string{labelDisplay}
			}
		}
		g.Edges = append(g.Edges, re)
	}

	assignParallelIndices(g.Edges)

	// Build lane ordering map if swimlanes are requested.
	laneOrder, hasLanes := buildLaneOrder(g.Nodes, opts)

	// Layer assignment (DAG longest-path) + barycenter crossing reduction.
	assignRanks(g, opts)
	orderRanks(g, laneOrder)

	// Assign (X, Y) coordinates (with optional swimlanes, row wrapping, and overrides).
	placeNodes(g, opts, laneOrder, hasLanes)

	// Compute routed orthogonal polylines for self-loops, back-edges, and forward edges.
	routeAllEdges(g, opts)

	// Record preliminary bridge points so edge labels avoid sitting on top of jump arcs.
	g.Crossings, g.Jumps = computeCrossingsAndJumps(g.Edges)

	// Solve collision-free edge label pill placement.
	placeEdgeLabels(g)

	// Recompute swimlane bounds to tightly wrap their member nodes and normalize origin.
	finalizeLanesAndBounds(g, opts, laneOrder, hasLanes)

	// Record final crossing count and jump bridges in shifted graph coordinates.
	g.Crossings, g.Jumps = computeCrossingsAndJumps(g.Edges)

	return g
}

func buildRoutedNode(n flowfile.Node, opts FlowRouteOptions) RoutedNode {
	chromeW := 2*routedCardPadX + routedIconBox + routedIconGap
	maxTextW := math.Max(64, opts.MaxCardWidth-chromeW)
	minTextW := math.Max(48, opts.MinCardWidth-chromeW)

	labelDisplay := formatFlowDisplayText(n.Label)
	noteDisplay := formatFlowDisplayText(n.Note)

	// Widen target wrap width up to maxTextW when compact single lines or atomic
	// expressions fit cleanly without leaving dangling orphan tokens.
	const compactSingleLineCap = 180.0
	targetTextW := math.Min(maxTextW, math.Max(minTextW, widestExpressionAtom(labelDisplay, routedLabelFontSize, true)))
	if fullLabelW := estimateTextWidth(labelDisplay, routedLabelFontSize, true); fullLabelW <= math.Min(maxTextW, compactSingleLineCap) {
		targetTextW = math.Max(targetTextW, fullLabelW)
	}
	if noteDisplay != "" {
		noteAtomW := widestExpressionAtom(noteDisplay, routedNoteFontSize, false)
		targetTextW = math.Min(maxTextW, math.Max(targetTextW, noteAtomW))
		if fullNoteW := estimateTextWidth(noteDisplay, routedNoteFontSize, false); fullNoteW <= math.Min(maxTextW, compactSingleLineCap) {
			targetTextW = math.Max(targetTextW, fullNoteW)
		}
	}

	labelLines, labelW := wrapExpressionAware(labelDisplay, targetTextW, routedLabelFontSize, true)
	if len(labelLines) == 0 {
		labelLines = []string{formatFlowDisplayText(n.ID)}
		labelW = estimateTextWidth(labelLines[0], routedLabelFontSize, true)
	}
	var noteLines []string
	var noteW float64
	if noteDisplay != "" {
		noteLines, noteW = wrapExpressionAware(noteDisplay, targetTextW, routedNoteFontSize, false)
	}

	contentW := math.Max(labelW, noteW)
	if n.Status != "" {
		contentW = math.Max(contentW, estimateTextWidth(strings.ToUpper(n.Status), routedStatusFontSize, true)+14)
	}
	w := math.Ceil(clampF(chromeW+contentW+2, opts.MinCardWidth, opts.MaxCardWidth)/2) * 2

	bodyH := float64(len(labelLines)) * routedLabelLineH
	if len(noteLines) > 0 {
		bodyH += routedNoteGap + float64(len(noteLines))*routedNoteLineH
	}
	rowH := math.Max(routedIconBox, bodyH)
	h := 2*routedCardPadY + rowH
	if n.Status != "" {
		h += routedStatusLineH + routedStatusGap
	}
	h = math.Ceil(h/2) * 2

	lane := ""
	if opts.NodeLanes != nil {
		lane = strings.TrimSpace(opts.NodeLanes[n.ID])
	}
	return RoutedNode{
		ID:         n.ID,
		Label:      n.Label,
		Note:       n.Note,
		Kind:       n.Kind,
		Status:     n.Status,
		Lane:       lane,
		W:          w,
		H:          h,
		LabelLines: labelLines,
		NoteLines:  noteLines,
		semantic:   classifyNodeSemantic(n),
	}
}

func classifyNodeSemantic(n flowfile.Node) string {
	switch n.Kind {
	case "start":
		return "start"
	case "decision":
		return "decision"
	case "data":
		return "data"
	case "note":
		return "note"
	case "end":
		if hasNegativeCue(n.ID, n.Label, n.Note) || n.Status == "blocked" {
			return "end-negative"
		}
		return "end-positive"
	default:
		if hasNegativeCue(n.ID, n.Label) && n.Status == "blocked" {
			return "end-negative"
		}
		return "task"
	}
}

func classifyEdgeSemantic(e RoutedEdge, src, dst RoutedNode) string {
	if hasNegativeCue(e.Label) || dst.semantic == "end-negative" {
		return "cancel"
	}
	if e.IsBack {
		return "back"
	}
	if dst.semantic == "end-positive" || hasPositiveCue(e.Label) {
		return "positive"
	}
	if e.Dashed {
		return "dashed"
	}
	_ = src
	return "normal"
}

func hasNegativeCue(parts ...string) bool {
	joined := strings.ToLower(strings.Join(parts, " "))
	cues := []string{
		"cancel", "discard", "delete", "abort", "error", "fail", "reject", "drop",
		"作废", "取消", "删除", "丢弃", "失败", "中止", "错误", "驳回",
	}
	for _, c := range cues {
		if strings.Contains(joined, c) {
			return true
		}
	}
	return false
}

func hasPositiveCue(parts ...string) bool {
	joined := strings.ToLower(strings.Join(parts, " "))
	cues := []string{
		"confirm", "commit", "complete", "done", "success", "finish", "accept", "save",
		"完成", "确认", "成功", "提交", "保存", "结束",
	}
	for _, c := range cues {
		if strings.Contains(joined, c) {
			return true
		}
	}
	return false
}

func assignParallelIndices(edges []RoutedEdge) {
	type pair struct{ a, b string }
	groups := map[pair][]int{}
	for i, e := range edges {
		if e.IsSelfLoop {
			continue
		}
		a, b := e.From, e.To
		if a > b {
			a, b = b, a
		}
		p := pair{a, b}
		groups[p] = append(groups[p], i)
	}
	for _, idxs := range groups {
		for k, ei := range idxs {
			edges[ei].ParallelIndex = k
			edges[ei].ParallelCount = len(idxs)
		}
	}
}

func buildLaneOrder(nodes []RoutedNode, opts FlowRouteOptions) ([]string, bool) {
	if len(opts.NodeLanes) == 0 {
		return nil, false
	}
	seen := map[string]bool{}
	var order []string
	for _, name := range opts.LaneOrder {
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			seen[name] = true
			order = append(order, name)
		}
	}
	hasAny := false
	for _, n := range nodes {
		if n.Lane != "" {
			hasAny = true
			if !seen[n.Lane] {
				seen[n.Lane] = true
				order = append(order, n.Lane)
			}
		}
	}
	if !hasAny {
		return nil, false
	}
	for _, n := range nodes {
		if n.Lane == "" && !seen[""] {
			seen[""] = true
			order = append(order, "")
		}
	}
	return order, true
}

func assignRanks(g *RoutedGraph, opts FlowRouteOptions) {
	n := len(g.Nodes)
	if n == 0 {
		return
	}
	succs := make([][]int, n)
	preds := make([][]int, n)
	inDeg := make([]int, n)
	for _, e := range g.Edges {
		if e.IsSelfLoop {
			continue
		}
		u := g.nodeIndex[e.From]
		v := g.nodeIndex[e.To]
		if e.IsBack {
			// Reverse back-edges to obtain an acyclic layering graph.
			u, v = v, u
		}
		succs[u] = append(succs[u], v)
		preds[v] = append(preds[v], u)
		inDeg[v]++
	}

	queue := make([]int, 0, n)
	for i := range n {
		if inDeg[i] == 0 {
			queue = append(queue, i)
		}
	}
	topo := make([]int, 0, n)
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		topo = append(topo, u)
		for _, v := range succs[u] {
			inDeg[v]--
			if inDeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	// Fallback if any cycle escaped reversal.
	if len(topo) < n {
		seen := make([]bool, n)
		for _, u := range topo {
			seen[u] = true
		}
		for i := range n {
			if !seen[i] {
				topo = append(topo, i)
			}
		}
	}

	rank := make([]int, n)
	for _, u := range topo {
		for _, v := range succs[u] {
			if rank[v] < rank[u]+1 {
				rank[v] = rank[u] + 1
			}
		}
	}
	// Pull zero-indegree nodes closer to their first successor to avoid empty spans.
	for i := len(topo) - 1; i >= 0; i-- {
		u := topo[i]
		if len(preds[u]) == 0 && len(succs[u]) > 0 {
			minSucc := math.MaxInt
			for _, v := range succs[u] {
				if rank[v] < minSucc {
					minSucc = rank[v]
				}
			}
			if minSucc > 0 && minSucc-1 > rank[u] {
				rank[u] = minSucc - 1
			}
		}
	}
	// Normalize minimum rank to 0.
	minRank := math.MaxInt
	for _, r := range rank {
		if r < minRank {
			minRank = r
		}
	}
	for i := range g.Nodes {
		g.Nodes[i].Rank = rank[i] - minRank
	}
	_ = opts
}

func orderRanks(g *RoutedGraph, laneOrder []string) {
	laneIdx := map[string]int{}
	for i, name := range laneOrder {
		laneIdx[name] = i
	}
	maxRank := 0
	for _, n := range g.Nodes {
		if n.Rank > maxRank {
			maxRank = n.Rank
		}
	}
	layers := make([][]int, maxRank+1)
	for i, n := range g.Nodes {
		layers[n.Rank] = append(layers[n.Rank], i)
	}
	baseOrder := func(reverseTie bool) [][]int {
		out := make([][]int, len(layers))
		for r, layer := range layers {
			cp := slices.Clone(layer)
			sort.SliceStable(cp, func(i, j int) bool {
				ni, nj := g.Nodes[cp[i]], g.Nodes[cp[j]]
				if len(laneIdx) > 0 && laneIdx[ni.Lane] != laneIdx[nj.Lane] {
					return laneIdx[ni.Lane] < laneIdx[nj.Lane]
				}
				if reverseTie {
					return cp[i] > cp[j]
				}
				return cp[i] < cp[j]
			})
			out[r] = cp
		}
		return out
	}

	n := len(g.Nodes)
	preds := make([][]int, n)
	succs := make([][]int, n)
	type rankEdge struct {
		u, v   int
		ru, rv int
		isBack bool
		isSkip bool
	}
	var allEdges []rankEdge
	for _, e := range g.Edges {
		if e.IsSelfLoop {
			continue
		}
		u := g.nodeIndex[e.From]
		v := g.nodeIndex[e.To]
		ru, rv := g.Nodes[u].Rank, g.Nodes[v].Rank
		if ru == rv {
			continue
		}
		lo, hi := u, v
		rlo, rhi := ru, rv
		if ru > rv {
			lo, hi = v, u
			rlo, rhi = rv, ru
		}
		succs[lo] = append(succs[lo], hi)
		preds[hi] = append(preds[hi], lo)
		allEdges = append(allEdges, rankEdge{
			u:      lo,
			v:      hi,
			ru:     rlo,
			rv:     rhi,
			isBack: e.IsBack,
			isSkip: rhi > rlo+1,
		})
	}

	pos := make([]int, n)
	updatePos := func(ls [][]int) {
		for _, layer := range ls {
			for idx, ni := range layer {
				pos[ni] = idx
			}
		}
	}

	// Score both adjacent-rank crossings and linearly interpolated crossings
	// across multi-rank skip/back edges so nodes align with their long-span targets.
	countCrossings := func(ls [][]int) int {
		updatePos(ls)
		total := 0
		for r := range maxRank {
			type seg struct {
				p1, p2 float64
				weight int
			}
			var segs []seg
			for _, re := range allEdges {
				if re.ru > r || re.rv <= r {
					continue
				}
				span := float64(re.rv - re.ru)
				p1 := float64(pos[re.u]) + (float64(pos[re.v])-float64(pos[re.u]))*(float64(r-re.ru)/span)
				p2 := float64(pos[re.u]) + (float64(pos[re.v])-float64(pos[re.u]))*(float64(r+1-re.ru)/span)
				w := 2
				if re.isSkip {
					w = 1
				}
				if re.isBack {
					w = 1
				}
				segs = append(segs, seg{p1: p1, p2: p2, weight: w})
			}
			for i := range segs {
				for j := i + 1; j < len(segs); j++ {
					a, b := segs[i], segs[j]
					if (a.p1 < b.p1-1e-6 && a.p2 > b.p2+1e-6) ||
						(a.p1 > b.p1+1e-6 && a.p2 < b.p2-1e-6) {
						total += a.weight * b.weight
					}
				}
			}
		}
		return total
	}

	// Also count true adjacent-rank crossings for a crisp tie-breaker.
	countAdjCrossings := func(ls [][]int) int {
		updatePos(ls)
		total := 0
		for r := range maxRank {
			type seg struct{ p1, p2 int }
			var segs []seg
			for _, re := range allEdges {
				if re.ru == r && re.rv == r+1 {
					segs = append(segs, seg{pos[re.u], pos[re.v]})
				}
			}
			for i := range segs {
				for j := i + 1; j < len(segs); j++ {
					if (segs[i].p1 < segs[j].p1 && segs[i].p2 > segs[j].p2) ||
						(segs[i].p1 > segs[j].p1 && segs[i].p2 < segs[j].p2) {
						total++
					}
				}
			}
		}
		return total
	}

	isBetter := func(c, adj, bestC, bestAdj int) bool {
		return c < bestC || (c == bestC && adj < bestAdj)
	}

	bestLayers := baseOrder(false)
	bestCross := countCrossings(bestLayers)
	bestAdj := countAdjCrossings(bestLayers)

	optimize := func(ls [][]int) {
		updatePos(ls)
		for sweep := range 12 {
			if sweep%2 == 0 {
				for r := 1; r <= maxRank; r++ {
					sortLayerByBarycenter(ls[r], preds, pos, laneIdx, g.Nodes)
					updatePos(ls)
				}
			} else {
				for r := maxRank - 1; r >= 0; r-- {
					sortLayerByBarycenter(ls[r], succs, pos, laneIdx, g.Nodes)
					updatePos(ls)
				}
			}
			c := countCrossings(ls)
			adj := countAdjCrossings(ls)
			if isBetter(c, adj, bestCross, bestAdj) {
				bestCross, bestAdj = c, adj
				bestLayers = cloneLayers(ls)
			}
		}
		// Exact adjacent-swap transpose refinement respecting swimlane grouping.
		improved := true
		for pass := 0; pass < 8 && improved; pass++ {
			improved = false
			curC := countCrossings(ls)
			curAdj := countAdjCrossings(ls)
			for r := 0; r <= maxRank; r++ {
				layer := ls[r]
				for i := 0; i+1 < len(layer); i++ {
					a, b := layer[i], layer[i+1]
					if len(laneIdx) > 0 && laneIdx[g.Nodes[a].Lane] != laneIdx[g.Nodes[b].Lane] {
						continue
					}
					layer[i], layer[i+1] = b, a
					nc := countCrossings(ls)
					nadj := countAdjCrossings(ls)
					if isBetter(nc, nadj, curC, curAdj) {
						curC, curAdj = nc, nadj
						improved = true
						if isBetter(nc, nadj, bestCross, bestAdj) {
							bestCross, bestAdj = nc, nadj
							bestLayers = cloneLayers(ls)
						}
					} else {
						layer[i], layer[i+1] = a, b
					}
				}
			}
		}
		updatePos(ls)
	}

	optimize(baseOrder(false))
	if bestCross > 0 {
		optimize(baseOrder(true))
	}

	for r, layer := range bestLayers {
		for ord, ni := range layer {
			g.Nodes[ni].Order = ord
			g.Nodes[ni].Rank = r
		}
	}
}

func cloneLayers(in [][]int) [][]int {
	out := make([][]int, len(in))
	for i, l := range in {
		out[i] = slices.Clone(l)
	}
	return out
}

func sortLayerByBarycenter(layer []int, adj [][]int, pos []int, laneIdx map[string]int, nodes []RoutedNode) {
	bary := make(map[int]float64, len(layer))
	for ord, ni := range layer {
		if len(adj[ni]) == 0 {
			bary[ni] = float64(ord)
			continue
		}
		sum := 0.0
		for _, nb := range adj[ni] {
			sum += float64(pos[nb])
		}
		bary[ni] = sum / float64(len(adj[ni]))
	}
	sort.SliceStable(layer, func(i, j int) bool {
		a, b := layer[i], layer[j]
		if len(laneIdx) > 0 && laneIdx[nodes[a].Lane] != laneIdx[nodes[b].Lane] {
			return laneIdx[nodes[a].Lane] < laneIdx[nodes[b].Lane]
		}
		if math.Abs(bary[a]-bary[b]) > 1e-6 {
			return bary[a] < bary[b]
		}
		return a < b
	})
}

func placeNodes(g *RoutedGraph, opts FlowRouteOptions, laneOrder []string, hasLanes bool) {
	isLR := g.Direction == flowfile.Right
	maxRank := 0
	for _, n := range g.Nodes {
		if n.Rank > maxRank {
			maxRank = n.Rank
		}
	}
	numRanks := maxRank + 1

	ranksPerRow := numRanks
	if opts.MaxRanksPerRow > 0 && opts.MaxRanksPerRow < numRanks {
		ranksPerRow = opts.MaxRanksPerRow
	}
	for i := range g.Nodes {
		g.Nodes[i].Row = g.Nodes[i].Rank / ranksPerRow
	}
	numRows := (numRanks + ranksPerRow - 1) / ranksPerRow

	// Dynamic inter-rank gap sized to hold parallel tracks and widest adjacent label pill.
	rankGapAfter := make([]float64, numRanks)
	for r := range numRanks {
		gap := opts.RankGap
		adjCount := 0
		maxLabelW := 0.0
		for _, e := range g.Edges {
			if e.IsSelfLoop || e.IsBack {
				continue
			}
			u := g.Nodes[g.nodeIndex[e.From]]
			v := g.Nodes[g.nodeIndex[e.To]]
			if u.Row != v.Row {
				continue
			}
			lo, hi := u.Rank, v.Rank
			if lo > hi {
				continue
			}
			if lo <= r && hi > r {
				adjCount++
				if hi == lo+1 && len(e.LabelLines) > 0 {
					maxLabelW = math.Max(maxLabelW, pillSize(e.LabelLines).W)
				}
			}
		}
		if adjCount > 1 {
			gap = math.Max(gap, 42+float64(adjCount)*14)
		}
		if isLR && maxLabelW > 0 {
			gap = math.Max(gap, math.Min(210, maxLabelW+32))
		}
		rankGapAfter[r] = gap
	}

	// Precompute lane cross-axis bands when swimlanes are active.
	laneBandStart := map[string]float64{}
	laneBandSize := map[string]float64{}
	if hasLanes && numRows == 1 {
		cursor := 0.0
		for _, lane := range laneOrder {
			maxCross := 0.0
			for r := range numRanks {
				sum := 0.0
				count := 0
				for _, n := range g.Nodes {
					if n.Rank == r && n.Lane == lane {
						if count > 0 {
							sum += opts.NodeGap
						}
						if isLR {
							sum += n.H
						} else {
							sum += n.W
						}
						count++
					}
				}
				if sum > maxCross {
					maxCross = sum
				}
			}
			if maxCross == 0 {
				continue
			}
			band := maxCross + 2*routedLanePad
			if isLR {
				band += routedLaneHeaderH
			}
			laneBandStart[lane] = cursor
			laneBandSize[lane] = band
			cursor += band + routedLaneGap
		}
	}

	rowCursor := 0.0
	for row := range numRows {
		rStart := row * ranksPerRow
		rEnd := min(numRanks, rStart+ranksPerRow)

		rankMaxThick := make([]float64, rEnd-rStart)
		rankCrossSpan := make([]float64, rEnd-rStart)
		maxCrossSpan := 0.0
		for r := rStart; r < rEnd; r++ {
			li := r - rStart
			var idxs []int
			for i, n := range g.Nodes {
				if n.Rank == r {
					idxs = append(idxs, i)
				}
			}
			sort.Slice(idxs, func(a, b int) bool { return g.Nodes[idxs[a]].Order < g.Nodes[idxs[b]].Order })
			for k, ni := range idxs {
				n := g.Nodes[ni]
				if k > 0 {
					rankCrossSpan[li] += opts.NodeGap
				}
				if isLR {
					rankMaxThick[li] = math.Max(rankMaxThick[li], n.W)
					rankCrossSpan[li] += n.H
				} else {
					rankMaxThick[li] = math.Max(rankMaxThick[li], n.H)
					rankCrossSpan[li] += n.W
				}
			}
			if rankCrossSpan[li] > maxCrossSpan {
				maxCrossSpan = rankCrossSpan[li]
			}
		}

		// Reserve extra space along the rank axis if lanes need a header in TB mode.
		rankPos := make([]float64, rEnd-rStart)
		axisCursor := 0.0
		for r := rStart; r < rEnd; r++ {
			li := r - rStart
			rankPos[li] = axisCursor
			axisCursor += rankMaxThick[li]
			if r+1 < rEnd {
				axisCursor += rankGapAfter[r]
			}
		}

		rowThickness := maxCrossSpan
		if hasLanes && numRows == 1 {
			totalLane := 0.0
			for _, lane := range laneOrder {
				if b, ok := laneBandSize[lane]; ok {
					end := laneBandStart[lane] + b
					if end > totalLane {
						totalLane = end
					}
				}
			}
			rowThickness = totalLane
		}

		for r := rStart; r < rEnd; r++ {
			li := r - rStart
			var idxs []int
			for i, n := range g.Nodes {
				if n.Rank == r {
					idxs = append(idxs, i)
				}
			}
			sort.Slice(idxs, func(a, b int) bool { return g.Nodes[idxs[a]].Order < g.Nodes[idxs[b]].Order })

			if hasLanes && numRows == 1 {
				for _, lane := range laneOrder {
					var laneNodes []int
					sum := 0.0
					for _, ni := range idxs {
						if g.Nodes[ni].Lane == lane {
							if len(laneNodes) > 0 {
								sum += opts.NodeGap
							}
							if isLR {
								sum += g.Nodes[ni].H
							} else {
								sum += g.Nodes[ni].W
							}
							laneNodes = append(laneNodes, ni)
						}
					}
					if len(laneNodes) == 0 {
						continue
					}
					start := laneBandStart[lane]
					band := laneBandSize[lane]
					usable := band - 2*routedLanePad
					offset := start + routedLanePad
					if isLR {
						usable -= routedLaneHeaderH
						offset += routedLaneHeaderH
					}
					cross := offset + math.Max(0, (usable-sum)/2)
					for _, ni := range laneNodes {
						n := &g.Nodes[ni]
						if isLR {
							n.X = rankPos[li] + (rankMaxThick[li]-n.W)/2
							n.Y = cross
							cross += n.H + opts.NodeGap
						} else {
							n.X = cross
							n.Y = rankPos[li] + (rankMaxThick[li]-n.H)/2
							cross += n.W + opts.NodeGap
						}
					}
				}
				continue
			}

			cross := (maxCrossSpan - rankCrossSpan[li]) / 2
			for _, ni := range idxs {
				n := &g.Nodes[ni]
				if isLR {
					n.X = rankPos[li] + (rankMaxThick[li]-n.W)/2
					n.Y = rowCursor + cross
					cross += n.H + opts.NodeGap
				} else {
					n.X = rowCursor + cross
					n.Y = rankPos[li] + (rankMaxThick[li]-n.H)/2
					cross += n.W + opts.NodeGap
				}
			}
		}

		rowGap := math.Max(opts.RankGap, 96)
		if numRows > 1 {
			// Leave extra room between wrapped rows for return edges and labels.
			rowGap += 24
		}
		rowCursor += rowThickness + rowGap
	}

	// Apply explicit manual (X, Y) overrides last.
	for i := range g.Nodes {
		if pos, ok := opts.OverridePos[g.Nodes[i].ID]; ok {
			g.Nodes[i].X = pos.X
			g.Nodes[i].Y = pos.Y
		}
	}
}

type nodeSide uint8

const (
	sideLeft nodeSide = iota
	sideRight
	sideTop
	sideBottom
)

type portKey struct {
	nodeID string
	side   nodeSide
}

type portEntry struct {
	edgeIdx int
	sortKey float64
}

func routeAllEdges(g *RoutedGraph, opts FlowRouteOptions) {
	isLR := g.Direction == flowfile.Right
	if len(g.Edges) == 0 {
		return
	}

	// Track side assignments for every non-self-loop edge.
	srcSide := make([]nodeSide, len(g.Edges))
	dstSide := make([]nodeSide, len(g.Edges))
	backChannel := make([]int, len(g.Edges)) // -1 upper/left, +1 lower/right, 0 forward
	backCountUpper := 0
	backCountLower := 0

	// Compute graph midline to balance back-edges across upper and lower channels.
	midCross := 0.0
	for _, n := range g.Nodes {
		if isLR {
			midCross += n.Y + n.H/2
		} else {
			midCross += n.X + n.W/2
		}
	}
	midCross /= float64(max(1, len(g.Nodes)))

	// Identify back/reverse edges (including edges going backwards due to overrides/wrapping).
	for i := range g.Edges {
		e := &g.Edges[i]
		if e.IsSelfLoop {
			continue
		}
		u := g.Nodes[g.nodeIndex[e.From]]
		v := g.Nodes[g.nodeIndex[e.To]]
		isReverse := e.IsBack
		if !isReverse && u.Row == v.Row {
			if isLR && v.X+v.W/2 < u.X+u.W/2-1 {
				isReverse = true
			} else if !isLR && v.Y+v.H/2 < u.Y+u.H/2-1 {
				isReverse = true
			}
		}
		if isReverse {
			e.IsBack = true
			avgCross := 0.0
			if isLR {
				avgCross = (u.Y + u.H/2 + v.Y + v.H/2) / 2
			} else {
				avgCross = (u.X + u.W/2 + v.X + v.W/2) / 2
			}
			// Keep nested cycle edges balanced cleanly across outer channels.
			side := -1
			if avgCross > midCross+2 || (math.Abs(avgCross-midCross) <= 2 && backCountUpper > backCountLower) {
				side = 1
			}
			backChannel[i] = side
			if side < 0 {
				backCountUpper++
				if isLR {
					srcSide[i], dstSide[i] = sideTop, sideTop
				} else {
					srcSide[i], dstSide[i] = sideLeft, sideLeft
				}
			} else {
				backCountLower++
				if isLR {
					srcSide[i], dstSide[i] = sideBottom, sideBottom
				} else {
					srcSide[i], dstSide[i] = sideRight, sideRight
				}
			}
			continue
		}
		if u.Row != v.Row {
			if isLR {
				srcSide[i], dstSide[i] = sideBottom, sideTop
			} else {
				srcSide[i], dstSide[i] = sideRight, sideLeft
			}
			continue
		}
		if isLR {
			srcSide[i], dstSide[i] = sideRight, sideLeft
		} else {
			srcSide[i], dstSide[i] = sideBottom, sideTop
		}
	}

	// Precompute routing order: self-loops, adjacent forward edges, back edges
	// (shortest span first), skip forward edges (shortest span first), cross-row edges.
	spanOf := func(ei int) float64 {
		e := g.Edges[ei]
		u := g.Nodes[g.nodeIndex[e.From]]
		v := g.Nodes[g.nodeIndex[e.To]]
		if isLR {
			return math.Abs((u.X + u.W/2) - (v.X + v.W/2))
		}
		return math.Abs((u.Y + u.H/2) - (v.Y + v.H/2))
	}
	var adjEdges, backEdges, skipEdges, crossEdges []int
	for i, e := range g.Edges {
		if e.IsSelfLoop {
			continue
		}
		u := g.Nodes[g.nodeIndex[e.From]]
		v := g.Nodes[g.nodeIndex[e.To]]
		switch {
		case backChannel[i] != 0:
			backEdges = append(backEdges, i)
		case u.Row != v.Row:
			crossEdges = append(crossEdges, i)
		case v.Rank == u.Rank+1:
			adjEdges = append(adjEdges, i)
		default:
			skipEdges = append(skipEdges, i)
		}
	}
	sortBySpan := func(list []int) {
		sort.Slice(list, func(i, j int) bool {
			si, sj := spanOf(list[i]), spanOf(list[j])
			if math.Abs(si-sj) > 1e-6 {
				return si < sj
			}
			return list[i] < list[j]
		})
	}
	sortBySpan(backEdges)
	sortBySpan(skipEdges)

	// Group inter-rank forward edges per gutter to assign non-overlapping mid tracks.
	type gutterKey struct{ row, rank int }
	gutterEdges := map[gutterKey][]int{}
	for _, i := range adjEdges {
		e := g.Edges[i]
		u := g.Nodes[g.nodeIndex[e.From]]
		gk := gutterKey{u.Row, u.Rank}
		gutterEdges[gk] = append(gutterEdges[gk], i)
	}

	// Precompute per-rank bounding intervals along the flow axis so bypass stems
	// stay cleanly inside their exit/entry gutters without hugging neighboring nodes.
	type rankSpan struct{ lo, hi float64 }
	rankSpans := map[gutterKey]rankSpan{}
	for _, n := range g.Nodes {
		rk := gutterKey{n.Row, n.Rank}
		lo, hi := n.X, n.X+n.W
		if !isLR {
			lo, hi = n.Y, n.Y+n.H
		}
		if cur, ok := rankSpans[rk]; ok {
			if lo < cur.lo {
				cur.lo = lo
			}
			if hi > cur.hi {
				cur.hi = hi
			}
			rankSpans[rk] = cur
		} else {
			rankSpans[rk] = rankSpan{lo, hi}
		}
	}

	// Helper to route all edges given port sort keys.
	buildPorts := func(srcKeys, dstKeys []float64) ([]FlowPoint, []FlowPoint) {
		ports := map[portKey][]portEntry{}
		for i, e := range g.Edges {
			if e.IsSelfLoop {
				continue
			}
			ports[portKey{e.From, srcSide[i]}] = append(ports[portKey{e.From, srcSide[i]}], portEntry{i, srcKeys[i]})
			ports[portKey{e.To, dstSide[i]}] = append(ports[portKey{e.To, dstSide[i]}], portEntry{i, dstKeys[i]})
		}
		sp := make([]FlowPoint, len(g.Edges))
		dp := make([]FlowPoint, len(g.Edges))
		for key, entries := range ports {
			sort.Slice(entries, func(i, j int) bool {
				if math.Abs(entries[i].sortKey-entries[j].sortKey) > 1e-6 {
					return entries[i].sortKey < entries[j].sortKey
				}
				return entries[i].edgeIdx < entries[j].edgeIdx
			})
			node := g.Nodes[g.nodeIndex[key.nodeID]]
			m := len(entries)
			for k, ent := range entries {
				pt := distributePort(node, key.side, k, m)
				if g.Edges[ent.edgeIdx].From == key.nodeID && srcSide[ent.edgeIdx] == key.side {
					sp[ent.edgeIdx] = pt
				}
				if g.Edges[ent.edgeIdx].To == key.nodeID && dstSide[ent.edgeIdx] == key.side {
					dp[ent.edgeIdx] = pt
				}
			}
		}
		return sp, dp
	}

	routePass := func(srcKeys, dstKeys []float64, skipOrder []int) [][]FlowPoint {
		srcPort, dstPort := buildPorts(srcKeys, dstKeys)
		routed := make([][]FlowPoint, len(g.Edges))
		selfLoopCount := map[string]int{}

		// 1. Self-loops first so subsequent bypasses avoid them naturally.
		for i, e := range g.Edges {
			if !e.IsSelfLoop {
				continue
			}
			u := g.Nodes[g.nodeIndex[e.From]]
			k := selfLoopCount[e.From]
			selfLoopCount[e.From] = k + 1
			routed[i] = routeSelfLoop(u, k, isLR)
		}

		// 2. Adjacent inter-rank forward edges with non-overlapping gutter mid-tracks.
		for _, idxs := range gutterEdges {
			// Order edges inside the gutter so parallel bends nest cleanly without crossing.
			sort.Slice(idxs, func(i, j int) bool {
				a, b := idxs[i], idxs[j]
				if isLR {
					if math.Abs(srcPort[a].Y-srcPort[b].Y) > 1e-6 {
						return srcPort[a].Y < srcPort[b].Y
					}
					return dstPort[a].Y < dstPort[b].Y
				}
				if math.Abs(srcPort[a].X-srcPort[b].X) > 1e-6 {
					return srcPort[a].X < srcPort[b].X
				}
				return dstPort[a].X < dstPort[b].X
			})
			lo, hi := math.Inf(-1), math.Inf(1)
			for _, ei := range idxs {
				if isLR {
					if srcPort[ei].X > lo {
						lo = srcPort[ei].X
					}
					if dstPort[ei].X < hi {
						hi = dstPort[ei].X
					}
				} else {
					if srcPort[ei].Y > lo {
						lo = srcPort[ei].Y
					}
					if dstPort[ei].Y < hi {
						hi = dstPort[ei].Y
					}
				}
			}
			mids := make([]float64, len(idxs))
			if hi <= lo+16 {
				mid := (lo + hi) / 2
				for k := range idxs {
					mids[k] = mid + (float64(k)-float64(len(idxs)-1)/2)*10
				}
			} else {
				pad := math.Min(16, (hi-lo)*0.2)
				usable := (hi - pad) - (lo + pad)
				m := len(idxs)
				for k := range idxs {
					if m == 1 {
						mids[k] = (lo + hi) / 2
					} else {
						mids[k] = lo + pad + (float64(k+1)/float64(m+1))*usable
					}
				}
			}
			// Reverse mid-track assignment for groups going primarily downward/rightward
			// vs upward/leftward to keep Z-elbows from crossing inside the gutter.
			for k, ei := range idxs {
				sp, dp := srcPort[ei], dstPort[ei]
				bestPts := routeAdjacentForward(sp, dp, mids[k], isLR)
				routed[ei] = bestPts
			}
			if len(idxs) > 1 && hi > lo+20 {
				// Quick greedy slot swap minimizing intra-gutter crossings.
				slots := slices.Clone(mids)
				bestOrder := make([]int, len(idxs))
				for k := range idxs {
					bestOrder[k] = k
				}
				evalOrder := func(order []int) int {
					pts := make([][]FlowPoint, len(idxs))
					for k, ei := range idxs {
						pts[k] = routeAdjacentForward(srcPort[ei], dstPort[ei], slots[order[k]], isLR)
					}
					c := 0
					for a := range pts {
						for b := a + 1; b < len(pts); b++ {
							c += countPolyPairCrossings(pts[a], pts[b])
						}
					}
					return c
				}
				bestC := evalOrder(bestOrder)
				for a := 0; a < len(idxs) && bestC > 0; a++ {
					for b := a + 1; b < len(idxs) && bestC > 0; b++ {
						bestOrder[a], bestOrder[b] = bestOrder[b], bestOrder[a]
						if c := evalOrder(bestOrder); c < bestC {
							bestC = c
						} else {
							bestOrder[a], bestOrder[b] = bestOrder[b], bestOrder[a]
						}
					}
				}
				for k, ei := range idxs {
					routed[ei] = routeAdjacentForward(srcPort[ei], dstPort[ei], slots[bestOrder[k]], isLR)
				}
			}
		}

		// 3. Back-edges shortest-span first with interval-packed tracks and crossing-scored stems.
		for _, ei := range backEdges {
			u := g.Nodes[g.nodeIndex[g.Edges[ei].From]]
			v := g.Nodes[g.nodeIndex[g.Edges[ei].To]]
			sp, dp := srcPort[ei], dstPort[ei]
			chSign := backChannel[ei]
			bestPts := selectBestBackRoute(g.Nodes, routed, ei, u, v, sp, dp, chSign, isLR)
			routed[ei] = bestPts
		}

		// 4. Skip-forward edges: evaluate direct corridor, open inner node gaps,
		// upper bypass lanes, and lower bypass lanes.
		routeSkipEdge := func(ei int) {
			u := g.Nodes[g.nodeIndex[g.Edges[ei].From]]
			v := g.Nodes[g.nodeIndex[g.Edges[ei].To]]
			sp, dp := srcPort[ei], dstPort[ei]
			exitLo := rankSpans[gutterKey{u.Row, u.Rank}].hi
			exitHi := exitLo + 64
			if next, ok := rankSpans[gutterKey{u.Row, u.Rank + 1}]; ok && next.lo > exitLo {
				exitHi = next.lo
			}
			enterHi := rankSpans[gutterKey{v.Row, v.Rank}].lo
			enterLo := enterHi - 64
			if prev, ok := rankSpans[gutterKey{v.Row, v.Rank - 1}]; ok && prev.hi < enterHi {
				enterLo = prev.hi
			}
			routed[ei] = selectBestSkipRoute(g.Nodes, routed, ei, u, v, sp, dp, exitLo, exitHi, enterLo, enterHi, isLR)
		}
		for _, ei := range skipOrder {
			routeSkipEdge(ei)
		}

		// 5. Cross-row edges with non-overlapping corridor tracks.
		for idx, ei := range crossEdges {
			u := g.Nodes[g.nodeIndex[g.Edges[ei].From]]
			v := g.Nodes[g.nodeIndex[g.Edges[ei].To]]
			sp, dp := srcPort[ei], dstPort[ei]
			routed[ei] = selectBestCrossRowRoute(g.Nodes, routed, ei, u, v, sp, dp, idx, isLR)
		}

		// 6. Rip-up and reroute pass for skip and back edges so earlier edges can
		// yield stems and corridors once the full graph routing is visible.
		for range 2 {
			moved := false
			for _, ei := range skipOrder {
				prev := routed[ei]
				prevScore := scoreCandidateRoute(routed, ei, prev)
				routeSkipEdge(ei)
				if scoreCandidateRoute(routed, ei, routed[ei]) < prevScore-1e-3 {
					moved = true
				} else {
					routed[ei] = prev
				}
			}
			for _, ei := range backEdges {
				prev := routed[ei]
				prevScore := scoreCandidateRoute(routed, ei, prev)
				u := g.Nodes[g.nodeIndex[g.Edges[ei].From]]
				v := g.Nodes[g.nodeIndex[g.Edges[ei].To]]
				cand := selectBestBackRoute(g.Nodes, routed, ei, u, v, srcPort[ei], dstPort[ei], backChannel[ei], isLR)
				if scoreCandidateRoute(routed, ei, cand) < prevScore-1e-3 {
					routed[ei] = cand
					moved = true
				}
			}
			if !moved {
				break
			}
		}
		return routed
	}

	// Initial port sort keys based on opposite node centers.
	srcKeys := make([]float64, len(g.Edges))
	dstKeys := make([]float64, len(g.Edges))
	for i, e := range g.Edges {
		if e.IsSelfLoop {
			continue
		}
		u := g.Nodes[g.nodeIndex[e.From]]
		v := g.Nodes[g.nodeIndex[e.To]]
		srcKeys[i] = portSortValue(u, v, srcSide[i])
		dstKeys[i] = portSortValue(v, u, dstSide[i])
	}

	scoreRouted := func(paths [][]FlowPoint) (cross, coll int, totalLen float64) {
		for i := range paths {
			if len(paths[i]) < 2 {
				continue
			}
			for s := 0; s+1 < len(paths[i]); s++ {
				totalLen += math.Hypot(paths[i][s+1].X-paths[i][s].X, paths[i][s+1].Y-paths[i][s].Y)
			}
			for j := i + 1; j < len(paths); j++ {
				cross += countPolyPairCrossings(paths[i], paths[j])
				coll += countPolyPairCollinear(paths[i], paths[j])
			}
		}
		return cross, coll, totalLen
	}

	skipDesc := slices.Clone(skipEdges)
	slices.Reverse(skipDesc)

	isBetterPaths := func(c, coll int, ln float64, bc, bcoll int, bln float64) bool {
		return c < bc || (c == bc && coll < bcoll) || (c == bc && coll == bcoll && ln < bln-1)
	}

	bestPaths := routePass(srcKeys, dstKeys, skipEdges)
	bestC, bestColl, bestLen := scoreRouted(bestPaths)
	if len(skipDesc) > 1 {
		alt := routePass(srcKeys, dstKeys, skipDesc)
		c, coll, ln := scoreRouted(alt)
		if isBetterPaths(c, coll, ln, bestC, bestColl, bestLen) {
			bestC, bestColl, bestLen = c, coll, ln
			bestPaths = alt
		}
	}

	// Refine port order up to 3 iterations using each edge's actual exit/entry bend
	// coordinates so fan-out and fan-in edges leave/enter in non-crossing order.
	curPaths := bestPaths
	for range 3 {
		nextSrc := make([]float64, len(g.Edges))
		nextDst := make([]float64, len(g.Edges))
		changed := false
		for i, e := range g.Edges {
			if e.IsSelfLoop || len(curPaths[i]) < 2 {
				nextSrc[i], nextDst[i] = srcKeys[i], dstKeys[i]
				continue
			}
			nextSrc[i] = refinedPortSortKey(curPaths[i], srcSide[i], true, srcKeys[i])
			nextDst[i] = refinedPortSortKey(curPaths[i], dstSide[i], false, dstKeys[i])
			if math.Abs(nextSrc[i]-srcKeys[i]) > 1e-4 || math.Abs(nextDst[i]-dstKeys[i]) > 1e-4 {
				changed = true
			}
		}
		if !changed {
			break
		}
		candPaths := routePass(nextSrc, nextDst, skipEdges)
		c, coll, ln := scoreRouted(candPaths)
		if isBetterPaths(c, coll, ln, bestC, bestColl, bestLen) {
			bestC, bestColl, bestLen = c, coll, ln
			bestPaths = candPaths
		}
		if len(skipDesc) > 1 {
			alt := routePass(nextSrc, nextDst, skipDesc)
			ac, acoll, aln := scoreRouted(alt)
			if isBetterPaths(ac, acoll, aln, bestC, bestColl, bestLen) {
				bestC, bestColl, bestLen = ac, acoll, aln
				bestPaths = alt
				candPaths = alt
			}
		}
		srcKeys, dstKeys = nextSrc, nextDst
		curPaths = candPaths
	}

	for i := range g.Edges {
		g.Edges[i].Points = bestPaths[i]
	}
	_ = opts
}

// refinedPortSortKey sorts ports along a node side by where the routed edge
// actually bends toward its corridor, eliminating exit and entry fan crossings.
func refinedPortSortKey(pts []FlowPoint, side nodeSide, isSrc bool, fallback float64) float64 {
	if len(pts) < 2 {
		return fallback
	}
	if !isSrc {
		// Reverse view so pts[0] is always the port on this node.
		rev := make([]FlowPoint, len(pts))
		for i := range pts {
			rev[i] = pts[len(pts)-1-i]
		}
		pts = rev
	}
	p0 := pts[0]
	// Find first significant bend beyond the departure stub.
	turn := pts[1]
	turnCoord := 0.0
	hasTurn := false
	switch side {
	case sideRight, sideLeft:
		for k := 1; k+1 < len(pts); k++ {
			if math.Abs(pts[k+1].Y-p0.Y) > 1.0 {
				turn = pts[k+1]
				turnCoord = pts[k].X
				hasTurn = true
				break
			}
		}
		if !hasTurn {
			return p0.Y
		}
		// Tie-break edges turning in the same direction by stem position so the
		// edge turning sooner claims the outer port and never crosses the later turn.
		if turn.Y < p0.Y {
			return turn.Y + math.Abs(turnCoord-p0.X)*0.001
		}
		return turn.Y - math.Abs(turnCoord-p0.X)*0.001
	default:
		for k := 1; k+1 < len(pts); k++ {
			if math.Abs(pts[k+1].X-p0.X) > 1.0 {
				turn = pts[k+1]
				turnCoord = pts[k].Y
				hasTurn = true
				break
			}
		}
		if !hasTurn {
			return p0.X
		}
		if turn.X < p0.X {
			return turn.X + math.Abs(turnCoord-p0.Y)*0.001
		}
		return turn.X - math.Abs(turnCoord-p0.Y)*0.001
	}
}

func selectBestBackRoute(nodes []RoutedNode, routed [][]FlowPoint, selfIdx int, u, v RoutedNode, sp, dp FlowPoint, channelSign int, isLR bool) []FlowPoint {
	bestPts := routeBackEdge(nodes, u, v, sp, dp, channelSign, 0, isLR)
	bestScore := math.Inf(1)
	// Evaluate both inner and outer interval-packed tracks so nested arcs stay tight
	// and never collide collinearly with existing tracks.
	for track := range 6 {
		cand := routeBackEdge(nodes, u, v, sp, dp, channelSign, track, isLR)
		if !pathClearsNodes(nodes, u.ID, v.ID, cand) {
			continue
		}
		sc := scoreCandidateRoute(routed, selfIdx, cand) + float64(track)*6
		if sc < bestScore {
			bestScore = sc
			bestPts = cand
		}
	}
	return bestPts
}

func selectBestCrossRowRoute(nodes []RoutedNode, routed [][]FlowPoint, selfIdx int, u, v RoutedNode, sp, dp FlowPoint, idx int, isLR bool) []FlowPoint {
	bestPts := routeCrossRowEdge(nodes, u, v, sp, dp, idx, isLR)
	bestScore := math.Inf(1)
	for shift := -3; shift <= 5; shift++ {
		var cand []FlowPoint
		if isLR {
			chY := (sp.Y+dp.Y)/2 + float64(shift)*18
			cand = simplifyOrtho([]FlowPoint{sp, {sp.X, chY}, {dp.X, chY}, dp})
		} else {
			chX := (sp.X+dp.X)/2 + float64(shift)*18
			cand = simplifyOrtho([]FlowPoint{sp, {chX, sp.Y}, {chX, dp.Y}, dp})
		}
		if !pathClearsNodes(nodes, u.ID, v.ID, cand) {
			continue
		}
		sc := scoreCandidateRoute(routed, selfIdx, cand) + math.Abs(float64(shift))*8
		if sc < bestScore {
			bestScore = sc
			bestPts = cand
		}
	}
	return bestPts
}

func selectBestSkipRoute(nodes []RoutedNode, routed [][]FlowPoint, selfIdx int, u, v RoutedNode, sp, dp FlowPoint, exitLo, exitHi, enterLo, enterHi float64, isLR bool) []FlowPoint {
	var cands [][]FlowPoint
	add := func(pts []FlowPoint) {
		pts = simplifyOrtho(pts)
		if len(pts) < 2 {
			return
		}
		if !pathClearsNodes(nodes, u.ID, v.ID, pts) {
			return
		}
		cands = append(cands, pts)
	}

	// Build clean departure/arrival stem slots spaced inside each gutter.
	stemSlots := func(lo, hi float64, outward bool) []float64 {
		pad := 14.0
		if hi-lo < 2*pad+4 {
			mid := (lo + hi) / 2
			return []float64{mid}
		}
		a, b := lo+pad, hi-pad
		out := []float64{a, (a + b) / 2, b}
		if b-a >= 40 {
			out = []float64{a, a + (b-a)*0.28, (a + b) / 2, a + (b-a)*0.72, b}
		}
		if !outward {
			slices.Reverse(out)
		}
		return out
	}
	exitStems := stemSlots(exitLo, exitHi, true)
	enterStems := stemSlots(enterLo, enterHi, false)

	// 1. Direct Z/straight corridors when free of intermediate nodes.
	if isLR {
		if math.Abs(sp.Y-dp.Y) < 1.0 {
			add([]FlowPoint{sp, dp})
		}
		for _, sx := range exitStems {
			add([]FlowPoint{sp, {sx, sp.Y}, {sx, dp.Y}, dp})
		}
		for _, dx := range enterStems {
			add([]FlowPoint{sp, {dx, sp.Y}, {dx, dp.Y}, dp})
		}
		add([]FlowPoint{sp, {(sp.X + dp.X) / 2, sp.Y}, {(sp.X + dp.X) / 2, dp.Y}, dp})
	} else {
		if math.Abs(sp.X-dp.X) < 1.0 {
			add([]FlowPoint{sp, dp})
		}
		for _, sy := range exitStems {
			add([]FlowPoint{sp, {sp.X, sy}, {dp.X, sy}, dp})
		}
		for _, dy := range enterStems {
			add([]FlowPoint{sp, {sp.X, dy}, {dp.X, dy}, dp})
		}
		add([]FlowPoint{sp, {sp.X, (sp.Y + dp.Y) / 2}, {dp.X, (sp.Y + dp.Y) / 2}, dp})
	}

	// 2. Open inner cross-axis gaps between nodes spanning intermediate ranks.
	for _, lane := range findOpenInnerCorridors(nodes, u.ID, v.ID, exitStems, enterStems, isLR) {
		for _, sx := range exitStems {
			for _, dx := range enterStems {
				if isLR {
					if dx < sx+4 {
						continue
					}
					add([]FlowPoint{sp, {sx, sp.Y}, {sx, lane}, {dx, lane}, {dx, dp.Y}, dp})
				} else {
					if dy := dx; dy < sx+4 {
						continue
					}
					add([]FlowPoint{sp, {sp.X, sx}, {lane, sx}, {lane, dx}, {dp.X, dx}, dp})
				}
			}
		}
	}

	// 3. Upper and lower outer bypass tracks (interval-packed from track 0 upward).
	for _, chSign := range []int{-1, 1} {
		for track := range 6 {
			offset := routedChannelBasePad + float64(track)*routedChannelStep
			for _, sx := range exitStems {
				for _, dx := range enterStems {
					if isLR {
						if dx < sx+4 {
							continue
						}
						chY := computeOuterBound(nodes, sx, dx, chSign, true) + float64(chSign)*offset
						add([]FlowPoint{sp, {sx, sp.Y}, {sx, chY}, {dx, chY}, {dx, dp.Y}, dp})
					} else {
						if dx < sx+4 {
							continue
						}
						chX := computeOuterBound(nodes, sx, dx, chSign, false) + float64(chSign)*offset
						add([]FlowPoint{sp, {sp.X, sx}, {chX, sx}, {chX, dx}, {dp.X, dx}, dp})
					}
				}
			}
		}
	}

	if len(cands) == 0 {
		// Fallback to original bypass formula if overrides packed nodes tightly.
		return routeBypassForward(nodes, u, v, sp, dp, -1, 0, isLR)
	}

	bestPts := cands[0]
	bestScore := math.Inf(1)
	for _, cand := range cands {
		sc := scoreCandidateRoute(routed, selfIdx, cand)
		if sc < bestScore {
			bestScore = sc
			bestPts = cand
		}
	}
	return bestPts
}

func computeOuterBound(nodes []RoutedNode, loFlow, hiFlow float64, chSign int, isLR bool) float64 {
	minF, maxF := math.Min(loFlow, hiFlow)-8, math.Max(loFlow, hiFlow)+8
	bound := 0.0
	initialized := false
	for _, n := range nodes {
		if isLR {
			if n.X+n.W < minF || n.X > maxF {
				continue
			}
			v := n.Y
			if chSign > 0 {
				v = n.Y + n.H
			}
			if !initialized || (chSign < 0 && v < bound) || (chSign > 0 && v > bound) {
				bound = v
				initialized = true
			}
		} else {
			if n.Y+n.H < minF || n.Y > maxF {
				continue
			}
			v := n.X
			if chSign > 0 {
				v = n.X + n.W
			}
			if !initialized || (chSign < 0 && v < bound) || (chSign > 0 && v > bound) {
				bound = v
				initialized = true
			}
		}
	}
	return bound
}

// findOpenInnerCorridors scans free horizontal (LR) or vertical (TB) gaps between
// cards spanning [min(exitStems), max(enterStems)] so skip edges can travel straight
// between rows instead of looping around the entire diagram perimeter.
func findOpenInnerCorridors(nodes []RoutedNode, fromID, toID string, exitStems, enterStems []float64, isLR bool) []float64 {
	if len(exitStems) == 0 || len(enterStems) == 0 {
		return nil
	}
	loF := exitStems[0]
	hiF := enterStems[len(enterStems)-1]
	if hiF < loF {
		loF, hiF = hiF, loF
	}
	type interval struct{ a, b float64 }
	var blocked []interval
	for _, n := range nodes {
		if n.ID == fromID || n.ID == toID {
			continue
		}
		if isLR {
			if n.X+n.W < loF-4 || n.X > hiF+4 {
				continue
			}
			blocked = append(blocked, interval{n.Y - 10, n.Y + n.H + 10})
		} else {
			if n.Y+n.H < loF-4 || n.Y > hiF+4 {
				continue
			}
			blocked = append(blocked, interval{n.X - 10, n.X + n.W + 10})
		}
	}
	if len(blocked) == 0 {
		return nil
	}
	sort.Slice(blocked, func(i, j int) bool { return blocked[i].a < blocked[j].a })
	merged := []interval{blocked[0]}
	for _, iv := range blocked[1:] {
		last := &merged[len(merged)-1]
		if iv.a <= last.b {
			if iv.b > last.b {
				last.b = iv.b
			}
		} else {
			merged = append(merged, iv)
		}
	}
	var lanes []float64
	for i := 0; i+1 < len(merged); i++ {
		gap := merged[i+1].a - merged[i].b
		if gap >= 8 {
			mid := (merged[i].b + merged[i+1].a) / 2
			lanes = append(lanes, mid)
			if gap >= 32 {
				lanes = append(lanes, merged[i].b+gap*0.3, merged[i].b+gap*0.7)
			}
		}
	}
	return lanes
}

func pathClearsNodes(nodes []RoutedNode, fromID, toID string, pts []FlowPoint) bool {
	const margin = 4.0
	for s := 0; s+1 < len(pts); s++ {
		a, b := pts[s], pts[s+1]
		for _, n := range nodes {
			if n.ID == fromID || n.ID == toID {
				// Intermediate legs must not double back through either endpoint card.
				if s > 0 && s < len(pts)-2 && segIntersectsRect(a, b, n.Rect().inflate(-1)) {
					return false
				}
				continue
			}
			if segIntersectsRect(a, b, n.Rect().inflate(margin)) {
				return false
			}
		}
	}
	return true
}

func scoreCandidateRoute(routed [][]FlowPoint, selfIdx int, cand []FlowPoint) float64 {
	crossings := 0
	collinear := 0
	closePar := 0
	for j, other := range routed {
		if j == selfIdx || len(other) < 2 {
			continue
		}
		crossings += countPolyPairCrossings(cand, other)
		collinear += countPolyPairCollinear(cand, other)
		closePar += countPolyPairTooClose(cand, other, 9.0)
	}
	length := 0.0
	for s := 0; s+1 < len(cand); s++ {
		length += math.Hypot(cand[s+1].X-cand[s].X, cand[s+1].Y-cand[s].Y)
	}
	bends := max(0, len(cand)-2)
	return float64(crossings)*1200 + float64(collinear)*8000 + float64(closePar)*350 + float64(bends)*35 + length*0.08
}

func countPolyPairCrossings(p, q []FlowPoint) int {
	c := 0
	for a := 0; a+1 < len(p); a++ {
		p0, p1 := p[a], p[a+1]
		pH := math.Abs(p0.Y-p1.Y) < 0.5 && math.Abs(p1.X-p0.X) > 1
		pV := math.Abs(p0.X-p1.X) < 0.5 && math.Abs(p1.Y-p0.Y) > 1
		if !pH && !pV {
			continue
		}
		for b := 0; b+1 < len(q); b++ {
			q0, q1 := q[b], q[b+1]
			if pH && math.Abs(q0.X-q1.X) < 0.5 && math.Abs(q1.Y-q0.Y) > 1 {
				y := (p0.Y + p1.Y) / 2
				x0, x1 := math.Min(p0.X, p1.X), math.Max(p0.X, p1.X)
				x := (q0.X + q1.X) / 2
				y0, y1 := math.Min(q0.Y, q1.Y), math.Max(q0.Y, q1.Y)
				if x > x0+1 && x < x1-1 && y > y0+1 && y < y1-1 {
					c++
				}
			} else if pV && math.Abs(q0.Y-q1.Y) < 0.5 && math.Abs(q1.X-q0.X) > 1 {
				x := (p0.X + p1.X) / 2
				y0, y1 := math.Min(p0.Y, p1.Y), math.Max(p0.Y, p1.Y)
				y := (q0.Y + q1.Y) / 2
				x0, x1 := math.Min(q0.X, q1.X), math.Max(q0.X, q1.X)
				if x > x0+1 && x < x1-1 && y > y0+1 && y < y1-1 {
					c++
				}
			}
		}
	}
	return c
}

func countPolyPairCollinear(p, q []FlowPoint) int {
	return countPolyPairTooClose(p, q, 4.0)
}

func countPolyPairTooClose(p, q []FlowPoint, minSep float64) int {
	c := 0
	for a := 0; a+1 < len(p); a++ {
		p0, p1 := p[a], p[a+1]
		pH := math.Abs(p0.Y-p1.Y) < 0.5 && math.Abs(p1.X-p0.X) > 4
		pV := math.Abs(p0.X-p1.X) < 0.5 && math.Abs(p1.Y-p0.Y) > 4
		if !pH && !pV {
			continue
		}
		for b := 0; b+1 < len(q); b++ {
			q0, q1 := q[b], q[b+1]
			if pH && math.Abs(q0.Y-q1.Y) < 0.5 && math.Abs(q1.X-q0.X) > 4 {
				if math.Abs(p0.Y-q0.Y) < minSep {
					ov := math.Min(math.Max(p0.X, p1.X), math.Max(q0.X, q1.X)) - math.Max(math.Min(p0.X, p1.X), math.Min(q0.X, q1.X))
					if ov > 2 {
						c++
					}
				}
			} else if pV && math.Abs(q0.X-q1.X) < 0.5 && math.Abs(q1.Y-q0.Y) > 4 {
				if math.Abs(p0.X-q0.X) < minSep {
					ov := math.Min(math.Max(p0.Y, p1.Y), math.Max(q0.Y, q1.Y)) - math.Max(math.Min(p0.Y, p1.Y), math.Min(q0.Y, q1.Y))
					if ov > 2 {
						c++
					}
				}
			}
		}
	}
	return c
}

// computeCrossingsAndJumps records every proper orthogonal crossing across
// distinct edges and computes a non-overlapping semicircular bridge spec so
// horizontal segments cleanly hop over vertical segments in Canvas, SVG, and PDF.
func computeCrossingsAndJumps(edges []RoutedEdge) (int, []FlowJump) {
	type rawJump struct {
		edgeIdx int
		segIdx  int
		x, y    float64
		segLo   float64
		segHi   float64
	}
	var raw []rawJump
	for i := range edges {
		ei := edges[i]
		for a := 0; a+1 < len(ei.Points); a++ {
			p0, p1 := ei.Points[a], ei.Points[a+1]
			if math.Abs(p0.Y-p1.Y) >= 0.5 || math.Abs(p1.X-p0.X) <= 1 {
				continue
			}
			y := (p0.Y + p1.Y) / 2
			x0, x1 := math.Min(p0.X, p1.X), math.Max(p0.X, p1.X)
			for j := range edges {
				if j == i {
					continue
				}
				ej := edges[j]
				for b := 0; b+1 < len(ej.Points); b++ {
					q0, q1 := ej.Points[b], ej.Points[b+1]
					if math.Abs(q0.X-q1.X) >= 0.5 || math.Abs(q1.Y-q0.Y) <= 1 {
						continue
					}
					x := (q0.X + q1.X) / 2
					y0, y1 := math.Min(q0.Y, q1.Y), math.Max(q0.Y, q1.Y)
					if x > x0+1 && x < x1-1 && y > y0+1 && y < y1-1 {
						raw = append(raw, rawJump{
							edgeIdx: i,
							segIdx:  a,
							x:       x,
							y:       y,
							segLo:   x0,
							segHi:   x1,
						})
					}
				}
			}
		}
	}
	if len(raw) == 0 {
		return 0, nil
	}
	sort.Slice(raw, func(i, j int) bool {
		if raw[i].edgeIdx != raw[j].edgeIdx {
			return raw[i].edgeIdx < raw[j].edgeIdx
		}
		if raw[i].segIdx != raw[j].segIdx {
			return raw[i].segIdx < raw[j].segIdx
		}
		return raw[i].x < raw[j].x
	})

	jumps := make([]FlowJump, 0, len(raw))
	for i := 0; i < len(raw); {
		j := i + 1
		for j < len(raw) && raw[j].edgeIdx == raw[i].edgeIdx && raw[j].segIdx == raw[i].segIdx {
			j++
		}
		// Deduplicate coincident vertical segments hitting the same point.
		group := make([]rawJump, 0, j-i)
		for k := i; k < j; k++ {
			if len(group) > 0 && math.Abs(raw[k].x-group[len(group)-1].x) < 0.75 {
				continue
			}
			group = append(group, raw[k])
		}
		for idx, item := range group {
			availL := item.x - item.segLo - 1.0
			availR := item.segHi - item.x - 1.0
			if idx > 0 {
				availL = math.Min(availL, (item.x-group[idx-1].x)/2-0.75)
			}
			if idx+1 < len(group) {
				availR = math.Min(availR, (group[idx+1].x-item.x)/2-0.75)
			}
			r := math.Min(routedJumpRadius, math.Min(availL, availR))
			if r >= 2.0 {
				jumps = append(jumps, FlowJump{
					EdgeIndex: item.edgeIdx,
					SegIndex:  item.segIdx,
					X:         item.x,
					Y:         item.y,
					Radius:    r,
				})
			}
		}
		i = j
	}
	return len(raw), jumps
}

func portSortValue(self, other RoutedNode, side nodeSide) float64 {
	_ = self
	switch side {
	case sideLeft, sideRight:
		return other.Y + other.H/2
	default:
		return other.X + other.W/2
	}
}

func distributePort(n RoutedNode, side nodeSide, idx, total int) FlowPoint {
	frac := 0.5
	if total > 1 {
		lo, hi := 0.22, 0.78
		if total >= 4 {
			lo, hi = 0.14, 0.86
		}
		frac = lo + (hi-lo)*float64(idx)/float64(total-1)
	}
	switch side {
	case sideLeft:
		return FlowPoint{X: n.X, Y: n.Y + n.H*frac}
	case sideRight:
		return FlowPoint{X: n.X + n.W, Y: n.Y + n.H*frac}
	case sideTop:
		return FlowPoint{X: n.X + n.W*frac, Y: n.Y}
	default:
		return FlowPoint{X: n.X + n.W*frac, Y: n.Y + n.H}
	}
}

func routeSelfLoop(u RoutedNode, k int, isLR bool) []FlowPoint {
	gap := routedSelfLoopBaseGap + float64(k)*routedSelfLoopStep
	if isLR {
		sx := u.X + u.W*(0.66-float64(min(k, 2))*0.10)
		sy := u.Y
		topY := u.Y - gap
		outX := u.X + u.W + gap
		ey := u.Y + u.H*(0.30+float64(min(k, 2))*0.14)
		return simplifyOrtho([]FlowPoint{
			{sx, sy},
			{sx, topY},
			{outX, topY},
			{outX, ey},
			{u.X + u.W, ey},
		})
	}
	sx := u.X + u.W
	sy := u.Y + u.H*(0.28+float64(min(k, 2))*0.06)
	outX := u.X + u.W + gap
	ey := u.Y + u.H*(0.72-float64(min(k, 2))*0.06)
	return simplifyOrtho([]FlowPoint{
		{sx, sy},
		{outX, sy},
		{outX, ey},
		{u.X + u.W, ey},
	})
}

func routeAdjacentForward(sp, dp FlowPoint, mid float64, isLR bool) []FlowPoint {
	if isLR {
		if math.Abs(sp.Y-dp.Y) < 1.0 {
			return simplifyOrtho([]FlowPoint{sp, dp})
		}
		return simplifyOrtho([]FlowPoint{
			sp,
			{mid, sp.Y},
			{mid, dp.Y},
			dp,
		})
	}
	if math.Abs(sp.X-dp.X) < 1.0 {
		return simplifyOrtho([]FlowPoint{sp, dp})
	}
	return simplifyOrtho([]FlowPoint{
		sp,
		{sp.X, mid},
		{dp.X, mid},
		dp,
	})
}

func routeBackEdge(nodes []RoutedNode, u, v RoutedNode, sp, dp FlowPoint, channelSign, track int, isLR bool) []FlowPoint {
	offset := routedChannelBasePad + float64(track)*routedChannelStep
	if isLR {
		minX := math.Min(u.X, v.X) - 16
		maxX := math.Max(u.X+u.W, v.X+v.W) + 16
		boundY := sp.Y
		if channelSign < 0 {
			boundY = math.Min(u.Y, v.Y)
		} else {
			boundY = math.Max(u.Y+u.H, v.Y+v.H)
		}
		for _, n := range nodes {
			if n.X+n.W < minX || n.X > maxX {
				continue
			}
			if channelSign < 0 && n.Y < boundY {
				boundY = n.Y
			}
			if channelSign > 0 && n.Y+n.H > boundY {
				boundY = n.Y + n.H
			}
		}
		chY := boundY + float64(channelSign)*offset
		// Detour around any same-rank node blocking the vertical departure or arrival leg.
		exitX := sp.X
		var pts []FlowPoint
		pts = append(pts, sp)
		if verticalLegBlocked(nodes, u.ID, sp.X, sp.Y, chY) {
			stubY := sp.Y + float64(channelSign)*12
			gutterX := u.X + u.W + 14 + float64(track%3)*8
			pts = append(pts, FlowPoint{sp.X, stubY}, FlowPoint{gutterX, stubY})
			exitX = gutterX
		}
		pts = append(pts, FlowPoint{exitX, chY})
		enterX := dp.X
		if verticalLegBlocked(nodes, v.ID, dp.X, chY, dp.Y) {
			stubY := dp.Y + float64(channelSign)*12
			gutterX := v.X - 14 - float64(track%3)*8
			pts = append(pts, FlowPoint{gutterX, chY}, FlowPoint{gutterX, stubY}, FlowPoint{dp.X, stubY})
			enterX = gutterX
		}
		_ = enterX
		if !verticalLegBlocked(nodes, v.ID, dp.X, chY, dp.Y) {
			pts = append(pts, FlowPoint{dp.X, chY})
		}
		pts = append(pts, dp)
		return simplifyOrtho(pts)
	}

	// Top-to-bottom mode: outer channels run left (channelSign < 0) or right (> 0).
	minY := math.Min(u.Y, v.Y) - 16
	maxY := math.Max(u.Y+u.H, v.Y+v.H) + 16
	boundX := sp.X
	if channelSign < 0 {
		boundX = math.Min(u.X, v.X)
	} else {
		boundX = math.Max(u.X+u.W, v.X+v.W)
	}
	for _, n := range nodes {
		if n.Y+n.H < minY || n.Y > maxY {
			continue
		}
		if channelSign < 0 && n.X < boundX {
			boundX = n.X
		}
		if channelSign > 0 && n.X+n.W > boundX {
			boundX = n.X + n.W
		}
	}
	chX := boundX + float64(channelSign)*offset
	exitY := sp.Y
	var pts []FlowPoint
	pts = append(pts, sp)
	if horizontalLegBlocked(nodes, u.ID, sp.Y, sp.X, chX) {
		stubX := sp.X + float64(channelSign)*12
		gutterY := u.Y + u.H + 14 + float64(track%3)*8
		pts = append(pts, FlowPoint{stubX, sp.Y}, FlowPoint{stubX, gutterY})
		exitY = gutterY
	}
	pts = append(pts, FlowPoint{chX, exitY})
	if horizontalLegBlocked(nodes, v.ID, dp.Y, chX, dp.X) {
		stubX := dp.X + float64(channelSign)*12
		gutterY := v.Y - 14 - float64(track%3)*8
		pts = append(pts, FlowPoint{chX, gutterY}, FlowPoint{stubX, gutterY}, FlowPoint{stubX, dp.Y})
	} else {
		pts = append(pts, FlowPoint{chX, dp.Y})
	}
	pts = append(pts, dp)
	return simplifyOrtho(pts)
}

func routeBypassForward(nodes []RoutedNode, u, v RoutedNode, sp, dp FlowPoint, channelSign, track int, isLR bool) []FlowPoint {
	offset := routedChannelBasePad + float64(track)*routedChannelStep
	if isLR {
		sxOut := sp.X + 14 + float64(track%3)*6
		dxIn := dp.X - 14 - float64(track%3)*6
		minX := math.Min(sxOut, dxIn) - 8
		maxX := math.Max(sxOut, dxIn) + 8
		boundY := math.Min(u.Y, v.Y)
		if channelSign > 0 {
			boundY = math.Max(u.Y+u.H, v.Y+v.H)
		}
		for _, n := range nodes {
			if n.X+n.W < minX || n.X > maxX {
				continue
			}
			if channelSign < 0 && n.Y < boundY {
				boundY = n.Y
			}
			if channelSign > 0 && n.Y+n.H > boundY {
				boundY = n.Y + n.H
			}
		}
		chY := boundY + float64(channelSign)*offset
		return simplifyOrtho([]FlowPoint{
			sp,
			{sxOut, sp.Y},
			{sxOut, chY},
			{dxIn, chY},
			{dxIn, dp.Y},
			dp,
		})
	}
	syOut := sp.Y + 14 + float64(track%3)*6
	dyIn := dp.Y - 14 - float64(track%3)*6
	minY := math.Min(syOut, dyIn) - 8
	maxY := math.Max(syOut, dyIn) + 8
	boundX := math.Min(u.X, v.X)
	if channelSign > 0 {
		boundX = math.Max(u.X+u.W, v.X+v.W)
	}
	for _, n := range nodes {
		if n.Y+n.H < minY || n.Y > maxY {
			continue
		}
		if channelSign < 0 && n.X < boundX {
			boundX = n.X
		}
		if channelSign > 0 && n.X+n.W > boundX {
			boundX = n.X + n.W
		}
	}
	chX := boundX + float64(channelSign)*offset
	return simplifyOrtho([]FlowPoint{
		sp,
		{sp.X, syOut},
		{chX, syOut},
		{chX, dyIn},
		{dp.X, dyIn},
		dp,
	})
}

func routeCrossRowEdge(nodes []RoutedNode, u, v RoutedNode, sp, dp FlowPoint, idx int, isLR bool) []FlowPoint {
	_ = nodes
	if isLR {
		chY := (sp.Y + dp.Y) / 2
		chY += float64(idx%4-1) * 18
		return simplifyOrtho([]FlowPoint{
			sp,
			{sp.X, chY},
			{dp.X, chY},
			dp,
		})
	}
	chX := (sp.X + dp.X) / 2
	chX += float64(idx%4-1) * 18
	return simplifyOrtho([]FlowPoint{
		sp,
		{chX, sp.Y},
		{chX, dp.Y},
		dp,
	})
}

func verticalLegBlocked(nodes []RoutedNode, skipID string, x, y0, y1 float64) bool {
	lo, hi := math.Min(y0, y1)+1, math.Max(y0, y1)-1
	if hi <= lo {
		return false
	}
	for _, n := range nodes {
		if n.ID == skipID {
			continue
		}
		if x >= n.X-6 && x <= n.X+n.W+6 && n.Y+n.H >= lo && n.Y <= hi {
			return true
		}
	}
	return false
}

func horizontalLegBlocked(nodes []RoutedNode, skipID string, y, x0, x1 float64) bool {
	lo, hi := math.Min(x0, x1)+1, math.Max(x0, x1)-1
	if hi <= lo {
		return false
	}
	for _, n := range nodes {
		if n.ID == skipID {
			continue
		}
		if y >= n.Y-6 && y <= n.Y+n.H+6 && n.X+n.W >= lo && n.X <= hi {
			return true
		}
	}
	return false
}

func simplifyOrtho(pts []FlowPoint) []FlowPoint {
	if len(pts) <= 2 {
		return pts
	}
	out := make([]FlowPoint, 0, len(pts))
	for _, p := range pts {
		if len(out) > 0 && math.Abs(p.X-out[len(out)-1].X) < 0.5 && math.Abs(p.Y-out[len(out)-1].Y) < 0.5 {
			continue
		}
		out = append(out, p)
		for len(out) >= 3 {
			a, b, c := out[len(out)-3], out[len(out)-2], out[len(out)-1]
			collinearX := math.Abs(a.X-b.X) < 0.5 && math.Abs(b.X-c.X) < 0.5
			collinearY := math.Abs(a.Y-b.Y) < 0.5 && math.Abs(b.Y-c.Y) < 0.5
			if collinearX || collinearY {
				out[len(out)-2] = c
				out = out[:len(out)-1]
			} else {
				break
			}
		}
	}
	return out
}

func pillSize(lines []string) FlowRect {
	maxW := 0.0
	for _, l := range lines {
		if w := estimateTextWidth(l, routedEdgeFontSize, false); w > maxW {
			maxW = w
		}
	}
	return FlowRect{
		W: math.Ceil(maxW + 2*routedPillPadX),
		H: math.Ceil(float64(len(lines))*routedEdgeLineH + 2*routedPillPadY),
	}
}

func placeEdgeLabels(g *RoutedGraph) {
	const (
		nodeMargin  = 6.0
		labelMargin = 5.0
	)
	nodeObstacles := make([]FlowRect, len(g.Nodes))
	for i, n := range g.Nodes {
		nodeObstacles[i] = n.Rect().inflate(nodeMargin)
	}

	// Collect labeled edges and sort constrained ones (self-loops, shorter edges) first.
	var labeled []int
	for i, e := range g.Edges {
		if len(e.LabelLines) > 0 && len(e.Points) >= 2 {
			labeled = append(labeled, i)
		}
	}
	edgeLen := func(ei int) float64 {
		pts := g.Edges[ei].Points
		total := 0.0
		for j := 0; j+1 < len(pts); j++ {
			total += math.Hypot(pts[j+1].X-pts[j].X, pts[j+1].Y-pts[j].Y)
		}
		return total
	}
	sort.Slice(labeled, func(i, j int) bool {
		a, b := labeled[i], labeled[j]
		if g.Edges[a].IsSelfLoop != g.Edges[b].IsSelfLoop {
			return g.Edges[a].IsSelfLoop
		}
		la, lb := edgeLen(a), edgeLen(b)
		if math.Abs(la-lb) > 1e-6 {
			return la < lb
		}
		return a < b
	})

	placed := make([]FlowRect, 0, len(labeled))
	placedOwner := make([]int, 0, len(labeled))

	scoreCandidate := func(ownerIdx int, cand FlowRect, anchor FlowPoint, perpDist float64, skipPlacedIdx int) float64 {
		score := math.Hypot((cand.X+cand.W/2)-anchor.X, (cand.Y+cand.H/2)-anchor.Y)*0.35 + perpDist*1.4
		for _, no := range nodeObstacles {
			if area := cand.overlapArea(no); area > 0 {
				score += 50000 + area*10000
			}
		}
		for k, pr := range placed {
			if k == skipPlacedIdx {
				continue
			}
			if area := cand.overlapArea(pr.inflate(labelMargin)); area > 0 {
				score += 40000 + area*8000
			}
		}
		for j, other := range g.Edges {
			if j == ownerIdx {
				continue
			}
			for s := 0; s+1 < len(other.Points); s++ {
				if segIntersectsRect(other.Points[s], other.Points[s+1], cand.inflate(2)) {
					score += 35000
					break
				}
			}
		}
		for _, jmp := range g.Jumps {
			jr := FlowRect{X: jmp.X - jmp.Radius - 2, Y: jmp.Y - jmp.Radius - 2, W: 2 * (jmp.Radius + 2), H: 2 * (jmp.Radius + 2)}
			if cand.overlapArea(jr) > 0 {
				score += 18000
			}
		}
		return score
	}

	// Primary placement pass along each edge's own segments + perpendicular offsets.
	for _, ei := range labeled {
		e := &g.Edges[ei]
		sz := pillSize(e.LabelLines)
		pw, ph := sz.W, sz.H
		bestRect := FlowRect{}
		bestScore := math.Inf(1)

		type segInfo struct {
			p0, p1 FlowPoint
			length float64
			horiz  bool
		}
		segs := make([]segInfo, 0, len(e.Points)-1)
		maxSegIdx := 0
		for j := 0; j+1 < len(e.Points); j++ {
			p0, p1 := e.Points[j], e.Points[j+1]
			ln := math.Hypot(p1.X-p0.X, p1.Y-p0.Y)
			if ln < 1 {
				continue
			}
			segs = append(segs, segInfo{p0: p0, p1: p1, length: ln, horiz: math.Abs(p1.Y-p0.Y) < math.Abs(p1.X-p0.X)})
			if ln > segs[maxSegIdx].length {
				maxSegIdx = len(segs) - 1
			}
		}
		if len(segs) == 0 {
			continue
		}
		anchor := FlowPoint{
			X: (segs[maxSegIdx].p0.X + segs[maxSegIdx].p1.X) / 2,
			Y: (segs[maxSegIdx].p0.Y + segs[maxSegIdx].p1.Y) / 2,
		}

		// Try self-loop outer offset first so loop pills never sit on the host node.
		if e.IsSelfLoop {
			out := segs[maxSegIdx]
			if !out.horiz {
				cx := math.Max(out.p0.X, out.p1.X) + pw/2 + 8
				cy := (out.p0.Y + out.p1.Y) / 2
				anchor = FlowPoint{X: cx, Y: cy}
			} else {
				cx := (out.p0.X + out.p1.X) / 2
				cy := math.Min(out.p0.Y, out.p1.Y) - ph/2 - 6
				anchor = FlowPoint{X: cx, Y: cy}
			}
		}

		fracs := []float64{0.5, 0.35, 0.65, 0.25, 0.75, 0.42, 0.58, 0.16, 0.84, 0.10, 0.90}
		for _, sg := range segs {
			var perps []float64
			if sg.horiz {
				perps = []float64{0, -ph/2 - 10, ph/2 + 10, -ph - 16, ph + 16, -ph - 30, ph + 30, -ph*2 - 20, ph*2 + 20}
			} else {
				perps = []float64{0, pw/2 + 10, -pw/2 - 10, pw + 16, -pw - 16, pw*1.5 + 18, -pw*1.5 - 18}
			}
			for _, t := range fracs {
				bx := sg.p0.X + (sg.p1.X-sg.p0.X)*t
				by := sg.p0.Y + (sg.p1.Y-sg.p0.Y)*t
				for _, perp := range perps {
					cx, cy := bx, by
					if sg.horiz {
						cy += perp
					} else {
						cx += perp
					}
					cand := FlowRect{X: cx - pw/2, Y: cy - ph/2, W: pw, H: ph}
					sc := scoreCandidate(ei, cand, anchor, math.Abs(perp), -1)
					if sc < bestScore {
						bestScore = sc
						bestRect = cand
					}
				}
			}
		}
		e.LabelRect = bestRect
		placed = append(placed, bestRect)
		placedOwner = append(placedOwner, ei)
	}

	// Relaxation pass: spiral-search any pill that still collides with a node,
	// another pill, or a foreign edge segment.
	for range 6 {
		moved := false
		for k, ei := range placedOwner {
			r := placed[k]
			hasConflict := false
			for _, no := range nodeObstacles {
				if r.overlapArea(no) > 0 {
					hasConflict = true
					break
				}
			}
			if !hasConflict {
				for j, pr := range placed {
					if j != k && r.overlapArea(pr.inflate(labelMargin)) > 0 {
						hasConflict = true
						break
					}
				}
			}
			if !hasConflict {
				for j, other := range g.Edges {
					if j == ei {
						continue
					}
					for s := 0; s+1 < len(other.Points); s++ {
						if segIntersectsRect(other.Points[s], other.Points[s+1], r.inflate(1)) {
							hasConflict = true
							break
						}
					}
					if hasConflict {
						break
					}
				}
			}
			if !hasConflict {
				continue
			}
			cx0, cy0 := r.X+r.W/2, r.Y+r.H/2
			bestRect := r
			bestScore := scoreCandidate(ei, r, FlowPoint{cx0, cy0}, 0, k)
			for _, rad := range []float64{16, 28, 42, 58, 76, 96, 120, 148, 180} {
				for step := range 24 {
					ang := float64(step) * (2 * math.Pi / 24)
					cx := cx0 + rad*math.Cos(ang)
					cy := cy0 + rad*math.Sin(ang)
					cand := FlowRect{X: cx - r.W/2, Y: cy - r.H/2, W: r.W, H: r.H}
					sc := scoreCandidate(ei, cand, FlowPoint{cx0, cy0}, rad, k)
					if sc < bestScore {
						bestScore = sc
						bestRect = cand
					}
				}
				if bestScore < 18000 {
					break
				}
			}
			if bestRect != r {
				placed[k] = bestRect
				g.Edges[ei].LabelRect = bestRect
				moved = true
			}
		}
		if !moved {
			break
		}
	}
}

func finalizeLanesAndBounds(g *RoutedGraph, opts FlowRouteOptions, laneOrder []string, hasLanes bool) {
	// Build swimlane bounding rects around their member nodes.
	g.Lanes = nil
	if hasLanes {
		for _, lane := range laneOrder {
			var ids []string
			minX, minY := math.Inf(1), math.Inf(1)
			maxX, maxY := math.Inf(-1), math.Inf(-1)
			for _, n := range g.Nodes {
				if n.Lane != lane {
					continue
				}
				ids = append(ids, n.ID)
				minX = math.Min(minX, n.X)
				minY = math.Min(minY, n.Y)
				maxX = math.Max(maxX, n.X+n.W)
				maxY = math.Max(maxY, n.Y+n.H)
			}
			if len(ids) == 0 {
				continue
			}
			name := lane
			if name == "" {
				name = "Other"
			}
			g.Lanes = append(g.Lanes, RoutedLane{
				Name:    name,
				X:       minX - routedLanePad,
				Y:       minY - routedLanePad - routedLaneHeaderH,
				W:       (maxX - minX) + 2*routedLanePad,
				H:       (maxY - minY) + 2*routedLanePad + routedLaneHeaderH,
				NodeIDs: ids,
			})
		}
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	expand := func(x, y float64) {
		if x < minX {
			minX = x
		}
		if y < minY {
			minY = y
		}
		if x > maxX {
			maxX = x
		}
		if y > maxY {
			maxY = y
		}
	}
	for _, n := range g.Nodes {
		expand(n.X, n.Y)
		expand(n.X+n.W, n.Y+n.H)
	}
	for _, l := range g.Lanes {
		expand(l.X, l.Y)
		expand(l.X+l.W, l.Y+l.H)
	}
	for _, e := range g.Edges {
		for _, pt := range e.Points {
			expand(pt.X-routedArrowHalfW, pt.Y-routedArrowHalfW)
			expand(pt.X+routedArrowHalfW, pt.Y+routedArrowHalfW)
		}
		if !e.LabelRect.empty() {
			expand(e.LabelRect.X, e.LabelRect.Y)
			expand(e.LabelRect.X+e.LabelRect.W, e.LabelRect.Y+e.LabelRect.H)
		}
	}
	for _, jmp := range g.Jumps {
		expand(jmp.X-jmp.Radius-2, jmp.Y-jmp.Radius-2)
		expand(jmp.X+jmp.Radius+2, jmp.Y+jmp.Radius+2)
	}
	if math.IsInf(minX, 1) {
		g.Width = 2 * opts.Padding
		g.Height = 2 * opts.Padding
		return
	}

	dx := opts.Padding - minX
	dy := opts.Padding - minY
	for i := range g.Nodes {
		g.Nodes[i].X += dx
		g.Nodes[i].Y += dy
	}
	for i := range g.Lanes {
		g.Lanes[i].X += dx
		g.Lanes[i].Y += dy
	}
	for i := range g.Edges {
		for j := range g.Edges[i].Points {
			g.Edges[i].Points[j].X += dx
			g.Edges[i].Points[j].Y += dy
		}
		if !g.Edges[i].LabelRect.empty() {
			g.Edges[i].LabelRect.X += dx
			g.Edges[i].LabelRect.Y += dy
		}
	}
	g.Width = math.Ceil((maxX - minX) + 2*opts.Padding)
	g.Height = math.Ceil((maxY - minY) + 2*opts.Padding)
}

// --- Expression-aware balanced wrapping & typographic formatting ---

var flowDisplayReplacer = strings.NewReplacer(
	"->", "→",
	"<-", "←",
	">=", "≥",
	"<=", "≤",
	"!=", "≠",
)

// formatFlowDisplayText replaces ASCII arrows and comparison operators with crisp
// typographic glyphs for display while leaving raw node/edge IDs and labels untouched.
func formatFlowDisplayText(s string) string {
	if s == "" {
		return ""
	}
	return flowDisplayReplacer.Replace(s)
}

func wrapExpressionAware(text string, maxW, fontSize float64, bold bool) ([]string, float64) {
	if text == "" {
		return nil, 0
	}
	if maxW <= 0 {
		maxW = 160
	}
	var allLines []string
	widest := 0.0
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if w := estimateTextWidth(para, fontSize, bold); w <= maxW {
			allLines = append(allLines, para)
			widest = math.Max(widest, w)
			continue
		}
		atoms := splitExpressionAtoms(para)
		// If any single non-CJK atom exceeds maxW, break parenthesized groups at commas/spaces
		// so balanced wrapping can still avoid giant overflow or tiny orphan tokens.
		expanded := make([]string, 0, len(atoms))
		for _, a := range atoms {
			if estimateTextWidth(a, fontSize, bold) > maxW && !containsCJK(a) && strings.Contains(a, " ") {
				expanded = append(expanded, strings.Fields(a)...)
			} else {
				expanded = append(expanded, a)
			}
		}
		atoms = expanded

		// Fast path: balanced DP over atoms avoids orphan trailing tokens and favors
		// semantic breaks after ";"/"," or before "→"/"←".
		if lines, ok := wrapAtomsBalanced(atoms, maxW, fontSize, bold); ok {
			for _, line := range lines {
				lw := estimateTextWidth(line, fontSize, bold)
				allLines = append(allLines, line)
				widest = math.Max(widest, lw)
			}
			continue
		}

		// CJK / oversized token fallback.
		cur := ""
		curW := 0.0
		flush := func() {
			if cur != "" {
				allLines = append(allLines, cur)
				widest = math.Max(widest, curW)
				cur = ""
				curW = 0
			}
		}
		for _, atom := range atoms {
			aw := estimateTextWidth(atom, fontSize, bold)
			if cur == "" {
				if aw <= maxW || !containsCJK(atom) {
					cur, curW = atom, aw
					continue
				}
				parts := wrapCJKRun(atom, maxW, fontSize, bold)
				for _, part := range parts {
					pw := estimateTextWidth(part, fontSize, bold)
					allLines = append(allLines, part)
					widest = math.Max(widest, pw)
				}
				continue
			}
			sep := " "
			if needsNoSpaceJoin(cur, atom) {
				sep = ""
			}
			cand := cur + sep + atom
			cw := estimateTextWidth(cand, fontSize, bold)
			if cw <= maxW {
				cur, curW = cand, cw
				continue
			}
			flush()
			if aw <= maxW || !containsCJK(atom) {
				cur, curW = atom, aw
			} else {
				parts := wrapCJKRun(atom, maxW, fontSize, bold)
				for _, part := range parts[:len(parts)-1] {
					pw := estimateTextWidth(part, fontSize, bold)
					allLines = append(allLines, part)
					widest = math.Max(widest, pw)
				}
				last := parts[len(parts)-1]
				cur, curW = last, estimateTextWidth(last, fontSize, bold)
			}
		}
		flush()
	}
	return allLines, widest
}

func joinAtoms(atoms []string) string {
	if len(atoms) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(atoms[0])
	for i := 1; i < len(atoms); i++ {
		if !needsNoSpaceJoin(atoms[i-1], atoms[i]) {
			b.WriteByte(' ')
		}
		b.WriteString(atoms[i])
	}
	return b.String()
}

func isBareTrailingOp(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	last := fields[len(fields)-1]
	switch last {
	case "→", "←", "->", "<-", "=", "==", "!=", "≠", "<", "<=", "≤", ">", ">=", "≥", "+", "-", "*", "/", ":", "..>":
		return true
	}
	return false
}

func wrapBreakBias(prevLine, nextAtom string) float64 {
	cost := 0.0
	trimmed := strings.TrimSpace(prevLine)
	if trimmed != "" {
		lastR, _ := utf8.DecodeLastRuneInString(trimmed)
		switch lastR {
		case ';', '；', '·', '|':
			cost -= 1800
		case ',', '，':
			cost -= 800
		}
	}
	if strings.HasPrefix(nextAtom, "→") || strings.HasPrefix(nextAtom, "←") || strings.HasPrefix(nextAtom, "->") || strings.HasPrefix(nextAtom, "<-") {
		cost -= 700
	}
	if isBareTrailingOp(trimmed) {
		cost += 60000
	}
	// Discourage splitting inside unclosed parentheses.
	if strings.Count(trimmed, "(") > strings.Count(trimmed, ")") {
		cost += 20000
	}
	return cost
}

func wrapAtomsBalanced(atoms []string, maxW, fontSize float64, bold bool) ([]string, bool) {
	m := len(atoms)
	if m == 0 {
		return nil, true
	}
	for _, a := range atoms {
		if estimateTextWidth(a, fontSize, bold) > maxW {
			return nil, false
		}
	}
	// Precompute line texts and widths for slices atoms[i:j].
	lineText := make([][]string, m)
	lineW := make([][]float64, m)
	totalW := 0.0
	for i := range m {
		lineText[i] = make([]string, m+1)
		lineW[i] = make([]float64, m+1)
		for j := i + 1; j <= m; j++ {
			txt := joinAtoms(atoms[i:j])
			lineText[i][j] = txt
			lineW[i][j] = estimateTextWidth(txt, fontSize, bold)
		}
	}
	totalW = lineW[0][m]

	// Determine minimum feasible line count first (greedy upper/exact check).
	minLines := 1
	cur := 0
	for cur < m {
		next := cur + 1
		for next < m && lineW[cur][next+1] <= maxW {
			next++
		}
		if cur > 0 {
			minLines++
		}
		cur = next
	}
	if minLines == 1 {
		return []string{lineText[0][m]}, true
	}

	targetW := totalW / float64(minLines)
	// DP state: dp[lines][endAtom] = min cost.
	const inf = 1e18
	dp := make([][]float64, minLines+1)
	prev := make([][]int, minLines+1)
	for l := 0; l <= minLines; l++ {
		dp[l] = make([]float64, m+1)
		prev[l] = make([]int, m+1)
		for j := 0; j <= m; j++ {
			dp[l][j] = inf
			prev[l][j] = -1
		}
	}
	dp[0][0] = 0
	for l := 1; l <= minLines; l++ {
		for j := l; j <= m; j++ {
			for i := l - 1; i < j; i++ {
				if dp[l-1][i] >= inf {
					continue
				}
				w := lineW[i][j]
				if w > maxW {
					continue
				}
				txt := lineText[i][j]
				diff := w - targetW
				step := diff * diff
				if l < minLines {
					step += wrapBreakBias(txt, atoms[j])
				}
				// Strongly avoid tiny orphan lines (<=4 runes) when total text is substantial.
				if utf8.RuneCountInString(strings.TrimSpace(txt)) <= 4 && utf8.RuneCountInString(lineText[0][m]) >= 14 {
					step += 80000
				}
				cand := dp[l-1][i] + step
				if cand < dp[l][j] {
					dp[l][j] = cand
					prev[l][j] = i
				}
			}
		}
	}
	if dp[minLines][m] >= inf {
		return nil, false
	}
	out := make([]string, minLines)
	end := m
	for l := minLines; l >= 1; l-- {
		start := prev[l][end]
		out[l-1] = lineText[start][end]
		end = start
	}
	return out, true
}

func widestExpressionAtom(text string, fontSize float64, bold bool) float64 {
	maxW := 0.0
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		for _, atom := range splitExpressionAtoms(strings.TrimSpace(para)) {
			if w := estimateTextWidth(atom, fontSize, bold); w > maxW {
				maxW = w
			}
		}
	}
	return maxW
}

// splitExpressionAtoms keeps assignment/comparison triples like
// "doubleTouchMs = 400ms", parenthesized calls like "min(0.35*W, 140)",
// and chain arrow segments like "→ TTS" together as indivisible units.
func splitExpressionAtoms(s string) []string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return nil
	}
	// First merge balanced parenthesized groups such as min(0.35*W, 140).
	grouped := make([]string, 0, len(fields))
	depth := 0
	var cur strings.Builder
	for _, f := range fields {
		if depth == 0 {
			cur.Reset()
			cur.WriteString(f)
			depth += strings.Count(f, "(") - strings.Count(f, ")")
			if depth <= 0 {
				depth = 0
				grouped = append(grouped, cur.String())
			}
			continue
		}
		cur.WriteByte(' ')
		cur.WriteString(f)
		depth += strings.Count(f, "(") - strings.Count(f, ")")
		if depth <= 0 {
			depth = 0
			grouped = append(grouped, cur.String())
		}
	}
	if depth > 0 {
		grouped = append(grouped, cur.String())
	}

	isOp := func(tok string) bool {
		switch tok {
		case "=", "==", "!=", "≠", "<", "<=", "≤", ">", ">=", "≥", "->", "→", "<-", "←", "..>", "+", "-", "*", "/", ":":
			return true
		}
		return false
	}
	isChainArrow := func(tok string) bool {
		return tok == "→" || tok == "←" || tok == "->" || tok == "<-"
	}
	out := make([]string, 0, len(grouped))
	for i := 0; i < len(grouped); i++ {
		if i+2 < len(grouped) && isOp(grouped[i+1]) {
			out = append(out, grouped[i]+" "+grouped[i+1]+" "+grouped[i+2])
			i += 2
			continue
		}
		// Keep a dangling chain arrow attached to its following operand so lines
		// never end with a lone "→" or "←".
		if i+1 < len(grouped) && isChainArrow(grouped[i]) {
			out = append(out, grouped[i]+" "+grouped[i+1])
			i++
			continue
		}
		out = append(out, grouped[i])
	}
	return out
}

func wrapCJKRun(s string, maxW, fontSize float64, bold bool) []string {
	var lines []string
	var cur strings.Builder
	curW := 0.0
	for _, r := range s {
		rw := estimateRuneWidth(r, fontSize, bold)
		if cur.Len() > 0 && curW+rw > maxW {
			lines = append(lines, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteRune(r)
		curW += rw
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	return lines
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return true
		}
	}
	return false
}

func needsNoSpaceJoin(a, b string) bool {
	ra, _ := utf8.DecodeLastRuneInString(a)
	rb, _ := utf8.DecodeRuneInString(b)
	return unicode.In(ra, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) &&
		unicode.In(rb, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func estimateTextWidth(s string, fontSize float64, bold bool) float64 {
	total := 0.0
	for _, r := range s {
		total += estimateRuneWidth(r, fontSize, bold)
	}
	return total
}

func estimateRuneWidth(r rune, fontSize float64, bold bool) float64 {
	factor := 0.56
	switch {
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
		factor = 1.0
	case r == 'W' || r == 'M' || r == 'm' || r == 'w' || r == '%' || r == '@':
		factor = 0.78
	case r == ' ' || r == 'i' || r == 'l' || r == 'I' || r == '.' || r == ',' || r == ':' || r == ';' || r == '!' || r == '|':
		factor = 0.32
	case r == 't' || r == 'f' || r == 'r' || r == 'j' || r == '(' || r == ')' || r == '[' || r == ']' || r == '-':
		factor = 0.38
	case r >= 'A' && r <= 'Z':
		factor = 0.68
	case (r >= '0' && r <= '9') || r == '=' || r == '<' || r == '>' || r == '+':
		factor = 0.58
	case r == '≥' || r == '≤' || r == '≠':
		factor = 0.60
	case r == '→' || r == '←' || r == '↑' || r == '↓':
		factor = 0.85
	case r > 127:
		factor = 0.85
	}
	if bold {
		factor *= 1.05
	}
	return fontSize * factor
}

// --- Geometry helpers ---

func pointToSegDist(px, py float64, a, b FlowPoint) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	lenSq := dx*dx + dy*dy
	if lenSq < 1e-9 {
		return math.Hypot(px-a.X, py-a.Y)
	}
	t := clampF(((px-a.X)*dx+(py-a.Y)*dy)/lenSq, 0, 1)
	return math.Hypot(px-(a.X+t*dx), py-(a.Y+t*dy))
}

func segIntersectsRect(a, b FlowPoint, r FlowRect) bool {
	if r.contains(a.X, a.Y) || r.contains(b.X, b.Y) {
		return true
	}
	// Axis-aligned fast path for orthogonal segments.
	if math.Abs(a.Y-b.Y) < 0.5 {
		y := (a.Y + b.Y) / 2
		lo, hi := math.Min(a.X, b.X), math.Max(a.X, b.X)
		return y >= r.Y && y <= r.Y+r.H && hi >= r.X && lo <= r.X+r.W
	}
	if math.Abs(a.X-b.X) < 0.5 {
		x := (a.X + b.X) / 2
		lo, hi := math.Min(a.Y, b.Y), math.Max(a.Y, b.Y)
		return x >= r.X && x <= r.X+r.W && hi >= r.Y && lo <= r.Y+r.H
	}
	// General Liang-Barsky clip fallback.
	minX, maxX := r.X, r.X+r.W
	minY, maxY := r.Y, r.Y+r.H
	dx, dy := b.X-a.X, b.Y-a.Y
	t0, t1 := 0.0, 1.0
	checks := [4][2]float64{{-dx, a.X - minX}, {dx, maxX - a.X}, {-dy, a.Y - minY}, {dy, maxY - a.Y}}
	for _, c := range checks {
		p, q := c[0], c[1]
		if math.Abs(p) < 1e-9 {
			if q < 0 {
				return false
			}
			continue
		}
		t := q / p
		if p < 0 {
			if t > t1 {
				return false
			}
			if t > t0 {
				t0 = t
			}
		} else {
			if t < t0 {
				return false
			}
			if t < t1 {
				t1 = t
			}
		}
	}
	return t0 <= t1
}

// --- Semantic palette & guaranteed WCAG contrast ---

type routedNodeStyle struct {
	accent      core.Color
	bg          core.Color
	border      core.Color
	borderWidth float32
	dashed      bool
	icon        func() *core.SVG
}

func routedNodePalette(n RoutedNode, dark bool, p ui.Palette) routedNodeStyle {
	surface := opaqueColor(p.Surface)
	if surface == 0 {
		if dark {
			surface = core.RGB(0x1d1c25)
		} else {
			surface = core.RGB(0xffffff)
		}
	}
	text := opaqueColor(p.Text)
	if text == 0 {
		if dark {
			text = core.RGB(0xf4f3f8)
		} else {
			text = core.RGB(0x111114)
		}
	}
	bgBase := opaqueColor(p.Background)
	if bgBase == 0 {
		if dark {
			bgBase = core.RGB(0x0f0f14)
		} else {
			bgBase = core.RGB(0xf2f2f7)
		}
	}
	accent := opaqueColor(p.Accent)
	if accent == 0 {
		if dark {
			accent = core.RGB(0xc8ff2e)
		} else {
			accent = core.RGB(0x2563eb)
		}
	}

	st := routedNodeStyle{
		accent:      accent,
		bg:          surface,
		border:      ui.Mix(surface, text, 0.20),
		borderWidth: 1,
		icon:        flowKindIcon(n.Kind),
	}
	if dark {
		st.border = ui.Mix(surface, text, 0.26)
	}
	tinted := false
	switch n.semantic {
	case "start":
		tinted = true
		if dark {
			st.accent = core.RGB(0x2dd4bf) // teal
		} else {
			st.accent = core.RGB(0x0d9488)
		}
	case "end-positive":
		// Positive completion / done end nodes use emerald-lime, never clashing rose.
		tinted = true
		st.icon = lucide.CircleCheck
		if dark {
			st.accent = core.RGB(0x4ade80) // emerald/lime
		} else {
			st.accent = core.RGB(0x16a34a)
		}
	case "end-negative":
		// Distinct semantic rose/crimson strictly for cancel, discard, abort, or error terminals.
		tinted = true
		st.icon = lucide.CircleSlash
		if dark {
			st.accent = core.RGB(0xfb7185)
		} else {
			st.accent = core.RGB(0xe11d48)
		}
	case "decision":
		tinted = true
		if dark {
			st.accent = core.RGB(0xfbbf24)
		} else {
			st.accent = core.RGB(0xd97706)
		}
	case "data":
		tinted = true
		if dark {
			st.accent = core.RGB(0x38bdf8)
		} else {
			st.accent = core.RGB(0x0284c7)
		}
	case "note":
		st.dashed = true
		st.accent = opaqueColor(p.Muted)
		if st.accent == 0 {
			st.accent = ui.Mix(surface, text, 0.55)
		}
		if dark {
			st.bg = ui.Mix(surface, bgBase, 0.35)
			st.border = ui.Mix(surface, text, 0.34)
		} else {
			st.bg = ui.Mix(surface, bgBase, 0.5)
			st.border = ui.Mix(surface, text, 0.30)
		}
	}
	if tinted {
		if dark {
			st.bg = ui.Mix(surface, st.accent, 0.14)
			st.border = ui.Mix(surface, st.accent, 0.50)
		} else {
			st.bg = ui.Mix(surface, st.accent, 0.08)
			st.border = ui.Mix(surface, st.accent, 0.42)
		}
	}
	switch n.Status {
	case "doing":
		st.border = accent
		st.borderWidth = 1.6
	case "blocked":
		danger := opaqueColor(p.Danger)
		if danger == 0 {
			danger = core.RGB(0xdc2626)
		}
		st.border = danger
		st.borderWidth = 1.6
	case "done":
		if n.semantic == "task" {
			st.accent = core.RGB(0x16a34a)
			if dark {
				st.accent = core.RGB(0x4ade80)
			}
			st.border = ui.Mix(surface, st.accent, 0.48)
		}
	}
	return st
}

type routedEdgeStyle struct {
	stroke     core.Color
	pillBg     core.Color
	pillBorder core.Color
	pillText   core.Color
}

func routedEdgePalette(semantic string, dark bool, p ui.Palette) routedEdgeStyle {
	surface := opaqueColor(p.Surface)
	bg := opaqueColor(p.Background)
	text := opaqueColor(p.Text)
	if surface == 0 {
		if dark {
			surface = core.RGB(0x1d1c25)
		} else {
			surface = core.RGB(0xffffff)
		}
	}
	if bg == 0 {
		if dark {
			bg = core.RGB(0x0f0f14)
		} else {
			bg = core.RGB(0xf2f2f7)
		}
	}
	if text == 0 {
		if dark {
			text = core.RGB(0xf4f3f8)
		} else {
			text = core.RGB(0x111114)
		}
	}

	var st routedEdgeStyle
	switch semantic {
	case "cancel":
		if dark {
			st = routedEdgeStyle{
				stroke:     core.RGB(0xf87171),
				pillBg:     core.RGB(0x2d161b),
				pillBorder: core.RGB(0x991b1b),
				pillText:   core.RGB(0xfca5a5),
			}
		} else {
			st = routedEdgeStyle{
				stroke:     core.RGB(0xdc2626),
				pillBg:     core.RGB(0xfef2f2),
				pillBorder: core.RGB(0xfca5a5),
				pillText:   core.RGB(0xb91c1c),
			}
		}
	case "back":
		if dark {
			st = routedEdgeStyle{
				stroke:     core.RGB(0xfbbf24),
				pillBg:     core.RGB(0x2b2110),
				pillBorder: core.RGB(0xb45309),
				pillText:   core.RGB(0xfcd34d),
			}
		} else {
			st = routedEdgeStyle{
				stroke:     core.RGB(0xd97706),
				pillBg:     core.RGB(0xfffbeb),
				pillBorder: core.RGB(0xfcd34d),
				pillText:   core.RGB(0x92400e),
			}
		}
	case "positive":
		if dark {
			st = routedEdgeStyle{
				stroke:     core.RGB(0x4ade80),
				pillBg:     core.RGB(0x102820),
				pillBorder: core.RGB(0x15803d),
				pillText:   core.RGB(0x86efac),
			}
		} else {
			st = routedEdgeStyle{
				stroke:     core.RGB(0x16a34a),
				pillBg:     core.RGB(0xecfdf5),
				pillBorder: core.RGB(0x86efac),
				pillText:   core.RGB(0x065f46),
			}
		}
	default:
		if dark {
			st = routedEdgeStyle{
				stroke:     ui.Mix(bg, text, 0.56),
				pillBg:     ui.Mix(surface, text, 0.12),
				pillBorder: ui.Mix(surface, text, 0.34),
				pillText:   text,
			}
		} else {
			st = routedEdgeStyle{
				stroke:     ui.Mix(bg, text, 0.48),
				pillBg:     surface,
				pillBorder: ui.Mix(surface, text, 0.28),
				pillText:   text,
			}
		}
	}
	st.pillText = ensureContrast(st.pillText, st.pillBg, 4.5)
	return st
}

// --- Shared drawing & SVG export ---

// DrawRoutedFlow renders g into d using the same geometry, semantic palette,
// rounded orthogonal paths, icons, and edge label pills across core.Canvas,
// SVG export, and PDF export.
func DrawRoutedFlow(d *core.Drawing, g *RoutedGraph, dark bool, p ui.Palette) {
	if d == nil || g == nil {
		return
	}
	textBase := opaqueColor(p.Text)
	surface := opaqueColor(p.Surface)
	if textBase == 0 {
		if dark {
			textBase = core.RGB(0xf4f3f8)
		} else {
			textBase = core.RGB(0x111114)
		}
	}
	if surface == 0 {
		if dark {
			surface = core.RGB(0x1d1c25)
		} else {
			surface = core.RGB(0xffffff)
		}
	}

	canvasBg := opaqueColor(p.Background)
	if canvasBg == 0 {
		if dark {
			canvasBg = core.RGB(0x0f0f14)
		} else {
			canvasBg = core.RGB(0xf2f2f7)
		}
	}
	laneBg := ui.Mix(surface, textBase, 0.03)
	laneBorder := ui.Mix(surface, textBase, 0.16)
	if dark {
		laneBg = ui.Mix(surface, textBase, 0.04)
		laneBorder = ui.Mix(surface, textBase, 0.22)
	}

	d.Save()
	d.SetTextAlign(core.TextAlignLeft)
	d.SetTextBaseline(core.BaselineAlphabetic)

	// 1. Swimlanes behind edges and nodes.
	for _, lane := range g.Lanes {
		d.BeginPath()
		d.RoundRect(float32(lane.X), float32(lane.Y), float32(lane.W), float32(lane.H), 12)
		d.SetFillColor(laneBg)
		d.Fill()
		d.SetStrokeColor(laneBorder)
		d.SetLineWidth(1)
		d.SetLineDash(5, 4)
		d.Stroke()
		d.SetLineDash()

		titleColor := ensureContrast(ui.Mix(surface, textBase, 0.65), laneBg, 4.5)
		d.SetFillColor(titleColor)
		d.FillText(lane.Name, float32(lane.X+14), float32(lane.Y+18), core.Font{
			Size:   11,
			Weight: core.FontWeightSemibold,
		})
	}

	// 2a. Orthogonal edge strokes (breaking horizontally under bridge arches) and arrowheads.
	jumpsByEdge := map[int][]FlowJump{}
	for _, jmp := range g.Jumps {
		jumpsByEdge[jmp.EdgeIndex] = append(jumpsByEdge[jmp.EdgeIndex], jmp)
	}
	d.SetLineCap(core.CapRound)
	d.SetLineJoin(core.JoinRound)
	for ei, e := range g.Edges {
		if len(e.Points) < 2 {
			continue
		}
		es := routedEdgePalette(e.Semantic, dark, p)
		d.BeginPath()
		traceRoundedOrthoWithJumps(d, e.Points, routedCornerRadius, jumpsByEdge[ei])
		d.SetStrokeColor(es.stroke)
		d.SetLineWidth(1.5)
		if e.Dashed {
			d.SetLineDash(6, 4)
		} else {
			d.SetLineDash()
		}
		d.Stroke()
		d.SetLineDash()
		drawArrowHead(d, e.Points[len(e.Points)-2], e.Points[len(e.Points)-1], es.stroke)
	}

	// 2b. CAD/Figma-grade semicircular line-jump bridges drawn above all vertical strokes.
	if len(g.Jumps) > 0 {
		d.SetLineDash()
		haloColorFor := func(x, y float64) core.Color {
			for _, l := range g.Lanes {
				if x >= l.X && x <= l.X+l.W && y >= l.Y && y <= l.Y+l.H {
					return laneBg
				}
			}
			return canvasBg
		}
		d.SetLineCap(core.CapButt)
		d.SetLineJoin(core.JoinRound)
		d.SetLineWidth(routedJumpHaloWidth)
		for _, jmp := range g.Jumps {
			d.BeginPath()
			traceJumpArch(d, jmp.X, jmp.Y, jmp.Radius)
			d.SetStrokeColor(haloColorFor(jmp.X, jmp.Y-jmp.Radius))
			d.Stroke()
		}
		d.SetLineCap(core.CapRound)
		d.SetLineWidth(1.5)
		for _, jmp := range g.Jumps {
			if jmp.EdgeIndex < 0 || jmp.EdgeIndex >= len(g.Edges) {
				continue
			}
			es := routedEdgePalette(g.Edges[jmp.EdgeIndex].Semantic, dark, p)
			d.BeginPath()
			traceJumpArch(d, jmp.X, jmp.Y, jmp.Radius)
			d.SetStrokeColor(es.stroke)
			d.Stroke()
		}
	}

	// 3. Node cards with semantic fills, borders, icons, status, and text.
	for _, n := range g.Nodes {
		nt := routedNodePalette(n, dark, p)
		d.Save()
		if n.Status == "skipped" {
			d.SetAlpha(0.68)
		}
		shadowColor := core.RGBA(0x000000, 0.06)
		shadowBlur := float32(10)
		if dark {
			shadowColor = core.RGBA(0x000000, 0.30)
			shadowBlur = 12
		}
		d.BeginPath()
		d.RoundRect(float32(n.X), float32(n.Y), float32(n.W), float32(n.H), routedCardRadius)
		d.SetShadow(shadowColor, 0, 2, shadowBlur)
		d.SetFillColor(nt.bg)
		d.Fill()
		d.SetShadow(0, 0, 0, 0)
		d.SetStrokeColor(nt.border)
		d.SetLineWidth(nt.borderWidth)
		if nt.dashed {
			d.SetLineDash(5, 3)
		} else {
			d.SetLineDash()
		}
		d.Stroke()
		d.SetLineDash()

		innerTop := n.Y + routedCardPadY
		if n.Status != "" {
			statusColor := ensureContrast(ui.Mix(nt.bg, textBase, 0.65), nt.bg, 4.5)
			switch n.Status {
			case "doing":
				statusColor = ensureContrast(nt.accent, nt.bg, 4.5)
			case "done":
				if dark {
					statusColor = ensureContrast(core.RGB(0x4ade80), nt.bg, 4.5)
				} else {
					statusColor = ensureContrast(core.RGB(0x15803d), nt.bg, 4.5)
				}
			case "blocked":
				if dark {
					statusColor = ensureContrast(core.RGB(0xfb7185), nt.bg, 4.5)
				} else {
					statusColor = ensureContrast(core.RGB(0xb91c1c), nt.bg, 4.5)
				}
			}
			d.BeginPath()
			d.Ellipse(float32(n.X+routedCardPadX+4), float32(innerTop+routedStatusLineH/2), 3, 3)
			d.SetFillColor(statusColor)
			d.Fill()
			d.SetFillColor(statusColor)
			d.FillText(strings.ToUpper(n.Status), float32(n.X+routedCardPadX+11), float32(innerTop+routedStatusLineH*0.5+routedStatusFontSize*0.35), core.Font{
				Size:   routedStatusFontSize,
				Weight: core.FontWeightMedium,
			})
			innerTop += routedStatusLineH + routedStatusGap
		}

		// Leading icon tile.
		tileX := n.X + routedCardPadX
		tileY := innerTop
		tileAlpha := float32(0.14)
		if dark {
			tileAlpha = 0.20
		}
		d.BeginPath()
		d.RoundRect(float32(tileX), float32(tileY), routedIconBox, routedIconBox, 7)
		d.SetFillColor(nt.accent.Faded(tileAlpha))
		d.Fill()
		if nt.icon != nil {
			if icon := nt.icon(); icon != nil {
				d.Save()
				d.Translate(float32(tileX+(routedIconBox-15)/2), float32(tileY+(routedIconBox-15)/2))
				icon.Draw(d, core.Size{Width: 15, Height: 15}, nt.accent)
				d.Restore()
			}
		}

		// Label and note lines.
		textX := float32(tileX + routedIconBox + routedIconGap)
		labelColor := ensureContrast(textBase, nt.bg, 4.5)
		d.SetFillColor(labelColor)
		lineY := innerTop
		for _, line := range n.LabelLines {
			d.FillText(line, textX, float32(lineY+routedLabelLineH*0.5+routedLabelFontSize*0.35), core.Font{
				Size:   routedLabelFontSize,
				Weight: core.FontWeightSemibold,
			})
			lineY += routedLabelLineH
		}
		if len(n.NoteLines) > 0 {
			lineY += routedNoteGap
			noteColor := ensureContrast(ui.Mix(nt.bg, textBase, 0.62), nt.bg, 4.5)
			d.SetFillColor(noteColor)
			for _, line := range n.NoteLines {
				d.FillText(line, textX, float32(lineY+routedNoteLineH*0.5+routedNoteFontSize*0.35), core.Font{
					Size:   routedNoteFontSize,
					Weight: core.FontWeightNormal,
				})
				lineY += routedNoteLineH
			}
		}
		d.Restore()
	}

	// 4. Edge label pills drawn last so text stays sharp and unobstructed.
	for _, e := range g.Edges {
		if len(e.LabelLines) == 0 || e.LabelRect.empty() {
			continue
		}
		es := routedEdgePalette(e.Semantic, dark, p)
		r := e.LabelRect
		d.BeginPath()
		d.RoundRect(float32(r.X), float32(r.Y), float32(r.W), float32(r.H), 6)
		d.SetFillColor(es.pillBg)
		d.Fill()
		d.SetStrokeColor(es.pillBorder)
		d.SetLineWidth(1)
		d.Stroke()

		d.SetFillColor(es.pillText)
		ly := r.Y + routedPillPadY
		for _, line := range e.LabelLines {
			lw := estimateTextWidth(line, routedEdgeFontSize, false)
			lx := r.X + math.Max(routedPillPadX, (r.W-lw)/2)
			d.FillText(line, float32(lx), float32(ly+routedEdgeLineH*0.5+routedEdgeFontSize*0.35), core.Font{
				Size:   routedEdgeFontSize,
				Weight: core.FontWeightMedium,
			})
			ly += routedEdgeLineH
		}
	}

	d.Restore()
}

func traceRoundedOrtho(d *core.Drawing, pts []FlowPoint, radius float64) {
	traceRoundedOrthoWithJumps(d, pts, radius, nil)
}

func traceRoundedOrthoWithJumps(d *core.Drawing, pts []FlowPoint, radius float64, jumps []FlowJump) {
	if len(pts) < 2 {
		return
	}
	if len(jumps) == 0 {
		d.MoveTo(float32(pts[0].X), float32(pts[0].Y))
		for i := 1; i+1 < len(pts); i++ {
			prev, cur, next := pts[i-1], pts[i], pts[i+1]
			dx1, dy1 := cur.X-prev.X, cur.Y-prev.Y
			dx2, dy2 := next.X-cur.X, next.Y-cur.Y
			l1 := math.Hypot(dx1, dy1)
			l2 := math.Hypot(dx2, dy2)
			if l1 < 1e-3 || l2 < 1e-3 {
				continue
			}
			r := math.Min(radius, 0.45*math.Min(l1, l2))
			sx := cur.X - (dx1/l1)*r
			sy := cur.Y - (dy1/l1)*r
			ex := cur.X + (dx2/l2)*r
			ey := cur.Y + (dy2/l2)*r
			d.LineTo(float32(sx), float32(sy))
			d.QuadTo(float32(cur.X), float32(cur.Y), float32(ex), float32(ey))
		}
		last := pts[len(pts)-1]
		d.LineTo(float32(last.X), float32(last.Y))
		return
	}

	bySeg := map[int][]FlowJump{}
	for _, j := range jumps {
		bySeg[j.SegIndex] = append(bySeg[j.SegIndex], j)
	}
	d.MoveTo(float32(pts[0].X), float32(pts[0].Y))
	curX, curY := pts[0].X, pts[0].Y
	for s := 0; s+1 < len(pts); s++ {
		p0, p1 := pts[s], pts[s+1]
		endX, endY := p1.X, p1.Y
		hasCorner := s+2 < len(pts)
		var cornerR float64
		var nx, ny, dx2, dy2, l2 float64
		if hasCorner {
			dx1, dy1 := p1.X-p0.X, p1.Y-p0.Y
			dx2, dy2 = pts[s+2].X-p1.X, pts[s+2].Y-p1.Y
			l1 := math.Hypot(dx1, dy1)
			l2 = math.Hypot(dx2, dy2)
			if l1 >= 1e-3 && l2 >= 1e-3 {
				cornerR = math.Min(radius, 0.45*math.Min(l1, l2))
				endX = p1.X - (dx1/l1)*cornerR
				endY = p1.Y - (dy1/l1)*cornerR
				nx = p1.X + (dx2/l2)*cornerR
				ny = p1.Y + (dy2/l2)*cornerR
			} else {
				hasCorner = false
			}
		}
		if segJumps := bySeg[s]; len(segJumps) > 0 && math.Abs(p0.Y-p1.Y) < 0.5 {
			goingRight := p1.X >= p0.X
			sorted := slices.Clone(segJumps)
			sort.Slice(sorted, func(i, j int) bool {
				if goingRight {
					return sorted[i].X < sorted[j].X
				}
				return sorted[i].X > sorted[j].X
			})
			dir := 1.0
			if !goingRight {
				dir = -1.0
			}
			for _, jmp := range sorted {
				xIn := jmp.X - dir*jmp.Radius
				xOut := jmp.X + dir*jmp.Radius
				// Only cut out the baseline segment if the bridge sits strictly within [curX, endX].
				if goingRight && xIn >= curX-0.1 && xOut <= endX+0.1 {
					d.LineTo(float32(xIn), float32(jmp.Y))
					d.MoveTo(float32(xOut), float32(jmp.Y))
					curX, curY = xOut, jmp.Y
				} else if !goingRight && xIn <= curX+0.1 && xOut >= endX-0.1 {
					d.LineTo(float32(xIn), float32(jmp.Y))
					d.MoveTo(float32(xOut), float32(jmp.Y))
					curX, curY = xOut, jmp.Y
				}
			}
		}
		d.LineTo(float32(endX), float32(endY))
		curX, curY = endX, endY
		if hasCorner {
			d.QuadTo(float32(p1.X), float32(p1.Y), float32(nx), float32(ny))
			curX, curY = nx, ny
		}
	}
	_ = curY
}

// traceJumpArch emits a semicircular bridge arching upward from (cx-r, cy) over
// (cx, cy-r) to (cx+r, cy) using two cubic Bezier quarter-circles so Canvas,
// SVG, and PDF render identical smooth vector arcs.
func traceJumpArch(d *core.Drawing, cx, cy, r float64) {
	const kappa = 0.5522847498
	k := kappa * r
	d.MoveTo(float32(cx-r), float32(cy))
	d.CubicTo(
		float32(cx-r), float32(cy-k),
		float32(cx-k), float32(cy-r),
		float32(cx), float32(cy-r),
	)
	d.CubicTo(
		float32(cx+k), float32(cy-r),
		float32(cx+r), float32(cy-k),
		float32(cx+r), float32(cy),
	)
}

func drawArrowHead(d *core.Drawing, from, to FlowPoint, color core.Color) {
	dx, dy := to.X-from.X, to.Y-from.Y
	ln := math.Hypot(dx, dy)
	if ln < 1e-3 {
		return
	}
	ux, uy := dx/ln, dy/ln
	bx := to.X - ux*routedArrowLen
	by := to.Y - uy*routedArrowLen
	nx, ny := -uy*routedArrowHalfW, ux*routedArrowHalfW
	d.BeginPath()
	d.MoveTo(float32(to.X), float32(to.Y))
	d.LineTo(float32(bx+nx), float32(by+ny))
	d.LineTo(float32(bx-nx), float32(by-ny))
	d.ClosePath()
	d.SetFillColor(color)
	d.Fill()
}

// RoutedGraphToSVG renders g into a deterministic standalone SVG via the same
// DrawRoutedFlow recording used for Canvas and PDF export.
func RoutedGraphToSVG(g *RoutedGraph, dark bool, p ui.Palette) string {
	if g == nil {
		return DrawingToSVG(nil, 1, 1, nil)
	}
	d := core.NewDrawing(nil)
	DrawRoutedFlow(d, g, dark, p)
	bg := opaqueColor(p.Background)
	if bg == 0 {
		if dark {
			bg = core.RGB(0x0f0f14)
		} else {
			bg = core.RGB(0xf2f2f7)
		}
	}
	return DrawingToSVG(d, g.Width, g.Height, &bg)
}
