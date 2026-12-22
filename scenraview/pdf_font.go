package scenraview

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
)

// --- Text advance metrics for unmounted fallback, SVG rich runs, and PDF fallback ---

var helveticaWidths = [95]uint16{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}

var helveticaBoldWidths = [95]uint16{
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
	975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
	333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
	611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
}

func measureExportRuneWidth(r rune, font core.Font) float64 {
	size := float64(font.Size)
	if size <= 0 {
		size = 14
	}
	if font.Family == core.FontMonospace {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return size * 1.0
		}
		return size * 0.60
	}
	bold := font.Weight >= core.FontWeightSemibold
	if r >= 0x20 && r <= 0x7e {
		if bold {
			return float64(helveticaBoldWidths[r-0x20]) * size / 1000.0
		}
		return float64(helveticaWidths[r-0x20]) * size / 1000.0
	}
	if r == '\t' {
		return float64(helveticaWidths[0]) * 4 * size / 1000.0
	}
	if r == ' ' || r == '\u00a0' {
		return 0.278 * size
	}
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
		(r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xff60) {
		return size * 1.0
	}
	switch r {
	case '·', '°':
		return size * 0.278
	case '•':
		return size * 0.35
	case '‘', '’', 'ˈ', 'ˌ', 'ː':
		return size * 0.278
	case '“', '”', '′', '″':
		return size * 0.38
	case '–', '−', '±', '×', '÷', '≤', '≥', '≠', '≈', '✓', '✔', '✗', '✕':
		return size * 0.58
	case '—', '…':
		return size * 1.00
	case '⌘', '⌥', '⇧', '⌃', '⌫', '⏎', '⎋', '⇥', '→', '←', '↑', '↓', '↔', '↗', '↘', '↙', '↖':
		return size * 0.90
	}
	if r >= 0xa1 && r <= 0x02af {
		if bold {
			return size * 0.56
		}
		return size * 0.52
	}
	if face, gid, ok := resolvePDFTTFGlyph(r, false, bold, font.Italic); ok {
		return float64(face.advanceWidth(gid)) / face.upm * size
	}
	return size * 0.60
}

func measureExportTextWidth(s string, font core.Font) float64 {
	total := 0.0
	for _, r := range s {
		total += measureExportRuneWidth(r, font)
	}
	return total
}

// --- Pure-Go TrueType/TTC parser & CIDFontType2 (Type0 Identity-H) subsetter ---

type pdfTTFTab struct {
	off uint32
	len uint32
}

type pdfTTFFont struct {
	path         string
	psName       string
	subfamily    string
	weightClass  int
	isFixedPitch bool
	italicAngle  float64
	bbox         [4]int16
	ascender     int16
	descender    int16
	capHeight    int16
	data         []byte
	tables       map[string]pdfTTFTab
	upm          float64
	indexLong    bool
	numGlyphs    uint16
	numHMet      uint16
	cmapFmt      uint16
	cmapOff      uint32
	locaOff      uint32
	glyfOff      uint32
	hmtxOff      uint32
}

type pdfFontCandidate struct {
	path     string
	preferSC bool
}

type pdfFontRole uint8

const (
	pdfRoleSans pdfFontRole = iota
	pdfRoleSansBold
	pdfRoleSansItalic
	pdfRoleSansBoldItalic
	pdfRoleMono
	pdfRoleMonoBold
	pdfRoleMonoItalic
	pdfRoleMonoBoldItalic
)

// Arial Unicode.ttf is a static TrueType font covering ASCII, Latin-1, punctuation,
// Simplified Chinese, IPA, macOS shortcut keys, arrows, and UI symbols in one file.
// Bold and monospace roles prefer dedicated static faces and fall back to STHeiti SC
// Medium (for CJK bold) and Arial Unicode.ttf (for IPA, symbols, or missing runes).
var pdfRoleCandidates = [8][]pdfFontCandidate{
	pdfRoleSans: {
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/System/Library/Fonts/Supplemental/Arial.ttf", false},
		{"/System/Library/Fonts/STHeiti Light.ttc", true},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", false},
		{"/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf", false},
	},
	pdfRoleSansBold: {
		{"/System/Library/Fonts/Supplemental/Arial Bold.ttf", false},
		{"/System/Library/Fonts/STHeiti Medium.ttc", true},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf", false},
		{"/usr/share/fonts/truetype/noto/NotoSans-Bold.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf", false},
	},
	pdfRoleSansItalic: {
		{"/System/Library/Fonts/Supplemental/Arial Italic.ttf", false},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSans-Oblique.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationSans-Italic.ttf", false},
	},
	pdfRoleSansBoldItalic: {
		{"/System/Library/Fonts/Supplemental/Arial Bold Italic.ttf", false},
		{"/System/Library/Fonts/STHeiti Medium.ttc", true},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSans-BoldOblique.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationSans-BoldItalic.ttf", false},
	},
	pdfRoleMono: {
		{"/System/Library/Fonts/Supplemental/Courier New.ttf", false},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationMono-Regular.ttf", false},
	},
	pdfRoleMonoBold: {
		{"/System/Library/Fonts/Supplemental/Courier New Bold.ttf", false},
		{"/System/Library/Fonts/STHeiti Medium.ttc", true},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationMono-Bold.ttf", false},
	},
	pdfRoleMonoItalic: {
		{"/System/Library/Fonts/Supplemental/Courier New Italic.ttf", false},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Oblique.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationMono-Italic.ttf", false},
	},
	pdfRoleMonoBoldItalic: {
		{"/System/Library/Fonts/Supplemental/Courier New Bold Italic.ttf", false},
		{"/System/Library/Fonts/STHeiti Medium.ttc", true},
		{"/System/Library/Fonts/Supplemental/Arial Unicode.ttf", false},
		{"/Library/Fonts/Arial Unicode.ttf", false},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSansMono-BoldOblique.ttf", false},
		{"/usr/share/fonts/truetype/liberation/LiberationMono-BoldItalic.ttf", false},
	},
}

var (
	pdfTTFCacheMu  sync.Mutex
	pdfTTFByPath   = map[string]*pdfTTFFont{}
	pdfTTFOpenFail = map[string]bool{}
	pdfRoleLoaded  [8]bool
	pdfRoleFaces   [8][]*pdfTTFFont
)

func pdfSelectRole(mono, bold, italic bool) pdfFontRole {
	switch {
	case mono && bold && italic:
		return pdfRoleMonoBoldItalic
	case mono && bold:
		return pdfRoleMonoBold
	case mono && italic:
		return pdfRoleMonoItalic
	case mono:
		return pdfRoleMono
	case bold && italic:
		return pdfRoleSansBoldItalic
	case bold:
		return pdfRoleSansBold
	case italic:
		return pdfRoleSansItalic
	default:
		return pdfRoleSans
	}
}

func pdfFacesForRole(role pdfFontRole) []*pdfTTFFont {
	pdfTTFCacheMu.Lock()
	defer pdfTTFCacheMu.Unlock()
	if pdfRoleLoaded[role] {
		return pdfRoleFaces[role]
	}
	var loaded []*pdfTTFFont
	for _, cand := range pdfRoleCandidates[role] {
		key := cand.path
		if cand.preferSC {
			key += "|sc"
		}
		if f, ok := pdfTTFByPath[key]; ok {
			loaded = append(loaded, f)
			continue
		}
		if pdfTTFOpenFail[key] {
			continue
		}
		f, err := openPDFTTFFont(cand.path, cand.preferSC)
		if err != nil {
			pdfTTFOpenFail[key] = true
			continue
		}
		pdfTTFByPath[key] = f
		loaded = append(loaded, f)
	}
	pdfRoleFaces[role] = loaded
	pdfRoleLoaded[role] = true
	return loaded
}

func resolvePDFTTFGlyph(r rune, mono, bold, italic bool) (*pdfTTFFont, uint16, bool) {
	role := pdfSelectRole(mono, bold, italic)
	for _, f := range pdfFacesForRole(role) {
		if gid := f.lookupGID(r); gid != 0 {
			return f, gid, true
		}
	}
	return nil, 0, false
}

func ttcSelectFaceOffset(data []byte, preferSC bool) (uint32, error) {
	if len(data) < 16 {
		return 0, errors.New("invalid ttc header")
	}
	numFonts := binary.BigEndian.Uint32(data[8:12])
	if numFonts == 0 {
		return 0, errors.New("empty ttc")
	}
	firstOff := binary.BigEndian.Uint32(data[12:16])
	if !preferSC || numFonts == 1 {
		return firstOff, nil
	}
	for fi := uint32(0); fi < numFonts; fi++ {
		idxOff := 12 + int(fi)*4
		if idxOff+4 > len(data) {
			break
		}
		off := binary.BigEndian.Uint32(data[idxOff : idxOff+4])
		if ttfFaceContainsName(data, off, "SC") {
			return off, nil
		}
	}
	return firstOff, nil
}

func readTTFNameStrings(data []byte, sfntOff uint32) (family, subfamily, psName string) {
	if int(sfntOff)+12 > len(data) {
		return "", "", ""
	}
	numTables := int(binary.BigEndian.Uint16(data[sfntOff+4 : sfntOff+6]))
	recBase := int(sfntOff) + 12
	var nameOff, nameLen uint32
	for i := range numTables {
		off := recBase + i*16
		if off+16 > len(data) {
			return "", "", ""
		}
		if string(data[off:off+4]) == "name" {
			nameOff = binary.BigEndian.Uint32(data[off+8 : off+12])
			nameLen = binary.BigEndian.Uint32(data[off+12 : off+16])
			break
		}
	}
	if nameLen < 6 || uint64(nameOff)+uint64(nameLen) > uint64(len(data)) {
		return "", "", ""
	}
	count := int(binary.BigEndian.Uint16(data[nameOff+2 : nameOff+4]))
	strOff := nameOff + uint32(binary.BigEndian.Uint16(data[nameOff+4:nameOff+6]))
	var famPrio, subPrio, psPrio int
	for i := range count {
		nr := int(nameOff) + 6 + i*12
		if nr+12 > int(nameOff+nameLen) {
			break
		}
		pid := binary.BigEndian.Uint16(data[nr : nr+2])
		nid := binary.BigEndian.Uint16(data[nr+6 : nr+8])
		sl := binary.BigEndian.Uint16(data[nr+8 : nr+10])
		so := binary.BigEndian.Uint16(data[nr+10 : nr+12])
		if nid != 1 && nid != 2 && nid != 6 {
			continue
		}
		pos := int(strOff) + int(so)
		if pos+int(sl) > len(data) {
			continue
		}
		raw := data[pos : pos+int(sl)]
		var decoded string
		prio := 1
		if pid == 3 || pid == 0 {
			prio = 2
			u16 := make([]uint16, 0, len(raw)/2)
			for j := 0; j+1 < len(raw); j += 2 {
				u16 = append(u16, binary.BigEndian.Uint16(raw[j:j+2]))
			}
			decoded = string(utf16.Decode(u16))
		} else {
			decoded = string(raw)
		}
		if decoded == "" {
			continue
		}
		switch nid {
		case 1:
			if prio > famPrio {
				family, famPrio = decoded, prio
			}
		case 2:
			if prio > subPrio {
				subfamily, subPrio = decoded, prio
			}
		case 6:
			if prio > psPrio {
				psName, psPrio = decoded, prio
			}
		}
	}
	return family, subfamily, psName
}

func ttfFaceContainsName(data []byte, sfntOff uint32, substr string) bool {
	fam, _, ps := readTTFNameStrings(data, sfntOff)
	return strings.Contains(fam, substr) || strings.Contains(ps, substr)
}

func sanitizePDFPSName(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "EmbeddedTTF"
	}
	return b.String()
}

func openPDFTTFFont(path string, preferSC bool) (*pdfTTFFont, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 16 {
		return nil, errors.New("font too short")
	}
	var sfntOff uint32
	if string(data[0:4]) == "ttcf" {
		var ttcErr error
		sfntOff, ttcErr = ttcSelectFaceOffset(data, preferSC)
		if ttcErr != nil {
			return nil, ttcErr
		}
	}
	if int(sfntOff)+12 > len(data) {
		return nil, errors.New("truncated sfnt header")
	}
	sig := binary.BigEndian.Uint32(data[sfntOff : sfntOff+4])
	if sig != 0x00010000 && string(data[sfntOff:sfntOff+4]) != "true" {
		return nil, errors.New("not a TrueType glyf font")
	}
	numTables := int(binary.BigEndian.Uint16(data[sfntOff+4 : sfntOff+6]))
	tables := make(map[string]pdfTTFTab, numTables)
	recBase := int(sfntOff) + 12
	for i := range numTables {
		off := recBase + i*16
		if off+16 > len(data) {
			return nil, errors.New("truncated table directory")
		}
		tag := string(data[off : off+4])
		tables[tag] = pdfTTFTab{
			off: binary.BigEndian.Uint32(data[off+8 : off+12]),
			len: binary.BigEndian.Uint32(data[off+12 : off+16]),
		}
	}
	if _, isVar := tables["fvar"]; isVar {
		return nil, errors.New("variable fonts are not supported for static PDF embedding")
	}
	for _, req := range []string{"head", "hhea", "hmtx", "maxp", "loca", "glyf", "cmap"} {
		t, ok := tables[req]
		if !ok || uint64(t.off)+uint64(t.len) > uint64(len(data)) {
			return nil, fmt.Errorf("missing table %s", req)
		}
	}
	head := tables["head"]
	if head.len < 54 {
		return nil, errors.New("truncated head")
	}
	upm := float64(binary.BigEndian.Uint16(data[head.off+18 : head.off+20]))
	if upm <= 0 {
		return nil, errors.New("invalid unitsPerEm")
	}
	bbox := [4]int16{
		int16(binary.BigEndian.Uint16(data[head.off+36 : head.off+38])),
		int16(binary.BigEndian.Uint16(data[head.off+38 : head.off+40])),
		int16(binary.BigEndian.Uint16(data[head.off+40 : head.off+42])),
		int16(binary.BigEndian.Uint16(data[head.off+42 : head.off+44])),
	}
	indexLong := binary.BigEndian.Uint16(data[head.off+50:head.off+52]) != 0
	maxp := tables["maxp"]
	if maxp.len < 6 {
		return nil, errors.New("truncated maxp")
	}
	numGlyphs := binary.BigEndian.Uint16(data[maxp.off+4 : maxp.off+6])
	hhea := tables["hhea"]
	if hhea.len < 36 {
		return nil, errors.New("truncated hhea")
	}
	ascender := int16(binary.BigEndian.Uint16(data[hhea.off+4 : hhea.off+6]))
	descender := int16(binary.BigEndian.Uint16(data[hhea.off+6 : hhea.off+8]))
	numHMet := binary.BigEndian.Uint16(data[hhea.off+34 : hhea.off+36])

	cmap := tables["cmap"]
	if cmap.len < 4 {
		return nil, errors.New("truncated cmap")
	}
	numSub := int(binary.BigEndian.Uint16(data[cmap.off+2 : cmap.off+4]))
	var bestFmt uint16
	var bestOff uint32
	var bestScore int
	for i := range numSub {
		rec := int(cmap.off) + 4 + i*8
		if rec+8 > len(data) {
			break
		}
		pid := binary.BigEndian.Uint16(data[rec : rec+2])
		eid := binary.BigEndian.Uint16(data[rec+2 : rec+4])
		subRel := binary.BigEndian.Uint32(data[rec+4 : rec+8])
		subOff := cmap.off + subRel
		if int(subOff)+2 > len(data) {
			continue
		}
		fmtID := binary.BigEndian.Uint16(data[subOff : subOff+2])
		score := 0
		switch {
		case pid == 3 && eid == 10 && fmtID == 12:
			score = 4
		case pid == 0 && fmtID == 12:
			score = 3
		case pid == 3 && eid == 1 && fmtID == 4:
			score = 2
		case pid == 0 && fmtID == 4:
			score = 1
		}
		if score > bestScore {
			bestScore = score
			bestFmt = fmtID
			bestOff = subOff
		}
	}
	if bestScore == 0 {
		return nil, errors.New("no unicode cmap subtable")
	}

	weightClass := 400
	capHeight := int16(math.Round(float64(ascender) * 0.72))
	if os2, ok := tables["OS/2"]; ok && os2.len >= 6 && uint64(os2.off)+uint64(os2.len) <= uint64(len(data)) {
		if wc := int(binary.BigEndian.Uint16(data[os2.off+4 : os2.off+6])); wc > 0 {
			weightClass = wc
		}
		ver := binary.BigEndian.Uint16(data[os2.off : os2.off+2])
		if ver >= 2 && os2.len >= 90 {
			if ch := int16(binary.BigEndian.Uint16(data[os2.off+88 : os2.off+90])); ch > 0 {
				capHeight = ch
			}
		}
	}

	var italicAngle float64
	var isFixedPitch bool
	if post, ok := tables["post"]; ok && post.len >= 16 && uint64(post.off)+16 <= uint64(len(data)) {
		italicAngle = float64(int32(binary.BigEndian.Uint32(data[post.off+4:post.off+8]))) / 65536.0
		isFixedPitch = binary.BigEndian.Uint32(data[post.off+12:post.off+16]) != 0
	}

	_, subfamily, rawPS := readTTFNameStrings(data, sfntOff)
	if subfamily == "" {
		subfamily = "Regular"
	}

	return &pdfTTFFont{
		path:         path,
		psName:       sanitizePDFPSName(rawPS),
		subfamily:    subfamily,
		weightClass:  weightClass,
		isFixedPitch: isFixedPitch,
		italicAngle:  italicAngle,
		bbox:         bbox,
		ascender:     ascender,
		descender:    descender,
		capHeight:    capHeight,
		data:         data,
		tables:       tables,
		upm:          upm,
		indexLong:    indexLong,
		numGlyphs:    numGlyphs,
		numHMet:      numHMet,
		cmapFmt:      bestFmt,
		cmapOff:      bestOff,
		locaOff:      tables["loca"].off,
		glyfOff:      tables["glyf"].off,
		hmtxOff:      tables["hmtx"].off,
	}, nil
}

func (f *pdfTTFFont) lookupGID(r rune) uint16 {
	cp := uint32(r)
	if f.cmapFmt == 12 {
		if int(f.cmapOff)+16 > len(f.data) {
			return 0
		}
		nGroups := int(binary.BigEndian.Uint32(f.data[f.cmapOff+12 : f.cmapOff+16]))
		lo, hi := 0, nGroups-1
		base := int(f.cmapOff) + 16
		for lo <= hi {
			mid := (lo + hi) / 2
			rec := base + mid*12
			if rec+12 > len(f.data) {
				return 0
			}
			sc := binary.BigEndian.Uint32(f.data[rec : rec+4])
			ec := binary.BigEndian.Uint32(f.data[rec+4 : rec+8])
			if cp < sc {
				hi = mid - 1
			} else if cp > ec {
				lo = mid + 1
			} else {
				sg := binary.BigEndian.Uint32(f.data[rec+8 : rec+12])
				gid := sg + (cp - sc)
				if gid > 0xffff {
					return 0
				}
				return uint16(gid)
			}
		}
		return 0
	}
	if cp > 0xffff || int(f.cmapOff)+14 > len(f.data) {
		return 0
	}
	segX2 := int(binary.BigEndian.Uint16(f.data[f.cmapOff+6 : f.cmapOff+8]))
	n := segX2 / 2
	endsBase := int(f.cmapOff) + 14
	startsBase := endsBase + segX2 + 2
	deltasBase := startsBase + segX2
	roBase := deltasBase + segX2
	if roBase+segX2 > len(f.data) {
		return 0
	}
	lo, hi := 0, n-1
	for lo <= hi {
		mid := (lo + hi) / 2
		endCode := uint32(binary.BigEndian.Uint16(f.data[endsBase+mid*2 : endsBase+mid*2+2]))
		startCode := uint32(binary.BigEndian.Uint16(f.data[startsBase+mid*2 : startsBase+mid*2+2]))
		if cp < startCode {
			hi = mid - 1
		} else if cp > endCode {
			lo = mid + 1
		} else {
			delta := int32(int16(binary.BigEndian.Uint16(f.data[deltasBase+mid*2 : deltasBase+mid*2+2])))
			ro := int(binary.BigEndian.Uint16(f.data[roBase+mid*2 : roBase+mid*2+2]))
			if ro == 0 {
				return uint16((int32(cp) + delta) & 0xffff)
			}
			idxOff := roBase + mid*2 + ro + int(cp-startCode)*2
			if idxOff+2 > len(f.data) {
				return 0
			}
			gid := int32(binary.BigEndian.Uint16(f.data[idxOff : idxOff+2]))
			if gid == 0 {
				return 0
			}
			return uint16((gid + delta) & 0xffff)
		}
	}
	return 0
}

func (f *pdfTTFFont) hMetrics(gid uint16) (adv uint16, lsb int16) {
	if f.numHMet == 0 {
		return uint16(f.upm), 0
	}
	if gid < f.numHMet {
		off := int(f.hmtxOff) + int(gid)*4
		if off+4 > len(f.data) {
			return uint16(f.upm), 0
		}
		return binary.BigEndian.Uint16(f.data[off : off+2]),
			int16(binary.BigEndian.Uint16(f.data[off+2 : off+4]))
	}
	advOff := int(f.hmtxOff) + (int(f.numHMet)-1)*4
	lsbOff := int(f.hmtxOff) + int(f.numHMet)*4 + int(gid-f.numHMet)*2
	adv = uint16(f.upm)
	if advOff+2 <= len(f.data) {
		adv = binary.BigEndian.Uint16(f.data[advOff : advOff+2])
	}
	if lsbOff+2 <= len(f.data) {
		lsb = int16(binary.BigEndian.Uint16(f.data[lsbOff : lsbOff+2]))
	}
	return adv, lsb
}

func (f *pdfTTFFont) advanceWidth(gid uint16) uint16 {
	adv, _ := f.hMetrics(gid)
	return adv
}

func (f *pdfTTFFont) glyphRange(gid uint16) (start, end uint32, ok bool) {
	if gid >= f.numGlyphs {
		return 0, 0, false
	}
	if f.indexLong {
		off := int(f.locaOff) + int(gid)*4
		if off+8 > len(f.data) {
			return 0, 0, false
		}
		s := binary.BigEndian.Uint32(f.data[off : off+4])
		e := binary.BigEndian.Uint32(f.data[off+4 : off+8])
		return s, e, true
	}
	off := int(f.locaOff) + int(gid)*2
	if off+4 > len(f.data) {
		return 0, 0, false
	}
	s := uint32(binary.BigEndian.Uint16(f.data[off:off+2])) * 2
	e := uint32(binary.BigEndian.Uint16(f.data[off+2:off+4])) * 2
	return s, e, true
}

func (f *pdfTTFFont) scalePDFUnit(v float64) int {
	return int(math.Round(v * 1000.0 / f.upm))
}

// --- Document-scoped subset collector & PDF Type0 object emitter ---

type pdfSubsetFont struct {
	face       *pdfTTFFont
	type0ObjID int
	gidMap     map[uint16]uint16 // source GID -> subset GID (== CID under Identity-H)
	srcGIDs    []uint16          // subset GID -> source GID (index 0 is always .notdef)
	cidToRune  map[uint16]rune   // subset GID -> Unicode scalar for /ToUnicode CMap
	runeToCID  map[rune]uint16
}

func newPDFSubsetFont(face *pdfTTFFont, type0ObjID int) *pdfSubsetFont {
	return &pdfSubsetFont{
		face:       face,
		type0ObjID: type0ObjID,
		gidMap:     map[uint16]uint16{0: 0},
		srcGIDs:    []uint16{0},
		cidToRune:  map[uint16]rune{},
		runeToCID:  map[rune]uint16{},
	}
}

func (s *pdfSubsetFont) addRune(r rune, srcGID uint16) uint16 {
	if cid, ok := s.runeToCID[r]; ok {
		return cid
	}
	if cid, ok := s.gidMap[srcGID]; ok {
		if _, has := s.cidToRune[cid]; !has {
			s.cidToRune[cid] = r
		}
		s.runeToCID[r] = cid
		return cid
	}
	cid := uint16(len(s.srcGIDs))
	s.srcGIDs = append(s.srcGIDs, srcGID)
	s.gidMap[srcGID] = cid
	s.cidToRune[cid] = r
	s.runeToCID[r] = cid
	return cid
}

func (s *pdfSubsetFont) addComponentGID(srcGID uint16) {
	if srcGID >= s.face.numGlyphs {
		return
	}
	if _, ok := s.gidMap[srcGID]; ok {
		return
	}
	if len(s.srcGIDs) >= 0xffff {
		return
	}
	s.gidMap[srcGID] = uint16(len(s.srcGIDs))
	s.srcGIDs = append(s.srcGIDs, srcGID)
}

func (s *pdfSubsetFont) closeComposites() error {
	// Walk by index so newly appended component GIDs are visited iteratively.
	for i := 0; i < len(s.srcGIDs); i++ {
		comps, err := s.face.compositeComponents(s.srcGIDs[i])
		if err != nil {
			return err
		}
		for _, cg := range comps {
			s.addComponentGID(cg)
		}
	}
	return nil
}

func (s *pdfSubsetFont) subsetTag() string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s.face.psName))
	sorted := slices.Clone(s.srcGIDs)
	slices.Sort(sorted)
	var b [2]byte
	for _, g := range sorted {
		binary.BigEndian.PutUint16(b[:], g)
		_, _ = h.Write(b[:])
	}
	v := h.Sum64()
	var tag [6]byte
	for i := range 6 {
		tag[i] = byte('A' + (v % 26))
		v /= 26
	}
	return string(tag[:])
}

func (s *pdfSubsetFont) buildObjects(doc *pdfDocBuilder) error {
	if err := s.closeComposites(); err != nil {
		return fmt.Errorf("pdf: subset %s composite closure: %w", s.face.psName, err)
	}
	subsetPS := s.subsetTag() + "+" + s.face.psName
	rawTTF, err := buildPDFTTFSubset(s.face, s.srcGIDs, s.gidMap, s.cidToRune, subsetPS)
	if err != nil {
		return fmt.Errorf("pdf: subset %s build: %w", s.face.psName, err)
	}
	zTTF, err := pdfFlate(rawTTF)
	if err != nil {
		return err
	}
	ffID := doc.addStreamObj(
		fmt.Sprintf("<< /Length %d /Length1 %d /Filter /FlateDecode >>", len(zTTF), len(rawTTF)),
		zTTF,
	)

	flags := 32 // Nonsymbolic
	if s.face.isFixedPitch {
		flags |= 1 // FixedPitch
	}
	if s.face.italicAngle != 0 {
		flags |= 64 // Italic
	}
	stemV := 80
	if s.face.weightClass >= 600 {
		stemV = 120
	}
	descID := doc.addObj(fmt.Sprintf(
		"<< /Type /FontDescriptor /FontName /%s /Flags %d /FontBBox [%d %d %d %d] /ItalicAngle %s /Ascent %d /Descent %d /CapHeight %d /StemV %d /FontFile2 %d 0 R >>",
		subsetPS,
		flags,
		s.face.scalePDFUnit(float64(s.face.bbox[0])),
		s.face.scalePDFUnit(float64(s.face.bbox[1])),
		s.face.scalePDFUnit(float64(s.face.bbox[2])),
		s.face.scalePDFUnit(float64(s.face.bbox[3])),
		pdfFmt(s.face.italicAngle),
		s.face.scalePDFUnit(float64(s.face.ascender)),
		s.face.scalePDFUnit(float64(s.face.descender)),
		s.face.scalePDFUnit(float64(s.face.capHeight)),
		stemV,
		ffID,
	))

	dw := 1000
	widths := make([]int, len(s.srcGIDs))
	for cid, srcGID := range s.srcGIDs {
		widths[cid] = s.face.scalePDFUnit(float64(s.face.advanceWidth(srcGID)))
	}
	wStr := formatPDFCIDWidths(widths, dw)
	cidFontID := doc.addObj(fmt.Sprintf(
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW %d /W [%s] /CIDToGIDMap /Identity >>",
		subsetPS, descID, dw, wStr,
	))

	cmapBytes := buildPDFToUnicodeCMap(s.cidToRune)
	zCMap, err := pdfFlate(cmapBytes)
	if err != nil {
		return err
	}
	toUniID := doc.addStreamObj(
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>", len(zCMap)),
		zCMap,
	)

	doc.setObj(s.type0ObjID, fmt.Sprintf(
		"<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
		subsetPS, cidFontID, toUniID,
	))
	return nil
}

func formatPDFCIDWidths(widths []int, dw int) string {
	var b strings.Builder
	for i := 0; i < len(widths); {
		if widths[i] == dw {
			i++
			continue
		}
		j := i + 1
		for j < len(widths) && widths[j] != dw {
			j++
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%d [", i)
		for k := i; k < j; k++ {
			if k > i {
				b.WriteByte(' ')
			}
			fmt.Fprintf(&b, "%d", widths[k])
		}
		b.WriteByte(']')
		i = j
	}
	return b.String()
}

func buildPDFToUnicodeCMap(cidToRune map[uint16]rune) []byte {
	cids := make([]uint16, 0, len(cidToRune))
	for cid := range cidToRune {
		cids = append(cids, cid)
	}
	slices.Sort(cids)

	var buf bytes.Buffer
	buf.WriteString("/CIDInit /ProcSet findresource begin\n")
	buf.WriteString("12 dict begin\n")
	buf.WriteString("begincmap\n")
	buf.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n")
	buf.WriteString("/CMapName /Adobe-Identity-UCS def\n")
	buf.WriteString("/CMapType 2 def\n")
	buf.WriteString("1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")

	// PDF / CMap spec limits each beginbfchar block to 100 entries.
	for i := 0; i < len(cids); i += 100 {
		end := min(len(cids), i+100)
		fmt.Fprintf(&buf, "%d beginbfchar\n", end-i)
		for _, cid := range cids[i:end] {
			r := cidToRune[cid]
			fmt.Fprintf(&buf, "<%04X> <", cid)
			for _, u := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&buf, "%04X", u)
			}
			buf.WriteString(">\n")
		}
		buf.WriteString("endbfchar\n")
	}

	buf.WriteString("endcmap\n")
	buf.WriteString("CMapName currentdict /CMap defineresource pop\n")
	buf.WriteString("end\n")
	buf.WriteString("end\n")
	return buf.Bytes()
}

// --- Pure-Go TrueType table builder ---

const (
	ttfCompArgWords     = 1 << 0
	ttfCompHaveScale    = 1 << 3
	ttfCompMore         = 1 << 5
	ttfCompHaveXYScale  = 1 << 6
	ttfCompHaveTwoByTwo = 1 << 7
	ttfCompInstructions = 1 << 8
)

func (f *pdfTTFFont) compositeComponents(gid uint16) ([]uint16, error) {
	start, end, ok := f.glyphRange(gid)
	if !ok {
		return nil, fmt.Errorf("glyph %d out of range", gid)
	}
	if start >= end {
		return nil, nil
	}
	gOff := int(f.glyfOff + start)
	gEnd := int(f.glyfOff + end)
	if gEnd > len(f.data) || gOff+10 > gEnd {
		return nil, fmt.Errorf("truncated glyph %d", gid)
	}
	if int16(binary.BigEndian.Uint16(f.data[gOff:gOff+2])) >= 0 {
		return nil, nil
	}
	var comps []uint16
	pos := gOff + 10
	for {
		if pos+4 > gEnd {
			return nil, fmt.Errorf("truncated composite glyph %d", gid)
		}
		flags := binary.BigEndian.Uint16(f.data[pos : pos+2])
		compGID := binary.BigEndian.Uint16(f.data[pos+2 : pos+4])
		comps = append(comps, compGID)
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
		if pos > gEnd {
			return nil, fmt.Errorf("truncated composite args in glyph %d", gid)
		}
		if flags&ttfCompMore == 0 {
			break
		}
	}
	return comps, nil
}

func (f *pdfTTFFont) repackGlyph(gid uint16, gidMap map[uint16]uint16) ([]byte, error) {
	start, end, ok := f.glyphRange(gid)
	if !ok {
		return nil, fmt.Errorf("glyph %d out of range", gid)
	}
	if start >= end {
		return nil, nil
	}
	gOff := int(f.glyfOff + start)
	gEnd := int(f.glyfOff + end)
	if gEnd > len(f.data) || gOff+10 > gEnd {
		return nil, fmt.Errorf("truncated glyph %d", gid)
	}
	numContours := int16(binary.BigEndian.Uint16(f.data[gOff : gOff+2]))
	if numContours == 0 {
		return nil, nil
	}
	if numContours > 0 {
		// Strip hinting bytecode since fpgm/cvt/prep are omitted from the subset.
		endsEnd := gOff + 10 + int(numContours)*2
		if endsEnd+2 > gEnd {
			return nil, fmt.Errorf("truncated simple glyph %d", gid)
		}
		instLen := int(binary.BigEndian.Uint16(f.data[endsEnd : endsEnd+2]))
		ptsStart := endsEnd + 2 + instLen
		if ptsStart > gEnd {
			return nil, fmt.Errorf("truncated glyph instructions %d", gid)
		}
		out := make([]byte, (endsEnd-gOff)+2+(gEnd-ptsStart))
		n := copy(out, f.data[gOff:endsEnd])
		out[n] = 0
		out[n+1] = 0
		copy(out[n+2:], f.data[ptsStart:gEnd])
		return out, nil
	}

	// Composite glyph: rewrite component GIDs and drop trailing instructions.
	var out bytes.Buffer
	out.Write(f.data[gOff : gOff+10])
	pos := gOff + 10
	for {
		if pos+4 > gEnd {
			return nil, fmt.Errorf("truncated composite glyph %d", gid)
		}
		flags := binary.BigEndian.Uint16(f.data[pos : pos+2])
		compGID := binary.BigEndian.Uint16(f.data[pos+2 : pos+4])
		newGID, ok := gidMap[compGID]
		if !ok {
			return nil, fmt.Errorf("missing remapped component glyph %d for %d", compGID, gid)
		}
		argStart := pos + 4
		pos = argStart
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
		if pos > gEnd {
			return nil, fmt.Errorf("truncated composite args in glyph %d", gid)
		}
		var hdr [4]byte
		binary.BigEndian.PutUint16(hdr[0:2], flags & ^uint16(ttfCompInstructions))
		binary.BigEndian.PutUint16(hdr[2:4], newGID)
		out.Write(hdr[:])
		out.Write(f.data[argStart:pos])
		if flags&ttfCompMore == 0 {
			break
		}
	}
	return out.Bytes(), nil
}

type ttfTableEntry struct {
	tag  string
	data []byte
}

func buildPDFTTFSubset(f *pdfTTFFont, srcGIDs []uint16, gidMap map[uint16]uint16, cidToRune map[uint16]rune, subsetPS string) ([]byte, error) {
	numGlyphs := len(srcGIDs)
	if numGlyphs == 0 || numGlyphs > 0xffff {
		return nil, fmt.Errorf("invalid subset glyph count %d", numGlyphs)
	}

	var glyf bytes.Buffer
	loca := make([]byte, (numGlyphs+1)*4)
	hmtx := make([]byte, numGlyphs*4)
	for cid, srcGID := range srcGIDs {
		binary.BigEndian.PutUint32(loca[cid*4:cid*4+4], uint32(glyf.Len()))
		repacked, err := f.repackGlyph(srcGID, gidMap)
		if err != nil {
			return nil, err
		}
		if len(repacked) > 0 {
			glyf.Write(repacked)
			for glyf.Len()%4 != 0 {
				glyf.WriteByte(0)
			}
		}
		adv, lsb := f.hMetrics(srcGID)
		binary.BigEndian.PutUint16(hmtx[cid*4:cid*4+2], adv)
		binary.BigEndian.PutUint16(hmtx[cid*4+2:cid*4+4], uint16(lsb))
	}
	binary.BigEndian.PutUint32(loca[numGlyphs*4:numGlyphs*4+4], uint32(glyf.Len()))

	headTab := f.tables["head"]
	head := slices.Clone(f.data[headTab.off : headTab.off+54])
	binary.BigEndian.PutUint32(head[8:12], 0)  // checkSumAdjustment filled after assembly
	binary.BigEndian.PutUint16(head[50:52], 1) // long (uint32) loca format

	hheaTab := f.tables["hhea"]
	hhea := slices.Clone(f.data[hheaTab.off : hheaTab.off+36])
	binary.BigEndian.PutUint16(hhea[34:36], uint16(numGlyphs))

	maxpTab := f.tables["maxp"]
	maxpLen := int(min(maxpTab.len, 32))
	if maxpLen < 6 {
		return nil, errors.New("truncated maxp")
	}
	maxp := slices.Clone(f.data[maxpTab.off : maxpTab.off+uint32(maxpLen)])
	binary.BigEndian.PutUint16(maxp[4:6], uint16(numGlyphs))
	if maxpLen >= 28 && binary.BigEndian.Uint32(maxp[0:4]) == 0x00010000 {
		binary.BigEndian.PutUint16(maxp[26:28], 0) // maxSizeOfInstructions
	}

	post := make([]byte, 32)
	binary.BigEndian.PutUint32(post[0:4], 0x00030000) // format 3.0 (no glyph names)
	if pt, ok := f.tables["post"]; ok && pt.len >= 16 && uint64(pt.off)+16 <= uint64(len(f.data)) {
		copy(post[4:16], f.data[pt.off+4:pt.off+16])
	}

	entries := []ttfTableEntry{
		{tag: "cmap", data: buildMinimalTTFCMAP(cidToRune)},
		{tag: "glyf", data: glyf.Bytes()},
		{tag: "head", data: head},
		{tag: "hhea", data: hhea},
		{tag: "hmtx", data: hmtx},
		{tag: "loca", data: loca},
		{tag: "maxp", data: maxp},
		{tag: "name", data: buildMinimalTTFName(subsetPS, f.subfamily)},
		{tag: "post", data: post},
	}
	if os2Tab, ok := f.tables["OS/2"]; ok && os2Tab.len >= 78 && uint64(os2Tab.off)+uint64(os2Tab.len) <= uint64(len(f.data)) {
		entries = append(entries, ttfTableEntry{
			tag:  "OS/2",
			data: slices.Clone(f.data[os2Tab.off : os2Tab.off+os2Tab.len]),
		})
	}
	slices.SortFunc(entries, func(a, b ttfTableEntry) int {
		return strings.Compare(a.tag, b.tag)
	})

	numTables := len(entries)
	searchRange, entrySelector := ttfSearchParams(numTables, 16)
	rangeShift := numTables*16 - searchRange

	dirSize := 12 + numTables*16
	totalSize := dirSize
	offsets := make([]int, numTables)
	for i, e := range entries {
		offsets[i] = totalSize
		totalSize += len(e.data)
		if pad := (4 - (totalSize % 4)) % 4; pad > 0 {
			totalSize += pad
		}
	}

	out := make([]byte, totalSize)
	binary.BigEndian.PutUint32(out[0:4], 0x00010000)
	binary.BigEndian.PutUint16(out[4:6], uint16(numTables))
	binary.BigEndian.PutUint16(out[6:8], uint16(searchRange))
	binary.BigEndian.PutUint16(out[8:10], uint16(entrySelector))
	binary.BigEndian.PutUint16(out[10:12], uint16(rangeShift))

	headOutOff := -1
	for i, e := range entries {
		rec := 12 + i*16
		copy(out[rec:rec+4], e.tag)
		binary.BigEndian.PutUint32(out[rec+4:rec+8], ttfCalcChecksum(e.data))
		binary.BigEndian.PutUint32(out[rec+8:rec+12], uint32(offsets[i]))
		binary.BigEndian.PutUint32(out[rec+12:rec+16], uint32(len(e.data)))
		copy(out[offsets[i]:offsets[i]+len(e.data)], e.data)
		if e.tag == "head" {
			headOutOff = offsets[i]
		}
	}
	if headOutOff >= 0 {
		adj := uint32(0xB1B0AFBA) - ttfCalcChecksum(out)
		binary.BigEndian.PutUint32(out[headOutOff+8:headOutOff+12], adj)
	}
	return out, nil
}

func ttfSearchParams(count, unit int) (searchRange, entrySelector int) {
	maxPow2 := 1
	selector := 0
	for maxPow2*2 <= count {
		maxPow2 *= 2
		selector++
	}
	return maxPow2 * unit, selector
}

func ttfCalcChecksum(b []byte) uint32 {
	var sum uint32
	full := len(b) &^ 3
	for i := 0; i < full; i += 4 {
		sum += binary.BigEndian.Uint32(b[i : i+4])
	}
	if rem := len(b) - full; rem > 0 {
		var tail [4]byte
		copy(tail[:], b[full:])
		sum += binary.BigEndian.Uint32(tail[:])
	}
	return sum
}

func buildMinimalTTFName(psName, subfamily string) []byte {
	type nameRec struct {
		nid uint16
		val string
	}
	recs := []nameRec{
		{1, psName},
		{2, subfamily},
		{4, psName},
		{6, psName},
	}
	var strBuf bytes.Buffer
	var hdr bytes.Buffer
	var tmp [12]byte
	binary.BigEndian.PutUint16(tmp[0:2], 0)
	binary.BigEndian.PutUint16(tmp[2:4], uint16(len(recs)))
	binary.BigEndian.PutUint16(tmp[4:6], uint16(6+len(recs)*12))
	hdr.Write(tmp[0:6])
	for _, r := range recs {
		u16 := utf16.Encode([]rune(r.val))
		off := strBuf.Len()
		for _, u := range u16 {
			var ub [2]byte
			binary.BigEndian.PutUint16(ub[:], u)
			strBuf.Write(ub[:])
		}
		binary.BigEndian.PutUint16(tmp[0:2], 3)      // platformID Windows
		binary.BigEndian.PutUint16(tmp[2:4], 1)      // encodingID Unicode BMP
		binary.BigEndian.PutUint16(tmp[4:6], 0x0409) // languageID en-US
		binary.BigEndian.PutUint16(tmp[6:8], r.nid)
		binary.BigEndian.PutUint16(tmp[8:10], uint16(len(u16)*2))
		binary.BigEndian.PutUint16(tmp[10:12], uint16(off))
		hdr.Write(tmp[:])
	}
	hdr.Write(strBuf.Bytes())
	return hdr.Bytes()
}

type ttfCPMap struct {
	cp  uint32
	gid uint16
}

func buildMinimalTTFCMAP(cidToRune map[uint16]rune) []byte {
	pairs := make([]ttfCPMap, 0, len(cidToRune))
	hasAstral := false
	for cid, r := range cidToRune {
		if r < 0 {
			continue
		}
		if r > 0xffff {
			hasAstral = true
		}
		pairs = append(pairs, ttfCPMap{cp: uint32(r), gid: cid})
	}
	slices.SortFunc(pairs, func(a, b ttfCPMap) int {
		if a.cp < b.cp {
			return -1
		}
		if a.cp > b.cp {
			return 1
		}
		return 0
	})

	fmt4 := buildCMAPFormat4(pairs)
	var fmt12 []byte
	if hasAstral {
		fmt12 = buildCMAPFormat12(pairs)
	}
	numEnc := 1
	if len(fmt12) > 0 {
		numEnc = 2
	}
	var out bytes.Buffer
	var hdr [12]byte
	binary.BigEndian.PutUint16(hdr[0:2], 0)
	binary.BigEndian.PutUint16(hdr[2:4], uint16(numEnc))
	out.Write(hdr[0:4])
	fmt4Off := uint32(4 + numEnc*8)
	binary.BigEndian.PutUint16(hdr[0:2], 3) // Windows Unicode BMP
	binary.BigEndian.PutUint16(hdr[2:4], 1)
	binary.BigEndian.PutUint32(hdr[4:8], fmt4Off)
	out.Write(hdr[0:8])
	if len(fmt12) > 0 {
		binary.BigEndian.PutUint16(hdr[0:2], 3) // Windows Unicode full repertoire
		binary.BigEndian.PutUint16(hdr[2:4], 10)
		binary.BigEndian.PutUint32(hdr[4:8], fmt4Off+uint32(len(fmt4)))
		out.Write(hdr[0:8])
	}
	out.Write(fmt4)
	out.Write(fmt12)
	return out.Bytes()
}

func buildCMAPFormat4(pairs []ttfCPMap) []byte {
	type seg struct {
		start, end uint16
		delta      int16
	}
	var segs []seg
	for _, p := range pairs {
		if p.cp >= 0xffff {
			continue
		}
		cp := uint16(p.cp)
		delta := int16(p.gid - cp)
		if n := len(segs); n > 0 && segs[n-1].end+1 == cp && segs[n-1].delta == delta {
			segs[n-1].end = cp
			continue
		}
		segs = append(segs, seg{start: cp, end: cp, delta: delta})
	}
	segs = append(segs, seg{start: 0xffff, end: 0xffff, delta: 1})
	n := len(segs)
	segX2 := n * 2
	searchRange, entrySelector := ttfSearchParams(n, 2)
	rangeShift := segX2 - searchRange
	length := 16 + n*8

	out := make([]byte, length)
	binary.BigEndian.PutUint16(out[0:2], 4)
	binary.BigEndian.PutUint16(out[2:4], uint16(length))
	binary.BigEndian.PutUint16(out[4:6], 0)
	binary.BigEndian.PutUint16(out[6:8], uint16(segX2))
	binary.BigEndian.PutUint16(out[8:10], uint16(searchRange))
	binary.BigEndian.PutUint16(out[10:12], uint16(entrySelector))
	binary.BigEndian.PutUint16(out[12:14], uint16(rangeShift))

	endsBase := 14
	startsBase := endsBase + segX2 + 2
	deltasBase := startsBase + segX2
	// idRangeOffset array stays zeroed.
	for i, s := range segs {
		binary.BigEndian.PutUint16(out[endsBase+i*2:endsBase+i*2+2], s.end)
		binary.BigEndian.PutUint16(out[startsBase+i*2:startsBase+i*2+2], s.start)
		binary.BigEndian.PutUint16(out[deltasBase+i*2:deltasBase+i*2+2], uint16(s.delta))
	}
	return out
}

func buildCMAPFormat12(pairs []ttfCPMap) []byte {
	type grp struct {
		start, end uint32
		startGID   uint32
	}
	var grps []grp
	for _, p := range pairs {
		if n := len(grps); n > 0 && grps[n-1].end+1 == p.cp && grps[n-1].startGID+(grps[n-1].end-grps[n-1].start)+1 == uint32(p.gid) {
			grps[n-1].end = p.cp
			continue
		}
		grps = append(grps, grp{start: p.cp, end: p.cp, startGID: uint32(p.gid)})
	}
	length := 16 + len(grps)*12
	out := make([]byte, length)
	binary.BigEndian.PutUint16(out[0:2], 12)
	binary.BigEndian.PutUint32(out[4:8], uint32(length))
	binary.BigEndian.PutUint32(out[12:16], uint32(len(grps)))
	for i, g := range grps {
		off := 16 + i*12
		binary.BigEndian.PutUint32(out[off:off+4], g.start)
		binary.BigEndian.PutUint32(out[off+4:off+8], g.end)
		binary.BigEndian.PutUint32(out[off+8:off+12], g.startGID)
	}
	return out
}
