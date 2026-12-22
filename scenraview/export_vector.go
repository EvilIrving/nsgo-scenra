package scenraview

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func exportUIPalette(dark bool) ui.Palette {
	if dark {
		return ui.Palette{
			Background:  core.RGB(0x0f0f14),
			Surface:     core.RGB(0x1b1a23),
			Inset:       core.RGB(0x14131b),
			Raised:      core.RGB(0x23222d),
			Field:       core.RGB(0x1f1e28),
			FieldBorder: core.RGBA(0xf4f3f8, 0.18),
			Border:      core.RGBA(0xf4f3f8, 0.14),
			Line:        core.RGBA(0xf4f3f8, 0.10),
			Text:        core.RGB(0xf4f3f8),
			Muted:       core.RGB(0x9a99a6),
			Accent:      core.RGB(0x6c8cff),
			Up:          core.RGB(0x30d158),
			Warn:        core.RGB(0xffd60a),
			Danger:      core.RGB(0xff453a),
			Info:        core.RGB(0x64d2ff),
		}
	}
	return ui.Palette{
		Background:  core.RGB(0xf2f2f7),
		Surface:     core.RGB(0xffffff),
		Inset:       core.RGB(0xeef0f5),
		Raised:      core.RGB(0xffffff),
		Field:       core.RGB(0xf6f6f9),
		FieldBorder: core.RGBA(0x111114, 0.14),
		Border:      core.RGBA(0x111114, 0.12),
		Line:        core.RGBA(0x111114, 0.08),
		Text:        core.RGB(0x111114),
		Muted:       core.RGB(0x6c6c78),
		Accent:      core.RGB(0x2563eb),
		Up:          core.RGB(0x16a34a),
		Warn:        core.RGB(0xd97706),
		Danger:      core.RGB(0xdc2626),
		Info:        core.RGB(0x0284c7),
	}
}

func resolveExportDark(appearance core.Appearance, modes []string) bool {
	if slices.Contains(modes, "dark") {
		return true
	}
	if slices.Contains(modes, "light") {
		return false
	}
	return appearance == core.AppearanceDark
}

func routedFlowGraphsToSVG(f flowfile.File, flowIndex int, dark bool, p ui.Palette) string {
	if flowIndex >= 0 && flowIndex < len(f.Flows) {
		g := RouteFlow(f.Flows[flowIndex], flowRouteOptionsFor(f.Flows[flowIndex]))
		return RoutedGraphToSVG(g, dark, p)
	}
	if len(f.Flows) == 1 {
		g := RouteFlow(f.Flows[0], flowRouteOptionsFor(f.Flows[0]))
		return RoutedGraphToSVG(g, dark, p)
	}
	graphs := make([]*RoutedGraph, len(f.Flows))
	origins, total := flowLayout(f, func(i int) core.Size {
		g := RouteFlow(f.Flows[i], flowRouteOptionsFor(f.Flows[i]))
		graphs[i] = g
		return core.Size{Width: core.Points(g.Width), Height: core.Points(g.Height)}
	})
	d := core.NewDrawing(nil)
	for i, g := range graphs {
		if g == nil {
			continue
		}
		d.Save()
		d.Translate(float32(origins[i].X), float32(origins[i].Y))
		DrawRoutedFlow(d, g, dark, p)
		d.Restore()
	}
	bg := opaqueColor(p.Background)
	return DrawingToSVG(d, float64(total.Width), float64(total.Height), &bg)
}

func routedFlowGraphsToPDF(f flowfile.File, flowIndex int, dark bool, p ui.Palette) ([]byte, error) {
	if flowIndex >= 0 && flowIndex < len(f.Flows) {
		g := RouteFlow(f.Flows[flowIndex], flowRouteOptionsFor(f.Flows[flowIndex]))
		return RoutedFlowToPDF(g, dark, p)
	}
	if len(f.Flows) == 1 {
		g := RouteFlow(f.Flows[0], flowRouteOptionsFor(f.Flows[0]))
		return RoutedFlowToPDF(g, dark, p)
	}
	pages := make([]PDFPage, 0, len(f.Flows))
	bg := opaqueColor(p.Background)
	for _, fl := range f.Flows {
		g := RouteFlow(fl, flowRouteOptionsFor(fl))
		d := core.NewDrawing(nil)
		DrawRoutedFlow(d, g, dark, p)
		b := bg
		pages = append(pages, PDFPage{
			Width:      g.Width,
			Height:     g.Height,
			Drawing:    d,
			Background: &b,
		})
	}
	return PagesToPDF(pages)
}

func traceRoundedRectPath(d *core.Drawing, x, y, w, h, tl, tr, br, bl float32) {
	d.BeginPath()
	if tl == tr && tr == br && br == bl {
		if tl > 0 {
			d.RoundRect(x, y, w, h, tl)
		} else {
			d.Rect(x, y, w, h)
		}
		return
	}
	d.MoveTo(x+tl, y)
	d.LineTo(x+w-tr, y)
	if tr > 0 {
		d.QuadTo(x+w, y, x+w, y+tr)
	}
	d.LineTo(x+w, y+h-br)
	if br > 0 {
		d.QuadTo(x+w, y+h, x+w-br, y+h)
	}
	d.LineTo(x+bl, y+h)
	if bl > 0 {
		d.QuadTo(x, y+h, x, y+h-bl)
	}
	d.LineTo(x, y+tl)
	if tl > 0 {
		d.QuadTo(x, y, x+tl, y)
	}
	d.ClosePath()
}

func applyTextTransform(s, mode string) string {
	switch mode {
	case "uppercase":
		return strings.ToUpper(s)
	case "lowercase":
		return strings.ToLower(s)
	case "capitalize":
		var b strings.Builder
		b.Grow(len(s))
		atWordStart := true
		for _, r := range s {
			if unicode.IsSpace(r) || r == '-' || r == '/' || r == '(' || r == '[' || r == '"' || r == '\'' {
				b.WriteRune(r)
				atWordStart = true
				continue
			}
			if atWordStart && unicode.IsLetter(r) {
				b.WriteRune(unicode.ToUpper(r))
				atWordStart = false
				continue
			}
			b.WriteRune(r)
			atWordStart = false
		}
		return b.String()
	default:
		return s
	}
}

func drawSVGInto(d *core.Drawing, doc *core.SVG, x, y, bw, bh float32, fg core.Color) {
	if doc == nil || bw <= 0 || bh <= 0 {
		return
	}
	d.Save()
	d.Translate(x, y)
	doc.Draw(d, core.Size{Width: core.Points(bw), Height: core.Points(bh)}, fg)
	d.Restore()
	d.SetTextAlign(core.TextAlignLeft)
	d.SetTextBaseline(core.BaselineTop)
}

// drawingFromLaidOutToSVG exports a laid-out screen or element subtree as a
// standalone SVG string with rounded rect radii, semantic <g id="..."> groups,
// wrapped <tspan> multi-line and rich text, gradients, shadows/glows, real
// primitive vectors, and preserved inline <svg>/<icon> vector geometry.
func drawingFromLaidOutToSVG(l laidOut, element string, vars *flowfile.Variables, modes []string, dark bool, pics assets, lang string) string {
	d, w, h, bg, lineHeights, groups, richGroups, richDecor := buildLaidOutDrawing(l, element, vars, modes, dark, pics, lang, true)
	svg := DrawingWithGroupsToSVG(d, w, h, &bg, groups)
	svg = rewriteSVGMultilineTextToTspan(svg, lineHeights)
	return mergeSVGRichTextGroups(svg, richGroups, richDecor)
}

var reSVGRichTextElem = regexp.MustCompile(`<text([^>]*)>([^<]*)</text>`)
var reSVGAttrY = regexp.MustCompile(`\by="([^"]*)"`)
var reSVGAttrKV = regexp.MustCompile(`([a-zA-Z_:][a-zA-Z0-9_:.-]*)="([^"]*)"`)

func svgRewriteRichTSpanAttrs(rawAttrs string, keepXY bool, textDecor string) string {
	pairs := reSVGAttrKV.FindAllStringSubmatch(rawAttrs, -1)
	if len(pairs) == 0 && textDecor == "" {
		return ""
	}
	attrs := make([][2]string, 0, len(pairs)+1)
	for _, kv := range pairs {
		k, v := kv[1], kv[2]
		if k == "xml:space" {
			continue
		}
		if !keepXY && (k == "x" || k == "y") {
			continue
		}
		if k == "text-decoration" && textDecor != "" {
			continue
		}
		attrs = append(attrs, [2]string{k, v})
	}
	if textDecor != "" {
		attrs = append(attrs, [2]string{"text-decoration", textDecor})
	}
	return svgSortedAttrs(attrs)
}

func mergeSVGRichTextGroups(svg string, richGroups map[string]bool, richDecor ...map[string][]string) string {
	if len(richGroups) == 0 || !strings.Contains(svg, "<text") {
		return svg
	}
	var decorByGroup map[string][]string
	if len(richDecor) > 0 {
		decorByGroup = richDecor[0]
	}
	gids := make([]string, 0, len(richGroups))
	for gid := range richGroups {
		gids = append(gids, gid)
	}
	slices.Sort(gids)
	for _, gid := range gids {
		marker := `id="` + svgEscapeAttr(gid) + `"`
		idx := strings.Index(svg, marker)
		if idx < 0 {
			continue
		}
		openStart := strings.LastIndex(svg[:idx], "<g ")
		if openStart < 0 {
			continue
		}
		openEnd := strings.IndexByte(svg[openStart:], '>')
		if openEnd < 0 {
			continue
		}
		innerStart := openStart + openEnd + 1
		// Find matching closing </g> allowing nested groups.
		depth := 1
		pos := innerStart
		closeStart := -1
		for pos < len(svg) && depth > 0 {
			nextOpen := strings.Index(svg[pos:], "<g")
			nextClose := strings.Index(svg[pos:], "</g>")
			if nextClose < 0 {
				break
			}
			if nextOpen >= 0 && nextOpen < nextClose {
				after := pos + nextOpen + 2
				if after < len(svg) && (svg[after] == ' ' || svg[after] == '>') {
					depth++
					pos = after
					continue
				}
				pos = after
				continue
			}
			depth--
			if depth == 0 {
				closeStart = pos + nextClose
				break
			}
			pos = pos + nextClose + 4
		}
		if closeStart < innerStart {
			continue
		}
		inner := svg[innerStart:closeStart]
		matches := reSVGRichTextElem.FindAllStringSubmatchIndex(inner, -1)
		if len(matches) < 2 {
			continue
		}
		var merged strings.Builder
		var rest strings.Builder
		firstX, firstY := "0", "0"
		curLineY, prevX, curFS := 0.0, 0.0, 14.0
		decors := decorByGroup[gid]
		cursor := 0
		for mi, m := range matches {
			if m[0] > cursor {
				rest.WriteString(inner[cursor:m[0]])
			}
			attrs := inner[m[2]:m[3]]
			body := inner[m[4]:m[5]]
			xStr, yStr := "0", "0"
			if xm := reSVGAttrX.FindStringSubmatch(attrs); len(xm) == 2 {
				xStr = xm[1]
			}
			if ym := reSVGAttrY.FindStringSubmatch(attrs); len(ym) == 2 {
				yStr = ym[1]
			}
			xVal, _ := strconv.ParseFloat(xStr, 64)
			yVal, _ := strconv.ParseFloat(yStr, 64)
			fsVal := 14.0
			if fsm := reSVGAttrFontSize.FindStringSubmatch(attrs); len(fsm) == 2 {
				if n, err := strconv.ParseFloat(fsm[1], 64); err == nil && n > 0 {
					fsVal = n
				}
			}
			isLineStart := mi == 0
			if mi == 0 {
				firstX, firstY = xStr, yStr
				curLineY, prevX, curFS = yVal, xVal, fsVal
			} else {
				lineTol := max(2.0, curFS*0.35)
				if math.Abs(yVal-curLineY) > lineTol || xVal < prevX-1.0 {
					isLineStart = true
					curLineY, curFS = yVal, fsVal
				} else if fsVal > curFS {
					curFS = fsVal
				}
				prevX = xVal
			}
			var dec string
			if mi < len(decors) {
				dec = decors[mi]
			}
			// Keep x/y only on the first run of each visual line so continuation
			// runs flow inline naturally with literal whitespace preserved.
			cleanAttrs := svgRewriteRichTSpanAttrs(attrs, isLineStart, dec)
			merged.WriteString(`<tspan`)
			merged.WriteString(cleanAttrs)
			merged.WriteByte('>')
			merged.WriteString(body)
			merged.WriteString(`</tspan>`)
			cursor = m[1]
		}
		if cursor < len(inner) {
			rest.WriteString(inner[cursor:])
		}
		replacement := `<text x="` + firstX + `" xml:space="preserve" y="` + firstY + `">` + merged.String() + `</text>` + rest.String()
		svg = svg[:innerStart] + replacement + svg[closeStart:]
	}
	return svg
}

var reSVGTextElem = regexp.MustCompile(`(?s)<text([^>]*)>([^<]*\n[^<]*)</text>`)
var reSVGAttrX = regexp.MustCompile(`\bx="([^"]*)"`)
var reSVGAttrFontSize = regexp.MustCompile(`\bfont-size="([^"]*)"`)

func rewriteSVGMultilineTextToTspan(svg string, lineHeights map[string]float32) string {
	if !strings.Contains(svg, "\n") || !strings.Contains(svg, "<text") {
		return svg
	}
	return reSVGTextElem.ReplaceAllStringFunc(svg, func(match string) string {
		parts := reSVGTextElem.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		attrs := parts[1]
		body := parts[2]
		lines := strings.Split(body, "\n")
		if len(lines) <= 1 {
			return match
		}
		x := "0"
		if xm := reSVGAttrX.FindStringSubmatch(attrs); len(xm) == 2 {
			x = xm[1]
		}
		fs := 14.0
		if fsm := reSVGAttrFontSize.FindStringSubmatch(attrs); len(fsm) == 2 {
			if n, err := strconv.ParseFloat(fsm[1], 64); err == nil && n > 0 {
				fs = n
			}
		}
		dy := fs * 1.28
		if custom, ok := lineHeights[body]; ok && custom > 0 {
			dy = float64(custom)
		}
		dyStr := svgFmtFloat(dy)
		var b strings.Builder
		b.WriteString("<text")
		b.WriteString(attrs)
		b.WriteByte('>')
		for i, line := range lines {
			step := "0"
			if i > 0 {
				step = dyStr
			}
			b.WriteString(`<tspan dy="`)
			b.WriteString(step)
			b.WriteString(`" x="`)
			b.WriteString(x)
			b.WriteString(`">`)
			b.WriteString(line)
			b.WriteString(`</tspan>`)
		}
		b.WriteString("</text>")
		return b.String()
	})
}

func wrapExportText(text string, maxW float64, font core.Font, nowrap bool) []string {
	if text == "" {
		return nil
	}
	if maxW <= 0 {
		maxW = 160
	}
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if nowrap {
			out = append(out, para)
			continue
		}
		trimmed := strings.TrimSpace(para)
		if trimmed == "" {
			continue
		}
		if measureExportTextWidth(trimmed, font) <= maxW {
			out = append(out, trimmed)
			continue
		}
		words := strings.Fields(trimmed)
		cur := ""
		curW := 0.0
		flush := func() {
			if cur != "" {
				out = append(out, cur)
				cur = ""
				curW = 0
			}
		}
		spaceW := measureExportRuneWidth(' ', font)
		for _, w := range words {
			ww := measureExportTextWidth(w, font)
			if cur == "" {
				if ww <= maxW || !containsCJK(w) {
					cur, curW = w, ww
					continue
				}
				var seg strings.Builder
				sw := 0.0
				for _, r := range w {
					rw := measureExportRuneWidth(r, font)
					if seg.Len() > 0 && sw+rw > maxW {
						out = append(out, seg.String())
						seg.Reset()
						sw = 0
					}
					seg.WriteRune(r)
					sw += rw
				}
				if seg.Len() > 0 {
					cur, curW = seg.String(), sw
				}
				continue
			}
			sep := " "
			sepW := spaceW
			if needsNoSpaceJoin(cur, w) {
				sep = ""
				sepW = 0
			}
			if curW+sepW+ww <= maxW {
				cur += sep + w
				curW += sepW + ww
				continue
			}
			flush()
			if ww <= maxW || !containsCJK(w) {
				cur, curW = w, ww
			} else {
				var seg strings.Builder
				sw := 0.0
				for _, r := range w {
					rw := measureExportRuneWidth(r, font)
					if seg.Len() > 0 && sw+rw > maxW {
						out = append(out, seg.String())
						seg.Reset()
						sw = 0
					}
					seg.WriteRune(r)
					sw += rw
				}
				if seg.Len() > 0 {
					cur, curW = seg.String(), sw
				}
			}
		}
		flush()
	}
	return out
}

func sanitizeSVGGroupID(rawName, kind, path string, used map[string]int) string {
	base := ""
	if s := strings.TrimSpace(rawName); s != "" {
		var b strings.Builder
		prevDash := false
		for _, r := range s {
			isOK := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
			if isOK {
				b.WriteRune(r)
				prevDash = r == '-'
			} else if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
		base = strings.Trim(b.String(), "-")
	}
	if base == "" {
		p := strings.ReplaceAll(strings.TrimSpace(path), ".", "-")
		if p == "" {
			base = kind
		} else {
			base = kind + "-" + p
		}
	}
	if base == "" {
		base = "el"
	}
	if base[0] >= '0' && base[0] <= '9' {
		base = "el-" + base
	}
	if n := used[base]; n == 0 {
		used[base] = 1
		return base
	} else {
		n++
		for used[base+"-"+strconv.Itoa(n)] > 0 {
			n++
		}
		used[base] = n
		unique := base + "-" + strconv.Itoa(n)
		used[unique] = 1
		return unique
	}
}

type richTextStyle struct {
	font         core.Font
	lineHeight   float32
	color        core.Color
	transform    string
	underline    bool
	lineThrough  bool
	decColor     core.Color
	decThickness float32
	decOffset    float32
	decStyle     string
	opacity      float32
	align        core.TextAlign
	nowrap       bool
	truncate     bool
}

type richRun struct {
	text         string
	font         core.Font
	lineHeight   float32
	color        core.Color
	underline    bool
	lineThrough  bool
	decColor     core.Color
	decThickness float32
	decOffset    float32
	decStyle     string
}

type richLine struct {
	runs  []richRun
	width float64
	maxFS float32
	lineH float32
}

func parseRichTextStyle(base richTextStyle, class string, vars *flowfile.Variables, modes []string, dark bool, theme *core.Theme, artboardW float64) richTextStyle {
	st := base
	if st.opacity <= 0 {
		st.opacity = 1
	}
	rs := resolveNodeStyle(class, vars, modes, dark, theme, artboardW)
	fsChanged := false
	if rs.HasFontFamily {
		st.font.Family = rs.FontFamily
	}
	if rs.HasFontSize {
		st.font.Size = core.Points(rs.FontSizePt)
		fsChanged = true
	}
	if rs.HasFontWeight {
		st.font.Weight = rs.FontWeight
	}
	if rs.HasItalic {
		st.font.Italic = rs.Italic
	}
	if rs.HasTextTransform {
		st.transform = rs.TextTransform
	}
	if rs.HasTextAlign {
		st.align = rs.TextAlign
	}
	if rs.HasColor {
		st.color = rs.Color
	}
	if rs.HasOpacity {
		st.opacity = float32(rs.Opacity)
	}
	if rs.WhiteSpaceNoWrap {
		st.nowrap = true
	}
	if rs.Truncate {
		st.truncate = true
	}
	var baseDec, darkDec []string
	for _, tok := range strings.Fields(class) {
		variants, raw := splitClassVariantTokens(tok)
		util := strings.Trim(raw, "!")
		if util == "" {
			continue
		}
		if len(variants) == 0 {
			baseDec = append(baseDec, util)
		} else if len(variants) == 1 && variants[0] == "dark" && dark {
			darkDec = append(darkDec, util)
		}
	}
	applyDec := func(util string) {
		switch util {
		case "underline":
			st.underline = true
		case "line-through":
			st.lineThrough = true
		case "no-underline":
			st.underline = false
			st.lineThrough = false
		case "decoration-solid":
			st.decStyle = "solid"
		case "decoration-dashed":
			st.decStyle = "dashed"
		case "decoration-dotted":
			st.decStyle = "dotted"
		case "decoration-double":
			st.decStyle = "double"
		case "decoration-wavy":
			st.decStyle = "wavy"
		case "decoration-auto", "decoration-from-font":
			st.decThickness = 0
		case "underline-offset-auto":
			st.decOffset = 0
		default:
			switch {
			case strings.HasPrefix(util, "decoration-"):
				rest := util[11:]
				if pt, ok := parseDecorLength(rest); ok {
					st.decThickness = pt
				} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, theme); ok {
					st.decColor = c
				}
			case strings.HasPrefix(util, "underline-offset-"):
				if pt, ok := parseDecorLength(util[17:]); ok {
					st.decOffset = pt
				}
			}
		}
	}
	for _, u := range baseDec {
		applyDec(u)
	}
	for _, u := range darkDec {
		applyDec(u)
	}
	fs := float32(st.font.Size)
	if fs <= 0 {
		fs = 14
		st.font.Size = core.Points(fs)
	}
	switch {
	case rs.HasLineHeight && rs.LineHeightMult == 0 && rs.LineHeight > 0:
		st.lineHeight = float32(rs.LineHeight)
	case rs.LineHeightMult > 0:
		st.lineHeight = fs * float32(rs.LineHeightMult)
	case fsChanged || st.lineHeight <= 0:
		st.lineHeight = fs * 1.28
	}
	return st
}

func parseDecorLength(val string) (float32, bool) {
	if val == "0" {
		return 0, true
	}
	if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
		inner := strings.TrimSpace(val[1 : len(val)-1])
		inner = strings.TrimSuffix(strings.TrimSuffix(inner, "px"), "pt")
		if n, err := strconv.ParseFloat(inner, 64); err == nil && n >= 0 {
			return float32(n), true
		}
		return 0, false
	}
	if n, err := strconv.ParseFloat(val, 64); err == nil && n >= 0 {
		return float32(n), true
	}
	return 0, false
}

func sameExportFont(a, b core.Font) bool {
	return a.Family == b.Family && a.Size == b.Size && a.Weight == b.Weight && a.Italic == b.Italic && a.Variant == b.Variant
}

func appendRichRunSegment(line *richLine, r richRun, txt string, w float64) {
	if txt == "" {
		return
	}
	if n := len(line.runs); n > 0 {
		prev := &line.runs[n-1]
		if sameExportFont(prev.font, r.font) && prev.color == r.color &&
			prev.underline == r.underline && prev.lineThrough == r.lineThrough &&
			prev.decColor == r.decColor && prev.decThickness == r.decThickness &&
			prev.decOffset == r.decOffset && prev.decStyle == r.decStyle {
			prev.text += txt
			line.width += w
			return
		}
	}
	r.text = txt
	line.runs = append(line.runs, r)
	line.width += w
	fs := float32(r.font.Size)
	if fs > line.maxFS {
		line.maxFS = fs
	}
	if r.lineHeight > line.lineH {
		line.lineH = r.lineHeight
	}
}

func isRichSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\u00a0'
}

func wrapRichRuns(runs []richRun, maxW float64, nowrap bool) []richLine {
	if len(runs) == 0 {
		return nil
	}
	if maxW <= 0 {
		maxW = 160
	}
	var lines []richLine
	cur := richLine{}
	pendingSpace := []richRun{}
	pendingSpaceW := 0.0

	flushLine := func() {
		lines = append(lines, cur)
		cur = richLine{}
		pendingSpace = pendingSpace[:0]
		pendingSpaceW = 0
	}
	flushSpace := func() {
		for _, sp := range pendingSpace {
			appendRichRunSegment(&cur, sp, sp.text, measureExportTextWidth(sp.text, sp.font))
		}
		pendingSpace = pendingSpace[:0]
		pendingSpaceW = 0
	}
	pushWord := func(r richRun, word string, ww float64) {
		if word == "" {
			return
		}
		if nowrap {
			flushSpace()
			appendRichRunSegment(&cur, r, word, ww)
			return
		}
		if cur.width == 0 {
			pendingSpace = pendingSpace[:0]
			pendingSpaceW = 0
			if ww <= maxW || !containsCJK(word) {
				appendRichRunSegment(&cur, r, word, ww)
				return
			}
		} else if cur.width+pendingSpaceW+ww <= maxW {
			flushSpace()
			appendRichRunSegment(&cur, r, word, ww)
			return
		} else if !containsCJK(word) {
			flushLine()
			appendRichRunSegment(&cur, r, word, ww)
			return
		} else if ww <= maxW {
			flushLine()
			appendRichRunSegment(&cur, r, word, ww)
			return
		}
		// Break long CJK segment rune-by-rune so it fits cleanly inside maxW.
		for _, ch := range word {
			cw := measureExportRuneWidth(ch, r.font)
			if cur.width > 0 && cur.width+cw > maxW {
				flushLine()
			}
			appendRichRunSegment(&cur, r, string(ch), cw)
		}
	}

	for _, run := range runs {
		if run.text == "" {
			continue
		}
		txt := strings.ReplaceAll(run.text, "\r\n", "\n")
		runes := []rune(txt)
		for i := 0; i < len(runes); {
			if runes[i] == '\n' {
				flushLine()
				i++
				continue
			}
			if isRichSpace(runes[i]) {
				j := i
				for j < len(runes) && isRichSpace(runes[j]) {
					j++
				}
				spTxt := string(runes[i:j])
				if nowrap {
					appendRichRunSegment(&cur, run, spTxt, measureExportTextWidth(spTxt, run.font))
				} else if cur.width > 0 {
					spCopy := run
					spCopy.text = spTxt
					pendingSpace = append(pendingSpace, spCopy)
					pendingSpaceW += measureExportTextWidth(spTxt, run.font)
				}
				i = j
				continue
			}
			j := i
			isCJKStart := unicode.In(runes[i], unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
			for j < len(runes) && runes[j] != '\n' && !isRichSpace(runes[j]) {
				chCJK := unicode.In(runes[j], unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
				if chCJK != isCJKStart && !nowrap {
					break
				}
				j++
			}
			word := string(runes[i:j])
			pushWord(run, word, measureExportTextWidth(word, run.font))
			i = j
		}
	}
	if len(cur.runs) > 0 || len(lines) == 0 {
		lines = append(lines, cur)
	}
	return lines
}

func richLinesFromTextLayout(runs []richRun, textLines []core.TextLine) ([]richLine, bool) {
	if len(textLines) == 0 || len(runs) == 0 {
		return nil, false
	}
	totalBytes := 0
	for _, r := range runs {
		totalBytes += len(r.text)
	}
	if lastEnd := textLines[len(textLines)-1].End; lastEnd > totalBytes || (lastEnd > 0 && lastEnd < totalBytes) {
		return nil, false
	}
	out := make([]richLine, 0, len(textLines))
	for _, tl := range textLines {
		start := min(max(tl.Start, 0), totalBytes)
		end := min(max(tl.End, start), totalBytes)
		var line richLine
		if tl.Bounds.Size.Height > 0 {
			line.lineH = float32(tl.Bounds.Size.Height)
		}
		pos := 0
		for _, r := range runs {
			rStart, rEnd := pos, pos+len(r.text)
			pos = rEnd
			lo := max(start, rStart)
			hi := min(end, rEnd)
			if hi <= lo {
				continue
			}
			seg := r.text[lo-rStart : hi-rStart]
			if !utf8.ValidString(seg) {
				return nil, false
			}
			appendRichRunSegment(&line, r, seg, measureExportTextWidth(seg, r.font))
		}
		if len(line.runs) > 0 {
			last := &line.runs[len(line.runs)-1]
			trimmed := strings.TrimRight(last.text, " \t\r\n")
			if trimmed != last.text {
				line.width -= measureExportTextWidth(last.text[len(trimmed):], last.font)
				last.text = trimmed
				if last.text == "" {
					line.runs = line.runs[:len(line.runs)-1]
				}
			}
		}
		if len(line.runs) > 0 {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func drawExportGradients(d *core.Drawing, grads []core.Gradient, x, y, bw, bh, tl, tr, br, bl float32) bool {
	if len(grads) == 0 || bw <= 0 || bh <= 0 {
		return false
	}
	size := core.Size{Width: core.Points(bw), Height: core.Points(bh)}
	drew := false
	// CSS paints the first gradient on top, so draw back-to-front.
	for i := len(grads) - 1; i >= 0; i-- {
		paint, ok := grads[i].Paint(size)
		if !ok || len(paint.Stops) == 0 {
			continue
		}
		d.Save()
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
		d.Clip()
		switch paint.Kind {
		case core.GradientLinear:
			g := core.CanvasLinear(
				x+paint.X0*bw, y+paint.Y0*bh,
				x+paint.X1*bw, y+paint.Y1*bh,
				paint.Stops...,
			)
			d.BeginPath().Rect(x, y, bw, bh).SetFillGradient(g).Fill()
			drew = true
		case core.GradientRadial:
			cx := x + paint.CX*bw
			cy := y + paint.CY*bh
			rx := max(float32(0.001), paint.RX*bw)
			ry := max(float32(0.001), paint.RY*bh)
			d.Translate(cx, cy)
			d.Scale(rx, ry)
			g := core.CanvasRadial(0, 0, 0, 0, 0, 1, paint.Stops...)
			d.BeginPath().Rect((x-cx)/rx, (y-cy)/ry, bw/rx, bh/ry).SetFillGradient(g).Fill()
			drew = true
		case core.GradientConic:
			cx := x + paint.CX*bw
			cy := y + paint.CY*bh
			g := core.CanvasConic(paint.Angle*math.Pi/180, cx, cy, paint.Stops...)
			d.BeginPath().Rect(x, y, bw, bh).SetFillGradient(g).Fill()
			drew = true
		}
		d.Restore()
	}
	return drew
}

func parseObjectFitAndPos(class string, dark bool) (fit string, posX, posY float64) {
	fit = "cover"
	posX, posY = 0.5, 0.5
	var baseToks, darkToks []string
	for _, tok := range strings.Fields(class) {
		variants, raw := splitClassVariantTokens(tok)
		util := strings.Trim(raw, "!")
		if !strings.HasPrefix(util, "object-") {
			continue
		}
		if len(variants) == 0 {
			baseToks = append(baseToks, util[7:])
		} else if len(variants) == 1 && variants[0] == "dark" && dark {
			darkToks = append(darkToks, util[7:])
		}
	}
	for _, group := range [][]string{baseToks, darkToks} {
		for _, val := range group {
			if val == "" {
				continue
			}
			switch val {
			case "cover", "contain", "fill", "none", "scale-down":
				fit = val
			default:
				posStr := strings.ReplaceAll(val, "-", " ")
				if inner, isArb := svgArbitrary(val); isArb {
					posStr = svgUnescapeArbitrary(inner)
				}
				if op, err := core.ParseObjectPosition(posStr); err == nil {
					pt := op.Place(core.Size{Width: 100, Height: 100}, core.Size{})
					posX = clampF(float64(pt.X)/100, 0, 1)
					posY = clampF(float64(pt.Y)/100, 0, 1)
				}
			}
		}
	}
	return fit, posX, posY
}

func drawExportImageFit(d *core.Drawing, data []byte, class string, dark bool, x, y, bw, bh, tl, tr, br, bl float32) {
	src := core.ImageSource{Data: data}
	if bw <= 0 || bh <= 0 {
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		d.Save()
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
		d.Clip()
		d.DrawImageIn(src, x, y, bw, bh)
		d.Restore()
		return
	}
	natW, natH := float64(cfg.Width), float64(cfg.Height)
	src.Size = core.Size{Width: core.Points(natW), Height: core.Points(natH)}
	sx, sy, sw, sh, dx, dy, dw, dh, isSubrect := computeObjectFitRects(natW, natH, class, dark, x, y, bw, bh)

	d.Save()
	traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
	d.Clip()
	if isSubrect {
		d.DrawImageFrom(src, float32(sx), float32(sy), float32(sw), float32(sh), float32(dx), float32(dy), float32(dw), float32(dh))
	} else {
		d.DrawImageIn(src, float32(dx), float32(dy), float32(dw), float32(dh))
	}
	d.Restore()
}

func buildLaidOutDrawing(l laidOut, element string, vars *flowfile.Variables, modes []string, dark bool, pics assets, lang string, joinLinesForTspan bool) (*core.Drawing, float64, float64, core.Color, map[string]float32, []svgGroupSpan, map[string]bool, map[string][]string) {
	theme := core.DefaultTheme()
	if vars != nil {
		theme = themeOf(vars, modes)
	}
	corePal := theme.Light
	if dark {
		corePal = theme.Dark
	}
	uiPal := exportUIPaletteFromCore(corePal, dark)
	bg := colorFromFlow(flowfile.RGBAColor(uint32(corePal.Background)))
	if bg == 0 {
		bg = uiPal.Background
	}
	offsetX, offsetY := float32(0), float32(0)
	w, h := float64(l.size.Width), float64(l.size.Height)
	rootIdx := -1
	if element != "" {
		if idx := slices.IndexFunc(l.els, func(p placed) bool { return p.path == element }); idx >= 0 {
			rootIdx = idx
			offsetX = float32(l.els[idx].bounds.Origin.X)
			offsetY = float32(l.els[idx].bounds.Origin.Y)
			w = float64(l.els[idx].bounds.Size.Width)
			h = float64(l.els[idx].bounds.Size.Height)
		}
	}
	if w <= 0 {
		w = 390
	}
	if h <= 0 {
		h = 844
	}
	var rootTL, rootTR, rootBR, rootBL float32
	if rootIdx < 0 && len(l.file.Screens) > 0 {
		screenStyle := resolveNodeStyle(withTokens(l.file.Screens[0].Class, theme.Tokens), vars, modes, dark, theme, w)
		if screenStyle.HasBackground {
			bg = screenStyle.Background
		}
		maxRootR := min(float32(w), float32(h)) / 2
		rootTL = min(float32(screenStyle.Radii[0]), maxRootR)
		rootTR = min(float32(screenStyle.Radii[1]), maxRootR)
		rootBR = min(float32(screenStyle.Radii[2]), maxRootR)
		rootBL = min(float32(screenStyle.Radii[3]), maxRootR)
	}
	surfaceRootBG := bg
	hasRootRoundClip := rootIdx < 0 && (rootTL > 0 || rootTR > 0 || rootBR > 0 || rootBL > 0)
	if hasRootRoundClip {
		bg = core.Transparent
	}
	isAncestor := func(ancIdx, idx int) bool {
		for cur := l.els[idx].parent; cur >= 0; cur = l.els[cur].parent {
			if cur == ancIdx {
				return true
			}
		}
		return false
	}
	inSubtree := func(i int) bool {
		if rootIdx < 0 {
			return true
		}
		return i == rootIdx || isAncestor(rootIdx, i)
	}
	inheritTextClass := func(i int, hasFG, hasAlign, hasFam, hasTransform bool) (fg core.Color, align core.TextAlign, fam, transform string, gotFG, gotAlign, gotFam, gotTransform bool) {
		for cur := l.els[i].parent; cur >= 0; cur = l.els[cur].parent {
			anc := resolveNodeStyle(withTokens(l.els[cur].el.Attr("class"), theme.Tokens), vars, modes, dark, theme, w)
			if !hasFG && !gotFG && anc.HasColor {
				fg, gotFG = anc.Color, true
			}
			if !hasAlign && !gotAlign && anc.HasTextAlign {
				align, gotAlign = anc.TextAlign, true
			}
			if !hasFam && !gotFam && anc.HasFontFamily {
				fam, gotFam = anc.FontFamily, true
			}
			if !hasTransform && !gotTransform && anc.HasTextTransform {
				transform, gotTransform = anc.TextTransform, true
			}
			if (hasFG || gotFG) && (hasAlign || gotAlign) && (hasFam || gotFam) && (hasTransform || gotTransform) {
				break
			}
		}
		return fg, align, fam, transform, gotFG, gotAlign, gotFam, gotTransform
	}

	readAsset := func(relPath string) ([]byte, bool) {
		if p, ok := flowfile.AssetPath(relPath); ok {
			if a, exists := pics[p]; exists && a.present() {
				return a.bytes(), true
			}
		}
		if a, exists := pics[relPath]; exists && a.present() {
			return a.bytes(), true
		}
		return nil, false
	}
	say := func(key, fallback string) string {
		return pics.say(lang, key, fallback)
	}

	customSVGs := customSVGAssets(pics)
	var lineHeights map[string]float32
	var richGroups map[string]bool
	var richDecor map[string][]string
	if joinLinesForTspan {
		lineHeights = map[string]float32{}
		richGroups = map[string]bool{}
		richDecor = map[string][]string{}
	}
	decodedBackdrops := map[string]image.Image{}
	var backdrops []exportBackdropImage
	d := core.NewDrawing(nil)
	d.Save()
	if hasRootRoundClip {
		traceRoundedRectPath(d, 0, 0, float32(w), float32(h), rootTL, rootTR, rootBR, rootBL)
		d.Clip()
		if surfaceRootBG != 0 && surfaceRootBG != core.Transparent && surfaceRootBG&0xff != 0 {
			traceRoundedRectPath(d, 0, 0, float32(w), float32(h), rootTL, rootTR, rootBR, rootBL)
			d.SetFillColor(surfaceRootBG).Fill()
		}
	}
	d.SetTextAlign(core.TextAlignLeft)
	d.SetTextBaseline(core.BaselineTop)

	type openFrame struct {
		idx       int
		startOp   int
		startVis  int
		saved     int // number of d.Save() frames pushed for this element
		id        string
		name      string
		surfaceBG core.Color
	}
	var stack []openFrame
	var groups []svgGroupSpan
	usedIDs := map[string]int{}
	hidden := map[int]bool{}
	visCount := 0

	popNonAncestors := func(nextIdx int) {
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			if nextIdx >= 0 && isAncestor(top.idx, nextIdx) {
				break
			}
			stack = stack[:len(stack)-1]
			for range top.saved {
				d.Restore()
			}
			if visCount > top.startVis && len(d.Ops) > top.startOp {
				groups = append(groups, svgGroupSpan{
					start: top.startOp,
					end:   len(d.Ops) - 1,
					id:    top.id,
					name:  top.name,
				})
			}
		}
	}

	for i, pl := range l.els {
		if !inSubtree(i) {
			continue
		}
		if pl.parent >= 0 && hidden[pl.parent] {
			hidden[i] = true
			continue
		}
		if pl.el.Kind == "span" && pl.parent >= 0 && l.els[pl.parent].el.Kind == "rich" {
			continue
		}
		rawClass := withTokens(pl.el.Attr("class"), theme.Tokens)
		class := resolveBreakpoints(rawClass, w)
		st := resolveNodeStyle(rawClass, vars, modes, dark, theme, w)
		if st.DisplayHidden || (pl.el.Kind == "overlay" && pl.el.Attr("open") != "true") {
			hidden[i] = true
			continue
		}
		popNonAncestors(i)

		x := float32(pl.bounds.Origin.X) - offsetX
		y := float32(pl.bounds.Origin.Y) - offsetY
		bw := float32(pl.bounds.Size.Width)
		bh := float32(pl.bounds.Size.Height)
		if bw <= 0 || bh <= 0 {
			continue
		}

		maxR := min(bw, bh) / 2
		tl := min(float32(st.Radii[0]), maxR)
		tr := min(float32(st.Radii[1]), maxR)
		br := min(float32(st.Radii[2]), maxR)
		bl := min(float32(st.Radii[3]), maxR)
		if pl.el.Kind == "avatar" {
			tl, tr, br, bl = maxR, maxR, maxR, maxR
		}
		opacity, hasOpacity := float32(st.Opacity), st.HasOpacity
		hasClip := st.OverflowHidden &&
			(pl.el.Kind == "box" || pl.el.Kind == "slot" || pl.el.Kind == "scroll" || pl.el.Kind == "use")

		parentSurface := surfaceRootBG
		if len(stack) > 0 && stack[len(stack)-1].surfaceBG != 0 {
			parentSurface = stack[len(stack)-1].surfaceBG
		}
		rawName := strings.TrimSpace(pl.el.Attr("name"))
		gid := sanitizeSVGGroupID(rawName, pl.el.Kind, pl.path, usedIDs)
		frame := openFrame{
			idx:       i,
			startOp:   len(d.Ops),
			startVis:  visCount,
			id:        gid,
			name:      rawName,
			surfaceBG: parentSurface,
		}
		if hasOpacity && opacity < 0.999 {
			d.Save()
			d.SetAlpha(opacity)
			frame.saved++
		}

		var outerShadows []core.BoxShadow
		for _, sh := range st.Shadows {
			if !sh.Inset && sh.Color != 0 && sh.Color != core.Transparent && sh.Color&0xff > 0 {
				outerShadows = append(outerShadows, sh)
			}
		}
		grads := st.Gradients
		fill, hasOwnBG := st.Background, st.HasBackground
		if hasOwnBG && fill != core.Transparent && fill&0xff >= 0xfa {
			frame.surfaceBG = fill
		}
		bt, brW, bb, blW := float32(st.BorderWidths[0]), float32(st.BorderWidths[1]), float32(st.BorderWidths[2]), float32(st.BorderWidths[3])
		bDashed := st.BorderDashed
		bStroke := st.BorderColor
		if !st.HasBorderColor {
			bStroke = colorFromFlow(flowfile.RGBAColor(uint32(corePal.Border)))
		}
		hasOwnBorder := bt > 0 || brW > 0 || bb > 0 || blW > 0
		glassStyle, hasGlass := resolveGlassAttr(pl.el.Attr("glass"))
		blurPx, hasBlur := st.BackdropBlurPx, st.HasBackdropBlur
		drewGlass := false
		if hasGlass || (hasBlur && blurPx > 0) {
			sigma := resolveGlassBlurSigma(glassStyle, hasGlass, blurPx, hasBlur, bw, bh)
			if pngData, imgSz, gx, gy, gw, gh, ok := renderGlassBackdropPNG(backdrops, x, y, bw, bh, glassStyle, sigma, dark); ok {
				d.Save()
				traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
				d.Clip()
				d.DrawImageIn(core.ImageSource{Data: pngData, Size: imgSz}, gx, gy, gw, gh)
				d.Restore()
				drewGlass = true
				visCount++
			}
		}
		if hasOwnBG && fill != core.Transparent {
			if len(outerShadows) > 0 {
				if fill&0xff == 0xff || len(outerShadows) == 1 {
					hasSpreadCaster := false
					for si := len(outerShadows) - 1; si >= 0; si-- {
						if fill&0xff == 0xff && outerShadows[si].Spread < 0 {
							hasSpreadCaster = true
							break
						}
					}
					for si := len(outerShadows) - 1; si >= 0; si-- {
						sh := outerShadows[si]
						d.SetShadow(sh.Color, float32(sh.Offset.X), float32(sh.Offset.Y), float32(sh.Blur))
						if fill&0xff == 0xff && sh.Spread < 0 {
							sp := float32(sh.Spread)
							sw, shH := bw+2*sp, bh+2*sp
							if sw <= 0 || shH <= 0 {
								continue
							}
							traceRoundedRectPath(d, x-sp, y-sp, sw, shH,
								max(0, tl+sp), max(0, tr+sp), max(0, br+sp), max(0, bl+sp))
						} else {
							traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
						}
						d.SetFillColor(fill)
						d.Fill()
					}
					d.SetShadow(0, 0, 0, 0)
					if hasSpreadCaster {
						traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
						d.SetFillColor(fill)
						d.Fill()
					}
				} else {
					sh := outerShadows[len(outerShadows)-1]
					d.SetShadow(sh.Color, float32(sh.Offset.X), float32(sh.Offset.Y), float32(sh.Blur))
					traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
					d.SetFillColor(fill)
					d.Fill()
					d.SetShadow(0, 0, 0, 0)
				}
			} else {
				traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
				d.SetFillColor(fill)
				d.Fill()
			}
			visCount++
		}
		if len(grads) > 0 {
			if !hasOwnBG && len(outerShadows) > 0 {
				sh := outerShadows[len(outerShadows)-1]
				d.SetShadow(sh.Color, float32(sh.Offset.X), float32(sh.Offset.Y), float32(sh.Blur))
			}
			if drawExportGradients(d, grads, x, y, bw, bh, tl, tr, br, bl) {
				visCount++
			}
			if !hasOwnBG && len(outerShadows) > 0 {
				d.SetShadow(0, 0, 0, 0)
			}
		}
		if hasOwnBorder {
			d.SetStrokeColor(bStroke)
			if bDashed {
				d.SetLineDash(4, 3)
			}
			if bt == brW && brW == bb && bb == blW {
				traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
				d.SetLineWidth(bt)
				d.Stroke()
			} else {
				if bt > 0 {
					d.BeginPath().MoveTo(x, y+bt/2).LineTo(x+bw, y+bt/2).SetLineWidth(bt).Stroke()
				}
				if bb > 0 {
					d.BeginPath().MoveTo(x, y+bh-bb/2).LineTo(x+bw, y+bh-bb/2).SetLineWidth(bb).Stroke()
				}
				if blW > 0 {
					d.BeginPath().MoveTo(x+blW/2, y).LineTo(x+blW/2, y+bh).SetLineWidth(blW).Stroke()
				}
				if brW > 0 {
					d.BeginPath().MoveTo(x+bw-brW/2, y).LineTo(x+bw-brW/2, y+bh).SetLineWidth(brW).Stroke()
				}
			}
			if bDashed {
				d.SetLineDash()
			}
			visCount++
		} else if drewGlass && hasGlass {
			rim := core.RGBA(0xffffff, 0.45)
			if dark {
				rim = core.RGBA(0xffffff, 0.18)
			}
			off := float32(0.5)
			traceRoundedRectPath(d, x+off, y+off, max(0, bw-1), max(0, bh-1),
				max(0, tl-off), max(0, tr-off), max(0, br-off), max(0, bl-off))
			d.SetStrokeColor(rim).SetLineWidth(1).Stroke()
			visCount++
		}
		if st.Ring.Set {
			rw, rStroke, rInset := float32(st.Ring.Width), st.Ring.Color, st.Ring.Inset
			d.SetStrokeColor(rStroke).SetLineWidth(rw)
			if rInset {
				off := rw / 2
				traceRoundedRectPath(d, x+off, y+off, max(0, bw-rw), max(0, bh-rw),
					max(0, tl-off), max(0, tr-off), max(0, br-off), max(0, bl-off))
			} else {
				off := rw / 2
				maxRingR := min(bw+rw, bh+rw) / 2
				traceRoundedRectPath(d, x-off, y-off, bw+rw, bh+rw,
					min(maxRingR, tl+off), min(maxRingR, tr+off), min(maxRingR, br+off), min(maxRingR, bl+off))
			}
			d.Stroke()
			visCount++
		}

		if hasClip {
			d.Save()
			traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
			d.Clip()
			frame.saved++
		}

		fg, hasFG := st.Color, st.HasColor
		align, hasAlign := st.TextAlign, st.HasTextAlign
		fam, hasFam := st.FontFamily, st.HasFontFamily
		transform, hasTransform := st.TextTransform, st.HasTextTransform
		if !hasFG || !hasAlign || !hasFam || !hasTransform {
			infFG, infAlign, infFam, infTr, gotFG, gotAlign, gotFam, gotTr := inheritTextClass(i, hasFG, hasAlign, hasFam, hasTransform)
			if !hasFG && gotFG {
				fg = infFG
			} else if !hasFG {
				fg = corePal.Text
			}
			if !hasAlign && gotAlign {
				align = infAlign
			} else if !hasAlign {
				align = core.TextAlignLeft
			}
			if !hasFam && gotFam {
				fam = infFam
			}
			if !hasTransform && gotTr {
				transform = infTr
			}
		}

		emitWrappedText := func(txt string, defaultFS float32) {
			txt = applyTextTransform(txt, transform)
			fs := defaultFS
			if st.HasFontSize {
				fs = float32(st.FontSizePt)
			}
			weight := core.FontWeightNormal
			if st.HasFontWeight {
				weight = st.FontWeight
			}
			fontFamily := fam
			if hasFam {
				fontFamily = st.FontFamily
			}
			font := core.Font{Family: fontFamily, Size: core.Points(fs), Weight: weight, Italic: st.Italic}
			lineH := fs * 1.28
			if st.HasLineHeight && st.LineHeightMult == 0 && st.LineHeight > 0 {
				lineH = float32(st.LineHeight)
			} else if st.LineHeightMult > 0 {
				lineH = fs * float32(st.LineHeightMult)
			}
			padT, padR, padB, padL := float32(st.Padding[0]), float32(st.Padding[1]), float32(st.Padding[2]), float32(st.Padding[3])
			inL, inR := padL+blW, padR+brW
			inT, inB := padT+bt, padB+bb
			contentW := bw - inL - inR
			if contentW <= 0 {
				contentW = bw
				inL, inR = 0, 0
			}
			innerH := bh - inT - inB
			if innerH <= 0 {
				innerH = bh
				inT, inB = 0, 0
			}
			d.SetFillColor(fg)
			if st.OverflowHidden {
				d.Save()
				traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
				d.Clip()
				defer d.Restore()
			}
			if len(pl.lines) > 0 {
				lineTexts := make([]string, len(pl.lines))
				for li, tlInfo := range pl.lines {
					lineTexts[li] = strings.TrimRight(tlInfo.Text, " \t\r\n")
				}
				if align == core.TextAlignLeft && joinLinesForTspan && len(pl.lines) > 1 {
					lh := lineH
					if dy := float32(pl.lines[1].Bounds.Origin.Y - pl.lines[0].Bounds.Origin.Y); dy > 0 {
						lh = dy
					}
					ty0 := y + inT + float32(pl.lines[0].Bounds.Origin.Y)
					if pl.lines[0].Bounds.Size.Height > 0 {
						ty0 += max(0, (float32(pl.lines[0].Bounds.Size.Height)-fs)*0.22)
					}
					joined := strings.Join(lineTexts, "\n")
					lineHeights[svgEscapeAttr(joined)] = lh
					d.FillText(joined, x+inL+float32(pl.lines[0].Bounds.Origin.X), ty0, font)
					visCount++
					return
				}
				for li, tlInfo := range pl.lines {
					lineStr := lineTexts[li]
					if st.Truncate && li == 0 && len(pl.lines) == 1 && float64(tlInfo.Bounds.Size.Width) > float64(contentW) {
						lineStr = truncateExportText(lineStr, float64(contentW), font)
					}
					lx := x + inL + float32(tlInfo.Bounds.Origin.X)
					ly := y + inT + float32(tlInfo.Bounds.Origin.Y)
					if tlInfo.Bounds.Size.Height > 0 {
						ly += max(0, (float32(tlInfo.Bounds.Size.Height)-fs)*0.22)
					}
					d.FillText(lineStr, lx, ly, font)
					visCount++
				}
				return
			}
			nowrap := st.WhiteSpaceNoWrap
			lines := wrapExportText(txt, float64(contentW), font, nowrap)
			// Unmounted synthetic fixtures lack CoreText OnTextLayout lines, so keep
			// single-line boxes (innerH <= 1.65*lineH) from wrapping on slight metric drift.
			singleLineLaidOut := !strings.Contains(txt, "\n") && innerH <= lineH*1.65
			if !nowrap && len(lines) > 1 && singleLineLaidOut && measureExportTextWidth(txt, font) <= float64(contentW)*1.18 {
				lines = []string{strings.TrimSpace(txt)}
			}
			if len(lines) == 0 {
				return
			}
			if st.Truncate && measureExportTextWidth(lines[0], font) > float64(contentW) {
				lines = []string{truncateExportText(lines[0], float64(contentW), font)}
			}
			ty := y + inT + max(0, (lineH-fs)*0.22)
			if len(lines) == 1 && innerH > fs*1.2 {
				ty = y + inT + (innerH-fs)/2 - fs*0.04
			}
			if align == core.TextAlignLeft && joinLinesForTspan && len(lines) > 1 {
				joined := strings.Join(lines, "\n")
				lineHeights[svgEscapeAttr(joined)] = lineH
				d.FillText(joined, x+inL, ty, font)
				visCount++
				return
			}
			for li, line := range lines {
				lx := x + inL
				if align == core.TextAlignCenter {
					lw := float32(measureExportTextWidth(line, font))
					lx = x + inL + (contentW-lw)/2
				} else if align == core.TextAlignRight || align == core.TextAlignEnd {
					lw := float32(measureExportTextWidth(line, font))
					lx = x + inL + contentW - lw
				}
				d.FillText(line, lx, ty+float32(li)*lineH, font)
				visCount++
			}
		}

		emitRichElement := func(el flowfile.Element) {
			elSpans := el.Spans()
			if len(elSpans) == 0 {
				return
			}
			baseStyle := parseRichTextStyle(richTextStyle{
				font:      core.Font{Family: fam, Size: 14, Weight: core.FontWeightNormal},
				color:     fg,
				transform: transform,
				opacity:   1,
				align:     align,
			}, rawClass, vars, modes, dark, theme, w)
			runs := make([]richRun, 0, len(elSpans))
			for _, sp := range elSpans {
				txt := sp.Text
				if k := sp.Attr("key"); k != "" {
					txt = pics.say(lang, k, txt)
				}
				if txt == "" {
					continue
				}
				stSpan := parseRichTextStyle(baseStyle, withTokens(sp.Attr("class"), theme.Tokens), vars, modes, dark, theme, w)
				txt = applyTextTransform(txt, stSpan.transform)
				col := stSpan.color
				if stSpan.opacity < 0.999 {
					col = col.Faded(stSpan.opacity)
				}
				decCol := stSpan.decColor
				if decCol == 0 {
					decCol = col
				} else if stSpan.opacity < 0.999 {
					decCol = decCol.Faded(stSpan.opacity)
				}
				runs = append(runs, richRun{
					text:         txt,
					font:         stSpan.font,
					lineHeight:   stSpan.lineHeight,
					color:        col,
					underline:    stSpan.underline,
					lineThrough:  stSpan.lineThrough,
					decColor:     decCol,
					decThickness: stSpan.decThickness,
					decOffset:    stSpan.decOffset,
					decStyle:     stSpan.decStyle,
				})
			}
			if len(runs) == 0 {
				return
			}
			padT, padR, padB, padL := float32(st.Padding[0]), float32(st.Padding[1]), float32(st.Padding[2]), float32(st.Padding[3])
			inL, inR := padL+blW, padR+brW
			inT, inB := padT+bt, padB+bb
			contentW := bw - inL - inR
			if contentW <= 0 {
				contentW = bw
				inL, inR = 0, 0
			}
			innerH := bh - inT - inB
			if innerH <= 0 {
				innerH = bh
				inT, inB = 0, 0
			}
			lines, usedLayout := richLinesFromTextLayout(runs, pl.lines)
			if !usedLayout {
				lines = wrapRichRuns(runs, float64(contentW), baseStyle.nowrap)
			}
			if len(lines) == 0 {
				return
			}
			totalEmittedRuns := 0
			for _, line := range lines {
				totalEmittedRuns += len(line.runs)
			}
			useSVGInlineRich := joinLinesForTspan && totalEmittedRuns >= 2
			if st.OverflowHidden {
				d.Save()
				traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
				d.Clip()
				defer d.Restore()
			}
			type decLine struct {
				x0, x1, y, sw float32
				color         core.Color
				style         string
			}
			var decorations []decLine
			var spanDecors []string
			curY := y + inT
			if len(lines) == 1 && innerH > lines[0].maxFS*1.2 {
				curY = y + inT + (innerH-lines[0].maxFS)/2 - lines[0].maxFS*0.04
			} else if lines[0].lineH > lines[0].maxFS {
				curY += max(0, (lines[0].lineH-lines[0].maxFS)*0.22)
			}
			for _, line := range lines {
				if line.lineH <= 0 {
					line.lineH = baseStyle.lineHeight
				}
				if line.maxFS <= 0 {
					line.maxFS = float32(baseStyle.font.Size)
				}
				lx := x + inL
				if baseStyle.align == core.TextAlignCenter || baseStyle.align == core.TextAlignRight || baseStyle.align == core.TextAlignEnd {
					var visW float32
					for _, run := range line.runs {
						visW += float32(measureExportTextWidth(run.text, run.font))
					}
					if baseStyle.align == core.TextAlignCenter {
						lx = x + inL + (contentW-visW)/2
					} else {
						lx = x + inL + contentW - visW
					}
				}
				baseLineY := curY + line.maxFS*0.82
				for _, run := range line.runs {
					rw := float32(measureExportTextWidth(run.text, run.font))
					rfs := float32(run.font.Size)
					runTopY := baseLineY - rfs*0.82
					d.SetFillColor(run.color)
					d.FillText(run.text, lx, runTopY, run.font)
					visCount++
					nativeSVGDecor := useSVGInlineRich && (run.decStyle == "" || run.decStyle == "solid") && run.decColor == run.color && run.decThickness <= 0
					var decorTokens []string
					if run.underline || run.lineThrough {
						if nativeSVGDecor {
							if run.underline {
								decorTokens = append(decorTokens, "underline")
							}
							if run.lineThrough {
								decorTokens = append(decorTokens, "line-through")
							}
						} else {
							sw := run.decThickness
							if sw <= 0 {
								sw = max(float32(1), rfs*0.075)
							}
							if run.underline {
								off := run.decOffset
								if off <= 0 {
									off = max(float32(1.5), rfs*0.14)
								}
								decorations = append(decorations, decLine{
									x0: lx, x1: lx + rw, y: baseLineY + off, sw: sw, color: run.decColor, style: run.decStyle,
								})
							}
							if run.lineThrough {
								decorations = append(decorations, decLine{
									x0: lx, x1: lx + rw, y: baseLineY - rfs*0.30, sw: sw, color: run.decColor, style: run.decStyle,
								})
							}
						}
					}
					if useSVGInlineRich {
						spanDecors = append(spanDecors, strings.Join(decorTokens, " "))
					}
					lx += rw
				}
				curY += line.lineH
			}
			for _, dl := range decorations {
				d.SetStrokeColor(dl.color).SetLineWidth(dl.sw)
				switch dl.style {
				case "dashed":
					d.SetLineDash(max(2, dl.sw*3), max(1.5, dl.sw*2))
				case "dotted":
					d.SetLineDash(dl.sw, max(1.5, dl.sw*1.8))
				default:
					d.SetLineDash()
				}
				if dl.style == "double" {
					gap := max(float32(1.5), dl.sw*1.6)
					d.BeginPath().MoveTo(dl.x0, dl.y-gap/2).LineTo(dl.x1, dl.y-gap/2).Stroke()
					d.BeginPath().MoveTo(dl.x0, dl.y+gap/2).LineTo(dl.x1, dl.y+gap/2).Stroke()
				} else {
					d.BeginPath().MoveTo(dl.x0, dl.y).LineTo(dl.x1, dl.y).Stroke()
				}
				if dl.style == "dashed" || dl.style == "dotted" {
					d.SetLineDash()
				}
				visCount++
			}
			if useSVGInlineRich {
				richGroups[gid] = true
				richDecor[gid] = spanDecors
			}
		}

		env := primitiveEnv{
			Vars:      vars,
			Modes:     modes,
			Dark:      dark,
			Lang:      lang,
			Palette:   uiPal,
			SurfaceBG: frame.surfaceBG,
			ReadAsset: readAsset,
			Say:       say,
		}

		switch pl.el.Kind {
		case "text", "span":
			txt := pl.el.Text
			if k := pl.el.Attr("key"); k != "" {
				txt = pics.say(lang, k, txt)
			}
			if txt != "" {
				emitWrappedText(txt, 14)
			}
		case "rich":
			emitRichElement(pl.el)
		case "svg":
			resolved := svgResolveVars(pl.el.Text, vars, modes, dark, theme)
			if doc, err := core.ParseSVG([]byte(resolved)); err == nil {
				drawSVGInto(d, doc, x, y, bw, bh, fg)
				visCount++
			}
		case "icon":
			if doc, ok := resolveIconSVG(pl.el.Text, class, customSVGs, vars, modes, dark, theme); ok {
				drawSVGInto(d, doc, x, y, bw, bh, fg)
				visCount++
			}
		case "image", "avatar":
			drewMedia := false
			if src := pl.el.Attr("src"); src != "" {
				if p, ok := flowfile.AssetPath(src); ok {
					if a, exists := pics[p]; exists && a.present() {
						data := a.bytes()
						if flowfile.IsSVGAsset(p) || looksLikeSVGBytes(data) {
							resolved := svgResolveVars(string(data), vars, modes, dark, theme)
							if doc, err := core.ParseSVG([]byte(resolved)); err == nil {
								if pl.el.Kind == "avatar" {
									d.Save()
									d.BeginPath().RoundRect(x, y, bw, bh, maxR).Clip()
									drawSVGInto(d, doc, x, y, bw, bh, fg)
									d.Restore()
								} else {
									drawSVGInto(d, doc, x, y, bw, bh, fg)
								}
								drewMedia = true
								visCount++
							}
						} else if pl.el.Kind == "avatar" {
							drawExportImageFit(d, data, class, dark, x, y, bw, bh, maxR, maxR, maxR, maxR)
							drewMedia = true
							visCount++
						} else {
							drawExportImageFit(d, data, class, dark, x, y, bw, bh, tl, tr, br, bl)
							decoded, okDec := decodedBackdrops[p]
							if !okDec {
								if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
									decoded = img
								}
								decodedBackdrops[p] = decoded
							}
							if decoded != nil {
								nb := decoded.Bounds()
								if nb.Dx() > 0 && nb.Dy() > 0 {
									sx, sy, sw, sh, dx, dy, dw, dh, _ := computeObjectFitRects(float64(nb.Dx()), float64(nb.Dy()), class, dark, x, y, bw, bh)
									backdrops = append(backdrops, exportBackdropImage{
										clipX: float64(x), clipY: float64(y), clipW: float64(bw), clipH: float64(bh),
										sx: sx, sy: sy, sw: sw, sh: sh,
										dx: dx, dy: dy, dw: dw, dh: dh,
										img: decoded,
									})
								}
							}
							drewMedia = true
							visCount++
						}
					}
				}
			}
			if pl.el.Kind == "avatar" {
				if drewMedia {
					drawExportAvatarStatusDot(d, pl.el, x, y, bw, bh, uiPal)
				} else {
					drawExportPrimitive(d, pl.el, class, x, y, bw, bh, tl, tr, br, bl, hasOwnBG, hasOwnBorder, w, h, env)
					visCount++
				}
			}
		case "chart", "table", "calendar", "map", "overlay",
			"switch", "slider", "input", "select", "checkbox", "radio", "segmented", "progress":
			beforeOps := len(d.Ops)
			drawExportPrimitive(d, pl.el, class, x, y, bw, bh, tl, tr, br, bl, hasOwnBG, hasOwnBorder, w, h, env)
			if len(d.Ops) > beforeOps {
				visCount++
			}
		}

		stack = append(stack, frame)
	}
	popNonAncestors(-1)
	d.Restore()
	return d, w, h, bg, lineHeights, groups, richGroups, richDecor
}
