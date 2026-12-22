package scenraview

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// Shared pure primitive specs and math for both live NSGo rendering
// (primitives.go) and vector SVG/PDF export (export_primitives.go).
// Keeping every default, clamp, localization table, and geometry rule in one
// place prevents drift between live canvas output and exported assets.

const (
	specMinChartSeriesContrast = 1.8
	specTableMinFlexColWidth   = 64.0
	specTableDefaultColWidth   = 120.0
	specTableLiveHeaderHeight  = 36.0
	specTableExportHeaderH     = 34.0
	specTableRowHeight         = 34.0
	specTableMinRowHeight      = 22.0
	specSliderMaxTicks         = 60
	specSegmentedPad           = float32(2)
	specSegmentedGap           = float32(2)
)

// --- Shared parsing helpers ---

func specParseOptionalFloat(raw string, fallback float64) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return fallback
	}
	return n
}

func specParseLengthPoints(raw string) (core.Points, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "px")
	s = strings.TrimSuffix(s, "pt")
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return core.Points(n), true
}

func specParseTailwindLength(val string) (core.Points, bool) {
	if val == "" || val == "full" || val == "auto" || val == "screen" || val == "fit" || val == "min" || val == "max" || strings.Contains(val, "/") {
		return 0, false
	}
	if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
		inner := strings.TrimSpace(val[1 : len(val)-1])
		if rem, ok := strings.CutSuffix(inner, "rem"); ok {
			if n, err := strconv.ParseFloat(rem, 64); err == nil && n > 0 && !math.IsNaN(n) && !math.IsInf(n, 0) {
				return core.Points(n * 16), true
			}
			return 0, false
		}
		return specParseLengthPoints(inner)
	}
	if n, err := strconv.ParseFloat(val, 64); err == nil && n > 0 && !math.IsNaN(n) && !math.IsInf(n, 0) {
		return core.Points(n * 4), true
	}
	return 0, false
}

func specParseClassDimensions(class string) (w, h core.Points, hasW, hasH bool) {
	for _, tok := range strings.Fields(class) {
		if strings.Contains(tok, ":") {
			continue
		}
		tok = strings.TrimPrefix(tok, "!")
		switch {
		case strings.HasPrefix(tok, "size-"):
			hasW, hasH = true, true
			if pt, ok := specParseTailwindLength(tok[5:]); ok {
				w, h = pt, pt
			} else {
				w, h = 0, 0
			}
		case strings.HasPrefix(tok, "w-"):
			hasW = true
			if pt, ok := specParseTailwindLength(tok[2:]); ok {
				w = pt
			} else {
				w = 0
			}
		case strings.HasPrefix(tok, "h-"):
			hasH = true
			if pt, ok := specParseTailwindLength(tok[2:]); ok {
				h = pt
			} else {
				h = 0
			}
		}
	}
	return w, h, hasW, hasH
}

func specHasClassPrefix(class string, prefixes ...string) bool {
	for _, tok := range strings.Fields(class) {
		if idx := strings.LastIndexByte(tok, ':'); idx >= 0 {
			tok = tok[idx+1:]
		}
		tok = strings.TrimPrefix(tok, "!")
		for _, pre := range prefixes {
			if strings.HasPrefix(tok, pre) {
				return true
			}
		}
	}
	return false
}

func specHasClassToken(class, target string) bool {
	for _, tok := range strings.Fields(class) {
		if idx := strings.LastIndexByte(tok, ':'); idx >= 0 {
			tok = tok[idx+1:]
		}
		if tok == target {
			return true
		}
	}
	return false
}

func specFormatCompactNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	av := math.Abs(v)
	switch {
	case av >= 1_000_000:
		return strconv.FormatFloat(v/1_000_000, 'f', 1, 64) + "M"
	case av >= 10_000:
		return strconv.FormatFloat(v/1_000, 'f', 1, 64) + "k"
	case av == math.Trunc(av):
		return strconv.FormatFloat(v, 'f', 0, 64)
	default:
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
}

func specPackRGBWithAlpha(r, g, b float64, alpha core.Color) core.Color {
	byteOf := func(v float64) core.Color {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 255
		}
		return core.Color(math.Round(v * 255))
	}
	return (byteOf(r) << 24) | (byteOf(g) << 16) | (byteOf(b) << 8) | (alpha & 0xff)
}

// --- Chart spec ---

type specPieSlice struct {
	Index      int
	Value      float64
	StartAngle float32
	EndAngle   float32
	Sweep      float32
}

// specLoadChartData parses inline data= or falls back to asset src= bytes.
func specLoadChartData(el flowfile.Element, env primitiveEnv) (flowfile.ChartSpec, error) {
	spec, err := flowfile.ParseChartData(el)
	if err != nil {
		return spec, err
	}
	if len(spec.Rows) == 0 && spec.Src != "" {
		if raw, ok := primitiveReadAsset(env, spec.Src); ok && len(raw) > 0 {
			cloned := el
			attrs := make(map[string]string, len(el.Attrs)+1)
			for k, v := range el.Attrs {
				attrs[k] = v
			}
			attrs["data"] = string(raw)
			cloned.Attrs = attrs
			if parsed, perr := flowfile.ParseChartData(cloned); perr == nil {
				return parsed, nil
			}
		}
	}
	return spec, nil
}

func specChartType(spec flowfile.ChartSpec, el flowfile.Element) string {
	if spec.Type != "" {
		return spec.Type
	}
	if t := el.Attr("type"); t != "" {
		return t
	}
	return "line"
}

func specChartChromeDefaults(spec flowfile.ChartSpec, chartType string) (showGrid, showAxes, smooth bool) {
	if spec.Grid != nil {
		showGrid = *spec.Grid
	} else {
		switch chartType {
		case "line", "area", "bar", "stacked", "grouped", "hbar", "scatter":
			showGrid = true
		}
	}
	if spec.Axes != nil {
		showAxes = *spec.Axes
	} else {
		switch chartType {
		case "line", "area", "bar", "stacked", "grouped", "hbar", "scatter", "heatmap":
			showAxes = true
		}
	}
	smooth = true
	if spec.Smooth != nil {
		smooth = *spec.Smooth
	}
	return showGrid, showAxes, smooth
}

func specChartAreaAlpha(chartType string, dark bool) float32 {
	if chartType == "sparkline" {
		if dark {
			return 0.24
		}
		return 0.18
	}
	if dark {
		return 0.22
	}
	return 0.16
}

// specLinearTicks mirrors nsgo's base/plot linearTicks (d3-compatible ticks at
// 1, 2, or 5 times a power of 10 within [lo, hi]).
func specLinearTicks(lo, hi, count float64) []float64 {
	if math.IsNaN(count) || count <= 0 || math.IsNaN(lo) || math.IsInf(lo, 0) || math.IsNaN(hi) || math.IsInf(hi, 0) {
		return nil
	}
	if lo == hi {
		return []float64{lo}
	}
	const (
		e10 = 7.0710678118654755
		e5  = 3.1622776601683795
		e2  = math.Sqrt2
	)
	jsRound := func(x float64) float64 { return math.Floor(x + 0.5) }
	var tickSpec func(start, stop, cnt float64) (i1, i2, inc float64)
	tickSpec = func(start, stop, cnt float64) (i1, i2, inc float64) {
		step := (stop - start) / max(cnt, 0)
		power := math.Floor(math.Log10(step))
		errRatio := step / math.Pow(10, power)
		factor := 1.0
		switch {
		case errRatio >= e10:
			factor = 10
		case errRatio >= e5:
			factor = 5
		case errRatio >= e2:
			factor = 2
		}
		if power < 0 {
			n := math.Pow(10, -power) / factor
			i1, i2 = jsRound(start*n), jsRound(stop*n)
			if i1/n < start {
				i1++
			}
			if i2/n > stop {
				i2--
			}
			inc = -n
		} else {
			n := math.Pow(10, power) * factor
			i1, i2 = jsRound(start/n), jsRound(stop/n)
			if i1*n < start {
				i1++
			}
			if i2*n > stop {
				i2--
			}
			inc = n
		}
		if i2 < i1 && cnt >= 0.5 && cnt < 2 {
			return tickSpec(start, stop, cnt*2)
		}
		return i1, i2, inc
	}
	i1, i2, inc := tickSpec(lo, hi, count)
	if math.IsNaN(i1) || math.IsNaN(i2) || i2 < i1 {
		return nil
	}
	out := make([]float64, int(i2-i1)+1)
	for i := range out {
		k := i1 + float64(i)
		if inc < 0 {
			out[i] = k / -inc
		} else {
			out[i] = k * inc
		}
	}
	return out
}

// specNiceChartBounds returns the axis extent and 4-step d3-compatible ticks
// matching nsgo base/plot.
func specNiceChartBounds(minV, maxV float64, includeZero bool) (lo, hi float64, ticks []float64) {
	if includeZero {
		if minV > 0 {
			minV = 0
		}
		if maxV < 0 {
			maxV = 0
		}
	}
	if maxV <= minV {
		if minV == 0 {
			maxV = 100
		} else {
			maxV = minV + math.Abs(minV)*0.2 + 1
		}
	}
	lo, hi = minV, maxV
	ticks = specLinearTicks(lo, hi, 4)
	if len(ticks) < 2 {
		ticks = []float64{lo, hi}
	}
	return lo, hi, ticks
}

// specChartExtent computes the data min/max for Cartesian series charts.
func specChartExtent(spec flowfile.ChartSpec, chartType string) (minV, maxV float64, ok bool) {
	if chartType == "bar" || chartType == "grouped" || chartType == "hbar" {
		minV, maxV = 0, 0
		for _, s := range spec.Data {
			for _, v := range s.Values {
				if !math.IsNaN(v) {
					minV = min(minV, v)
					maxV = max(maxV, v)
					ok = true
				}
			}
		}
		return minV, maxV, ok
	}
	if chartType == "stacked" {
		nCats := len(spec.Labels)
		if nCats == 0 && len(spec.Data) > 0 {
			nCats = len(spec.Data[0].Values)
		}
		minV, maxV = 0, 0
		for ci := range nCats {
			posSum, negSum := 0.0, 0.0
			for _, s := range spec.Data {
				if ci < len(s.Values) && !math.IsNaN(s.Values[ci]) {
					if s.Values[ci] >= 0 {
						posSum += s.Values[ci]
					} else {
						negSum += s.Values[ci]
					}
					ok = true
				}
			}
			maxV = max(maxV, posSum)
			minV = min(minV, negSum)
		}
		return minV, maxV, ok
	}
	minV, maxV = math.Inf(1), math.Inf(-1)
	for _, s := range spec.Data {
		for _, v := range s.Values {
			if !math.IsNaN(v) {
				minV = min(minV, v)
				maxV = max(maxV, v)
				ok = true
			}
		}
	}
	if !ok {
		return 0, 0, false
	}
	return minV, maxV, true
}

func specChartDefaultPalette(dark bool) []core.Color {
	if dark {
		return []core.Color{
			core.RGB(0x60a5fa), // blue
			core.RGB(0x34d399), // emerald
			core.RGB(0xfbbf24), // amber
			core.RGB(0xfb7185), // rose
			core.RGB(0xa78bfa), // violet
			core.RGB(0x38bdf8), // sky
		}
	}
	return []core.Color{
		core.RGB(0x2563eb), // blue
		core.RGB(0x059669), // emerald
		core.RGB(0xd97706), // amber
		core.RGB(0xe11d48), // rose
		core.RGB(0x7c3aed), // violet
		core.RGB(0x0284c7), // sky
	}
}

// specLiftChartSeriesColor raises dark-mode series colors whose contrast
// against surface falls below 1.8:1 while preserving hue and alpha. Neutral
// colors (saturation < 0.12, e.g. #1c1c1c) lift to #e5e7eb.
func specLiftChartSeriesColor(c, bg core.Color, dark bool) core.Color {
	if !dark || c&0xff == 0 {
		return c
	}
	bgOpaque := opaqueColor(bg)
	cOpaque := opaqueColor(c)
	if colorContrastRatio(cOpaque, bgOpaque) >= specMinChartSeriesContrast {
		return c
	}
	alpha := c & 0xff
	cr, cg, cb, _ := cOpaque.Components()
	h, s, l := rgbToHSL(cr, cg, cb)
	if s < 0.12 {
		return (core.RGB(0xe5e7eb) & 0xffffff00) | alpha
	}
	targetL := max(l, 1-l)
	for step := 0; step <= 12; step++ {
		candL := min(0.92, targetL+float64(step)*0.04)
		r, g, b := hslToRGB(h, s, candL)
		cand := specPackRGBWithAlpha(r, g, b, 0xff)
		if colorContrastRatio(cand, bgOpaque) >= 3.0 {
			return (cand & 0xffffff00) | alpha
		}
	}
	return (core.RGB(0xe5e7eb) & 0xffffff00) | alpha
}

func specChartSeriesColors(spec flowfile.ChartSpec, dark bool, surface core.Color, parseColor func(raw string) (core.Color, bool)) []core.Color {
	if len(spec.Colors) > 0 && parseColor != nil {
		out := make([]core.Color, 0, len(spec.Colors))
		for _, raw := range spec.Colors {
			if c, ok := parseColor(raw); ok {
				out = append(out, specLiftChartSeriesColor(c, surface, dark))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return specChartDefaultPalette(dark)
}

// specHumanizeSeriesLabel converts bare lowerCamelCase identifiers such as
// thisYear or avgOrderValue to Title Case words while leaving brand acronyms
// (iOS, macOS, eCommerce) and delimited names untouched.
func specHumanizeSeriesLabel(s string) string {
	if len(s) < 3 || strings.ContainsAny(s, " -/:_.") {
		return s
	}
	i := 0
	for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
		i++
	}
	if i < 2 || i >= len(s) {
		return s
	}
	words := []string{strings.ToUpper(s[:1]) + s[1:i]}
	for i < len(s) {
		if s[i] < 'A' || s[i] > 'Z' {
			return s
		}
		start := i
		i++
		lowStart := i
		for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
			i++
		}
		if i == lowStart {
			return s
		}
		words = append(words, s[start:i])
	}
	return strings.Join(words, " ")
}

func specResolveLegendPosition(raw, chartType string, count int) string {
	if chartType == "sparkline" {
		return ""
	}
	switch raw {
	case "false", "none":
		return ""
	case "top", "bottom", "left", "right":
		return raw
	case "true":
		return "bottom"
	}
	if count > 1 || chartType == "pie" || chartType == "donut" {
		return "bottom"
	}
	return ""
}

// specCategoryNames returns display names for pie/donut slices, falling back
// to 1-based string indices when a label is missing or blank.
func specCategoryNames(vals []float64, labels []string) []string {
	cats := make([]string, len(vals))
	for i := range vals {
		if i < len(labels) && strings.TrimSpace(labels[i]) != "" {
			cats[i] = labels[i]
		} else {
			cats[i] = strconv.Itoa(i + 1)
		}
	}
	return cats
}

// specDonutInnerPct returns the clamped donut inner-radius percentage in
// [0..92], or 0 for a solid pie.
func specDonutInnerPct(spec flowfile.ChartSpec, chartType string) float32 {
	if chartType != "donut" {
		return 0
	}
	pct := float64(58)
	if spec.Inner != nil {
		pct = *spec.Inner * 100
	}
	return float32(clampF(pct, 0, 92))
}

// specDonutInnerRatio returns the clamped donut inner-radius fraction in
// [0..0.92], or 0 for a solid pie.
func specDonutInnerRatio(spec flowfile.ChartSpec, chartType string) float32 {
	return specDonutInnerPct(spec, chartType) / 100
}

// specPieAngles computes clockwise slice angles starting at 12 o'clock
// (-pi/2), skipping non-positive and NaN values.
func specPieAngles(vals []float64) []specPieSlice {
	total := 0.0
	for _, v := range vals {
		if !math.IsNaN(v) && v > 0 {
			total += v
		}
	}
	if total <= 0 {
		return nil
	}
	out := make([]specPieSlice, 0, len(vals))
	ang := float32(-math.Pi / 2)
	for i, v := range vals {
		if math.IsNaN(v) || v <= 0 {
			continue
		}
		sweep := float32(v/total) * 2 * math.Pi
		out = append(out, specPieSlice{
			Index:      i,
			Value:      v,
			StartAngle: ang,
			EndAngle:   ang + sweep,
			Sweep:      sweep,
		})
		ang += sweep
	}
	return out
}

// --- Table spec ---

type specTable struct {
	Spec           flowfile.TableSpec
	ExplicitWidths []core.Points
	Striped        bool
	Sortable       bool
	Selectable     string
	PinLeft        int
	PinRight       int
}

func specLoadTableData(el flowfile.Element, env primitiveEnv) (flowfile.TableSpec, error) {
	spec, err := flowfile.ParseTableData(el)
	if err != nil {
		return spec, err
	}
	if len(spec.Columns) == 0 && len(spec.Rows) == 0 && spec.Src != "" {
		if raw, ok := primitiveReadAsset(env, spec.Src); ok && len(raw) > 0 {
			text := strings.TrimSpace(string(raw))
			cloned := el
			attrs := make(map[string]string, len(el.Attrs)+2)
			for k, v := range el.Attrs {
				attrs[k] = v
			}
			attrs["rows"] = text
			if strings.HasPrefix(text, "[") {
				var maps []map[string]any
				if json.Unmarshal([]byte(text), &maps) == nil && len(maps) > 0 {
					keys := make([]string, 0, len(maps[0]))
					for k := range maps[0] {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					if colJSON, jerr := json.Marshal(keys); jerr == nil {
						attrs["columns"] = string(colJSON)
					}
				}
			}
			cloned.Attrs = attrs
			if parsed, perr := flowfile.ParseTableData(cloned); perr == nil {
				return parsed, nil
			}
		}
	}
	return spec, nil
}

func specParseTable(el flowfile.Element, env primitiveEnv) (specTable, error) {
	raw, err := specLoadTableData(el, env)
	if err != nil {
		return specTable{Spec: raw}, err
	}
	widths := make([]core.Points, len(raw.Columns))
	for i, c := range raw.Columns {
		w, _ := specParseLengthPoints(c.Width)
		widths[i] = w
	}
	return specTable{
		Spec:           raw,
		ExplicitWidths: widths,
		Striped:        raw.Striped,
		Sortable:       raw.Sortable,
		Selectable:     raw.Selectable,
		PinLeft:        raw.PinLeft,
		PinRight:       raw.PinRight,
	}, nil
}

func specTableColumnAlign(raw string) core.TextAlign {
	switch strings.ToLower(raw) {
	case "center":
		return core.TextAlignCenter
	case "right", "end":
		return core.TextAlignRight
	default:
		return core.TextAlignLeft
	}
}

// specDistributeTableColumnWidths fills 100% of avail (minus 0.5pt rounding
// slack) while preserving explicit column widths and a 64pt readability floor
// for flex columns.
func specDistributeTableColumnWidths(explicit []core.Points, avail float64) []core.Points {
	n := len(explicit)
	out := make([]core.Points, n)
	if n == 0 {
		return out
	}
	if avail <= 0 {
		for i, w := range explicit {
			if w > 0 {
				out[i] = w
			} else {
				out[i] = specTableDefaultColWidth
			}
		}
		return out
	}
	usable := math.Max(0, avail-0.5)
	var fixedSum float64
	flexIndices := make([]int, 0, n)
	for i, w := range explicit {
		if w > 0 {
			out[i] = w
			fixedSum += float64(w)
		} else {
			flexIndices = append(flexIndices, i)
		}
	}
	if len(flexIndices) > 0 {
		rem := usable - fixedSum
		if rem >= specTableMinFlexColWidth*float64(len(flexIndices)) {
			share := math.Floor(rem / float64(len(flexIndices)))
			used := 0.0
			for idx, ci := range flexIndices {
				if idx == len(flexIndices)-1 {
					out[ci] = core.Points(math.Max(specTableMinFlexColWidth, math.Floor(rem-used)))
				} else {
					out[ci] = core.Points(share)
					used += share
				}
			}
		} else {
			for _, ci := range flexIndices {
				out[ci] = specTableDefaultColWidth
			}
		}
		return out
	}
	if fixedSum > 0 && fixedSum < usable {
		used := 0.0
		for i, w := range explicit {
			if i == n-1 {
				out[i] = core.Points(math.Max(float64(w), math.Floor(usable-used)))
			} else {
				scaled := math.Floor(float64(w) / fixedSum * usable)
				out[i] = core.Points(scaled)
				used += scaled
			}
		}
	}
	return out
}

func specTableRowHeights(bh float32, rowCount int) (headerH, rowH float32) {
	headerH = specTableExportHeaderH
	if bh < 100 {
		headerH = min(30, bh*0.32)
	}
	rowH = specTableRowHeight
	if rowCount > 0 && bh > headerH {
		fit := (bh - headerH) / float32(rowCount)
		if fit >= specTableMinRowHeight && fit < rowH {
			rowH = fit
		}
	}
	return headerH, rowH
}

// --- Calendar spec ---

// specCalendarSpec is the single normalized configuration shared by live
// base.Calendar rendering and vector export. FirstDayOfWeek uses ISO 8601
// numbering expected by base.CalendarConfig (1=Monday, 7=Sunday, 0=regional
// default); GridFirstDay is normalized mod 7 (0=Sunday, 1=Monday) so both
// weekStart="sun" and weekStart="mon" produce identical grids.
type specCalendarSpec struct {
	Lang           string
	Mode           string
	Value          base.DateValue
	Months         int
	WeekStart      string
	FirstDayOfWeek int
	GridFirstDay   int
}

type specCalendarCell struct {
	Date       time.Time
	Day        int
	Outside    bool
	IsStart    bool
	IsEnd      bool
	IsSelected bool
	InRange    bool
	IsToday    bool
}

type specCalendarMonth struct {
	Year     int
	Month    int
	Weekdays [7]int
	Rows     [6][7]specCalendarCell
}

func specParseDateValue(raw, mode string) base.DateValue {
	dv := base.DateValue{Range: mode == "range"}
	s := strings.TrimSpace(raw)
	if s == "" {
		return dv
	}
	parseOne := func(tok string) time.Time {
		tok = strings.TrimSpace(tok)
		if len(tok) == 7 {
			if t, err := time.Parse("2006-01", tok); err == nil {
				return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
			}
		}
		if t, err := time.Parse("2006-01-02", tok); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		}
		return time.Time{}
	}
	for _, sep := range []string{"..", ",", "/"} {
		if a, b, ok := strings.Cut(s, sep); ok {
			dv.Start = parseOne(a)
			dv.End = parseOne(b)
			dv.Range = true
			return dv
		}
	}
	dv.Start = parseOne(s)
	return dv
}

func specFormatDateValue(dv base.DateValue) string {
	if dv.Start.IsZero() {
		return ""
	}
	if dv.Range && !dv.End.IsZero() {
		return dv.Start.Format("2006-01-02") + ".." + dv.End.Format("2006-01-02")
	}
	return dv.Start.Format("2006-01-02")
}

func specResolveCalendarLang(el flowfile.Element, env primitiveEnv) string {
	if lang := strings.TrimSpace(env.Lang); lang != "" {
		return lang
	}
	if lang := strings.TrimSpace(el.Attr("lang")); lang != "" {
		return lang
	}
	if env.Say != nil {
		const unset = "__scenra_lang_unset__"
		if got := strings.TrimSpace(env.Say("calendar.lang", unset)); got != "" && got != unset && got != "calendar.lang" {
			return got
		}
	}
	if containsCJK(el.Attr("label") + el.Text) {
		return "zh-Hans"
	}
	return "en"
}

func specCalendarIsZH(lang string) bool { return strings.HasPrefix(strings.ToLower(lang), "zh") }
func specCalendarIsJA(lang string) bool { return strings.HasPrefix(strings.ToLower(lang), "ja") }

func specCalendarMonthName(lang string, month int, short bool) string {
	if month < 1 || month > 12 {
		return ""
	}
	if specCalendarIsZH(lang) || specCalendarIsJA(lang) {
		return strconv.Itoa(month) + "月"
	}
	full := time.Month(month).String()
	if short && len(full) >= 3 {
		return full[:3]
	}
	return full
}

func specCalendarMonthTitle(lang string, year, month int, withYear bool) string {
	if specCalendarIsZH(lang) || specCalendarIsJA(lang) {
		if withYear {
			return fmt.Sprintf("%d年%d月", year, month)
		}
		return strconv.Itoa(month) + "月"
	}
	name := specCalendarMonthName(lang, month, false)
	if withYear {
		return fmt.Sprintf("%s %d", name, year)
	}
	return name
}

func specCalendarWeekdayLabel(lang string, dayIndex int) string {
	idx := ((dayIndex % 7) + 7) % 7
	switch {
	case specCalendarIsZH(lang):
		return [7]string{"日", "一", "二", "三", "四", "五", "六"}[idx]
	case specCalendarIsJA(lang):
		return [7]string{"日", "月", "火", "水", "木", "金", "土"}[idx]
	default:
		return [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}[idx]
	}
}

func specCalendarNavLabels(lang string) (prev, next string) {
	switch {
	case specCalendarIsZH(lang):
		return "上个月", "下个月"
	case specCalendarIsJA(lang):
		return "前月", "翌月"
	default:
		return "Previous month", "Next month"
	}
}

func specCalendarYearNavLabels(lang string) (prev, next string) {
	switch {
	case specCalendarIsZH(lang):
		return "上一年", "下一年"
	case specCalendarIsJA(lang):
		return "前年", "翌年"
	default:
		return "Previous year", "Next year"
	}
}

// specParseWeekStart maps weekStart= ("mon" / "sun") to ISO 8601
// FirstDayOfWeek (1=Monday, 7=Sunday, 0=unset) matching nsgo base.Calendar.
func specParseWeekStart(raw string) (normalized string, firstDayISO int) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mon":
		return "mon", 1
	case "sun":
		return "sun", 7
	default:
		return "", 0
	}
}

func specParseCalendar(el flowfile.Element, env primitiveEnv) specCalendarSpec {
	mode := el.Attr("mode")
	if mode == "" {
		mode = "single"
	}
	months := 1
	if n, err := strconv.Atoi(strings.TrimSpace(el.Attr("months"))); err == nil && n >= 1 && n <= 12 {
		months = n
	}
	ws, firstDayISO := specParseWeekStart(el.Attr("weekStart"))
	return specCalendarSpec{
		Lang:           specResolveCalendarLang(el, env),
		Mode:           mode,
		Value:          specParseDateValue(el.Attr("selected"), mode),
		Months:         months,
		WeekStart:      ws,
		FirstDayOfWeek: firstDayISO,
		GridFirstDay:   firstDayISO % 7,
	}
}

func specCalendarSameDay(a, b time.Time) bool {
	return !a.IsZero() && !b.IsZero() && a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func specCalendarDayUTC(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func specCalendarFirstShown(month time.Time, firstDayISO int) time.Time {
	return month.AddDate(0, 0, -((int(month.Weekday()) + 7 - firstDayISO%7) % 7))
}

// specBuildCalendarMonthGrid builds the exact 6x7 date matrix matching nsgo
// base.Calendar (calendarWeeks = 6), handling both ISO Monday (1) and Sunday
// (7 or 0).
func specBuildCalendarMonthGrid(year, month, firstDayISO int, dv base.DateValue, today time.Time) specCalendarMonth {
	first := firstDayISO % 7
	if first < 0 {
		first += 7
	}
	tMonth := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	yr, mo := tMonth.Year(), int(tMonth.Month())
	gridStart := specCalendarFirstShown(tMonth, first)
	startDay := specCalendarDayUTC(dv.Start)
	endDay := specCalendarDayUTC(dv.End)
	todayDay := specCalendarDayUTC(today)

	out := specCalendarMonth{Year: yr, Month: mo}
	for c := range 7 {
		out.Weekdays[c] = (first + c) % 7
	}
	for r := range 6 {
		for c := range 7 {
			dt := gridStart.AddDate(0, 0, r*7+c)
			isStart := specCalendarSameDay(dt, startDay)
			isEnd := dv.Range && specCalendarSameDay(dt, endDay)
			inRange := dv.Range && !startDay.IsZero() && !endDay.IsZero() && dt.After(startDay) && dt.Before(endDay)
			out.Rows[r][c] = specCalendarCell{
				Date:       dt,
				Day:        dt.Day(),
				Outside:    int(dt.Month()) != mo,
				IsStart:    isStart,
				IsEnd:      isEnd,
				IsSelected: isStart || isEnd,
				InRange:    inRange,
				IsToday:    specCalendarSameDay(dt, todayDay),
			}
		}
	}
	return out
}

// --- Control specs ---

type specProgress struct {
	Label           string
	Min             float64
	Max             float64
	Value           float64
	Pct             float64 // [0..1]
	Pct100          float32 // [0..100]
	PercentText     string
	Ring            bool
	RingSize        core.Points
	ShowCenterLabel bool
	CenterText      string
}

func specParseProgress(el flowfile.Element, class string, env primitiveEnv) specProgress {
	label := primitiveLabelText(el, env)
	minVal := specParseOptionalFloat(el.Attr("min"), 0)
	maxVal := specParseOptionalFloat(el.Attr("max"), 100)
	val := specParseOptionalFloat(el.Attr("value"), minVal)
	pct := 0.0
	if span := maxVal - minVal; span > 0 {
		pct = clampF((val-minVal)/span, 0, 1)
	}
	pctText := fmt.Sprintf("%d%%", int(pct*100+0.5))
	ringSize := core.Points(44)
	switch el.Attr("variant") {
	case "sm":
		ringSize = 24
	case "lg":
		ringSize = 64
	case "xl":
		ringSize = 84
	}
	if cw, ch, hasW, hasH := specParseClassDimensions(class); hasW && hasH && cw > 0 && ch > 0 {
		ringSize = min(cw, ch)
	}
	_, hasLabelAttr := el.Attrs["label"]
	explicitEmpty := hasLabelAttr && strings.TrimSpace(el.Attrs["label"]) == "" && strings.TrimSpace(el.Text) == ""
	centerText := pctText
	if label != "" && len([]rune(label)) <= 5 {
		centerText = label
	}
	return specProgress{
		Label:           label,
		Min:             minVal,
		Max:             maxVal,
		Value:           val,
		Pct:             pct,
		Pct100:          float32(pct * 100),
		PercentText:     pctText,
		Ring:            el.Attr("ring") == "true",
		RingSize:        ringSize,
		ShowCenterLabel: !explicitEmpty,
		CenterText:      centerText,
	}
}

type specSlider struct {
	Label    string
	Min      float64
	Max      float64
	Step     float64
	Value    float64
	Fraction float32 // [0..1]
	Disabled bool
	Vertical bool
	Ticks    []float32
}

// specSliderIsVertical checks explicit style points, then class dimensions,
// then laid-out box dimensions (h > w*1.5).
func specSliderIsVertical(class string, style core.Style, w, h float32) bool {
	if sw, okW := style.Width.Points(); okW {
		if sh, okH := style.Height.Points(); okH && sw > 0 && sh > 0 {
			return float64(sh) > float64(sw)*1.5
		}
	}
	if cw, ch, hasW, hasH := specParseClassDimensions(class); hasW && hasH && cw > 0 && ch > 0 {
		return float64(ch) > float64(cw)*1.5
	}
	return w > 0 && float64(h) > float64(w)*1.5
}

// specSliderTickFractions generates normalized [0..1] tick positions matching
// ui.Slider (capped at 60 intervals so fine steps never flood the rail).
func specSliderTickFractions(minVal, maxVal, stepVal float64) []float32 {
	if stepVal <= 0 || math.IsInf(stepVal, 0) || math.IsNaN(stepVal) || maxVal <= minVal {
		return nil
	}
	n := math.Floor((maxVal - minVal) / stepVal)
	if n < 0 || n > specSliderMaxTicks {
		return nil
	}
	count := int(n)
	out := make([]float32, 0, count+1)
	span := maxVal - minVal
	for i := 0; i <= count; i++ {
		f := float32(float64(i) * stepVal / span)
		if f > 1.0001 {
			break
		}
		out = append(out, f)
	}
	return out
}

func specParseSlider(el flowfile.Element, class string, style core.Style, w, h float32, env primitiveEnv) specSlider {
	minVal := specParseOptionalFloat(el.Attr("min"), 0)
	maxVal := specParseOptionalFloat(el.Attr("max"), 100)
	if maxVal <= minVal {
		maxVal = minVal + 100
	}
	stepVal := specParseOptionalFloat(el.Attr("step"), 0)
	val := specParseOptionalFloat(el.Attr("value"), (minVal+maxVal)/2)
	frac := float32(clampF((val-minVal)/(maxVal-minVal), 0, 1))
	return specSlider{
		Label:    primitiveLabelText(el, env),
		Min:      minVal,
		Max:      maxVal,
		Step:     stepVal,
		Value:    val,
		Fraction: frac,
		Disabled: el.Attr("disabled") == "true",
		Vertical: specSliderIsVertical(class, style, w, h),
		Ticks:    specSliderTickFractions(minVal, maxVal, stepVal),
	}
}

type specSegmented struct {
	Label    string
	Options  []string
	Selected string
	Disabled bool
}

type specSegmentedLayout struct {
	TrackH float32
	Pad    float32
	Gap    float32
	SegW   float32
	IndH   float32
}

func (g specSegmentedLayout) ItemX(originX float32, index int) float32 {
	return originX + g.Pad + float32(index)*(g.SegW+g.Gap)
}

func specSegmentedGeometry(bw, bh float32, count int) specSegmentedLayout {
	trackH := max(float32(22), bh)
	if count <= 0 {
		return specSegmentedLayout{TrackH: trackH, Pad: specSegmentedPad, Gap: specSegmentedGap, IndH: max(4, trackH-2*specSegmentedPad)}
	}
	segW := max(float32(4), (bw-2*specSegmentedPad-specSegmentedGap*float32(count-1))/float32(count))
	return specSegmentedLayout{
		TrackH: trackH,
		Pad:    specSegmentedPad,
		Gap:    specSegmentedGap,
		SegW:   segW,
		IndH:   max(float32(4), trackH-2*specSegmentedPad),
	}
}

func specParseSegmented(el flowfile.Element, env primitiveEnv) specSegmented {
	opts := flowfile.ParseOptions(el.Attr("options"))
	selected := el.Attr("value")
	if selected == "" && len(opts) > 0 {
		selected = opts[0]
	}
	return specSegmented{
		Label:    primitiveLabelText(el, env),
		Options:  opts,
		Selected: selected,
		Disabled: el.Attr("disabled") == "true",
	}
}

type specAvatarStatus uint8

const (
	specAvatarNoStatus specAvatarStatus = iota
	specAvatarOnline
	specAvatarOffline
)

type specAvatar struct {
	Name         string
	Initials     string
	Src          string
	Status       specAvatarStatus
	DefaultSize  core.Points
	Size         core.Points
	CornerRadius core.Points
	HasAnyW      bool
	HasAnyH      bool
	FontSize     core.Points
	DotSize      core.Points
	DotInset     core.Points
	DotEdge      core.Points
}

func specAvatarInitials(name string) string {
	words := strings.Fields(name)
	if len(words) == 0 {
		return ""
	}
	first := []rune(words[0])
	if len(words) > 1 {
		second := []rune(words[1])
		return strings.ToUpper(string([]rune{first[0], second[0]}))
	}
	r0 := first[0]
	if (r0 >= 'a' && r0 <= 'z') || (r0 >= 'A' && r0 <= 'Z') {
		return strings.ToUpper(string(first[:min(2, len(first))]))
	}
	return strings.ToUpper(string(first[:1]))
}

func specParseAvatar(el flowfile.Element, class string, style core.Style, env primitiveEnv) specAvatar {
	name := primitiveLabelText(el, env)
	defaultSize := core.Points(36)
	status := specAvatarNoStatus
	switch strings.ToLower(el.Attr("variant")) {
	case "xs":
		defaultSize = 20
	case "sm":
		defaultSize = 28
	case "md":
		defaultSize = 36
	case "lg":
		defaultSize = 48
	case "xl":
		defaultSize = 64
	case "online":
		status = specAvatarOnline
	case "offline":
		status = specAvatarOffline
	}
	cw, ch, hasClassW, hasClassH := specParseClassDimensions(class)
	styleW, hasStyleW := style.Width.Points()
	styleH, hasStyleH := style.Height.Points()
	hasAnyW := hasClassW || style.Width != (core.Length{})
	hasAnyH := hasClassH || style.Height != (core.Length{})

	size := defaultSize
	switch {
	case hasStyleW && styleW > 0 && hasStyleH && styleH > 0:
		size = min(styleW, styleH)
	case hasStyleW && styleW > 0:
		size = styleW
	case hasStyleH && styleH > 0:
		size = styleH
	case hasClassW && cw > 0 && hasClassH && ch > 0:
		size = min(cw, ch)
	case hasClassW && cw > 0:
		size = cw
	case hasClassH && ch > 0:
		size = ch
	}
	cornerR := size / 2
	if (hasClassW && cw == 0) || (hasClassH && ch == 0) {
		cornerR = 9999
	}
	edge := core.Points(2)
	if size < 32 {
		edge = 1.5
	}
	return specAvatar{
		Name:         name,
		Initials:     specAvatarInitials(name),
		Src:          strings.TrimSpace(el.Attr("src")),
		Status:       status,
		DefaultSize:  defaultSize,
		Size:         size,
		CornerRadius: cornerR,
		HasAnyW:      hasAnyW,
		HasAnyH:      hasAnyH,
		FontSize:     max(core.Points(8), 6+size*0.16),
		DotSize:      min(core.Points(14), max(core.Points(8), 4+size/6)),
		DotInset:     max(core.Points(0), (size-48)/10),
		DotEdge:      edge,
	}
}

// --- Overlay spec ---

type specOverlay struct {
	Kind                 string
	Side                 string
	Open                 bool
	Scrim                core.Color
	ToastChildHasSurface bool
	NeedsGrabber         bool
	Radii                [4]float32 // top-left, top-right, bottom-right, bottom-left
}

func specElementHasOwnSurface(el flowfile.Element) bool {
	if strings.TrimSpace(el.Attr("glass")) != "" {
		return true
	}
	for _, tok := range strings.Fields(el.Attr("class")) {
		if idx := strings.LastIndexByte(tok, ':'); idx >= 0 {
			tok = tok[idx+1:]
		}
		tok = strings.TrimPrefix(tok, "!")
		if rest, ok := strings.CutPrefix(tok, "bg-"); ok {
			if rest != "" && rest != "transparent" && rest != "none" && rest != "inherit" {
				return true
			}
		}
	}
	return false
}

func specHasGrabberAt(el flowfile.Element, depth int) bool {
	if el.Kind != "box" || depth > 3 {
		return false
	}
	class := el.Attr("class")
	if len(el.Children) == 0 {
		cw, ch, hasW, hasH := specParseClassDimensions(class)
		if !hasW || !hasH || cw < 16 || cw > 80 || ch <= 0 || ch > 8 {
			return false
		}
		return specHasClassPrefix(class, "rounded")
	}
	if len(el.Children) == 1 {
		if specHasClassToken(class, "flex-row") && !specHasClassToken(class, "justify-center") {
			return false
		}
		return specHasGrabberAt(el.Children[0], depth+1)
	}
	if specHasClassToken(class, "flex-row") {
		return false
	}
	if depth == 0 || specHasClassToken(class, "items-center") || specHasClassToken(class, "justify-center") || specHasClassToken(class, "self-center") {
		return specHasGrabberAt(el.Children[0], depth+1)
	}
	return false
}

func specIsGrabberElement(el flowfile.Element) bool {
	return specHasGrabberAt(el, 0)
}

func specSheetHasGrabber(children []flowfile.Element) bool {
	limit := min(2, len(children))
	for i := range limit {
		if specIsGrabberElement(children[i]) {
			return true
		}
	}
	return false
}

func specParseOverlay(el flowfile.Element, dark bool) specOverlay {
	kind := el.Attr("kind")
	if kind == "" {
		kind = "sheet"
	}
	side := el.Attr("side")
	if side == "" {
		switch kind {
		case "drawer":
			side = "left"
		case "dialog", "popover":
			side = "center"
		default:
			side = "bottom"
		}
	}
	scrim := core.RGBA(0x000000, 0.34)
	if dark {
		scrim = core.RGBA(0x000000, 0.56)
	}
	if kind == "toast" {
		scrim = core.Transparent
	} else if kind == "popover" {
		scrim = core.RGBA(0x000000, 0.08)
	}
	var radii [4]float32
	switch {
	case kind == "toast":
		radii = [4]float32{14, 14, 14, 14}
	case side == "bottom":
		radii = [4]float32{20, 20, 0, 0}
	case side == "top":
		radii = [4]float32{0, 0, 20, 20}
	case side == "left" || side == "right":
		radii = [4]float32{0, 0, 0, 0}
	default:
		radii = [4]float32{16, 16, 16, 16}
	}
	return specOverlay{
		Kind:                 kind,
		Side:                 side,
		Open:                 el.Attr("open") == "true",
		Scrim:                scrim,
		ToastChildHasSurface: kind == "toast" && len(el.Children) == 1 && specElementHasOwnSurface(el.Children[0]),
		NeedsGrabber:         kind == "sheet" && side == "bottom" && !specSheetHasGrabber(el.Children),
		Radii:                radii,
	}
}

// --- Map spec ---

// specMapThemeFor normalizes a map's theme= attribute so "" and "auto" follow
// the active dark/light appearance identically in live and exported rendering.
func specMapThemeFor(raw string, dark bool) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	if t == "" || t == "auto" {
		if dark {
			return "dark"
		}
		return "light"
	}
	return t
}
