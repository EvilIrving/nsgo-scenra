package scenraview

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

const breakpointRem = 16

type breakpointRank struct {
	kind  uint8 // 0 = base, 1 = min-*, 2 = max-*
	width float64
	named bool
	order int
	token string
}

// resolveBreakpoints rewrites responsive Tailwind breakpoint variants in class
// against artboardWidth instead of the host window width. Matching breakpoint
// prefixes are stripped while leaving non-breakpoint variants (such as dark:,
// hover:, active:, focus:) intact; non-matching tokens are dropped. When
// artboardWidth is non-positive or non-finite, class is returned unchanged.
//
// Matching tokens are emitted in Tailwind cascade order (base, then matching
// min-* ascending by width, then matching max-* descending by width with named
// breakpoints after arbitrary ones) so responsive overrides win regardless of
// source token order.
func resolveBreakpoints(class string, artboardWidth float64) string {
	if class == "" || artboardWidth <= 0 || math.IsNaN(artboardWidth) || math.IsInf(artboardWidth, 0) {
		return class
	}
	if !strings.ContainsRune(class, ':') {
		return class
	}

	// Zero-alloc scan: return class unchanged when no token uses a breakpoint variant.
	hasBP := false
	for i := 0; i < len(class); {
		for i < len(class) && isASCIIWhitespace(class[i]) {
			i++
		}
		start := i
		for i < len(class) && !isASCIIWhitespace(class[i]) {
			i++
		}
		if start == i {
			break
		}
		if wordHasBreakpoint(class[start:i]) {
			hasBP = true
			break
		}
	}
	if !hasBP {
		return class
	}

	words := strings.Fields(class)
	items := make([]breakpointRank, 0, len(words))
	var keptVariants []string

	for idx, word := range words {
		if !strings.ContainsRune(word, ':') {
			items = append(items, breakpointRank{order: idx, token: word})
			continue
		}
		variants, utility := splitClassVariantTokens(word)
		if utility == "" || len(variants) == 0 {
			items = append(items, breakpointRank{order: idx, token: word})
			continue
		}

		keptVariants = keptVariants[:0]
		matched := true
		sawBP := false
		var kind uint8
		var minW, maxW float64
		maxNamed := false

		for _, v := range variants {
			w, isMax, named, ok := parseBreakpointVariant(v)
			if !ok {
				keptVariants = append(keptVariants, v)
				continue
			}
			sawBP = true
			if isMax {
				if artboardWidth >= w {
					matched = false
					break
				}
				if kind != 2 || w < maxW || (w == maxW && named) {
					maxW = w
					maxNamed = named
				}
				kind = 2
			} else {
				if artboardWidth < w {
					matched = false
					break
				}
				if w > minW {
					minW = w
				}
				if kind == 0 {
					kind = 1
				}
			}
		}

		if !sawBP {
			items = append(items, breakpointRank{order: idx, token: word})
			continue
		}
		if !matched {
			continue
		}

		var token string
		if len(keptVariants) == 0 {
			token = utility
		} else {
			token = strings.Join(keptVariants, ":") + ":" + utility
		}
		width := minW
		named := false
		if kind == 2 {
			width = maxW
			named = maxNamed
		}
		items = append(items, breakpointRank{
			kind:  kind,
			width: width,
			named: named,
			order: idx,
			token: token,
		})
	}

	if len(items) == 0 {
		return ""
	}

	slices.SortStableFunc(items, func(a, b breakpointRank) int {
		if a.kind != b.kind {
			return int(a.kind) - int(b.kind)
		}
		switch a.kind {
		case 1: // min-*: narrower first so wider overrides.
			if a.width < b.width {
				return -1
			}
			if a.width > b.width {
				return 1
			}
		case 2: // max-*: arbitrary before named, wider first so narrower overrides.
			if a.named != b.named {
				if a.named {
					return 1
				}
				return -1
			}
			if a.width > b.width {
				return -1
			}
			if a.width < b.width {
				return 1
			}
		}
		return a.order - b.order
	})

	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(it.token)
	}
	return b.String()
}

// breakpointKnownClass reports whether word carries at least one valid
// breakpoint variant and its remaining variant/utility tail is recognized by
// NSGo's Tailwind parser.
func breakpointKnownClass(word string) bool {
	if !strings.ContainsRune(word, ':') {
		return false
	}
	variants, utility := splitClassVariantTokens(word)
	if utility == "" || len(variants) == 0 {
		return false
	}
	sawBP := false
	var rest []string
	for _, v := range variants {
		if _, _, _, ok := parseBreakpointVariant(v); ok {
			sawBP = true
			continue
		}
		rest = append(rest, v)
	}
	if !sawBP {
		return false
	}
	tail := utility
	if len(rest) > 0 {
		tail = strings.Join(rest, ":") + ":" + utility
	}
	return len(core.UnknownClasses(tail)) == 0
}

func wordHasBreakpoint(word string) bool {
	if !strings.ContainsRune(word, ':') {
		return false
	}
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
				if _, _, _, ok := parseBreakpointVariant(word[start:i]); ok {
					return true
				}
				start = i + 1
			}
		}
	}
	return false
}

// parseBreakpointVariant parses Tailwind responsive variants matching NSGo's
// default scale (sm: 640, md: 768, lg: 1024, xl: 1280, 2xl: 1536), min-*/max-*
// prefixes, and arbitrary min-[len]/max-[len] widths in px, rem, or em.
func parseBreakpointVariant(v string) (width float64, isMax, named, ok bool) {
	name := v
	switch {
	case strings.HasPrefix(v, "max-"):
		name = v[4:]
		isMax = true
	case strings.HasPrefix(v, "min-"):
		name = v[4:]
	}
	if inner, isArb := svgArbitrary(name); isArb {
		if !strings.HasPrefix(v, "min-") && !strings.HasPrefix(v, "max-") {
			return 0, false, false, false
		}
		w, valid := parseBreakpointLength(inner)
		if !valid {
			return 0, false, false, false
		}
		return w, isMax, false, true
	}
	switch name {
	case "sm":
		return 40 * breakpointRem, isMax, true, true
	case "md":
		return 48 * breakpointRem, isMax, true, true
	case "lg":
		return 64 * breakpointRem, isMax, true, true
	case "xl":
		return 80 * breakpointRem, isMax, true, true
	case "2xl":
		return 96 * breakpointRem, isMax, true, true
	}
	return 0, false, false, false
}

func parseBreakpointLength(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "px"):
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(s, "rem"):
		s = strings.TrimSpace(s[:len(s)-3])
		mult = breakpointRem
	case strings.HasSuffix(s, "em"):
		s = strings.TrimSpace(s[:len(s)-2])
		mult = breakpointRem
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f * mult, true
}

func isASCIIWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}
