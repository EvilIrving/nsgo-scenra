package scenraview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

const (
	noiseTileSize    = 128
	noiseDefault     = 0.04
	noiseSmall       = 0.035
	noiseMedium      = 0.05
	noiseLarge       = 0.09
	maxNoiseCacheLen = 64
	squircleMaxR     = 999
)

type noiseTileEntry struct {
	png  []byte
	rgba *image.RGBA
}

// extendedStyle holds Figma/Apple styling extensions extracted from a class
// string before passing the remaining classes to NSGo's Tailwind parser.
type extendedStyle struct {
	Squircle    bool
	StrokeAlign string // "", "inside", "center", "outside"
	Noise       float64
}

var noiseTileCache = struct {
	sync.Mutex
	m map[int]noiseTileEntry
}{m: map[int]noiseTileEntry{}}

// extractExtendedStyle pulls Scenra's extended styling utilities (squircle,
// rounded-squircle, squircle-none, stroke-inside/center/outside, and
// noise/bg-noise/noise-sm/noise-md/noise-lg/noise-[alpha]) out of class,
// honoring dark: overrides. Unknown or state-qualified tokens stay in rest.
func extractExtendedStyle(class string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (ext extendedStyle, rest string) {
	if !strings.Contains(class, "squircle") &&
		!strings.Contains(class, "stroke-inside") &&
		!strings.Contains(class, "stroke-center") &&
		!strings.Contains(class, "stroke-outside") &&
		!strings.Contains(class, "noise") {
		return extendedStyle{}, class
	}

	type boolSlot struct {
		set bool
		val bool
	}
	type strSlot struct {
		set bool
		val string
	}
	type floatSlot struct {
		set bool
		val float64
	}

	var baseSquircle, darkSquircle boolSlot
	var baseAlign, darkAlign strSlot
	var baseNoise, darkNoise floatSlot

	words := strings.Fields(class)
	var kept []string
	changed := false

	for _, word := range words {
		variants, utility := splitClassVariantTokens(word)
		utility = strings.Trim(utility, "!")
		isDark := false
		applicable := true
		switch len(variants) {
		case 0:
		case 1:
			if variants[0] == "dark" {
				isDark = true
			} else {
				applicable = false
			}
		default:
			applicable = false
		}
		if !applicable {
			kept = append(kept, word)
			continue
		}

		if sq, ok := parseSquircleToken(utility); ok {
			slot := boolSlot{set: true, val: sq}
			if isDark {
				darkSquircle = slot
			} else {
				baseSquircle = slot
			}
			changed = true
			continue
		}
		if align, ok := parseStrokeAlignToken(utility); ok {
			slot := strSlot{set: true, val: align}
			if isDark {
				darkAlign = slot
			} else {
				baseAlign = slot
			}
			changed = true
			continue
		}
		if alpha, ok := parseNoiseToken(utility, vars, modes, dark, base); ok {
			slot := floatSlot{set: true, val: alpha}
			if isDark {
				darkNoise = slot
			} else {
				baseNoise = slot
			}
			changed = true
			continue
		}
		kept = append(kept, word)
	}

	if !changed {
		return extendedStyle{}, class
	}

	sq := baseSquircle
	if dark && darkSquircle.set {
		sq = darkSquircle
	}
	al := baseAlign
	if dark && darkAlign.set {
		al = darkAlign
	}
	ns := baseNoise
	if dark && darkNoise.set {
		ns = darkNoise
	}

	return extendedStyle{
		Squircle:    sq.val,
		StrokeAlign: al.val,
		Noise:       ns.val,
	}, strings.Join(kept, " ")
}

// extStyleKnownClass reports whether word is a supported squircle, stroke
// alignment, or noise utility so unknownClasses does not flag it.
func extStyleKnownClass(word string) bool {
	_, utility := splitClassVariantTokens(word)
	utility = strings.Trim(utility, "!")
	if _, ok := parseSquircleToken(utility); ok {
		return true
	}
	if _, ok := parseStrokeAlignToken(utility); ok {
		return true
	}
	if _, ok := parseNoiseTokenSyntax(utility); ok {
		return true
	}
	return false
}

// shouldUseContinuousCurve reports whether s has concrete rounded corners
// (not pills/circles and not explicitly circular) that benefit from Apple's
// continuous corner curve.
func shouldUseContinuousCurve(s core.Style) bool {
	if s.BorderCurve == core.BorderCurveCircular {
		return false
	}
	if s.BorderCurve == core.BorderCurveContinuous {
		return true
	}
	c := s.CornerRadii
	if c != (core.Corners{}) {
		for _, r := range []core.Points{c.TopLeft, c.TopRight, c.BottomRight, c.BottomLeft} {
			if r > 0 && r < squircleMaxR {
				return true
			}
		}
		return false
	}
	return s.CornerRadius > 0 && s.CornerRadius < squircleMaxR
}

// applyStrokeAlign adjusts s to match Figma's inside/center/outside stroke
// placement using NSGo's border (inside, in-layout) and outline (outside/center,
// out-of-layout). Inside leaves borders intact; center and outside move a
// uniform border onto Outline so interior padding stays exact.
func applyStrokeAlign(s *core.Style, align string) {
	if s == nil {
		return
	}
	switch align {
	case "", "inside":
		return
	case "center", "outside":
	default:
		return
	}
	if s.BorderStyle == core.BorderNone || s.BorderStyle == core.BorderHidden {
		return
	}

	w := s.BorderWidth
	fromEdges := false
	if w <= 0 {
		b := s.Borders
		if b.Top > 0 && b.Top == b.Right && b.Top == b.Bottom && b.Top == b.Left {
			w = b.Top
			fromEdges = true
		}
	}
	if w <= 0 {
		return
	}

	if s.BorderColor != 0 {
		s.OutlineColor = s.BorderColor
	} else if fromEdges && s.BorderColors.Top != 0 {
		s.OutlineColor = s.BorderColors.Top
	}
	if s.DeferredColors != nil {
		dc := s.DeferredColors
		if dc.BorderColor.IsSet() {
			dc.OutlineColor = dc.BorderColor
			dc.BorderColor = core.DeferredColor{}
		} else if fromEdges && dc.BorderColors.Top.IsSet() {
			dc.OutlineColor = dc.BorderColors.Top
			dc.BorderColors = core.DeferredEdgeColors{}
		}
		if dc.Background == (core.DeferredColor{}) && dc.BorderColor == (core.DeferredColor{}) &&
			dc.BorderColors == (core.DeferredEdgeColors{}) && dc.OutlineColor == (core.DeferredColor{}) &&
			dc.ShadowColor == (core.DeferredColor{}) && dc.TintColor == (core.DeferredColor{}) &&
			dc.Color == (core.DeferredColor{}) && dc.TextDecorationColor == (core.DeferredColor{}) &&
			dc.TextShadowColor == (core.DeferredColor{}) && dc.SelectionColor == (core.DeferredColor{}) &&
			dc.CaretColor == (core.DeferredColor{}) && dc.PlaceholderColor == (core.DeferredColor{}) {
			s.DeferredColors = nil
		}
	}

	s.OutlineWidth = w
	if align == "center" {
		s.OutlineOffset = -w / 2
	} else {
		s.OutlineOffset = 0
	}
	if s.BorderStyle != 0 {
		s.OutlineStyle = s.BorderStyle
	}
	s.BorderWidth = 0
	s.BorderColor = 0
	s.BorderStyle = 0
	if fromEdges {
		s.Borders = core.Edges{}
		s.BorderColors = core.EdgeColors{}
	}
}

func getNoiseTileEntry(alpha float64) (noiseTileEntry, bool) {
	if alpha <= 0 || math.IsNaN(alpha) {
		return noiseTileEntry{}, false
	}
	if alpha > 1 {
		alpha = 1
	}
	key := int(math.Round(alpha * 1000))
	if key <= 0 {
		return noiseTileEntry{}, false
	}

	noiseTileCache.Lock()
	if cached, ok := noiseTileCache.m[key]; ok {
		noiseTileCache.Unlock()
		return cached, true
	}
	noiseTileCache.Unlock()

	qAlpha := float64(key) / 1000
	nrgba := image.NewNRGBA(image.Rect(0, 0, noiseTileSize, noiseTileSize))
	rgba := image.NewRGBA(image.Rect(0, 0, noiseTileSize, noiseTileSize))
	// Fixed SplitMix64 seed keeps output deterministic across runs and platforms.
	state := uint64(0x5c3e1a9d7f2b4081)
	next := func() uint64 {
		state += 0x9e3779b97f4a7c15
		z := state
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		return z ^ (z >> 31)
	}

	for y := range noiseTileSize {
		for x := range noiseTileSize {
			r := next()
			// Gently push grain toward darker/lighter tails for subtle film texture
			// while keeping full monochrome tonal variation and neutral mean.
			v := 2*(float64(r&0xff)/255.0) - 1
			shaped := math.Copysign(math.Sqrt(math.Abs(v)), v)
			luma := uint8(math.Round((shaped*0.5 + 0.5) * 255.0))
			strength := 0.55 + 0.45*(float64((r>>8)&0xff)/255.0)
			a := uint8(math.Round(qAlpha * 255 * strength))
			nrgba.SetNRGBA(x, y, color.NRGBA{R: luma, G: luma, B: luma, A: a})
			p := uint8(math.Round(float64(luma) * float64(a) / 255.0))
			rgba.SetRGBA(x, y, color.RGBA{R: p, G: p, B: p, A: a})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, nrgba); err != nil {
		return noiseTileEntry{}, false
	}
	entry := noiseTileEntry{png: buf.Bytes(), rgba: rgba}

	noiseTileCache.Lock()
	if len(noiseTileCache.m) >= maxNoiseCacheLen {
		clear(noiseTileCache.m)
	}
	noiseTileCache.m[key] = entry
	noiseTileCache.Unlock()
	return entry, true
}

// noiseTilePNG returns a deterministic repeatable 128x128 monochrome grain PNG
// tile scaled to alpha in [0, 1]. Returns nil when alpha <= 0.
func noiseTilePNG(alpha float64) []byte {
	entry, ok := getNoiseTileEntry(alpha)
	if !ok {
		return nil
	}
	return entry.png
}

// noiseTileSource wraps the cached premultiplied *image.RGBA grain tile so
// Metal macOS and headless software captures draw grain synchronously on frame 0.
func noiseTileSource(alpha float64) core.ImageSource {
	entry, ok := getNoiseTileEntry(alpha)
	if !ok || entry.rgba == nil {
		return core.ImageSource{}
	}
	return core.ImageSource{
		Pixels: entry.rgba,
		Size:   core.Size{Width: noiseTileSize, Height: noiseTileSize},
	}
}

// noiseOverlay returns an absolute, non-interactive canvas that tiles the
// procedural noise texture across its parent box.
func noiseOverlay(alpha float64) core.Node {
	src := noiseTileSource(alpha)
	if src.Pixels == nil {
		return nil
	}
	return core.Canvas{
		Style: core.Style{
			Position:      core.Absolute,
			Top:           core.Pt(0),
			Right:         core.Pt(0),
			Bottom:        core.Pt(0),
			Left:          core.Pt(0),
			PointerEvents: core.PointerEventsNone,
		},
		Draw: func(d *core.Drawing, size core.Size) {
			drawTiledImage(d, src, noiseTileSize, noiseTileSize, flowfile.ImageRepeatBoth, 1, size)
		},
	}
}

func parseSquircleToken(utility string) (bool, bool) {
	switch utility {
	case "squircle", "rounded-squircle":
		return true, true
	case "squircle-none":
		return false, true
	}
	return false, false
}

func parseStrokeAlignToken(utility string) (string, bool) {
	switch utility {
	case "stroke-inside":
		return "inside", true
	case "stroke-center":
		return "center", true
	case "stroke-outside":
		return "outside", true
	}
	return "", false
}

func parseNoiseToken(utility string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (float64, bool) {
	switch utility {
	case "noise", "bg-noise":
		return noiseDefault, true
	case "noise-none":
		return 0, true
	case "noise-sm":
		return noiseSmall, true
	case "noise-md":
		return noiseMedium, true
	case "noise-lg":
		return noiseLarge, true
	}
	spec, ok := strings.CutPrefix(utility, "noise-")
	if !ok {
		return 0, false
	}
	inner, isArb := svgArbitrary(spec)
	if !isArb || inner == "" {
		return 0, false
	}
	inner = svgUnescapeArbitrary(strings.TrimSpace(inner))
	if strings.Contains(inner, "var(") {
		inner = svgResolveVarsWith(inner, svgNewVarLookup(vars, modes, dark, base))
		if strings.Contains(inner, "var(") {
			return 0, false
		}
	}
	return parseNoiseValue(inner)
}

func parseNoiseTokenSyntax(utility string) (float64, bool) {
	switch utility {
	case "noise", "bg-noise":
		return noiseDefault, true
	case "noise-none":
		return 0, true
	case "noise-sm":
		return noiseSmall, true
	case "noise-md":
		return noiseMedium, true
	case "noise-lg":
		return noiseLarge, true
	}
	spec, ok := strings.CutPrefix(utility, "noise-")
	if !ok {
		return 0, false
	}
	inner, isArb := svgArbitrary(spec)
	if !isArb || inner == "" {
		return 0, false
	}
	inner = strings.TrimSpace(svgUnescapeArbitrary(inner))
	if rest, isVar := strings.CutPrefix(inner, "var(--"); isVar && strings.HasSuffix(rest, ")") {
		name := strings.TrimSuffix(rest, ")")
		if name != "" && !strings.HasPrefix(name, ",") {
			return 0, true
		}
		return 0, false
	}
	return parseNoiseValue(inner)
}

func parseNoiseValue(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if p, isPct := strings.CutSuffix(s, "%"); isPct {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 100 {
			return 0, false
		}
		return f / 100, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 1 {
		return 0, false
	}
	return f, true
}
