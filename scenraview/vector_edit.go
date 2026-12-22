package scenraview

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"unicode"
)

const (
	// kappa approximates a quarter-circle with a cubic Bezier: 4*(sqrt(2)-1)/3.
	bezierCircleKappa = 0.5522847498307936
	vecFlattenTol     = 0.25
	vecMaxFlattenDep  = 10
	vecEpsArea        = 1e-6
	vecSnapEps        = 1e-6
)

// VectorPoint is a 2D coordinate in SVG path space.
type VectorPoint struct {
	X, Y float64
}

// VectorCmdKind identifies an absolute drawing command inside a VectorSubpath.
type VectorCmdKind uint8

const (
	VectorLineTo VectorCmdKind = iota + 1
	VectorQuadTo
	VectorCubicTo
)

// VectorCmd is a single segment command inside a VectorSubpath.
// QuadTo uses (X1, Y1) as its control point; CubicTo uses (X1, Y1) and (X2, Y2).
type VectorCmd struct {
	Kind   VectorCmdKind
	X1, Y1 float64
	X2, Y2 float64
	X, Y   float64
}

// VectorSubpath represents one SVG subpath beginning at Start.
type VectorSubpath struct {
	Start  VectorPoint
	Cmds   []VectorCmd
	Closed bool
}

func fmtVecNum(v float64) string {
	r := math.Round(v*10000) / 10000
	if r == 0 {
		r = 0
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// RectPath returns an SVG path for a rectangle, using cubic Bezier corners
// when rx > 0. Returns "" for non-positive dimensions.
func RectPath(x, y, w, h, rx float64) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	maxR := math.Min(w, h) / 2
	if rx < 0 {
		rx = 0
	} else if rx > maxR {
		rx = maxR
	}
	if rx == 0 {
		return fmt.Sprintf("M %s %s L %s %s L %s %s L %s %s Z",
			fmtVecNum(x), fmtVecNum(y),
			fmtVecNum(x+w), fmtVecNum(y),
			fmtVecNum(x+w), fmtVecNum(y+h),
			fmtVecNum(x), fmtVecNum(y+h))
	}
	k := rx * bezierCircleKappa
	sp := VectorSubpath{
		Start:  VectorPoint{X: x + rx, Y: y},
		Closed: true,
		Cmds: []VectorCmd{
			{Kind: VectorLineTo, X: x + w - rx, Y: y},
			{Kind: VectorCubicTo, X1: x + w - rx + k, Y1: y, X2: x + w, Y2: y + rx - k, X: x + w, Y: y + rx},
			{Kind: VectorLineTo, X: x + w, Y: y + h - rx},
			{Kind: VectorCubicTo, X1: x + w, Y1: y + h - rx + k, X2: x + w - rx + k, Y2: y + h, X: x + w - rx, Y: y + h},
			{Kind: VectorLineTo, X: x + rx, Y: y + h},
			{Kind: VectorCubicTo, X1: x + rx - k, Y1: y + h, X2: x, Y2: y + h - rx + k, X: x, Y: y + h - rx},
			{Kind: VectorLineTo, X: x, Y: y + rx},
			{Kind: VectorCubicTo, X1: x, Y1: y + rx - k, X2: x + rx - k, Y2: y, X: x + rx, Y: y},
		},
	}
	return FormatSVGPath([]VectorSubpath{sp})
}

// EllipsePath returns a closed 4-segment cubic Bezier SVG path for an ellipse.
func EllipsePath(cx, cy, rx, ry float64) string {
	if rx <= 0 || ry <= 0 {
		return ""
	}
	kx := rx * bezierCircleKappa
	ky := ry * bezierCircleKappa
	sp := VectorSubpath{
		Start:  VectorPoint{X: cx, Y: cy - ry},
		Closed: true,
		Cmds: []VectorCmd{
			{Kind: VectorCubicTo, X1: cx + kx, Y1: cy - ry, X2: cx + rx, Y2: cy - ky, X: cx + rx, Y: cy},
			{Kind: VectorCubicTo, X1: cx + rx, Y1: cy + ky, X2: cx + kx, Y2: cy + ry, X: cx, Y: cy + ry},
			{Kind: VectorCubicTo, X1: cx - kx, Y1: cy + ry, X2: cx - rx, Y2: cy + ky, X: cx - rx, Y: cy},
			{Kind: VectorCubicTo, X1: cx - rx, Y1: cy - ky, X2: cx - kx, Y2: cy - ry, X: cx, Y: cy - ry},
		},
	}
	return FormatSVGPath([]VectorSubpath{sp})
}

// LinePath returns an open SVG path from (x1, y1) to (x2, y2).
func LinePath(x1, y1, x2, y2 float64) string {
	return fmt.Sprintf("M %s %s L %s %s", fmtVecNum(x1), fmtVecNum(y1), fmtVecNum(x2), fmtVecNum(y2))
}

// PolygonPath returns a closed SVG path for a regular polygon centered at (cx, cy).
func PolygonPath(cx, cy, r float64, sides int) string {
	if r <= 0 || sides < 3 {
		return ""
	}
	pts := make([][2]float64, sides)
	for i := 0; i < sides; i++ {
		ang := -math.Pi/2 + 2*math.Pi*float64(i)/float64(sides)
		pts[i] = [2]float64{cx + r*math.Cos(ang), cy + r*math.Sin(ang)}
	}
	return PolylinePath(pts, true)
}

// StarPath returns a closed SVG path for a star centered at (cx, cy).
func StarPath(cx, cy, outerR, innerR float64, points int) string {
	if outerR <= 0 || innerR < 0 || points < 2 {
		return ""
	}
	total := points * 2
	pts := make([][2]float64, total)
	for i := 0; i < total; i++ {
		r := outerR
		if i%2 == 1 {
			r = innerR
		}
		ang := -math.Pi/2 + 2*math.Pi*float64(i)/float64(total)
		pts[i] = [2]float64{cx + r*math.Cos(ang), cy + r*math.Sin(ang)}
	}
	return PolylinePath(pts, true)
}

// PolylinePath encodes pts as an SVG path, appending Z when closed is true.
func PolylinePath(pts [][2]float64, closed bool) string {
	if len(pts) == 0 {
		return ""
	}
	cmds := make([]VectorCmd, 0, len(pts)-1)
	for _, p := range pts[1:] {
		cmds = append(cmds, VectorCmd{Kind: VectorLineTo, X: p[0], Y: p[1]})
	}
	return FormatSVGPath([]VectorSubpath{{
		Start:  VectorPoint{X: pts[0][0], Y: pts[0][1]},
		Cmds:   cmds,
		Closed: closed,
	}})
}

// WrapSVGElement wraps pathD inside a standalone <svg> element string ready for
// insertion into a .scenra svg block.
func WrapSVGElement(pathD string, w, h float64, fill, stroke string, strokeW float64) string {
	if fill == "" {
		fill = "none"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s">`,
		fmtVecNum(w), fmtVecNum(h), fmtVecNum(w), fmtVecNum(h))
	fmt.Fprintf(&b, `<path d="%s" fill="%s"`, html.EscapeString(pathD), html.EscapeString(fill))
	if stroke != "" && stroke != "none" && strokeW > 0 {
		fmt.Fprintf(&b, ` stroke="%s" stroke-width="%s"`, html.EscapeString(stroke), fmtVecNum(strokeW))
	}
	b.WriteString(`/></svg>`)
	return b.String()
}

// ParseSVGPath parses SVG path data supporting M/m, L/l, H/h, V/v, Q/q, C/c,
// and Z/z into absolute VectorSubpath entries.
func ParseSVGPath(d string) ([]VectorSubpath, error) {
	sc := svgPathScanner{s: d}
	var out []VectorSubpath
	var cur VectorPoint
	var active *VectorSubpath
	var cmd byte

	flush := func() {
		if active != nil {
			out = append(out, *active)
			active = nil
		}
	}
	ensureActive := func() *VectorSubpath {
		if active == nil {
			active = &VectorSubpath{Start: cur}
		}
		return active
	}

	for {
		sc.skipSep()
		if sc.eof() {
			break
		}
		ch := sc.peek()
		if isASCIIAlpha(ch) {
			cmd = ch
			sc.pos++
		} else if cmd == 0 {
			return nil, fmt.Errorf("svg path: expected command at offset %d", sc.pos)
		}

		switch cmd {
		case 'M', 'm':
			x, err := sc.readNumber()
			if err != nil {
				return nil, fmt.Errorf("svg path: %c x: %w", cmd, err)
			}
			y, err := sc.readNumber()
			if err != nil {
				return nil, fmt.Errorf("svg path: %c y: %w", cmd, err)
			}
			flush()
			if cmd == 'm' {
				cur = VectorPoint{X: cur.X + x, Y: cur.Y + y}
				cmd = 'l'
			} else {
				cur = VectorPoint{X: x, Y: y}
				cmd = 'L'
			}
			active = &VectorSubpath{Start: cur}
		case 'L', 'l':
			x, err := sc.readNumber()
			if err != nil {
				return nil, fmt.Errorf("svg path: %c x: %w", cmd, err)
			}
			y, err := sc.readNumber()
			if err != nil {
				return nil, fmt.Errorf("svg path: %c y: %w", cmd, err)
			}
			if cmd == 'l' {
				cur = VectorPoint{X: cur.X + x, Y: cur.Y + y}
			} else {
				cur = VectorPoint{X: x, Y: y}
			}
			sp := ensureActive()
			sp.Cmds = append(sp.Cmds, VectorCmd{Kind: VectorLineTo, X: cur.X, Y: cur.Y})
		case 'H', 'h':
			x, err := sc.readNumber()
			if err != nil {
				return nil, fmt.Errorf("svg path: %c x: %w", cmd, err)
			}
			if cmd == 'h' {
				cur.X += x
			} else {
				cur.X = x
			}
			sp := ensureActive()
			sp.Cmds = append(sp.Cmds, VectorCmd{Kind: VectorLineTo, X: cur.X, Y: cur.Y})
		case 'V', 'v':
			y, err := sc.readNumber()
			if err != nil {
				return nil, fmt.Errorf("svg path: %c y: %w", cmd, err)
			}
			if cmd == 'v' {
				cur.Y += y
			} else {
				cur.Y = y
			}
			sp := ensureActive()
			sp.Cmds = append(sp.Cmds, VectorCmd{Kind: VectorLineTo, X: cur.X, Y: cur.Y})
		case 'Q', 'q':
			nums, err := sc.readNumbers(4)
			if err != nil {
				return nil, fmt.Errorf("svg path: %c: %w", cmd, err)
			}
			x1, y1, x, y := nums[0], nums[1], nums[2], nums[3]
			if cmd == 'q' {
				x1 += cur.X
				y1 += cur.Y
				x += cur.X
				y += cur.Y
			}
			cur = VectorPoint{X: x, Y: y}
			sp := ensureActive()
			sp.Cmds = append(sp.Cmds, VectorCmd{Kind: VectorQuadTo, X1: x1, Y1: y1, X: x, Y: y})
		case 'C', 'c':
			nums, err := sc.readNumbers(6)
			if err != nil {
				return nil, fmt.Errorf("svg path: %c: %w", cmd, err)
			}
			x1, y1, x2, y2, x, y := nums[0], nums[1], nums[2], nums[3], nums[4], nums[5]
			if cmd == 'c' {
				x1 += cur.X
				y1 += cur.Y
				x2 += cur.X
				y2 += cur.Y
				x += cur.X
				y += cur.Y
			}
			cur = VectorPoint{X: x, Y: y}
			sp := ensureActive()
			sp.Cmds = append(sp.Cmds, VectorCmd{Kind: VectorCubicTo, X1: x1, Y1: y1, X2: x2, Y2: y2, X: x, Y: y})
		case 'Z', 'z':
			sp := ensureActive()
			sp.Closed = true
			cur = sp.Start
			flush()
			cmd = 0
		default:
			return nil, fmt.Errorf("svg path: unsupported command %q at offset %d", cmd, sc.pos)
		}
	}
	flush()
	return out, nil
}

// FormatSVGPath serializes subpaths as canonical absolute SVG path commands.
func FormatSVGPath(subpaths []VectorSubpath) string {
	if len(subpaths) == 0 {
		return ""
	}
	var b strings.Builder
	for i, sp := range subpaths {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "M %s %s", fmtVecNum(sp.Start.X), fmtVecNum(sp.Start.Y))
		for _, c := range sp.Cmds {
			switch c.Kind {
			case VectorLineTo:
				fmt.Fprintf(&b, " L %s %s", fmtVecNum(c.X), fmtVecNum(c.Y))
			case VectorQuadTo:
				fmt.Fprintf(&b, " Q %s %s %s %s", fmtVecNum(c.X1), fmtVecNum(c.Y1), fmtVecNum(c.X), fmtVecNum(c.Y))
			case VectorCubicTo:
				fmt.Fprintf(&b, " C %s %s %s %s %s %s",
					fmtVecNum(c.X1), fmtVecNum(c.Y1),
					fmtVecNum(c.X2), fmtVecNum(c.Y2),
					fmtVecNum(c.X), fmtVecNum(c.Y))
			}
		}
		if sp.Closed {
			b.WriteString(" Z")
		}
	}
	return b.String()
}

type svgPathScanner struct {
	s   string
	pos int
}

func (sc *svgPathScanner) eof() bool  { return sc.pos >= len(sc.s) }
func (sc *svgPathScanner) peek() byte { return sc.s[sc.pos] }

func (sc *svgPathScanner) skipSep() {
	for sc.pos < len(sc.s) {
		ch := sc.s[sc.pos]
		if ch == ',' || unicode.IsSpace(rune(ch)) {
			sc.pos++
			continue
		}
		break
	}
}

func (sc *svgPathScanner) readNumbers(n int) ([]float64, error) {
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		v, err := sc.readNumber()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (sc *svgPathScanner) readNumber() (float64, error) {
	sc.skipSep()
	if sc.eof() {
		return 0, fmt.Errorf("unexpected end of path")
	}
	start := sc.pos
	if ch := sc.s[sc.pos]; ch == '+' || ch == '-' {
		sc.pos++
	}
	hasDigits := false
	for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
		hasDigits = true
		sc.pos++
	}
	if sc.pos < len(sc.s) && sc.s[sc.pos] == '.' {
		sc.pos++
		for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
			hasDigits = true
			sc.pos++
		}
	}
	if !hasDigits {
		return 0, fmt.Errorf("invalid number at offset %d", start)
	}
	if sc.pos < len(sc.s) && (sc.s[sc.pos] == 'e' || sc.s[sc.pos] == 'E') {
		expPos := sc.pos
		sc.pos++
		if sc.pos < len(sc.s) && (sc.s[sc.pos] == '+' || sc.s[sc.pos] == '-') {
			sc.pos++
		}
		expDigits := false
		for sc.pos < len(sc.s) && sc.s[sc.pos] >= '0' && sc.s[sc.pos] <= '9' {
			expDigits = true
			sc.pos++
		}
		if !expDigits {
			sc.pos = expPos
		}
	}
	v, err := strconv.ParseFloat(sc.s[start:sc.pos], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid number %q", sc.s[start:sc.pos])
	}
	return v, nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

type boolOpKind uint8

const (
	boolOpUnite boolOpKind = iota + 1
	boolOpSubtract
	boolOpIntersect
	boolOpExclude
)

func (op boolOpKind) includes(inA, inB bool) bool {
	switch op {
	case boolOpUnite:
		return inA || inB
	case boolOpSubtract:
		return inA && !inB
	case boolOpIntersect:
		return inA && inB
	case boolOpExclude:
		return inA != inB
	default:
		return false
	}
}

// BoolUnite returns the SVG path representing the union of pathA and pathB.
// Open subpaths are auto-closed and winding is normalized before evaluation.
func BoolUnite(pathA, pathB string) (string, error) {
	return evalBoolOp(pathA, pathB, boolOpUnite)
}

// BoolSubtract returns the SVG path representing pathA minus pathB.
// Open subpaths are auto-closed and winding is normalized before evaluation.
func BoolSubtract(pathA, pathB string) (string, error) {
	return evalBoolOp(pathA, pathB, boolOpSubtract)
}

// BoolIntersect returns the SVG path representing the intersection of pathA and pathB.
// Open subpaths are auto-closed and winding is normalized before evaluation.
func BoolIntersect(pathA, pathB string) (string, error) {
	return evalBoolOp(pathA, pathB, boolOpIntersect)
}

// BoolExclude returns the SVG path representing the symmetric difference (XOR) of pathA and pathB.
// Open subpaths are auto-closed and winding is normalized before evaluation.
func BoolExclude(pathA, pathB string) (string, error) {
	return evalBoolOp(pathA, pathB, boolOpExclude)
}

func evalBoolOp(pathA, pathB string, op boolOpKind) (string, error) {
	ringsA, err := prepareNormalizedRings(pathA)
	if err != nil {
		return "", fmt.Errorf("path A: %w", err)
	}
	ringsB, err := prepareNormalizedRings(pathB)
	if err != nil {
		return "", fmt.Errorf("path B: %w", err)
	}

	// Build a shared vertex pool so split endpoints and containment tests share
	// exact coordinates.
	pool := newVecPool(vecSnapEps)
	snapRings := func(rings [][]VectorPoint) [][]VectorPoint {
		out := make([][]VectorPoint, 0, len(rings))
		for _, ring := range rings {
			snapped := make([]VectorPoint, 0, len(ring))
			for _, pt := range ring {
				id := pool.intern(pt)
				p := pool.pts[id]
				if len(snapped) == 0 || vecDist(snapped[len(snapped)-1], p) > vecSnapEps {
					snapped = append(snapped, p)
				}
			}
			for len(snapped) > 1 && vecDist(snapped[0], snapped[len(snapped)-1]) <= vecSnapEps {
				snapped = snapped[:len(snapped)-1]
			}
			if len(snapped) >= 3 && math.Abs(polygonSignedArea(snapped)) > vecEpsArea {
				out = append(out, snapped)
			}
		}
		return out
	}
	ringsA = snapRings(ringsA)
	ringsB = snapRings(ringsB)

	if len(ringsA) == 0 && len(ringsB) == 0 {
		return "", nil
	}

	type rawSeg struct {
		a, b VectorPoint
	}
	var allSegs []rawSeg
	addRingSegs := func(rings [][]VectorPoint) {
		for _, ring := range rings {
			n := len(ring)
			for i := 0; i < n; i++ {
				p0, p1 := ring[i], ring[(i+1)%n]
				if vecDist(p0, p1) > vecSnapEps {
					allSegs = append(allSegs, rawSeg{a: p0, b: p1})
				}
			}
		}
	}
	addRingSegs(ringsA)
	addRingSegs(ringsB)
	if len(allSegs) == 0 {
		return "", nil
	}

	// Split every segment against every other segment (including self-intersections
	// and collinear overlaps).
	splits := make([][]float64, len(allSegs))
	for i := range allSegs {
		splits[i] = []float64{0, 1}
	}
	for i := 0; i < len(allSegs); i++ {
		s1 := allSegs[i]
		minX1, maxX1 := math.Min(s1.a.X, s1.b.X)-vecSnapEps, math.Max(s1.a.X, s1.b.X)+vecSnapEps
		minY1, maxY1 := math.Min(s1.a.Y, s1.b.Y)-vecSnapEps, math.Max(s1.a.Y, s1.b.Y)+vecSnapEps
		for j := i + 1; j < len(allSegs); j++ {
			s2 := allSegs[j]
			if math.Max(s2.a.X, s2.b.X) < minX1 || math.Min(s2.a.X, s2.b.X) > maxX1 ||
				math.Max(s2.a.Y, s2.b.Y) < minY1 || math.Min(s2.a.Y, s2.b.Y) > maxY1 {
				continue
			}
			ts1, ts2 := segmentSplitParams(s1.a, s1.b, s2.a, s2.b)
			if len(ts1) > 0 {
				splits[i] = append(splits[i], ts1...)
			}
			if len(ts2) > 0 {
				splits[j] = append(splits[j], ts2...)
			}
		}
	}

	type elemEdge struct {
		from, to int
		a, b     VectorPoint
	}
	type undirKey struct {
		u, v int
	}
	seenUndir := make(map[undirKey]bool, len(allSegs)*2)
	var elemEdges []elemEdge
	for i, seg := range allSegs {
		ts := sortUniqueFloats(splits[i], 1e-9)
		for k := 0; k < len(ts)-1; k++ {
			p0 := vecLerp(seg.a, seg.b, ts[k])
			p1 := vecLerp(seg.a, seg.b, ts[k+1])
			u := pool.intern(p0)
			v := pool.intern(p1)
			if u == v {
				continue
			}
			ku, kv := u, v
			if ku > kv {
				ku, kv = kv, ku
			}
			key := undirKey{ku, kv}
			if seenUndir[key] {
				continue
			}
			seenUndir[key] = true
			elemEdges = append(elemEdges, elemEdge{
				from: u,
				to:   v,
				a:    pool.pts[u],
				b:    pool.pts[v],
			})
		}
	}

	// Classify each elementary edge by probing left and right faces strictly inside
	// their adjacent cells.
	type dirEdge struct {
		from, to int
	}
	seenDir := make(map[dirEdge]bool)
	var kept []dirEdge
	for idx, e := range elemEdges {
		dx := e.b.X - e.a.X
		dy := e.b.Y - e.a.Y
		segLen := math.Hypot(dx, dy)
		if segLen <= vecSnapEps {
			continue
		}
		mid := VectorPoint{X: (e.a.X + e.b.X) / 2, Y: (e.a.Y + e.b.Y) / 2}
		minDist := segLen
		for j, other := range elemEdges {
			if j == idx {
				continue
			}
			d := pointToSegmentDist(mid, other.a, other.b)
			if d > 1e-7 && d < minDist {
				minDist = d
			}
		}
		delta := math.Min(1e-3, 0.25*minDist)
		if delta <= 1e-8 {
			continue
		}
		nx := -dy / segLen
		ny := dx / segLen
		leftPt := VectorPoint{X: mid.X + delta*nx, Y: mid.Y + delta*ny}
		rightPt := VectorPoint{X: mid.X - delta*nx, Y: mid.Y - delta*ny}

		leftRes := op.includes(pointInShape(leftPt, ringsA), pointInShape(leftPt, ringsB))
		rightRes := op.includes(pointInShape(rightPt, ringsA), pointInShape(rightPt, ringsB))
		if leftRes == rightRes {
			continue
		}
		de := dirEdge{from: e.from, to: e.to}
		if !leftRes && rightRes {
			de = dirEdge{from: e.to, to: e.from}
		}
		if !seenDir[de] {
			seenDir[de] = true
			kept = append(kept, de)
		}
	}
	if len(kept) == 0 {
		return "", nil
	}

	// Stitch directed boundary edges into closed loops, resolving pinch vertices
	// by turning sharply left (smallest CW angle from the incoming backtrack vector).
	outMap := make(map[int][]int)
	for i, e := range kept {
		outMap[e.from] = append(outMap[e.from], i)
	}
	used := make([]bool, len(kept))
	var loops [][]VectorPoint
	for startIdx := range kept {
		if used[startIdx] {
			continue
		}
		var ring []VectorPoint
		curIdx := startIdx
		guard := len(kept) + 2
		for step := 0; step < guard; step++ {
			e := kept[curIdx]
			used[curIdx] = true
			ring = append(ring, pool.pts[e.from])
			if e.to == kept[startIdx].from {
				break
			}
			cands := outMap[e.to]
			nextIdx := -1
			bestAngle := math.Inf(1)
			inFrom := pool.pts[e.from]
			pivot := pool.pts[e.to]
			backAng := math.Atan2(inFrom.Y-pivot.Y, inFrom.X-pivot.X)
			for _, ci := range cands {
				if used[ci] {
					continue
				}
				toPt := pool.pts[kept[ci].to]
				outAng := math.Atan2(toPt.Y-pivot.Y, toPt.X-pivot.X)
				cw := backAng - outAng
				for cw <= 0 {
					cw += 2 * math.Pi
				}
				for cw > 2*math.Pi {
					cw -= 2 * math.Pi
				}
				if cw < bestAngle {
					bestAngle = cw
					nextIdx = ci
				}
			}
			if nextIdx < 0 {
				break
			}
			curIdx = nextIdx
		}
		simplified := simplifyClosedRing(ring)
		if len(simplified) >= 3 && math.Abs(polygonSignedArea(simplified)) > vecEpsArea {
			loops = append(loops, simplified)
		}
	}
	if len(loops) == 0 {
		return "", nil
	}

	subpaths := make([]VectorSubpath, 0, len(loops))
	for _, loop := range loops {
		cmds := make([]VectorCmd, 0, len(loop)-1)
		for _, pt := range loop[1:] {
			cmds = append(cmds, VectorCmd{Kind: VectorLineTo, X: pt.X, Y: pt.Y})
		}
		subpaths = append(subpaths, VectorSubpath{
			Start:  loop[0],
			Cmds:   cmds,
			Closed: true,
		})
	}
	return FormatSVGPath(subpaths), nil
}

// prepareNormalizedRings parses d, flattens curves, auto-closes open subpaths
// with >= 3 vertices, and normalizes winding (outer rings positive signed area,
// hole rings negative signed area).
func prepareNormalizedRings(d string) ([][]VectorPoint, error) {
	if strings.TrimSpace(d) == "" {
		return nil, nil
	}
	subpaths, err := ParseSVGPath(d)
	if err != nil {
		return nil, err
	}
	var rings [][]VectorPoint
	for _, sp := range subpaths {
		// Auto-close open subpaths before boolean ops to avoid broken open contours.
		sp.Closed = true
		pts := flattenSubpath(sp, vecFlattenTol)
		pts = simplifyClosedRing(pts)
		if len(pts) < 3 || math.Abs(polygonSignedArea(pts)) <= vecEpsArea {
			continue
		}
		rings = append(rings, pts)
	}
	if len(rings) == 0 {
		return nil, nil
	}

	// Normalize winding by containment parity so mixed CW/CCW inputs behave
	// consistently while preserving explicit holes.
	for i := range rings {
		probe := rings[i][0]
		depth := 0
		for j := range rings {
			if i == j {
				continue
			}
			if pointInRing(probe, rings[j]) && math.Abs(polygonSignedArea(rings[j])) > math.Abs(polygonSignedArea(rings[i])) {
				depth++
			}
		}
		area := polygonSignedArea(rings[i])
		if depth%2 == 0 && area < 0 {
			reversePoints(rings[i])
		} else if depth%2 == 1 && area > 0 {
			reversePoints(rings[i])
		}
	}
	return rings, nil
}

func reversePoints(pts []VectorPoint) {
	for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
		pts[i], pts[j] = pts[j], pts[i]
	}
}

func flattenSubpath(sp VectorSubpath, tol float64) []VectorPoint {
	pts := []VectorPoint{sp.Start}
	cur := sp.Start
	appendPt := func(p VectorPoint) {
		if vecDist(pts[len(pts)-1], p) > 1e-9 {
			pts = append(pts, p)
		}
	}
	for _, cmd := range sp.Cmds {
		switch cmd.Kind {
		case VectorLineTo:
			p := VectorPoint{X: cmd.X, Y: cmd.Y}
			appendPt(p)
			cur = p
		case VectorQuadTo:
			c := VectorPoint{X: cmd.X1, Y: cmd.Y1}
			end := VectorPoint{X: cmd.X, Y: cmd.Y}
			flattenQuad(cur, c, end, tol, 0, appendPt)
			cur = end
		case VectorCubicTo:
			c1 := VectorPoint{X: cmd.X1, Y: cmd.Y1}
			c2 := VectorPoint{X: cmd.X2, Y: cmd.Y2}
			end := VectorPoint{X: cmd.X, Y: cmd.Y}
			flattenCubic(cur, c1, c2, end, tol, 0, appendPt)
			cur = end
		}
	}
	if sp.Closed {
		for len(pts) > 1 && vecDist(pts[0], pts[len(pts)-1]) <= 1e-9 {
			pts = pts[:len(pts)-1]
		}
	}
	return pts
}

func flattenQuad(p0, p1, p2 VectorPoint, tol float64, depth int, emit func(VectorPoint)) {
	if depth >= vecMaxFlattenDep || pointToSegmentDist(p1, p0, p2) <= tol {
		emit(p2)
		return
	}
	p01 := vecMid(p0, p1)
	p12 := vecMid(p1, p2)
	p012 := vecMid(p01, p12)
	flattenQuad(p0, p01, p012, tol, depth+1, emit)
	flattenQuad(p012, p12, p2, tol, depth+1, emit)
}

func flattenCubic(p0, p1, p2, p3 VectorPoint, tol float64, depth int, emit func(VectorPoint)) {
	d1 := pointToSegmentDist(p1, p0, p3)
	d2 := pointToSegmentDist(p2, p0, p3)
	if depth >= vecMaxFlattenDep || math.Max(d1, d2) <= tol {
		emit(p3)
		return
	}
	p01 := vecMid(p0, p1)
	p12 := vecMid(p1, p2)
	p23 := vecMid(p2, p3)
	p012 := vecMid(p01, p12)
	p123 := vecMid(p12, p23)
	p0123 := vecMid(p012, p123)
	flattenCubic(p0, p01, p012, p0123, tol, depth+1, emit)
	flattenCubic(p0123, p123, p23, p3, tol, depth+1, emit)
}

func simplifyClosedRing(pts []VectorPoint) []VectorPoint {
	if len(pts) < 3 {
		return nil
	}
	out := make([]VectorPoint, 0, len(pts))
	for _, p := range pts {
		if len(out) == 0 || vecDist(out[len(out)-1], p) > vecSnapEps {
			out = append(out, p)
		}
	}
	for len(out) > 1 && vecDist(out[0], out[len(out)-1]) <= vecSnapEps {
		out = out[:len(out)-1]
	}
	changed := true
	for changed && len(out) >= 3 {
		changed = false
		next := make([]VectorPoint, 0, len(out))
		n := len(out)
		for i := 0; i < n; i++ {
			prev := out[(i+n-1)%n]
			cur := out[i]
			nxt := out[(i+1)%n]
			v1x, v1y := cur.X-prev.X, cur.Y-prev.Y
			v2x, v2y := nxt.X-cur.X, nxt.Y-cur.Y
			l1 := math.Hypot(v1x, v1y)
			l2 := math.Hypot(v2x, v2y)
			cross := math.Abs(v1x*v2y - v1y*v2x)
			dot := v1x*v2x + v1y*v2y
			if l1 > 0 && l2 > 0 && cross <= 1e-6*l1*l2 && dot > 0 {
				changed = true
				continue
			}
			next = append(next, cur)
		}
		out = next
	}
	return out
}

// polygonSignedArea returns the shoelace signed area of ring.
func polygonSignedArea(ring []VectorPoint) float64 {
	n := len(ring)
	if n < 3 {
		return 0
	}
	sum := 0.0
	for i := 0; i < n; i++ {
		a, b := ring[i], ring[(i+1)%n]
		sum += a.X*b.Y - b.X*a.Y
	}
	return 0.5 * sum
}

// pathShapeArea computes the net area of normalized SVG path subpaths (outer minus holes).
func pathShapeArea(d string) (float64, error) {
	rings, err := prepareNormalizedRings(d)
	if err != nil {
		return 0, err
	}
	total := 0.0
	for _, r := range rings {
		total += polygonSignedArea(r)
	}
	return total, nil
}

// pointInShape reports whether p lies inside rings under the nonzero winding rule.
func pointInShape(p VectorPoint, rings [][]VectorPoint) bool {
	if len(rings) == 0 {
		return false
	}
	winding := 0
	for _, ring := range rings {
		winding += ringWinding(p, ring)
	}
	return winding != 0
}

func pointInRing(p VectorPoint, ring []VectorPoint) bool {
	return ringWinding(p, ring) != 0
}

// ringWinding computes Dan Sunday's exact winding number of ring around p.
func ringWinding(p VectorPoint, ring []VectorPoint) int {
	n := len(ring)
	if n < 3 {
		return 0
	}
	wn := 0
	for i := 0; i < n; i++ {
		a, b := ring[i], ring[(i+1)%n]
		if a.Y <= p.Y {
			if b.Y > p.Y && vecCross(a, b, p) > 0 {
				wn++
			}
		} else {
			if b.Y <= p.Y && vecCross(a, b, p) < 0 {
				wn--
			}
		}
	}
	return wn
}

func vecCross(o, a, b VectorPoint) float64 {
	return (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X)
}

func vecDist(a, b VectorPoint) float64 {
	return math.Hypot(b.X-a.X, b.Y-a.Y)
}

func vecMid(a, b VectorPoint) VectorPoint {
	return VectorPoint{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}
}

func vecLerp(a, b VectorPoint, t float64) VectorPoint {
	return VectorPoint{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
}

func pointToSegmentDist(p, a, b VectorPoint) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	lenSq := dx*dx + dy*dy
	if lenSq <= 1e-18 {
		return vecDist(p, a)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return vecDist(p, VectorPoint{X: a.X + t*dx, Y: a.Y + t*dy})
}

func segmentSplitParams(a, b, c, d VectorPoint) ([]float64, []float64) {
	d1x, d1y := b.X-a.X, b.Y-a.Y
	d2x, d2y := d.X-c.X, d.Y-c.Y
	len1 := math.Hypot(d1x, d1y)
	len2 := math.Hypot(d2x, d2y)
	if len1 <= vecSnapEps || len2 <= vecSnapEps {
		return nil, nil
	}
	denom := d1x*d2y - d1y*d2x
	if math.Abs(denom) > 1e-10*math.Max(1, len1*len2) {
		t := ((c.X-a.X)*d2y - (c.Y-a.Y)*d2x) / denom
		u := ((c.X-a.X)*d1y - (c.Y-a.Y)*d1x) / denom
		if t >= -1e-9 && t <= 1+1e-9 && u >= -1e-9 && u <= 1+1e-9 {
			t = math.Max(0, math.Min(1, t))
			u = math.Max(0, math.Min(1, u))
			var ts1, ts2 []float64
			if t > 1e-9 && t < 1-1e-9 {
				ts1 = append(ts1, t)
			}
			if u > 1e-9 && u < 1-1e-9 {
				ts2 = append(ts2, u)
			}
			return ts1, ts2
		}
		return nil, nil
	}
	// Parallel or collinear: project opposing endpoints when on the same line.
	colTol := vecSnapEps * 0.5
	var ts1, ts2 []float64
	if pointToSegmentDist(c, a, b) <= colTol {
		if t := ((c.X-a.X)*d1x + (c.Y-a.Y)*d1y) / (len1 * len1); t > 1e-9 && t < 1-1e-9 {
			ts1 = append(ts1, t)
		}
	}
	if pointToSegmentDist(d, a, b) <= colTol {
		if t := ((d.X-a.X)*d1x + (d.Y-a.Y)*d1y) / (len1 * len1); t > 1e-9 && t < 1-1e-9 {
			ts1 = append(ts1, t)
		}
	}
	if pointToSegmentDist(a, c, d) <= colTol {
		if u := ((a.X-c.X)*d2x + (a.Y-c.Y)*d2y) / (len2 * len2); u > 1e-9 && u < 1-1e-9 {
			ts2 = append(ts2, u)
		}
	}
	if pointToSegmentDist(b, c, d) <= colTol {
		if u := ((b.X-c.X)*d2x + (b.Y-c.Y)*d2y) / (len2 * len2); u > 1e-9 && u < 1-1e-9 {
			ts2 = append(ts2, u)
		}
	}
	return ts1, ts2
}

func sortUniqueFloats(vals []float64, eps float64) []float64 {
	if len(vals) <= 1 {
		return vals
	}
	// Insertion sort keeps allocation zero for the common 2..4 element case.
	for i := 1; i < len(vals); i++ {
		v := vals[i]
		j := i - 1
		for j >= 0 && vals[j] > v {
			vals[j+1] = vals[j]
			j--
		}
		vals[j+1] = v
	}
	out := vals[:1]
	for _, v := range vals[1:] {
		if v-out[len(out)-1] > eps {
			out = append(out, v)
		}
	}
	return out
}

type vecCell struct{ cx, cy int64 }

type vecPool struct {
	eps      float64
	cellSize float64
	pts      []VectorPoint
	grid     map[vecCell][]int
}

func newVecPool(eps float64) *vecPool {
	return &vecPool{
		eps:      eps,
		cellSize: eps * 100,
		grid:     map[vecCell][]int{},
	}
}

func (p *vecPool) intern(pt VectorPoint) int {
	cx := int64(math.Floor(pt.X / p.cellSize))
	cy := int64(math.Floor(pt.Y / p.cellSize))
	for dy := int64(-1); dy <= 1; dy++ {
		for dx := int64(-1); dx <= 1; dx++ {
			for _, id := range p.grid[vecCell{cx + dx, cy + dy}] {
				if vecDist(p.pts[id], pt) <= p.eps {
					return id
				}
			}
		}
	}
	id := len(p.pts)
	p.pts = append(p.pts, pt)
	key := vecCell{cx, cy}
	p.grid[key] = append(p.grid[key], id)
	return id
}
