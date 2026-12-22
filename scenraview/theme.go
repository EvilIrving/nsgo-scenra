package scenraview

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// A project's variables draw as NSGo themes: in the modes a design and
// the elements around one show, each variable that is a color is a role
// of the theme's light and dark palettes, as bg-brand names it, and the
// others its tokens, as p-(--gutter) does, so classes name them as they
// name the theme's own. Only colors follow light and dark, as NSGo's
// tokens are one for both. NSGo takes tokens in few classes, so a class
// naming a length or a number, such as p-(--gutter), draws as one of its
// value, p-[16px].

// variables are the project's variables, nil without a variables file
// or with one that does not read.
func (a assets) variables() *flowfile.Variables { return a[flowfile.VariablesFile].vars }

// themeKey keys the themes made of a project's variables in some modes.
type themeKey struct {
	vars  *flowfile.Variables
	modes string
}

// themes keeps the themes made lately, as each element showing modes
// asks for one.
var themes = struct {
	sync.Mutex
	m map[themeKey]*core.Theme
}{m: map[themeKey]*core.Theme{}}

// themeOf is NSGo's theme with the variables in modes, those of axes
// other than appearance, which the theme's two palettes give.
func themeOf(vars *flowfile.Variables, modes []string) *core.Theme {
	modes = slices.DeleteFunc(slices.Clone(modes), func(m string) bool { return m == "light" || m == "dark" })
	key := themeKey{vars, strings.Join(modes, " ")}
	themes.Lock()
	defer themes.Unlock()
	if t, ok := themes.m[key]; ok {
		return t
	}
	if len(themes.m) > 64 {
		clear(themes.m)
	}
	base := core.DefaultTheme()
	t := base.Clone()
	if t.Tokens == nil {
		t.Tokens = map[string]string{}
	}
	for _, dark := range []bool{false, true} {
		p, mode := &t.Light, "light"
		if dark {
			p, mode = &t.Dark, "dark"
		}
		r := vars.Resolve(append(slices.Clone(modes), mode), themeColors(base, dark))
		for _, name := range vars.Names {
			v, ok := r.Values[name]
			switch {
			case !ok:
			case v.Kind == flowfile.ColorValue:
				p.SetColor(name, core.Color(v.Color.RGBA()))
			case !dark:
				t.Tokens[name] = v.String()
			}
		}
		var accentColor core.Color
		explicitAccent := false
		for _, cand := range []string{"accent", "brand", "primary", "cta"} {
			v, ok := r.Values[cand]
			if !ok || v.Kind != flowfile.ColorValue {
				continue
			}
			accentColor = core.Color(v.Color.RGBA())
			explicitAccent = cand == "accent"
			break
		}
		if accentColor != 0 {
			if !explicitAccent {
				p.Accent = accentColor
			}
			if v, ok := r.Values["accentFill"]; !ok || v.Kind != flowfile.ColorValue {
				p.SetColor("accentFill", accentColor)
			}
			if v, ok := r.Values["accentText"]; !ok || v.Kind != flowfile.ColorValue {
				p.AccentText = ensureContrast(core.RGB(0xffffff), accentColor, 4.5)
			}
			if v, ok := r.Values["selection"]; !ok || v.Kind != flowfile.ColorValue {
				p.Selection = accentColor.Faded(0.22)
			}
			if v, ok := r.Values["focus"]; !ok || v.Kind != flowfile.ColorValue {
				p.Focus = accentColor.Faded(0.65)
			}
		}
	}
	if r, ok := t.Tokens["radius"]; ok {
		var px float32
		if _, err := fmt.Sscanf(strings.TrimSuffix(r, "px"), "%g", &px); err == nil {
			t.Radius = core.Points(px)
		}
	}
	fonts := map[string]string{}
	if s, ok := t.Tokens["font-sans"]; ok && s != "" {
		t.Sans = s
		fonts["sans"] = s
	}
	if s, ok := t.Tokens["font-serif"]; ok && s != "" {
		fonts["serif"] = s
	}
	if m, ok := t.Tokens["font-mono"]; ok && m != "" {
		t.Mono = m
		fonts["mono"] = m
	}
	if len(fonts) > 0 {
		if data, err := json.Marshal(map[string]any{"fontFamily": fonts}); err == nil {
			if tw, err := core.ParseTailwind(data); err == nil {
				t.Tailwind = tw
			}
		}
	}
	themes.m[key] = t
	return t
}

// themeColors gives variables the colors of theme in light or dark, so
// var(--primary) names the theme's primary.
func themeColors(theme *core.Theme, dark bool) func(name string) (flowfile.Value, bool) {
	p := theme.Light
	if dark {
		p = theme.Dark
	}
	return func(name string) (flowfile.Value, bool) {
		c, ok := p.Color(name)
		if !ok {
			return flowfile.Value{}, false
		}
		return flowfile.Value{Kind: flowfile.ColorValue, Color: flowfile.RGBAColor(uint32(c))}, true
	}
}

// modal shows what build draws in the modes words shows over modes, those
// of what holds it: the theme of the variables in them, and light or dark
// when words or base names one (words wins over base). It calls build
// directly where words and base show nothing new and there are no variables.
func modal(cx *core.Scope, build func(*core.Scope) core.Node, vars *flowfile.Variables, modes []string, words string, base core.Appearance) core.Node {
	appearance := base
	for _, w := range strings.Fields(words) {
		switch w {
		case "light":
			appearance = core.AppearanceLight
		case "dark":
			appearance = core.AppearanceDark
		}
	}
	if vars == nil && appearance == core.AppearanceSystem {
		return build(cx)
	}
	var theme *core.Theme
	if vars != nil {
		theme = themeOf(vars, modes)
	}
	return core.Func(func(cx *core.Scope) core.Node {
		if theme != nil {
			cx.SetTheme(theme)
		}
		if appearance != core.AppearanceSystem {
			cx.SetSubtreeAppearance(appearance)
		}
		return build(cx)
	})
}

// knownByVariables says class, which NSGo's default theme does not know,
// names a variable of vars as a theme's color or token, such as bg-brand,
// text-brand-600/50 or p-(--gutter), which draws once the variables are
// the theme.
func knownByVariables(class string, vars *flowfile.Variables) bool {
	if vars == nil {
		return false
	}
	utility := class
	if i := strings.LastIndex(class, ":"); i >= 0 && !strings.Contains(class[i:], "]") {
		utility = class[i+1:]
	}
	utility = strings.Trim(utility, "!")
	for _, name := range vars.Names {
		if strings.Contains(utility, "(--"+name+")") {
			for _, stand := range []string{"(--primary)", "[1px]", "[1]"} {
				if len(core.UnknownClasses(strings.Replace(utility, "(--"+name+")", stand, 1))) == 0 {
					return true
				}
			}
		}
		base, _, _ := strings.Cut(utility, "/")
		if strings.HasSuffix(base, "-"+name) {
			stood := base[:len(base)-len(name)] + "primary" + utility[len(base):]
			if len(core.UnknownClasses(stood)) == 0 {
				return true
			}
		}
	}
	return false
}

// classes are the classes of s as they draw in the modes sel shows: each
// (--name) of a variable that is a length or a number as its value in
// brackets, as NSGo takes those only in a few classes.
func (sel selection) classes(s string) string {
	vars := sel.assets.variables()
	if vars == nil || !strings.Contains(s, "(--") {
		return s
	}
	return withTokens(s, themeOf(vars, sel.modes).Tokens)
}

// withTokens is s with each (--name) of tokens that is one word written
// [value] instead.
func withTokens(s string, tokens map[string]string) string {
	var b strings.Builder
	for {
		at := strings.Index(s, "(--")
		if at < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := strings.IndexByte(s[at:], ')')
		if end < 0 {
			b.WriteString(s)
			return b.String()
		}
		name := s[at+3 : at+end]
		v, ok := tokens[name]
		if ok && v != "" && !strings.ContainsAny(v, " ,()[]") {
			b.WriteString(s[:at] + "[" + v + "]")
		} else {
			b.WriteString(s[:at+end+1])
		}
		s = s[at+end+1:]
	}
}
