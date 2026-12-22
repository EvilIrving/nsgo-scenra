package scenraview

import (
	"crypto/sha256"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

const maxIconExtCacheLen = 256

type iconExtXMLKey struct {
	hash        [32]byte
	strokeMilli int
}

type iconExtStrokeKey struct {
	src         *core.SVG
	strokeMilli int
}

var iconExtXMLCache = struct {
	sync.Mutex
	m map[iconExtXMLKey]*core.SVG
}{m: map[iconExtXMLKey]*core.SVG{}}

var iconExtStrokeCache = struct {
	sync.Mutex
	m map[iconExtStrokeKey]*core.SVG
}{m: map[iconExtStrokeKey]*core.SVG{}}

var (
	reSVGTag         = regexp.MustCompile(`(?i)<svg\b[^>]*>`)
	reSVGStrokeWidth = regexp.MustCompile(`(?i)(\s)stroke-width\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reStyleStrokeW   = regexp.MustCompile(`(?i)(^|[;\s])(stroke-width\s*:\s*)([^;"']+)`)
)

// customSVGAssets extracts non-empty SVG files from a project's assets map so
// resolveIconSVG can stay decoupled from editor asset internals.
func customSVGAssets(pics assets) map[string][]byte {
	if len(pics) == 0 {
		return nil
	}
	var out map[string][]byte
	for p, a := range pics {
		if !strings.HasSuffix(strings.ToLower(p), ".svg") {
			continue
		}
		data := a.bytes()
		if len(data) == 0 {
			continue
		}
		if out == nil {
			out = make(map[string][]byte)
		}
		out[p] = data
	}
	return out
}

// resolveIconSVG resolves rawName against project custom SVGs (including pack
// namespaces sf:, mat:, custom:) and Lucide icons, substituting var(--token)
// references, applying fill-* solid fills, and honoring stroke-width utilities
// such as stroke-[1.5] or stroke-2. Returns (svg, true) on a real match and
// (nil, false) when nothing matches.
func resolveIconSVG(rawName, class string, customSVGs map[string][]byte, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (*core.SVG, bool) {
	rawName = strings.TrimSpace(rawName)
	if rawName == "" {
		return nil, false
	}

	pack, name := flowfile.NormalizeIconName(rawName)
	if name == "" {
		return nil, false
	}

	strokeW, hasStrokeW := svgIconStrokeWidth(class, dark)

	// 1. Project custom SVG assets take priority for all packs and bare names.
	if raw, ok := lookupCustomIconSVG(rawName, pack, name, customSVGs); ok {
		resolved := svgResolveVars(string(raw), vars, modes, dark, base)
		if hasStrokeW {
			resolved = svgApplyStrokeWidthXML(resolved, strokeW)
		}
		strokeMilli := -1
		if hasStrokeW {
			strokeMilli = int(math.Round(strokeW * 1000))
		}
		doc, parsed := parseCachedIconSVG([]byte(resolved), strokeMilli)
		if parsed {
			return svgApplyIconFill(doc, class, vars, modes, dark, base), true
		}
		if pack == "custom" {
			return nil, false
		}
	}

	// Explicit custom: icons never silently fall back to unrelated Lucide glyphs.
	if pack == "custom" {
		return nil, false
	}

	// 2. Lucide fallback (for lucide:, bare names, or sf:/mat: normalized names).
	for _, cand := range flowfile.LucideCandidates(name) {
		resolvedName, found := flowfile.IconName(cand)
		if !found {
			continue
		}
		fn, ok := lucideIcons[resolvedName]
		if !ok {
			continue
		}
		src := fn()
		if hasStrokeW {
			if _, hasFill := svgIconFillColor(class, vars, modes, dark, base); hasFill {
				filled := svgApplyIconFill(src, class, vars, modes, dark, base)
				return applyLucideStrokeWidth(filled, strokeW), true
			}
			return applyLucideStrokeWidth(src, strokeW), true
		}
		return svgApplyIconFill(src, class, vars, modes, dark, base), true
	}

	return nil, false
}

func lookupCustomIconSVG(rawName, pack, name string, customSVGs map[string][]byte) ([]byte, bool) {
	if len(customSVGs) == 0 {
		return nil, false
	}
	if data, ok := customSVGs[rawName]; ok && len(data) > 0 {
		return data, true
	}

	stem := strings.TrimPrefix(strings.TrimPrefix(name, "./"), "/")
	if strings.HasSuffix(strings.ToLower(stem), ".svg") {
		stem = stem[:len(stem)-4]
	}
	if stem == "" {
		return nil, false
	}
	stemKebab := flowfile.NormalizeIconStem(stem)

	var candidates []string
	if pack != "" {
		candidates = append(candidates,
			pack+":"+stem,
			pack+":"+stem+".svg",
			"assets/icons/"+pack+"/"+stem+".svg",
			pack+"/"+stem+".svg",
		)
		if stemKebab != stem {
			candidates = append(candidates,
				pack+":"+stemKebab,
				pack+":"+stemKebab+".svg",
				"assets/icons/"+pack+"/"+stemKebab+".svg",
				pack+"/"+stemKebab+".svg",
			)
		}
	}
	candidates = append(candidates,
		"assets/icons/"+stem+".svg",
		stem+".svg",
		stem,
	)
	if stemKebab != stem {
		candidates = append(candidates,
			"assets/icons/"+stemKebab+".svg",
			stemKebab+".svg",
			stemKebab,
		)
	}

	for _, key := range candidates {
		if data, ok := customSVGs[key]; ok && len(data) > 0 {
			return data, true
		}
	}
	return nil, false
}

func parseCachedIconSVG(data []byte, strokeMilli int) (*core.SVG, bool) {
	if len(data) == 0 {
		return nil, false
	}
	key := iconExtXMLKey{hash: sha256.Sum256(data), strokeMilli: strokeMilli}
	iconExtXMLCache.Lock()
	if cached, hit := iconExtXMLCache.m[key]; hit {
		iconExtXMLCache.Unlock()
		return cached, true
	}
	iconExtXMLCache.Unlock()

	doc, err := core.ParseSVG(data)
	if err != nil {
		return nil, false
	}
	iconExtXMLCache.Lock()
	if len(iconExtXMLCache.m) >= maxIconExtCacheLen {
		clear(iconExtXMLCache.m)
	}
	iconExtXMLCache.m[key] = doc
	iconExtXMLCache.Unlock()
	return doc, true
}

// svgIconStrokeWidth extracts the winning stroke-* width utility from class
// (such as stroke-2 or stroke-[1.5]) respecting dark: overrides.
func svgIconStrokeWidth(class string, dark bool) (float64, bool) {
	if !strings.Contains(class, "stroke-") {
		return 0, false
	}
	type strokeChoice struct {
		set bool
		val float64
	}
	var baseChoice, darkChoice strokeChoice
	for _, word := range strings.Fields(class) {
		variants, utility := splitClassVariantTokens(word)
		utility = strings.Trim(utility, "!")
		spec, ok := strings.CutPrefix(utility, "stroke-")
		if !ok || spec == "" {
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
		w, valid := parseStrokeWidthOperand(spec)
		if !valid {
			continue
		}
		next := strokeChoice{set: true, val: w}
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
	if !chosen.set {
		return 0, false
	}
	return chosen.val, true
}

func parseStrokeWidthOperand(spec string) (float64, bool) {
	if inner, isArb := svgArbitrary(spec); isArb {
		inner = strings.TrimSpace(strings.TrimPrefix(inner, "length:"))
		inner = strings.TrimSpace(strings.TrimSuffix(inner, "px"))
		if inner == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(inner, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return 0, false
		}
		return f, true
	}
	f, err := strconv.ParseFloat(spec, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	return f, true
}

// svgApplyStrokeWidthXML updates non-zero stroke-width attributes and inline
// style declarations in raw SVG markup, and injects stroke-width on the root
// <svg> tag when none is declared.
func svgApplyStrokeWidthXML(raw string, width float64) string {
	wStr := svgFmtFloat(width)
	out := reSVGStrokeWidth.ReplaceAllStringFunc(raw, func(match string) string {
		sub := reSVGStrokeWidth.FindStringSubmatch(match)
		ws := sub[1]
		val := sub[2]
		quote := `"`
		if val == "" && sub[3] != "" {
			val = sub[3]
			quote = "'"
		}
		trimmed := strings.TrimSpace(strings.ToLower(val))
		if trimmed == "0" || trimmed == "0px" || trimmed == "none" {
			return match
		}
		return ws + "stroke-width=" + quote + wStr + quote
	})
	out = reStyleStrokeW.ReplaceAllStringFunc(out, func(match string) string {
		sub := reStyleStrokeW.FindStringSubmatch(match)
		trimmed := strings.TrimSpace(strings.ToLower(sub[3]))
		if trimmed == "0" || trimmed == "0px" || trimmed == "none" {
			return match
		}
		return sub[1] + sub[2] + wStr
	})
	loc := reSVGTag.FindStringIndex(out)
	if loc == nil {
		return out
	}
	openTag := out[loc[0]:loc[1]]
	if !reSVGStrokeWidth.MatchString(openTag) {
		inserted := openTag[:4] + ` stroke-width="` + wStr + `"` + openTag[4:]
		out = out[:loc[0]] + inserted + out[loc[1]:]
	}
	return out
}

func applyLucideStrokeWidth(src *core.SVG, width float64) *core.SVG {
	if src == nil {
		return nil
	}
	strokeMilli := int(math.Round(width * 1000))
	key := iconExtStrokeKey{src: src, strokeMilli: strokeMilli}
	iconExtStrokeCache.Lock()
	if cached, hit := iconExtStrokeCache.m[key]; hit {
		iconExtStrokeCache.Unlock()
		return cached
	}
	iconExtStrokeCache.Unlock()

	xmlBytes, ok := svgDrawToXMLWithStroke(src, width)
	if !ok {
		return src
	}
	derived, err := core.ParseSVG(xmlBytes)
	if err != nil {
		return src
	}
	iconExtStrokeCache.Lock()
	if len(iconExtStrokeCache.m) >= maxIconExtCacheLen {
		clear(iconExtStrokeCache.m)
	}
	iconExtStrokeCache.m[key] = derived
	iconExtStrokeCache.Unlock()
	return derived
}

// svgDrawToXMLWithStroke reconstructs src preserving original fill colors
// (including currentColor) while overriding stroke-width on every stroked shape.
func svgDrawToXMLWithStroke(src *core.SVG, width float64) ([]byte, bool) {
	if src == nil {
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

	type fillSnap struct {
		color   core.Color
		current bool
		evenOdd bool
		alpha   float32
	}
	type extState struct {
		svgDrawState
		fillColor   core.Color
		fillCurrent bool
	}

	var shapes strings.Builder
	state := extState{svgDrawState: svgDrawState{ctm: svgIdentity, alpha: 1, lineWidth: float32(width)}}
	var stack []extState
	var curPath []core.DrawOp
	shapeCTM := svgIdentity
	isClip := false
	didFill := false
	var fSnap fillSnap
	didStroke := false
	var sSnap svgStrokeSnap
	emitted := 0
	w32 := float32(width)

	flush := func() {
		if !isClip && len(curPath) > 0 && (didFill || didStroke) {
			if writeStrokeShape(&shapes, curPath, shapeCTM, didFill, fSnap.color, fSnap.current, fSnap.evenOdd, fSnap.alpha, didStroke, sSnap) {
				emitted++
			}
		}
		curPath = nil
		isClip = false
		didFill = false
		fSnap = fillSnap{}
		didStroke = false
		sSnap = svgStrokeSnap{}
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
			state.fillCurrent = d2.Ops[i].Color != op.Color
			state.fillColor = op.Color
		case core.DrawStrokeColor:
			state.strokeCurrent = d2.Ops[i].Color != op.Color
			state.strokeColor = op.Color
		case core.DrawLineWidth:
			if op.W > 0 {
				state.lineWidth = w32
			} else {
				state.lineWidth = 0
			}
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
			fSnap = fillSnap{
				color:   state.fillColor,
				current: state.fillCurrent,
				evenOdd: op.EvenOdd,
				alpha:   state.alpha,
			}
		case core.DrawStroke:
			didStroke = true
			strokeWidth := w32
			if state.lineWidth == 0 {
				strokeWidth = 0
			}
			sSnap = svgStrokeSnap{
				color:      state.strokeColor,
				current:    state.strokeCurrent,
				width:      strokeWidth,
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
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" fill="none">%s</svg>`,
		wStr, hStr, wStr, hStr, shapes.String())
	return []byte(out.String()), true
}

func writeStrokeShape(b *strings.Builder, ops []core.DrawOp, ctm svgMatrix, didFill bool, fillColor core.Color, fillCurrent, fillEvenOdd bool, fillAlpha float32, didStroke bool, st svgStrokeSnap) bool {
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
	if didFill {
		fill := colorFormatCSS(fillColor)
		if fillCurrent {
			fill = "currentColor"
		}
		fmt.Fprintf(b, ` fill="%s"`, svgEscapeAttr(fill))
		if fillEvenOdd {
			b.WriteString(` fill-rule="evenodd"`)
		}
		if fillAlpha < 1 {
			fmt.Fprintf(b, ` fill-opacity="%s"`, svgFmtFloat(float64(fillAlpha)))
		}
	} else {
		b.WriteString(` fill="none"`)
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
