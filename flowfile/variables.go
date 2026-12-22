package flowfile

//go:generate go run ../tools/palettegen

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// VariablesFile is a project's variables, at its top: the colors,
// lengths, numbers and words its designs' classes name, as Figma's and
// Sketch's variables, by the theme roles bg-brand or rounded-(--radius)
// name, so a change there reaches every design.
//
//	modes:
//	  brand: [coffee, tea]           # the first of each is the default
//	  density: [comfortable, compact]
//	variables:
//	  hue:
//	    coffee: 55
//	    tea: 150
//	  brand:                         # a value of each mode
//	    light: oklch(0.55 0.15 var(--hue))
//	    dark: oklch(0.75 0.14 var(--hue))
//	  accent: shades(var(--brand))   # accent-50 … accent-950 too
//	  surface: color-mix(in oklch, var(--brand) 8%, white)
//	  gutter:
//	    default: 16px
//	    compact: calc(var(--gutter-base) * 0.75)
//	  gutter-base: 16px
//	  space:                         # a group: space-sm, space-md
//	    sm: 8px
//	    md: 16px
//	  radius: 10px
//	  font-sans: Inter, sans-serif
//
// A value is a CSS value: a color, by hex, by Tailwind's name, such as
// amber-500, or by rgb(), hsl(), oklch() or oklab(), relative colors
// such as oklch(from var(--brand) calc(l + 0.1) c h) among them, or
// color-mix(); a length or a number, worked out by calc(), min(), max(),
// clamp() and round(); or words, such as a font family. var(--name)
// names another variable, or one of the theme's, such as primary.
// shade(color, 600) is a shade of a color at the lightness of
// Tailwind's, and a variable whose value is shades(color) is the color
// and makes one of each shade, as Tailwind's palette has them.
//
// Modes are axes of the project's looks, as Figma's modes, such as its
// brands or densities, besides light and dark, which follow the
// appearance shown: a mapping of modes, or of modes apart by spaces,
// such as "tea dark", gives a value in each, the one naming the most
// modes shown winning, else default. A design, element, use or variant
// shows other modes with mode=, such as mode="tea compact" or mode=dark,
// which reach all it holds.
const VariablesFile = "variables.yaml"

// Appearance is the axis of light and dark, whose mode follows the
// appearance shown unless mode= sets it.
const Appearance = "appearance"

// Axis is an axis of modes: its name and its modes, the first the one
// shown unless mode= shows another.
type Axis struct {
	Name  string
	Modes []string
}

// Variables are a project's variables and the axes of modes their values
// change by.
type Variables struct {
	Axes []Axis
	// Names are the variables' names, in the order the file writes them,
	// those shades() makes after the one making them.
	Names  []string
	defs   map[string]*varNode
	groups map[string]string
}

// varNode is what a variable is: an expression, or a value of each set
// of modes and a default.
type varNode struct {
	line  int
	expr  string
	cases []varCase
}

// varCase is a value of a set of modes, of none for the default.
type varCase struct {
	modes []string
	node  *varNode
}

// ParseVariables reads a project's variables file.
func ParseVariables(data []byte) (*Variables, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	v := &Variables{defs: map[string]*varNode{}, groups: map[string]string{}}
	if len(doc.Content) == 0 {
		return v, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("want a mapping of modes and variables")
	}
	var vars *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, val := root.Content[i], root.Content[i+1]
		switch k.Value {
		case "modes":
			if err := v.readModes(val); err != nil {
				return nil, err
			}
		case "variables":
			vars = val
		default:
			return nil, fmt.Errorf("line %d: unknown section %q; write modes and variables", k.Line, k.Value)
		}
	}
	if vars == nil {
		return v, nil
	}
	if vars.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: variables is a mapping of names to values", vars.Line)
	}
	if err := v.readGroup("", vars); err != nil {
		return nil, err
	}
	return v, nil
}

func (v *Variables) readModes(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: modes is a mapping of axes to their modes, such as brand: [coffee, tea]", n.Line)
	}
	seen := map[string]string{"light": Appearance, "dark": Appearance, "default": ""}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, val := n.Content[i], n.Content[i+1]
		if !ValidName(k.Value) || k.Value == Appearance {
			return fmt.Errorf("line %d: %q is no axis name of letters, digits, _ or -, other than %s", k.Line, k.Value, Appearance)
		}
		if slices.ContainsFunc(v.Axes, func(a Axis) bool { return a.Name == k.Value }) {
			return fmt.Errorf("line %d: two axes are named %s", k.Line, k.Value)
		}
		if val.Kind != yaml.SequenceNode || len(val.Content) == 0 {
			return fmt.Errorf("line %d: %s lists its modes, such as [coffee, tea]", val.Line, k.Value)
		}
		ax := Axis{Name: k.Value}
		for _, m := range val.Content {
			switch {
			case m.Kind != yaml.ScalarNode || !ValidName(m.Value):
				return fmt.Errorf("line %d: %q is no mode name of letters, digits, _ or -", m.Line, m.Value)
			case seen[m.Value] != "" || m.Value == "default":
				what := "the axis " + seen[m.Value]
				if m.Value == "default" || seen[m.Value] == Appearance {
					what = "a mode of its own"
				}
				return fmt.Errorf("line %d: mode %s is already %s; give every mode a name of its own", m.Line, m.Value, what)
			}
			seen[m.Value] = k.Value
			ax.Modes = append(ax.Modes, m.Value)
		}
		v.Axes = append(v.Axes, ax)
	}
	return nil
}

// validVarName reports whether name can name a variable: a letter, then
// letters, digits, _ and -.
func validVarName(name string) bool {
	if name == "" || !isNameStart(name[0]) || name[0] == '_' {
		return false
	}
	for i := range len(name) {
		if !isNameByte(name[i]) {
			return false
		}
	}
	return true
}

// isModeKey says key names modes apart by spaces, or is default.
func (v *Variables) isModeKey(key string) bool {
	words := strings.Fields(key)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if _, ok := v.AxisOf(w); !ok && !(w == "default" && len(words) == 1) {
			return false
		}
	}
	return true
}

// readGroup reads the variables of a mapping, their names after prefix.
func (v *Variables) readGroup(prefix string, n *yaml.Node) error {
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, val := n.Content[i], n.Content[i+1]
		name := prefix + k.Value
		if !validVarName(name) {
			return fmt.Errorf("line %d: %q is no variable name of a letter, then letters, digits, _ and -", k.Line, name)
		}
		if val.Kind == yaml.MappingNode && len(val.Content) > 0 && !v.isModeKey(val.Content[0].Value) {
			for j := 0; j < len(val.Content); j += 2 {
				if v.isModeKey(val.Content[j].Value) {
					return fmt.Errorf("line %d: %s mixes modes with the names of a group; give a group's variables their modes one by one", val.Content[j].Line, name)
				}
			}
			if err := v.readGroup(name+"-", val); err != nil {
				return err
			}
			continue
		}
		node, err := v.readValue(val)
		if err != nil {
			return err
		}
		if err := v.define(name, strings.TrimSuffix(prefix, "-"), node, k.Line); err != nil {
			return err
		}
	}
	return nil
}

// readValue reads a variable's value: an expression, or a mapping of
// modes to values.
func (v *Variables) readValue(n *yaml.Node) (*varNode, error) {
	switch n.Kind {
	case yaml.ScalarNode:
		if strings.TrimSpace(n.Value) == "" {
			return nil, fmt.Errorf("line %d: the variable has no value", n.Line)
		}
		return &varNode{line: n.Line, expr: n.Value}, nil
	case yaml.MappingNode:
		node := &varNode{line: n.Line}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, val := n.Content[i], n.Content[i+1]
			if !v.isModeKey(k.Value) {
				return nil, fmt.Errorf("line %d: %q is no mode; write a value of the modes of modes:, light, dark or default", k.Line, k.Value)
			}
			c := varCase{}
			if k.Value != "default" {
				c.modes = strings.Fields(k.Value)
				if axis := v.twoOfAxis(c.modes); axis != "" {
					return nil, fmt.Errorf("line %d: %q names two modes of %s, which never show together", k.Line, k.Value, axis)
				}
			}
			inner, err := v.readValue(val)
			if err != nil {
				return nil, err
			}
			c.node = inner
			node.cases = append(node.cases, c)
		}
		return node, nil
	}
	return nil, fmt.Errorf("line %d: a value is a CSS value, or a mapping of modes to values", n.Line)
}

// twoOfAxis is the axis two of modes are of, "" when none.
func (v *Variables) twoOfAxis(modes []string) string {
	seen := map[string]bool{}
	for _, m := range modes {
		axis, _ := v.AxisOf(m)
		if seen[axis] {
			return axis
		}
		seen[axis] = true
	}
	return ""
}

// define names node, of the group group, making the shades of a
// shades() value, which are the group of their color.
func (v *Variables) define(name, group string, node *varNode, line int) error {
	add := func(name string, node *varNode) error {
		if _, taken := v.defs[name]; taken {
			return fmt.Errorf("line %d: two variables are named %s", line, name)
		}
		v.defs[name] = node
		v.Names = append(v.Names, name)
		if group != "" {
			v.groups[name] = group
		}
		return nil
	}
	shaded, plain := 0, 0
	node.leaves(func(n *varNode) {
		if _, ok := shadesOf(n.expr); ok {
			shaded++
		} else {
			plain++
		}
	})
	if shaded == 0 {
		return add(name, node)
	}
	if plain > 0 {
		return fmt.Errorf("line %d: %s makes shades in some modes only; use shades() in every mode or none", line, name)
	}
	if err := add(name, node.mapLeaves(func(e string) string { c, _ := shadesOf(e); return c })); err != nil {
		return err
	}
	if group == "" {
		group = name
	}
	for _, s := range TailwindShades {
		if err := add(name+"-"+s, node.mapLeaves(func(e string) string { c, _ := shadesOf(e); return "shade(" + c + ", " + s + ")" })); err != nil {
			return err
		}
	}
	return nil
}

// shadesOf is the color of shades(color), when expr is one.
func shadesOf(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	inner, ok := strings.CutPrefix(expr, "shades(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return "", false
	}
	return strings.TrimSuffix(inner, ")"), true
}

func (n *varNode) leaves(fn func(*varNode)) {
	if n.cases == nil {
		fn(n)
	}
	for _, c := range n.cases {
		c.node.leaves(fn)
	}
}

func (n *varNode) mapLeaves(fn func(string) string) *varNode {
	out := &varNode{line: n.line}
	if n.cases == nil {
		out.expr = fn(n.expr)
		return out
	}
	for _, c := range n.cases {
		out.cases = append(out.cases, varCase{modes: c.modes, node: c.node.mapLeaves(fn)})
	}
	return out
}

// AxisOf is the axis of mode: appearance for light and dark, else the
// axis declaring it; false for none. v may be nil.
func (v *Variables) AxisOf(mode string) (string, bool) {
	if mode == "light" || mode == "dark" {
		return Appearance, true
	}
	if v == nil {
		return "", false
	}
	for _, a := range v.Axes {
		if slices.Contains(a.Modes, mode) {
			return a.Name, true
		}
	}
	return "", false
}

// Defaults are the modes shown where mode= shows no other: the first of
// each axis, but for appearance, which follows the one shown.
func (v *Variables) Defaults() []string {
	if v == nil {
		return nil
	}
	var out []string
	for _, a := range v.Axes {
		out = append(out, a.Modes[0])
	}
	return out
}

// WithModes is modes with those mode= words shows in their place, each
// replacing the mode of its axis; words naming no mode are left out.
func (v *Variables) WithModes(modes []string, words string) []string {
	out := slices.Clone(modes)
	for _, w := range strings.Fields(words) {
		axis, ok := v.AxisOf(w)
		if !ok {
			continue
		}
		out = slices.DeleteFunc(out, func(m string) bool { a, _ := v.AxisOf(m); return a == axis })
		out = append(out, w)
	}
	return out
}

// ModeProblems are what is wrong with the words of a mode=: modes no axis
// has, and two of one axis.
func (v *Variables) ModeProblems(words string) []string {
	var out []string
	var known []string
	for _, w := range strings.Fields(words) {
		if _, ok := v.AxisOf(w); !ok {
			var all []string
			if v != nil {
				for _, a := range v.Axes {
					all = append(all, a.Modes...)
				}
			}
			all = append(all, "light", "dark")
			out = append(out, fmt.Sprintf("mode %q: there is no such mode; use %s, or declare it under modes: in %s", w, strings.Join(all, ", "), VariablesFile))
			continue
		}
		known = append(known, w)
	}
	if axis := v.twoOfAxis(known); axis != "" {
		out = append(out, fmt.Sprintf("mode=%q shows two modes of %s; show one", words, axis))
	}
	return out
}

// loopMsg starts the problem of variables naming each other, and needsMsg
// that of one naming another without a value, whose own problem tells.
const (
	loopMsg  = "variables name each other in a loop"
	needsMsg = "needs "
)

// Resolved are the variables' values in some modes, by name, and why
// those that have none do not.
type Resolved struct {
	Values   map[string]Value
	Problems map[string]string
}

// Resolve works the variables out in modes, one of each axis and light
// or dark; outer gives the values of variables the file does not have,
// such as the theme's colors, and may be nil.
func (v *Variables) Resolve(modes []string, outer func(name string) (Value, bool)) Resolved {
	r := Resolved{Values: map[string]Value{}, Problems: map[string]string{}}
	if v == nil {
		return r
	}
	busy := map[string]bool{}
	var get func(name string) (Value, error)
	get = func(name string) (Value, error) {
		if val, ok := r.Values[name]; ok {
			return val, nil
		}
		if msg, ok := r.Problems[name]; ok {
			if strings.HasPrefix(msg, loopMsg) {
				return Value{}, errors.New(msg)
			}
			return Value{}, fmt.Errorf("%s--%s, which has no value", needsMsg, name)
		}
		node, ok := v.defs[name]
		if !ok {
			if outer != nil {
				if val, ok := outer(name); ok {
					return val, nil
				}
			}
			return Value{}, fmt.Errorf("there is no variable --%s", name)
		}
		if busy[name] {
			return Value{}, fmt.Errorf("%s, through --%s", loopMsg, name)
		}
		busy[name] = true
		defer delete(busy, name)
		leaf, err := node.pick(modes)
		var val Value
		if err == nil {
			val, err = evalExpr(leaf.expr, &exprEnv{lookup: get})
		}
		if err != nil {
			r.Problems[name] = err.Error()
			return Value{}, err
		}
		r.Values[name] = val
		return val, nil
	}
	for _, name := range v.Names {
		get(name)
	}
	return r
}

// pick is the expression of n in modes: of the case naming the most of
// them, and naming none but them, else of the default.
func (n *varNode) pick(modes []string) (*varNode, error) {
	for n.cases != nil {
		best, most := -1, -1
		for i, c := range n.cases {
			if len(c.modes) > most && !slices.ContainsFunc(c.modes, func(m string) bool { return !slices.Contains(modes, m) }) {
				best, most = i, len(c.modes)
			}
		}
		if best < 0 {
			return nil, fmt.Errorf("no value in %s; give one of these modes, or default", strings.Join(modes, " "))
		}
		n = n.cases[best].node
	}
	return n, nil
}

// maxModeSets bounds the sets of modes Problems works the variables out
// in, so many axes do not take long.
const maxModeSets = 256

// ModeSets are the sets of modes the variables may show in, one of each
// axis and light or dark, up to a bound.
func (v *Variables) ModeSets() [][]string {
	sets := [][]string{{"light"}, {"dark"}}
	if v == nil {
		return sets
	}
	for _, a := range v.Axes {
		var next [][]string
		for _, s := range sets {
			for _, m := range a.Modes {
				if len(next) < maxModeSets {
					next = append(next, append(slices.Clone(s), m))
				}
			}
		}
		sets = next
	}
	return sets
}

// Problems are what is wrong with the variables in any modes they show
// in: values that do not work out and those of different kinds in
// different modes. Colors, lengths, numbers, radii, opacities, shadows,
// and strings may all override across light, dark, and custom modes as
// long as each variable keeps one ValueKind.
func (v *Variables) Problems(outer func(name string) (Value, bool)) []string {
	if v == nil {
		return nil
	}
	var out []string
	told := map[string]bool{}
	kinds := map[string]ValueKind{}
	tell := func(name, msg string) {
		if !told[name] {
			told[name] = true
			out = append(out, fmt.Sprintf("--%s (line %d): %s", name, v.defs[name].line, msg))
		}
	}
	for _, set := range v.ModeSets() {
		r := v.Resolve(set, outer)
		for _, name := range v.Names {
			if msg, ok := r.Problems[name]; ok {
				if !strings.HasPrefix(msg, needsMsg) {
					tell(name, msg)
				}
				continue
			}
			val := r.Values[name]
			if k, ok := kinds[name]; ok && k != val.Kind {
				tell(name, fmt.Sprintf("is %s in %s but %s in another mode; keep a variable one kind", kindName(val.Kind), strings.Join(set, " "), kindName(k)))
			}
			kinds[name] = val.Kind
		}
	}
	slices.Sort(out)
	return out
}

func kindName(k ValueKind) string {
	switch k {
	case ColorValue:
		return "a color"
	case LengthValue:
		return "a length"
	case NumberValue:
		return "a number"
	}
	return "words"
}

// Group is the group of the variable name: the mapping it is in, such as
// space for space-sm, or the color shades() made it of; "" for none.
func (v *Variables) Group(name string) string {
	if v == nil {
		return ""
	}
	return v.groups[name]
}

// Source is the expression the variable name has in modes, as the file
// writes it, and false when it has none there.
func (v *Variables) Source(name string, modes []string) (string, bool) {
	if v == nil || v.defs[name] == nil {
		return "", false
	}
	leaf, err := v.defs[name].pick(modes)
	if err != nil {
		return "", false
	}
	return leaf.expr, true
}

// Has says the file has a variable of name.
func (v *Variables) Has(name string) bool {
	if v == nil {
		return false
	}
	_, ok := v.defs[name]
	return ok
}

// RGBAColor is the color 0xRRGGBBAA.
func RGBAColor(v uint32) Color { return colorOf(v) }
