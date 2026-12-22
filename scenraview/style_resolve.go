package scenraview

import (
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// nodeRingStyle holds the resolved ring-* outline state of a Tailwind class list.
type nodeRingStyle struct {
	Width float64
	Color core.Color
	Inset bool
	Set   bool
}

// resolvedNodeStyle is the single canonical Tailwind/extended style snapshot
// consumed across auditing, vector export, glass compositing, and handoff.
// FontFamily is a string (matching core.Font.Family in nsgo@v0.7.0: "",
// core.FontMonospace, or "serif").
type resolvedNodeStyle struct {
	DisplayHidden    bool
	Opacity          float64
	HasOpacity       bool
	Background       core.Color
	HasBackground    bool
	Color            core.Color
	HasColor         bool
	Gradients        []core.Gradient
	HasGradient      bool
	Glass            string
	BackdropBlurPx   float64
	HasBackdropBlur  bool
	BorderColor      core.Color
	HasBorderColor   bool
	BorderWidths     [4]float64 // top, right, bottom, left
	BorderDashed     bool
	Radii            [4]float64 // top-left, top-right, bottom-right, bottom-left
	Ring             nodeRingStyle
	Padding          [4]float64 // top, right, bottom, left
	FontFamily       string
	HasFontFamily    bool
	FontSizePt       float64
	HasFontSize      bool
	FontWeight       core.FontWeight
	HasFontWeight    bool
	Italic           bool
	HasItalic        bool
	TextTransform    string
	HasTextTransform bool
	TextAlign        core.TextAlign
	HasTextAlign     bool
	LineHeight       float64
	LineHeightMult   float64
	HasLineHeight    bool
	WhiteSpaceNoWrap bool
	Truncate         bool
	OverflowHidden   bool
	MaxLines         int
	Shadows          []core.BoxShadow
	Ext              extendedStyle
}

// splitClassVariantTokens splits a Tailwind class token on top-level colons
// outside [...] and (...) groups, returning its variant prefixes and utility.
func splitClassVariantTokens(word string) (variants []string, utility string) {
	depth := 0
	start := 0
	for i := range len(word) {
		switch word[i] {
		case '[', '(':
			depth++
		case ']', ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				variants = append(variants, word[start:i])
				start = i + 1
			}
		}
	}
	return variants, word[start:]
}

// resolveGlassAttr normalizes a Scenra glass= attribute value into "regular"
// or "clear", returning false for "none", empty, or invalid values.
func resolveGlassAttr(attr string) (string, bool) {
	if strings.TrimSpace(attr) == "" {
		return "", false
	}
	g, err := flowfile.ParseGlass(attr)
	if err != nil {
		return "", false
	}
	switch g.Style {
	case flowfile.GlassRegular:
		return "regular", true
	case flowfile.GlassClear:
		return "clear", true
	default:
		return "", false
	}
}

// resolveNodeStyle parses class against artboardW, vars, modes, dark, and base
// into a single canonical resolvedNodeStyle, reusing resolveBreakpoints,
// extractExtendedStyle, glowExtractShadows, and color_math.go.
func resolveNodeStyle(class string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme, artboardW float64) resolvedNodeStyle {
	st := resolvedNodeStyle{
		Opacity: 1,
	}
	if strings.TrimSpace(class) == "" {
		return st
	}

	expanded := resolveBreakpoints(class, artboardW)
	ext, afterExt := extractExtendedStyle(expanded, vars, modes, dark, base)
	st.Ext = ext
	glowShadows, afterGlow := glowExtractShadows(afterExt, vars, modes, dark, base)

	var baseToks, darkToks, impBaseToks, impDarkToks []string
	for _, word := range strings.Fields(afterGlow) {
		variants, raw := splitClassVariantTokens(word)
		if raw == "" {
			continue
		}
		imp := strings.HasPrefix(raw, "!") || strings.HasSuffix(raw, "!")
		util := strings.Trim(raw, "!")
		if util == "" {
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
		switch {
		case imp && isDark:
			if dark {
				impDarkToks = append(impDarkToks, util)
			}
		case imp:
			impBaseToks = append(impBaseToks, util)
		case isDark:
			if dark {
				darkToks = append(darkToks, util)
			}
		default:
			baseToks = append(baseToks, util)
		}
	}

	var (
		hasBorderCol bool
		borderCol    core.Color
		ringWidth    float64
		ringColor    = core.RGBA(0x3b82f6, 0.5)
		ringInset    bool
		ringSet      bool
		stdShadows   []core.BoxShadow
		shadowTint   core.Color
		hasTint      bool
		varLookup    func(string) (string, bool)
		arbGrads     []core.Gradient
		hasArbGrad   bool
		twGradSet    bool
		twGradKind   = core.GradientLinear
		twGradAngle  = float32(180)
		twGradCorner core.GradientCorner
		twGradCenter core.ObjectPosition
		fromCol      core.Color
		viaCol       core.Color
		toCol        core.Color
		hasFrom      bool
		hasVia       bool
		hasTo        bool
		fromAt       core.Length
		viaAt        core.Length
		toAt         core.Length
		lhFixed      float64
		lhMult       float64
	)

	getLookup := func() func(string) (string, bool) {
		if varLookup == nil {
			varLookup = svgNewVarLookup(vars, modes, dark, base)
		}
		return varLookup
	}

	applyToken := func(util string) {
		switch util {
		case "hidden":
			st.DisplayHidden = true
			return
		case "block", "inline-block", "inline", "flex", "inline-flex", "grid", "inline-grid",
			"table", "inline-table", "flow-root", "contents":
			st.DisplayHidden = false
			return
		case "overflow-hidden", "overflow-clip":
			st.OverflowHidden = true
			return
		case "overflow-visible", "overflow-auto", "overflow-scroll":
			st.OverflowHidden = false
			return
		case "whitespace-nowrap", "text-nowrap":
			st.WhiteSpaceNoWrap = true
			return
		case "whitespace-normal", "text-wrap", "whitespace-pre-wrap":
			st.WhiteSpaceNoWrap = false
			return
		case "truncate":
			st.WhiteSpaceNoWrap = true
			st.Truncate = true
			st.OverflowHidden = true
			return
		case "line-clamp-none":
			st.MaxLines = 0
			return
		case "font-mono":
			st.FontFamily, st.HasFontFamily = core.FontMonospace, true
			return
		case "font-sans":
			st.FontFamily, st.HasFontFamily = "", true
			return
		case "font-serif":
			st.FontFamily, st.HasFontFamily = "serif", true
			return
		case "italic":
			st.Italic, st.HasItalic = true, true
			return
		case "not-italic":
			st.Italic, st.HasItalic = false, true
			return
		case "uppercase":
			st.TextTransform, st.HasTextTransform = "uppercase", true
			return
		case "lowercase":
			st.TextTransform, st.HasTextTransform = "lowercase", true
			return
		case "capitalize":
			st.TextTransform, st.HasTextTransform = "capitalize", true
			return
		case "normal-case":
			st.TextTransform, st.HasTextTransform = "", true
			return
		case "text-left", "text-start":
			st.TextAlign, st.HasTextAlign = core.TextAlignLeft, true
			return
		case "text-center":
			st.TextAlign, st.HasTextAlign = core.TextAlignCenter, true
			return
		case "text-right", "text-end":
			st.TextAlign, st.HasTextAlign = core.TextAlignRight, true
			return
		case "text-ellipsis", "text-clip", "text-balance", "text-pretty":
			return
		case "rounded":
			st.Radii = [4]float64{4, 4, 4, 4}
			return
		case "border":
			st.BorderWidths = [4]float64{1, 1, 1, 1}
			return
		case "border-dashed":
			st.BorderDashed = true
			return
		case "border-solid":
			st.BorderDashed = false
			return
		case "border-none":
			st.BorderWidths = [4]float64{}
			return
		case "ring":
			ringWidth, ringSet = 1, true
			return
		case "ring-inset":
			ringInset = true
			return
		case "ring-0":
			ringWidth, ringSet = 0, false
			return
		case "backdrop-blur":
			st.BackdropBlurPx, st.HasBackdropBlur = 8, true
			return
		case "bg-none":
			arbGrads, hasArbGrad, twGradSet = nil, false, false
			st.HasGradient = false
			return
		case "bg-radial":
			twGradKind, twGradSet, hasArbGrad = core.GradientRadial, true, false
			st.HasGradient = true
			return
		case "bg-conic":
			twGradKind, twGradSet, hasArbGrad = core.GradientConic, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-t", "bg-linear-to-t":
			twGradKind, twGradAngle, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, 0, 0, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-r", "bg-linear-to-r":
			twGradKind, twGradAngle, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, 90, 0, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-b", "bg-linear-to-b":
			twGradKind, twGradAngle, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, 180, 0, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-l", "bg-linear-to-l":
			twGradKind, twGradAngle, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, 270, 0, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-tr", "bg-linear-to-tr":
			twGradKind, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, core.ToTopRight, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-br", "bg-linear-to-br":
			twGradKind, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, core.ToBottomRight, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-bl", "bg-linear-to-bl":
			twGradKind, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, core.ToBottomLeft, true, false
			st.HasGradient = true
			return
		case "bg-gradient-to-tl", "bg-linear-to-tl":
			twGradKind, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, core.ToTopLeft, true, false
			st.HasGradient = true
			return
		}

		if fw, ok := resolveFontWeightToken(util); ok {
			st.FontWeight, st.HasFontWeight = fw, true
			return
		}
		if mult, ok := resolveLeadingMultToken(util); ok {
			lhMult, lhFixed = mult, 0
			st.HasLineHeight = true
			return
		}
		if std, ok := resolveStandardShadowToken(util); ok {
			stdShadows = std
			return
		}

		switch {
		case strings.HasPrefix(util, "line-clamp-"):
			if n, ok := parseLineClampValue(util[11:]); ok {
				st.MaxLines = n
				if n > 0 {
					st.OverflowHidden = true
				}
			}
		case strings.HasPrefix(util, "opacity-"):
			if a, ok := parseOpacityToken(util[8:]); ok {
				st.Opacity, st.HasOpacity = a, true
			}
		case strings.HasPrefix(util, "backdrop-blur-"):
			if px, ok := parseBackdropBlurValue(util[14:]); ok {
				st.BackdropBlurPx, st.HasBackdropBlur = px, true
			}
		case strings.HasPrefix(util, "leading-"):
			if inner, isArb := svgArbitrary(util[8:]); isArb {
				if n, ok := parseCSSLengthVal(inner, false); ok {
					lhFixed, lhMult = n, 0
					st.HasLineHeight = true
				}
			}
		case strings.HasPrefix(util, "rounded-"):
			applyRadiusToken(&st.Radii, util[8:])
		case strings.HasPrefix(util, "border-"):
			applyBorderToken(&st.BorderWidths, &borderCol, &hasBorderCol, util[7:], vars, modes, dark, base)
		case strings.HasPrefix(util, "ring-"):
			rest := util[5:]
			if strings.HasPrefix(rest, "offset-") {
				return
			}
			if w, ok := parseDirectLengthVal(rest, true); ok {
				ringWidth, ringSet = w, w > 0
			} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
				ringColor = c
			}
		case strings.HasPrefix(util, "p-"):
			if v, ok := parseSpacingValue(util[2:]); ok {
				st.Padding = [4]float64{v, v, v, v}
			}
		case strings.HasPrefix(util, "px-"):
			if v, ok := parseSpacingValue(util[3:]); ok {
				st.Padding[1], st.Padding[3] = v, v
			}
		case strings.HasPrefix(util, "py-"):
			if v, ok := parseSpacingValue(util[3:]); ok {
				st.Padding[0], st.Padding[2] = v, v
			}
		case strings.HasPrefix(util, "pt-"):
			if v, ok := parseSpacingValue(util[3:]); ok {
				st.Padding[0] = v
			}
		case strings.HasPrefix(util, "pr-"), strings.HasPrefix(util, "pe-"):
			if v, ok := parseSpacingValue(util[3:]); ok {
				st.Padding[1] = v
			}
		case strings.HasPrefix(util, "pb-"):
			if v, ok := parseSpacingValue(util[3:]); ok {
				st.Padding[2] = v
			}
		case strings.HasPrefix(util, "pl-"), strings.HasPrefix(util, "ps-"):
			if v, ok := parseSpacingValue(util[3:]); ok {
				st.Padding[3] = v
			}
		case strings.HasPrefix(util, "shadow-"):
			if c, _, ok := colorResolveToken(util[7:], vars, modes, dark, base); ok {
				shadowTint, hasTint = c, true
			}
		case strings.HasPrefix(util, "bg-linear-"):
			deg := strings.TrimSuffix(util[10:], "deg")
			if n, err := strconv.ParseFloat(deg, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
				twGradKind, twGradAngle, twGradCorner, twGradSet, hasArbGrad = core.GradientLinear, float32(n), 0, true, false
				st.HasGradient = true
			}
		case strings.HasPrefix(util, "bg-radial-"):
			if inner, isArb := svgArbitrary(util[10:]); isArb {
				pos := strings.TrimPrefix(strings.TrimSpace(svgUnescapeArbitrary(inner)), "at ")
				if op, err := core.ParseObjectPosition(pos); err == nil {
					twGradKind, twGradCenter, twGradSet, hasArbGrad = core.GradientRadial, op, true, false
					st.HasGradient = true
				}
			}
		case strings.HasPrefix(util, "bg-"):
			rest := util[3:]
			if inner, isArb := svgArbitrary(rest); isArb && strings.Contains(inner, "gradient(") {
				css := svgUnescapeArbitrary(inner)
				if strings.Contains(css, "var(") {
					css = svgResolveVarsWith(css, getLookup())
				}
				if gs, err := core.ParseGradients(css); err == nil && len(gs) > 0 {
					arbGrads, hasArbGrad, twGradSet = gs, true, false
					st.HasGradient = true
					return
				}
			}
			if isNonColorBGToken(rest) {
				return
			}
			if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
				st.Background, st.HasBackground = c, true
			}
		case strings.HasPrefix(util, "from-"):
			rest := util[5:]
			if pct, ok := parseStopPercent(rest); ok {
				fromAt = pct
			} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
				fromCol, hasFrom = c, true
			}
		case strings.HasPrefix(util, "via-"):
			rest := util[4:]
			if pct, ok := parseStopPercent(rest); ok {
				viaAt = pct
			} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
				viaCol, hasVia = c, true
			}
		case strings.HasPrefix(util, "to-"):
			rest := util[3:]
			if pct, ok := parseStopPercent(rest); ok {
				toAt = pct
			} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
				toCol, hasTo = c, true
			}
		case strings.HasPrefix(util, "text-"):
			rest := util[5:]
			if fs, ok := resolveFontSizeToken(rest); ok {
				st.FontSizePt, st.HasFontSize = fs, true
			} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
				st.Color, st.HasColor = c, true
			}
		}
	}

	for _, group := range [][]string{baseToks, darkToks, impBaseToks, impDarkToks} {
		for _, util := range group {
			applyToken(util)
		}
	}

	if hasBorderCol {
		st.BorderColor, st.HasBorderColor = borderCol, true
	}
	if ringSet && ringWidth > 0 && ringColor != core.Transparent && ringColor&0xff > 0 {
		st.Ring = nodeRingStyle{
			Width: ringWidth,
			Color: ringColor,
			Inset: ringInset,
			Set:   true,
		}
	}
	if lhFixed > 0 {
		st.LineHeight = lhFixed
		st.LineHeightMult = 0
	} else if lhMult > 0 {
		st.LineHeightMult = lhMult
		if st.HasFontSize {
			st.LineHeight = st.FontSizePt * lhMult
		}
	}
	if hasArbGrad {
		st.Gradients = arbGrads
	} else if twGradSet && (hasFrom || hasVia || hasTo) {
		var stops []core.ColorStop
		if hasFrom {
			stops = append(stops, core.ColorStop{Color: fromCol, At: fromAt})
		}
		if hasVia {
			stops = append(stops, core.ColorStop{Color: viaCol, At: viaAt})
		}
		if hasTo {
			stops = append(stops, core.ColorStop{Color: toCol, At: toAt})
		}
		if len(stops) == 1 {
			end := stops[0].Color & 0xffffff00
			if end == 0 {
				end = core.Transparent
			}
			stops = append(stops, core.ColorStop{Color: end})
		}
		st.Gradients = []core.Gradient{{
			Kind:     twGradKind,
			Angle:    twGradAngle,
			ToCorner: twGradCorner,
			Center:   twGradCenter,
			Stops:    stops,
			Space:    core.ColorSpaceSRGB,
		}}
	}
	if hasTint && len(stdShadows) > 0 {
		for i := range stdShadows {
			origA := float64(stdShadows[i].Color&0xff) / 255
			if shadowTint&0xff < 255 {
				stdShadows[i].Color = shadowTint
			} else {
				stdShadows[i].Color = colorScaleAlpha(shadowTint, origA)
			}
		}
	}
	if len(glowShadows) > 0 || len(stdShadows) > 0 {
		st.Shadows = append(st.Shadows, glowShadows...)
		st.Shadows = append(st.Shadows, stdShadows...)
	}
	return st
}

func isNonColorBGToken(rest string) bool {
	base, _, _ := strings.Cut(rest, "/")
	switch base {
	case "cover", "contain", "center", "top", "bottom", "left", "right",
		"no-repeat", "repeat", "repeat-x", "repeat-y", "fixed", "local", "scroll",
		"none", "auto":
		return true
	}
	for _, p := range []string{"clip-", "origin-", "blend-", "gradient-", "linear-", "radial-", "conic-", "position-"} {
		if strings.HasPrefix(base, p) {
			return true
		}
	}
	return false
}

func resolveFontSizeToken(rest string) (float64, bool) {
	switch rest {
	case "xs":
		return 12, true
	case "sm":
		return 14, true
	case "base":
		return 16, true
	case "lg":
		return 18, true
	case "xl":
		return 20, true
	case "2xl":
		return 24, true
	case "3xl":
		return 30, true
	case "4xl":
		return 36, true
	case "5xl":
		return 48, true
	case "6xl":
		return 60, true
	case "7xl":
		return 72, true
	case "8xl":
		return 96, true
	case "9xl":
		return 128, true
	}
	if inner, isArb := svgArbitrary(rest); isArb {
		return parseCSSLengthVal(inner, false)
	}
	return 0, false
}

func resolveFontWeightToken(util string) (core.FontWeight, bool) {
	switch util {
	case "font-thin":
		return core.FontWeight(100), true
	case "font-extralight":
		return core.FontWeight(200), true
	case "font-light":
		return core.FontWeightLight, true
	case "font-normal":
		return core.FontWeightNormal, true
	case "font-medium":
		return core.FontWeightMedium, true
	case "font-semibold":
		return core.FontWeightSemibold, true
	case "font-bold":
		return core.FontWeightBold, true
	case "font-extrabold":
		return core.FontWeight(800), true
	case "font-black":
		return core.FontWeight(900), true
	default:
		return 0, false
	}
}

func resolveLeadingMultToken(util string) (float64, bool) {
	switch util {
	case "leading-none":
		return 1.0, true
	case "leading-tight":
		return 1.25, true
	case "leading-snug":
		return 1.375, true
	case "leading-normal":
		return 1.5, true
	case "leading-relaxed":
		return 1.625, true
	case "leading-loose":
		return 2.0, true
	default:
		return 0, false
	}
}

func resolveStandardShadowToken(util string) ([]core.BoxShadow, bool) {
	sh := func(x, y, blur, spread, alpha float32) core.BoxShadow {
		return core.BoxShadow{
			Offset: core.Point{X: core.Points(x), Y: core.Points(y)},
			Blur:   core.Points(blur),
			Spread: core.Points(spread),
			Color:  core.RGBA(0x000000, alpha),
		}
	}
	switch util {
	case "shadow-none":
		return nil, true
	case "shadow-2xs":
		return []core.BoxShadow{sh(0, 1, 0, 0, 0.05)}, true
	case "shadow-xs":
		return []core.BoxShadow{sh(0, 1, 2, 0, 0.05)}, true
	case "shadow-sm", "shadow":
		return []core.BoxShadow{sh(0, 1, 3, 0, 0.10), sh(0, 1, 2, -1, 0.10)}, true
	case "shadow-md":
		return []core.BoxShadow{sh(0, 4, 6, -1, 0.10), sh(0, 2, 4, -2, 0.10)}, true
	case "shadow-lg":
		return []core.BoxShadow{sh(0, 10, 15, -3, 0.10), sh(0, 4, 6, -4, 0.10)}, true
	case "shadow-xl":
		return []core.BoxShadow{sh(0, 20, 25, -5, 0.10), sh(0, 8, 10, -6, 0.10)}, true
	case "shadow-2xl":
		return []core.BoxShadow{sh(0, 25, 50, -12, 0.25)}, true
	default:
		return nil, false
	}
}

func applyRadiusToken(radii *[4]float64, rest string) {
	switch {
	case strings.HasPrefix(rest, "tl-"):
		if v, ok := parseRadiusToken(rest[3:]); ok {
			radii[0] = v
		}
	case strings.HasPrefix(rest, "tr-"):
		if v, ok := parseRadiusToken(rest[3:]); ok {
			radii[1] = v
		}
	case strings.HasPrefix(rest, "br-"):
		if v, ok := parseRadiusToken(rest[3:]); ok {
			radii[2] = v
		}
	case strings.HasPrefix(rest, "bl-"):
		if v, ok := parseRadiusToken(rest[3:]); ok {
			radii[3] = v
		}
	case strings.HasPrefix(rest, "t-"):
		if v, ok := parseRadiusToken(rest[2:]); ok {
			radii[0], radii[1] = v, v
		}
	case strings.HasPrefix(rest, "b-"):
		if v, ok := parseRadiusToken(rest[2:]); ok {
			radii[2], radii[3] = v, v
		}
	case strings.HasPrefix(rest, "l-"):
		if v, ok := parseRadiusToken(rest[2:]); ok {
			radii[0], radii[3] = v, v
		}
	case strings.HasPrefix(rest, "r-"):
		if v, ok := parseRadiusToken(rest[2:]); ok {
			radii[1], radii[2] = v, v
		}
	default:
		if v, ok := parseRadiusToken(rest); ok {
			*radii = [4]float64{v, v, v, v}
		}
	}
}

func parseRadiusToken(val string) (float64, bool) {
	switch val {
	case "none":
		return 0, true
	case "xs", "sm":
		return 2, true
	case "md":
		return 6, true
	case "lg":
		return 8, true
	case "xl":
		return 12, true
	case "2xl":
		return 16, true
	case "3xl":
		return 24, true
	case "4xl":
		return 32, true
	case "full":
		return 999, true
	}
	if inner, isArb := svgArbitrary(val); isArb {
		return parseCSSLengthVal(inner, true)
	}
	return 0, false
}

func applyBorderToken(widths *[4]float64, borderCol *core.Color, hasBorderCol *bool, rest string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) {
	switch {
	case rest == "t":
		widths[0] = 1
	case rest == "r", rest == "e":
		widths[1] = 1
	case rest == "b":
		widths[2] = 1
	case rest == "l", rest == "s":
		widths[3] = 1
	case rest == "x":
		widths[1], widths[3] = 1, 1
	case rest == "y":
		widths[0], widths[2] = 1, 1
	case strings.HasPrefix(rest, "t-"):
		if w, ok := parseDirectLengthVal(rest[2:], true); ok {
			widths[0] = w
		}
	case strings.HasPrefix(rest, "r-"), strings.HasPrefix(rest, "e-"):
		if w, ok := parseDirectLengthVal(rest[2:], true); ok {
			widths[1] = w
		}
	case strings.HasPrefix(rest, "b-"):
		if w, ok := parseDirectLengthVal(rest[2:], true); ok {
			widths[2] = w
		}
	case strings.HasPrefix(rest, "l-"), strings.HasPrefix(rest, "s-"):
		if w, ok := parseDirectLengthVal(rest[2:], true); ok {
			widths[3] = w
		}
	case strings.HasPrefix(rest, "x-"):
		if w, ok := parseDirectLengthVal(rest[2:], true); ok {
			widths[1], widths[3] = w, w
		}
	case strings.HasPrefix(rest, "y-"):
		if w, ok := parseDirectLengthVal(rest[2:], true); ok {
			widths[0], widths[2] = w, w
		}
	default:
		if w, ok := parseDirectLengthVal(rest, true); ok {
			*widths = [4]float64{w, w, w, w}
		} else if c, _, ok := colorResolveToken(rest, vars, modes, dark, base); ok {
			*borderCol = c
			*hasBorderCol = true
		}
	}
}

func parseBackdropBlurValue(rest string) (float64, bool) {
	switch rest {
	case "none":
		return 0, true
	case "xs":
		return 2, true
	case "sm":
		return 4, true
	case "md":
		return 12, true
	case "lg":
		return 16, true
	case "xl":
		return 24, true
	case "2xl":
		return 40, true
	case "3xl":
		return 64, true
	}
	if inner, isArb := svgArbitrary(rest); isArb {
		return parseCSSLengthVal(inner, true)
	}
	return 0, false
}

func parseOpacityToken(rest string) (float64, bool) {
	if inner, isArb := svgArbitrary(rest); isArb {
		return colorParseOpacity("[" + inner + "]")
	}
	n, err := strconv.ParseFloat(rest, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 100 {
		return 0, false
	}
	return n / 100, true
}

func parseLineClampValue(rest string) (int, bool) {
	if inner, isArb := svgArbitrary(rest); isArb {
		rest = strings.TrimSpace(inner)
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func parseSpacingValue(val string) (float64, bool) {
	if val == "0" {
		return 0, true
	}
	if val == "" || strings.Contains(val, "/") {
		return 0, false
	}
	if inner, isArb := svgArbitrary(val); isArb {
		return parseCSSLengthVal(inner, true)
	}
	n, err := strconv.ParseFloat(val, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 0, false
	}
	return n * 4, true
}

func parseDirectLengthVal(val string, allowZero bool) (float64, bool) {
	if val == "" {
		return 0, false
	}
	if inner, isArb := svgArbitrary(val); isArb {
		return parseCSSLengthVal(inner, allowZero)
	}
	n, err := strconv.ParseFloat(val, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || (!allowZero && n == 0) {
		return 0, false
	}
	return n, true
}

func parseCSSLengthVal(raw string, allowZero bool) (float64, bool) {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "length:"))
	if s == "" {
		return 0, false
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "rem"):
		s = strings.TrimSpace(s[:len(s)-3])
		mult = breakpointRem
	case strings.HasSuffix(s, "em"):
		s = strings.TrimSpace(s[:len(s)-2])
		mult = breakpointRem
	case strings.HasSuffix(s, "px"):
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(s, "pt"):
		s = strings.TrimSpace(s[:len(s)-2])
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || (!allowZero && n == 0) {
		return 0, false
	}
	return n * mult, true
}

func parseStopPercent(s string) (core.Length, bool) {
	p, ok := strings.CutSuffix(s, "%")
	if !ok {
		return core.Length{}, false
	}
	n, err := strconv.ParseFloat(p, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return core.Length{}, false
	}
	return core.Pct(float32(n)), true
}
