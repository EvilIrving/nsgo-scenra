package scenraview

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// svgFillKey caches derived filled SVGs per source pointer and resolved fill color.
type svgFillKey struct {
	src  *core.SVG
	fill string
}

var svgFillCache = struct {
	sync.Mutex
	m map[svgFillKey]*core.SVG
}{m: map[svgFillKey]*core.SVG{}}

// svgResolveVars substitutes var(--name) and var(--name, fallback) references
// in raw SVG markup using vars (in modes adjusted for dark) and base's palette
// and tokens. Unknown references without fallbacks stay untouched.
func svgResolveVars(raw string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) string {
	if !strings.Contains(raw, "var(") {
		return raw
	}
	lookup := svgNewVarLookup(vars, modes, dark, base)
	return svgResolveVarsWith(raw, lookup)
}

// svgApplyIconFill returns a derived *core.SVG with the fill-* class applied
// to src's vector shapes when class specifies a fill other than fill-none or
// fill-inherit. Lucide icons ship with fill="none" stroke="currentColor", and
// NSGo's core.Icon only forwards Style.Color (text-*) as currentColor while
// ignoring Style.Fill. Because core.SVG hides its raw XML, vector shapes are
// reconstructed from Draw ops when a fill must be applied.
func svgApplyIconFill(src *core.SVG, class string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) *core.SVG {
	if src == nil {
		return nil
	}
	fill, ok := svgIconFillColor(class, vars, modes, dark, base)
	if !ok {
		return src
	}
	key := svgFillKey{src: src, fill: fill}
	svgFillCache.Lock()
	if cached, hit := svgFillCache.m[key]; hit {
		svgFillCache.Unlock()
		return cached
	}
	svgFillCache.Unlock()

	xmlBytes, ok := svgDrawToXML(src, fill)
	if !ok {
		return src
	}
	derived, err := core.ParseSVG(xmlBytes)
	if err != nil {
		return src
	}
	svgFillCache.Lock()
	if len(svgFillCache.m) > 256 {
		clear(svgFillCache.m)
	}
	svgFillCache.m[key] = derived
	svgFillCache.Unlock()
	return derived
}

// svgIconFillColor resolves the winning fill-* utility from class for the
// given appearance. It returns ok=false when no fill is set or when the
// winning utility is fill-none or fill-inherit.
func svgIconFillColor(class string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (string, bool) {
	if !strings.Contains(class, "fill-") {
		return "", false
	}
	type fillChoice struct {
		set  bool
		none bool
		css  string
	}
	var baseChoice, darkChoice fillChoice
	for _, word := range strings.Fields(class) {
		variants, utility := splitClassVariantTokens(word)
		utility = strings.Trim(utility, "!")
		value, isFill := strings.CutPrefix(utility, "fill-")
		if !isFill || value == "" {
			continue
		}
		isDark := false
		switch len(variants) {
		case 0:
		case 1:
			if variants[0] != "dark" {
				continue
			}
			isDark = true
		default:
			continue
		}
		var next fillChoice
		if value == "none" || value == "inherit" {
			next = fillChoice{set: true, none: true}
		} else if _, css, isCurrent, ok := svgResolveColorToken(value, vars, modes, dark, base); ok {
			if isCurrent {
				css = "currentColor"
			}
			next = fillChoice{set: true, css: css}
		} else {
			continue
		}
		if isDark {
			darkChoice = next
		} else {
			baseChoice = next
		}
	}
	chosen := baseChoice
	if dark && darkChoice.set {
		chosen = darkChoice
	}
	if !chosen.set || chosen.none || chosen.css == "" {
		return "", false
	}
	return chosen.css, true
}

func svgActiveModes(modes []string, dark bool) []string {
	out := make([]string, 0, len(modes)+1)
	for _, m := range modes {
		if m != "light" && m != "dark" {
			out = append(out, m)
		}
	}
	if dark {
		return append(out, "dark")
	}
	return append(out, "light")
}

func svgThemeOrDefault(base *core.Theme) *core.Theme {
	if base != nil {
		return base
	}
	return core.DefaultTheme()
}

func svgPaletteColor(p *core.Palette, name string) (core.Color, bool) {
	if c, ok := p.Color(name); ok && c != 0 {
		return c, true
	}
	if camel := svgCamel(name); camel != name {
		if c, ok := p.Color(camel); ok && c != 0 {
			return c, true
		}
	}
	return 0, false
}

func svgThemeLookup(theme *core.Theme, dark bool) func(name string) (flowfile.Value, bool) {
	p := &theme.Light
	if dark {
		p = &theme.Dark
	}
	return func(name string) (flowfile.Value, bool) {
		c, ok := svgPaletteColor(p, name)
		if !ok {
			return flowfile.Value{}, false
		}
		return flowfile.Value{Kind: flowfile.ColorValue, Color: flowfile.RGBAColor(uint32(c))}, true
	}
}

func svgNewVarLookup(vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) func(name string) (string, bool) {
	theme := svgThemeOrDefault(base)
	p := &theme.Light
	if dark {
		p = &theme.Dark
	}
	var resolved flowfile.Resolved
	resolvedOK := false
	ensureResolved := func() {
		if resolvedOK {
			return
		}
		resolvedOK = true
		if vars != nil {
			resolved = vars.Resolve(svgActiveModes(modes, dark), svgThemeLookup(theme, dark))
		}
	}
	return func(name string) (string, bool) {
		if name == "" {
			return "", false
		}
		ensureResolved()
		if v, ok := resolved.Values[name]; ok {
			if v.Kind == flowfile.ColorValue {
				return svgFormatFlowColor(v.Color), true
			}
			return v.String(), true
		}
		if c, ok := svgPaletteColor(p, name); ok {
			return colorFormatCSS(c), true
		}
		if theme.Tokens != nil {
			if tok, ok := theme.Tokens[name]; ok && tok != "" {
				return tok, true
			}
		}
		return "", false
	}
}

func svgResolveVarsWith(raw string, lookup func(name string) (string, bool)) string {
	if !strings.Contains(raw, "var(") {
		return raw
	}
	var b strings.Builder
	last := 0
	for i := 0; i < len(raw); {
		at := strings.Index(raw[i:], "var(")
		if at < 0 {
			break
		}
		start := i + at
		if start > 0 && svgIsIdentByte(raw[start-1]) {
			i = start + 4
			continue
		}
		end := svgMatchParen(raw, start+3)
		if end < 0 {
			break
		}
		args := raw[start+4 : end]
		namePart, fallback, hasFallback := svgCutTopComma(args)
		namePart = strings.TrimSpace(namePart)
		replacement := raw[start : end+1]
		if varName, ok := strings.CutPrefix(namePart, "--"); ok && varName != "" {
			if val, found := lookup(varName); found {
				replacement = val
			} else if hasFallback {
				replacement = svgResolveVarsWith(strings.TrimSpace(fallback), lookup)
			}
		}
		b.WriteString(raw[last:start])
		b.WriteString(replacement)
		last = end + 1
		i = end + 1
	}
	if last == 0 {
		return raw
	}
	b.WriteString(raw[last:])
	return b.String()
}

func svgIsIdentByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

func svgMatchParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func svgCutTopComma(s string) (before, after string, ok bool) {
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				return s[:i], s[i+1:], true
			}
		}
	}
	return s, "", false
}

func svgCutModifier(v string) (name, mod string, hasMod bool) {
	depth := 0
	for i := len(v) - 1; i >= 0; i-- {
		switch v[i] {
		case ']', ')':
			depth++
		case '[', '(':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return v[:i], v[i+1:], true
			}
		}
	}
	return v, "", false
}

func svgArbitrary(v string) (string, bool) {
	if len(v) >= 2 && v[0] == '[' && v[len(v)-1] == ']' {
		return v[1 : len(v)-1], true
	}
	return "", false
}

func svgUnescapeArbitrary(a string) string {
	if !strings.ContainsRune(a, '_') && !strings.ContainsRune(a, '\\') {
		return a
	}
	var b strings.Builder
	b.Grow(len(a))
	for i := 0; i < len(a); i++ {
		if a[i] == '\\' && i+1 < len(a) && a[i+1] == '_' {
			b.WriteByte('_')
			i++
			continue
		}
		if a[i] == '_' {
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(a[i])
	}
	return b.String()
}

// svgResolveColorToken resolves a Tailwind color operand (such as warning,
// orange-500/50, [#C8FF2E8C], (--brand), or current) in the active modes.
func svgResolveColorToken(raw string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (color core.Color, css string, isCurrent bool, ok bool) {
	name, mod, hasMod := svgCutModifier(raw)
	alpha := 1.0
	if hasMod {
		a, valid := colorParseOpacity(mod)
		if !valid {
			return 0, "", false, false
		}
		alpha = a
	}
	if name == "current" {
		return 0, "currentColor", true, true
	}
	theme := svgThemeOrDefault(base)
	p := &theme.Light
	if dark {
		p = &theme.Dark
	}
	if inner, isArb := svgArbitrary(name); isArb {
		inner = strings.TrimPrefix(inner, "color:")
		if strings.HasPrefix(inner, "length:") || strings.HasPrefix(inner, "number:") {
			return 0, "", false, false
		}
		inner = svgUnescapeArbitrary(inner)
		if strings.Contains(inner, "var(") {
			inner = svgResolveVarsWith(inner, svgNewVarLookup(vars, modes, dark, theme))
		}
		cv, err := core.ParseColorValue(inner)
		if err != nil {
			return 0, "", false, false
		}
		if cv.Deferred.IsSet() {
			return 0, "currentColor", true, true
		}
		c := cv.Color
		if c == 0 {
			c = core.Transparent
		}
		if hasMod {
			c = colorScaleAlpha(c, alpha)
		}
		return c, colorFormatCSS(c), false, true
	}
	if inner, isVar := strings.CutPrefix(name, "(--"); isVar && strings.HasSuffix(inner, ")") {
		varName := strings.TrimPrefix(strings.TrimSuffix(inner, ")"), "color:")
		return svgLookupNamedColor(varName, hasMod, alpha, vars, modes, dark, theme, p)
	}
	if c, hit := colorLookupTailwind(name); hit {
		if hasMod {
			c = colorScaleAlpha(c, alpha)
		}
		return c, colorFormatCSS(c), false, true
	}
	return svgLookupNamedColor(name, hasMod, alpha, vars, modes, dark, theme, p)
}

func svgLookupNamedColor(name string, hasMod bool, alpha float64, vars *flowfile.Variables, modes []string, dark bool, theme *core.Theme, p *core.Palette) (core.Color, string, bool, bool) {
	if name == "" {
		return 0, "", false, false
	}
	if vars != nil && vars.Has(name) {
		r := vars.Resolve(svgActiveModes(modes, dark), svgThemeLookup(theme, dark))
		if v, ok := r.Values[name]; ok && v.Kind == flowfile.ColorValue {
			if !hasMod {
				c := core.Color(v.Color.RGBA())
				if c == 0 {
					c = core.Transparent
				}
				return c, svgFormatFlowColor(v.Color), false, true
			}
			c := colorScaleAlpha(core.Color(v.Color.RGBA()), alpha)
			return c, colorFormatCSS(c), false, true
		}
	}
	if c, ok := svgPaletteColor(p, name); ok {
		if hasMod {
			c = colorScaleAlpha(c, alpha)
		}
		return c, colorFormatCSS(c), false, true
	}
	return 0, "", false, false
}

func svgCamel(s string) string {
	if !strings.ContainsRune(s, '-') {
		return s
	}
	parts := strings.Split(s, "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

func svgFormatFlowColor(c flowfile.Color) string {
	v := c.RGBA()
	if v&0xff == 0 {
		return "rgba(0,0,0,0)"
	}
	r, g, b := v>>24&0xff, v>>16&0xff, v>>8&0xff
	if v&0xff == 0xff {
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	a := math.Max(0, math.Min(1, c.A))
	alpha := math.Round(a*10000) / 10000
	return fmt.Sprintf("rgba(%d,%d,%d,%s)", r, g, b, strconv.FormatFloat(alpha, 'f', -1, 64))
}

type svgMatrix struct {
	a, b, c, d, e, f float64
}

var svgIdentity = svgMatrix{a: 1, d: 1}

func (m svgMatrix) mul(n svgMatrix) svgMatrix {
	return svgMatrix{
		a: m.a*n.a + m.c*n.b,
		b: m.b*n.a + m.d*n.b,
		c: m.a*n.c + m.c*n.d,
		d: m.b*n.c + m.d*n.d,
		e: m.a*n.e + m.c*n.f + m.e,
		f: m.b*n.e + m.d*n.f + m.f,
	}
}

func (m svgMatrix) isIdentity() bool {
	const eps = 1e-5
	return math.Abs(m.a-1) < eps && math.Abs(m.b) < eps &&
		math.Abs(m.c) < eps && math.Abs(m.d-1) < eps &&
		math.Abs(m.e) < eps && math.Abs(m.f) < eps
}

type svgDrawState struct {
	ctm           svgMatrix
	alpha         float32
	lineWidth     float32
	lineCap       core.LineCap
	lineJoin      core.LineJoin
	dash          []float32
	dashOffset    float32
	strokeColor   core.Color
	strokeCurrent bool
}

type svgStrokeSnap struct {
	color      core.Color
	current    bool
	width      float32
	cap        core.LineCap
	join       core.LineJoin
	dash       []float32
	dashOffset float32
	alpha      float32
}

// svgDrawToXML records src into two Drawing buffers with distinct sentinel
// colors so currentColor paints remain distinguishable from fixed colors, then
// emits valid SVG XML with fill applied to every painted vector shape.
func svgDrawToXML(src *core.SVG, fill string) ([]byte, bool) {
	if src == nil || fill == "" {
		return nil, false
	}
	sw, sh := src.Size()
	if sw <= 0 || sh <= 0 {
		return nil, false
	}
	const (
		sentinelA core.Color = 0x010203ff
		sentinelB core.Color = 0xfefdfcff
	)
	box := core.Size{Width: sw, Height: sh}
	d1 := core.NewDrawing(nil)
	d2 := core.NewDrawing(nil)
	src.Draw(d1, box, sentinelA)
	src.Draw(d2, box, sentinelB)
	if len(d1.Ops) == 0 || len(d1.Ops) != len(d2.Ops) {
		return nil, false
	}

	var shapes strings.Builder
	escapedFill := svgEscapeAttr(fill)
	state := svgDrawState{ctm: svgIdentity, alpha: 1, lineWidth: 1}
	var stack []svgDrawState
	var curPath []core.DrawOp
	shapeCTM := svgIdentity
	isClip := false
	didFill := false
	fillEvenOdd := false
	fillAlpha := float32(1)
	didStroke := false
	var strokeSnap svgStrokeSnap
	emitted := 0

	flush := func() {
		if !isClip && len(curPath) > 0 && (didFill || didStroke) {
			if svgWriteShape(&shapes, curPath, shapeCTM, escapedFill, didFill, fillEvenOdd, fillAlpha, didStroke, strokeSnap) {
				emitted++
			}
		}
		curPath = nil
		isClip = false
		didFill = false
		fillEvenOdd = false
		fillAlpha = 1
		didStroke = false
		strokeSnap = svgStrokeSnap{}
	}

	for i, op := range d1.Ops {
		switch op.Kind {
		case core.DrawSave:
			cp := state
			if len(state.dash) > 0 {
				cp.dash = append([]float32(nil), state.dash...)
			}
			stack = append(stack, cp)
		case core.DrawRestore:
			if len(stack) > 0 {
				state = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case core.DrawTranslate:
			state.ctm = state.ctm.mul(svgMatrix{a: 1, d: 1, e: float64(op.X), f: float64(op.Y)})
		case core.DrawScale:
			state.ctm = state.ctm.mul(svgMatrix{a: float64(op.X), d: float64(op.Y)})
		case core.DrawRotate:
			sn, cs := math.Sincos(float64(op.A))
			state.ctm = state.ctm.mul(svgMatrix{a: cs, b: sn, c: -sn, d: cs})
		case core.DrawTransform:
			state.ctm = state.ctm.mul(svgMatrix{
				a: float64(op.X1), b: float64(op.Y1),
				c: float64(op.X2), d: float64(op.Y2),
				e: float64(op.X), f: float64(op.Y),
			})
		case core.DrawSetTransform:
			state.ctm = svgMatrix{
				a: float64(op.X1), b: float64(op.Y1),
				c: float64(op.X2), d: float64(op.Y2),
				e: float64(op.X), f: float64(op.Y),
			}
		case core.DrawAlpha:
			state.alpha *= op.A
		case core.DrawBeginPath:
			flush()
			shapeCTM = state.ctm
		case core.DrawMoveTo, core.DrawLineTo, core.DrawQuadTo, core.DrawCubicTo,
			core.DrawArc, core.DrawRect, core.DrawRoundRect, core.DrawEllipse, core.DrawClosePath:
			curPath = append(curPath, op)
		case core.DrawClip:
			isClip = true
		case core.DrawFillColor:
			// Fill is replaced by the requested fill-* class.
		case core.DrawStrokeColor:
			state.strokeCurrent = d2.Ops[i].Color != op.Color
			state.strokeColor = op.Color
		case core.DrawLineWidth:
			state.lineWidth = op.W
		case core.DrawLineCap:
			state.lineCap = op.Cap
		case core.DrawLineJoin:
			state.lineJoin = op.Join
		case core.DrawLineDash:
			if op.Dash == nil || len(*op.Dash) == 0 {
				state.dash = nil
			} else {
				state.dash = append([]float32(nil), []float32(*op.Dash)...)
			}
		case core.DrawLineDashOffset:
			state.dashOffset = op.W
		case core.DrawFill:
			didFill = true
			fillEvenOdd = op.EvenOdd
			fillAlpha = state.alpha
		case core.DrawStroke:
			didStroke = true
			strokeSnap = svgStrokeSnap{
				color:      state.strokeColor,
				current:    state.strokeCurrent,
				width:      state.lineWidth,
				cap:        state.lineCap,
				join:       state.lineJoin,
				dash:       append([]float32(nil), state.dash...),
				dashOffset: state.dashOffset,
				alpha:      state.alpha,
			}
		case core.DrawImage, core.DrawFillText, core.DrawStrokeText,
			core.DrawFillGradient, core.DrawStrokeGradient:
			return nil, false
		}
	}
	flush()
	if emitted == 0 {
		return nil, false
	}

	var out strings.Builder
	wStr, hStr := svgFmtFloat(float64(sw)), svgFmtFloat(float64(sh))
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" fill="%s">%s</svg>`,
		wStr, hStr, wStr, hStr, escapedFill, shapes.String())
	return []byte(out.String()), true
}

func svgWriteShape(b *strings.Builder, ops []core.DrawOp, ctm svgMatrix, escapedFill string, didFill, fillEvenOdd bool, fillAlpha float32, didStroke bool, st svgStrokeSnap) bool {
	if !ctm.isIdentity() {
		fmt.Fprintf(b, `<g transform="matrix(%s %s %s %s %s %s)">`,
			svgFmtFloat(ctm.a), svgFmtFloat(ctm.b), svgFmtFloat(ctm.c),
			svgFmtFloat(ctm.d), svgFmtFloat(ctm.e), svgFmtFloat(ctm.f))
	}
	var wrote bool
	if len(ops) == 1 {
		switch op := ops[0]; op.Kind {
		case core.DrawRect:
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s"`,
				svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)),
				svgFmtFloat(float64(op.W)), svgFmtFloat(float64(op.H)))
			wrote = true
		case core.DrawRoundRect:
			r := svgFmtFloat(float64(op.R))
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" rx="%s" ry="%s"`,
				svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)),
				svgFmtFloat(float64(op.W)), svgFmtFloat(float64(op.H)), r, r)
			wrote = true
		case core.DrawEllipse:
			fmt.Fprintf(b, `<ellipse cx="%s" cy="%s" rx="%s" ry="%s"`,
				svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)),
				svgFmtFloat(float64(op.R)), svgFmtFloat(float64(op.RY)))
			wrote = true
		}
	}
	if !wrote {
		d := svgPathData(ops)
		if d == "" {
			if !ctm.isIdentity() {
				b.WriteString(`</g>`)
			}
			return false
		}
		fmt.Fprintf(b, `<path d="%s"`, d)
	}
	fmt.Fprintf(b, ` fill="%s"`, escapedFill)
	if didFill && fillEvenOdd {
		b.WriteString(` fill-rule="evenodd"`)
	}
	if didFill && fillAlpha < 1 {
		fmt.Fprintf(b, ` fill-opacity="%s"`, svgFmtFloat(float64(fillAlpha)))
	}
	if didStroke {
		stroke := colorFormatCSS(st.color)
		if st.current {
			stroke = "currentColor"
		}
		fmt.Fprintf(b, ` stroke="%s" stroke-width="%s"`, svgEscapeAttr(stroke), svgFmtFloat(float64(st.width)))
		switch st.cap {
		case core.CapRound:
			b.WriteString(` stroke-linecap="round"`)
		case core.CapSquare:
			b.WriteString(` stroke-linecap="square"`)
		}
		switch st.join {
		case core.JoinRound:
			b.WriteString(` stroke-linejoin="round"`)
		case core.JoinBevel:
			b.WriteString(` stroke-linejoin="bevel"`)
		}
		if len(st.dash) > 0 {
			b.WriteString(` stroke-dasharray="`)
			for i, v := range st.dash {
				if i > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(svgFmtFloat(float64(v)))
			}
			b.WriteByte('"')
		}
		if st.dashOffset != 0 {
			fmt.Fprintf(b, ` stroke-dashoffset="%s"`, svgFmtFloat(float64(st.dashOffset)))
		}
		if st.alpha < 1 {
			fmt.Fprintf(b, ` stroke-opacity="%s"`, svgFmtFloat(float64(st.alpha)))
		}
	}
	b.WriteString(`/>`)
	if !ctm.isIdentity() {
		b.WriteString(`</g>`)
	}
	return true
}

func svgPathData(ops []core.DrawOp) string {
	var b strings.Builder
	sep := func() {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
	}
	for _, op := range ops {
		switch op.Kind {
		case core.DrawMoveTo:
			sep()
			fmt.Fprintf(&b, "M%s %s", svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)))
		case core.DrawLineTo:
			sep()
			fmt.Fprintf(&b, "L%s %s", svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)))
		case core.DrawQuadTo:
			sep()
			fmt.Fprintf(&b, "Q%s %s %s %s",
				svgFmtFloat(float64(op.X1)), svgFmtFloat(float64(op.Y1)),
				svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)))
		case core.DrawCubicTo:
			sep()
			fmt.Fprintf(&b, "C%s %s %s %s %s %s",
				svgFmtFloat(float64(op.X1)), svgFmtFloat(float64(op.Y1)),
				svgFmtFloat(float64(op.X2)), svgFmtFloat(float64(op.Y2)),
				svgFmtFloat(float64(op.X)), svgFmtFloat(float64(op.Y)))
		case core.DrawClosePath:
			sep()
			b.WriteByte('Z')
		case core.DrawRect:
			x, y, w, h := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			sep()
			fmt.Fprintf(&b, "M%s %s H%s V%s H%s Z",
				svgFmtFloat(x), svgFmtFloat(y), svgFmtFloat(x+w), svgFmtFloat(y+h), svgFmtFloat(x))
		case core.DrawRoundRect:
			x, y, w, h := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			r := math.Min(float64(op.R), math.Min(w/2, h/2))
			sep()
			if r <= 0 {
				fmt.Fprintf(&b, "M%s %s H%s V%s H%s Z",
					svgFmtFloat(x), svgFmtFloat(y), svgFmtFloat(x+w), svgFmtFloat(y+h), svgFmtFloat(x))
			} else {
				rs := svgFmtFloat(r)
				fmt.Fprintf(&b, "M%s %s H%s A%s %s 0 0 1 %s %s V%s A%s %s 0 0 1 %s %s H%s A%s %s 0 0 1 %s %s V%s A%s %s 0 0 1 %s %s Z",
					svgFmtFloat(x+r), svgFmtFloat(y),
					svgFmtFloat(x+w-r), rs, rs, svgFmtFloat(x+w), svgFmtFloat(y+r),
					svgFmtFloat(y+h-r), rs, rs, svgFmtFloat(x+w-r), svgFmtFloat(y+h),
					svgFmtFloat(x+r), rs, rs, svgFmtFloat(x), svgFmtFloat(y+h-r),
					svgFmtFloat(y+r), rs, rs, svgFmtFloat(x+r), svgFmtFloat(y))
			}
		case core.DrawEllipse:
			cx, cy, rx, ry := float64(op.X), float64(op.Y), float64(op.R), float64(op.RY)
			sep()
			fmt.Fprintf(&b, "M%s %s A%s %s 0 1 0 %s %s A%s %s 0 1 0 %s %s Z",
				svgFmtFloat(cx-rx), svgFmtFloat(cy),
				svgFmtFloat(rx), svgFmtFloat(ry), svgFmtFloat(cx+rx), svgFmtFloat(cy),
				svgFmtFloat(rx), svgFmtFloat(ry), svgFmtFloat(cx-rx), svgFmtFloat(cy))
		case core.DrawArc:
			svgAppendArcPath(&b, sep, op)
		}
	}
	return b.String()
}

func svgAppendArcPath(b *strings.Builder, sep func(), op core.DrawOp) {
	cx, cy, r := float64(op.X), float64(op.Y), float64(op.R)
	a0, a1 := float64(op.A0), float64(op.A1)
	if r <= 0 {
		return
	}
	sx, sy := cx+r*math.Cos(a0), cy+r*math.Sin(a0)
	ex, ey := cx+r*math.Cos(a1), cy+r*math.Sin(a1)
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
	sep()
	fmt.Fprintf(b, "M%s %s", svgFmtFloat(sx), svgFmtFloat(sy))
	rs := svgFmtFloat(r)
	if math.Abs(delta) >= 2*math.Pi-1e-4 {
		mx, my := cx-r*math.Cos(a0), cy-r*math.Sin(a0)
		sweep := 1
		if op.CCW {
			sweep = 0
		}
		fmt.Fprintf(b, " A%s %s 0 1 %d %s %s A%s %s 0 1 %d %s %s",
			rs, rs, sweep, svgFmtFloat(mx), svgFmtFloat(my),
			rs, rs, sweep, svgFmtFloat(sx), svgFmtFloat(sy))
		return
	}
	large := 0
	if math.Abs(delta) > math.Pi {
		large = 1
	}
	sweep := 1
	if op.CCW {
		sweep = 0
	}
	fmt.Fprintf(b, " A%s %s 0 %d %d %s %s", rs, rs, large, sweep, svgFmtFloat(ex), svgFmtFloat(ey))
}

func svgFmtFloat(v float64) string {
	rounded := math.Round(v*10000) / 10000
	if rounded == 0 {
		return "0"
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func svgEscapeAttr(s string) string {
	if !strings.ContainsAny(s, `&<>"`) {
		return s
	}
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
