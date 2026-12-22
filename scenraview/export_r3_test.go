package scenraview

import (
	"bytes"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestExportSVGRichTSpanInlineFlowNoContinuationX(t *testing.T) {
	l := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-slate-950"}}}},
		size:         core.Size{Width: 420, Height: 260},
		els: []placed{
			{
				path:   "0.0",
				parent: -1,
				el: flowfile.Element{
					Kind:  "rich",
					Attrs: map[string]string{"name": "PhraseLine", "class": "text-[14px] text-slate-200 leading-snug"},
					Children: []flowfile.Element{
						{Kind: "span", Text: "one quick note", Attrs: map[string]string{"class": "text-white font-semibold"}},
						{Kind: "span", Text: " hello, my", Attrs: map[string]string{"class": "text-[#c4f82a] underline"}},
						{Kind: "span", Text: " sample is", Attrs: map[string]string{"class": "text-sky-300"}},
						{Kind: "span", Text: " · Lossless · 88 BPM", Attrs: map[string]string{"class": "font-mono text-[11px] text-slate-400"}},
					},
				},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 20}, Size: core.Size{Width: 388, Height: 32}},
			},
			{
				path:   "0.1",
				parent: -1,
				el: flowfile.Element{
					Kind:  "rich",
					Attrs: map[string]string{"name": "WrappedRich", "class": "text-[14px] text-white leading-normal"},
					Children: []flowfile.Element{
						{Kind: "span", Text: "First phrase ", Attrs: map[string]string{"class": "text-white"}},
						{Kind: "span", Text: "highlighted ", Attrs: map[string]string{"class": "text-[#c4f82a] font-bold underline"}},
						{Kind: "span", Text: "and another sentence that wraps onto line two", Attrs: map[string]string{"class": "text-sky-300"}},
					},
				},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 80}, Size: core.Size{Width: 220, Height: 68}},
			},
		},
	}

	svg := drawingFromLaidOutToSVG(l, "", nil, nil, true, assets{}, "en")
	assertValidXML(t, svg)

	// Parse XML to verify exact <tspan> attributes per visual line.
	type xmlTSpan struct {
		X         string `xml:"x,attr"`
		Y         string `xml:"y,attr"`
		Fill      string `xml:"fill,attr"`
		TextDecor string `xml:"text-decoration,attr"`
		Body      string `xml:",chardata"`
	}
	type xmlText struct {
		Space  string     `xml:"space,attr"`
		X      string     `xml:"x,attr"`
		Y      string     `xml:"y,attr"`
		TSpans []xmlTSpan `xml:"tspan"`
	}
	type xmlGroup struct {
		ID   string    `xml:"id,attr"`
		Text []xmlText `xml:"text"`
	}
	var doc struct {
		Groups []xmlGroup `xml:"g"`
	}
	if err := xml.Unmarshal([]byte(svg), &doc); err != nil {
		t.Fatalf("xml unmarshal failed: %v\n%s", err, svg)
	}

	findGroup := func(id string) *xmlGroup {
		for i := range doc.Groups {
			if doc.Groups[i].ID == id {
				return &doc.Groups[i]
			}
		}
		return nil
	}

	phrase := findGroup("PhraseLine")
	if phrase == nil || len(phrase.Text) != 1 {
		t.Fatalf("PhraseLine expected single merged <text>, got: %+v\n%s", phrase, svg)
	}
	pt := phrase.Text[0]
	if pt.Space != "preserve" {
		t.Errorf("PhraseLine <text> missing xml:space=\"preserve\", got %q", pt.Space)
	}
	if len(pt.TSpans) != 4 {
		t.Fatalf("PhraseLine expected 4 tspans, got %d: %+v", len(pt.TSpans), pt.TSpans)
	}
	wantBodies := []string{"one quick note", " hello, my", " sample is", " · Lossless · 88 BPM"}
	for i, sp := range pt.TSpans {
		if sp.Body != wantBodies[i] {
			t.Errorf("span %d body = %q, want %q", i, sp.Body, wantBodies[i])
		}
		if i == 0 {
			if sp.X == "" || sp.Y == "" {
				t.Errorf("first span should carry x/y, got x=%q y=%q", sp.X, sp.Y)
			}
		} else {
			if sp.X != "" || sp.Y != "" {
				t.Errorf("continuation span %d (%q) must NOT have x=/y=, got x=%q y=%q", i, sp.Body, sp.X, sp.Y)
			}
		}
	}
	if pt.TSpans[1].TextDecor != "underline" {
		t.Errorf("span 1 text-decoration = %q, want underline", pt.TSpans[1].TextDecor)
	}
	if pt.TSpans[1].Fill != "#c4f82a" {
		t.Errorf("span 1 fill = %q, want #c4f82a", pt.TSpans[1].Fill)
	}

	// Verify multi-line rich text stamps x/y only on the first run of each line.
	wrapped := findGroup("WrappedRich")
	if wrapped == nil || len(wrapped.Text) != 1 {
		t.Fatalf("WrappedRich expected single merged <text>, got: %+v\n%s", wrapped, svg)
	}
	lineStarts := 0
	for i, sp := range wrapped.Text[0].TSpans {
		if i > 0 && sp.X == "" && sp.Y != "" {
			t.Errorf("span %d has y without x: %+v", i, sp)
		}
		if sp.X != "" {
			lineStarts++
		}
	}
	if lineStarts < 2 {
		t.Errorf("expected WrappedRich to have >= 2 visual line starts with x=, got %d (%+v)", lineStarts, wrapped.Text[0].TSpans)
	}
	if lineStarts >= len(wrapped.Text[0].TSpans) {
		t.Errorf("expected continuation tspans without x= on WrappedRich, got %+v", wrapped.Text[0].TSpans)
	}
}

func TestPDFDrawShadowSoftLayeredGlow(t *testing.T) {
	d := core.NewDrawing(nil)
	// Circular glow (lime primary action button style).
	d.BeginPath().Ellipse(80, 80, 28, 28)
	d.SetShadow(core.RGBA(0xc4f82a, 0.55), 0, 0, 24)
	d.SetFillColor(core.RGB(0xc4f82a)).Fill()
	d.SetShadow(0, 0, 0, 0)

	// Rounded-rect glow (cyan secondary pill button style).
	d.BeginPath().RoundRect(150, 56, 120, 48, 24)
	d.SetShadow(core.RGBA(0x22d3ee, 0.50), 0, 6, 18)
	d.SetFillColor(core.RGB(0x06b6d4)).Fill()
	d.SetShadow(0, 0, 0, 0)

	bg := core.RGB(0x0f172a)
	pdf, err := DrawingToPDF(d, 320, 160, &bg)
	if err != nil {
		t.Fatalf("DrawingToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)
	s := string(pdf)

	reGS := regexp.MustCompile(`/GS(\d+)\s+gs`)
	gsMatches := reGS.FindAllStringSubmatch(s, -1)
	if len(gsMatches) < 20 {
		t.Fatalf("expected >= 20 layered shadow ExtGState applications for circular + rounded-rect glows, got %d", len(gsMatches))
	}
	// Confirm both shadow colors are emitted into the PDF stream.
	if !strings.Contains(s, "0.7686 0.9725 0.1647 rg") {
		t.Errorf("PDF missing lime button glow color")
	}
	if !strings.Contains(s, "0.1333 0.8275 0.9333 rg") {
		t.Errorf("PDF missing cyan button glow color")
	}
	// Check translucent ExtGState alphas exist (smooth low-alpha outer rings).
	if !strings.Contains(s, "/ca 0.0") {
		t.Errorf("PDF missing smooth low-alpha Gaussian outer glow ExtGState")
	}
	// Keep PDF compact.
	if len(pdf) > 64*1024 {
		t.Errorf("PDF shadow output unexpectedly large: %d bytes", len(pdf))
	}
}

func TestPureGoGlassBackdropBlurAndLift(t *testing.T) {
	// Sharp vertical split: left dark blue (30, 60, 120), right bright red (220, 40, 40).
	split := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			if x < 60 {
				split.SetNRGBA(x, y, color.NRGBA{R: 30, G: 60, B: 120, A: 255})
			} else {
				split.SetNRGBA(x, y, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
			}
		}
	}
	bd := []exportBackdropImage{{
		clipX: 0, clipY: 0, clipW: 120, clipH: 80,
		sx: 0, sy: 0, sw: 120, sh: 80,
		dx: 0, dy: 0, dw: 120, dh: 80,
		img: split,
	}}
	out, _, _, _, _, ok := renderGlassBackdropImage(bd, 10, 10, 100, 60, "regular", 8, false)
	if !ok || out == nil {
		t.Fatalf("renderGlassBackdropImage returned ok=%v", ok)
	}
	leftFar := out.NRGBAAt(10, 30)
	nearLeft := out.NRGBAAt(48, 30)
	nearRight := out.NRGBAAt(52, 30)
	rightFar := out.NRGBAAt(90, 30)

	// Edge gradient must soften across the x=50 seam (not jump from pure blue to pure red).
	if nearLeft.R <= leftFar.R+10 {
		t.Errorf("expected blur bleed into left side of seam: farLeft=%+v nearLeft=%+v", leftFar, nearLeft)
	}
	if nearRight.B <= rightFar.B+10 {
		t.Errorf("expected blur bleed into right side of seam: nearRight=%+v rightFar=%+v", nearRight, rightFar)
	}
	// Luminance must lift noticeably over the dark blue background in regular light glass.
	lumBefore := 0.2126*30 + 0.7152*60 + 0.0722*120
	lumAfter := 0.2126*float64(leftFar.R) + 0.7152*float64(leftFar.G) + 0.0722*float64(leftFar.B)
	if lumAfter < lumBefore+50 {
		t.Errorf("expected light regular glass luminance lift: before=%.1f after=%.1f pixel=%+v", lumBefore, lumAfter, leftFar)
	}

	// Verify muted blue (79, 134, 200) lifts close to target (165, 205, 255).
	blue := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for y := range 20 {
		for x := range 20 {
			blue.SetNRGBA(x, y, color.NRGBA{R: 79, G: 134, B: 200, A: 255})
		}
	}
	applyGlassLuminanceLift(blue, "regular", false)
	got := blue.NRGBAAt(10, 10)
	if math.Abs(float64(got.R)-165) > 15 || math.Abs(float64(got.G)-205) > 15 || math.Abs(float64(got.B)-255) > 15 {
		t.Errorf("regular light lift on (79,134,200) = (%d,%d,%d), want near (165,205,255)", got.R, got.G, got.B)
	}

	// End-to-end check: SVG and PDF embed the frosted glass image over a raster backdrop.
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, split); err != nil {
		t.Fatal(err)
	}
	pics := assets{"assets/bg.png": {data: pngBuf.Bytes()}}
	l := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-white"}}}},
		size:         core.Size{Width: 120, Height: 80},
		els: []placed{
			{
				path: "0.0", parent: -1,
				el:     flowfile.Element{Kind: "image", Attrs: map[string]string{"src": "assets/bg.png", "class": "object-cover"}},
				bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 120, Height: 80}},
			},
			{
				path: "0.1", parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"name": "GlassCard", "glass": "regular", "class": "rounded-2xl"}},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 12}, Size: core.Size{Width: 88, Height: 56}},
			},
		},
	}
	svg := drawingFromLaidOutToSVG(l, "", nil, nil, false, pics, "en")
	assertValidXML(t, svg)
	if strings.Count(svg, "data:image/png;base64,") < 2 {
		t.Errorf("SVG expected backdrop image + frosted glass blurred image (2 PNGs), got %d", strings.Count(svg, "data:image/png;base64,"))
	}
	d, w, h, bg, _, _, _, _ := buildLaidOutDrawing(l, "", nil, nil, false, pics, "en", false)
	pdf, err := DrawingToPDF(d, w, h, &bg)
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, pdf)
	if strings.Count(string(pdf), "/Subtype /Image") < 2 {
		t.Errorf("PDF expected backdrop image + frosted glass blurred image (2 XObjects), got %d", strings.Count(string(pdf), "/Subtype /Image"))
	}
}

func TestChartBoundsDonutGapAndSliderTicks(t *testing.T) {
	// 1. Line chart matches nsgo base/plot exact extent + d3 linearTicks (count=4).
	lo, hi, ticks := specNiceChartBounds(8, 26, false)
	if lo != 8 || hi != 26 || !slices.Equal(ticks, []float64{10, 15, 20, 25}) {
		t.Errorf("specNiceChartBounds(8,26,false) = (%v,%v,%v), want (8,26,[10 15 20 25])", lo, hi, ticks)
	}
	lineD := core.NewDrawing(nil)
	lineEl := flowfile.Element{
		Kind: "chart",
		Attrs: map[string]string{
			"type": "line",
			"data": "Month,Value\nJan,8\nFeb,14\nMar,26\nApr,19",
		},
	}
	pDark := exportUIPalette(true)
	drawExportChart(lineD, lineEl, 0, 0, 300, 160, 0, 0, 0, 0, false, pDark, true, primitiveEnv{Dark: true, Palette: pDark})
	lineSVG := DrawingToSVG(lineD, 300, 160, nil)
	for _, banned := range []string{">0</text>", ">5</text>", ">30</text>"} {
		if strings.Contains(lineSVG, banned) {
			t.Errorf("line chart [8..26] emitted out-of-domain Y-axis tick %q:\n%s", banned, lineSVG)
		}
	}
	for _, want := range []string{">10</text>", ">15</text>", ">20</text>", ">25</text>"} {
		if !strings.Contains(lineSVG, want) {
			t.Errorf("line chart [8..26] missing nice tick %q", want)
		}
	}
	lo2, hi2, ticks2 := specNiceChartBounds(12, 24, false)
	if lo2 != 12 || hi2 != 24 || !slices.Equal(ticks2, []float64{12, 14, 16, 18, 20, 22, 24}) {
		t.Errorf("specNiceChartBounds(12,24,false) = (%v,%v,%v), want (12,24,[12 14 16 18 20 22 24])", lo2, hi2, ticks2)
	}

	// 2. Bar chart matches nsgo base/plot exact extent + d3 linearTicks (no jump to 40 for max 31).
	bLo, bHi, bTicks := specNiceChartBounds(0, 31, true)
	if bLo != 0 || bHi != 31 || !slices.Equal(bTicks, []float64{0, 10, 20, 30}) {
		t.Errorf("specNiceChartBounds(0,31,true) = (%v,%v,%v), want (0,31,[0 10 20 30])", bLo, bHi, bTicks)
	}
	barD := core.NewDrawing(nil)
	barEl := flowfile.Element{
		Kind: "chart",
		Attrs: map[string]string{
			"type": "bar",
			"data": "Cat,Val\nA,18\nB,31\nC,16",
		},
	}
	drawExportChart(barD, barEl, 0, 0, 300, 160, 0, 0, 0, 0, false, pDark, true, primitiveEnv{Dark: true, Palette: pDark})
	barSVG := DrawingToSVG(barD, 300, 160, nil)
	if strings.Contains(barSVG, ">40</text>") || !strings.Contains(barSVG, ">30</text>") {
		t.Errorf("bar chart max 31 should show 0..30 ticks, not 40:\n%s", barSVG)
	}
	bLo2, bHi2, bTicks2 := specNiceChartBounds(0, 25, true)
	if bLo2 != 0 || bHi2 != 25 || !slices.Equal(bTicks2, []float64{0, 5, 10, 15, 20, 25}) {
		t.Errorf("specNiceChartBounds(0,25,true) = (%v,%v,%v), want (0,25,[0 5 10 15 20 25])", bLo2, bHi2, bTicks2)
	}

	// 3. Dark-mode donut uses active card/surface background separator color (not #000000) at 1.5pt width.
	cardBG := core.RGB(0x1e2430)
	donutD := core.NewDrawing(nil)
	donutEl := flowfile.Element{
		Kind: "chart",
		Attrs: map[string]string{
			"type": "donut",
			"data": "Slice,Val\nDirect,40\nOrganic,35\nPaid,25",
		},
	}
	drawExportChart(donutD, donutEl, 0, 0, 200, 200, 0, 0, 0, 0, false, pDark, true, primitiveEnv{Dark: true, Palette: pDark, SurfaceBG: cardBG})
	donutSVG := DrawingToSVG(donutD, 200, 200, nil)
	if strings.Contains(donutSVG, `stroke="#000000"`) {
		t.Errorf("dark-mode donut used #000000 separator stroke:\n%s", donutSVG)
	}
	if !strings.Contains(donutSVG, `stroke="#1e2430"`) || !strings.Contains(donutSVG, `stroke-width="1.5"`) {
		t.Errorf("dark-mode donut missing active card background separator stroke (#1e2430, 1.5pt):\n%s", donutSVG)
	}

	// 4. Horizontal slider with step emits step tick dots below track.
	sliderD := core.NewDrawing(nil)
	sliderEl := flowfile.Element{
		Kind:  "slider",
		Attrs: map[string]string{"label": "Brightness", "min": "0", "max": "100", "step": "20", "value": "60"},
	}
	drawExportSlider(sliderD, sliderEl, "", 0, 0, 240, 44, exportUIPalette(false), primitiveEnv{})
	tickEllipses := 0
	for _, op := range sliderD.Ops {
		if op.Kind == core.DrawEllipse && op.R == 1 && op.RY == 1 {
			tickEllipses++
		}
	}
	if tickEllipses != 6 {
		t.Errorf("horizontal stepped slider (0..100 step 20) emitted %d tick dots, want 6", tickEllipses)
	}
}

func TestPDFMonoWeightRootRoundClipAndTightBubbleWrap(t *testing.T) {
	// 1. font-mono resolves to distinct regular/bold/bold-italic TrueType subset roles.
	monoMed, _, ok := resolvePDFTTFGlyph('A', true, false, false)
	if !ok || !strings.Contains(monoMed.psName, "CourierNew") || monoMed.weightClass >= 600 {
		t.Errorf("mono medium face = %+v (ok=%v), want regular CourierNew face", monoMed, ok)
	}
	monoBold, _, ok := resolvePDFTTFGlyph('A', true, true, false)
	if !ok || !strings.Contains(monoBold.psName, "CourierNew") || monoBold.weightClass < 600 {
		t.Errorf("mono bold face = %+v (ok=%v), want bold CourierNew face", monoBold, ok)
	}
	monoBoldItalic, _, ok := resolvePDFTTFGlyph('A', true, true, true)
	if !ok || !strings.Contains(monoBoldItalic.psName, "CourierNew") || monoBoldItalic.weightClass < 600 || monoBoldItalic.italicAngle == 0 {
		t.Errorf("mono bold italic face = %+v (ok=%v), want bold italic CourierNew face", monoBoldItalic, ok)
	}

	// Verify Type0 CourierNew-Bold embedding in generated PDF output.
	monoD := core.NewDrawing(nil)
	monoD.SetFillColor(core.RGB(0x111111)).FillText("BOLD MONO", 10, 10, core.Font{Family: core.FontMonospace, Size: 14, Weight: core.FontWeightBold})
	monoPDF, err := DrawingToPDF(monoD, 200, 60, nil)
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, monoPDF)
	monoObjs := parsePDFObjects(t, monoPDF)
	monoText, _ := extractDecodedPDFText(t, monoObjs)
	if !strings.Contains(monoText, "BOLD MONO") {
		t.Errorf("mono PDF decoded text = %q, want BOLD MONO", monoText)
	}
	hasBoldCourier := false
	for _, obj := range monoObjs {
		if strings.Contains(obj.dict, "/Subtype /Type0") && strings.Contains(obj.dict, "CourierNewPS-BoldMT") {
			hasBoldCourier = true
		}
	}
	if !hasBoldCourier && !strings.Contains(string(monoPDF), "2 Tr\n") {
		t.Errorf("mono bold PDF missing CourierNewPS-BoldMT Type0 font or synthBold stroke")
	}

	// 2. Outer rounded window clip emitted only when root screen has rounded-*.
	roundedLayout := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-slate-900 rounded-[40px]"}}}},
		size:         core.Size{Width: 390, Height: 844},
		els: []placed{
			{
				path: "0.0", parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"class": "bg-emerald-500"}},
				bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 390, Height: 844}},
			},
		},
	}
	_, _, _, rBG, _, _, _, _ := buildLaidOutDrawing(roundedLayout, "", nil, nil, true, assets{}, "en", false)
	if rBG != core.Transparent {
		t.Errorf("rounded root screen returned opaque outer bg %08x, want transparent", rBG)
	}
	roundedSVG := drawingFromLaidOutToSVG(roundedLayout, "", nil, nil, true, assets{}, "en")
	assertValidXML(t, roundedSVG)
	if !strings.Contains(roundedSVG, `<clipPath`) || !strings.Contains(roundedSVG, `rx="40" ry="40"`) {
		t.Errorf("rounded root screen missing outer rx=40 ry=40 clipPath:\n%s", roundedSVG)
	}

	squareLayout := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-slate-900"}}}},
		size:         core.Size{Width: 390, Height: 844},
		els: []placed{
			{
				path: "0.0", parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"class": "bg-emerald-500"}},
				bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 390, Height: 844}},
			},
		},
	}
	squareSVG := drawingFromLaidOutToSVG(squareLayout, "", nil, nil, true, assets{}, "en")
	if strings.Contains(squareSVG, `<clipPath`) {
		t.Errorf("square root screen should not emit an outer clipPath:\n%s", squareSVG)
	}

	// 3. Tight text bubble without +1.5 slack and accounting for left/right borders wraps accurately.
	bubbleText := "hello, my sample note is ready"
	font := core.Font{Size: 14}
	// Choose bubble width just below the width of "hello, my sample" + 24px padding + 2px borders
	// so old +1.5 slack / missing border subtraction would fail to wrap cleanly.
	line1W := measureExportTextWidth("hello, my sample", font)
	bw := float32(line1W - 0.5 + 24 + 2)
	bubbleLayout := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-white"}}}},
		size:         core.Size{Width: 320, Height: 120},
		els: []placed{
			{
				path: "0.0", parent: -1,
				el: flowfile.Element{
					Kind:  "text",
					Text:  bubbleText,
					Attrs: map[string]string{"class": "text-[14px] px-3 py-2 border border-emerald-500 text-black"},
				},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 16}, Size: core.Size{Width: core.Points(bw), Height: 80}},
			},
		},
	}
	bd, _, _, _, _, _, _, _ := buildLaidOutDrawing(bubbleLayout, "", nil, nil, false, assets{}, "en", false)
	var drawnLines []string
	for _, op := range bd.Ops {
		if op.Kind == core.DrawFillText {
			drawnLines = append(drawnLines, op.Text)
		}
	}
	if len(drawnLines) < 3 {
		t.Errorf("expected tight bordered bubble to wrap into 3 lines, got %d: %q", len(drawnLines), drawnLines)
	}

	// 4. Real CoreText OnTextLayout lines take precedence verbatim over fallback wrapping.
	ctLines := []core.TextLine{
		{Text: "This is a longer sample", Start: 0, End: 23, Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 0}, Size: core.Size{Width: 180, Height: 20}}},
		{Text: "message that wraps onto", Start: 24, End: 47, Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 20}, Size: core.Size{Width: 186, Height: 20}}},
		{Text: "three clean lines.", Start: 48, End: 66, Bounds: core.Bounds{Origin: core.Point{X: 0, Y: 40}, Size: core.Size{Width: 132, Height: 20}}},
	}
	ctLayout := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-white"}}}},
		size:         core.Size{Width: 320, Height: 120},
		els: []placed{
			{
				path: "0.0", parent: -1,
				el: flowfile.Element{
					Kind:  "text",
					Text:  "This is a longer sample message that wraps onto three clean lines.",
					Attrs: map[string]string{"class": "text-[16px] font-medium text-black"},
				},
				bounds: core.Bounds{Origin: core.Point{X: 16, Y: 16}, Size: core.Size{Width: 236, Height: 60}},
				lines:  ctLines,
			},
		},
	}
	ctDraw, _, _, _, _, _, _, _ := buildLaidOutDrawing(ctLayout, "", nil, nil, false, assets{}, "en", false)
	var userLines []string
	for _, op := range ctDraw.Ops {
		if op.Kind == core.DrawFillText {
			userLines = append(userLines, op.Text)
		}
	}
	wantUserLines := []string{
		"This is a longer sample",
		"message that wraps onto",
		"three clean lines.",
	}
	if !slices.Equal(userLines, wantUserLines) {
		t.Errorf("OnTextLayout user bubble lines = %q, want %q", userLines, wantUserLines)
	}
}

func TestShadowSpreadCasterAndTranslucentPDFPunchout(t *testing.T) {
	// 1. Opaque button with shadow-lg shadow-[#1db1b7]/50 emits spread-shrunk caster rects
	// beneath the full-size opaque rect so cyan glow density matches live CALayer/NSShadow.
	l := laidOut{
		layoutTarget: layoutTarget{file: flowfile.File{Screens: []flowfile.Screen{{Class: "bg-[#0a0d12]"}}}},
		size:         core.Size{Width: 160, Height: 120},
		els: []placed{
			{
				path: "0.0", parent: -1,
				el:     flowfile.Element{Kind: "box", Attrs: map[string]string{"name": "Pause", "class": "rounded-full bg-[#1db1b7] shadow-lg shadow-[#1db1b7]/50"}},
				bounds: core.Bounds{Origin: core.Point{X: 58, Y: 38}, Size: core.Size{Width: 44, Height: 44}},
			},
		},
	}
	svg := drawingFromLaidOutToSVG(l, "", nil, nil, true, assets{}, "en")
	assertValidXML(t, svg)
	if !strings.Contains(svg, `width="38"`) || !strings.Contains(svg, `height="38"`) {
		t.Errorf("expected spread=-3 shadow caster rect (38x38) for 44x44 shadow-lg button:\n%s", svg)
	}
	if !strings.Contains(svg, `width="44"`) || !strings.Contains(svg, `height="44"`) {
		t.Errorf("expected full-size 44x44 opaque button rect drawn over shadow caster:\n%s", svg)
	}

	// 2. Translucent fill with shadow in PDF punches out the card interior via even-odd clip (W* n)
	// so black shadow rings do not darken frosted glass backdrops inside the card.
	d := core.NewDrawing(nil)
	d.BeginPath().RoundRect(46, 46, 225.5, 82, 16)
	d.SetShadow(core.RGBA(0x000000, 0.10), 0, 8, 10)
	d.SetFillColor(core.RGBA(0xffffff, 0.15))
	d.Fill()
	d.SetShadow(0, 0, 0, 0)
	bg := core.RGB(0xf8fafc)
	pdf, err := DrawingToPDF(d, 320, 200, &bg)
	if err != nil {
		t.Fatalf("DrawingToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)
	if !bytes.Contains(pdf, []byte("W* n\n")) {
		t.Errorf("expected translucent shadowed fill in PDF to emit even-odd interior punch-out clip (W* n)")
	}
}
