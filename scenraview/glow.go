package scenraview

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

type glowSlot struct {
	set     bool
	cleared bool
	layers  []core.BoxShadow
}

// glowExtractShadows pulls colored arbitrary shadows (shadow-[...], including
// rgba(), 8-digit hex, var(--token), and comma-separated multi-layer lists),
// var-bearing inset-shadow-[...], and glow-<color>/<opacity> utilities out of
// class into native core.BoxShadow slices, respecting dark: overrides.
// Standard Tailwind shadow-sm..shadow-2xl classes remain intact in rest when
// no extracted shadow overrides them.
func glowExtractShadows(class string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) (shadows []core.BoxShadow, rest string) {
	if !strings.Contains(class, "shadow-[") && !strings.Contains(class, "glow-") {
		return nil, class
	}

	words := strings.Fields(class)
	var baseOuter, darkOuter glowSlot
	var baseInset, darkInset glowSlot
	keep := make([]bool, len(words))
	isStdShadow := make([]bool, len(words))
	isDarkStdShadow := make([]bool, len(words))
	isInsetArb := make([]bool, len(words))
	insetArbLayers := make([][]core.BoxShadow, len(words))
	insetArbDark := make([]bool, len(words))
	insetArbHasVar := make([]bool, len(words))
	hasAnyExtractedInsetVar := false

	for i, word := range words {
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
			keep[i] = true
			continue
		}

		if utility == "glow-none" {
			if isDark {
				darkOuter = glowSlot{set: true, cleared: true}
			} else {
				baseOuter = glowSlot{set: true, cleared: true}
			}
			continue
		}
		if spec, isGlow := strings.CutPrefix(utility, "glow-"); isGlow {
			layers, ok := glowFromToken(spec, vars, modes, dark, base)
			if !ok {
				keep[i] = true
				continue
			}
			slot := glowSlot{set: true, cleared: len(layers) == 0, layers: layers}
			if isDark {
				darkOuter = slot
			} else {
				baseOuter = slot
			}
			continue
		}
		if spec, isShadow := strings.CutPrefix(utility, "shadow-"); isShadow {
			if expr, mod, hasMod, ok := glowCutArbitrary(spec); ok {
				layers, valid := glowParseBoxShadows(expr, mod, hasMod, false, vars, modes, dark, base)
				if !valid {
					keep[i] = true
					continue
				}
				if !isDark || dark {
					slot := glowSlot{set: true, cleared: len(layers) == 0, layers: layers}
					if isDark {
						darkOuter = slot
					} else {
						baseOuter = slot
					}
				}
				continue
			}
			if glowIsStandardShadowSize(utility) {
				if isDark {
					darkOuter = glowSlot{set: true, cleared: true}
					isDarkStdShadow[i] = true
				} else {
					baseOuter = glowSlot{set: true, cleared: true}
					isStdShadow[i] = true
				}
				keep[i] = true
				continue
			}
			keep[i] = true
			continue
		}
		if spec, isInset := strings.CutPrefix(utility, "inset-shadow-"); isInset {
			if expr, mod, hasMod, ok := glowCutArbitrary(spec); ok {
				layers, valid := glowParseBoxShadows(expr, mod, hasMod, true, vars, modes, dark, base)
				if !valid {
					keep[i] = true
					continue
				}
				isInsetArb[i] = true
				insetArbDark[i] = isDark
				insetArbLayers[i] = layers
				insetArbHasVar[i] = strings.Contains(expr, "var(")
				if insetArbHasVar[i] && (!isDark || dark) {
					hasAnyExtractedInsetVar = true
				}
				keep[i] = true
				continue
			}
			keep[i] = true
			continue
		}
		keep[i] = true
	}

	outer := baseOuter
	if dark && darkOuter.set {
		outer = darkOuter
	}
	extractOuter := outer.set && !outer.cleared && len(outer.layers) > 0

	if extractOuter || hasAnyExtractedInsetVar {
		for i := range words {
			if !isInsetArb[i] {
				continue
			}
			if insetArbDark[i] && !dark {
				if insetArbHasVar[i] {
					keep[i] = false
				}
				continue
			}
			slot := glowSlot{set: true, cleared: len(insetArbLayers[i]) == 0, layers: insetArbLayers[i]}
			if insetArbDark[i] {
				darkInset = slot
			} else {
				baseInset = slot
			}
			keep[i] = false
		}
	} else {
		for i := range words {
			if isInsetArb[i] && insetArbDark[i] && !dark && insetArbHasVar[i] {
				keep[i] = false
			}
		}
	}

	inset := baseInset
	if dark && darkInset.set {
		inset = darkInset
	}
	extractInset := inset.set && !inset.cleared && len(inset.layers) > 0

	if extractOuter {
		for i := range words {
			if isStdShadow[i] || (dark && isDarkStdShadow[i]) {
				keep[i] = false
			}
		}
	}

	if extractInset || extractOuter {
		if extractInset {
			shadows = append(shadows, inset.layers...)
		}
		if extractOuter {
			shadows = append(shadows, outer.layers...)
		}
	}

	var b strings.Builder
	for i, word := range words {
		if !keep[i] {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(word)
	}
	return shadows, b.String()
}

// glowKnownClass reports whether word is a supported colored/var shadow or
// glow-* utility so unknownClasses does not flag it as drawing nothing.
func glowKnownClass(word string, vars *flowfile.Variables) bool {
	_, utility := splitClassVariantTokens(word)
	utility = strings.Trim(utility, "!")
	if utility == "glow-none" {
		return true
	}
	modes := vars.Defaults()
	if spec, ok := strings.CutPrefix(utility, "glow-"); ok {
		for _, d := range []bool{false, true} {
			if _, valid := glowFromToken(spec, vars, modes, d, nil); valid {
				return true
			}
		}
		return false
	}
	var spec string
	var forceInset bool
	switch {
	case strings.HasPrefix(utility, "shadow-"):
		spec = strings.TrimPrefix(utility, "shadow-")
	case strings.HasPrefix(utility, "inset-shadow-"):
		spec = strings.TrimPrefix(utility, "inset-shadow-")
		forceInset = true
	default:
		return false
	}
	expr, mod, hasMod, ok := glowCutArbitrary(spec)
	if !ok {
		return false
	}
	for _, d := range []bool{false, true} {
		if _, valid := glowParseBoxShadows(expr, mod, hasMod, forceInset, vars, modes, d, nil); valid {
			return true
		}
	}
	return false
}

func glowCutArbitrary(spec string) (expr, mod string, hasMod, ok bool) {
	name, m, hm := svgCutModifier(spec)
	inner, isArb := svgArbitrary(name)
	if !isArb || inner == "" {
		return "", "", false, false
	}
	return inner, m, hm, true
}

func glowIsStandardShadowSize(utility string) bool {
	switch utility {
	case "shadow", "shadow-2xs", "shadow-xs", "shadow-sm", "shadow-md",
		"shadow-lg", "shadow-xl", "shadow-2xl", "shadow-none":
		return true
	}
	return false
}

func glowFromToken(spec string, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) ([]core.BoxShadow, bool) {
	c, _, isCurrent, ok := svgResolveColorToken(spec, vars, modes, dark, base)
	if !ok {
		return nil, false
	}
	if isCurrent {
		return []core.BoxShadow{
			{Blur: 12, DeferredColor: core.CurrentColor.WithAlpha(0.55)},
			{Blur: 27, DeferredColor: core.CurrentColor.WithAlpha(0.30)},
		}, true
	}
	if c == core.Transparent || c&0xff == 0 {
		return nil, true
	}
	if c&0xff == 0xff {
		return []core.BoxShadow{
			{Blur: 12, Color: c.Faded(0.55)},
			{Blur: 27, Color: c.Faded(0.30)},
		}, true
	}
	return []core.BoxShadow{
		{Blur: 12, Color: c},
		{Blur: 27, Color: c.Faded(0.55)},
	}, true
}

func glowParseBoxShadows(expr, mod string, hasMod, forceInset bool, vars *flowfile.Variables, modes []string, dark bool, base *core.Theme) ([]core.BoxShadow, bool) {
	alpha := float32(1)
	if hasMod {
		a, ok := colorParseOpacity(mod)
		if !ok {
			return nil, false
		}
		alpha = float32(a)
	}
	css := svgUnescapeArbitrary(expr)
	if strings.Contains(css, "var(") {
		css = svgResolveVarsWith(css, svgNewVarLookup(vars, modes, dark, base))
		if strings.Contains(css, "var(") {
			return nil, false
		}
	}
	list, err := core.ParseBoxShadows(css)
	if err != nil {
		return nil, false
	}
	for i := range list {
		if forceInset {
			list[i].Inset = true
		}
		if hasMod {
			if list[i].DeferredColor.IsSet() {
				list[i].DeferredColor = list[i].DeferredColor.WithAlpha(alpha)
			} else if list[i].Color != 0 {
				list[i].Color = colorScaleAlpha(list[i].Color, float64(alpha))
			}
		}
	}
	return list, true
}
