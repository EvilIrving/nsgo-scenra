package scenraview

import (
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func cyclicGestureFlow() flowfile.Flow {
	return flowfile.Flow{
		ID:        "gesture-flow",
		Name:      "Cyclic Gesture Flow",
		Direction: flowfile.Right,
		Nodes: []flowfile.Node{
			{ID: "idle", Label: "Idle", Kind: "start", Note: "doubleTouchMs = 400ms"},
			{ID: "tap1", Label: "First Tap", Kind: "task"},
			{ID: "holding", Label: "Holding Input", Kind: "task", Status: "doing"},
			{ID: "gate", Label: "Threshold Gate", Kind: "decision", Note: "cancel < 0.45"},
			{ID: "paused", Label: "Paused", Kind: "task"},
			{ID: "uploading", Label: "Uploading Payload", Kind: "data"},
			{ID: "done", Label: "Committed", Kind: "end", Status: "done"},
			{ID: "discard", Label: "作废 Discard", Kind: "end"},
			{ID: "tip", Label: "Gesture Hint", Kind: "note", Note: "Hold to activate"},
		},
		Edges: []flowfile.Edge{
			{From: "idle", To: "tap1", Label: "touch down"},
			{From: "tap1", To: "holding", Label: "hold"},
			{From: "tap1", To: "idle", Label: "timeout", Dashed: true},
			{From: "holding", To: "gate", Label: "release"},
			{From: "holding", To: "gate", Label: "delete", Dashed: true},
			{From: "holding", To: "discard", Label: "cancel", Dashed: true},
			{From: "holding", To: "paused", Label: "pause"},
			{From: "paused", To: "holding", Label: "resume", Dashed: true},
			{From: "paused", To: "discard", Label: "abort", Dashed: true},
			{From: "paused", To: "paused", Label: "keep"},
			{From: "gate", To: "uploading", Label: "valid"},
			{From: "gate", To: "discard", Label: "cancel < 0.45", Dashed: true},
			{From: "gate", To: "holding", Label: "retry", Dashed: true},
			{From: "uploading", To: "done", Label: "commit"},
			{From: "uploading", To: "discard", Label: "error", Dashed: true},
			{From: "uploading", To: "holding", Label: "reconnect", Dashed: true},
			{From: "discard", To: "idle", Label: "reset", Dashed: true},
			{From: "tip", To: "idle", Label: "guide", Dashed: true},
		},
	}
}

func assertValidXML(t *testing.T, data string) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewBufferString(data))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("invalid XML: %v\n%s", err, data)
		}
	}
}

func TestRouteFlowCyclicGesture(t *testing.T) {
	fl := cyclicGestureFlow()
	g := RouteFlow(fl, FlowRouteOptions{Direction: flowfile.Right})
	if g == nil {
		t.Fatal("RouteFlow returned nil")
	}
	if len(g.Nodes) != 9 {
		t.Fatalf("got %d nodes, want 9", len(g.Nodes))
	}
	if len(g.Edges) != 18 {
		t.Fatalf("got %d edges, want 18", len(g.Edges))
	}
	if g.Width <= 0 || g.Height <= 0 {
		t.Fatalf("invalid graph dimensions: %gx%g", g.Width, g.Height)
	}

	// 1. Zero node-node overlaps.
	for i := range g.Nodes {
		for j := i + 1; j < len(g.Nodes); j++ {
			if area := g.Nodes[i].Rect().overlapArea(g.Nodes[j].Rect()); area > 0 {
				t.Errorf("nodes %q and %q overlap by %.2f sq pt: %+v vs %+v",
					g.Nodes[i].ID, g.Nodes[j].ID, area, g.Nodes[i].Rect(), g.Nodes[j].Rect())
			}
		}
	}

	// 2. Zero edge-label pill vs node overlaps.
	for _, e := range g.Edges {
		if e.LabelRect.empty() {
			continue
		}
		for _, n := range g.Nodes {
			if area := e.LabelRect.overlapArea(n.Rect()); area > 0 {
				t.Errorf("edge %d (%s->%s %q) pill overlaps node %q by %.2f sq pt: pill=%+v node=%+v",
					e.Index, e.From, e.To, e.Label, n.ID, area, e.LabelRect, n.Rect())
			}
		}
	}

	// 3. Zero label-label pill overlaps.
	for i := range g.Edges {
		if g.Edges[i].LabelRect.empty() {
			continue
		}
		for j := i + 1; j < len(g.Edges); j++ {
			if g.Edges[j].LabelRect.empty() {
				continue
			}
			if area := g.Edges[i].LabelRect.overlapArea(g.Edges[j].LabelRect); area > 0 {
				t.Errorf("edge labels %q and %q overlap by %.2f sq pt: %+v vs %+v",
					g.Edges[i].Label, g.Edges[j].Label, area, g.Edges[i].LabelRect, g.Edges[j].LabelRect)
			}
		}
	}

	// 4. Parallel edges between holding and gate must have distinct ports/tracks.
	var holdingToGate []RoutedEdge
	for _, e := range g.Edges {
		if e.From == "holding" && e.To == "gate" {
			holdingToGate = append(holdingToGate, e)
		}
	}
	if len(holdingToGate) != 2 {
		t.Fatalf("expected 2 holding->gate parallel edges, got %d", len(holdingToGate))
	}
	p0, p1 := holdingToGate[0].Points[0], holdingToGate[1].Points[0]
	if math.Hypot(p0.X-p1.X, p0.Y-p1.Y) < 4 {
		t.Errorf("parallel holding->gate edges share source port: %+v vs %+v", p0, p1)
	}
	e0, e1 := holdingToGate[0].Points[len(holdingToGate[0].Points)-1], holdingToGate[1].Points[len(holdingToGate[1].Points)-1]
	if math.Hypot(e0.X-e1.X, e0.Y-e1.Y) < 4 {
		t.Errorf("parallel holding->gate edges share target port: %+v vs %+v", e0, e1)
	}

	// 5. Self-loop on paused renders a non-empty orthogonal path outside the node.
	var selfLoop *RoutedEdge
	for i := range g.Edges {
		if g.Edges[i].IsSelfLoop {
			selfLoop = &g.Edges[i]
			break
		}
	}
	if selfLoop == nil || len(selfLoop.Points) < 4 {
		t.Fatalf("expected self-loop with >=4 points, got %+v", selfLoop)
	}
	pausedNode, ok := g.Node("paused")
	if !ok {
		t.Fatal("missing paused node")
	}
	outside := false
	for _, pt := range selfLoop.Points {
		if pt.X > pausedNode.X+pausedNode.W+10 || pt.Y < pausedNode.Y-10 {
			outside = true
			break
		}
	}
	if !outside {
		t.Errorf("self-loop points do not extend outside node %+v: %+v", pausedNode.Rect(), selfLoop.Points)
	}

	// 6. Expressions remain intact on a single line.
	idle, _ := g.Node("idle")
	if !slicesContains(idle.NoteLines, "doubleTouchMs = 400ms") {
		t.Errorf("idle note split expression awkwardly: %#v", idle.NoteLines)
	}
	gate, _ := g.Node("gate")
	if !slicesContains(gate.NoteLines, "cancel < 0.45") {
		t.Errorf("gate note split expression awkwardly: %#v", gate.NoteLines)
	}

	// 7. Zero foreign-edge segments through label pills, zero orphan tokens, and bridge coverage.
	assertFlowGeometryInvariants(t, g)
	if g.Crossings >= 16 {
		t.Errorf("expected crossings reduced below baseline 16, got %d", g.Crossings)
	}
	if len(g.Jumps) != g.Crossings {
		t.Errorf("expected jump bridge for every crossing: jumps=%d crossings=%d", len(g.Jumps), g.Crossings)
	}

	// 8. Hit testing helpers.
	if hit, ok := g.NodeAt(idle.X+idle.W/2, idle.Y+idle.H/2); !ok || hit.ID != "idle" {
		t.Errorf("NodeAt center of idle = (%+v, %v), want idle", hit, ok)
	}
	if hitE, ok := g.EdgeAt(holdingToGate[0].LabelRect.X+2, holdingToGate[0].LabelRect.Y+2); !ok || hitE.Index != holdingToGate[0].Index {
		t.Errorf("EdgeAt label pill = (%+v, %v), want edge %d", hitE, ok, holdingToGate[0].Index)
	}

	// 9. SVG output is valid XML and includes every node label and edge label.
	for _, dark := range []bool{false, true} {
		svg := RoutedGraphToSVG(g, dark, testUIPalette(dark))
		assertValidXML(t, svg)
		for _, n := range g.Nodes {
			for _, line := range n.LabelLines {
				if !strings.Contains(svg, svgEscapeAttr(line)) {
					t.Errorf("dark=%v SVG missing node label line %q", dark, line)
				}
			}
		}
		for _, e := range g.Edges {
			for _, line := range e.LabelLines {
				if !strings.Contains(svg, svgEscapeAttr(line)) {
					t.Errorf("dark=%v SVG missing edge label line %q", dark, line)
				}
			}
		}
	}
}

func TestRouteFlowSemanticColorsAndContrast(t *testing.T) {
	posEnd := RoutedNode{ID: "ok", Kind: "end", Label: "Published", Status: "done", semantic: "end-positive"}
	negEnd := RoutedNode{ID: "bad", Kind: "end", Label: "作废 Cancelled", semantic: "end-negative"}
	for _, dark := range []bool{false, true} {
		p := testUIPalette(dark)
		posStyle := routedNodePalette(posEnd, dark, p)
		negStyle := routedNodePalette(negEnd, dark, p)
		pr, pg, pb, _ := posStyle.accent.Components()
		if pg <= pr || pg <= pb {
			t.Errorf("dark=%v positive end accent %#x is not emerald/green dominant", dark, posStyle.accent)
		}
		nr, ng, _, _ := negStyle.accent.Components()
		if nr <= ng {
			t.Errorf("dark=%v negative end accent %#x is not rose/red dominant", dark, negStyle.accent)
		}
		if posStyle.accent == negStyle.accent {
			t.Errorf("dark=%v positive and negative end nodes share accent %#x", dark, posStyle.accent)
		}
		for _, sem := range []string{"normal", "dashed", "back", "cancel", "positive"} {
			es := routedEdgePalette(sem, dark, p)
			ratio := testContrastRatio(es.pillText, es.pillBg)
			if ratio < 4.5 {
				t.Errorf("dark=%v edge semantic %q contrast %.2f < 4.5", dark, sem, ratio)
			}
		}
	}
}

func TestRouteFlowLanesOverrideAndWrap(t *testing.T) {
	fl := flowfile.Flow{
		ID:        "wide",
		Direction: flowfile.Right,
		Nodes: []flowfile.Node{
			{ID: "n1", Label: "Step 1", Kind: "start"},
			{ID: "n2", Label: "Step 2"},
			{ID: "n3", Label: "Step 3"},
			{ID: "n4", Label: "Step 4"},
			{ID: "n5", Label: "Step 5"},
			{ID: "n6", Label: "Step 6"},
			{ID: "n7", Label: "Step 7", Kind: "end"},
		},
		Edges: []flowfile.Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4"},
			{From: "n4", To: "n5"},
			{From: "n5", To: "n6"},
			{From: "n6", To: "n7"},
		},
	}

	unwrapped := RouteFlow(fl, FlowRouteOptions{Direction: flowfile.Right})
	wrapped := RouteFlow(fl, FlowRouteOptions{Direction: flowfile.Right, MaxRanksPerRow: 4})
	if wrapped.Width >= unwrapped.Width {
		t.Errorf("wrapped width %.1f should be narrower than unwrapped %.1f", wrapped.Width, unwrapped.Width)
	}
	if wrapped.Height <= unwrapped.Height {
		t.Errorf("wrapped height %.1f should be taller than unwrapped %.1f", wrapped.Height, unwrapped.Height)
	}

	laned := RouteFlow(fl, FlowRouteOptions{
		Direction: flowfile.Right,
		LaneOrder: []string{"Client", "Server"},
		NodeLanes: map[string]string{
			"n1": "Client", "n2": "Client", "n3": "Client",
			"n4": "Server", "n5": "Server", "n6": "Server", "n7": "Server",
		},
	})
	if len(laned.Lanes) != 2 {
		t.Fatalf("expected 2 swimlanes, got %d", len(laned.Lanes))
	}
	if laned.Lanes[0].Name != "Client" || laned.Lanes[1].Name != "Server" {
		t.Errorf("unexpected lane order: %+v", laned.Lanes)
	}

	pinned := RouteFlow(fl, FlowRouteOptions{
		Direction:   flowfile.Down,
		OverridePos: map[string]FlowPoint{"n1": {X: 40, Y: 50}, "n2": {X: 320, Y: 220}},
	})
	n1, _ := pinned.Node("n1")
	n2, _ := pinned.Node("n2")
	if math.Abs((n2.X-n1.X)-280) > 1 || math.Abs((n2.Y-n1.Y)-170) > 1 {
		t.Errorf("OverridePos delta mismatch: n1=(%.1f,%.1f) n2=(%.1f,%.1f)", n1.X, n1.Y, n2.X, n2.Y)
	}
}

func slicesContains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

// complexCyclicGestureFlow exercises a 9-node, 18-edge cyclic graph with
// mixed Chinese labels and ASCII expressions.
func complexCyclicGestureFlow() flowfile.Flow {
	return flowfile.Flow{
		ID:        "flowComplexGesture",
		Name:      "Complex Gesture",
		Direction: flowfile.Right,
		Nodes: []flowfile.Node{
			{ID: "idle", Label: "空闲", Kind: "start", Note: "doubleTouchMs = 400ms"},
			{ID: "press", Label: "按下判断", Kind: "decision", Note: "holdMs = 190ms"},
			{ID: "holding", Label: "按住输入", Note: "Handle 104pt; cancel < 0.45"},
			{ID: "cancelling", Label: "滑出取消", Note: "left >= min(0.35*W, 140)"},
			{ID: "locked", Label: "锁定", Note: "max 5 min; warn at 30s"},
			{ID: "paused", Label: "暂停", Note: "Scrubber; resume"},
			{ID: "draft", Label: "草稿", Kind: "data", Note: "Tap items to edit"},
			{ID: "send", Label: "提交", Kind: "end", Status: "done", Note: "Parse -> Build -> Emit"},
			{ID: "discard", Label: "放弃", Kind: "end", Status: "skipped", Note: "No action committed"},
		},
		Edges: []flowfile.Edge{
			{From: "idle", To: "press", Label: "down"},
			{From: "press", To: "holding", Label: "≥190ms"},
			{From: "press", To: "locked", Label: "<190ms"},
			{From: "press", To: "draft", Label: "draft", Dashed: true},
			{From: "holding", To: "locked", Label: "lock ↑"},
			{From: "holding", To: "cancelling", Label: "slide ←"},
			{From: "holding", To: "discard", Label: "cancel", Dashed: true},
			{From: "holding", To: "send", Label: "release"},
			{From: "cancelling", To: "discard", Label: "release"},
			{From: "locked", To: "paused", Label: "pause"},
			{From: "paused", To: "locked", Label: "resume"},
			{From: "locked", To: "draft", Label: "to text"},
			{From: "paused", To: "draft", Label: "to text"},
			{From: "draft", To: "send", Label: "send"},
			{From: "locked", To: "send", Label: "send/5m"},
			{From: "paused", To: "send", Label: "send"},
			{From: "locked", To: "discard", Label: "cancel", Dashed: true},
			{From: "paused", To: "discard", Label: "delete", Dashed: true},
		},
	}
}

// ecommerceCheckoutFlow is a realistic 20-node, 30-edge product flow covering
// auth, browse, cart, checkout, payment retry/3DS, refund/cancel, swimlanes,
// self-loops, back-edges, and parallel edges.
func ecommerceCheckoutFlow() (flowfile.Flow, FlowRouteOptions) {
	fl := flowfile.Flow{
		ID:        "checkout-flow",
		Name:      "Checkout & Payment Lifecycle",
		Direction: flowfile.Right,
		Nodes: []flowfile.Node{
			{ID: "landing", Label: "Landing", Kind: "start", Note: "entry = web/app"},
			{ID: "login", Label: "Sign In", Kind: "task", Note: "passkey or OTP"},
			{ID: "mfa", Label: "2FA Check", Kind: "decision", Note: "risk >= 0.6"},
			{ID: "catalog", Label: "Browse Catalog", Kind: "task", Note: "cached 60s"},
			{ID: "search", Label: "Search Items", Kind: "data", Note: "fuzzy match"},
			{ID: "detail", Label: "Product Detail", Kind: "task", Note: "SKU -> stock"},
			{ID: "cart", Label: "Cart Review", Kind: "data", Note: "qty <= 99"},
			{ID: "promo", Label: "Apply Promo", Kind: "task", Note: "coupon != expired"},
			{ID: "address", Label: "Shipping Addr", Kind: "task", Note: "geo verify"},
			{ID: "quote", Label: "Tax & Shipping", Kind: "data", Note: "total >= 0"},
			{ID: "confirm", Label: "Order Summary", Kind: "decision", Note: "confirm total"},
			{ID: "pay_init", Label: "Create Payment", Kind: "task", Note: "idempotent key"},
			{ID: "three_ds", Label: "3DS Challenge", Kind: "decision", Note: "timeout = 120s"},
			{ID: "pay_retry", Label: "Retry Charge", Kind: "task", Note: "tries <= 3"},
			{ID: "capture", Label: "Capture Funds", Kind: "data", Note: "ledger write"},
			{ID: "fulfill", Label: "Fulfillment", Kind: "task", Note: "pick -> pack -> ship"},
			{ID: "paid", Label: "Order Paid", Kind: "end", Status: "done", Note: "receipt sent"},
			{ID: "refund", Label: "Refund Flow", Kind: "task", Note: "partial or full"},
			{ID: "cancelled", Label: "Order Cancelled", Kind: "end", Status: "skipped", Note: "stock released"},
			{ID: "failed", Label: "Payment Failed", Kind: "end", Status: "blocked", Note: "reason logged"},
		},
		Edges: []flowfile.Edge{
			{From: "landing", To: "login", Label: "sign in"},
			{From: "landing", To: "catalog", Label: "guest"},
			{From: "login", To: "mfa", Label: "high risk"},
			{From: "login", To: "catalog", Label: "ok"},
			{From: "mfa", To: "catalog", Label: "verified"},
			{From: "mfa", To: "login", Label: "retry", Dashed: true},
			{From: "catalog", To: "search", Label: "query"},
			{From: "search", To: "detail", Label: "open"},
			{From: "catalog", To: "detail", Label: "select"},
			{From: "detail", To: "cart", Label: "add"},
			{From: "detail", To: "catalog", Label: "back", Dashed: true},
			{From: "cart", To: "promo", Label: "coupon"},
			{From: "promo", To: "cart", Label: "applied"},
			{From: "cart", To: "cart", Label: "update qty"},
			{From: "cart", To: "address", Label: "checkout"},
			{From: "address", To: "quote", Label: "estimate"},
			{From: "quote", To: "confirm", Label: "ready"},
			{From: "confirm", To: "pay_init", Label: "place order"},
			{From: "confirm", To: "cart", Label: "edit", Dashed: true},
			{From: "pay_init", To: "three_ds", Label: "challenge"},
			{From: "pay_init", To: "capture", Label: "direct"},
			{From: "pay_init", To: "capture", Label: "wallet", Dashed: true},
			{From: "three_ds", To: "capture", Label: "approved"},
			{From: "three_ds", To: "pay_retry", Label: "declined", Dashed: true},
			{From: "pay_retry", To: "pay_init", Label: "try again", Dashed: true},
			{From: "pay_retry", To: "failed", Label: "max tries", Dashed: true},
			{From: "capture", To: "fulfill", Label: "settled"},
			{From: "fulfill", To: "paid", Label: "complete"},
			{From: "paid", To: "refund", Label: "return", Dashed: true},
			{From: "confirm", To: "cancelled", Label: "cancel", Dashed: true},
		},
	}
	opts := FlowRouteOptions{
		Direction: flowfile.Right,
		LaneOrder: []string{"Client", "Checkout", "Payments", "Fulfillment"},
		NodeLanes: map[string]string{
			"landing": "Client", "login": "Client", "mfa": "Client", "catalog": "Client", "search": "Client", "detail": "Client",
			"cart": "Checkout", "promo": "Checkout", "address": "Checkout", "quote": "Checkout", "confirm": "Checkout",
			"pay_init": "Payments", "three_ds": "Payments", "pay_retry": "Payments", "capture": "Payments", "failed": "Payments",
			"fulfill": "Fulfillment", "paid": "Fulfillment", "refund": "Fulfillment", "cancelled": "Fulfillment",
		},
	}
	return fl, opts
}

func countRawOrthoCrossings(g *RoutedGraph) int {
	count := 0
	for i := range g.Edges {
		ei := g.Edges[i]
		for a := 0; a+1 < len(ei.Points); a++ {
			p0, p1 := ei.Points[a], ei.Points[a+1]
			h1 := math.Abs(p0.Y-p1.Y) < 0.5 && math.Abs(p1.X-p0.X) > 1
			if !h1 {
				continue
			}
			y := (p0.Y + p1.Y) / 2
			x0, x1 := math.Min(p0.X, p1.X), math.Max(p0.X, p1.X)
			for j := range g.Edges {
				if j == i {
					continue
				}
				ej := g.Edges[j]
				for b := 0; b+1 < len(ej.Points); b++ {
					q0, q1 := ej.Points[b], ej.Points[b+1]
					v2 := math.Abs(q0.X-q1.X) < 0.5 && math.Abs(q1.Y-q0.Y) > 1
					if !v2 {
						continue
					}
					x := (q0.X + q1.X) / 2
					y0, y1 := math.Min(q0.Y, q1.Y), math.Max(q0.Y, q1.Y)
					if x > x0+1 && x < x1-1 && y > y0+1 && y < y1-1 {
						count++
					}
				}
			}
		}
	}
	return count
}

func countForeignEdgeLabelHits(g *RoutedGraph) int {
	hits := 0
	for i, e := range g.Edges {
		if e.LabelRect.empty() {
			continue
		}
		for j, other := range g.Edges {
			if j == i {
				continue
			}
			for s := 0; s+1 < len(other.Points); s++ {
				if segIntersectsRect(other.Points[s], other.Points[s+1], e.LabelRect) {
					hits++
					break
				}
			}
		}
	}
	return hits
}

func assertFlowGeometryInvariants(t *testing.T, g *RoutedGraph) {
	t.Helper()
	if g == nil {
		t.Fatal("RoutedGraph is nil")
	}
	if g.Width <= 0 || g.Height <= 0 {
		t.Fatalf("invalid graph size %gx%g", g.Width, g.Height)
	}
	// Zero node-node overlaps.
	for i := range g.Nodes {
		for j := i + 1; j < len(g.Nodes); j++ {
			if area := g.Nodes[i].Rect().overlapArea(g.Nodes[j].Rect()); area > 0 {
				t.Errorf("nodes %q and %q overlap by %.2f sq pt", g.Nodes[i].ID, g.Nodes[j].ID, area)
			}
		}
	}
	// Zero label-pill vs node overlaps.
	for _, e := range g.Edges {
		if e.LabelRect.empty() {
			continue
		}
		for _, n := range g.Nodes {
			if area := e.LabelRect.overlapArea(n.Rect()); area > 0 {
				t.Errorf("edge %d (%s->%s %q) pill overlaps node %q by %.2f sq pt",
					e.Index, e.From, e.To, e.Label, n.ID, area)
			}
		}
	}
	// Zero label-pill vs label-pill overlaps.
	for i := range g.Edges {
		if g.Edges[i].LabelRect.empty() {
			continue
		}
		for j := i + 1; j < len(g.Edges); j++ {
			if g.Edges[j].LabelRect.empty() {
				continue
			}
			if area := g.Edges[i].LabelRect.overlapArea(g.Edges[j].LabelRect); area > 0 {
				t.Errorf("edge labels %q and %q overlap by %.2f sq pt",
					g.Edges[i].Label, g.Edges[j].Label, area)
			}
		}
	}
	// Zero foreign-edge segments passing through any label pill.
	for i, e := range g.Edges {
		if e.LabelRect.empty() {
			continue
		}
		for j, other := range g.Edges {
			if j == i {
				continue
			}
			for s := 0; s+1 < len(other.Points); s++ {
				if segIntersectsRect(other.Points[s], other.Points[s+1], e.LabelRect) {
					t.Errorf("foreign edge %d (%s->%s %q) crosses label pill of edge %d (%s->%s %q)",
						other.Index, other.From, other.To, other.Label, e.Index, e.From, e.To, e.Label)
					break
				}
			}
		}
	}
	// Zero edge segments cutting through non-endpoint node interiors.
	for _, e := range g.Edges {
		for s := 0; s+1 < len(e.Points); s++ {
			for _, n := range g.Nodes {
				if n.ID == e.From || n.ID == e.To {
					continue
				}
				if segIntersectsRect(e.Points[s], e.Points[s+1], n.Rect().inflate(-0.5)) {
					t.Errorf("edge %d (%s->%s) seg %d passes through node %q", e.Index, e.From, e.To, s, n.ID)
				}
			}
		}
	}
	// Zero orphan trailing tokens (<= 4 runes when prior line >= 10 runes).
	checkOrphans := func(kind, owner string, lines []string) {
		for i := 1; i < len(lines); i++ {
			prev := utf8.RuneCountInString(strings.TrimSpace(lines[i-1]))
			cur := utf8.RuneCountInString(strings.TrimSpace(lines[i]))
			if prev >= 10 && cur <= 4 {
				t.Errorf("%s %q has orphan trailing token %q after %q (%#v)", kind, owner, lines[i], lines[i-1], lines)
			}
		}
	}
	for _, n := range g.Nodes {
		checkOrphans("node label", n.ID, n.LabelLines)
		checkOrphans("node note", n.ID, n.NoteLines)
	}
	for _, e := range g.Edges {
		checkOrphans("edge label", e.From+"->"+e.To, e.LabelLines)
	}
}

func TestRouteFlowComplexCyclicGesture(t *testing.T) {
	fl := complexCyclicGestureFlow()
	g := RouteFlow(fl, flowRouteOptionsFor(fl))
	if len(g.Nodes) != 9 || len(g.Edges) != 18 {
		t.Fatalf("got %d nodes / %d edges, want 9 / 18", len(g.Nodes), len(g.Edges))
	}
	assertFlowGeometryInvariants(t, g)

	// Verify typographic formatting while keeping raw node notes intact.
	cancelling, ok := g.Node("cancelling")
	if !ok {
		t.Fatal("missing cancelling node")
	}
	if cancelling.Note != "left >= min(0.35*W, 140)" {
		t.Errorf("raw cancelling.Note mutated: %q", cancelling.Note)
	}
	if !slicesContains(cancelling.NoteLines, "left ≥ min(0.35*W, 140)") {
		t.Errorf("cancelling.NoteLines = %#v, want single formatted line with ≥", cancelling.NoteLines)
	}
	locked, _ := g.Node("locked")
	if !slicesContains(locked.NoteLines, "max 5 min; warn at 30s") {
		t.Errorf("locked.NoteLines = %#v, want single balanced line", locked.NoteLines)
	}
	send, _ := g.Node("send")
	if send.Note != "Parse -> Build -> Emit" {
		t.Errorf("raw send.Note mutated: %q", send.Note)
	}
	if !slicesContains(send.NoteLines, "Parse → Build → Emit") {
		t.Errorf("send.NoteLines = %#v, want single formatted line with →", send.NoteLines)
	}

	// Verify crossing reduction below unoptimized baseline (31 raw)
	// and verify every remaining crossing receives a jump bridge arc.
	rawCross := countRawOrthoCrossings(g)
	if g.Crossings != rawCross {
		t.Errorf("g.Crossings=%d mismatch rawCross=%d", g.Crossings, rawCross)
	}
	if rawCross >= 31 {
		t.Errorf("expected crossings well below baseline 31, got %d", rawCross)
	}
	if len(g.Jumps) != g.Crossings {
		t.Errorf("expected jump bridge for every crossing: jumps=%d crossings=%d", len(g.Jumps), g.Crossings)
	}
	if len(g.JumpPoints()) != len(g.Jumps) {
		t.Errorf("JumpPoints len=%d mismatch Jumps len=%d", len(g.JumpPoints()), len(g.Jumps))
	}

	// Verify zero collinear overlapping segments between distinct edges.
	for i := range g.Edges {
		for j := i + 1; j < len(g.Edges); j++ {
			if coll := countPolyPairCollinear(g.Edges[i].Points, g.Edges[j].Points); coll > 0 {
				t.Errorf("edges %d (%s->%s) and %d (%s->%s) share %d collinear segments",
					g.Edges[i].Index, g.Edges[i].From, g.Edges[i].To,
					g.Edges[j].Index, g.Edges[j].From, g.Edges[j].To, coll)
			}
		}
	}

	// Verify SVG (light & dark) contains typographic glyphs and cubic bridge curves.
	for _, dark := range []bool{false, true} {
		svg := RoutedGraphToSVG(g, dark, testUIPalette(dark))
		assertValidXML(t, svg)
		if !strings.Contains(svg, "Parse → Build → Emit") {
			t.Errorf("dark=%v SVG missing formatted Parse → Build → Emit", dark)
		}
		if !strings.Contains(svg, "left ≥ min(0.35*W, 140)") {
			t.Errorf("dark=%v SVG missing formatted left ≥ min(0.35*W, 140)", dark)
		}
		if g.Crossings > 0 && !strings.Contains(svg, " C") {
			t.Errorf("dark=%v SVG missing cubic Bezier jump bridge curves", dark)
		}
	}

	// Verify PDF export succeeds with valid xref table.
	pdf, err := RoutedFlowToPDF(g, false, testUIPalette(false))
	if err != nil {
		t.Fatalf("RoutedFlowToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)
	t.Logf("COMPLEX CYCLIC final: size=%.0fx%.0f crossings=%d jumps=%d foreignEdgeLabelHits=%d",
		g.Width, g.Height, g.Crossings, len(g.Jumps), countForeignEdgeLabelHits(g))
}

func TestRouteFlowEcommerce20Nodes30Edges(t *testing.T) {
	fl, opts := ecommerceCheckoutFlow()
	g := RouteFlow(fl, opts)
	if len(g.Nodes) != 20 || len(g.Edges) != 30 {
		t.Fatalf("got %d nodes / %d edges, want 20 / 30", len(g.Nodes), len(g.Edges))
	}
	if len(g.Lanes) != 4 {
		t.Fatalf("got %d swimlanes, want 4", len(g.Lanes))
	}
	assertFlowGeometryInvariants(t, g)

	// Verify every swimlane wraps its member nodes cleanly.
	for _, lane := range g.Lanes {
		lr := FlowRect{X: lane.X, Y: lane.Y, W: lane.W, H: lane.H}
		for _, id := range lane.NodeIDs {
			rn, ok := g.Node(id)
			if !ok {
				t.Errorf("lane %q references missing node %q", lane.Name, id)
				continue
			}
			if !lr.contains(rn.X, rn.Y) || !lr.contains(rn.X+rn.W, rn.Y+rn.H) {
				t.Errorf("node %q %+v escapes lane %q %+v", id, rn.Rect(), lane.Name, lr)
			}
		}
	}

	// Verify typographic symbols across the 20-node flow.
	wantNotes := map[string]string{
		"mfa":       "risk ≥ 0.6",
		"detail":    "SKU → stock",
		"cart":      "qty ≤ 99",
		"promo":     "coupon ≠ expired",
		"quote":     "total ≥ 0",
		"pay_retry": "tries ≤ 3",
		"fulfill":   "pick → pack → ship",
	}
	for id, want := range wantNotes {
		rn, ok := g.Node(id)
		if !ok {
			t.Fatalf("missing node %q", id)
		}
		if !slicesContains(rn.NoteLines, want) {
			t.Errorf("node %q NoteLines = %#v, want %q", id, rn.NoteLines, want)
		}
	}

	rawCross := countRawOrthoCrossings(g)
	if g.Crossings != rawCross {
		t.Errorf("g.Crossings=%d mismatch rawCross=%d", g.Crossings, rawCross)
	}
	if rawCross >= 22 {
		t.Errorf("expected crossings reduced below baseline 22, got %d", rawCross)
	}
	if len(g.Jumps) != g.Crossings {
		t.Errorf("expected jump bridge for every crossing: jumps=%d crossings=%d", len(g.Jumps), g.Crossings)
	}

	for _, dark := range []bool{false, true} {
		svg := RoutedGraphToSVG(g, dark, testUIPalette(dark))
		assertValidXML(t, svg)
		if g.Crossings > 0 && !strings.Contains(svg, " C") {
			t.Errorf("dark=%v SVG missing cubic Bezier jump bridge curves", dark)
		}
	}
	pdf, err := RoutedFlowToPDF(g, false, testUIPalette(false))
	if err != nil {
		t.Fatalf("RoutedFlowToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)
	t.Logf("ECOMMERCE final: size=%.0fx%.0f crossings=%d jumps=%d foreignEdgeLabelHits=%d",
		g.Width, g.Height, g.Crossings, len(g.Jumps), countForeignEdgeLabelHits(g))
}

func TestFormatAndBalancedWrapNoOrphans(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Parse -> Build -> Emit", "Parse → Build → Emit"},
		{"back <- prev", "back ← prev"},
		{"left >= min(0.35*W, 140)", "left ≥ min(0.35*W, 140)"},
		{"tries <= 3", "tries ≤ 3"},
		{"coupon != expired", "coupon ≠ expired"},
	}
	for _, tc := range cases {
		if got := formatFlowDisplayText(tc.in); got != tc.want {
			t.Errorf("formatFlowDisplayText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	forced := []struct {
		text       string
		maxW       float64
		forbidOp   bool
		wantSubstr string
	}{
		{"max 5 min; warn at 30s", 92, true, "warn at 30s"},
		{"Parse → Build → Emit", 74, true, "→ Emit"},
		{"left ≥ min(0.35*W, 140)", 96, false, "min(0.35*W, 140)"},
	}
	for _, tc := range forced {
		lines, _ := wrapExpressionAware(tc.text, tc.maxW, routedNoteFontSize, false)
		if len(lines) < 2 {
			t.Fatalf("expected %q to wrap at maxW=%.0f, got %#v", tc.text, tc.maxW, lines)
		}
		if !slicesContains(lines, tc.wantSubstr) {
			t.Errorf("wrapped %q at %.0f = %#v, expected line %q", tc.text, tc.maxW, lines, tc.wantSubstr)
		}
		for i := 1; i < len(lines); i++ {
			prev := utf8.RuneCountInString(strings.TrimSpace(lines[i-1]))
			cur := utf8.RuneCountInString(strings.TrimSpace(lines[i]))
			if prev >= 10 && cur <= 4 {
				t.Errorf("wrapped %q at %.0f produced orphan %q after %q (%#v)", tc.text, tc.maxW, lines[i], lines[i-1], lines)
			}
			if tc.forbidOp && isBareTrailingOp(lines[i-1]) {
				t.Errorf("wrapped %q at %.0f left bare trailing operator on %q (%#v)", tc.text, tc.maxW, lines[i-1], lines)
			}
		}
	}
}

func TestRouteFlowTopToBottomCrossingsAndJumps(t *testing.T) {
	fl := complexCyclicGestureFlow()
	fl.Direction = flowfile.Down
	g := RouteFlow(fl, FlowRouteOptions{Direction: flowfile.Down})
	assertFlowGeometryInvariants(t, g)
	if len(g.Jumps) != g.Crossings {
		t.Errorf("TB mode: jumps=%d mismatch crossings=%d", len(g.Jumps), g.Crossings)
	}
	svg := RoutedGraphToSVG(g, false, testUIPalette(false))
	assertValidXML(t, svg)
	t.Logf("COMPLEX CYCLIC TB: size=%.0fx%.0f crossings=%d jumps=%d foreignEdgeLabelHits=%d",
		g.Width, g.Height, g.Crossings, len(g.Jumps), countForeignEdgeLabelHits(g))
}
