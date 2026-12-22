package scenraview

import (
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestSpecCalendarUnifiedWeekStartAndLocalization(t *testing.T) {
	// weekStart="sun" maps to ISO 7 (GridFirstDay 0); "mon" maps to ISO 1 (GridFirstDay 1).
	sunEl := flowfile.Element{Kind: "calendar", Attrs: map[string]string{
		"mode":      "range",
		"selected":  "2026-04-08..2026-04-12",
		"months":    "2",
		"weekStart": "sun",
		"lang":      "en",
	}}
	sunSpec := specParseCalendar(sunEl, primitiveEnv{})
	if sunSpec.FirstDayOfWeek != 7 || sunSpec.GridFirstDay != 0 || sunSpec.WeekStart != "sun" {
		t.Fatalf("sun spec = (%q, iso=%d, grid=%d), want (\"sun\", iso=7, grid=0)",
			sunSpec.WeekStart, sunSpec.FirstDayOfWeek, sunSpec.GridFirstDay)
	}
	if sunSpec.Months != 2 || !sunSpec.Value.Range || sunSpec.Lang != "en" {
		t.Fatalf("unexpected sun spec metadata: %+v", sunSpec)
	}

	monEl := flowfile.Element{Kind: "calendar", Attrs: map[string]string{
		"mode":      "single",
		"selected":  "2026-04-10",
		"weekStart": "mon",
		"lang":      "zh-Hans",
	}}
	monSpec := specParseCalendar(monEl, primitiveEnv{})
	if monSpec.FirstDayOfWeek != 1 || monSpec.GridFirstDay != 1 || monSpec.WeekStart != "mon" {
		t.Fatalf("mon spec = (%q, iso=%d, grid=%d), want (\"mon\", iso=1, grid=1)",
			monSpec.WeekStart, monSpec.FirstDayOfWeek, monSpec.GridFirstDay)
	}
	if got := specCalendarMonthTitle(monSpec.Lang, 2026, 4, true); got != "2026年4月" {
		t.Errorf("zh month title = %q, want 2026年4月", got)
	}
	if got := specCalendarWeekdayLabel("zh-Hans", 1); got != "一" {
		t.Errorf("zh Monday label = %q, want 一", got)
	}
	if got := specCalendarWeekdayLabel("en", 0); got != "Sun" {
		t.Errorf("en Sunday label = %q, want Sun", got)
	}
	if got := specCalendarMonthTitle("en", 2026, 4, true); got != "April 2026" {
		t.Errorf("en month title = %q, want April 2026", got)
	}

	// April 1, 2026 is a Wednesday.
	today := time.Date(2026, 4, 10, 15, 30, 0, 0, time.UTC)
	sunGrid := specBuildCalendarMonthGrid(2026, 4, sunSpec.FirstDayOfWeek, sunSpec.Value, today)
	if sunGrid.Weekdays != [7]int{0, 1, 2, 3, 4, 5, 6} {
		t.Errorf("sun weekdays = %v, want [0 1 2 3 4 5 6]", sunGrid.Weekdays)
	}
	if sunGrid.Rows[0][0].Date.Format("2006-01-02") != "2026-03-29" || !sunGrid.Rows[0][0].Outside {
		t.Errorf("sun grid start = %s outside=%v, want 2026-03-29 outside=true",
			sunGrid.Rows[0][0].Date.Format("2006-01-02"), sunGrid.Rows[0][0].Outside)
	}

	monGrid := specBuildCalendarMonthGrid(2026, 4, monSpec.FirstDayOfWeek, sunSpec.Value, today)
	if monGrid.Weekdays != [7]int{1, 2, 3, 4, 5, 6, 0} {
		t.Errorf("mon weekdays = %v, want [1 2 3 4 5 6 0]", monGrid.Weekdays)
	}
	if monGrid.Rows[0][0].Date.Format("2006-01-02") != "2026-03-30" {
		t.Errorf("mon grid start = %s, want 2026-03-30", monGrid.Rows[0][0].Date.Format("2006-01-02"))
	}

	var sawStart, sawEnd, sawInRange, sawToday bool
	for _, row := range sunGrid.Rows {
		for _, cell := range row {
			switch cell.Date.Format("2006-01-02") {
			case "2026-04-08":
				sawStart = cell.IsStart && cell.IsSelected && !cell.InRange
			case "2026-04-10":
				sawInRange = cell.InRange && !cell.IsSelected
				sawToday = cell.IsToday
			case "2026-04-12":
				sawEnd = cell.IsEnd && cell.IsSelected && !cell.InRange
			}
		}
	}
	if !sawStart || !sawInRange || !sawEnd || !sawToday {
		t.Errorf("range/today flags: start=%v inRange=%v end=%v today=%v", sawStart, sawInRange, sawEnd, sawToday)
	}

	// Default zh-Hans auto-detection via CJK text when lang is omitted.
	if got := specResolveCalendarLang(flowfile.Element{Kind: "calendar", Text: "选择日期"}, primitiveEnv{}); got != "zh-Hans" {
		t.Errorf("CJK lang detection = %q, want zh-Hans", got)
	}
	if got := specResolveCalendarLang(flowfile.Element{Kind: "calendar"}, primitiveEnv{Lang: "ja"}); got != "ja" {
		t.Errorf("env lang override = %q, want ja", got)
	}
}

func TestSpecChartTicksContrastLiftAndCamelCaseLegend(t *testing.T) {
	lo, hi, ticks := specNiceChartBounds(8, 26, false)
	if lo != 8 || hi != 26 || !slices.Equal(ticks, []float64{10, 15, 20, 25}) {
		t.Errorf("specNiceChartBounds(8,26,false) = (%v,%v,%v), want (8,26,[10 15 20 25])", lo, hi, ticks)
	}
	lo, hi, ticks = specNiceChartBounds(0, 31, true)
	if lo != 0 || hi != 31 || !slices.Equal(ticks, []float64{0, 10, 20, 30}) {
		t.Errorf("specNiceChartBounds(0,31,true) = (%v,%v,%v), want (0,31,[0 10 20 30])", lo, hi, ticks)
	}
	lo, hi, ticks = specNiceChartBounds(12, 24, false)
	if lo != 12 || hi != 24 || !slices.Equal(ticks, []float64{12, 14, 16, 18, 20, 22, 24}) {
		t.Errorf("specNiceChartBounds(12,24,false) = (%v,%v,%v), want (12,24,[12 14 16 18 20 22 24])", lo, hi, ticks)
	}
	if got := specLinearTicks(0, 0, 4); !slices.Equal(got, []float64{0}) {
		t.Errorf("specLinearTicks(0,0,4) = %v, want [0]", got)
	}

	// Dark-mode lift: neutral #1c1c1c lifts to #e5e7eb; saturated dark blue lifts while keeping hue.
	darkSurface := core.RGB(0x141418)
	if got := specLiftChartSeriesColor(core.RGB(0x1c1c1c), darkSurface, true); got != core.RGB(0xe5e7eb) {
		t.Errorf("lift neutral #1c1c1c = #%08x, want #%08x", got, core.RGB(0xe5e7eb))
	}
	liftedBlue := specLiftChartSeriesColor(core.RGB(0x0b1a3a), darkSurface, true)
	if colorContrastRatio(opaqueColor(liftedBlue), darkSurface) < 3.0 {
		t.Errorf("lifted dark blue contrast = %.2f, want >= 3.0", colorContrastRatio(opaqueColor(liftedBlue), darkSurface))
	}
	if got := specLiftChartSeriesColor(core.RGB(0x1c1c1c), core.RGB(0xffffff), false); got != core.RGB(0x1c1c1c) {
		t.Errorf("light mode must not lift dark ink, got #%08x", got)
	}
	if got := specLiftChartSeriesColor(core.RGBA(0x1c1c1c, 0.5), darkSurface, true); got&0xff != core.RGBA(0x1c1c1c, 0.5)&0xff {
		t.Errorf("alpha not preserved on lift: got 0x%02x", got&0xff)
	}

	cases := map[string]string{
		"thisYear":      "This Year",
		"avgOrderValue": "Avg Order Value",
		"iOS":           "iOS",
		"macOS":         "macOS",
		"eCommerce":     "eCommerce",
		"foo_bar":       "foo_bar",
		"MRR":           "MRR",
	}
	for in, want := range cases {
		if got := specHumanizeSeriesLabel(in); got != want {
			t.Errorf("specHumanizeSeriesLabel(%q) = %q, want %q", in, got, want)
		}
	}

	// Donut inner clamping [0..92] and category fallbacks.
	tooBig := 1.4
	if got := specDonutInnerPct(flowfile.ChartSpec{Inner: &tooBig}, "donut"); got != 92 {
		t.Errorf("donut inner pct clamp high = %v, want 92", got)
	}
	neg := -0.2
	if got := specDonutInnerRatio(flowfile.ChartSpec{Inner: &neg}, "donut"); got != 0 {
		t.Errorf("donut inner ratio clamp low = %v, want 0", got)
	}
	if got := specDonutInnerPct(flowfile.ChartSpec{}, "donut"); got != 58 {
		t.Errorf("donut default inner pct = %v, want 58", got)
	}
	if got := specDonutInnerPct(flowfile.ChartSpec{Inner: &tooBig}, "pie"); got != 0 {
		t.Errorf("pie inner pct = %v, want 0", got)
	}
	angles := specPieAngles([]float64{1, 0, math.NaN(), 3})
	if len(angles) != 2 || math.Abs(float64(angles[0].Sweep-float32(math.Pi/2))) > 1e-4 {
		t.Errorf("unexpected pie angles: %+v", angles)
	}
	if got := specCategoryNames([]float64{1, 2, 3}, []string{"Alpha", "  "}); !slices.Equal(got, []string{"Alpha", "2", "3"}) {
		t.Errorf("specCategoryNames = %v, want [Alpha 2 3]", got)
	}
	if got := specResolveLegendPosition("", "pie", 1); got != "bottom" {
		t.Errorf("pie default legend = %q, want bottom", got)
	}
	if got := specResolveLegendPosition("top", "sparkline", 2); got != "" {
		t.Errorf("sparkline legend = %q, want empty", got)
	}
}

func TestSpecTableColumnFillAndJSONLoading(t *testing.T) {
	// 100% fill with one explicit column and two flex columns.
	widths := specDistributeTableColumnWidths([]core.Points{100, 0, 0}, 400.5)
	if !slices.Equal(widths, []core.Points{100, 150, 150}) {
		t.Errorf("widths(100,flex,flex @ 400.5) = %v, want [100 150 150]", widths)
	}
	// Readability floor: insufficient room falls back to 120pt flex defaults.
	narrow := specDistributeTableColumnWidths([]core.Points{200, 0, 0}, 300)
	if !slices.Equal(narrow, []core.Points{200, 120, 120}) {
		t.Errorf("narrow flex fallback = %v, want [200 120 120]", narrow)
	}
	// All explicit widths smaller than available space scale proportionally to fill.
	scaled := specDistributeTableColumnWidths([]core.Points{100, 100}, 400.5)
	if !slices.Equal(scaled, []core.Points{200, 200}) {
		t.Errorf("scaled explicit widths = %v, want [200 200]", scaled)
	}

	env := primitiveEnv{
		ReadAsset: func(rel string) ([]byte, bool) {
			if rel == "assets/users.json" {
				return []byte(`[{"role":"admin","name":"Ada"},{"role":"editor","name":"Lin"}]`), true
			}
			return nil, false
		},
	}
	el := flowfile.Element{Kind: "table", Attrs: map[string]string{"src": "assets/users.json", "striped": "true"}}
	tbl, err := specParseTable(el, env)
	if err != nil {
		t.Fatalf("specParseTable failed: %v", err)
	}
	if len(tbl.Spec.Columns) != 2 || tbl.Spec.Columns[0].Key != "name" || tbl.Spec.Columns[1].Key != "role" {
		t.Errorf("JSON columns not sorted: %+v", tbl.Spec.Columns)
	}
	if !tbl.Striped || len(tbl.Spec.Rows) != 2 {
		t.Errorf("unexpected table metadata: striped=%v rows=%d", tbl.Striped, len(tbl.Spec.Rows))
	}
	if specTableColumnAlign("right") != core.TextAlignRight || specTableColumnAlign("center") != core.TextAlignCenter {
		t.Errorf("unexpected column alignment mapping")
	}
}

func TestSpecControlsOverlayAndMap(t *testing.T) {
	// Progress ring sizing + clamping + explicit empty label.
	prog := specParseProgress(flowfile.Element{
		Kind:  "progress",
		Attrs: map[string]string{"ring": "true", "variant": "lg", "min": "10", "max": "50", "value": "60", "label": "   "},
	}, "", primitiveEnv{})
	if prog.Pct != 1 || prog.Pct100 != 100 || prog.RingSize != 64 || prog.ShowCenterLabel {
		t.Errorf("unexpected progress spec: %+v", prog)
	}
	progLbl := specParseProgress(flowfile.Element{
		Kind:  "progress",
		Attrs: map[string]string{"ring": "true", "value": "42", "label": "42m"},
	}, "size-12", primitiveEnv{})
	if progLbl.RingSize != 48 || !progLbl.ShowCenterLabel || progLbl.CenterText != "42m" {
		t.Errorf("unexpected labeled ring progress spec: %+v", progLbl)
	}

	// Slider vertical detection + tick cap at 60.
	if !specSliderIsVertical("", core.Style{}, 24, 120) {
		t.Errorf("expected h=120 > w=24*1.5 to be vertical")
	}
	if specSliderIsVertical("w-48 h-8", core.Style{}, 24, 120) {
		t.Errorf("explicit horizontal class should override fallback layout dims")
	}
	if !specSliderIsVertical("w-6 h-32", core.Style{}, 0, 0) {
		t.Errorf("expected w-6 h-32 class to be vertical")
	}
	ticks := specSliderTickFractions(0, 100, 25)
	if len(ticks) != 5 || ticks[0] != 0 || ticks[4] != 1 {
		t.Errorf("ticks(0,100,25) = %v, want 5 ticks [0..1]", ticks)
	}
	if got := specSliderTickFractions(0, 100, 1); got != nil {
		t.Errorf("ticks with 100 intervals should exceed cap 60 and return nil, got %d", len(got))
	}

	// Segmented pill geometry.
	seg := specSegmentedGeometry(200, 32, 3)
	if seg.Pad != 2 || seg.Gap != 2 || seg.TrackH != 32 || seg.IndH != 28 {
		t.Errorf("unexpected segmented layout: %+v", seg)
	}
	if seg.SegW != 64 || seg.ItemX(10, 1) != 78 {
		t.Errorf("segW=%v itemX(1)=%v, want 64 and 78", seg.SegW, seg.ItemX(10, 1))
	}

	// Avatar dimensions + initials.
	av := specParseAvatar(flowfile.Element{
		Kind:  "avatar",
		Attrs: map[string]string{"label": "Ada Lovelace", "variant": "online"},
	}, "w-10 h-12", core.Style{}, primitiveEnv{})
	if av.Size != 40 || av.Initials != "AL" || av.Status != specAvatarOnline {
		t.Errorf("unexpected avatar spec: %+v", av)
	}
	if got := specAvatarInitials("cain"); got != "CA" {
		t.Errorf("specAvatarInitials(\"cain\") = %q, want CA", got)
	}

	// Overlay grabber dedup & toast own-surface check.
	sheetWithGrabber := flowfile.Element{
		Kind:  "overlay",
		Attrs: map[string]string{"kind": "sheet", "side": "bottom", "open": "true"},
		Children: []flowfile.Element{
			{Kind: "box", Attrs: map[string]string{"class": "w-full items-center"}, Children: []flowfile.Element{
				{Kind: "box", Attrs: map[string]string{"class": "w-9 h-1 rounded-full bg-zinc-400"}},
			}},
		},
	}
	ov := specParseOverlay(sheetWithGrabber, true)
	if ov.NeedsGrabber || ov.Radii != [4]float32{20, 20, 0, 0} || ov.Scrim != core.RGBA(0x000000, 0.56) {
		t.Errorf("unexpected sheet-with-grabber overlay spec: %+v", ov)
	}
	sheetNoGrabber := flowfile.Element{
		Kind:     "overlay",
		Attrs:    map[string]string{"kind": "sheet", "side": "bottom", "open": "true"},
		Children: []flowfile.Element{{Kind: "text", Text: "Hello"}},
	}
	if !specParseOverlay(sheetNoGrabber, false).NeedsGrabber {
		t.Errorf("sheet without grabber must set NeedsGrabber=true")
	}
	toastOwn := flowfile.Element{
		Kind:     "overlay",
		Attrs:    map[string]string{"kind": "toast", "open": "true"},
		Children: []flowfile.Element{{Kind: "box", Attrs: map[string]string{"class": "dark:bg-zinc-900 px-4"}}},
	}
	toastSpec := specParseOverlay(toastOwn, true)
	if !toastSpec.ToastChildHasSurface || toastSpec.Scrim != core.Transparent {
		t.Errorf("unexpected toast spec: %+v", toastSpec)
	}

	// Map theme auto-dark normalization.
	if specMapThemeFor("", true) != "dark" || specMapThemeFor("auto", false) != "light" || specMapThemeFor("MUTED", true) != "muted" {
		t.Errorf("unexpected specMapThemeFor results")
	}
}

func TestLaidOutRecordTextLinesAndStore(t *testing.T) {
	l := laidOut{
		els: []placed{
			{key: "0/0", path: "0", el: flowfile.Element{Kind: "text", Text: "Hello world"}, parent: -1},
		},
	}
	input := []core.TextLine{
		{Text: "Hello", Start: 0, End: 5, Bounds: core.Bounds{Size: core.Size{Width: 40, Height: 16}}, Ascender: 12, Descender: 4},
		{Text: "world", Start: 6, End: 11, Bounds: core.Bounds{Origin: core.Point{Y: 18}, Size: core.Size{Width: 42, Height: 16}}},
	}
	l.recordTextLines("0", input)
	input[0].Text = "mutated"
	if len(l.els[0].lines) != 2 || l.els[0].lines[0].Text != "Hello" {
		t.Fatalf("recordTextLines did not clone or store lines: %+v", l.els[0].lines)
	}
	l.recordTextLines("0/0", []core.TextLine{{Text: "Updated", Start: 0, End: 7}})
	if len(l.els[0].lines) != 1 || l.els[0].lines[0].Text != "Updated" {
		t.Fatalf("recordTextLines by key failed: %+v", l.els[0].lines)
	}

	var nilLo *laidOut
	nilLo.recordTextLines("0", input) // must not panic

	store := newTextLineStore()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := "0/0"
			if id%2 == 0 {
				key = "0/1"
			}
			store.record(key, []core.TextLine{{Text: "line", End: id}})
			_ = store.get(key)
		}(i)
	}
	wg.Wait()
	if got := store.get("0/0"); len(got) != 1 {
		t.Fatalf("textLineStore missing recorded lines for 0/0: %+v", got)
	}
	if !isStickyElement(flowfile.Element{Kind: "box", Attrs: map[string]string{"sticky": "true"}}) {
		t.Errorf("expected sticky=true to be detected")
	}
	if !isStickyElement(flowfile.Element{Kind: "box", Attrs: map[string]string{"class": "sticky top-0"}}) {
		t.Errorf("expected class sticky to be detected")
	}
}
