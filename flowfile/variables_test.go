package flowfile

import (
	"slices"
	"strings"
	"testing"
)

const sampleVariables = `
modes:
  brand: [coffee, tea]
  density: [comfortable, compact]
variables:
  hue:
    coffee: 55
    tea: 150
  brand:
    light: oklch(0.55 0.15 var(--hue))
    dark: oklch(0.75 0.14 var(--hue))
  accent: shades(#3b82f6)
  surface: color-mix(in srgb, white 50%, black)
  lighter: oklch(from var(--brand) calc(l + 0.1) c h)
  badge:
    default: amber-500
    tea dark: emerald-400
  gutter-base: 16px
  gutter:
    default: var(--gutter-base)
    compact: calc(var(--gutter-base) * 0.75)
  space:
    sm: 0.5rem
    md: max(12px, 1rem)
  radius: 10px
  font-sans: Inter, sans-serif
  ring: var(--primary)
`

func mustVariables(t *testing.T, src string) *Variables {
	t.Helper()
	v, err := ParseVariables([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVariablesResolveByModes(t *testing.T) {
	v := mustVariables(t, sampleVariables)
	outer := func(name string) (Value, bool) {
		if name == "primary" {
			return Value{Kind: ColorValue, Color: Color{0, 0, 0, 1}}, true
		}
		return Value{}, false
	}
	if p := v.Problems(outer); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	if got := v.Defaults(); !slices.Equal(got, []string{"coffee", "comfortable"}) {
		t.Errorf("Defaults = %v", got)
	}
	light := v.Resolve([]string{"light", "coffee", "comfortable"}, outer)
	compact := v.Resolve([]string{"dark", "tea", "compact"}, outer)
	check := func(r Resolved, name, want string) {
		t.Helper()
		got, ok := r.Values[name]
		if !ok {
			t.Errorf("--%s: %s", name, r.Problems[name])
			return
		}
		if got.String() != want {
			t.Errorf("--%s = %s, want %s", name, got, want)
		}
	}
	check(light, "surface", "#808080")
	check(light, "badge", "#fe9a00")
	check(compact, "badge", "#00d492")
	check(light, "gutter", "16px")
	check(compact, "gutter", "12px")
	check(light, "space-sm", "8px")
	check(light, "space-md", "16px")
	check(light, "font-sans", "Inter, sans-serif")
	check(light, "ring", "#000000")
	check(light, "accent", "#3b82f6")
	if a, b := light.Values["brand"], compact.Values["brand"]; a == b || a.Kind != ColorValue {
		t.Errorf("brand does not follow its modes: %v %v", a, b)
	}
	l1, _, h1 := light.Values["brand"].Color.oklch()
	l2, _, h2 := light.Values["lighter"].Color.oklch()
	if d := l2 - l1; d < 0.09 || d > 0.11 || h2-h1 > 1 || h1-h2 > 1 {
		t.Errorf("lighter is not brand lightened: %v %v", light.Values["brand"], light.Values["lighter"])
	}
	if v.Group("space-sm") != "space" || v.Group("accent-500") != "accent" || v.Group("accent") != "" || v.Group("brand") != "" {
		t.Errorf("groups %q %q %q", v.Group("space-sm"), v.Group("accent-500"), v.Group("accent"))
	}
	if src, ok := v.Source("gutter", []string{"light", "tea", "compact"}); !ok || src != "calc(var(--gutter-base) * 0.75)" {
		t.Errorf("Source = %q", src)
	}
	for i, s := range TailwindShades {
		if !v.Has("accent-" + s) {
			t.Fatalf("no accent-%s", s)
		}
		if i > 0 {
			prev, _, _ := light.Values["accent-"+TailwindShades[i-1]].Color.oklch()
			cur, _, _ := light.Values["accent-"+s].Color.oklch()
			if cur >= prev {
				t.Errorf("accent-%s is not darker than the shade before", s)
			}
		}
	}
}

func TestVariableProblems(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"variables:\n  a: var(--b)\n  b: var(--a)\n", "in a loop"},
		{"variables:\n  a: var(--nope)\n", "no variable --nope"},
		{"variables:\n  a: amber-555\n", "unknown word"},
		{"variables:\n  a: calc(1px + 1%)\n", "one unit"},
		{"modes:\n  brand: [a, b]\nvariables:\n  x:\n    a: 1px\n", "no value in"},
		{"modes:\n  brand: [a, b]\nvariables:\n  x:\n    a: 1px\n    b: red-500\n", "keep a variable one kind"},
		{"variables:\n  x:\n    light: 1px\n    dark: red-500\n", "keep a variable one kind"},
		{"variables:\n  x: color-mix(in hsv, white, black)\n", "cannot mix"},
		{"variables:\n  x: oklch(0.5 0.1)\n", "three channels"},
	} {
		v, err := ParseVariables([]byte(c.src))
		if err != nil {
			t.Errorf("%q: %v", c.src, err)
			continue
		}
		if p := strings.Join(v.Problems(nil), "\n"); !strings.Contains(p, c.want) {
			t.Errorf("%q: problems %q, want %q", c.src, p, c.want)
		}
	}
	v, err := ParseVariables([]byte("variables:\n  x:\n    light: 1px\n    dark: 2px\n"))
	if err != nil {
		t.Fatalf("light/dark dimension override failed to parse: %v", err)
	}
	if p := v.Problems(nil); len(p) > 0 {
		t.Fatalf("light/dark dimension override reported problems: %v", p)
	}
}

func TestVariablesFileErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"colors: {}\n", "unknown section"},
		{"modes:\n  brand: [light]\n", "mode of its own"},
		{"modes:\n  a: [x]\n  b: [x]\n", "already the axis a"},
		{"variables:\n  9x: 1px\n", "no variable name"},
		{"variables:\n  a: 1px\n  a: 2px\n", ""},
		{"variables:\n  g:\n    light: 1px\n    big: 2px\n", "is no mode"},
		{"modes:\n  brand: [a, b]\nvariables:\n  x:\n    a b: 1px\n", "two modes of brand"},
		{"variables:\n  x:\n    light: shades(red-500)\n    dark: red-500\n", "some modes only"},
	} {
		_, err := ParseVariables([]byte(c.src))
		if err == nil {
			t.Errorf("%q parsed", c.src)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.src, err, c.want)
		}
	}
}

func TestModesOfDesigns(t *testing.T) {
	v := mustVariables(t, sampleVariables)
	if got := v.WithModes(v.Defaults(), "tea dark"); !slices.Equal(got, []string{"comfortable", "tea", "dark"}) {
		t.Errorf("WithModes = %v", got)
	}
	if p := v.ModeProblems("tea coffee nope"); len(p) != 2 {
		t.Errorf("ModeProblems = %v", p)
	}
	var none *Variables
	if p := none.ModeProblems("dark"); len(p) != 0 {
		t.Errorf("dark is a mode without variables: %v", p)
	}
	src := `component mode="tea"
box name="row" class="p-(--gutter)" mode="compact"
  text "Hi" name="label"
end
variant dense mode="compact" label.mode="dark"
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if f.Screens[0].Mode != "tea" || f.Screens[0].UI[0].Attr("mode") != "compact" {
		t.Errorf("modes not read: %+v", f.Screens[0])
	}
	if got := f.Format(); got != src {
		t.Errorf("Format =\n%s\nwant\n%s", got, src)
	}
	part := Part{UI: f.Screens[0].UI, Variants: f.Screens[0].Variants}
	use := Element{Kind: "use", Text: "row", Attrs: map[string]string{"variant": "dense", "mode": "tea"}}
	if got := UseMode(use, part); got != "compact tea" {
		t.Errorf("UseMode = %q", got)
	}
	if got := Instance(use, part)[0].Children[0].Attr("mode"); got != "dark" {
		t.Errorf("label.mode = %q", got)
	}
	if _, err := Parse("design\nbox mode=\"tea!\"\nend\n"); err == nil {
		t.Error("a mode of no name parsed")
	}
}
