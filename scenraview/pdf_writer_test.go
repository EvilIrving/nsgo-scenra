package scenraview

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
)

func verifyPDFXref(t *testing.T, data []byte) {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.4\n")) {
		t.Fatalf("PDF missing %%PDF-1.4 header")
	}
	if !bytes.Contains(data, []byte("xref\n")) {
		t.Fatalf("PDF missing xref table")
	}
	if !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		t.Fatalf("PDF missing %%%%EOF trailer")
	}
	reStart := regexp.MustCompile(`startxref\n(\d+)\n%%EOF`)
	m := reStart.FindSubmatch(data)
	if m == nil {
		t.Fatalf("PDF missing valid startxref offset")
	}
	xrefPos, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatalf("invalid startxref %q: %v", m[1], err)
	}
	if xrefPos <= 0 || xrefPos >= len(data) || !bytes.HasPrefix(data[xrefPos:], []byte("xref\n")) {
		t.Fatalf("startxref offset %d does not point to xref table", xrefPos)
	}
	lines := strings.Split(string(data[xrefPos:]), "\n")
	if len(lines) < 4 {
		t.Fatalf("xref table too short")
	}
	hdr := strings.Fields(lines[1])
	if len(hdr) != 2 || hdr[0] != "0" {
		t.Fatalf("unexpected xref subsection header: %q", lines[1])
	}
	count, err := strconv.Atoi(hdr[1])
	if err != nil || count < 2 {
		t.Fatalf("invalid xref object count: %q", hdr[1])
	}
	for id := 1; id < count; id++ {
		line := lines[2+id]
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "n" {
			t.Fatalf("unexpected xref entry for obj %d: %q", id, line)
		}
		off, err := strconv.Atoi(fields[0])
		if err != nil || off <= 0 || off >= len(data) {
			t.Fatalf("invalid xref byte offset for obj %d: %q", id, line)
		}
		want := strconv.Itoa(id) + " 0 obj\n"
		if !bytes.HasPrefix(data[off:], []byte(want)) {
			got := string(data[off:min(len(data), off+20)])
			t.Fatalf("xref offset %d for obj %d points to %q, want prefix %q", off, id, got, want)
		}
	}
}

type parsedPDFObj struct {
	dict   string
	stream []byte
}

func parsePDFObjects(t *testing.T, data []byte) map[int]parsedPDFObj {
	t.Helper()
	reStart := regexp.MustCompile(`startxref\n(\d+)\n%%EOF`)
	m := reStart.FindSubmatch(data)
	if m == nil {
		t.Fatalf("missing startxref")
	}
	xrefPos, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatalf("bad startxref: %v", err)
	}
	lines := strings.Split(string(data[xrefPos:]), "\n")
	hdr := strings.Fields(lines[1])
	count, err := strconv.Atoi(hdr[1])
	if err != nil {
		t.Fatalf("bad xref count: %v", err)
	}
	reLen := regexp.MustCompile(`/Length\s+(\d+)`)
	objs := make(map[int]parsedPDFObj, count-1)
	for id := 1; id < count; id++ {
		off, err := strconv.Atoi(strings.Fields(lines[2+id])[0])
		if err != nil {
			t.Fatalf("bad offset for obj %d: %v", id, err)
		}
		prefix := strconv.Itoa(id) + " 0 obj\n"
		if !bytes.HasPrefix(data[off:], []byte(prefix)) {
			t.Fatalf("obj %d prefix mismatch", id)
		}
		body := data[off+len(prefix):]
		endIdx := bytes.Index(body, []byte("\nendobj"))
		stIdx := bytes.Index(body, []byte("\nstream\n"))
		if stIdx >= 0 && (endIdx < 0 || stIdx < endIdx) {
			dict := string(body[:stIdx])
			lm := reLen.FindStringSubmatch(dict)
			if lm == nil {
				t.Fatalf("stream obj %d missing /Length", id)
			}
			sLen, err := strconv.Atoi(lm[1])
			if err != nil {
				t.Fatalf("stream obj %d bad /Length: %v", id, err)
			}
			sStart := stIdx + len("\nstream\n")
			if sStart+sLen > len(body) {
				t.Fatalf("stream obj %d truncated", id)
			}
			objs[id] = parsedPDFObj{dict: dict, stream: body[sStart : sStart+sLen]}
		} else {
			if endIdx < 0 {
				t.Fatalf("obj %d missing endobj", id)
			}
			objs[id] = parsedPDFObj{dict: string(body[:endIdx])}
		}
	}
	return objs
}

func inflateBytes(t *testing.T, compressed []byte) []byte {
	t.Helper()
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatalf("zlib.NewReader: %v", err)
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("zlib read: %v", err)
	}
	return out
}

func parseToUnicodeCMap(t *testing.T, cmap string) map[uint16]string {
	t.Helper()
	rePair := regexp.MustCompile(`<([0-9A-Fa-f]{4})>\s*<([0-9A-Fa-f]+)>`)
	out := map[uint16]string{}
	inBF := false
	for _, line := range strings.Split(cmap, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, "beginbfchar") {
			inBF = true
			continue
		}
		if line == "endbfchar" {
			inBF = false
			continue
		}
		if !inBF {
			continue
		}
		m := rePair.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("unexpected bfchar line: %q", line)
		}
		cidVal, err := strconv.ParseUint(m[1], 16, 16)
		if err != nil {
			t.Fatalf("bad cid hex %q: %v", m[1], err)
		}
		raw, err := hex.DecodeString(m[2])
		if err != nil || len(raw)%2 != 0 {
			t.Fatalf("bad utf16be hex %q: %v", m[2], err)
		}
		u16 := make([]uint16, len(raw)/2)
		for i := range u16 {
			u16[i] = binary.BigEndian.Uint16(raw[i*2 : i*2+2])
		}
		out[uint16(cidVal)] = string(utf16.Decode(u16))
	}
	return out
}

func verifyEmbeddedTTFSubset(t *testing.T, raw []byte, wantLen1 int) (numGlyphs uint16, tabs map[string]pdfTTFTab) {
	t.Helper()
	if len(raw) != wantLen1 {
		t.Fatalf("FontFile2 uncompressed len=%d, want /Length1=%d", len(raw), wantLen1)
	}
	if len(raw) < 12 || binary.BigEndian.Uint32(raw[0:4]) != 0x00010000 {
		t.Fatalf("invalid subset TTF sfntVersion")
	}
	if len(raw)%4 != 0 {
		t.Fatalf("subset TTF length %d is not 4-byte aligned", len(raw))
	}
	numTables := int(binary.BigEndian.Uint16(raw[4:6]))
	tabs = make(map[string]pdfTTFTab, numTables)
	prevTag := ""
	for i := range numTables {
		rec := 12 + i*16
		tag := string(raw[rec : rec+4])
		if prevTag != "" && tag <= prevTag {
			t.Fatalf("TTF table directory not strictly sorted: %q after %q", tag, prevTag)
		}
		prevTag = tag
		cs := binary.BigEndian.Uint32(raw[rec+4 : rec+8])
		off := binary.BigEndian.Uint32(raw[rec+8 : rec+12])
		ln := binary.BigEndian.Uint32(raw[rec+12 : rec+16])
		if uint64(off)+uint64(ln) > uint64(len(raw)) {
			t.Fatalf("table %q exceeds TTF bounds", tag)
		}
		tabData := raw[off : off+ln]
		if tag == "head" {
			// head checksum excludes checkSumAdjustment field.
			zeroed := make([]byte, len(tabData))
			copy(zeroed, tabData)
			binary.BigEndian.PutUint32(zeroed[8:12], 0)
			if got := ttfCalcChecksum(zeroed); got != cs {
				t.Fatalf("head checksum mismatch: got 0x%08x want 0x%08x", got, cs)
			}
		} else if got := ttfCalcChecksum(tabData); got != cs {
			t.Fatalf("table %q checksum mismatch: got 0x%08x want 0x%08x", tag, got, cs)
		}
		tabs[tag] = pdfTTFTab{off: off, len: ln}
	}
	if total := ttfCalcChecksum(raw); total != 0xB1B0AFBA {
		t.Fatalf("subset TTF whole-file checksum=0x%08x, want 0xB1B0AFBA", total)
	}
	for _, req := range []string{"cmap", "glyf", "head", "hhea", "hmtx", "loca", "maxp", "name", "post"} {
		if _, ok := tabs[req]; !ok {
			t.Fatalf("subset TTF missing required table %q", req)
		}
	}
	numGlyphs = binary.BigEndian.Uint16(raw[tabs["maxp"].off+4 : tabs["maxp"].off+6])
	hheaNumHMet := binary.BigEndian.Uint16(raw[tabs["hhea"].off+34 : tabs["hhea"].off+36])
	if hheaNumHMet != numGlyphs {
		t.Fatalf("hhea.numberOfHMetrics=%d, want %d", hheaNumHMet, numGlyphs)
	}
	if tabs["hmtx"].len != uint32(numGlyphs)*4 {
		t.Fatalf("hmtx len=%d, want %d", tabs["hmtx"].len, uint32(numGlyphs)*4)
	}
	if tabs["loca"].len != uint32(numGlyphs+1)*4 {
		t.Fatalf("loca len=%d, want %d", tabs["loca"].len, uint32(numGlyphs+1)*4)
	}
	if idxFmt := binary.BigEndian.Uint16(raw[tabs["head"].off+50 : tabs["head"].off+52]); idxFmt != 1 {
		t.Fatalf("head.indexToLocFormat=%d, want 1", idxFmt)
	}
	if postVer := binary.BigEndian.Uint32(raw[tabs["post"].off : tabs["post"].off+4]); postVer != 0x00030000 {
		t.Fatalf("post version=0x%08x, want 0x00030000", postVer)
	}
	// Verify every glyph in glyf has stripped instructions and valid composite component GIDs.
	glyfOff := tabs["glyf"].off
	locaOff := tabs["loca"].off
	for g := range numGlyphs {
		s := binary.BigEndian.Uint32(raw[locaOff+uint32(g)*4 : locaOff+uint32(g)*4+4])
		e := binary.BigEndian.Uint32(raw[locaOff+uint32(g+1)*4 : locaOff+uint32(g+1)*4+4])
		if e < s || glyfOff+e > uint32(len(raw)) {
			t.Fatalf("invalid loca range for glyph %d: %d..%d", g, s, e)
		}
		if s == e {
			continue
		}
		gData := raw[glyfOff+s : glyfOff+e]
		nc := int16(binary.BigEndian.Uint16(gData[0:2]))
		if nc > 0 {
			instOff := 10 + int(nc)*2
			if instLen := binary.BigEndian.Uint16(gData[instOff : instOff+2]); instLen != 0 {
				t.Fatalf("simple glyph %d still has %d bytes of instructions", g, instLen)
			}
		} else if nc < 0 {
			pos := 10
			for {
				flags := binary.BigEndian.Uint16(gData[pos : pos+2])
				compGID := binary.BigEndian.Uint16(gData[pos+2 : pos+4])
				if flags&ttfCompInstructions != 0 {
					t.Fatalf("composite glyph %d kept WE_HAVE_INSTRUCTIONS flag", g)
				}
				if compGID >= numGlyphs {
					t.Fatalf("composite glyph %d references out-of-range component GID %d (numGlyphs=%d)", g, compGID, numGlyphs)
				}
				pos += 4
				if flags&ttfCompArgWords != 0 {
					pos += 4
				} else {
					pos += 2
				}
				switch {
				case flags&ttfCompHaveScale != 0:
					pos += 2
				case flags&ttfCompHaveXYScale != 0:
					pos += 4
				case flags&ttfCompHaveTwoByTwo != 0:
					pos += 8
				}
				if flags&ttfCompMore == 0 {
					break
				}
			}
		}
	}
	return numGlyphs, tabs
}

func extractDecodedPDFText(t *testing.T, objs map[int]parsedPDFObj) (string, map[string]bool) {
	t.Helper()
	reFontMap := regexp.MustCompile(`/(F\d+)\s+(\d+)\s+0\s+R`)
	reRef := func(dict, key string) int {
		re := regexp.MustCompile(`/` + key + `\s+\[?\s*(\d+)\s+0\s+R`)
		m := re.FindStringSubmatch(dict)
		if m == nil {
			t.Fatalf("dict missing /%s reference: %s", key, dict)
		}
		id, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("bad /%s ref: %v", key, err)
		}
		return id
	}
	reLen1 := regexp.MustCompile(`/Length1\s+(\d+)`)
	reOp := regexp.MustCompile(`/(F\d+)\s+[0-9.]+\s+Tf|<([0-9A-Fa-f]+)>\s+Tj`)

	var decoded strings.Builder
	seenFonts := map[string]bool{}
	verifiedTTF := map[int]bool{}
	for _, obj := range objs {
		if !strings.Contains(obj.dict, "/Type /Page ") {
			continue
		}
		resFonts := map[string]map[uint16]string{}
		if fIdx := strings.Index(obj.dict, "/Font <<"); fIdx >= 0 {
			rest := obj.dict[fIdx+len("/Font <<"):]
			if end := strings.Index(rest, ">>"); end >= 0 {
				for _, fm := range reFontMap.FindAllStringSubmatch(rest[:end], -1) {
					fName := fm[1]
					fID, _ := strconv.Atoi(fm[2])
					fObj := objs[fID]
					if !strings.Contains(fObj.dict, "/Subtype /Type0") {
						continue
					}
					seenFonts[fName] = true
					tuID := reRef(fObj.dict, "ToUnicode")
					cmapBytes := inflateBytes(t, objs[tuID].stream)
					resFonts[fName] = parseToUnicodeCMap(t, string(cmapBytes))

					cidID := reRef(fObj.dict, "DescendantFonts")
					cidDict := objs[cidID].dict
					descID := reRef(cidDict, "FontDescriptor")
					ffID := reRef(objs[descID].dict, "FontFile2")
					if !verifiedTTF[ffID] {
						lm := reLen1.FindStringSubmatch(objs[ffID].dict)
						if lm == nil {
							t.Fatalf("FontFile2 obj %d missing /Length1", ffID)
						}
						len1, _ := strconv.Atoi(lm[1])
						rawTTF := inflateBytes(t, objs[ffID].stream)
						verifyEmbeddedTTFSubset(t, rawTTF, len1)
						verifiedTTF[ffID] = true
					}
				}
			}
		}
		contID := reRef(obj.dict, "Contents")
		content := string(objs[contID].stream)
		curFont := ""
		for _, m := range reOp.FindAllStringSubmatch(content, -1) {
			if m[1] != "" {
				curFont = m[1]
				continue
			}
			cmap := resFonts[curFont]
			if cmap == nil {
				t.Fatalf("content stream emitted hex Tj for unknown font %q", curFont)
			}
			hexStr := m[2]
			for i := 0; i+4 <= len(hexStr); i += 4 {
				cidVal, err := strconv.ParseUint(hexStr[i:i+4], 16, 16)
				if err != nil {
					t.Fatalf("bad CID hex %q: %v", hexStr[i:i+4], err)
				}
				txt, ok := cmap[uint16(cidVal)]
				if !ok {
					t.Fatalf("font %s /ToUnicode missing CID 0x%04X", curFont, cidVal)
				}
				decoded.WriteString(txt)
			}
		}
		decoded.WriteByte('\n')
	}
	return decoded.String(), seenFonts
}

func TestPagesToPDFAndEmbeddedPNG(t *testing.T) {
	var pngBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 60), G: uint8(y * 60), B: 200, A: uint8(120 + x*40)})
		}
	}
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	d1 := core.NewDrawing(nil)
	d1.BeginPath()
	d1.RoundRect(16, 20, 140, 60, 8)
	d1.SetAlpha(0.85)
	d1.SetFillColor(core.RGB(0x2563eb))
	d1.Fill()
	d1.SetStrokeColor(core.RGB(0x111827))
	d1.SetLineWidth(1.5)
	d1.SetLineDash(5, 3)
	d1.Stroke()
	d1.SetLineDash()
	d1.SetAlpha(1)
	d1.SetFillColor(core.RGB(0xffffff))
	d1.FillText("Page 1 (vector)", 28, 54, core.Font{Size: 12, Weight: core.FontWeightBold})
	d1.DrawImageIn(core.ImageSource{Data: pngBuf.Bytes()}, 170, 20, 40, 40)

	d2 := core.NewDrawing(nil)
	d2.Save()
	d2.BeginPath()
	d2.Rect(20, 20, 100, 100)
	d2.Clip()
	d2.BeginPath()
	d2.Ellipse(70, 70, 45, 35)
	d2.SetFillColor(core.RGB(0x16a34a))
	d2.Fill()
	d2.Restore()
	d2.SetFillColor(core.RGB(0x111827))
	d2.FillText("Page 2 shared", 28, 130, core.Font{Size: 12, Weight: core.FontWeightBold})

	bg := core.RGB(0xffffff)
	pdf, err := PagesToPDF([]PDFPage{
		{Width: 320, Height: 200, Drawing: d1, Background: &bg},
		{Width: 240, Height: 160, Drawing: d2, Background: &bg},
	})
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, pdf)

	text := string(pdf)
	for _, want := range []string{
		"/Count 2",
		"/Subtype /Image",
		"/Filter /FlateDecode",
		"/SMask ",
		"/ExtGState",
		"/Subtype /Type0",
		"/Subtype /CIDFontType2",
		"/Encoding /Identity-H",
		"/FontFile2 ",
		"/CIDToGIDMap /Identity",
		"/ToUnicode ",
		"[5 3] 0 d",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF missing expected content %q", want)
		}
	}
	objs := parsePDFObjects(t, pdf)
	decoded, _ := extractDecodedPDFText(t, objs)
	for _, want := range []string{"Page 1 (vector)", "Page 2 shared"} {
		if !strings.Contains(decoded, want) {
			t.Errorf("decoded Type0 text missing %q; got %q", want, decoded)
		}
	}
	// Pages sharing the same bold face must share a single Type0 font object.
	type0Count := 0
	for _, obj := range objs {
		if strings.Contains(obj.dict, "/Subtype /Type0") {
			type0Count++
		}
	}
	if type0Count != 1 {
		t.Errorf("expected 1 shared Type0 font across 2 pages, got %d", type0Count)
	}
}

func TestRoutedFlowToPDF(t *testing.T) {
	g := RouteFlow(cyclicGestureFlow(), FlowRouteOptions{})
	pdf, err := RoutedFlowToPDF(g, false, testUIPalette(false))
	if err != nil {
		t.Fatal(err)
	}
	verifyPDFXref(t, pdf)
	if !bytes.Contains(pdf, []byte("/Count 1")) {
		t.Fatal("expected single-page PDF")
	}
	if !bytes.Contains(pdf, []byte("stream\n")) || !bytes.Contains(pdf, []byte("endstream")) {
		t.Fatal("expected non-empty content stream")
	}
}

func TestPDFType0UnicodeSubsetEmbedding(t *testing.T) {
	if len(pdfFacesForRole(pdfRoleSans)) == 0 {
		t.Skip("no static TrueType font available on host")
	}

	d := core.NewDrawing(nil)
	d.SetFillColor(core.RGB(0x111827))
	d.FillText("Search ⌘/", 20, 40, core.Font{Size: 14})
	d.FillText("Next → Done · 2026 — OK", 20, 68, core.Font{Size: 14})
	d.FillText("产品评审 静音 汇总 读音 /ˈfɪl.tɚ/", 20, 96, core.Font{Size: 14, Weight: core.FontWeightSemibold})
	d.FillText("mono_code() -> 42", 20, 124, core.Font{Size: 12, Family: core.FontMonospace})

	bg := core.RGB(0xffffff)
	pdf, err := DrawingToPDF(d, 460, 160, &bg)
	if err != nil {
		t.Fatalf("DrawingToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)

	s := string(pdf)
	for _, want := range []string{
		"/Subtype /Type0",
		"/Subtype /CIDFontType2",
		"/Encoding /Identity-H",
		"/FontFile2 ",
		"/CIDToGIDMap /Identity",
		"/ToUnicode ",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("PDF missing expected Type0 fragment %q", want)
		}
	}
	for _, forbidden := range []string{"/ActualText", "(?) Tj"} {
		if strings.Contains(s, forbidden) {
			t.Errorf("PDF emitted legacy fragment %q", forbidden)
		}
	}

	objs := parsePDFObjects(t, pdf)
	decoded, seenFonts := extractDecodedPDFText(t, objs)
	if len(seenFonts) == 0 {
		t.Fatalf("no Type0 fonts found in PDF page resources")
	}
	for _, want := range []string{
		"Search ⌘/",
		"Next → Done · 2026 — OK",
		"产品评审",
		"静音",
		"汇总",
		"读音",
		"ˈfɪl.tɚ",
		"mono_code()",
		"⌘",
		"→",
		"ˈ",
		"ɚ",
		"品",
		"汇",
		"读",
	} {
		if !strings.Contains(decoded, want) {
			t.Errorf("decompressed /ToUnicode CMap text missing %q; got %q", want, decoded)
		}
	}

	// Verify bold CJK uses synthetic bold (2 Tr) when backed by a weightClass < 600 face.
	if strings.Contains(s, "/BaseFont /") && !strings.Contains(s, "2 Tr\n") {
		if boldFaces := pdfFacesForRole(pdfRoleSansBold); len(boldFaces) > 0 {
			for _, f := range boldFaces {
				if f.lookupGID('品') != 0 {
					if f.weightClass < 600 {
						t.Errorf("expected 2 Tr synthetic bold for weightClass=%d face %s", f.weightClass, f.psName)
					}
					break
				}
			}
		}
	}

	// Verify surrogate pairs (> U+FFFF) encode cleanly in /ToUnicode and cmap format 12.
	astralMap := map[uint16]rune{1: 'A', 2: 0x1F600}
	astralCMap := string(buildPDFToUnicodeCMap(astralMap))
	if !strings.Contains(astralCMap, "<0002> <D83DDE00>") {
		t.Errorf("ToUnicode CMap missing UTF-16BE surrogate pair for U+1F600:\n%s", astralCMap)
	}
	parsedAstral := parseToUnicodeCMap(t, astralCMap)
	if parsedAstral[2] != string(rune(0x1F600)) {
		t.Errorf("parsed astral ToUnicode entry = %q, want U+1F600", parsedAstral[2])
	}
	ttfCMAP := buildMinimalTTFCMAP(astralMap)
	if binary.BigEndian.Uint16(ttfCMAP[2:4]) != 2 {
		t.Errorf("expected format 4 + format 12 cmap subtables for astral rune")
	}
	f12Off := binary.BigEndian.Uint32(ttfCMAP[16:20])
	if fmtID := binary.BigEndian.Uint16(ttfCMAP[f12Off : f12Off+2]); fmtID != 12 {
		t.Errorf("expected cmap format 12 subtable, got %d", fmtID)
	}
}

func TestPDFShadingGradients(t *testing.T) {
	d := core.NewDrawing(nil)
	d.BeginPath().Rect(0, 0, 200, 120)
	d.SetFillGradient(core.CanvasLinear(0, 0, 200, 120,
		core.GradientStop{Offset: 0, Color: core.RGB(0x2563eb)},
		core.GradientStop{Offset: 0.5, Color: core.RGB(0x8b5cf6)},
		core.GradientStop{Offset: 1, Color: core.RGB(0xec4899)},
	))
	d.Fill()

	d.Save()
	d.Translate(100, 60)
	d.Scale(90, 50)
	d.BeginPath().Rect(-1, -1, 2, 2)
	d.SetFillGradient(core.CanvasRadial(0, 0, 0, 0, 0, 1,
		core.GradientStop{Offset: 0, Color: core.RGBA(0xc4f82a, 0.45)},
		core.GradientStop{Offset: 1, Color: core.RGBA(0xc4f82a, 0)},
	))
	d.Fill()
	d.Restore()

	bg := core.RGB(0x0f172a)
	pdf, err := DrawingToPDF(d, 200, 120, &bg)
	if err != nil {
		t.Fatalf("DrawingToPDF failed: %v", err)
	}
	verifyPDFXref(t, pdf)
	s := string(pdf)
	for _, want := range []string{
		"/ShadingType 2",
		"/ShadingType 3",
		"/FunctionType 3",
		"/BBox [0 0 ",
		"/Matrix [1 0 0 1 ",
		"/SMask << /S /Luminosity",
		"/Sh1 sh",
		"/Sh2 sh",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("PDF missing shading fragment %q", want)
		}
	}
}
