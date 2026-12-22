package scenraview

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// PDFPage describes one page in a multi-page vector PDF 1.4 document.
type PDFPage struct {
	Width      float64
	Height     float64
	Drawing    *core.Drawing
	Background *core.Color
}

// DrawingToPDF renders a single core.Drawing into a PDF 1.4 byte slice.
func DrawingToPDF(d *core.Drawing, width, height float64, bg *core.Color) ([]byte, error) {
	return PagesToPDF([]PDFPage{{
		Width:      width,
		Height:     height,
		Drawing:    d,
		Background: bg,
	}})
}

// RoutedFlowToPDF renders a RoutedGraph into a standalone vector PDF 1.4 document.
func RoutedFlowToPDF(g *RoutedGraph, dark bool, p ui.Palette) ([]byte, error) {
	if g == nil {
		return nil, errors.New("pdf: routed graph is nil")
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
	return DrawingToPDF(d, g.Width, g.Height, &bg)
}

// PagesToPDF writes a pure-Go PDF 1.4 document containing pages (zero CGO,
// zero external tools) with accurate xref byte offsets and embedded vector
// paths, ExtGState alpha/blend modes, subsetted TrueType CIDFontType2 (Type0
// Identity-H + /ToUnicode CMap) text, and FlateDecode PNG or DCTDecode JPEG
// image XObjects.
func PagesToPDF(pages []PDFPage) ([]byte, error) {
	if len(pages) == 0 {
		return nil, errors.New("pdf: at least one page is required")
	}
	doc := newPDFDocBuilder()
	catalogID := doc.reserveObj() // 1
	pagesID := doc.reserveObj()   // 2

	pageIDs := make([]int, 0, len(pages))
	for _, pg := range pages {
		w, h := pg.Width, pg.Height
		if w <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
			w = 612
		}
		if h <= 0 || math.IsNaN(h) || math.IsInf(h, 0) {
			h = 792
		}
		pageID, err := doc.addPage(pagesID, w, h, pg.Drawing, pg.Background)
		if err != nil {
			return nil, err
		}
		pageIDs = append(pageIDs, pageID)
	}

	if err := doc.finalizeFonts(); err != nil {
		return nil, err
	}

	doc.setObj(catalogID, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID))
	var kids strings.Builder
	kids.WriteByte('[')
	for i, id := range pageIDs {
		if i > 0 {
			kids.WriteByte(' ')
		}
		fmt.Fprintf(&kids, "%d 0 R", id)
	}
	kids.WriteByte(']')
	doc.setObj(pagesID, fmt.Sprintf("<< /Type /Pages /Kids %s /Count %d >>", kids.String(), len(pageIDs)))

	return doc.serialize(), nil
}

type pdfObj struct {
	raw []byte
}

type pdfDocBuilder struct {
	objs              []pdfObj
	type0Fonts        map[*pdfTTFFont]*pdfSubsetFont
	type0Order        []*pdfTTFFont
	type1FallbackObjs map[string]int
}

func newPDFDocBuilder() *pdfDocBuilder {
	return &pdfDocBuilder{
		type0Fonts:        map[*pdfTTFFont]*pdfSubsetFont{},
		type1FallbackObjs: map[string]int{},
	}
}

func (b *pdfDocBuilder) ensureSubsetFont(face *pdfTTFFont) *pdfSubsetFont {
	if sub, ok := b.type0Fonts[face]; ok {
		return sub
	}
	objID := b.reserveObj()
	sub := newPDFSubsetFont(face, objID)
	b.type0Fonts[face] = sub
	b.type0Order = append(b.type0Order, face)
	return sub
}

func (b *pdfDocBuilder) finalizeFonts() error {
	for _, face := range b.type0Order {
		if err := b.type0Fonts[face].buildObjects(b); err != nil {
			return err
		}
	}
	return nil
}

func (b *pdfDocBuilder) reserveObj() int {
	b.objs = append(b.objs, pdfObj{})
	return len(b.objs)
}

func (b *pdfDocBuilder) setObj(id int, body string) {
	b.objs[id-1] = pdfObj{raw: []byte(body)}
}

func (b *pdfDocBuilder) addObj(body string) int {
	id := b.reserveObj()
	b.setObj(id, body)
	return id
}

func (b *pdfDocBuilder) addStreamObj(dict string, data []byte) int {
	var buf bytes.Buffer
	buf.WriteString(dict)
	buf.WriteString("\nstream\n")
	buf.Write(data)
	buf.WriteString("\nendstream")
	id := b.reserveObj()
	b.objs[id-1] = pdfObj{raw: buf.Bytes()}
	return id
}

func (b *pdfDocBuilder) type1FallbackObjID(baseFont string) int {
	if id, ok := b.type1FallbackObjs[baseFont]; ok {
		return id
	}
	id := b.addObj(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding >>", baseFont))
	b.type1FallbackObjs[baseFont] = id
	return id
}

func (b *pdfDocBuilder) serialize() []byte {
	var out bytes.Buffer
	// Binary marker comment per PDF 1.4 section 3.4.1.
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(b.objs)+1)
	for i, obj := range b.objs {
		id := i + 1
		offsets[id] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", id)
		out.Write(obj.raw)
		out.WriteString("\nendobj\n")
	}
	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", len(b.objs)+1)
	out.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(b.objs); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(b.objs)+1, xrefOffset)
	return out.Bytes()
}

type pdfGSKey struct {
	ca      int // quantized 0..1000
	CA      int // quantized 0..1000
	mode    string
	smaskID int // optional Form XObject ID for gradient per-stop alpha /SMask
}

type pdfClip struct {
	ops     []core.DrawOp
	ctm     svgMatrix
	evenOdd bool
}

type pdfState struct {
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
	clips        []pdfClip
	textAlign    core.TextAlign
	textBaseline core.TextBaseline
}

func (s pdfState) clone() pdfState {
	cp := s
	if len(s.dash) > 0 {
		cp.dash = append([]float32(nil), s.dash...)
	}
	if len(s.clips) > 0 {
		cp.clips = append([]pdfClip(nil), s.clips...)
	}
	return cp
}

type pdfPageWriter struct {
	doc      *pdfDocBuilder
	d        *core.Drawing
	width    float64
	height   float64
	bg       *core.Color
	stream   bytes.Buffer
	state    pdfState
	stack    []pdfState
	curPath  []pdfPathSeg
	fonts    map[int]string // font objID -> /Fn name
	fontList []int
	gstates  map[pdfGSKey]string // key -> /GSn name
	gsList   []pdfGSKey
	xobjects map[string]int // /ImN -> objID
	xoOrder  []string
	nextIm   int
	imgCache map[string]pdfImageRef
	shadings map[string]int // /ShN -> objID
	shOrder  []string
	nextSh   int
}

type pdfPathSeg struct {
	op  core.DrawOp
	ctm svgMatrix
}

type pdfImageRef struct {
	name string
	w    float64
	h    float64
}

func (b *pdfDocBuilder) addPage(pagesID int, w, h float64, d *core.Drawing, bg *core.Color) (int, error) {
	pw := &pdfPageWriter{
		doc:    b,
		d:      d,
		width:  w,
		height: h,
		bg:     bg,
		state: pdfState{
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
		fonts:    map[int]string{},
		gstates:  map[pdfGSKey]string{},
		xobjects: map[string]int{},
		imgCache: map[string]pdfImageRef{},
		shadings: map[string]int{},
	}

	// Flip Y axis from top-left canvas coordinates (0..w, 0..h) to PDF bottom-left coordinates.
	fmt.Fprintf(&pw.stream, "1 0 0 -1 0 %s cm\n", pdfFmt(h))
	if bg != nil && *bg != core.Transparent && (*bg)&0xff != 0 {
		pw.stream.WriteString("q\n")
		gs := pw.ensureExtGState(svgClamp01(float64((*bg)&0xff)/255), 1, "")
		if gs != "" {
			fmt.Fprintf(&pw.stream, "/%s gs\n", gs)
		}
		fmt.Fprintf(&pw.stream, "%s rg\n0 0 %s %s re f\nQ\n", pdfRGB(*bg), pdfFmt(w), pdfFmt(h))
	}
	if d != nil && len(d.Ops) > 0 {
		if err := pw.walk(d); err != nil {
			return 0, err
		}
	}

	contentID := b.addStreamObj(fmt.Sprintf("<< /Length %d >>", pw.stream.Len()), pw.stream.Bytes())
	var res strings.Builder
	res.WriteString("<<")
	if len(pw.fontList) > 0 {
		res.WriteString(" /Font <<")
		for _, objID := range pw.fontList {
			fmt.Fprintf(&res, " /%s %d 0 R", pw.fonts[objID], objID)
		}
		res.WriteString(" >>")
	}
	if len(pw.gsList) > 0 {
		res.WriteString(" /ExtGState <<")
		for _, key := range pw.gsList {
			name := pw.gstates[key]
			var gsDict strings.Builder
			gsDict.WriteString("<< /Type /ExtGState")
			fmt.Fprintf(&gsDict, " /ca %s /CA %s", pdfFmt(float64(key.ca)/1000), pdfFmt(float64(key.CA)/1000))
			if key.mode != "" {
				fmt.Fprintf(&gsDict, " /BM /%s", key.mode)
			}
			if key.smaskID > 0 {
				fmt.Fprintf(&gsDict, " /SMask << /S /Luminosity /G %d 0 R >>", key.smaskID)
			}
			gsDict.WriteString(" >>")
			gsID := b.addObj(gsDict.String())
			fmt.Fprintf(&res, " /%s %d 0 R", name, gsID)
		}
		res.WriteString(" >>")
	}
	if len(pw.shOrder) > 0 {
		res.WriteString(" /Shading <<")
		for _, name := range pw.shOrder {
			fmt.Fprintf(&res, " /%s %d 0 R", name, pw.shadings[name])
		}
		res.WriteString(" >>")
	}
	if len(pw.xoOrder) > 0 {
		res.WriteString(" /XObject <<")
		for _, name := range pw.xoOrder {
			fmt.Fprintf(&res, " /%s %d 0 R", name, pw.xobjects[name])
		}
		res.WriteString(" >>")
	}
	res.WriteString(" >>")

	pageDict := fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources %s /Contents %d 0 R >>",
		pagesID, pdfFmt(w), pdfFmt(h), res.String(), contentID)
	return b.addObj(pageDict), nil
}

func (p *pdfPageWriter) walk(d *core.Drawing) error {
	for i := range d.Ops {
		op := d.Ops[i]
		switch op.Kind {
		case core.DrawSave:
			p.stack = append(p.stack, p.state.clone())
		case core.DrawRestore:
			if len(p.stack) > 0 {
				p.state = p.stack[len(p.stack)-1]
				p.stack = p.stack[:len(p.stack)-1]
			}
		case core.DrawTranslate:
			p.state.ctm = p.state.ctm.mul(svgMatrix{a: 1, d: 1, e: float64(op.X), f: float64(op.Y)})
		case core.DrawScale:
			p.state.ctm = p.state.ctm.mul(svgMatrix{a: float64(op.X), d: float64(op.Y)})
		case core.DrawRotate:
			sn, cs := math.Sincos(float64(op.A))
			p.state.ctm = p.state.ctm.mul(svgMatrix{a: cs, b: sn, c: -sn, d: cs})
		case core.DrawTransform:
			p.state.ctm = p.state.ctm.mul(svgMatrix{
				a: float64(op.X1), b: float64(op.Y1),
				c: float64(op.X2), d: float64(op.Y2),
				e: float64(op.X), f: float64(op.Y),
			})
		case core.DrawSetTransform:
			p.state.ctm = svgMatrix{
				a: float64(op.X1), b: float64(op.Y1),
				c: float64(op.X2), d: float64(op.Y2),
				e: float64(op.X), f: float64(op.Y),
			}
		case core.DrawBeginPath:
			p.curPath = p.curPath[:0]
		case core.DrawMoveTo, core.DrawLineTo, core.DrawQuadTo, core.DrawCubicTo,
			core.DrawArc, core.DrawRect, core.DrawRoundRect, core.DrawEllipse, core.DrawClosePath:
			p.curPath = append(p.curPath, pdfPathSeg{op: op, ctm: p.state.ctm})
		case core.DrawClip:
			if len(p.curPath) > 0 {
				ops := make([]core.DrawOp, len(p.curPath))
				for idx, seg := range p.curPath {
					ops[idx] = seg.op
				}
				p.state.clips = append(p.state.clips, pdfClip{
					ops:     ops,
					ctm:     p.curPath[0].ctm,
					evenOdd: op.EvenOdd,
				})
			}
		case core.DrawFillColor:
			p.state.fillColor = op.Color
			p.state.fillGrad = nil
		case core.DrawStrokeColor:
			p.state.strokeColor = op.Color
			p.state.strokeGrad = nil
		case core.DrawFillGradient:
			p.state.fillGrad = op.Gradient
			if op.Gradient != nil && len(op.Gradient.Stops) > 0 && p.state.fillColor == 0 {
				p.state.fillColor = op.Gradient.Stops[0].Color
			}
		case core.DrawStrokeGradient:
			p.state.strokeGrad = op.Gradient
			if op.Gradient != nil && len(op.Gradient.Stops) > 0 && p.state.strokeColor == 0 {
				p.state.strokeColor = op.Gradient.Stops[0].Color
			}
		case core.DrawLineWidth:
			p.state.lineWidth = op.W
		case core.DrawLineCap:
			p.state.lineCap = op.Cap
		case core.DrawLineJoin:
			p.state.lineJoin = op.Join
		case core.DrawMiterLimit:
			if op.W > 0 {
				p.state.miterLimit = op.W
			}
		case core.DrawLineDash:
			if op.Dash == nil || len(*op.Dash) == 0 {
				p.state.dash = nil
			} else {
				p.state.dash = append([]float32(nil), []float32(*op.Dash)...)
			}
		case core.DrawLineDashOffset:
			p.state.dashOffset = op.W
		case core.DrawAlpha:
			p.state.alpha = svgClamp01(float64(op.A))
		case core.DrawComposite:
			p.state.composite = op.Composite
		case core.DrawShadow:
			p.state.shadow = svgShadowState{color: op.Color, dx: op.X, dy: op.Y, blur: op.R}
		case core.DrawTextAlign:
			p.state.textAlign = op.TextAlign
		case core.DrawTextBaseline:
			p.state.textBaseline = op.TextBaseline
		case core.DrawFill:
			p.emitFill(op.EvenOdd)
		case core.DrawStroke:
			p.emitStroke()
		case core.DrawFillText:
			p.emitText(op, false)
		case core.DrawStrokeText:
			p.emitText(op, true)
		case core.DrawImage:
			if err := p.emitImage(d, op, d.Image(&op)); err != nil {
				return err
			}
		case core.DrawAtlas:
			if err := p.emitAtlas(d, op); err != nil {
				return err
			}
		case core.DrawVertices:
			if rectOp, ok := d.ImageRect(&op); ok {
				if err := p.emitImage(d, rectOp, d.Image(&rectOp)); err != nil {
					return err
				}
			}
		case core.DrawClear:
			p.emitClear(op)
		case core.DrawShader:
			// GPU shader programs have no PDF 1.4 vector equivalent.
		}
	}
	return nil
}

func (p *pdfPageWriter) beginClippedState(target svgMatrix) bool {
	p.stream.WriteString("q\n")
	cur := svgIdentity
	for _, cl := range p.state.clips {
		rel, ok := pdfRelativeMatrix(cur, cl.ctm)
		if !ok {
			p.stream.WriteString("Q\n")
			return false
		}
		if !rel.isIdentity() {
			fmt.Fprintf(&p.stream, "%s cm\n", pdfMatrixStr(rel))
		}
		segs := make([]pdfPathSeg, len(cl.ops))
		for i, o := range cl.ops {
			segs[i] = pdfPathSeg{op: o, ctm: cl.ctm}
		}
		pathBuf := pdfPathData(segs, false)
		if pathBuf != "" {
			p.stream.WriteString(pathBuf)
			if cl.evenOdd {
				p.stream.WriteString("W* n\n")
			} else {
				p.stream.WriteString("W n\n")
			}
		}
		cur = cl.ctm
	}
	rel, ok := pdfRelativeMatrix(cur, target)
	if !ok {
		p.stream.WriteString("Q\n")
		return false
	}
	if !rel.isIdentity() {
		fmt.Fprintf(&p.stream, "%s cm\n", pdfMatrixStr(rel))
	}
	return true
}

func (p *pdfPageWriter) emitFill(evenOdd bool) {
	if len(p.curPath) == 0 {
		return
	}
	if p.state.fillGrad != nil && len(p.state.fillGrad.Stops) > 0 && !p.state.fillGrad.Conic {
		p.emitGradientFill(p.state.fillGrad, evenOdd)
		return
	}
	c := p.state.fillColor
	if p.state.fillGrad != nil && len(p.state.fillGrad.Stops) > 0 && p.state.fillGrad.Conic {
		c = p.state.fillGrad.Stops[0].Color
	}
	if c == 0 || c == core.Transparent || (c&0xff) == 0 {
		return
	}
	if p.state.shadow.active() {
		p.emitShadowFill((c&0xff) == 0xff && p.state.alpha >= 0.999)
	}
	uniform, firstCTM := pdfUniformPath(p.curPath)
	target := svgIdentity
	if uniform {
		target = firstCTM
	}
	if !p.beginClippedState(target) {
		return
	}
	ca := svgClamp01(float64(c&0xff) / 255 * p.state.alpha)
	if gs := p.ensureExtGState(ca, 1, pdfBlendMode(p.state.composite)); gs != "" {
		fmt.Fprintf(&p.stream, "/%s gs\n", gs)
	}
	fmt.Fprintf(&p.stream, "%s rg\n", pdfRGB(c))
	p.stream.WriteString(pdfPathData(p.curPath, !uniform))
	if evenOdd {
		p.stream.WriteString("f*\nQ\n")
	} else {
		p.stream.WriteString("f\nQ\n")
	}
}

func pdfPrepareGradientStops(raw []core.GradientStop) ([]core.GradientStop, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	stops := make([]core.GradientStop, len(raw))
	copy(stops, raw)
	slices.SortStableFunc(stops, func(a, b core.GradientStop) int {
		if a.Offset < b.Offset {
			return -1
		}
		if a.Offset > b.Offset {
			return 1
		}
		return 0
	})
	hasAlpha := false
	for i := range stops {
		stops[i].Offset = float32(svgClamp01(float64(stops[i].Offset)))
		if stops[i].Color&0xff < 255 {
			hasAlpha = true
		}
	}
	// Substitute RGB of transparent stops from nearest visible neighbor so
	// gradients interpolate smoothly like premultiplied alpha instead of graying.
	for i := range stops {
		if stops[i].Color&0xff != 0 {
			continue
		}
		var neighbor core.Color
		for d := 1; d < len(stops); d++ {
			if i-d >= 0 && stops[i-d].Color&0xff > 0 {
				neighbor = stops[i-d].Color
				break
			}
			if i+d < len(stops) && stops[i+d].Color&0xff > 0 {
				neighbor = stops[i+d].Color
				break
			}
		}
		if neighbor != 0 {
			stops[i].Color = neighbor & 0xffffff00
		}
	}
	if len(stops) == 1 {
		c := stops[0].Color
		return []core.GradientStop{{Offset: 0, Color: c}, {Offset: 1, Color: c}}, hasAlpha
	}
	if stops[0].Offset > 0 {
		stops = append([]core.GradientStop{{Offset: 0, Color: stops[0].Color}}, stops...)
	}
	if stops[len(stops)-1].Offset < 1 {
		stops = append(stops, core.GradientStop{Offset: 1, Color: stops[len(stops)-1].Color})
	}
	// Keep PDF Type 3 /Bounds strictly ascending across all readers.
	dedup := make([]core.GradientStop, 0, len(stops))
	for _, st := range stops {
		if len(dedup) > 0 && st.Offset <= dedup[len(dedup)-1].Offset {
			if st.Offset >= 1 {
				dedup[len(dedup)-1].Color = st.Color
				continue
			}
			nudged := min(float32(1), dedup[len(dedup)-1].Offset+0.0005)
			if nudged <= dedup[len(dedup)-1].Offset {
				dedup[len(dedup)-1].Color = st.Color
				continue
			}
			st.Offset = nudged
		}
		dedup = append(dedup, st)
	}
	if len(dedup) == 1 {
		c := dedup[0].Color
		dedup = []core.GradientStop{{Offset: 0, Color: c}, {Offset: 1, Color: c}}
	}
	return dedup, hasAlpha
}

func pdfShadingFunctionDict(stops []core.GradientStop, gray bool) string {
	colorVec := func(c core.Color) string {
		if gray {
			return fmt.Sprintf("[%s]", pdfFmt(svgClamp01(float64(c&0xff)/255)))
		}
		return fmt.Sprintf("[%s %s %s]",
			pdfFmt(float64(c>>24&0xff)/255),
			pdfFmt(float64(c>>16&0xff)/255),
			pdfFmt(float64(c>>8&0xff)/255))
	}
	if len(stops) == 2 {
		return fmt.Sprintf("<< /FunctionType 2 /Domain [0 1] /C0 %s /C1 %s /N 1 >>",
			colorVec(stops[0].Color), colorVec(stops[1].Color))
	}
	var fns, bounds, encode strings.Builder
	fns.WriteByte('[')
	bounds.WriteByte('[')
	encode.WriteByte('[')
	for i := 0; i < len(stops)-1; i++ {
		if i > 0 {
			fns.WriteByte(' ')
			encode.WriteByte(' ')
			if i > 1 {
				bounds.WriteByte(' ')
			}
			bounds.WriteString(pdfFmt(float64(stops[i].Offset)))
		}
		fmt.Fprintf(&fns, "<< /FunctionType 2 /Domain [0 1] /C0 %s /C1 %s /N 1 >>",
			colorVec(stops[i].Color), colorVec(stops[i+1].Color))
		encode.WriteString("0 1")
	}
	fns.WriteByte(']')
	bounds.WriteByte(']')
	encode.WriteByte(']')
	return fmt.Sprintf("<< /FunctionType 3 /Domain [0 1] /Functions %s /Bounds %s /Encode %s >>",
		fns.String(), bounds.String(), encode.String())
}

func (p *pdfPageWriter) addShadingObj(g *core.CanvasGradient, stops []core.GradientStop, gray bool) int {
	cs := "DeviceRGB"
	if gray {
		cs = "DeviceGray"
	}
	fn := pdfShadingFunctionDict(stops, gray)
	var dict string
	if g.Radial {
		dict = fmt.Sprintf("<< /ShadingType 3 /ColorSpace /%s /Coords [%s %s %s %s %s %s] /Extend [true true] /Function %s >>",
			cs,
			pdfFmt(float64(g.X1)), pdfFmt(float64(g.Y1)), pdfFmt(float64(max(0, g.R1))),
			pdfFmt(float64(g.X2)), pdfFmt(float64(g.Y2)), pdfFmt(float64(max(0, g.R2))),
			fn)
	} else {
		dict = fmt.Sprintf("<< /ShadingType 2 /ColorSpace /%s /Coords [%s %s %s %s] /Extend [true true] /Function %s >>",
			cs,
			pdfFmt(float64(g.X1)), pdfFmt(float64(g.Y1)),
			pdfFmt(float64(g.X2)), pdfFmt(float64(g.Y2)),
			fn)
	}
	return p.doc.addObj(dict)
}

func pdfPathBBox(segs []pdfPathSeg, applyCTM bool, invG svgMatrix) (float64, float64, float64, float64, bool) {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	add := func(m svgMatrix, x, y float64) {
		if applyCTM {
			x, y = m.a*x+m.c*y+m.e, m.b*x+m.d*y+m.f
		}
		tx := invG.a*x + invG.c*y + invG.e
		ty := invG.b*x + invG.d*y + invG.f
		if math.IsNaN(tx) || math.IsNaN(ty) || math.IsInf(tx, 0) || math.IsInf(ty, 0) {
			return
		}
		minX, minY = min(minX, tx), min(minY, ty)
		maxX, maxY = max(maxX, tx), max(maxY, ty)
	}
	for _, seg := range segs {
		op := seg.op
		m := svgIdentity
		if applyCTM {
			m = seg.ctm
		}
		switch op.Kind {
		case core.DrawMoveTo, core.DrawLineTo:
			add(m, float64(op.X), float64(op.Y))
		case core.DrawQuadTo:
			add(m, float64(op.X1), float64(op.Y1))
			add(m, float64(op.X), float64(op.Y))
		case core.DrawCubicTo:
			add(m, float64(op.X1), float64(op.Y1))
			add(m, float64(op.X2), float64(op.Y2))
			add(m, float64(op.X), float64(op.Y))
		case core.DrawRect, core.DrawRoundRect:
			x, y, rw, rh := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			add(m, x, y)
			add(m, x+rw, y)
			add(m, x+rw, y+rh)
			add(m, x, y+rh)
		case core.DrawEllipse:
			cx, cy, rx, ry := float64(op.X), float64(op.Y), float64(op.R), float64(op.RY)
			add(m, cx-rx, cy-ry)
			add(m, cx+rx, cy+ry)
		case core.DrawArc:
			cx, cy, r := float64(op.X), float64(op.Y), float64(op.R)
			add(m, cx-r, cy-r)
			add(m, cx+r, cy+r)
		}
	}
	if math.IsInf(minX, 1) || maxX <= minX || maxY <= minY {
		return 0, 0, 0, 0, false
	}
	pad := max(1.0, max(maxX-minX, maxY-minY)*0.05)
	return minX - pad, minY - pad, maxX + pad, maxY + pad, true
}

func (p *pdfPageWriter) emitShadowFill(opaqueFG bool) {
	s := p.state.shadow
	if !s.active() || len(p.curPath) == 0 {
		return
	}
	alpha0 := svgClamp01(float64(s.color&0xff) / 255 * p.state.alpha)
	if alpha0 < 0.001 {
		return
	}
	uniform, firstCTM := pdfUniformPath(p.curPath)
	target := svgIdentity
	if uniform {
		target = firstCTM
	}
	if !p.beginClippedState(target) {
		return
	}
	dx, dy := float64(s.dx), float64(s.dy)
	if !opaqueFG {
		bx0, by0, bx1, by1, ok := pdfExactPathBBox(p.curPath, !uniform)
		if ok {
			margin := max(float64(max(0, s.blur))*3+math.Abs(dx)+math.Abs(dy)+64, 512)
			fmt.Fprintf(&p.stream, "%s %s %s %s re\n",
				pdfFmt(bx0-margin), pdfFmt(by0-margin),
				pdfFmt((bx1-bx0)+2*margin), pdfFmt((by1-by0)+2*margin))
			p.stream.WriteString(pdfPathData(p.curPath, !uniform))
			p.stream.WriteString("W* n\n")
		}
	}
	if dx != 0 || dy != 0 {
		fmt.Fprintf(&p.stream, "1 0 0 1 %s %s cm\n", pdfFmt(dx), pdfFmt(dy))
	}
	mode := pdfBlendMode(p.state.composite)
	sigma := float64(max(0, s.blur)) / 2
	fmt.Fprintf(&p.stream, "%s rg\n", pdfRGB(s.color))

	if sigma <= 0.25 {
		path := pdfPathData(p.curPath, !uniform)
		if path != "" {
			if gs := p.ensureExtGState(alpha0, 1, mode); gs != "" {
				fmt.Fprintf(&p.stream, "/%s gs\n", gs)
			}
			p.stream.WriteString(path)
			p.stream.WriteString("f\n")
		}
		p.stream.WriteString("Q\n")
		return
	}

	// Draw concentric layers back-to-front so cumulative alpha matches the exact
	// Gaussian edge profile C(d) = 0.5 * erfc(d / (sigma * sqrt(2))).
	minD := 0.0
	maxD := 2.2 * sigma
	layers := 14
	if sigma < 4 {
		layers = 12
	} else if sigma >= 10 {
		layers = 16
	}
	if !opaqueFG || dx != 0 || dy != 0 {
		minD = -0.8 * sigma
		layers = 16
	}

	type shadowRing struct {
		d     float64
		alpha float64
		path  string
	}
	rings := make([]shadowRing, 0, layers)
	step := (maxD - minD) / float64(max(1, layers-1))
	for i := layers - 1; i >= 0; i-- {
		d := minD + float64(i)*step
		pStr := pdfExpandedShadowPath(p.curPath, !uniform, d)
		if pStr == "" {
			continue
		}
		targetC := alpha0 * 0.5 * math.Erfc(d/(sigma*math.Sqrt2))
		rings = append(rings, shadowRing{d: d, alpha: targetC, path: pStr})
	}
	// Back-to-front (rings[0] is outermost): solve per-layer opacity so the
	// source-over stack reproduces targetC exactly without dark seam bands.
	cumPrev := 0.0
	for _, ring := range rings {
		c := svgClamp01(ring.alpha)
		if c <= cumPrev {
			continue
		}
		layerA := (c - cumPrev) / (1 - cumPrev)
		if layerA < 0.001 {
			continue
		}
		if gs := p.ensureExtGState(layerA, 1, mode); gs != "" {
			fmt.Fprintf(&p.stream, "/%s gs\n", gs)
		}
		p.stream.WriteString(ring.path)
		p.stream.WriteString("f\n")
		cumPrev = 1 - (1-cumPrev)*(1-layerA)
	}
	p.stream.WriteString("Q\n")
}

func pdfExpandedShadowPath(segs []pdfPathSeg, applyCTM bool, d float64) string {
	if len(segs) == 0 {
		return ""
	}
	if len(segs) == 1 {
		op := segs[0].op
		m := svgIdentity
		if applyCTM {
			m = segs[0].ctm
		}
		switch op.Kind {
		case core.DrawRect:
			rw, rh := float64(op.W)+2*d, float64(op.H)+2*d
			if rw <= 0.5 || rh <= 0.5 {
				return ""
			}
			r := max(0, d)
			return pdfPathData([]pdfPathSeg{{
				op:  core.DrawOp{Kind: core.DrawRoundRect, X: float32(float64(op.X) - d), Y: float32(float64(op.Y) - d), W: float32(rw), H: float32(rh), R: float32(r)},
				ctm: m,
			}}, applyCTM)
		case core.DrawRoundRect:
			rw, rh := float64(op.W)+2*d, float64(op.H)+2*d
			if rw <= 0.5 || rh <= 0.5 {
				return ""
			}
			r := max(0, float64(op.R)+d)
			return pdfPathData([]pdfPathSeg{{
				op:  core.DrawOp{Kind: core.DrawRoundRect, X: float32(float64(op.X) - d), Y: float32(float64(op.Y) - d), W: float32(rw), H: float32(rh), R: float32(r)},
				ctm: m,
			}}, applyCTM)
		case core.DrawEllipse:
			rx, ry := float64(op.R)+d, float64(op.RY)+d
			if rx <= 0.5 || ry <= 0.5 {
				return ""
			}
			return pdfPathData([]pdfPathSeg{{
				op:  core.DrawOp{Kind: core.DrawEllipse, X: op.X, Y: op.Y, R: float32(rx), RY: float32(ry)},
				ctm: m,
			}}, applyCTM)
		}
	}
	bx0, by0, bx1, by1, ok := pdfExactPathBBox(segs, applyCTM)
	if !ok {
		return ""
	}
	rw, rh := (bx1-bx0)+2*d, (by1-by0)+2*d
	if rw <= 0.5 || rh <= 0.5 {
		return ""
	}
	approxR := 0.0
	if segs[0].op.Kind == core.DrawMoveTo {
		sx := float64(segs[0].op.X)
		if applyCTM {
			m := segs[0].ctm
			sx = m.a*sx + m.c*float64(segs[0].op.Y) + m.e
		}
		if inset := sx - bx0; inset > 0.5 && inset <= min(bx1-bx0, by1-by0)/2+0.5 {
			approxR = inset
		}
	}
	r := max(0, approxR+d)
	return pdfPathData([]pdfPathSeg{{
		op: core.DrawOp{Kind: core.DrawRoundRect, X: float32(bx0 - d), Y: float32(by0 - d), W: float32(rw), H: float32(rh), R: float32(r)},
	}}, false)
}

func pdfExactPathBBox(segs []pdfPathSeg, applyCTM bool) (float64, float64, float64, float64, bool) {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	add := func(m svgMatrix, x, y float64) {
		if applyCTM {
			x, y = m.a*x+m.c*y+m.e, m.b*x+m.d*y+m.f
		}
		if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
			return
		}
		minX, minY = min(minX, x), min(minY, y)
		maxX, maxY = max(maxX, x), max(maxY, y)
	}
	for _, seg := range segs {
		op := seg.op
		m := svgIdentity
		if applyCTM {
			m = seg.ctm
		}
		switch op.Kind {
		case core.DrawMoveTo, core.DrawLineTo:
			add(m, float64(op.X), float64(op.Y))
		case core.DrawQuadTo:
			add(m, float64(op.X1), float64(op.Y1))
			add(m, float64(op.X), float64(op.Y))
		case core.DrawCubicTo:
			add(m, float64(op.X1), float64(op.Y1))
			add(m, float64(op.X2), float64(op.Y2))
			add(m, float64(op.X), float64(op.Y))
		case core.DrawRect, core.DrawRoundRect:
			x, y, rw, rh := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			add(m, x, y)
			add(m, x+rw, y+rh)
		case core.DrawEllipse:
			cx, cy, rx, ry := float64(op.X), float64(op.Y), float64(op.R), float64(op.RY)
			add(m, cx-rx, cy-ry)
			add(m, cx+rx, cy+ry)
		case core.DrawArc:
			cx, cy, r := float64(op.X), float64(op.Y), float64(op.R)
			add(m, cx-r, cy-r)
			add(m, cx+r, cy+r)
		}
	}
	if math.IsInf(minX, 1) || maxX <= minX || maxY <= minY {
		return 0, 0, 0, 0, false
	}
	return minX, minY, maxX, maxY, true
}

func (p *pdfPageWriter) emitGradientFill(g *core.CanvasGradient, evenOdd bool) {
	stops, hasAlpha := pdfPrepareGradientStops(g.Stops)
	if len(stops) == 0 {
		return
	}
	if p.state.shadow.active() {
		p.emitShadowFill(!hasAlpha && p.state.alpha >= 0.999)
	}
	uniform, firstCTM := pdfUniformPath(p.curPath)
	target := svgIdentity
	if uniform {
		target = firstCTM
	}
	if !p.beginClippedState(target) {
		return
	}
	p.stream.WriteString(pdfPathData(p.curPath, !uniform))
	if evenOdd {
		p.stream.WriteString("W* n\n")
	} else {
		p.stream.WriteString("W n\n")
	}
	gm := g.Matrix()
	gMat := svgMatrix{
		a: float64(gm[0]), b: float64(gm[1]),
		c: float64(gm[2]), d: float64(gm[3]),
		e: float64(gm[4]), f: float64(gm[5]),
	}
	invG := svgIdentity
	if !gMat.isIdentity() {
		fmt.Fprintf(&p.stream, "%s cm\n", pdfMatrixStr(gMat))
		inv, ok := pdfRelativeMatrix(gMat, svgIdentity)
		if ok {
			invG = inv
		}
	}

	smaskID := 0
	if hasAlpha {
		bx0, by0, bx1, by1, ok := pdfPathBBox(p.curPath, !uniform, invG)
		if !ok {
			bx0, by0, bx1, by1 = -4096, -4096, 4096, 4096
		}
		bw, bh := bx1-bx0, by1-by0
		grayShID := p.addShadingObj(g, stops, true)
		// Use a non-negative /BBox origin with compensating /Matrix and inner
		// translation so Apple Quartz/CoreGraphics never clips negative coords
		// of the /SMask transparency group at (0, 0).
		formStreamStr := fmt.Sprintf("q 1 0 0 1 %s %s cm /ShG sh Q\n", pdfFmt(-bx0), pdfFmt(-by0))
		formDict := fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 %s %s] /Matrix [1 0 0 1 %s %s] /Group << /S /Transparency /CS /DeviceGray >> /Resources << /Shading << /ShG %d 0 R >> >> /Length %d >>",
			pdfFmt(bw), pdfFmt(bh), pdfFmt(bx0), pdfFmt(by0), grayShID, len(formStreamStr))
		smaskID = p.doc.addStreamObj(formDict, []byte(formStreamStr))
	}

	if gs := p.ensureExtGStateSMask(p.state.alpha, p.state.alpha, pdfBlendMode(p.state.composite), smaskID); gs != "" {
		fmt.Fprintf(&p.stream, "/%s gs\n", gs)
	}
	shID := p.addShadingObj(g, stops, false)
	shName := p.registerShading(shID)
	fmt.Fprintf(&p.stream, "/%s sh\nQ\n", shName)
}

func (p *pdfPageWriter) emitStroke() {
	if len(p.curPath) == 0 {
		return
	}
	c := p.state.strokeColor
	if c == 0 || c == core.Transparent || (c&0xff) == 0 || p.state.lineWidth <= 0 {
		return
	}
	uniform, firstCTM := pdfUniformPath(p.curPath)
	target := svgIdentity
	if uniform {
		target = firstCTM
	}
	if !p.beginClippedState(target) {
		return
	}
	ca := svgClamp01(float64(c&0xff) / 255 * p.state.alpha)
	if gs := p.ensureExtGState(1, ca, pdfBlendMode(p.state.composite)); gs != "" {
		fmt.Fprintf(&p.stream, "/%s gs\n", gs)
	}
	p.writeStrokeStyle(c)
	p.stream.WriteString(pdfPathData(p.curPath, !uniform))
	p.stream.WriteString("S\nQ\n")
}

func (p *pdfPageWriter) writeStrokeStyle(c core.Color) {
	fmt.Fprintf(&p.stream, "%s RG\n", pdfRGB(c))
	fmt.Fprintf(&p.stream, "%s w\n", pdfFmt(float64(p.state.lineWidth)))
	switch p.state.lineCap {
	case core.CapRound:
		p.stream.WriteString("1 J\n")
	case core.CapSquare:
		p.stream.WriteString("2 J\n")
	default:
		p.stream.WriteString("0 J\n")
	}
	switch p.state.lineJoin {
	case core.JoinRound:
		p.stream.WriteString("1 j\n")
	case core.JoinBevel:
		p.stream.WriteString("2 j\n")
	default:
		p.stream.WriteString("0 j\n")
		if p.state.miterLimit > 0 {
			fmt.Fprintf(&p.stream, "%s M\n", pdfFmt(float64(p.state.miterLimit)))
		}
	}
	if len(p.state.dash) > 0 {
		p.stream.WriteByte('[')
		for i, v := range p.state.dash {
			if i > 0 {
				p.stream.WriteByte(' ')
			}
			p.stream.WriteString(pdfFmt(float64(v)))
		}
		fmt.Fprintf(&p.stream, "] %s d\n", pdfFmt(float64(p.state.dashOffset)))
	} else {
		p.stream.WriteString("[] 0 d\n")
	}
}

func (p *pdfPageWriter) emitText(op core.DrawOp, stroke bool) {
	if op.Text == "" {
		return
	}
	var c core.Color
	if stroke {
		c = p.state.strokeColor
	} else {
		c = p.state.fillColor
	}
	if c == 0 || c == core.Transparent || (c&0xff) == 0 {
		return
	}
	if !p.beginClippedState(p.state.ctm) {
		return
	}
	alpha := svgClamp01(float64(c&0xff) / 255 * p.state.alpha)
	if stroke {
		if gs := p.ensureExtGState(1, alpha, pdfBlendMode(p.state.composite)); gs != "" {
			fmt.Fprintf(&p.stream, "/%s gs\n", gs)
		}
		p.writeStrokeStyle(c)
	} else {
		if gs := p.ensureExtGState(alpha, 1, pdfBlendMode(p.state.composite)); gs != "" {
			fmt.Fprintf(&p.stream, "/%s gs\n", gs)
		}
		fmt.Fprintf(&p.stream, "%s rg\n", pdfRGB(c))
	}

	size := float64(op.Font.Size)
	if size <= 0 {
		size = 14
	}
	mono := op.Font.Family == core.FontMonospace
	bold := op.Font.Weight >= core.FontWeightSemibold
	tx, ty := float64(op.X+op.X1), float64(op.Y+op.Y1)
	curX := tx
	curTr := 0
	var curSub *pdfSubsetFont
	var curSynthBold bool
	var runStartX float64
	var cidHex bytes.Buffer
	var fbBuf bytes.Buffer

	flushCID := func() {
		if curSub == nil || cidHex.Len() == 0 {
			return
		}
		fontName := p.ensureFontObj(curSub.type0ObjID)
		wantTr := 0
		if stroke {
			wantTr = 1
		} else if curSynthBold {
			wantTr = 2
			wFactor := 0.028
			if op.Font.Weight < core.FontWeightBold {
				wFactor = 0.022
			}
			fmt.Fprintf(&p.stream, "%s RG\n%s w\n1 J\n1 j\n[] 0 d\n", pdfRGB(c), pdfFmt(size*wFactor))
		}
		p.stream.WriteString("BT\n")
		if wantTr != curTr {
			fmt.Fprintf(&p.stream, "%d Tr\n", wantTr)
			curTr = wantTr
		}
		fmt.Fprintf(&p.stream, "/%s %s Tf\n", fontName, pdfFmt(size))
		// Un-flip Y locally inside the flipped page coordinate space so glyphs stand upright.
		fmt.Fprintf(&p.stream, "1 0 0 -1 %s %s Tm\n", pdfFmt(runStartX), pdfFmt(ty))
		fmt.Fprintf(&p.stream, "<%s> Tj\nET\n", cidHex.String())
		cidHex.Reset()
		curSub = nil
	}

	flushFallback := func() {
		if fbBuf.Len() == 0 {
			return
		}
		fontName := p.ensureFontObj(p.doc.type1FallbackObjID(pdfBaseFontName(op.Font)))
		wantTr := 0
		if stroke {
			wantTr = 1
		}
		p.stream.WriteString("BT\n")
		if wantTr != curTr {
			fmt.Fprintf(&p.stream, "%d Tr\n", wantTr)
			curTr = wantTr
		}
		fmt.Fprintf(&p.stream, "/%s %s Tf\n1 0 0 -1 %s %s Tm\n(%s) Tj\nET\n",
			fontName, pdfFmt(size), pdfFmt(runStartX), pdfFmt(ty), fbBuf.String())
		fbBuf.Reset()
	}

	for _, r := range op.Text {
		if r == '\r' || r == '\n' {
			continue
		}
		if r == '\t' {
			r = ' '
		}
		face, srcGID, ok := resolvePDFTTFGlyph(r, mono, bold, op.Font.Italic)
		if !ok {
			r = '?'
			face, srcGID, ok = resolvePDFTTFGlyph(r, mono, bold, op.Font.Italic)
		}
		if !ok {
			// Host has no static TrueType font at all; emit minimal WinAnsi fallback.
			flushCID()
			if fbBuf.Len() == 0 {
				runStartX = curX
			}
			fbBuf.WriteByte('?')
			curX += measureExportRuneWidth('?', op.Font)
			continue
		}
		flushFallback()
		sub := p.doc.ensureSubsetFont(face)
		synthBold := !stroke && bold && face.weightClass < 600
		if curSub != sub || curSynthBold != synthBold {
			flushCID()
			curSub = sub
			curSynthBold = synthBold
			runStartX = curX
		}
		cid := sub.addRune(r, srcGID)
		fmt.Fprintf(&cidHex, "%04X", cid)
		curX += float64(face.advanceWidth(srcGID)) / face.upm * size
	}
	flushCID()
	flushFallback()
	p.stream.WriteString("Q\n")
}

func (p *pdfPageWriter) emitImage(d *core.Drawing, op core.DrawOp, src *core.ImageSource) error {
	if src == nil {
		return nil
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
		return nil
	}

	if src.Offscreen != nil && src.Offscreen.Drawing != nil {
		ow, oh := float64(src.Offscreen.Size.Width), float64(src.Offscreen.Size.Height)
		if ow <= 0 || oh <= 0 {
			ow, oh = dw, dh
		}
		saved := p.state.clone()
		savedPath := slices.Clone(p.curPath)
		p.curPath = nil
		p.state.clips = append(p.state.clips, pdfClip{
			ops: []core.DrawOp{{Kind: core.DrawRect, X: float32(dx), Y: float32(dy), W: float32(dw), H: float32(dh)}},
			ctm: p.state.ctm,
		})
		sx, sy := dw/ow, dh/oh
		tx, ty := dx, dy
		if op.X2 > 0 && op.Y2 > 0 {
			sx, sy = dw/float64(op.X2), dh/float64(op.Y2)
			tx, ty = dx-float64(op.X1)*sx, dy-float64(op.Y1)*sy
		}
		p.state.ctm = p.state.ctm.mul(svgMatrix{a: sx, d: sy, e: tx, f: ty})
		err := p.walk(src.Offscreen.Drawing)
		p.state = saved
		p.curPath = savedPath
		return err
	}

	ref, ok, err := p.ensureImage(src, op.Tinted, op.Color)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if !p.beginClippedState(p.state.ctm) {
		return nil
	}
	if gs := p.ensureExtGState(p.state.alpha, p.state.alpha, pdfBlendMode(p.state.composite)); gs != "" {
		fmt.Fprintf(&p.stream, "/%s gs\n", gs)
	}
	placeX, placeY, placeW, placeH := dx, dy, dw, dh
	if op.X2 > 0 && op.Y2 > 0 && ref.w > 0 && ref.h > 0 {
		fmt.Fprintf(&p.stream, "%s %s %s %s re W n\n", pdfFmt(dx), pdfFmt(dy), pdfFmt(dw), pdfFmt(dh))
		sx, sy, sw, sh := float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2)
		scaleX, scaleY := dw/sw, dh/sh
		placeX = dx - sx*scaleX
		placeY = dy - sy*scaleY
		placeW = ref.w * scaleX
		placeH = ref.h * scaleY
	}
	// Map PDF image unit square (row 0 at v=1) into top-left rect (dy at top, dy+dh at bottom).
	fmt.Fprintf(&p.stream, "%s 0 0 %s %s %s cm\n/%s Do\nQ\n",
		pdfFmt(placeW), pdfFmt(-placeH), pdfFmt(placeX), pdfFmt(placeY+placeH), ref.name)
	return nil
}

func (p *pdfPageWriter) emitAtlas(d *core.Drawing, op core.DrawOp) error {
	src := d.Image(&op)
	if src == nil {
		return nil
	}
	for _, sp := range d.AtlasSprites(&op) {
		saved := p.state.clone()
		t := sp.Transform
		p.state.ctm = p.state.ctm.mul(svgMatrix{
			a: float64(t.A), b: float64(t.B),
			c: float64(t.C), d: float64(t.D),
			e: float64(t.TX), f: float64(t.TY),
		})
		tinted := false
		if sp.Color != 0 && sp.Color != core.RGB(0xffffff) {
			tinted = true
			p.state.alpha = svgClamp01(p.state.alpha * float64(sp.Color&0xff) / 255)
		}
		tileOp := core.DrawOp{
			Kind:       core.DrawImage,
			ImageIndex: op.ImageIndex,
			W:          float32(sp.Rect.Size.Width),
			H:          float32(sp.Rect.Size.Height),
			X1:         float32(sp.Rect.Origin.X),
			Y1:         float32(sp.Rect.Origin.Y),
			X2:         float32(sp.Rect.Size.Width),
			Y2:         float32(sp.Rect.Size.Height),
			Tinted:     tinted,
			Color:      sp.Color,
		}
		if err := p.emitImage(d, tileOp, src); err != nil {
			p.state = saved
			return err
		}
		p.state = saved
	}
	return nil
}

func (p *pdfPageWriter) emitClear(op core.DrawOp) {
	x, y, cw, ch := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
	if cw <= 0 || ch <= 0 {
		return
	}
	if p.state.ctm.isIdentity() && len(p.state.clips) == 0 && x <= 0 && y <= 0 && x+cw >= p.width && y+ch >= p.height {
		p.stream.Reset()
		fmt.Fprintf(&p.stream, "1 0 0 -1 0 %s cm\n", pdfFmt(p.height))
		if p.bg != nil && (*p.bg)&0xff != 0 {
			fmt.Fprintf(&p.stream, "q\n%s rg\n0 0 %s %s re f\nQ\n", pdfRGB(*p.bg), pdfFmt(p.width), pdfFmt(p.height))
		}
		return
	}
	if !p.beginClippedState(p.state.ctm) {
		return
	}
	c := core.RGB(0xffffff)
	if p.bg != nil && (*p.bg)&0xff != 0 {
		c = *p.bg
	}
	fmt.Fprintf(&p.stream, "%s rg\n%s %s %s %s re f\nQ\n", pdfRGB(c), pdfFmt(x), pdfFmt(y), pdfFmt(cw), pdfFmt(ch))
}

func (p *pdfPageWriter) ensureFontObj(objID int) string {
	if name, ok := p.fonts[objID]; ok {
		return name
	}
	name := "F" + strconv.Itoa(len(p.fontList)+1)
	p.fonts[objID] = name
	p.fontList = append(p.fontList, objID)
	return name
}

func (p *pdfPageWriter) ensureExtGState(ca, CA float64, mode string) string {
	return p.ensureExtGStateSMask(ca, CA, mode, 0)
}

func (p *pdfPageWriter) ensureExtGStateSMask(ca, CA float64, mode string, smaskID int) string {
	qca := int(math.Round(svgClamp01(ca) * 1000))
	qCA := int(math.Round(svgClamp01(CA) * 1000))
	if qca == 1000 && qCA == 1000 && mode == "" && smaskID == 0 {
		return ""
	}
	key := pdfGSKey{ca: qca, CA: qCA, mode: mode, smaskID: smaskID}
	if name, ok := p.gstates[key]; ok {
		return name
	}
	name := "GS" + strconv.Itoa(len(p.gsList)+1)
	p.gstates[key] = name
	p.gsList = append(p.gsList, key)
	return name
}

func (p *pdfPageWriter) registerShading(objID int) string {
	p.nextSh++
	name := "Sh" + strconv.Itoa(p.nextSh)
	p.shadings[name] = objID
	p.shOrder = append(p.shOrder, name)
	return name
}

func (p *pdfPageWriter) ensureImage(src *core.ImageSource, tinted bool, tint core.Color) (pdfImageRef, bool, error) {
	key := src.Key()
	if tinted && tint != 0 && tint != core.RGB(0xffffff) {
		key += fmt.Sprintf("|tint:%08x", uint32(tint))
	}
	if ref, ok := p.imgCache[key]; ok {
		return ref, true, nil
	}

	var objID int
	var imgW, imgH int
	if len(src.Data) > 0 && pdfIsJPEG(src.Data) && !tinted {
		w, h, comps, err := pdfJPEGInfo(src.Data)
		if err != nil {
			return pdfImageRef{}, false, fmt.Errorf("pdf: invalid jpeg: %w", err)
		}
		cs := "DeviceRGB"
		decode := ""
		switch comps {
		case 1:
			cs = "DeviceGray"
		case 4:
			cs = "DeviceCMYK"
			decode = " /Decode [1 0 1 0 1 0 1 0]"
		}
		dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /DCTDecode%s /Length %d >>",
			w, h, cs, decode, len(src.Data))
		objID = p.doc.addStreamObj(dict, src.Data)
		imgW, imgH = w, h
	} else {
		var img image.Image
		var premul bool
		if src.Pixels != nil && !src.Pixels.Bounds().Empty() {
			px := src.Pixels
			if tinted && tint != 0 && tint != core.RGB(0xffffff) {
				px = tintRGBA(px, tint)
			}
			img = px
			premul = true
		} else if len(src.Data) > 0 && pdfIsPNG(src.Data) {
			decoded, err := png.Decode(bytes.NewReader(src.Data))
			if err != nil {
				return pdfImageRef{}, false, fmt.Errorf("pdf: invalid png: %w", err)
			}
			img = decoded
		} else {
			return pdfImageRef{}, false, nil
		}
		id, w, h, err := p.embedRasterImage(img, premul)
		if err != nil {
			return pdfImageRef{}, false, err
		}
		objID, imgW, imgH = id, w, h
	}

	p.nextIm++
	name := "Im" + strconv.Itoa(p.nextIm)
	p.xobjects[name] = objID
	p.xoOrder = append(p.xoOrder, name)
	natW, natH := float64(imgW), float64(imgH)
	if src.Size.Width > 0 && src.Size.Height > 0 {
		natW, natH = float64(src.Size.Width), float64(src.Size.Height)
	}
	ref := pdfImageRef{name: name, w: natW, h: natH}
	p.imgCache[key] = ref
	return ref, true, nil
}

func (p *pdfPageWriter) embedRasterImage(img image.Image, premul bool) (objID, w, h int, err error) {
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, 0, errors.New("pdf: empty raster image")
	}
	rgb := make([]byte, w*h*3)
	alpha := make([]byte, w*h)
	hasAlpha := false
	for y := range h {
		for x := range w {
			var r, g, bl, a uint8
			if premul {
				c := img.(*image.RGBA).RGBAAt(b.Min.X+x, b.Min.Y+y)
				a = c.A
				if a == 255 {
					r, g, bl = c.R, c.G, c.B
				} else if a > 0 {
					r = uint8(min(255, (uint32(c.R)*255+uint32(a)/2)/uint32(a)))
					g = uint8(min(255, (uint32(c.G)*255+uint32(a)/2)/uint32(a)))
					bl = uint8(min(255, (uint32(c.B)*255+uint32(a)/2)/uint32(a)))
				}
			} else {
				cr, cg, cb, ca := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				a = uint8(ca >> 8)
				if ca == 0xffff {
					r, g, bl = uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
				} else if ca > 0 {
					r = uint8(min(255, (cr*255+ca/2)/ca))
					g = uint8(min(255, (cg*255+ca/2)/ca))
					bl = uint8(min(255, (cb*255+ca/2)/ca))
				}
			}
			idx := y*w + x
			rgb[idx*3+0] = r
			rgb[idx*3+1] = g
			rgb[idx*3+2] = bl
			alpha[idx] = a
			if a < 255 {
				hasAlpha = true
			}
		}
	}

	zRGB, err := pdfFlate(rgb)
	if err != nil {
		return 0, 0, 0, err
	}
	smaskRef := ""
	if hasAlpha {
		zAlpha, err := pdfFlate(alpha)
		if err != nil {
			return 0, 0, 0, err
		}
		smaskDict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>",
			w, h, len(zAlpha))
		smaskID := p.doc.addStreamObj(smaskDict, zAlpha)
		smaskRef = fmt.Sprintf(" /SMask %d 0 R", smaskID)
	}
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode%s /Length %d >>",
		w, h, smaskRef, len(zRGB))
	return p.doc.addStreamObj(dict, zRGB), w, h, nil
}

func pdfFlate(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(data); err != nil {
		zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pdfIsPNG(data []byte) bool {
	return len(data) >= 8 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G'
}

func pdfIsJPEG(data []byte) bool {
	return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
}

func pdfJPEGInfo(data []byte) (width, height, components int, err error) {
	if !pdfIsJPEG(data) {
		return 0, 0, 0, errors.New("missing JPEG SOI")
	}
	i := 2
	for i+1 < len(data) {
		if data[i] != 0xff {
			i++
			continue
		}
		for i < len(data) && data[i] == 0xff {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		if marker == 0xd8 || marker == 0xd9 || marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if i+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			return 0, 0, 0, errors.New("truncated JPEG segment")
		}
		// SOF0..SOF3, SOF5..SOF7, SOF9..SOF11, SOF13..SOF15
		if (marker >= 0xc0 && marker <= 0xc3) || (marker >= 0xc5 && marker <= 0xc7) ||
			(marker >= 0xc9 && marker <= 0xcb) || (marker >= 0xcd && marker <= 0xcf) {
			if segLen < 8 {
				return 0, 0, 0, errors.New("truncated JPEG SOF")
			}
			height = int(binary.BigEndian.Uint16(data[i+3 : i+5]))
			width = int(binary.BigEndian.Uint16(data[i+5 : i+7]))
			components = int(data[i+7])
			if width <= 0 || height <= 0 || (components != 1 && components != 3 && components != 4) {
				return 0, 0, 0, errors.New("unsupported JPEG dimensions or components")
			}
			return width, height, components, nil
		}
		i += segLen
	}
	return 0, 0, 0, errors.New("JPEG SOF marker not found")
}

func pdfUniformPath(segs []pdfPathSeg) (bool, svgMatrix) {
	if len(segs) == 0 {
		return true, svgIdentity
	}
	first := segs[0].ctm
	for _, s := range segs[1:] {
		if s.ctm != first {
			return false, svgIdentity
		}
	}
	return true, first
}

func pdfPathData(segs []pdfPathSeg, applyCTM bool) string {
	var b strings.Builder
	var curX, curY float64
	hasPoint := false
	pt := func(m svgMatrix, x, y float64) (float64, float64) {
		if !applyCTM {
			return x, y
		}
		return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
	}
	moveTo := func(x, y float64) {
		fmt.Fprintf(&b, "%s %s m\n", pdfFmt(x), pdfFmt(y))
		curX, curY = x, y
		hasPoint = true
	}
	lineTo := func(x, y float64) {
		fmt.Fprintf(&b, "%s %s l\n", pdfFmt(x), pdfFmt(y))
		curX, curY = x, y
		hasPoint = true
	}
	cubicTo := func(x1, y1, x2, y2, x, y float64) {
		fmt.Fprintf(&b, "%s %s %s %s %s %s c\n",
			pdfFmt(x1), pdfFmt(y1), pdfFmt(x2), pdfFmt(y2), pdfFmt(x), pdfFmt(y))
		curX, curY = x, y
		hasPoint = true
	}

	for _, seg := range segs {
		op := seg.op
		m := svgIdentity
		if applyCTM {
			m = seg.ctm
		}
		switch op.Kind {
		case core.DrawMoveTo:
			x, y := pt(m, float64(op.X), float64(op.Y))
			moveTo(x, y)
		case core.DrawLineTo:
			x, y := pt(m, float64(op.X), float64(op.Y))
			if !hasPoint {
				moveTo(x, y)
			} else {
				lineTo(x, y)
			}
		case core.DrawQuadTo:
			qx, qy := pt(m, float64(op.X1), float64(op.Y1))
			ex, ey := pt(m, float64(op.X), float64(op.Y))
			c1x := curX + 2.0/3.0*(qx-curX)
			c1y := curY + 2.0/3.0*(qy-curY)
			c2x := ex + 2.0/3.0*(qx-ex)
			c2y := ey + 2.0/3.0*(qy-ey)
			cubicTo(c1x, c1y, c2x, c2y, ex, ey)
		case core.DrawCubicTo:
			x1, y1 := pt(m, float64(op.X1), float64(op.Y1))
			x2, y2 := pt(m, float64(op.X2), float64(op.Y2))
			ex, ey := pt(m, float64(op.X), float64(op.Y))
			cubicTo(x1, y1, x2, y2, ex, ey)
		case core.DrawClosePath:
			b.WriteString("h\n")
			hasPoint = false
		case core.DrawRect:
			x, y, rw, rh := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			if !applyCTM {
				fmt.Fprintf(&b, "%s %s %s %s re\n", pdfFmt(x), pdfFmt(y), pdfFmt(rw), pdfFmt(rh))
			} else {
				x0, y0 := pt(m, x, y)
				x1, y1 := pt(m, x+rw, y)
				x2, y2 := pt(m, x+rw, y+rh)
				x3, y3 := pt(m, x, y+rh)
				moveTo(x0, y0)
				lineTo(x1, y1)
				lineTo(x2, y2)
				lineTo(x3, y3)
				b.WriteString("h\n")
			}
			hasPoint = false
		case core.DrawRoundRect:
			x, y, rw, rh := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			r := math.Max(0, math.Min(float64(op.R), math.Min(rw/2, rh/2)))
			if r <= 0 {
				if !applyCTM {
					fmt.Fprintf(&b, "%s %s %s %s re\n", pdfFmt(x), pdfFmt(y), pdfFmt(rw), pdfFmt(rh))
				} else {
					x0, y0 := pt(m, x, y)
					x1, y1 := pt(m, x+rw, y)
					x2, y2 := pt(m, x+rw, y+rh)
					x3, y3 := pt(m, x, y+rh)
					moveTo(x0, y0)
					lineTo(x1, y1)
					lineTo(x2, y2)
					lineTo(x3, y3)
					b.WriteString("h\n")
				}
			} else {
				const k = 0.552284749831
				kr := r * k
				sx, sy := pt(m, x+r, y)
				moveTo(sx, sy)
				lx, ly := pt(m, x+rw-r, y)
				lineTo(lx, ly)
				c1x, c1y := pt(m, x+rw-r+kr, y)
				c2x, c2y := pt(m, x+rw, y+r-kr)
				ex, ey := pt(m, x+rw, y+r)
				cubicTo(c1x, c1y, c2x, c2y, ex, ey)
				lx, ly = pt(m, x+rw, y+rh-r)
				lineTo(lx, ly)
				c1x, c1y = pt(m, x+rw, y+rh-r+kr)
				c2x, c2y = pt(m, x+rw-r+kr, y+rh)
				ex, ey = pt(m, x+rw-r, y+rh)
				cubicTo(c1x, c1y, c2x, c2y, ex, ey)
				lx, ly = pt(m, x+r, y+rh)
				lineTo(lx, ly)
				c1x, c1y = pt(m, x+r-kr, y+rh)
				c2x, c2y = pt(m, x, y+rh-r+kr)
				ex, ey = pt(m, x, y+rh-r)
				cubicTo(c1x, c1y, c2x, c2y, ex, ey)
				lx, ly = pt(m, x, y+r)
				lineTo(lx, ly)
				c1x, c1y = pt(m, x, y+r-kr)
				c2x, c2y = pt(m, x+r-kr, y)
				ex, ey = pt(m, x+r, y)
				cubicTo(c1x, c1y, c2x, c2y, ex, ey)
				b.WriteString("h\n")
			}
			hasPoint = false
		case core.DrawEllipse:
			cx, cy, rx, ry := float64(op.X), float64(op.Y), float64(op.R), float64(op.RY)
			if rx <= 0 || ry <= 0 {
				continue
			}
			const k = 0.552284749831
			kx, ky := rx*k, ry*k
			sx, sy := pt(m, cx+rx, cy)
			moveTo(sx, sy)
			c1x, c1y := pt(m, cx+rx, cy+ky)
			c2x, c2y := pt(m, cx+kx, cy+ry)
			ex, ey := pt(m, cx, cy+ry)
			cubicTo(c1x, c1y, c2x, c2y, ex, ey)
			c1x, c1y = pt(m, cx-kx, cy+ry)
			c2x, c2y = pt(m, cx-rx, cy+ky)
			ex, ey = pt(m, cx-rx, cy)
			cubicTo(c1x, c1y, c2x, c2y, ex, ey)
			c1x, c1y = pt(m, cx-rx, cy-ky)
			c2x, c2y = pt(m, cx-kx, cy-ry)
			ex, ey = pt(m, cx, cy-ry)
			cubicTo(c1x, c1y, c2x, c2y, ex, ey)
			c1x, c1y = pt(m, cx+kx, cy-ry)
			c2x, c2y = pt(m, cx+rx, cy-ky)
			ex, ey = pt(m, cx+rx, cy)
			cubicTo(c1x, c1y, c2x, c2y, ex, ey)
			b.WriteString("h\n")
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
			if hasPoint {
				lineTo(sx, sy)
			} else {
				moveTo(sx, sy)
			}
			steps := max(1, int(math.Ceil(math.Abs(delta)/(math.Pi/2))))
			step := delta / float64(steps)
			alpha := 4.0 / 3.0 * math.Tan(step/4.0)
			ang := a0
			for range steps {
				next := ang + step
				c0, s0 := math.Cos(ang), math.Sin(ang)
				c1, s1 := math.Cos(next), math.Sin(next)
				c1x, c1y := pt(m, cx+r*(c0-alpha*s0), cy+r*(s0+alpha*c0))
				c2x, c2y := pt(m, cx+r*(c1+alpha*s1), cy+r*(s1-alpha*c1))
				ex, ey := pt(m, cx+r*c1, cy+r*s1)
				cubicTo(c1x, c1y, c2x, c2y, ex, ey)
				ang = next
			}
		}
	}
	return b.String()
}

func pdfRelativeMatrix(from, to svgMatrix) (svgMatrix, bool) {
	if from == to {
		return svgIdentity, true
	}
	if from.isIdentity() {
		return to, true
	}
	det := from.a*from.d - from.b*from.c
	if math.Abs(det) < 1e-12 {
		return svgIdentity, false
	}
	inv := svgMatrix{
		a: from.d / det,
		b: -from.b / det,
		c: -from.c / det,
		d: from.a / det,
		e: (from.c*from.f - from.d*from.e) / det,
		f: (from.b*from.e - from.a*from.f) / det,
	}
	return inv.mul(to), true
}

func pdfMatrixStr(m svgMatrix) string {
	return fmt.Sprintf("%s %s %s %s %s %s",
		pdfFmt(m.a), pdfFmt(m.b), pdfFmt(m.c), pdfFmt(m.d), pdfFmt(m.e), pdfFmt(m.f))
}

func pdfFmt(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	rounded := math.Round(v*10000) / 10000
	if rounded == 0 {
		return "0"
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func pdfRGB(c core.Color) string {
	return fmt.Sprintf("%s %s %s",
		pdfFmt(float64(c>>24&0xff)/255),
		pdfFmt(float64(c>>16&0xff)/255),
		pdfFmt(float64(c>>8&0xff)/255))
}

// pdfBaseFontName is retained for the zero-TTF fallback and temporary Wave 2
// compatibility (export_r3_test.go asserts Courier weight/italic mapping).
func pdfBaseFontName(f core.Font) string {
	bold := f.Weight >= core.FontWeightSemibold
	mono := f.Family == core.FontMonospace
	switch {
	case mono && bold && f.Italic:
		return "Courier-BoldOblique"
	case mono && bold:
		return "Courier-Bold"
	case mono && f.Italic:
		return "Courier-Oblique"
	case mono:
		return "Courier"
	case bold && f.Italic:
		return "Helvetica-BoldOblique"
	case bold:
		return "Helvetica-Bold"
	case f.Italic:
		return "Helvetica-Oblique"
	default:
		return "Helvetica"
	}
}

func pdfBlendMode(c core.CompositeOp) string {
	b, ok := c.Blend()
	if !ok {
		return ""
	}
	switch b.Name() {
	case "multiply":
		return "Multiply"
	case "screen":
		return "Screen"
	case "overlay":
		return "Overlay"
	case "darken":
		return "Darken"
	case "lighten":
		return "Lighten"
	case "color-dodge":
		return "ColorDodge"
	case "color-burn":
		return "ColorBurn"
	case "hard-light":
		return "HardLight"
	case "soft-light":
		return "SoftLight"
	case "difference":
		return "Difference"
	case "exclusion":
		return "Exclusion"
	case "hue":
		return "Hue"
	case "saturation":
		return "Saturation"
	case "color":
		return "Color"
	case "luminosity":
		return "Luminosity"
	default:
		return ""
	}
}
