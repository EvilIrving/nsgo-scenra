package scenraview

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func exportUIPaletteFromCore(corePal core.Palette, dark bool) ui.Palette {
	p := exportUIPalette(dark)
	if corePal.Background != 0 {
		p.Background = corePal.Background
	}
	if corePal.Surface != 0 {
		p.Surface = corePal.Surface
	}
	if corePal.Border != 0 {
		p.Border = corePal.Border
	}
	if corePal.Text != 0 {
		p.Text = corePal.Text
	}
	if corePal.TextMuted != 0 {
		p.Muted = corePal.TextMuted
	}
	if corePal.Accent != 0 {
		p.Accent = corePal.Accent
		p.AccentFill = corePal.Accent
	}
	if corePal.AccentText != 0 {
		p.OnAccent = corePal.AccentText
	}
	if corePal.Success != 0 {
		p.Up = corePal.Success
	}
	if corePal.Warning != 0 {
		p.Warn = corePal.Warning
	}
	if corePal.Danger != 0 {
		p.Danger = corePal.Danger
	}
	if corePal.Colors != nil {
		if c := corePal.Colors["inset"]; c != 0 {
			p.Inset = c
		}
		if c := corePal.Colors["raised"]; c != 0 {
			p.Raised = c
		}
		if c := corePal.Colors["field"]; c != 0 {
			p.Field = c
		}
		if c := corePal.Colors["fieldBorder"]; c != 0 {
			p.FieldBorder = c
		}
		if c := corePal.Colors["line"]; c != 0 {
			p.Line = c
		}
		if c := corePal.Colors["faint"]; c != 0 {
			p.Faint = c
		}
		if c := corePal.Colors["accentFill"]; c != 0 {
			p.AccentFill = c
		}
		if c := corePal.Colors["track"]; c != 0 {
			p.Track = c
		}
		if c := corePal.Colors["knob"]; c != 0 {
			p.Knob = c
		}
		if c := corePal.Colors["info"]; c != 0 {
			p.Info = c
		}
	}
	if p.Faint == 0 {
		p.Faint = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.36)
	}
	if p.Track == 0 {
		p.Track = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.14)
	}
	if p.Knob == 0 {
		p.Knob = core.RGB(0xffffff)
	}
	if p.AccentFill == 0 {
		p.AccentFill = p.Accent
	}
	if p.OnAccent == 0 {
		p.OnAccent = ensureContrast(core.RGB(0xffffff), p.AccentFill, 4.5)
	}
	return p
}

func drawExportPrimitive(d *core.Drawing, el flowfile.Element, class string, x, y, bw, bh float32, tl, tr, br, bl float32, hasOwnBG, hasOwnBorder bool, screenW, screenH float64, env primitiveEnv) {
	p, dark := resolvePrimitivePalette(env)
	d.Save()
	defer func() {
		d.Restore()
		d.SetTextAlign(core.TextAlignLeft)
		d.SetTextBaseline(core.BaselineTop)
	}()

	switch el.Kind {
	case "chart":
		drawExportChart(d, el, x, y, bw, bh, tl, tr, br, bl, hasOwnBG, p, dark, env)
	case "table":
		drawExportTable(d, el, x, y, bw, bh, tl, tr, br, bl, hasOwnBG, hasOwnBorder, p, dark, env)
	case "progress":
		drawExportProgress(d, el, class, x, y, bw, bh, p, env)
	case "calendar":
		drawExportCalendar(d, el, x, y, bw, bh, hasOwnBG, hasOwnBorder, p, dark, env)
	case "map":
		spec, err := flowfile.ParseMapSpec(el)
		if err != nil {
			spec = flowfile.MapSpec{}
		}
		rad := max(max(tl, tr), max(br, bl))
		if rad <= 0 {
			rad = min(12, min(bw, bh)/2)
			tl, tr, br, bl = rad, rad, rad, rad
		}
		d.Save()
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
		d.Clip()
		d.Translate(x, y)
		drawVectorMap(d, core.Size{Width: core.Points(bw), Height: core.Points(bh)}, spec, dark, false)
		d.Restore()
		if !hasOwnBorder {
			traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
			d.SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
		}
	case "avatar":
		drawExportAvatar(d, el, x, y, bw, bh, hasOwnBG, p, env)
	case "switch":
		drawExportSwitch(d, el, x, y, bw, bh, p, env)
	case "slider":
		drawExportSlider(d, el, class, x, y, bw, bh, p, env)
	case "input":
		drawExportInput(d, el, x, y, bw, bh, p, env)
	case "select":
		drawExportSelect(d, el, x, y, bw, bh, p, env)
	case "checkbox":
		drawExportCheckbox(d, el, x, y, bw, bh, p, env)
	case "radio":
		drawExportRadio(d, el, x, y, bw, bh, p, env)
	case "segmented":
		drawExportSegmented(d, el, x, y, bw, bh, p, env)
	case "overlay":
		drawExportOverlay(d, el, x, y, bw, bh, hasOwnBG, hasOwnBorder, screenW, screenH, p, dark)
	}
}

func truncateExportText(s string, maxW float64, font core.Font) string {
	if s == "" || maxW <= 0 {
		return ""
	}
	if measureExportTextWidth(s, font) <= maxW {
		return s
	}
	ell := "…"
	ellW := measureExportTextWidth(ell, font)
	if ellW >= maxW {
		return ell
	}
	runes := []rune(s)
	var b strings.Builder
	w := 0.0
	for _, r := range runes {
		rw := measureExportRuneWidth(r, font)
		if w+rw+ellW > maxW {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	if b.Len() == 0 {
		return ell
	}
	b.WriteString(ell)
	return b.String()
}

func drawExportTextAt(d *core.Drawing, s string, x, y float32, font core.Font, color core.Color, align core.TextAlign, maxW float32) {
	if s == "" {
		return
	}
	if maxW > 0 {
		s = truncateExportText(s, float64(maxW), font)
	}
	tw := float32(measureExportTextWidth(s, font))
	tx := x
	switch align {
	case core.TextAlignCenter:
		tx = x - tw/2
	case core.TextAlignRight, core.TextAlignEnd:
		tx = x - tw
	}
	d.SetTextAlign(core.TextAlignLeft)
	d.SetTextBaseline(core.BaselineTop)
	d.SetFillColor(color)
	d.FillText(s, tx, y, font)
}

func drawExportChevronDown(d *core.Drawing, cx, cy, size float32, c core.Color) {
	h := size * 0.28
	w := size * 0.50
	d.BeginPath()
	d.MoveTo(cx-w/2, cy-h/2)
	d.LineTo(cx, cy+h/2)
	d.LineTo(cx+w/2, cy-h/2)
	d.SetStrokeColor(c).SetLineWidth(1.5).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
}

func drawExportChevronH(d *core.Drawing, cx, cy, size float32, right bool, c core.Color) {
	dir := float32(-1)
	if right {
		dir = 1
	}
	d.BeginPath()
	d.MoveTo(cx-dir*size*0.20, cy-size*0.36)
	d.LineTo(cx+dir*size*0.20, cy)
	d.LineTo(cx-dir*size*0.20, cy+size*0.36)
	d.SetStrokeColor(c).SetLineWidth(1.4).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
}

func drawExportCheckmark(d *core.Drawing, cx, cy, size float32, c core.Color) {
	d.BeginPath()
	d.MoveTo(cx-size*0.28, cy+size*0.02)
	d.LineTo(cx-size*0.06, cy+size*0.24)
	d.LineTo(cx+size*0.30, cy-size*0.20)
	d.SetStrokeColor(c).SetLineWidth(max(1.4, size*0.14)).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
}

// --- Chart ---

func traceSmoothLine(d *core.Drawing, pts [][2]float32, smooth bool) {
	n := len(pts)
	if n == 0 {
		return
	}
	d.MoveTo(pts[0][0], pts[0][1])
	if n == 1 {
		return
	}
	if !smooth || n == 2 {
		for i := 1; i < n; i++ {
			d.LineTo(pts[i][0], pts[i][1])
		}
		return
	}
	// Catmull-Rom spline converted to cubic Bezier segments.
	for i := 0; i < n-1; i++ {
		p0 := pts[max(0, i-1)]
		p1 := pts[i]
		p2 := pts[i+1]
		p3 := pts[min(n-1, i+2)]
		c1x := p1[0] + (p2[0]-p0[0])/6
		c1y := p1[1] + (p2[1]-p0[1])/6
		c2x := p2[0] - (p3[0]-p1[0])/6
		c2y := p2[1] - (p3[1]-p1[1])/6
		d.CubicTo(c1x, c1y, c2x, c2y, p2[0], p2[1])
	}
}

func traceDonutArc(d *core.Drawing, cx, cy, rOuter, rInner, a0, a1 float32) {
	d.BeginPath()
	if rInner <= 0.5 {
		d.MoveTo(cx, cy)
		d.Arc(cx, cy, rOuter, a0, a1, false)
		d.ClosePath()
		return
	}
	sx, sy := cx+rOuter*float32(math.Cos(float64(a0))), cy+rOuter*float32(math.Sin(float64(a0)))
	d.MoveTo(sx, sy)
	d.Arc(cx, cy, rOuter, a0, a1, false)
	d.Arc(cx, cy, rInner, a1, a0, true)
	d.ClosePath()
}

func traceTopRoundedBar(d *core.Drawing, x, y, w, h, r float32) {
	if h <= 0 || w <= 0 {
		return
	}
	r = min(r, min(w/2, h))
	if r <= 0.2 {
		d.BeginPath().Rect(x, y, w, h)
		return
	}
	d.BeginPath()
	d.MoveTo(x, y+h)
	d.LineTo(x, y+r)
	d.QuadTo(x, y, x+r, y)
	d.LineTo(x+w-r, y)
	d.QuadTo(x+w, y, x+w, y+r)
	d.LineTo(x+w, y+h)
	d.ClosePath()
}

func traceRightRoundedBar(d *core.Drawing, x, y, w, h, r float32) {
	if h <= 0 || w <= 0 {
		return
	}
	r = min(r, min(w, h/2))
	if r <= 0.2 {
		d.BeginPath().Rect(x, y, w, h)
		return
	}
	d.BeginPath()
	d.MoveTo(x, y)
	d.LineTo(x+w-r, y)
	d.QuadTo(x+w, y, x+w, y+r)
	d.LineTo(x+w, y+h-r)
	d.QuadTo(x+w, y+h, x+w-r, y+h)
	d.LineTo(x, y+h)
	d.ClosePath()
}

func drawExportChart(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, tl, tr, br, bl float32, hasOwnBG bool, p ui.Palette, dark bool, env primitiveEnv) {
	spec, err := specLoadChartData(el, env)
	chartType := specChartType(spec, el)
	surface := opaqueColor(p.Surface)
	if env.SurfaceBG != 0 && env.SurfaceBG&0xff >= 0xfa {
		surface = opaqueColor(env.SurfaceBG)
	}
	palette := specChartSeriesColors(spec, dark, surface, func(raw string) (core.Color, bool) {
		return parsePrimitiveColor(raw, dark, env)
	})
	colorAt := func(i int) core.Color { return palette[i%len(palette)] }
	gridColor := ui.Mix(surface, opaqueColor(p.Text), 0.11)
	axisLineColor := ui.Mix(surface, opaqueColor(p.Text), 0.20)
	axisTextColor := ensureContrast(p.Muted, surface, 3.0)
	if dark {
		gridColor = ui.Mix(surface, opaqueColor(p.Text), 0.14)
		axisLineColor = ui.Mix(surface, opaqueColor(p.Text), 0.24)
	}

	if err != nil || len(spec.Rows) == 0 || len(spec.Data) == 0 {
		drawExportChartFallback(d, chartType, x, y, bw, bh, tl, tr, br, bl, p)
		return
	}

	isSparkline := chartType == "sparkline"
	showGrid, showAxes, smooth := specChartChromeDefaults(spec, chartType)

	seriesNames := make([]string, len(spec.Data))
	for i, s := range spec.Data {
		seriesNames[i] = s.Name
	}
	if chartType == "pie" || chartType == "donut" {
		seriesNames = specCategoryNames(spec.Data[0].Values, spec.Labels)
	} else if chartType == "sankey" {
		nodeNames, _ := extractSankeyData(spec)
		seriesNames = nodeNames
	} else if chartType == "treemap" {
		_, _, _, tLabels := extractTreemapData(spec)
		seriesNames = tLabels
	}

	legendPos := specResolveLegendPosition(spec.Legend, chartType, len(seriesNames))
	if chartType == "sankey" || chartType == "treemap" || chartType == "heatmap" {
		legendPos = ""
	}
	px, py, pw, ph := x, y, bw, bh
	legendFont := core.Font{Size: 10.5}
	if legendPos != "" && len(seriesNames) > 0 && bw > 60 && bh > 48 {
		switch legendPos {
		case "top":
			lh := float32(20)
			drawExportChartLegend(d, seriesNames, palette, x+4, y+2, bw-8, false, legendFont, p.Muted)
			py += lh
			ph -= lh
		case "bottom":
			lh := float32(20)
			drawExportChartLegend(d, seriesNames, palette, x+4, y+bh-lh+2, bw-8, false, legendFont, p.Muted)
			ph -= lh
		case "right":
			lw := min(bw*0.36, float32(120))
			drawExportChartLegend(d, seriesNames, palette, x+bw-lw+8, y+8, lw-8, true, legendFont, p.Muted)
			pw -= lw
		case "left":
			lw := min(bw*0.36, float32(120))
			drawExportChartLegend(d, seriesNames, palette, x+4, y+8, lw-8, true, legendFont, p.Muted)
			px += lw
			pw -= lw
		}
	}
	if pw < 8 || ph < 8 {
		return
	}

	axisFont := core.Font{Size: 9.5}
	padL, padR, padT, padB := float32(4), float32(4), float32(4), float32(4)
	if isSparkline {
		padL, padR, padT, padB = 1, 1, 2, 2
	} else if showAxes && chartType != "pie" && chartType != "donut" && chartType != "radar" && chartType != "sankey" && chartType != "treemap" {
		if chartType == "hbar" {
			padL, padR, padT, padB = min(64, pw*0.28), 10, 6, 20
		} else if chartType == "heatmap" {
			padL, padR, padT, padB = min(52, pw*0.24), 6, 6, 20
		} else {
			padL, padR, padT, padB = min(40, pw*0.20), 10, 8, 20
		}
	}
	cx0, cy0 := px+padL, py+padT
	cw, ch := max(4, pw-padL-padR), max(4, ph-padT-padB)

	switch chartType {
	case "sparkline":
		vals := spec.Data[0].Values
		minV, maxV := math.Inf(1), math.Inf(-1)
		for _, v := range vals {
			if !math.IsNaN(v) {
				minV = min(minV, v)
				maxV = max(maxV, v)
			}
		}
		if math.IsInf(minV, 1) {
			return
		}
		if maxV <= minV {
			maxV = minV + 1
		}
		pts := make([][2]float32, 0, len(vals))
		for i, v := range vals {
			if math.IsNaN(v) {
				continue
			}
			t := float32(0.5)
			if len(vals) > 1 {
				t = float32(i) / float32(len(vals)-1)
			}
			ny := float32((v - minV) / (maxV - minV))
			pts = append(pts, [2]float32{cx0 + t*cw, cy0 + ch*(1-ny)})
		}
		if len(pts) >= 2 {
			c := colorAt(0)
			areaAlpha := float32(0.18)
			if dark {
				areaAlpha = 0.24
			}
			d.BeginPath()
			traceSmoothLine(d, pts, smooth)
			d.LineTo(pts[len(pts)-1][0], cy0+ch)
			d.LineTo(pts[0][0], cy0+ch)
			d.ClosePath()
			d.SetFillColor(c.Faded(areaAlpha)).Fill()
			d.BeginPath()
			traceSmoothLine(d, pts, smooth)
			d.SetStrokeColor(c).SetLineWidth(1.75).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
		}

	case "line", "area":
		minV, maxV := math.Inf(1), math.Inf(-1)
		for _, s := range spec.Data {
			for _, v := range s.Values {
				if !math.IsNaN(v) {
					minV = min(minV, v)
					maxV = max(maxV, v)
				}
			}
		}
		if math.IsInf(minV, 1) {
			return
		}
		lo, hi, ticks := specNiceChartBounds(minV, maxV, chartType == "area")
		span := max(1e-9, hi-lo)
		mapY := func(v float64) float32 {
			return cy0 + ch*float32(1-(v-lo)/span)
		}
		if showGrid {
			d.SetStrokeColor(gridColor).SetLineWidth(1).SetLineDash(3, 3)
			for _, tv := range ticks {
				gy := mapY(tv)
				d.BeginPath().MoveTo(cx0, gy).LineTo(cx0+cw, gy).Stroke()
			}
			d.SetLineDash()
		}
		if showAxes {
			d.SetStrokeColor(axisLineColor).SetLineWidth(1)
			d.BeginPath().MoveTo(cx0, cy0+ch).LineTo(cx0+cw, cy0+ch).Stroke()
			for _, tv := range ticks {
				gy := mapY(tv)
				drawExportTextAt(d, specFormatCompactNumber(tv), cx0-6, gy-5, axisFont, axisTextColor, core.TextAlignRight, padL-6)
			}
			drawExportXLabels(d, spec.Labels, cx0, cy0+ch+5, cw, false, axisFont, axisTextColor)
		}
		nCols := len(spec.Labels)
		if nCols < len(spec.Data[0].Values) {
			nCols = len(spec.Data[0].Values)
		}
		baseY := mapY(max(lo, min(hi, 0)))
		for si, s := range spec.Data {
			pts := make([][2]float32, 0, len(s.Values))
			for i, v := range s.Values {
				if math.IsNaN(v) {
					continue
				}
				t := float32(0.5)
				if nCols > 1 {
					t = float32(i) / float32(nCols-1)
				}
				pts = append(pts, [2]float32{cx0 + t*cw, mapY(v)})
			}
			if len(pts) == 0 {
				continue
			}
			c := colorAt(si)
			if chartType == "area" && len(pts) >= 2 {
				alpha := float32(0.16)
				if dark {
					alpha = 0.22
				}
				d.BeginPath()
				traceSmoothLine(d, pts, smooth)
				d.LineTo(pts[len(pts)-1][0], baseY)
				d.LineTo(pts[0][0], baseY)
				d.ClosePath()
				d.SetFillColor(c.Faded(alpha)).Fill()
			}
			if len(pts) >= 2 {
				d.BeginPath()
				traceSmoothLine(d, pts, smooth)
				d.SetStrokeColor(c).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
			} else {
				d.BeginPath().Ellipse(pts[0][0], pts[0][1], 3, 3).SetFillColor(c).Fill()
			}
		}

	case "bar", "stacked", "grouped":
		nCats := len(spec.Labels)
		if nCats == 0 && len(spec.Data) > 0 {
			nCats = len(spec.Data[0].Values)
		}
		if nCats == 0 {
			return
		}
		minV, maxV := 0.0, 0.0
		if chartType == "stacked" {
			for ci := range nCats {
				posSum, negSum := 0.0, 0.0
				for _, s := range spec.Data {
					if ci < len(s.Values) && !math.IsNaN(s.Values[ci]) {
						if s.Values[ci] >= 0 {
							posSum += s.Values[ci]
						} else {
							negSum += s.Values[ci]
						}
					}
				}
				maxV = max(maxV, posSum)
				minV = min(minV, negSum)
			}
		} else {
			for _, s := range spec.Data {
				for _, v := range s.Values {
					if !math.IsNaN(v) {
						minV = min(minV, v)
						maxV = max(maxV, v)
					}
				}
			}
		}
		lo, hi, ticks := specNiceChartBounds(minV, maxV, true)
		span := max(1e-9, hi-lo)
		mapY := func(v float64) float32 { return cy0 + ch*float32(1-(v-lo)/span) }
		baseY := mapY(0)
		if showGrid {
			d.SetStrokeColor(gridColor).SetLineWidth(1).SetLineDash(3, 3)
			for _, tv := range ticks {
				gy := mapY(tv)
				d.BeginPath().MoveTo(cx0, gy).LineTo(cx0+cw, gy).Stroke()
			}
			d.SetLineDash()
		}
		if showAxes {
			d.SetStrokeColor(axisLineColor).SetLineWidth(1)
			d.BeginPath().MoveTo(cx0, baseY).LineTo(cx0+cw, baseY).Stroke()
			for _, tv := range ticks {
				gy := mapY(tv)
				drawExportTextAt(d, specFormatCompactNumber(tv), cx0-6, gy-5, axisFont, axisTextColor, core.TextAlignRight, padL-6)
			}
			drawExportXLabels(d, spec.Labels, cx0, cy0+ch+5, cw, true, axisFont, axisTextColor)
		}
		step := cw / float32(nCats)
		bandW := step * 0.72
		singleMultiColor := chartType == "bar" && len(spec.Data) == 1 && len(spec.Colors) > 1 && len(palette) > 1
		switch chartType {
		case "stacked":
			for ci := range nCats {
				bx := cx0 + float32(ci)*step + (step-bandW)/2
				posAcc, negAcc := 0.0, 0.0
				for si, s := range spec.Data {
					if ci >= len(s.Values) || math.IsNaN(s.Values[ci]) {
						continue
					}
					v := s.Values[ci]
					if v >= 0 {
						y1 := mapY(posAcc + v)
						y0 := mapY(posAcc)
						posAcc += v
						if si == len(spec.Data)-1 {
							traceTopRoundedBar(d, bx, y1, bandW, max(0, y0-y1), 4)
						} else {
							d.BeginPath().Rect(bx, y1, bandW, max(0, y0-y1))
						}
					} else {
						y0 := mapY(negAcc)
						y1 := mapY(negAcc + v)
						negAcc += v
						d.BeginPath().Rect(bx, y0, bandW, max(0, y1-y0))
					}
					d.SetFillColor(colorAt(si)).Fill()
				}
			}
		case "grouped":
			ns := max(1, len(spec.Data))
			gap := float32(2)
			subW := max(2, (bandW-gap*float32(ns-1))/float32(ns))
			for ci := range nCats {
				gx := cx0 + float32(ci)*step + (step-bandW)/2
				for si, s := range spec.Data {
					if ci >= len(s.Values) || math.IsNaN(s.Values[ci]) {
						continue
					}
					v := s.Values[ci]
					vy := mapY(v)
					bx := gx + float32(si)*(subW+gap)
					if v >= 0 {
						traceTopRoundedBar(d, bx, vy, subW, max(0, baseY-vy), 3)
					} else {
						d.BeginPath().Rect(bx, baseY, subW, max(0, vy-baseY))
					}
					d.SetFillColor(colorAt(si)).Fill()
				}
			}
		default: // bar
			for ci := range nCats {
				bx := cx0 + float32(ci)*step + (step-bandW)/2
				s := spec.Data[0]
				if ci >= len(s.Values) || math.IsNaN(s.Values[ci]) {
					continue
				}
				v := s.Values[ci]
				vy := mapY(v)
				c := colorAt(0)
				if singleMultiColor {
					c = colorAt(ci)
				}
				if v >= 0 {
					traceTopRoundedBar(d, bx, vy, bandW, max(0, baseY-vy), 4)
				} else {
					d.BeginPath().Rect(bx, baseY, bandW, max(0, vy-baseY))
				}
				d.SetFillColor(c).Fill()
			}
		}

	case "hbar":
		nCats := len(spec.Labels)
		if nCats == 0 && len(spec.Data) > 0 {
			nCats = len(spec.Data[0].Values)
		}
		if nCats == 0 {
			return
		}
		minV, maxV := 0.0, 0.0
		for _, s := range spec.Data {
			for _, v := range s.Values {
				if !math.IsNaN(v) {
					minV = min(minV, v)
					maxV = max(maxV, v)
				}
			}
		}
		lo, hi, ticks := specNiceChartBounds(minV, maxV, true)
		span := max(1e-9, hi-lo)
		mapX := func(v float64) float32 { return cx0 + cw*float32((v-lo)/span) }
		baseX := mapX(0)
		if showGrid {
			d.SetStrokeColor(gridColor).SetLineWidth(1).SetLineDash(3, 3)
			for _, tv := range ticks {
				gx := mapX(tv)
				d.BeginPath().MoveTo(gx, cy0).LineTo(gx, cy0+ch).Stroke()
			}
			d.SetLineDash()
		}
		if showAxes {
			d.SetStrokeColor(axisLineColor).SetLineWidth(1)
			d.BeginPath().MoveTo(baseX, cy0).LineTo(baseX, cy0+ch).Stroke()
			for _, tv := range ticks {
				gx := mapX(tv)
				drawExportTextAt(d, specFormatCompactNumber(tv), gx, cy0+ch+5, axisFont, axisTextColor, core.TextAlignCenter, 0)
			}
		}
		step := ch / float32(nCats)
		bandH := step * 0.68
		singleMultiColor := len(spec.Data) == 1 && len(spec.Colors) > 1 && len(palette) > 1
		for ci := range nCats {
			by := cy0 + float32(ci)*step + (step-bandH)/2
			if showAxes && ci < len(spec.Labels) {
				drawExportTextAt(d, spec.Labels[ci], cx0-6, by+bandH/2-5, axisFont, axisTextColor, core.TextAlignRight, padL-8)
			}
			if ci >= len(spec.Data[0].Values) {
				continue
			}
			v := spec.Data[0].Values[ci]
			if math.IsNaN(v) {
				continue
			}
			vx := mapX(v)
			c := colorAt(0)
			if singleMultiColor {
				c = colorAt(ci)
			}
			if v >= 0 {
				traceRightRoundedBar(d, baseX, by, max(0, vx-baseX), bandH, 4)
			} else {
				d.BeginPath().Rect(vx, by, max(0, baseX-vx), bandH)
			}
			d.SetFillColor(c).Fill()
		}

	case "pie", "donut":
		vals := spec.Data[0].Values
		total := 0.0
		for _, v := range vals {
			if !math.IsNaN(v) && v > 0 {
				total += v
			}
		}
		if total <= 0 {
			return
		}
		rOuter := max(8, min(cw, ch)/2-4)
		rInner := float32(0)
		if chartType == "donut" {
			ratio := float32(0.58)
			if spec.Inner != nil {
				ratio = specDonutInnerRatio(spec, chartType)
			}
			rInner = rOuter * ratio
		}
		ccx, ccy := cx0+cw/2, cy0+ch/2
		ang := float32(-math.Pi / 2)
		for i, v := range vals {
			if math.IsNaN(v) || v <= 0 {
				continue
			}
			sweep := float32(v/total) * 2 * math.Pi
			a0 := ang
			a1 := ang + sweep
			traceDonutArc(d, ccx, ccy, rOuter, rInner, a0, a1)
			d.SetFillColor(colorAt(i)).Fill()
			if len(vals) > 1 {
				d.SetStrokeColor(surface).SetLineWidth(1.5).SetLineJoin(core.JoinRound).Stroke()
			}
			ang += sweep
		}

	case "scatter":
		xs, ys, sizes, numericX := extractScatterData(spec)
		if len(ys) == 0 {
			return
		}
		minY, maxY := math.Inf(1), math.Inf(-1)
		minX, maxX := math.Inf(1), math.Inf(-1)
		for i := range ys {
			if !math.IsNaN(ys[i]) {
				minY = min(minY, ys[i])
				maxY = max(maxY, ys[i])
			}
			xv := float64(i)
			if numericX && i < len(xs) {
				xv = xs[i]
			}
			minX = min(minX, xv)
			maxX = max(maxX, xv)
		}
		if math.IsInf(minY, 1) {
			return
		}
		loY, hiY, ticksY := specNiceChartBounds(minY, maxY, false)
		loX, hiX, ticksX := specNiceChartBounds(minX, maxX, false)
		spanY := max(1e-9, hiY-loY)
		spanX := max(1e-9, hiX-loX)
		mapX := func(v float64) float32 { return cx0 + cw*float32((v-loX)/spanX) }
		mapY := func(v float64) float32 { return cy0 + ch*float32(1-(v-loY)/spanY) }
		if showGrid {
			d.SetStrokeColor(gridColor).SetLineWidth(1).SetLineDash(3, 3)
			for _, tv := range ticksY {
				gy := mapY(tv)
				d.BeginPath().MoveTo(cx0, gy).LineTo(cx0+cw, gy).Stroke()
			}
			d.SetLineDash()
		}
		if showAxes {
			d.SetStrokeColor(axisLineColor).SetLineWidth(1)
			d.BeginPath().MoveTo(cx0, cy0+ch).LineTo(cx0+cw, cy0+ch).Stroke()
			for _, tv := range ticksY {
				gy := mapY(tv)
				drawExportTextAt(d, specFormatCompactNumber(tv), cx0-6, gy-5, axisFont, axisTextColor, core.TextAlignRight, padL-6)
			}
			if numericX {
				for _, tv := range ticksX {
					gx := mapX(tv)
					drawExportTextAt(d, specFormatCompactNumber(tv), gx, cy0+ch+5, axisFont, axisTextColor, core.TextAlignCenter, 0)
				}
			} else {
				drawExportXLabels(d, spec.Labels, cx0, cy0+ch+5, cw, false, axisFont, axisTextColor)
			}
		}
		minS, maxS := math.Inf(1), math.Inf(-1)
		for _, sv := range sizes {
			if !math.IsNaN(sv) {
				minS = min(minS, sv)
				maxS = max(maxS, sv)
			}
		}
		dotFill := colorAt(0).Faded(0.85)
		for i, yv := range ys {
			if math.IsNaN(yv) {
				continue
			}
			xv := float64(i)
			if numericX && i < len(xs) {
				xv = xs[i]
			}
			r := float32(4.5)
			if i < len(sizes) && !math.IsNaN(sizes[i]) && maxS > minS {
				r = 3 + 9*float32((sizes[i]-minS)/(maxS-minS))
			}
			d.BeginPath().Ellipse(mapX(xv), mapY(yv), r, r).SetFillColor(dotFill).Fill().SetStrokeColor(surface).SetLineWidth(1).Stroke()
		}

	case "heatmap":
		hx, hy, hv, xDom, yDom, hLabels := extractHeatmapData(spec)
		if len(xDom) == 0 || len(yDom) == 0 {
			return
		}
		minV, maxV := math.Inf(1), math.Inf(-1)
		for _, v := range hv {
			if !math.IsNaN(v) {
				minV = min(minV, v)
				maxV = max(maxV, v)
			}
		}
		if math.IsInf(minV, 1) {
			return
		}
		low := ui.Mix(surface, colorAt(0), 0.14)
		mid := ui.Mix(surface, colorAt(0), 0.52)
		high := colorAt(0)
		cellW := cw / float32(len(xDom))
		cellH := ch / float32(len(yDom))
		gap := float32(2)
		xIdx := map[string]int{}
		yIdx := map[string]int{}
		for i, lbl := range xDom {
			xIdx[lbl] = i
		}
		for i, lbl := range yDom {
			yIdx[lbl] = i
		}
		valFont := core.Font{Size: 9.5}
		for i, v := range hv {
			if math.IsNaN(v) {
				continue
			}
			xi, okX := xIdx[hx[i]]
			yi, okY := yIdx[hy[i]]
			if !okX || !okY {
				continue
			}
			t := 0.5
			if maxV > minV {
				t = clampF((v-minV)/(maxV-minV), 0, 1)
			}
			var fill core.Color
			if t < 0.5 {
				fill = ui.Mix(low, mid, float32(t*2))
			} else {
				fill = ui.Mix(mid, high, float32((t-0.5)*2))
			}
			rx := cx0 + float32(xi)*cellW + gap/2
			ry := cy0 + float32(yi)*cellH + gap/2
			rw := max(2, cellW-gap)
			rh := max(2, cellH-gap)
			d.BeginPath().RoundRect(rx, ry, rw, rh, 3).SetFillColor(fill).Fill()
			if rw >= 24 && rh >= 14 && i < len(hLabels) && hLabels[i] != "" {
				tc := colorBestInk(fill)
				drawExportTextAt(d, hLabels[i], rx+rw/2, ry+rh/2-5, valFont, tc, core.TextAlignCenter, rw-2)
			}
		}
		if showAxes {
			for i, lbl := range xDom {
				drawExportTextAt(d, lbl, cx0+(float32(i)+0.5)*cellW, cy0+ch+5, axisFont, axisTextColor, core.TextAlignCenter, cellW)
			}
			for i, lbl := range yDom {
				drawExportTextAt(d, lbl, cx0-6, cy0+(float32(i)+0.5)*cellH-5, axisFont, axisTextColor, core.TextAlignRight, padL-8)
			}
		}

	case "radar":
		n := len(spec.Labels)
		if n == 0 && len(spec.Data) > 0 {
			n = len(spec.Data[0].Values)
		}
		if n < 3 {
			return
		}
		maxVal := 1.0
		for _, s := range spec.Data {
			for _, v := range s.Values {
				if !math.IsNaN(v) && v > maxVal {
					maxVal = v
				}
			}
		}
		ccx, ccy := cx0+cw/2, cy0+ch/2
		rMax := max(10, min(cw, ch)/2-18)
		pointAt := func(i int, ratio float64) (float32, float32) {
			a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
			return ccx + float32(math.Cos(a)*ratio*float64(rMax)), ccy + float32(math.Sin(a)*ratio*float64(rMax))
		}
		d.SetStrokeColor(gridColor).SetLineWidth(1)
		for ring := 1; ring <= 4; ring++ {
			ratio := float64(ring) / 4
			d.BeginPath()
			for i := range n {
				rx, ry := pointAt(i, ratio)
				if i == 0 {
					d.MoveTo(rx, ry)
				} else {
					d.LineTo(rx, ry)
				}
			}
			d.ClosePath().Stroke()
		}
		for i := range n {
			rx, ry := pointAt(i, 1)
			d.BeginPath().MoveTo(ccx, ccy).LineTo(rx, ry).Stroke()
			if i < len(spec.Labels) && spec.Labels[i] != "" {
				lx, ly := pointAt(i, 1.15)
				align := core.TextAlignCenter
				if lx < ccx-4 {
					align = core.TextAlignRight
				} else if lx > ccx+4 {
					align = core.TextAlignLeft
				}
				drawExportTextAt(d, spec.Labels[i], lx, ly-5, axisFont, axisTextColor, align, 0)
			}
		}
		for si, s := range spec.Data {
			c := colorAt(si)
			d.BeginPath()
			for i := range n {
				v := 0.0
				if i < len(s.Values) && !math.IsNaN(s.Values[i]) {
					v = max(0, s.Values[i])
				}
				rx, ry := pointAt(i, v/maxVal)
				if i == 0 {
					d.MoveTo(rx, ry)
				} else {
					d.LineTo(rx, ry)
				}
			}
			d.ClosePath()
			d.SetFillColor(c.Faded(0.18)).Fill()
			d.SetStrokeColor(c).SetLineWidth(2).Stroke()
			for i := range n {
				if i < len(s.Values) && !math.IsNaN(s.Values[i]) {
					rx, ry := pointAt(i, max(0, s.Values[i])/maxVal)
					d.BeginPath().Ellipse(rx, ry, 2.8, 2.8).SetFillColor(c).Fill()
				}
			}
		}

	case "treemap":
		_, _, vals, tLabels := extractTreemapData(spec)
		total := 0.0
		for _, v := range vals {
			if v > 0 {
				total += v
			}
		}
		if total <= 0 {
			return
		}
		order := make([]int, len(vals))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool { return vals[order[i]] > vals[order[j]] })
		rx, ry, rw, rh := cx0, cy0, cw, ch
		rem := total
		for k, idx := range order {
			v := vals[idx]
			if v <= 0 || rw <= 2 || rh <= 2 {
				continue
			}
			c := colorAt(k)
			frac := float32(v / rem)
			var bx, by, bw2, bh2 float32
			if k == len(order)-1 {
				bx, by, bw2, bh2 = rx, ry, rw, rh
			} else if rw >= rh {
				bw2 = rw * frac
				bx, by, bh2 = rx, ry, rh
				rx += bw2
				rw -= bw2
			} else {
				bh2 = rh * frac
				bx, by, bw2 = rx, ry, rw
				ry += bh2
				rh -= bh2
			}
			rem -= v
			d.BeginPath().RoundRect(bx+1, by+1, max(1, bw2-2), max(1, bh2-2), 4).SetFillColor(c).Fill()
			if bw2 >= 36 && bh2 >= 22 {
				tc := ensureContrast(core.RGB(0xffffff), c, 3.0)
				drawExportTextAt(d, tLabels[idx], bx+6, by+5, core.Font{Size: 10.5, Weight: core.FontWeightMedium}, tc, core.TextAlignLeft, bw2-12)
				if bh2 >= 36 {
					drawExportTextAt(d, specFormatCompactNumber(v), bx+6, by+18, core.Font{Size: 9.5}, tc.Faded(0.85), core.TextAlignLeft, bw2-12)
				}
			}
		}

	case "sankey":
		nodeNames, links := extractSankeyData(spec)
		if len(nodeNames) == 0 || len(links) == 0 {
			drawExportChartFallback(d, chartType, x, y, bw, bh, tl, tr, br, bl, p)
			return
		}
		// Simple two-column source -> target flow ribbon layout.
		isSrc := make([]bool, len(nodeNames))
		isDst := make([]bool, len(nodeNames))
		weight := make([]float64, len(nodeNames))
		for _, lk := range links {
			isSrc[lk.Source] = true
			isDst[lk.Target] = true
			weight[lk.Source] += lk.Value
			weight[lk.Target] += lk.Value
		}
		var leftNodes, rightNodes []int
		for i := range nodeNames {
			if isSrc[i] && !isDst[i] {
				leftNodes = append(leftNodes, i)
			} else {
				rightNodes = append(rightNodes, i)
			}
		}
		if len(leftNodes) == 0 || len(rightNodes) == 0 {
			mid := max(1, len(nodeNames)/2)
			leftNodes, rightNodes = nil, nil
			for i := range nodeNames {
				if i < mid {
					leftNodes = append(leftNodes, i)
				} else {
					rightNodes = append(rightNodes, i)
				}
			}
		}
		type nodeBox struct{ x, y, h, outOff, inOff float32 }
		boxes := make([]nodeBox, len(nodeNames))
		nodeW := float32(12)
		placeCol := func(col []int, nx float32) {
			sum := 0.0
			for _, id := range col {
				sum += max(1, weight[id])
			}
			gap := float32(8)
			availH := max(10, ch-gap*float32(max(0, len(col)-1)))
			cur := cy0
			for _, id := range col {
				h := availH * float32(max(1, weight[id])/sum)
				boxes[id] = nodeBox{x: nx, y: cur, h: h}
				cur += h + gap
			}
		}
		placeCol(leftNodes, cx0)
		placeCol(rightNodes, cx0+cw-nodeW)
		for _, lk := range links {
			sb := &boxes[lk.Source]
			tb := &boxes[lk.Target]
			sh := sb.h * float32(lk.Value/max(1e-9, weight[lk.Source]))
			th := tb.h * float32(lk.Value/max(1e-9, weight[lk.Target]))
			x0, y0 := sb.x+nodeW, sb.y+sb.outOff
			x1, y1 := tb.x, tb.y+tb.inOff
			sb.outOff += sh
			tb.inOff += th
			mx := (x0 + x1) / 2
			d.BeginPath()
			d.MoveTo(x0, y0)
			d.CubicTo(mx, y0, mx, y1, x1, y1)
			d.LineTo(x1, y1+th)
			d.CubicTo(mx, y1+th, mx, y0+sh, x0, y0+sh)
			d.ClosePath()
			d.SetFillColor(colorAt(lk.Source).Faded(0.30)).Fill()
		}
		for i, nb := range boxes {
			d.BeginPath().RoundRect(nb.x, nb.y, nodeW, max(4, nb.h), 2).SetFillColor(colorAt(i)).Fill()
			if nb.x <= cx0+2 {
				drawExportTextAt(d, nodeNames[i], nb.x+nodeW+6, nb.y+nb.h/2-5, axisFont, p.Text, core.TextAlignLeft, cw*0.4)
			} else {
				drawExportTextAt(d, nodeNames[i], nb.x-6, nb.y+nb.h/2-5, axisFont, p.Text, core.TextAlignRight, cw*0.4)
			}
		}

	default:
		drawExportChartFallback(d, chartType, x, y, bw, bh, tl, tr, br, bl, p)
	}
}

func drawExportXLabels(d *core.Drawing, labels []string, x, y, w float32, banded bool, font core.Font, c core.Color) {
	n := len(labels)
	if n == 0 || w <= 0 {
		return
	}
	step := max(1, int(math.Ceil(float64(n)/max(2, float64(w/48)))))
	for i := 0; i < n; i += step {
		var lx float32
		if banded {
			lx = x + (float32(i)+0.5)*w/float32(n)
		} else if n > 1 {
			lx = x + float32(i)*w/float32(n-1)
		} else {
			lx = x + w/2
		}
		align := core.TextAlignCenter
		if !banded && i == 0 {
			align = core.TextAlignLeft
		} else if !banded && i == n-1 {
			align = core.TextAlignRight
		}
		drawExportTextAt(d, labels[i], lx, y, font, c, align, w/float32(max(1, n/step))+12)
	}
}

func drawExportChartLegend(d *core.Drawing, names []string, palette []core.Color, x, y, maxW float32, vertical bool, font core.Font, textColor core.Color) {
	cx, cy := x, y
	for i, name := range names {
		if name == "" {
			continue
		}
		lbl := specHumanizeSeriesLabel(name)
		itemW := float32(measureExportTextWidth(lbl, font)) + 16
		if !vertical && cx > x && cx+itemW > x+maxW {
			break
		}
		c := palette[i%len(palette)]
		d.BeginPath().Ellipse(cx+3.5, cy+6, 3.5, 3.5).SetFillColor(c).Fill()
		drawExportTextAt(d, lbl, cx+11, cy+1, font, textColor, core.TextAlignLeft, max(12, maxW-(cx-x)-12))
		if vertical {
			cy += 16
		} else {
			cx += itemW + 8
		}
	}
}

func drawExportChartFallback(d *core.Drawing, chartType string, x, y, bw, bh, tl, tr, br, bl float32, p ui.Palette) {
	bg := opaqueColor(p.Inset)
	ink := ui.Mix(bg, opaqueColor(p.Text), 0.24)
	accent := opaqueColor(p.Accent)
	rad := max(max(tl, tr), max(br, bl))
	if rad <= 0 {
		rad = min(8, min(bw, bh)/2)
		tl, tr, br, bl = rad, rad, rad, rad
	}
	traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
	d.SetFillColor(bg).Fill()
	if chartType == "pie" || chartType == "donut" {
		r := min(bw, bh) * 0.28
		cx, cy := x+bw/2, y+bh/2
		d.BeginPath().Arc(cx, cy, r, 0, 2*math.Pi, false).SetStrokeColor(ink).SetLineWidth(8).Stroke()
		d.BeginPath().Arc(cx, cy, r, -math.Pi/2, math.Pi*0.4, false).SetStrokeColor(accent).SetLineWidth(8).Stroke()
		return
	}
	padX := min(bw*0.1, 18)
	padY := min(bh*0.18, 20)
	iw, ih := bw-2*padX, bh-2*padY
	if iw <= 10 || ih <= 10 {
		return
	}
	vals := []float32{0.35, 0.58, 0.42, 0.78, 0.62, 0.85}
	if chartType == "bar" || chartType == "stacked" || chartType == "grouped" || chartType == "hbar" {
		step := iw / float32(len(vals))
		barW := step * 0.6
		for i, v := range vals {
			barH := ih * v
			traceTopRoundedBar(d, x+padX+float32(i)*step, y+padY+ih-barH, barW, barH, 3)
			d.SetFillColor(ink).Fill()
		}
		return
	}
	pts := make([][2]float32, len(vals))
	for i, v := range vals {
		pts[i] = [2]float32{x + padX + iw*float32(i)/float32(len(vals)-1), y + padY + ih*(1-v)}
	}
	d.BeginPath()
	traceSmoothLine(d, pts, true)
	d.SetStrokeColor(accent).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
}

// --- Table ---

func drawExportTable(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, tl, tr, br, bl float32, hasOwnBG, hasOwnBorder bool, p ui.Palette, dark bool, env primitiveEnv) {
	parsedTable, err := specParseTable(el, env)
	spec := parsedTable.Spec
	rad := max(max(tl, tr), max(br, bl))
	if rad <= 0 {
		rad = min(10, min(bw, bh)/2)
		tl, tr, br, bl = rad, rad, rad, rad
	}
	surface := opaqueColor(p.Surface)
	text := opaqueColor(p.Text)
	headerBg := ui.Mix(surface, text, 0.04)
	oddBg := ui.Mix(surface, text, 0.025)
	border := ui.Mix(surface, text, 0.11)
	if dark {
		headerBg = ui.Mix(surface, text, 0.07)
		oddBg = ui.Mix(surface, text, 0.04)
		border = ui.Mix(surface, text, 0.14)
	}
	d.Save()
	traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
	if !hasOwnBG {
		d.SetFillColor(surface).Fill()
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
	}
	d.Clip()

	if err != nil || len(spec.Columns) == 0 {
		drawExportTextAt(d, "No table data", x+bw/2, y+bh/2-6, core.Font{Size: 12}, p.Muted, core.TextAlignCenter, bw-16)
		d.Restore()
		if !hasOwnBorder {
			traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
			d.SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
		}
		return
	}

	colWidths := specDistributeTableColumnWidths(parsedTable.ExplicitWidths, float64(bw))
	colX := make([]float32, len(colWidths))
	curX := x
	for i, cw := range colWidths {
		colX[i] = curX
		curX += float32(cw)
	}

	headerH := float32(34)
	if bh < 100 {
		headerH = min(30, bh*0.32)
	}
	rowH := float32(34)
	if len(spec.Rows) > 0 && bh > headerH {
		fit := (bh - headerH) / float32(len(spec.Rows))
		if fit >= 22 && fit < rowH {
			rowH = fit
		}
	}

	d.BeginPath().Rect(x, y, bw, headerH).SetFillColor(headerBg).Fill()
	d.BeginPath().MoveTo(x, y+headerH).LineTo(x+bw, y+headerH).SetStrokeColor(border).SetLineWidth(1).Stroke()

	hdrFont := core.Font{Size: 11.5, Weight: core.FontWeightSemibold}
	cellFont := core.Font{Size: 12.5}
	for i, col := range spec.Columns {
		cw := float32(colWidths[i])
		padX := min(10, cw*0.12)
		if i < len(spec.Columns)-1 {
			d.BeginPath().MoveTo(colX[i]+cw, y).LineTo(colX[i]+cw, y+headerH).SetStrokeColor(border).SetLineWidth(0.75).Stroke()
		}
		align, tx := core.TextAlignLeft, colX[i]+padX
		switch strings.ToLower(col.Align) {
		case "center":
			align, tx = core.TextAlignCenter, colX[i]+cw/2
		case "right", "end":
			align, tx = core.TextAlignRight, colX[i]+cw-padX
		}
		title := primitiveSay(env, col.Key, col.Label)
		padRight := padX
		if spec.Sortable && cw >= 36 {
			padRight += 12
		}
		switch align {
		case core.TextAlignRight, core.TextAlignEnd:
			if spec.Sortable && cw >= 36 {
				tx = colX[i] + cw - padRight
			}
		}
		drawExportTextAt(d, title, tx, y+(headerH-12)/2, hdrFont, p.Muted, align, max(8, cw-padX-padRight))
		if spec.Sortable && cw >= 36 {
			sx := colX[i] + cw - padX - 3
			sy := y + headerH/2
			d.SetFillColor(p.Muted.Faded(0.65))
			d.BeginPath().MoveTo(sx, sy-4).LineTo(sx+3, sy-1).LineTo(sx-3, sy-1).ClosePath().Fill()
			d.BeginPath().MoveTo(sx, sy+4).LineTo(sx+3, sy+1).LineTo(sx-3, sy+1).ClosePath().Fill()
		}
	}

	ry := y + headerH
	for ri, row := range spec.Rows {
		if ry >= y+bh {
			break
		}
		if spec.Striped && ri%2 == 1 {
			d.BeginPath().Rect(x, ry, bw, rowH).SetFillColor(oddBg).Fill()
		}
		for ci := range spec.Columns {
			if ci >= len(row) {
				continue
			}
			cw := float32(colWidths[ci])
			padX := min(10, cw*0.12)
			align, tx := core.TextAlignLeft, colX[ci]+padX
			switch strings.ToLower(spec.Columns[ci].Align) {
			case "center":
				align, tx = core.TextAlignCenter, colX[ci]+cw/2
			case "right", "end":
				align, tx = core.TextAlignRight, colX[ci]+cw-padX
			}
			drawExportTextAt(d, row[ci], tx, ry+(rowH-13)/2, cellFont, text, align, max(8, cw-2*padX))
		}
		if ri < len(spec.Rows)-1 || ry+rowH < y+bh-1 {
			d.BeginPath().MoveTo(x, ry+rowH).LineTo(x+bw, ry+rowH).SetStrokeColor(border).SetLineWidth(0.75).Stroke()
		}
		ry += rowH
	}
	d.Restore()
	if !hasOwnBorder {
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
		d.SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
	}
}

// --- Progress ---

func drawExportProgress(d *core.Drawing, el flowfile.Element, class string, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	pg := specParseProgress(el, class, env)
	label, pct := pg.Label, pg.Pct
	accent := opaqueColor(p.Accent)
	track := ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.12)
	if pg.Ring {
		size := float32(pg.RingSize)
		if bw > 0 && bh > 0 && min(bw, bh) < size {
			size = min(bw, bh)
		}
		if size <= 0 {
			size = 44
		}
		strokeW := max(2.5, size*0.10)
		r := max(2, (size-strokeW)/2)
		ccx, ccy := x+bw/2, y+bh/2
		d.BeginPath().Arc(ccx, ccy, r, 0, 2*math.Pi, false).SetStrokeColor(track).SetLineWidth(strokeW).Stroke()
		if pct > 0.002 {
			sweep := float32(pct * 2 * math.Pi)
			d.BeginPath().Arc(ccx, ccy, r, -math.Pi/2, -math.Pi/2+sweep, false).
				SetStrokeColor(accent).SetLineWidth(strokeW).SetLineCap(core.CapRound).Stroke()
		}
		if pg.ShowCenterLabel {
			fs := max(float32(9), size*0.24)
			drawExportTextAt(d, pg.CenterText, ccx, ccy-fs*0.56, core.Font{Size: core.Points(fs), Weight: core.FontWeightSemibold}, p.Text, core.TextAlignCenter, size*0.78)
		}
		return
	}

	barH := min(float32(6), max(float32(4), bh))
	barY := y + (bh-barH)/2
	if label != "" && bh >= 22 {
		font := core.Font{Size: 12}
		drawExportTextAt(d, label, x, y, font, p.Text, core.TextAlignLeft, bw-40)
		drawExportTextAt(d, fmt.Sprintf("%d%%", int(pct*100+0.5)), x+bw, y, font, p.Muted, core.TextAlignRight, 40)
		barY = y + bh - barH - 2
	}
	r := barH / 2
	d.BeginPath().RoundRect(x, barY, bw, barH, r).SetFillColor(track).Fill()
	if pct > 0.002 {
		fillW := max(barH, bw*float32(pct))
		if fillW > bw {
			fillW = bw
		}
		d.BeginPath().RoundRect(x, barY, fillW, barH, r).SetFillColor(accent).Fill()
	}
}

// --- Calendar ---

func drawExportCalendar(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, hasOwnBG, hasOwnBorder bool, p ui.Palette, dark bool, env primitiveEnv) {
	calSpec := specParseCalendar(el, env)
	lang, mode, dv, months := calSpec.Lang, calSpec.Mode, calSpec.Value, calSpec.Months

	d.Save()
	rad := min(float32(12), min(bw, bh)/2)
	if !hasOwnBG {
		d.BeginPath().RoundRect(x, y, bw, bh, rad).SetFillColor(p.Surface).Fill()
	}
	if !hasOwnBorder {
		d.BeginPath().RoundRect(x, y, bw, bh, rad).SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
	}

	pad := float32(10)
	ix, iy, iw, ih := x+pad, y+pad, max(40, bw-2*pad), max(40, bh-2*pad)

	anchor := time.Now().UTC()
	if !dv.Start.IsZero() {
		anchor = dv.Start
	}
	anchorYear, anchorMonth := anchor.Year(), int(anchor.Month())

	if mode == "month" {
		hdrH := float32(28)
		drawExportChevronH(d, ix+12, iy+hdrH/2, 11, false, p.Muted)
		drawExportTextAt(d, strconv.Itoa(anchorYear), ix+iw/2, iy+(hdrH-13)/2, core.Font{Size: 13.5, Weight: core.FontWeightSemibold}, p.Text, core.TextAlignCenter, iw-48)
		drawExportChevronH(d, ix+iw-12, iy+hdrH/2, 11, true, p.Muted)
		gap := float32(6)
		cellW := (iw - 2*gap) / 3
		cellH := max(22, (ih-hdrH-8-3*gap)/4)
		gy := iy + hdrH + 8
		for r := range 4 {
			for c := range 3 {
				m := r*3 + c + 1
				cx := ix + float32(c)*(cellW+gap)
				cy := gy + float32(r)*(cellH+gap)
				selected := !dv.Start.IsZero() && dv.Start.Year() == anchorYear && int(dv.Start.Month()) == m
				bg := p.Inset
				tc := p.Text
				if selected {
					bg = p.AccentFill
					tc = p.OnAccent
				}
				d.BeginPath().RoundRect(cx, cy, cellW, cellH, 8).SetFillColor(bg).Fill()
				drawExportTextAt(d, specCalendarMonthName(lang, m, true), cx+cellW/2, cy+(cellH-12)/2, core.Font{Size: 12, Weight: core.FontWeightMedium}, tc, core.TextAlignCenter, cellW-4)
			}
		}
		d.Restore()
		return
	}

	colGap := float32(16)
	if months == 1 {
		colGap = 0
	}
	monthW := (iw - colGap*float32(months-1)) / float32(months)
	today := time.Now().UTC()
	for mi := range months {
		grid := specBuildCalendarMonthGrid(anchorYear, anchorMonth+mi, calSpec.FirstDayOfWeek, dv, today)
		mx := ix + float32(mi)*(monthW+colGap)

		hdrH := float32(28)
		if mi == 0 {
			drawExportChevronH(d, mx+12, iy+hdrH/2, 11, false, p.Muted)
		}
		if mi == months-1 {
			drawExportChevronH(d, mx+monthW-12, iy+hdrH/2, 11, true, p.Muted)
		}
		title := specCalendarMonthTitle(lang, grid.Year, grid.Month, true)
		drawExportTextAt(d, title, mx+monthW/2, iy+(hdrH-13)/2, core.Font{Size: 13, Weight: core.FontWeightMedium}, p.Text, core.TextAlignCenter, monthW-44)

		wdY := iy + hdrH + 4
		wdH := float32(18)
		cellW := monthW / 7
		wdFont := core.Font{Size: 10}
		for c := range 7 {
			drawExportTextAt(d, specCalendarWeekdayLabel(lang, grid.Weekdays[c]), mx+(float32(c)+0.5)*cellW, wdY+2, wdFont, p.Muted, core.TextAlignCenter, cellW)
		}

		gridTop := wdY + wdH + 2
		cellH := max(18, (ih-(gridTop-iy))/6)
		dayFont := core.Font{Size: 12}
		rangeBG := p.Accent.Faded(0.16)
		if dark {
			rangeBG = p.Accent.Faded(0.24)
		}
		for r := range 6 {
			for c := range 7 {
				cell := grid.Rows[r][c]
				cx := mx + float32(c)*cellW
				cy := gridTop + float32(r)*cellH
				if cell.InRange {
					d.BeginPath().Rect(cx, cy+2, cellW, max(4, cellH-4)).SetFillColor(rangeBG).Fill()
				}
				if cell.IsSelected {
					pill := min(cellW-2, cellH-2)
					d.BeginPath().RoundRect(cx+(cellW-pill)/2, cy+(cellH-pill)/2, pill, pill, 6).SetFillColor(p.AccentFill).Fill()
				} else if cell.IsToday && !cell.Outside {
					pill := min(cellW-2, cellH-2)
					d.BeginPath().RoundRect(cx+(cellW-pill)/2, cy+(cellH-pill)/2, pill, pill, 6).SetStrokeColor(p.Accent).SetLineWidth(1).Stroke()
				}
				tc := p.Text
				if cell.IsSelected {
					tc = p.OnAccent
				} else if cell.Outside {
					tc = p.Faint
				}
				drawExportTextAt(d, strconv.Itoa(cell.Day), cx+cellW/2, cy+(cellH-12)/2, dayFont, tc, core.TextAlignCenter, cellW)
			}
		}
	}
	d.Restore()
}

// --- Avatar ---

func drawExportAvatar(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, hasOwnBG bool, p ui.Palette, env primitiveEnv) {
	size := min(bw, bh)
	if size <= 0 {
		return
	}
	cx, cy, r := x+bw/2, y+bh/2, size/2
	if !hasOwnBG {
		d.BeginPath().Ellipse(cx, cy, r, r).SetFillColor(p.Inset).Fill()
		d.BeginPath().Ellipse(cx, cy, r, r).SetStrokeColor(p.Border).SetLineWidth(0.75).Stroke()
	}
	init := specAvatarInitials(primitiveLabelText(el, env))
	if init != "" {
		fs := max(float32(8), 6+size*0.16)
		drawExportTextAt(d, init, cx, cy-fs*0.56, core.Font{Size: core.Points(fs), Weight: core.FontWeightMedium}, p.Text, core.TextAlignCenter, size*0.84)
	}
	drawExportAvatarStatusDot(d, el, x, y, bw, bh, p)
}

func drawExportAvatarStatusDot(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette) {
	variant := strings.ToLower(el.Attr("variant"))
	if variant != "online" && variant != "offline" {
		return
	}
	size := min(bw, bh)
	dot := min(float32(14), max(float32(8), 4+size/6))
	inset := max(float32(0), (size-48)/10)
	edge := float32(2)
	if size < 32 {
		edge = 1.5
	}
	tone := p.Up
	if variant == "offline" {
		tone = p.Faint
	}
	cx := x + bw - inset - dot/2
	cy := y + bh - inset - dot/2
	d.BeginPath().Ellipse(cx, cy, dot/2, dot/2).SetFillColor(tone).Fill().SetStrokeColor(p.Surface).SetLineWidth(edge).Stroke()
}

// --- Controls ---

func drawExportSwitch(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	label := primitiveLabelText(el, env)
	checked := el.Attr("checked") == "true"
	trackH := min(float32(22), max(float32(16), bh))
	trackW := min(float32(38), max(trackH*1.65, bw))
	if label != "" && bw > trackW+16 {
		drawExportTextAt(d, label, x, y+(bh-14)/2, core.Font{Size: 13.5}, p.Text, core.TextAlignLeft, bw-trackW-10)
	}
	tx := x + bw - trackW
	if label == "" {
		tx = x + (bw-trackW)/2
	}
	ty := y + (bh-trackH)/2
	bg := p.Track
	if checked {
		bg = p.AccentFill
	}
	d.BeginPath().RoundRect(tx, ty, trackW, trackH, trackH/2).SetFillColor(bg).Fill()
	pad := float32(2)
	knobR := (trackH - 2*pad) / 2
	kx := tx + pad + knobR
	if checked {
		kx = tx + trackW - pad - knobR
	}
	d.BeginPath().Ellipse(kx, ty+trackH/2, knobR, knobR).SetFillColor(p.Knob).Fill().SetStrokeColor(core.RGBA(0x000000, 0.12)).SetLineWidth(0.75).Stroke()
}

func drawExportSlider(d *core.Drawing, el flowfile.Element, class string, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	sl := specParseSlider(el, class, core.Style{}, bw, bh, env)
	label, val, frac, vertical, ticks := sl.Label, sl.Value, sl.Fraction, sl.Vertical, sl.Ticks
	tickCount := len(ticks)
	tickColor := p.Track
	if tickColor == 0 {
		tickColor = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.14)
	}
	trackT := float32(4)
	knobR := float32(8)

	if vertical {
		topY, botY := y, y+bh
		if label != "" && bh > 56 {
			drawExportTextAt(d, label, x+bw/2, y, core.Font{Size: 11}, p.Text, core.TextAlignCenter, 0)
			drawExportTextAt(d, specFormatCompactNumber(val), x+bw/2, y+bh-13, core.Font{Size: 11}, p.Muted, core.TextAlignCenter, 0)
			topY += 18
			botY -= 17
		}
		cx := x + bw/2
		railTop, railBot := topY+knobR, botY-knobR
		railH := max(4, railBot-railTop)
		thumbY := railBot - railH*frac
		d.BeginPath().RoundRect(cx-trackT/2, railTop, trackT, railH, trackT/2).SetFillColor(p.Line).Fill()
		d.BeginPath().RoundRect(cx-trackT/2, thumbY, trackT, max(0, railBot-thumbY), trackT/2).SetFillColor(p.AccentFill).Fill()
		if tickCount > 0 {
			d.SetFillColor(tickColor)
			for _, f := range ticks {
				d.BeginPath().Ellipse(cx+10, railBot-railH*f, 1, 1).Fill()
			}
		}
		d.BeginPath().Ellipse(cx, thumbY, knobR, knobR).SetFillColor(p.Knob).Fill().SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
		return
	}

	trackY := y + bh/2
	if label != "" && bh >= 28 {
		drawExportTextAt(d, label, x, y, core.Font{Size: 12.5}, p.Text, core.TextAlignLeft, bw-44)
		drawExportTextAt(d, specFormatCompactNumber(val), x+bw, y, core.Font{Size: 11.5}, p.Muted, core.TextAlignRight, 44)
		if tickCount > 0 {
			trackY = y + bh - knobR - 6
		} else {
			trackY = y + bh - knobR - 2
		}
	} else if tickCount > 0 && bh >= 24 {
		trackY = y + bh/2 - 2
	}
	leftX, rightX := x+knobR, x+bw-knobR
	railW := max(4, rightX-leftX)
	thumbX := leftX + railW*frac
	d.BeginPath().RoundRect(leftX, trackY-trackT/2, railW, trackT, trackT/2).SetFillColor(p.Line).Fill()
	d.BeginPath().RoundRect(leftX, trackY-trackT/2, max(0, thumbX-leftX), trackT, trackT/2).SetFillColor(p.AccentFill).Fill()
	if tickCount > 0 {
		d.SetFillColor(tickColor)
		for _, f := range ticks {
			d.BeginPath().Ellipse(leftX+railW*f, trackY+10, 1, 1).Fill()
		}
	}
	d.BeginPath().Ellipse(thumbX, trackY, knobR, knobR).SetFillColor(p.Knob).Fill().SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
}

func drawExportInput(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	label := primitiveLabelText(el, env)
	placeholder := el.Attr("placeholder")
	val := el.Attr("value")
	multiline := el.Attr("multiline") == "true"

	fx, fy, fw, fh := x, y, bw, bh
	if label != "" && bh >= 48 {
		drawExportTextAt(d, label, x, y, core.Font{Size: 12, Weight: core.FontWeightMedium}, p.Muted, core.TextAlignLeft, bw)
		fy += 19
		fh -= 19
	}
	d.BeginPath().RoundRect(fx, fy, fw, max(20, fh), 8).SetFillColor(p.Field).Fill().SetStrokeColor(p.FieldBorder).SetLineWidth(1).Stroke()
	txt := val
	tc := p.Text
	if txt == "" {
		txt = placeholder
		tc = p.Muted
	}
	if txt == "" {
		return
	}
	font := core.Font{Size: 13}
	if multiline {
		lines := wrapExportText(txt, float64(max(12, fw-20)), font, false)
		lh := float32(17.5)
		d.Save()
		d.BeginPath().RoundRect(fx+1, fy+1, max(1, fw-2), max(1, fh-2), 7).Clip()
		for i, line := range lines {
			drawExportTextAt(d, line, fx+10, fy+9+float32(i)*lh, font, tc, core.TextAlignLeft, 0)
		}
		d.Restore()
		return
	}
	drawExportTextAt(d, txt, fx+10, fy+(fh-13)/2, font, tc, core.TextAlignLeft, max(8, fw-20))
}

func drawExportSelect(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	label := primitiveLabelText(el, env)
	opts := flowfile.ParseOptions(el.Attr("options"))
	val := el.Attr("value")
	placeholder := el.Attr("placeholder")
	fx, fy, fw, fh := x, y, bw, bh
	if label != "" && bh >= 48 {
		drawExportTextAt(d, label, x, y, core.Font{Size: 12, Weight: core.FontWeightMedium}, p.Muted, core.TextAlignLeft, bw)
		fy += 19
		fh -= 19
	}
	fh = max(20, fh)
	d.BeginPath().RoundRect(fx, fy, fw, fh, 8).SetFillColor(p.Field).Fill().SetStrokeColor(p.FieldBorder).SetLineWidth(1).Stroke()
	txt := val
	tc := p.Text
	if txt == "" {
		if placeholder != "" {
			txt = placeholder
			tc = p.Muted
		} else if len(opts) > 0 {
			txt = opts[0]
		}
	}
	if txt != "" {
		drawExportTextAt(d, txt, fx+10, fy+(fh-13)/2, core.Font{Size: 13}, tc, core.TextAlignLeft, max(8, fw-34))
	}
	drawExportChevronDown(d, fx+fw-14, fy+fh/2, 12, p.Muted)
}

func drawExportCheckbox(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	label := primitiveLabelText(el, env)
	checked := el.Attr("checked") == "true"
	box := min(float32(16), max(float32(12), min(bw, bh)))
	by := y + (bh-box)/2
	if checked {
		d.BeginPath().RoundRect(x, by, box, box, 4).SetFillColor(p.AccentFill).Fill()
		drawExportCheckmark(d, x+box/2, by+box/2, box*0.85, p.OnAccent)
	} else {
		d.BeginPath().RoundRect(x, by, box, box, 4).SetFillColor(p.Field).Fill().SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
	}
	if label != "" && bw > box+6 {
		drawExportTextAt(d, label, x+box+8, y+(bh-13.5)/2, core.Font{Size: 13}, p.Text, core.TextAlignLeft, bw-box-8)
	}
}

func drawExportRadio(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	opts := flowfile.ParseOptions(el.Attr("options"))
	if len(opts) == 0 {
		if lbl := primitiveLabelText(el, env); lbl != "" {
			opts = []string{lbl}
		} else {
			return
		}
	}
	selected := el.Attr("value")
	if selected == "" {
		selected = opts[0]
	}
	horizontal := el.Attr("variant") == "row" || el.Attr("variant") == "horizontal"
	r := float32(8)
	font := core.Font{Size: 13}
	cx, cy := x, y
	rowStep := max(float32(22), bh/float32(len(opts)))
	for _, opt := range opts {
		on := opt == selected
		var rx, ry float32
		if horizontal {
			rx, ry = cx+r, y+bh/2
		} else {
			rx, ry = x+r, cy+rowStep/2
		}
		ringColor := p.Border
		if on {
			ringColor = p.AccentFill
		}
		d.BeginPath().Ellipse(rx, ry, r, r).SetFillColor(p.Field).Fill().SetStrokeColor(ringColor).SetLineWidth(1.25).Stroke()
		if on {
			d.BeginPath().Ellipse(rx, ry, r*0.42, r*0.42).SetFillColor(p.AccentFill).Fill()
		}
		maxTW := bw - 2*r - 8
		if horizontal {
			maxTW = bw/float32(len(opts)) - 2*r - 12
		}
		drawExportTextAt(d, opt, rx+r+7, ry-6.8, font, p.Text, core.TextAlignLeft, max(8, maxTW))
		if horizontal {
			cx += float32(measureExportTextWidth(opt, font)) + 2*r + 22
		} else {
			cy += rowStep
		}
	}
}

func drawExportSegmented(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, p ui.Palette, env primitiveEnv) {
	seg := specParseSegmented(el, env)
	if len(seg.Options) == 0 {
		return
	}
	geom := specSegmentedGeometry(bw, bh, len(seg.Options))
	d.BeginPath().RoundRect(x, y, bw, geom.TrackH, geom.TrackH/2).SetFillColor(p.Inset).Fill().SetStrokeColor(p.Border).SetLineWidth(0.75).Stroke()
	font := core.Font{Size: 12.5, Weight: core.FontWeightMedium}
	for i, opt := range seg.Options {
		sx := geom.ItemX(x, i)
		active := opt == seg.Selected
		tc := p.Muted
		if active {
			d.BeginPath().RoundRect(sx, y+geom.Pad, geom.SegW, geom.IndH, geom.IndH/2).SetFillColor(p.AccentFill).Fill()
			tc = p.OnAccent
		}
		drawExportTextAt(d, opt, sx+geom.SegW/2, y+(geom.TrackH-12.5)/2, font, tc, core.TextAlignCenter, max(6, geom.SegW-6))
	}
}

// --- Overlay ---

func drawExportOverlay(d *core.Drawing, el flowfile.Element, x, y, bw, bh float32, hasOwnBG, hasOwnBorder bool, screenW, screenH float64, p ui.Palette, dark bool) {
	ov := specParseOverlay(el, dark)
	if !ov.Open {
		return
	}
	if ov.Scrim != core.Transparent && screenW > 0 && screenH > 0 {
		d.BeginPath().Rect(0, 0, float32(screenW), float32(screenH)).SetFillColor(ov.Scrim).Fill()
	}
	if ov.ToastChildHasSurface {
		return
	}
	tl, tr, br, bl := ov.Radii[0], ov.Radii[1], ov.Radii[2], ov.Radii[3]
	if !hasOwnBG {
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
		d.SetFillColor(p.Surface).Fill()
	}
	if !hasOwnBorder {
		traceRoundedRectPath(d, x, y, bw, bh, tl, tr, br, bl)
		d.SetStrokeColor(p.Border).SetLineWidth(1).Stroke()
	}
	if ov.NeedsGrabber {
		gw := min(float32(36), bw*0.4)
		d.BeginPath().RoundRect(x+(bw-gw)/2, y+8, gw, 4, 2).SetFillColor(p.Border).Fill()
	}
}
