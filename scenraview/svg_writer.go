package scenraview

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// DrawingToSVG renders a recorded core.Drawing into a deterministic, standalone
// SVG 1.1/2 document with sorted element attributes and properly escaped XML.
// When bg is non-nil and non-transparent, a background rect fills the canvas.
// It never mutates any NSGo global state.
//
// All 42 core.DrawKind ops in nsgo@v0.7.0 are handled; GPU-only DrawShader and
// non-rectangular DrawVertices triangle meshes are skipped gracefully.
type svgGroupSpan struct {
	start int
	end   int
	id    string
	name  string
}

func DrawingToSVG(d *core.Drawing, width, height float64, bg *core.Color) string {
	return DrawingWithGroupsToSVG(d, width, height, bg, nil)
}

// DrawingWithGroupsToSVG renders a recorded core.Drawing into a standalone SVG
// document wrapping op ranges in semantic, nested <g id="..." data-name="...">
// groups so exported SVGs remain cleanly structured and editable.
func DrawingWithGroupsToSVG(d *core.Drawing, width, height float64, bg *core.Color, groups []svgGroupSpan) string {
	if width <= 0 || math.IsNaN(width) || math.IsInf(width, 0) {
		width = 1
	}
	if height <= 0 || math.IsNaN(height) || math.IsInf(height, 0) {
		height = 1
	}
	wStr := svgFmtFloat(width)
	hStr := svgFmtFloat(height)

	var body strings.Builder
	if bg != nil && *bg != core.Transparent && (*bg)&0xff != 0 {
		body.WriteString(svgElem("rect", [][2]string{
			{"fill", colorFormatCSS(*bg)},
			{"height", hStr},
			{"width", wStr},
			{"x", "0"},
			{"y", "0"},
		}, true))
	}

	if d != nil && len(d.Ops) > 0 {
		w := newSVGDrawingWriter(d, width, height, bg)
		w.groups = normalizeSVGGroupSpans(groups, len(d.Ops))
		w.walk()
		body.WriteString(w.body.String())

		var out strings.Builder
		out.WriteString(`<svg xmlns="http://www.w3.org/2000/svg"`)
		out.WriteString(svgSortedAttrs([][2]string{
			{"height", hStr},
			{"viewBox", "0 0 " + wStr + " " + hStr},
			{"width", wStr},
		}))
		out.WriteByte('>')
		if w.defs.Len() > 0 {
			out.WriteString("<defs>")
			out.WriteString(w.defs.String())
			out.WriteString("</defs>")
		}
		out.WriteString(body.String())
		out.WriteString("</svg>")
		return out.String()
	}

	var out strings.Builder
	out.WriteString(`<svg xmlns="http://www.w3.org/2000/svg"`)
	out.WriteString(svgSortedAttrs([][2]string{
		{"height", hStr},
		{"viewBox", "0 0 " + wStr + " " + hStr},
		{"width", wStr},
	}))
	out.WriteByte('>')
	out.WriteString(body.String())
	out.WriteString("</svg>")
	return out.String()
}

func normalizeSVGGroupSpans(groups []svgGroupSpan, totalOps int) []svgGroupSpan {
	if len(groups) == 0 || totalOps <= 0 {
		return nil
	}
	out := make([]svgGroupSpan, 0, len(groups))
	for _, g := range groups {
		if g.id == "" || g.end < g.start || g.start >= totalOps {
			continue
		}
		if g.start < 0 {
			g.start = 0
		}
		if g.end >= totalOps {
			g.end = totalOps - 1
		}
		out = append(out, g)
	}
	slices.SortStableFunc(out, func(a, b svgGroupSpan) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return b.end - a.end
	})
	return out
}

type svgShadowState struct {
	color core.Color
	dx    float32
	dy    float32
	blur  float32
}

func (s svgShadowState) active() bool {
	return s.color != 0 && s.color != core.Transparent && (s.color&0xff) != 0
}

type svgPathSegment struct {
	op  core.DrawOp
	ctm svgMatrix
}

type svgWriterState struct {
	ctm          svgMatrix
	fillColor    core.Color
	fillGrad     *core.CanvasGradient
	strokeColor  core.Color
	strokeGrad   *core.CanvasGradient
	alpha        float64
	lineWidth    float32
	lineCap      core.LineCap
	lineJoin     core.LineJoin
	miterLimit   float32
	dash         []float32
	dashOffset   float32
	composite    core.CompositeOp
	shadow       svgShadowState
	clips        []string
	textAlign    core.TextAlign
	textBaseline core.TextBaseline
}

func (s svgWriterState) clone() svgWriterState {
	cp := s
	if len(s.dash) > 0 {
		cp.dash = append([]float32(nil), s.dash...)
	}
	if len(s.clips) > 0 {
		cp.clips = append([]string(nil), s.clips...)
	}
	return cp
}

type svgDrawingWriter struct {
	d         *core.Drawing
	width     float64
	height    float64
	bg        *core.Color
	defs      strings.Builder
	body      strings.Builder
	state     svgWriterState
	stack     []svgWriterState
	curPath   []svgPathSegment
	nextClip  int
	nextGrad  int
	nextMask  int
	nextFilt  int
	gradCache map[*core.CanvasGradient]string
	filtCache map[svgShadowState]string
	groups    []svgGroupSpan
}

func newSVGDrawingWriter(d *core.Drawing, width, height float64, bg *core.Color) *svgDrawingWriter {
	return &svgDrawingWriter{
		d:      d,
		width:  width,
		height: height,
		bg:     bg,
		state: svgWriterState{
			ctm:          svgIdentity,
			fillColor:    core.RGB(0x000000),
			strokeColor:  core.RGB(0x000000),
			alpha:        1,
			lineWidth:    1,
			lineCap:      core.CapButt,
			lineJoin:     core.JoinMiter,
			miterLimit:   10,
			textAlign:    core.TextAlignStart,
			textBaseline: core.BaselineAlphabetic,
		},
		gradCache: map[*core.CanvasGradient]string{},
		filtCache: map[svgShadowState]string{},
	}
}

func (w *svgDrawingWriter) walk() {
	spanIdx := 0
	var openStack []svgGroupSpan
	for i := range w.d.Ops {
		for spanIdx < len(w.groups) && w.groups[spanIdx].start == i {
			g := w.groups[spanIdx]
			spanIdx++
			if len(openStack) > 0 && g.end > openStack[len(openStack)-1].end {
				// Defensive clamp so overlapping spans can never break XML nesting.
				g.end = openStack[len(openStack)-1].end
			}
			attrs := [][2]string{{"id", g.id}}
			if g.name != "" {
				attrs = append(attrs, [2]string{"data-name", g.name})
			}
			w.body.WriteString("<g" + svgSortedAttrs(attrs) + ">")
			openStack = append(openStack, g)
		}
		op := w.d.Ops[i]
		switch op.Kind {
		case core.DrawSave:
			w.stack = append(w.stack, w.state.clone())
		case core.DrawRestore:
			if len(w.stack) > 0 {
				w.state = w.stack[len(w.stack)-1]
				w.stack = w.stack[:len(w.stack)-1]
			}
		case core.DrawTranslate:
			w.state.ctm = w.state.ctm.mul(svgMatrix{a: 1, d: 1, e: float64(op.X), f: float64(op.Y)})
		case core.DrawScale:
			w.state.ctm = w.state.ctm.mul(svgMatrix{a: float64(op.X), d: float64(op.Y)})
		case core.DrawRotate:
			sn, cs := math.Sincos(float64(op.A))
			w.state.ctm = w.state.ctm.mul(svgMatrix{a: cs, b: sn, c: -sn, d: cs})
		case core.DrawTransform:
			w.state.ctm = w.state.ctm.mul(svgMatrix{
				a: float64(op.X1), b: float64(op.Y1),
				c: float64(op.X2), d: float64(op.Y2),
				e: float64(op.X), f: float64(op.Y),
			})
		case core.DrawSetTransform:
			w.state.ctm = svgMatrix{
				a: float64(op.X1), b: float64(op.Y1),
				c: float64(op.X2), d: float64(op.Y2),
				e: float64(op.X), f: float64(op.Y),
			}
		case core.DrawBeginPath:
			w.curPath = w.curPath[:0]
		case core.DrawMoveTo, core.DrawLineTo, core.DrawQuadTo, core.DrawCubicTo,
			core.DrawArc, core.DrawRect, core.DrawRoundRect, core.DrawEllipse, core.DrawClosePath:
			w.curPath = append(w.curPath, svgPathSegment{op: op, ctm: w.state.ctm})
		case core.DrawClip:
			w.emitClip(op.EvenOdd)
		case core.DrawFillColor:
			w.state.fillColor = op.Color
			w.state.fillGrad = nil
		case core.DrawStrokeColor:
			w.state.strokeColor = op.Color
			w.state.strokeGrad = nil
		case core.DrawFillGradient:
			w.state.fillGrad = op.Gradient
		case core.DrawStrokeGradient:
			w.state.strokeGrad = op.Gradient
		case core.DrawLineWidth:
			w.state.lineWidth = op.W
		case core.DrawLineCap:
			w.state.lineCap = op.Cap
		case core.DrawLineJoin:
			w.state.lineJoin = op.Join
		case core.DrawMiterLimit:
			if op.W > 0 {
				w.state.miterLimit = op.W
			}
		case core.DrawLineDash:
			if op.Dash == nil || len(*op.Dash) == 0 {
				w.state.dash = nil
			} else {
				w.state.dash = append([]float32(nil), []float32(*op.Dash)...)
			}
		case core.DrawLineDashOffset:
			w.state.dashOffset = op.W
		case core.DrawAlpha:
			// Per Canvas2D and nsgo driver semantics, DrawAlpha replaces global alpha.
			w.state.alpha = svgClamp01(float64(op.A))
		case core.DrawComposite:
			w.state.composite = op.Composite
		case core.DrawShadow:
			w.state.shadow = svgShadowState{color: op.Color, dx: op.X, dy: op.Y, blur: op.R}
		case core.DrawTextAlign:
			w.state.textAlign = op.TextAlign
		case core.DrawTextBaseline:
			w.state.textBaseline = op.TextBaseline
		case core.DrawFill:
			w.emitFill(op.EvenOdd)
		case core.DrawStroke:
			w.emitStroke()
		case core.DrawFillText:
			w.emitText(op, false)
		case core.DrawStrokeText:
			w.emitText(op, true)
		case core.DrawImage:
			w.emitImage(op, w.d.Image(&op))
		case core.DrawAtlas:
			w.emitAtlas(op)
		case core.DrawVertices:
			if rectOp, ok := w.d.ImageRect(&op); ok {
				w.emitImage(rectOp, w.d.Image(&rectOp))
			}
		case core.DrawClear:
			w.emitClear(op)
		case core.DrawShader:
			// GPU shader programs have no pure-SVG vector representation.
		}
		for len(openStack) > 0 && openStack[len(openStack)-1].end <= i {
			w.body.WriteString("</g>")
			openStack = openStack[:len(openStack)-1]
		}
	}
	for len(openStack) > 0 {
		w.body.WriteString("</g>")
		openStack = openStack[:len(openStack)-1]
	}
}

func (w *svgDrawingWriter) wrapEffects(elem string) string {
	out := elem
	if style := svgBlendStyle(w.state.composite); style != "" {
		out = `<g` + svgSortedAttrs([][2]string{{"style", style}}) + `>` + out + `</g>`
	}
	if w.state.shadow.active() {
		id := w.registerFilter(w.state.shadow)
		out = `<g` + svgSortedAttrs([][2]string{{"filter", "url(#" + id + ")"}}) + `>` + out + `</g>`
	}
	for i := len(w.state.clips) - 1; i >= 0; i-- {
		out = `<g` + svgSortedAttrs([][2]string{{"clip-path", "url(#" + w.state.clips[i] + ")"}}) + `>` + out + `</g>`
	}
	return out
}

func (w *svgDrawingWriter) buildPathGeometry(segs []svgPathSegment) (tag string, attrs [][2]string, pathCTM svgMatrix, ok bool) {
	if len(segs) == 0 {
		return "", nil, svgIdentity, false
	}
	uniform := true
	firstCTM := segs[0].ctm
	for _, s := range segs[1:] {
		if s.ctm != firstCTM {
			uniform = false
			break
		}
	}
	if uniform && len(segs) == 1 {
		op := segs[0].op
		switch op.Kind {
		case core.DrawRect:
			if op.W < 0 || op.H < 0 {
				break
			}
			return "rect", [][2]string{
				{"height", svgFmtFloat(float64(op.H))},
				{"width", svgFmtFloat(float64(op.W))},
				{"x", svgFmtFloat(float64(op.X))},
				{"y", svgFmtFloat(float64(op.Y))},
			}, firstCTM, true
		case core.DrawRoundRect:
			if op.W < 0 || op.H < 0 {
				break
			}
			r := math.Max(0, math.Min(float64(op.R), math.Min(float64(op.W)/2, float64(op.H)/2)))
			a := [][2]string{
				{"height", svgFmtFloat(float64(op.H))},
				{"width", svgFmtFloat(float64(op.W))},
				{"x", svgFmtFloat(float64(op.X))},
				{"y", svgFmtFloat(float64(op.Y))},
			}
			if r > 0 {
				rs := svgFmtFloat(r)
				a = append(a, [2]string{"rx", rs}, [2]string{"ry", rs})
			}
			return "rect", a, firstCTM, true
		case core.DrawEllipse:
			if op.R <= 0 || op.RY <= 0 {
				return "", nil, svgIdentity, false
			}
			return "ellipse", [][2]string{
				{"cx", svgFmtFloat(float64(op.X))},
				{"cy", svgFmtFloat(float64(op.Y))},
				{"rx", svgFmtFloat(float64(op.R))},
				{"ry", svgFmtFloat(float64(op.RY))},
			}, firstCTM, true
		}
	}
	if uniform {
		d := svgWriterPathData(segs, svgIdentity, false)
		if d == "" {
			return "", nil, svgIdentity, false
		}
		return "path", [][2]string{{"d", d}}, firstCTM, true
	}
	d := svgWriterPathData(segs, svgIdentity, true)
	if d == "" {
		return "", nil, svgIdentity, false
	}
	return "path", [][2]string{{"d", d}}, svgIdentity, true
}

func (w *svgDrawingWriter) emitClip(evenOdd bool) {
	tag, attrs, ctm, ok := w.buildPathGeometry(w.curPath)
	if !ok {
		return
	}
	if !ctm.isIdentity() {
		attrs = append(attrs, [2]string{"transform", svgFormatMatrix(ctm)})
	}
	if evenOdd {
		attrs = append(attrs, [2]string{"clip-rule", "evenodd"})
	}
	w.nextClip++
	id := "clip-" + strconv.Itoa(w.nextClip)
	w.defs.WriteString(`<clipPath`)
	w.defs.WriteString(svgSortedAttrs([][2]string{
		{"clipPathUnits", "userSpaceOnUse"},
		{"id", id},
	}))
	w.defs.WriteByte('>')
	w.defs.WriteString(svgElem(tag, attrs, true))
	w.defs.WriteString(`</clipPath>`)
	w.state.clips = append(w.state.clips, id)
}

func (w *svgDrawingWriter) emitFill(evenOdd bool) {
	if len(w.curPath) == 0 {
		return
	}
	if w.state.fillGrad != nil && w.state.fillGrad.Conic {
		w.emitConicFill(w.state.fillGrad, evenOdd)
		return
	}
	tag, attrs, ctm, ok := w.buildPathGeometry(w.curPath)
	if !ok {
		return
	}
	fillPaint, fillAlpha := w.resolveFillPaint()
	if fillPaint == "" {
		return
	}
	attrs = append(attrs, [2]string{"fill", fillPaint})
	if evenOdd {
		attrs = append(attrs, [2]string{"fill-rule", "evenodd"})
	}
	if fillAlpha < 0.9999 {
		attrs = append(attrs, [2]string{"fill-opacity", svgFmtFloat(fillAlpha)})
	}
	if !ctm.isIdentity() {
		attrs = append(attrs, [2]string{"transform", svgFormatMatrix(ctm)})
	}
	w.body.WriteString(w.wrapEffects(svgElem(tag, attrs, true)))
}

func (w *svgDrawingWriter) emitConicFill(g *core.CanvasGradient, evenOdd bool) {
	if len(g.Stops) == 0 {
		return
	}
	tag, clipAttrs, ctm, ok := w.buildPathGeometry(w.curPath)
	if !ok {
		return
	}
	if !ctm.isIdentity() {
		clipAttrs = append(clipAttrs, [2]string{"transform", svgFormatMatrix(ctm)})
	}
	if evenOdd {
		clipAttrs = append(clipAttrs, [2]string{"clip-rule", "evenodd"})
	}
	w.nextClip++
	clipID := "clip-" + strconv.Itoa(w.nextClip)
	w.defs.WriteString(`<clipPath`)
	w.defs.WriteString(svgSortedAttrs([][2]string{{"clipPathUnits", "userSpaceOnUse"}, {"id", clipID}}))
	w.defs.WriteByte('>')
	w.defs.WriteString(svgElem(tag, clipAttrs, true))
	w.defs.WriteString(`</clipPath>`)

	radius := math.Hypot(w.width, w.height) * 2
	if radius < 16 {
		radius = 16
	}
	const wedges = 72
	cx, cy := float64(g.X1), float64(g.Y1)
	var inner strings.Builder
	for i := range wedges {
		t0 := float64(i) / wedges
		t1 := float64(i+1) / wedges
		a0 := float64(g.Angle) + t0*2*math.Pi
		a1 := float64(g.Angle) + t1*2*math.Pi
		x0, y0 := cx+radius*math.Cos(a0), cy+radius*math.Sin(a0)
		x1, y1 := cx+radius*math.Cos(a1), cy+radius*math.Sin(a1)
		c := g.At((t0 + t1) / 2)
		if c == 0 || c == core.Transparent || (c&0xff) == 0 {
			continue
		}
		d := fmt.Sprintf("M%s %s L%s %s L%s %s Z",
			svgFmtFloat(cx), svgFmtFloat(cy),
			svgFmtFloat(x0), svgFmtFloat(y0),
			svgFmtFloat(x1), svgFmtFloat(y1))
		inner.WriteString(svgElem("path", [][2]string{
			{"d", d},
			{"fill", colorFormatCSS(c)},
			{"stroke", colorFormatCSS(c)},
			{"stroke-width", "0.5"},
		}, true))
	}
	gm := g.Matrix()
	gMat := svgMatrix{
		a: float64(gm[0]), b: float64(gm[1]),
		c: float64(gm[2]), d: float64(gm[3]),
		e: float64(gm[4]), f: float64(gm[5]),
	}
	full := w.state.ctm.mul(gMat)
	gAttrs := [][2]string{}
	if !full.isIdentity() {
		gAttrs = append(gAttrs, [2]string{"transform", svgFormatMatrix(full)})
	}
	content := `<g` + svgSortedAttrs(gAttrs) + `>` + inner.String() + `</g>`
	if w.state.alpha < 0.9999 {
		content = `<g` + svgSortedAttrs([][2]string{{"opacity", svgFmtFloat(w.state.alpha)}}) + `>` + content + `</g>`
	}
	clipped := `<g` + svgSortedAttrs([][2]string{{"clip-path", "url(#" + clipID + ")"}}) + `>` + content + `</g>`
	w.body.WriteString(w.wrapEffects(clipped))
}

func (w *svgDrawingWriter) emitStroke() {
	tag, attrs, ctm, ok := w.buildPathGeometry(w.curPath)
	if !ok {
		return
	}
	attrs = append(attrs, [2]string{"fill", "none"})
	attrs = append(attrs, w.strokeAttrs()...)
	if !ctm.isIdentity() {
		attrs = append(attrs, [2]string{"transform", svgFormatMatrix(ctm)})
	}
	w.body.WriteString(w.wrapEffects(svgElem(tag, attrs, true)))
}

func (w *svgDrawingWriter) strokeAttrs() [][2]string {
	paint, strokeAlpha := w.resolveStrokePaint()
	if paint == "" {
		paint = "none"
	}
	attrs := [][2]string{
		{"stroke", paint},
		{"stroke-width", svgFmtFloat(float64(w.state.lineWidth))},
	}
	switch w.state.lineCap {
	case core.CapRound:
		attrs = append(attrs, [2]string{"stroke-linecap", "round"})
	case core.CapSquare:
		attrs = append(attrs, [2]string{"stroke-linecap", "square"})
	}
	switch w.state.lineJoin {
	case core.JoinRound:
		attrs = append(attrs, [2]string{"stroke-linejoin", "round"})
	case core.JoinBevel:
		attrs = append(attrs, [2]string{"stroke-linejoin", "bevel"})
	default:
		if w.state.miterLimit > 0 && w.state.miterLimit != 4 {
			attrs = append(attrs, [2]string{"stroke-miterlimit", svgFmtFloat(float64(w.state.miterLimit))})
		}
	}
	if len(w.state.dash) > 0 {
		var db strings.Builder
		for i, v := range w.state.dash {
			if i > 0 {
				db.WriteByte(' ')
			}
			db.WriteString(svgFmtFloat(float64(v)))
		}
		attrs = append(attrs, [2]string{"stroke-dasharray", db.String()})
	}
	if w.state.dashOffset != 0 {
		attrs = append(attrs, [2]string{"stroke-dashoffset", svgFmtFloat(float64(w.state.dashOffset))})
	}
	if strokeAlpha < 0.9999 {
		attrs = append(attrs, [2]string{"stroke-opacity", svgFmtFloat(strokeAlpha)})
	}
	return attrs
}

func (w *svgDrawingWriter) resolveFillPaint() (string, float64) {
	if w.state.fillGrad != nil && len(w.state.fillGrad.Stops) > 0 {
		if w.state.fillGrad.Conic {
			return svgRGBHex(w.state.fillGrad.Stops[0].Color), w.state.alpha
		}
		return "url(#" + w.registerGradient(w.state.fillGrad) + ")", w.state.alpha
	}
	c := w.state.fillColor
	if c == 0 || c == core.Transparent || (c&0xff) == 0 {
		return "none", w.state.alpha
	}
	return svgRGBHex(c), svgClamp01(float64(c&0xff) / 255 * w.state.alpha)
}

func (w *svgDrawingWriter) resolveStrokePaint() (string, float64) {
	if w.state.strokeGrad != nil && len(w.state.strokeGrad.Stops) > 0 {
		if w.state.strokeGrad.Conic {
			return svgRGBHex(w.state.strokeGrad.Stops[0].Color), w.state.alpha
		}
		return "url(#" + w.registerGradient(w.state.strokeGrad) + ")", w.state.alpha
	}
	c := w.state.strokeColor
	if c == 0 || c == core.Transparent || (c&0xff) == 0 {
		return "none", w.state.alpha
	}
	return svgRGBHex(c), svgClamp01(float64(c&0xff) / 255 * w.state.alpha)
}

func (w *svgDrawingWriter) registerGradient(g *core.CanvasGradient) string {
	if id, ok := w.gradCache[g]; ok {
		return id
	}
	w.nextGrad++
	id := "grad-" + strconv.Itoa(w.nextGrad)
	w.gradCache[g] = id

	spread := ""
	switch g.Spread {
	case core.SpreadReflect:
		spread = "reflect"
	case core.SpreadRepeat:
		spread = "repeat"
	}
	gm := g.Matrix()
	gMat := svgMatrix{
		a: float64(gm[0]), b: float64(gm[1]),
		c: float64(gm[2]), d: float64(gm[3]),
		e: float64(gm[4]), f: float64(gm[5]),
	}
	var attrs [][2]string
	tag := "linearGradient"
	if g.Radial {
		tag = "radialGradient"
		attrs = [][2]string{
			{"cx", svgFmtFloat(float64(g.X2))},
			{"cy", svgFmtFloat(float64(g.Y2))},
			{"fr", svgFmtFloat(float64(max(0, g.R1)))},
			{"fx", svgFmtFloat(float64(g.X1))},
			{"fy", svgFmtFloat(float64(g.Y1))},
			{"gradientUnits", "userSpaceOnUse"},
			{"id", id},
			{"r", svgFmtFloat(float64(max(0, g.R2)))},
		}
	} else {
		attrs = [][2]string{
			{"gradientUnits", "userSpaceOnUse"},
			{"id", id},
			{"x1", svgFmtFloat(float64(g.X1))},
			{"x2", svgFmtFloat(float64(g.X2))},
			{"y1", svgFmtFloat(float64(g.Y1))},
			{"y2", svgFmtFloat(float64(g.Y2))},
		}
	}
	if spread != "" {
		attrs = append(attrs, [2]string{"spreadMethod", spread})
	}
	if !gMat.isIdentity() {
		attrs = append(attrs, [2]string{"gradientTransform", svgFormatMatrix(gMat)})
	}
	w.defs.WriteByte('<')
	w.defs.WriteString(tag)
	w.defs.WriteString(svgSortedAttrs(attrs))
	w.defs.WriteByte('>')
	for _, st := range g.Stops {
		sa := [][2]string{
			{"offset", svgFmtFloat(svgClamp01(float64(st.Offset)))},
			{"stop-color", svgRGBHex(st.Color)},
		}
		if a := float64(st.Color&0xff) / 255; a < 0.9999 {
			sa = append(sa, [2]string{"stop-opacity", svgFmtFloat(a)})
		}
		w.defs.WriteString(svgElem("stop", sa, true))
	}
	w.defs.WriteString("</" + tag + ">")
	return id
}

func (w *svgDrawingWriter) registerFilter(s svgShadowState) string {
	if id, ok := w.filtCache[s]; ok {
		return id
	}
	w.nextFilt++
	id := "shadow-" + strconv.Itoa(w.nextFilt)
	w.filtCache[s] = id

	stdDev := float64(max(0, s.blur)) / 2
	opacity := svgClamp01(float64(s.color&0xff) / 255)
	w.defs.WriteString(`<filter`)
	w.defs.WriteString(svgSortedAttrs([][2]string{
		{"height", "400%"},
		{"id", id},
		{"width", "400%"},
		{"x", "-150%"},
		{"y", "-150%"},
	}))
	w.defs.WriteByte('>')
	w.defs.WriteString(svgElem("feGaussianBlur", [][2]string{
		{"in", "SourceAlpha"},
		{"result", "blur"},
		{"stdDeviation", svgFmtFloat(stdDev)},
	}, true))
	w.defs.WriteString(svgElem("feOffset", [][2]string{
		{"dx", svgFmtFloat(float64(s.dx))},
		{"dy", svgFmtFloat(float64(s.dy))},
		{"in", "blur"},
		{"result", "offset"},
	}, true))
	w.defs.WriteString(svgElem("feFlood", [][2]string{
		{"flood-color", svgRGBHex(s.color)},
		{"flood-opacity", svgFmtFloat(opacity)},
		{"result", "color"},
	}, true))
	w.defs.WriteString(svgElem("feComposite", [][2]string{
		{"in", "color"},
		{"in2", "offset"},
		{"operator", "in"},
		{"result", "shadow"},
	}, true))
	w.defs.WriteString(`<feMerge>`)
	w.defs.WriteString(svgElem("feMergeNode", [][2]string{{"in", "shadow"}}, true))
	w.defs.WriteString(svgElem("feMergeNode", [][2]string{{"in", "SourceGraphic"}}, true))
	w.defs.WriteString(`</feMerge></filter>`)
	return id
}

func (w *svgDrawingWriter) emitText(op core.DrawOp, stroke bool) {
	if op.Text == "" {
		return
	}
	// op.X1 and op.Y1 already encode TextAlign and TextBaseline shifts from the
	// NSGo recorder, so text-anchor must remain unset (start) to avoid double shifts.
	size := float64(op.Font.Size)
	if size <= 0 {
		size = 14
	}
	attrs := [][2]string{
		{"font-family", svgFontFamily(op.Font.Family)},
		{"font-size", svgFmtFloat(size)},
		{"x", svgFmtFloat(float64(op.X + op.X1))},
		{"xml:space", "preserve"},
		{"y", svgFmtFloat(float64(op.Y + op.Y1))},
	}
	if op.Font.Weight != 0 && op.Font.Weight != core.FontWeightNormal {
		attrs = append(attrs, [2]string{"font-weight", strconv.Itoa(int(op.Font.Weight))})
	}
	if op.Font.Italic {
		attrs = append(attrs, [2]string{"font-style", "italic"})
	}
	if op.Font.Variant&core.FontSmallCaps != 0 {
		attrs = append(attrs, [2]string{"font-variant", "small-caps"})
	}
	if fvn := svgFontVariantNumeric(op.Font.Variant); fvn != "" {
		attrs = append(attrs, [2]string{"font-variant-numeric", fvn})
	}
	if stroke {
		attrs = append(attrs, [2]string{"fill", "none"})
		attrs = append(attrs, w.strokeAttrs()...)
	} else {
		paint, alpha := w.resolveFillPaint()
		attrs = append(attrs, [2]string{"fill", paint})
		if alpha < 0.9999 {
			attrs = append(attrs, [2]string{"fill-opacity", svgFmtFloat(alpha)})
		}
	}
	if !w.state.ctm.isIdentity() {
		attrs = append(attrs, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
	}
	elem := `<text` + svgSortedAttrs(attrs) + `>` + svgEscapeAttr(op.Text) + `</text>`
	w.body.WriteString(w.wrapEffects(elem))
}

func (w *svgDrawingWriter) emitImage(op core.DrawOp, src *core.ImageSource) {
	if src == nil {
		return
	}
	dx, dy := float64(op.X), float64(op.Y)
	dw, dh := float64(op.W), float64(op.H)
	if dw <= 0 || dh <= 0 {
		if src.Size.Width > 0 && src.Size.Height > 0 {
			dw, dh = float64(src.Size.Width), float64(src.Size.Height)
		} else if src.Pixels != nil && !src.Pixels.Bounds().Empty() {
			dw, dh = float64(src.Pixels.Bounds().Dx()), float64(src.Pixels.Bounds().Dy())
		} else if src.Offscreen != nil && src.Offscreen.Size.Width > 0 && src.Offscreen.Size.Height > 0 {
			dw, dh = float64(src.Offscreen.Size.Width), float64(src.Offscreen.Size.Height)
		}
	}
	if dw <= 0 || dh <= 0 {
		return
	}

	if src.Offscreen != nil && src.Offscreen.Drawing != nil {
		ow, oh := float64(src.Offscreen.Size.Width), float64(src.Offscreen.Size.Height)
		if ow <= 0 || oh <= 0 {
			ow, oh = dw, dh
		}
		vb := fmt.Sprintf("0 0 %s %s", svgFmtFloat(ow), svgFmtFloat(oh))
		if op.X2 > 0 && op.Y2 > 0 {
			vb = fmt.Sprintf("%s %s %s %s",
				svgFmtFloat(float64(op.X1)), svgFmtFloat(float64(op.Y1)),
				svgFmtFloat(float64(op.X2)), svgFmtFloat(float64(op.Y2)))
		}
		nested := DrawingToSVG(src.Offscreen.Drawing, ow, oh, nil)
		// Extract inner content so nested <defs> keep valid IDs inside outer SVG via data URI.
		href := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(nested))
		attrs := [][2]string{
			{"height", svgFmtFloat(dh)},
			{"href", href},
			{"preserveAspectRatio", "none"},
			{"width", svgFmtFloat(dw)},
			{"x", svgFmtFloat(dx)},
			{"y", svgFmtFloat(dy)},
		}
		if w.state.alpha < 0.9999 {
			attrs = append(attrs, [2]string{"opacity", svgFmtFloat(w.state.alpha)})
		}
		if !w.state.ctm.isIdentity() {
			attrs = append(attrs, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
		}
		if op.X2 > 0 && op.Y2 > 0 {
			wrapped := `<svg` + svgSortedAttrs([][2]string{
				{"height", svgFmtFloat(dh)},
				{"viewBox", vb},
				{"width", svgFmtFloat(dw)},
				{"x", svgFmtFloat(dx)},
				{"y", svgFmtFloat(dy)},
			}) + `>` + svgElem("image", [][2]string{
				{"height", svgFmtFloat(oh)},
				{"href", href},
				{"preserveAspectRatio", "none"},
				{"width", svgFmtFloat(ow)},
				{"x", "0"},
				{"y", "0"},
			}, true) + `</svg>`
			if !w.state.ctm.isIdentity() || w.state.alpha < 0.9999 {
				ga := [][2]string{}
				if w.state.alpha < 0.9999 {
					ga = append(ga, [2]string{"opacity", svgFmtFloat(w.state.alpha)})
				}
				if !w.state.ctm.isIdentity() {
					ga = append(ga, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
				}
				wrapped = `<g` + svgSortedAttrs(ga) + `>` + wrapped + `</g>`
			}
			w.body.WriteString(w.wrapEffects(wrapped))
			return
		}
		w.body.WriteString(w.wrapEffects(svgElem("image", attrs, true)))
		return
	}

	href, natW, natH := svgEncodeImageHref(src, op.Tinted, op.Color)
	if href == "" {
		return
	}
	if op.X2 > 0 && op.Y2 > 0 && natW > 0 && natH > 0 {
		sx, sy, sw, sh := float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2)
		inner := svgElem("image", [][2]string{
			{"height", svgFmtFloat(natH)},
			{"href", href},
			{"preserveAspectRatio", "none"},
			{"width", svgFmtFloat(natW)},
			{"x", "0"},
			{"y", "0"},
		}, true)
		svgWrap := `<svg` + svgSortedAttrs([][2]string{
			{"height", svgFmtFloat(dh)},
			{"preserveAspectRatio", "none"},
			{"viewBox", fmt.Sprintf("%s %s %s %s", svgFmtFloat(sx), svgFmtFloat(sy), svgFmtFloat(sw), svgFmtFloat(sh))},
			{"width", svgFmtFloat(dw)},
			{"x", svgFmtFloat(dx)},
			{"y", svgFmtFloat(dy)},
		}) + `>` + inner + `</svg>`
		ga := [][2]string{}
		if w.state.alpha < 0.9999 {
			ga = append(ga, [2]string{"opacity", svgFmtFloat(w.state.alpha)})
		}
		if op.Sampling == core.ImageSamplingNearest {
			ga = append(ga, [2]string{"image-rendering", "pixelated"})
		}
		if !w.state.ctm.isIdentity() {
			ga = append(ga, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
		}
		if len(ga) > 0 {
			svgWrap = `<g` + svgSortedAttrs(ga) + `>` + svgWrap + `</g>`
		}
		w.body.WriteString(w.wrapEffects(svgWrap))
		return
	}

	attrs := [][2]string{
		{"height", svgFmtFloat(dh)},
		{"href", href},
		{"preserveAspectRatio", "none"},
		{"width", svgFmtFloat(dw)},
		{"x", svgFmtFloat(dx)},
		{"y", svgFmtFloat(dy)},
	}
	if w.state.alpha < 0.9999 {
		attrs = append(attrs, [2]string{"opacity", svgFmtFloat(w.state.alpha)})
	}
	if op.Sampling == core.ImageSamplingNearest {
		attrs = append(attrs, [2]string{"image-rendering", "pixelated"})
	}
	if !w.state.ctm.isIdentity() {
		attrs = append(attrs, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
	}
	w.body.WriteString(w.wrapEffects(svgElem("image", attrs, true)))
}

func (w *svgDrawingWriter) emitAtlas(op core.DrawOp) {
	src := w.d.Image(&op)
	if src == nil {
		return
	}
	sprites := w.d.AtlasSprites(&op)
	for _, sp := range sprites {
		saved := w.state.clone()
		t := sp.Transform
		w.state.ctm = w.state.ctm.mul(svgMatrix{
			a: float64(t.A), b: float64(t.B),
			c: float64(t.C), d: float64(t.D),
			e: float64(t.TX), f: float64(t.TY),
		})
		tinted := false
		tintColor := sp.Color
		if tintColor != 0 && tintColor != core.RGB(0xffffff) {
			tinted = true
			w.state.alpha = svgClamp01(w.state.alpha * float64(tintColor&0xff) / 255)
		}
		tileOp := core.DrawOp{
			Kind:       core.DrawImage,
			ImageIndex: op.ImageIndex,
			Sampling:   op.Sampling,
			X:          0,
			Y:          0,
			W:          float32(sp.Rect.Size.Width),
			H:          float32(sp.Rect.Size.Height),
			X1:         float32(sp.Rect.Origin.X),
			Y1:         float32(sp.Rect.Origin.Y),
			X2:         float32(sp.Rect.Size.Width),
			Y2:         float32(sp.Rect.Size.Height),
			Tinted:     tinted,
			Color:      tintColor,
		}
		w.emitImage(tileOp, src)
		w.state = saved
	}
}

func (w *svgDrawingWriter) emitClear(op core.DrawOp) {
	x, y, cw, ch := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
	if cw <= 0 || ch <= 0 {
		return
	}
	full := w.state.ctm.isIdentity() && len(w.state.clips) == 0 && x <= 0 && y <= 0 && x+cw >= w.width && y+ch >= w.height
	if full {
		w.body.Reset()
		return
	}
	if w.bg != nil && (*w.bg)&0xff == 0xff {
		attrs := [][2]string{
			{"fill", svgRGBHex(*w.bg)},
			{"height", svgFmtFloat(ch)},
			{"width", svgFmtFloat(cw)},
			{"x", svgFmtFloat(x)},
			{"y", svgFmtFloat(y)},
		}
		if !w.state.ctm.isIdentity() {
			attrs = append(attrs, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
		}
		w.body.WriteString(w.wrapEffects(svgElem("rect", attrs, true)))
		return
	}
	if w.body.Len() == 0 {
		return
	}
	w.nextMask++
	id := "clear-" + strconv.Itoa(w.nextMask)
	cutAttrs := [][2]string{
		{"fill", "#000000"},
		{"height", svgFmtFloat(ch)},
		{"width", svgFmtFloat(cw)},
		{"x", svgFmtFloat(x)},
		{"y", svgFmtFloat(y)},
	}
	if !w.state.ctm.isIdentity() {
		cutAttrs = append(cutAttrs, [2]string{"transform", svgFormatMatrix(w.state.ctm)})
	}
	w.defs.WriteString(`<mask`)
	w.defs.WriteString(svgSortedAttrs([][2]string{
		{"height", svgFmtFloat(w.height)},
		{"id", id},
		{"maskUnits", "userSpaceOnUse"},
		{"width", svgFmtFloat(w.width)},
		{"x", "0"},
		{"y", "0"},
	}))
	w.defs.WriteByte('>')
	w.defs.WriteString(svgElem("rect", [][2]string{
		{"fill", "#ffffff"},
		{"height", svgFmtFloat(w.height)},
		{"width", svgFmtFloat(w.width)},
		{"x", "0"},
		{"y", "0"},
	}, true))
	w.defs.WriteString(svgElem("rect", cutAttrs, true))
	w.defs.WriteString(`</mask>`)
	prev := w.body.String()
	w.body.Reset()
	w.body.WriteString(`<g` + svgSortedAttrs([][2]string{{"mask", "url(#" + id + ")"}}) + `>` + prev + `</g>`)
}

func svgEncodeImageHref(src *core.ImageSource, tinted bool, tint core.Color) (href string, natW, natH float64) {
	if src == nil {
		return "", 0, 0
	}
	if len(src.Data) > 0 {
		mime := svgDetectImageMIME(src.Data)
		if src.Size.Width > 0 && src.Size.Height > 0 {
			natW, natH = float64(src.Size.Width), float64(src.Size.Height)
		} else if cfg, _, err := image.DecodeConfig(bytes.NewReader(src.Data)); err == nil {
			natW, natH = float64(cfg.Width), float64(cfg.Height)
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(src.Data), natW, natH
	}
	if src.Pixels != nil && !src.Pixels.Bounds().Empty() {
		px := src.Pixels
		if tinted && tint != 0 && tint != core.RGB(0xffffff) {
			px = tintRGBA(px, tint)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, px); err != nil {
			return "", 0, 0
		}
		natW, natH = float64(px.Bounds().Dx()), float64(px.Bounds().Dy())
		if src.Size.Width > 0 && src.Size.Height > 0 {
			natW, natH = float64(src.Size.Width), float64(src.Size.Height)
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), natW, natH
	}
	if src.URI != "" {
		return src.URI, float64(src.Size.Width), float64(src.Size.Height)
	}
	return "", 0, 0
}

func tintRGBA(src *image.RGBA, tint core.Color) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	tr := uint32(tint >> 24 & 0xff)
	tg := uint32(tint >> 16 & 0xff)
	tb := uint32(tint >> 8 & 0xff)
	ta := uint32(tint & 0xff)
	for y := range b.Dy() {
		sOff := y * src.Stride
		dOff := y * dst.Stride
		for x := range b.Dx() {
			r := uint32(src.Pix[sOff+x*4+0])
			g := uint32(src.Pix[sOff+x*4+1])
			bl := uint32(src.Pix[sOff+x*4+2])
			a := uint32(src.Pix[sOff+x*4+3])
			dst.Pix[dOff+x*4+0] = uint8((r*tr*ta + 32512) / 65025)
			dst.Pix[dOff+x*4+1] = uint8((g*tg*ta + 32512) / 65025)
			dst.Pix[dOff+x*4+2] = uint8((bl*tb*ta + 32512) / 65025)
			dst.Pix[dOff+x*4+3] = uint8((a*ta + 127) / 255)
		}
	}
	return dst
}

func svgDetectImageMIME(data []byte) string {
	switch {
	case len(data) >= 8 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G':
		return "image/png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif"
	case isRawSVGString(string(data[:min(len(data), 64)])):
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

func svgWriterPathData(segs []svgPathSegment, base svgMatrix, applyCTM bool) string {
	var b strings.Builder
	hasPoint := false
	sep := func() {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
	}
	pt := func(m svgMatrix, x, y float64) (float64, float64) {
		if !applyCTM {
			return x, y
		}
		return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
	}
	for _, seg := range segs {
		op := seg.op
		m := base
		if applyCTM {
			m = seg.ctm
		}
		switch op.Kind {
		case core.DrawMoveTo:
			x, y := pt(m, float64(op.X), float64(op.Y))
			sep()
			fmt.Fprintf(&b, "M%s %s", svgFmtFloat(x), svgFmtFloat(y))
			hasPoint = true
		case core.DrawLineTo:
			x, y := pt(m, float64(op.X), float64(op.Y))
			sep()
			if !hasPoint {
				fmt.Fprintf(&b, "M%s %s", svgFmtFloat(x), svgFmtFloat(y))
				hasPoint = true
			} else {
				fmt.Fprintf(&b, "L%s %s", svgFmtFloat(x), svgFmtFloat(y))
			}
		case core.DrawQuadTo:
			x1, y1 := pt(m, float64(op.X1), float64(op.Y1))
			x, y := pt(m, float64(op.X), float64(op.Y))
			sep()
			fmt.Fprintf(&b, "Q%s %s %s %s", svgFmtFloat(x1), svgFmtFloat(y1), svgFmtFloat(x), svgFmtFloat(y))
			hasPoint = true
		case core.DrawCubicTo:
			x1, y1 := pt(m, float64(op.X1), float64(op.Y1))
			x2, y2 := pt(m, float64(op.X2), float64(op.Y2))
			x, y := pt(m, float64(op.X), float64(op.Y))
			sep()
			fmt.Fprintf(&b, "C%s %s %s %s %s %s",
				svgFmtFloat(x1), svgFmtFloat(y1),
				svgFmtFloat(x2), svgFmtFloat(y2),
				svgFmtFloat(x), svgFmtFloat(y))
			hasPoint = true
		case core.DrawClosePath:
			sep()
			b.WriteByte('Z')
			hasPoint = false
		case core.DrawRect:
			x, y, rw, rh := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			x0, y0 := pt(m, x, y)
			x1, y1 := pt(m, x+rw, y)
			x2, y2 := pt(m, x+rw, y+rh)
			x3, y3 := pt(m, x, y+rh)
			sep()
			fmt.Fprintf(&b, "M%s %s L%s %s L%s %s L%s %s Z",
				svgFmtFloat(x0), svgFmtFloat(y0),
				svgFmtFloat(x1), svgFmtFloat(y1),
				svgFmtFloat(x2), svgFmtFloat(y2),
				svgFmtFloat(x3), svgFmtFloat(y3))
			hasPoint = false
		case core.DrawRoundRect:
			x, y, rw, rh := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			r := math.Max(0, math.Min(float64(op.R), math.Min(rw/2, rh/2)))
			sep()
			if r <= 0 || applyCTM {
				const k = 0.552284749831
				if r <= 0 {
					x0, y0 := pt(m, x, y)
					x1, y1 := pt(m, x+rw, y)
					x2, y2 := pt(m, x+rw, y+rh)
					x3, y3 := pt(m, x, y+rh)
					fmt.Fprintf(&b, "M%s %s L%s %s L%s %s L%s %s Z",
						svgFmtFloat(x0), svgFmtFloat(y0),
						svgFmtFloat(x1), svgFmtFloat(y1),
						svgFmtFloat(x2), svgFmtFloat(y2),
						svgFmtFloat(x3), svgFmtFloat(y3))
				} else {
					kr := r * k
					emit := func(cmd string, px, py float64) {
						tx, ty := pt(m, px, py)
						fmt.Fprintf(&b, "%s%s %s", cmd, svgFmtFloat(tx), svgFmtFloat(ty))
					}
					cubic := func(c1x, c1y, c2x, c2y, ex, ey float64) {
						t1x, t1y := pt(m, c1x, c1y)
						t2x, t2y := pt(m, c2x, c2y)
						tex, tey := pt(m, ex, ey)
						fmt.Fprintf(&b, " C%s %s %s %s %s %s",
							svgFmtFloat(t1x), svgFmtFloat(t1y),
							svgFmtFloat(t2x), svgFmtFloat(t2y),
							svgFmtFloat(tex), svgFmtFloat(tey))
					}
					emit("M", x+r, y)
					emit(" L", x+rw-r, y)
					cubic(x+rw-r+kr, y, x+rw, y+r-kr, x+rw, y+r)
					emit(" L", x+rw, y+rh-r)
					cubic(x+rw, y+rh-r+kr, x+rw-r+kr, y+rh, x+rw-r, y+rh)
					emit(" L", x+r, y+rh)
					cubic(x+r-kr, y+rh, x, y+rh-r+kr, x, y+rh-r)
					emit(" L", x, y+r)
					cubic(x, y+r-kr, x+r-kr, y, x+r, y)
					b.WriteString(" Z")
				}
			} else {
				rs := svgFmtFloat(r)
				fmt.Fprintf(&b, "M%s %s H%s A%s %s 0 0 1 %s %s V%s A%s %s 0 0 1 %s %s H%s A%s %s 0 0 1 %s %s V%s A%s %s 0 0 1 %s %s Z",
					svgFmtFloat(x+r), svgFmtFloat(y),
					svgFmtFloat(x+rw-r), rs, rs, svgFmtFloat(x+rw), svgFmtFloat(y+r),
					svgFmtFloat(y+rh-r), rs, rs, svgFmtFloat(x+rw-r), svgFmtFloat(y+rh),
					svgFmtFloat(x+r), rs, rs, svgFmtFloat(x), svgFmtFloat(y+rh-r),
					svgFmtFloat(y+r), rs, rs, svgFmtFloat(x+r), svgFmtFloat(y))
			}
			hasPoint = false
		case core.DrawEllipse:
			cx, cy, rx, ry := float64(op.X), float64(op.Y), float64(op.R), float64(op.RY)
			if rx <= 0 || ry <= 0 {
				continue
			}
			sep()
			if applyCTM {
				const k = 0.552284749831
				kx, ky := rx*k, ry*k
				sx, sy := pt(m, cx+rx, cy)
				fmt.Fprintf(&b, "M%s %s", svgFmtFloat(sx), svgFmtFloat(sy))
				cubic := func(c1x, c1y, c2x, c2y, ex, ey float64) {
					t1x, t1y := pt(m, c1x, c1y)
					t2x, t2y := pt(m, c2x, c2y)
					tex, tey := pt(m, ex, ey)
					fmt.Fprintf(&b, " C%s %s %s %s %s %s",
						svgFmtFloat(t1x), svgFmtFloat(t1y),
						svgFmtFloat(t2x), svgFmtFloat(t2y),
						svgFmtFloat(tex), svgFmtFloat(tey))
				}
				cubic(cx+rx, cy+ky, cx+kx, cy+ry, cx, cy+ry)
				cubic(cx-kx, cy+ry, cx-rx, cy+ky, cx-rx, cy)
				cubic(cx-rx, cy-ky, cx-kx, cy-ry, cx, cy-ry)
				cubic(cx+kx, cy-ry, cx+rx, cy-ky, cx+rx, cy)
				b.WriteString(" Z")
			} else {
				fmt.Fprintf(&b, "M%s %s A%s %s 0 1 0 %s %s A%s %s 0 1 0 %s %s Z",
					svgFmtFloat(cx-rx), svgFmtFloat(cy),
					svgFmtFloat(rx), svgFmtFloat(ry), svgFmtFloat(cx+rx), svgFmtFloat(cy),
					svgFmtFloat(rx), svgFmtFloat(ry), svgFmtFloat(cx-rx), svgFmtFloat(cy))
			}
			hasPoint = false
		case core.DrawArc:
			r := float64(op.R)
			if r <= 0 {
				continue
			}
			cx, cy := float64(op.X), float64(op.Y)
			a0, a1 := float64(op.A0), float64(op.A1)
			delta := a1 - a0
			if op.CCW {
				for delta > 0 {
					delta -= 2 * math.Pi
				}
			} else {
				for delta < 0 {
					delta += 2 * math.Pi
				}
			}
			sx, sy := pt(m, cx+r*math.Cos(a0), cy+r*math.Sin(a0))
			sep()
			if hasPoint {
				fmt.Fprintf(&b, "L%s %s", svgFmtFloat(sx), svgFmtFloat(sy))
			} else {
				fmt.Fprintf(&b, "M%s %s", svgFmtFloat(sx), svgFmtFloat(sy))
			}
			if applyCTM {
				steps := max(1, int(math.Ceil(math.Abs(delta)/(math.Pi/2))))
				step := delta / float64(steps)
				alpha := 4.0 / 3.0 * math.Tan(step/4.0)
				ang := a0
				for range steps {
					next := ang + step
					c0, s0 := math.Cos(ang), math.Sin(ang)
					c1, s1 := math.Cos(next), math.Sin(next)
					t1x, t1y := pt(m, cx+r*(c0-alpha*s0), cy+r*(s0+alpha*c0))
					t2x, t2y := pt(m, cx+r*(c1+alpha*s1), cy+r*(s1-alpha*c1))
					tex, tey := pt(m, cx+r*c1, cy+r*s1)
					fmt.Fprintf(&b, " C%s %s %s %s %s %s",
						svgFmtFloat(t1x), svgFmtFloat(t1y),
						svgFmtFloat(t2x), svgFmtFloat(t2y),
						svgFmtFloat(tex), svgFmtFloat(tey))
					ang = next
				}
			} else {
				rs := svgFmtFloat(r)
				sweep := 1
				if op.CCW {
					sweep = 0
				}
				if math.Abs(delta) >= 2*math.Pi-1e-4 {
					mx, my := cx-r*math.Cos(a0), cy-r*math.Sin(a0)
					ex, ey := cx+r*math.Cos(a0), cy+r*math.Sin(a0)
					fmt.Fprintf(&b, " A%s %s 0 1 %d %s %s A%s %s 0 1 %d %s %s",
						rs, rs, sweep, svgFmtFloat(mx), svgFmtFloat(my),
						rs, rs, sweep, svgFmtFloat(ex), svgFmtFloat(ey))
				} else {
					ex, ey := cx+r*math.Cos(a1), cy+r*math.Sin(a1)
					large := 0
					if math.Abs(delta) > math.Pi {
						large = 1
					}
					fmt.Fprintf(&b, " A%s %s 0 %d %d %s %s", rs, rs, large, sweep, svgFmtFloat(ex), svgFmtFloat(ey))
				}
			}
			hasPoint = true
		}
	}
	return b.String()
}

func svgFormatMatrix(m svgMatrix) string {
	return fmt.Sprintf("matrix(%s %s %s %s %s %s)",
		svgFmtFloat(m.a), svgFmtFloat(m.b), svgFmtFloat(m.c),
		svgFmtFloat(m.d), svgFmtFloat(m.e), svgFmtFloat(m.f))
}

func svgRGBHex(c core.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c>>24&0xff, c>>16&0xff, c>>8&0xff)
}

func svgClamp01(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func svgBlendStyle(c core.CompositeOp) string {
	b, ok := c.Blend()
	if !ok {
		return ""
	}
	name := b.Name()
	if name == "normal" {
		return ""
	}
	return "mix-blend-mode:" + name
}

func svgFontFamily(family string) string {
	switch family {
	case "":
		return "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'PingFang SC', 'Helvetica Neue', Arial, sans-serif"
	case core.FontMonospace:
		return "ui-monospace, SFMono-Regular, Menlo, monospace"
	default:
		return family
	}
}

func svgFontVariantNumeric(v core.FontVariant) string {
	var parts []string
	if v&core.FontTabularNums != 0 {
		parts = append(parts, "tabular-nums")
	} else if v&core.FontProportionalNums != 0 {
		parts = append(parts, "proportional-nums")
	}
	if v&core.FontOldstyleNums != 0 {
		parts = append(parts, "oldstyle-nums")
	} else if v&core.FontLiningNums != 0 {
		parts = append(parts, "lining-nums")
	}
	return strings.Join(parts, " ")
}

func svgSortedAttrs(attrs [][2]string) string {
	if len(attrs) == 0 {
		return ""
	}
	sorted := slices.Clone(attrs)
	slices.SortFunc(sorted, func(a, b [2]string) int {
		return strings.Compare(a[0], b[0])
	})
	var b strings.Builder
	for _, kv := range sorted {
		b.WriteByte(' ')
		b.WriteString(kv[0])
		b.WriteString(`="`)
		b.WriteString(svgEscapeAttr(kv[1]))
		b.WriteByte('"')
	}
	return b.String()
}

func svgElem(tag string, attrs [][2]string, selfClose bool) string {
	if selfClose {
		return "<" + tag + svgSortedAttrs(attrs) + "/>"
	}
	return "<" + tag + svgSortedAttrs(attrs) + "></" + tag + ">"
}
