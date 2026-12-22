package flowfile

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ValueKind is what a variable's value is.
type ValueKind uint8

const (
	// StringValue is words no other kind reads, such as a font family.
	StringValue ValueKind = iota
	ColorValue
	// LengthValue is a length in pixels, which classes such as
	// p-(--gutter) take.
	LengthValue
	// NumberValue is a number, a percentage or an angle, by its Unit.
	NumberValue
)

// Value is what a variable holds in some modes.
type Value struct {
	Kind  ValueKind
	Color Color
	// Num is a length's pixels or a number; Unit is "", "%" or "deg" for
	// a number.
	Num  float64
	Unit string
	Str  string
}

// String is v as CSS writes it, as NSGo's theme tokens take it.
func (v Value) String() string {
	switch v.Kind {
	case ColorValue:
		return v.Color.String()
	case LengthValue:
		return formatNum(v.Num) + "px"
	case NumberValue:
		return formatNum(v.Num) + v.Unit
	}
	return v.Str
}

func formatNum(f float64) string {
	return strconv.FormatFloat(math.Round(f*10000)/10000, 'f', -1, 64)
}

// exprToken is a word of a value: a number with its unit, a hex color, a
// word, a function's name with its (, or punctuation.
type exprToken struct {
	kind  byte // 'n' number, '#' hex, 'w' word, 'f' function, or the punctuation itself
	text  string
	num   float64
	unit  string
	space bool // white space came before it
}

func isNameStart(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isNameByte(c byte) bool  { return isNameStart(c) || c == '-' || c >= '0' && c <= '9' }
func isDigit(c byte) bool     { return c >= '0' && c <= '9' }

// lexExpr splits a value into its words.
func lexExpr(s string) ([]exprToken, error) {
	var out []exprToken
	space := false
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			space = true
			i++
			continue
		case c == '#':
			j := i + 1
			for j < len(s) && isNameByte(s[j]) {
				j++
			}
			out = append(out, exprToken{kind: '#', text: s[i+1 : j], space: space})
			i = j
		case isDigit(c) || c == '.' && i+1 < len(s) && isDigit(s[i+1]) ||
			(c == '-' || c == '+') && i+1 < len(s) && (isDigit(s[i+1]) || s[i+1] == '.') && signStarts(out, space):
			j := i + 1
			for j < len(s) && (isDigit(s[j]) || s[j] == '.') {
				j++
			}
			if j < len(s) && (s[j] == 'e' || s[j] == 'E') && j+1 < len(s) && (isDigit(s[j+1]) || (s[j+1] == '-' || s[j+1] == '+') && j+2 < len(s) && isDigit(s[j+2])) {
				j += 2
				for j < len(s) && isDigit(s[j]) {
					j++
				}
			}
			n, err := strconv.ParseFloat(s[i:j], 64)
			if err != nil {
				return nil, fmt.Errorf("%q is no number", s[i:j])
			}
			k := j
			if k < len(s) && s[k] == '%' {
				k++
			} else {
				for k < len(s) && (s[k] >= 'a' && s[k] <= 'z') {
					k++
				}
			}
			out = append(out, exprToken{kind: 'n', num: n, unit: s[j:k], text: s[i:k], space: space})
			i = k
		case isNameStart(c) || c == '-' && i+1 < len(s) && (isNameStart(s[i+1]) || s[i+1] == '-'):
			j := i + 1
			for j < len(s) && isNameByte(s[j]) {
				j++
			}
			kind := byte('w')
			if j < len(s) && s[j] == '(' {
				kind = 'f'
				j++
			}
			out = append(out, exprToken{kind: kind, text: strings.TrimSuffix(s[i:j], "("), space: space})
			i = j
		case strings.IndexByte("()+-*/,", c) >= 0:
			out = append(out, exprToken{kind: c, text: string(c), space: space})
			i++
		default:
			return nil, fmt.Errorf("unexpected %q", string(c))
		}
		space = false
	}
	return out, nil
}

// signStarts says a sign after the words before starts a number rather
// than being an operator: nothing comes before it that it could take
// from, or it follows a space without one after it, as calc needs one.
func signStarts(before []exprToken, space bool) bool {
	if len(before) == 0 {
		return true
	}
	switch before[len(before)-1].kind {
	case '(', ',', '/', '*', '+', '-', 'f':
		return true
	}
	return space
}

// exprEnv is what a value refers to: variables by name, which lookup
// works out, and the channels of the color a relative color starts from.
type exprEnv struct {
	lookup   func(name string) (Value, error)
	channels map[string]Value
}

type exprParser struct {
	toks []exprToken
	i    int
	env  *exprEnv
}

// evalExpr works a value out: a color, a length, a number, an
// expression of them, a CSS box-shadow using rgb/rgba/hsl/hsla colors,
// or else, when it is plain words without functions, the words.
func evalExpr(s string, env *exprEnv) (Value, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Value{}, errors.New("no value")
	}
	toks, lexErr := lexExpr(s)
	err := lexErr
	if lexErr == nil {
		p := &exprParser{toks: toks, env: env}
		var v Value
		v, err = p.sum()
		if err == nil && p.i < len(p.toks) {
			err = fmt.Errorf("unexpected %q", p.toks[p.i].text)
		}
		if err == nil {
			return v, nil
		}
		if isShadowExpr(toks, env) {
			return Value{Kind: StringValue, Str: s}, nil
		}
	}
	if !strings.ContainsAny(s, "()") && !looksLikeColor(s) {
		return Value{Kind: StringValue, Str: s}, nil
	}
	return Value{}, err
}

// isShadowExpr reports whether toks forms one or more comma-separated CSS
// shadow layers containing at least one valid rgb/rgba/hsl/hsla color call.
func isShadowExpr(toks []exprToken, env *exprEnv) bool {
	if len(toks) == 0 {
		return false
	}
	safeEnv := env
	if safeEnv == nil || safeEnv.lookup == nil {
		safeEnv = &exprEnv{lookup: func(name string) (Value, error) {
			return Value{}, fmt.Errorf("there is no variable --%s", name)
		}}
	}
	readShadowColor := func(i int) (next int, isFunc bool, ok bool) {
		if i >= len(toks) {
			return 0, false, false
		}
		t := toks[i]
		switch t.kind {
		case 'f':
			switch t.text {
			case "rgb", "rgba", "hsl", "hsla":
				if i+1 < len(toks) && toks[i+1].kind == 'w' && toks[i+1].text == "from" {
					return 0, false, false
				}
				sp := &exprParser{toks: toks, i: i + 1, env: safeEnv}
				if _, err := sp.colorFunc(strings.TrimSuffix(t.text, "a")); err != nil {
					return 0, false, false
				}
				return sp.i, true, true
			}
		case '#':
			if _, ok := hexColor(t.text); ok {
				return i + 1, false, true
			}
		case 'w':
			if _, ok := namedColor(t.text); ok {
				return i + 1, false, true
			}
		}
		return 0, false, false
	}
	isShadowLen := func(t exprToken) bool {
		if t.kind != 'n' {
			return false
		}
		switch t.unit {
		case "px", "rem", "em", "pt":
			return true
		case "":
			return t.num == 0
		}
		return false
	}

	i := 0
	sawColorFunc := false
	for {
		if i >= len(toks) {
			return false
		}
		if toks[i].kind == 'w' && toks[i].text == "inset" {
			i++
		}
		sawColor := false
		if next, isFunc, ok := readShadowColor(i); ok {
			i = next
			sawColor = true
			sawColorFunc = sawColorFunc || isFunc
		}
		lenCount := 0
		for i < len(toks) && isShadowLen(toks[i]) {
			lenCount++
			i++
		}
		if lenCount < 2 || lenCount > 4 {
			return false
		}
		if !sawColor {
			next, isFunc, ok := readShadowColor(i)
			if !ok {
				return false
			}
			i = next
			sawColorFunc = sawColorFunc || isFunc
		}
		if i == len(toks) {
			return sawColorFunc
		}
		if toks[i].kind != ',' {
			return false
		}
		i++
	}
}

// looksLikeColor says s is one word that reads as a color of Tailwind's
// palette but is not, such as a misspelled one, which is no string.
func looksLikeColor(s string) bool {
	if strings.HasPrefix(s, "#") {
		return true
	}
	hue, shade, ok := strings.Cut(s, "-")
	if !ok || strings.ContainsAny(s, " ,") {
		return false
	}
	if _, err := strconv.Atoi(shade); err != nil {
		return false
	}
	_, known := tailwindPalette[hue]
	return known
}

// unknownWord is a word a value has that means nothing there.
type unknownWord struct{ word string }

func (e *unknownWord) Error() string {
	return fmt.Sprintf("unknown word %q; name a variable with var(--name), or a color such as amber-500", e.word)
}

func (p *exprParser) peek() (exprToken, bool) {
	if p.i < len(p.toks) {
		return p.toks[p.i], true
	}
	return exprToken{}, false
}

func (p *exprParser) next() (exprToken, error) {
	t, ok := p.peek()
	if !ok {
		return t, errors.New("the value ends too soon")
	}
	p.i++
	return t, nil
}

func (p *exprParser) expect(kind byte) error {
	t, err := p.next()
	if err != nil {
		return fmt.Errorf("want %q, %w", string(kind), err)
	}
	if t.kind != kind {
		return fmt.Errorf("want %q, not %q", string(kind), t.text)
	}
	return nil
}

// sum reads additions and subtractions of products.
func (p *exprParser) sum() (Value, error) {
	v, err := p.product()
	if err != nil {
		return v, err
	}
	for {
		t, ok := p.peek()
		if !ok || t.kind != '+' && t.kind != '-' {
			return v, nil
		}
		p.i++
		w, err := p.product()
		if err != nil {
			return v, err
		}
		if v, err = arith(t.kind, v, w); err != nil {
			return v, err
		}
	}
}

// product reads multiplications and divisions of terms.
func (p *exprParser) product() (Value, error) {
	v, err := p.term()
	if err != nil {
		return v, err
	}
	for {
		t, ok := p.peek()
		if !ok || t.kind != '*' && t.kind != '/' {
			return v, nil
		}
		p.i++
		w, err := p.term()
		if err != nil {
			return v, err
		}
		if v, err = arith(t.kind, v, w); err != nil {
			return v, err
		}
	}
}

// term reads a number, a color, a word, a function or a sum in brackets.
func (p *exprParser) term() (Value, error) {
	t, err := p.next()
	if err != nil {
		return Value{}, err
	}
	switch t.kind {
	case 'n':
		return number(t)
	case '#':
		c, ok := hexColor(t.text)
		if !ok {
			return Value{}, fmt.Errorf("#%s is no hex color", t.text)
		}
		return Value{Kind: ColorValue, Color: c}, nil
	case 'w':
		if v, ok := p.env.channels[t.text]; ok {
			return v, nil
		}
		if c, ok := namedColor(t.text); ok {
			return Value{Kind: ColorValue, Color: c}, nil
		}
		return Value{}, &unknownWord{t.text}
	case '(':
		v, err := p.sum()
		if err != nil {
			return v, err
		}
		return v, p.expect(')')
	case '-':
		v, err := p.term()
		if err != nil {
			return v, err
		}
		if v.Kind != NumberValue && v.Kind != LengthValue {
			return v, errors.New("only a number or a length takes a minus")
		}
		v.Num = -v.Num
		return v, nil
	case 'f':
		return p.call(t.text)
	}
	return Value{}, fmt.Errorf("unexpected %q", t.text)
}

// number is the value of a number token, lengths in pixels as NSGo
// reads them and angles in degrees.
func number(t exprToken) (Value, error) {
	switch t.unit {
	case "", "%":
		return Value{Kind: NumberValue, Num: t.num, Unit: t.unit}, nil
	case "px":
		return Value{Kind: LengthValue, Num: t.num}, nil
	case "rem", "em":
		return Value{Kind: LengthValue, Num: t.num * 16}, nil
	case "pt":
		return Value{Kind: LengthValue, Num: t.num * 4 / 3}, nil
	case "deg":
		return Value{Kind: NumberValue, Num: t.num, Unit: "deg"}, nil
	case "turn":
		return Value{Kind: NumberValue, Num: t.num * 360, Unit: "deg"}, nil
	case "rad":
		return Value{Kind: NumberValue, Num: t.num * 180 / math.Pi, Unit: "deg"}, nil
	}
	return Value{}, fmt.Errorf("unknown unit in %q; use px, rem, pt, %%, deg or none", t.text)
}

// arith is a op b, of numbers and lengths as calc() works them out.
func arith(op byte, a, b Value) (Value, error) {
	numeric := func(v Value) bool { return v.Kind == NumberValue || v.Kind == LengthValue }
	if !numeric(a) || !numeric(b) {
		return Value{}, fmt.Errorf("%s %c %s: only numbers and lengths take arithmetic", a, op, b)
	}
	plain := func(v Value) bool { return v.Kind == NumberValue && v.Unit == "" }
	switch op {
	case '+', '-':
		if a.Kind != b.Kind || a.Unit != b.Unit {
			return Value{}, fmt.Errorf("%s %c %s: add only values of one unit", a, op, b)
		}
		if op == '-' {
			b.Num = -b.Num
		}
		a.Num += b.Num
		return a, nil
	case '*':
		switch {
		case plain(b):
			a.Num *= b.Num
			return a, nil
		case plain(a):
			b.Num *= a.Num
			return b, nil
		}
		return Value{}, fmt.Errorf("%s * %s: multiply by a number without a unit", a, b)
	default:
		if b.Num == 0 {
			return Value{}, fmt.Errorf("%s / %s divides by zero", a, b)
		}
		switch {
		case plain(b):
			a.Num /= b.Num
			return a, nil
		case a.Kind == b.Kind && a.Unit == b.Unit:
			return Value{Kind: NumberValue, Num: a.Num / b.Num}, nil
		}
		return Value{}, fmt.Errorf("%s / %s: divide by a number, or by a value of the same unit", a, b)
	}
}

// args reads the arguments of a function apart by commas, each a sum, up
// to its ).
func (p *exprParser) args() ([]Value, error) {
	var out []Value
	for {
		v, err := p.sum()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		t, err := p.next()
		if err != nil {
			return nil, err
		}
		switch t.kind {
		case ')':
			return out, nil
		case ',':
		default:
			return nil, fmt.Errorf("unexpected %q; arguments go apart by commas", t.text)
		}
	}
}

// call reads the rest of the function name, after its (.
func (p *exprParser) call(name string) (Value, error) {
	switch name {
	case "var":
		return p.variable()
	case "calc":
		v, err := p.sum()
		if err != nil {
			return v, err
		}
		return v, p.expect(')')
	case "min", "max", "clamp", "round":
		args, err := p.args()
		if err != nil {
			return Value{}, err
		}
		return mathFunc(name, args)
	case "rgb", "rgba", "hsl", "hsla", "oklch", "oklab":
		return p.colorFunc(strings.TrimSuffix(name, "a"))
	case "color-mix":
		return p.colorMix()
	case "shade":
		args, err := p.args()
		if err != nil {
			return Value{}, err
		}
		if len(args) != 2 || args[0].Kind != ColorValue || args[1].Kind != NumberValue {
			return Value{}, errors.New("shade takes a color and a shade, such as shade(var(--brand), 600)")
		}
		for i, s := range TailwindShades {
			if s == formatNum(args[1].Num) && args[1].Unit == "" {
				return Value{Kind: ColorValue, Color: shade(args[0].Color, i)}, nil
			}
		}
		return Value{}, fmt.Errorf("shade %s is none of %s", args[1], strings.Join(TailwindShades, ", "))
	case "shades":
		return Value{}, errors.New("shades() makes a variable of each shade, so it is a variable's whole value")
	}
	return Value{}, fmt.Errorf("unknown function %s(); use var, calc, min, max, clamp, round, rgb, hsl, oklch, oklab, color-mix or shade", name)
}

// variable reads the rest of var(--name) or var(--name, fallback).
func (p *exprParser) variable() (Value, error) {
	t, err := p.next()
	if err != nil {
		return Value{}, err
	}
	if t.kind != 'w' || !strings.HasPrefix(t.text, "--") || len(t.text) < 3 {
		return Value{}, fmt.Errorf("var takes a variable's name after --, such as var(--brand), not %q", t.text)
	}
	name := t.text[2:]
	v, lookupErr := p.env.lookup(name)
	next, err := p.next()
	if err != nil {
		return Value{}, err
	}
	switch next.kind {
	case ')':
		return v, lookupErr
	case ',':
		fallback, err := p.sum()
		if err != nil {
			return Value{}, err
		}
		if err := p.expect(')'); err != nil {
			return Value{}, err
		}
		if lookupErr != nil {
			return fallback, nil
		}
		return v, nil
	}
	return Value{}, fmt.Errorf("unexpected %q in var()", next.text)
}

func mathFunc(name string, args []Value) (Value, error) {
	for _, a := range args {
		if a.Kind != NumberValue && a.Kind != LengthValue || a.Kind != args[0].Kind || a.Unit != args[0].Unit {
			return Value{}, fmt.Errorf("%s() takes numbers or lengths of one unit", name)
		}
	}
	pick := func(better func(a, b float64) bool) Value {
		v := args[0]
		for _, a := range args[1:] {
			if better(a.Num, v.Num) {
				v = a
			}
		}
		return v
	}
	switch name {
	case "min":
		return pick(func(a, b float64) bool { return a < b }), nil
	case "max":
		return pick(func(a, b float64) bool { return a > b }), nil
	case "clamp":
		if len(args) != 3 {
			return Value{}, errors.New("clamp() takes a least value, a value and a most value")
		}
		v := args[1]
		v.Num = math.Max(args[0].Num, math.Min(v.Num, args[2].Num))
		return v, nil
	}
	v := args[0]
	step := 1.0
	if len(args) == 2 {
		step = args[1].Num
	}
	if len(args) > 2 || step == 0 {
		return Value{}, errors.New("round() takes a value and a step other than 0")
	}
	v.Num = math.Round(v.Num/step) * step
	return v, nil
}

// colorChannels are the channels of each color function, which a
// relative color names the color it starts from's by.
var colorChannels = map[string][3]string{
	"rgb":   {"r", "g", "b"},
	"hsl":   {"h", "s", "l"},
	"oklch": {"l", "c", "h"},
	"oklab": {"l", "a", "b"},
}

// colorFunc reads the rest of rgb(), hsl(), oklch() or oklab(): three
// channels and an alpha after /, or the legacy form apart by commas, or
// a relative color, from a color, whose channels the rest name.
func (p *exprParser) colorFunc(space string) (Value, error) {
	env := p.env
	if t, ok := p.peek(); ok && t.kind == 'w' && t.text == "from" {
		p.i++
		from, err := p.term()
		if err != nil {
			return Value{}, err
		}
		if from.Kind != ColorValue {
			return Value{}, fmt.Errorf("%s(from …) starts from a color, not %s", space, from)
		}
		ch := channelsOf(space, from.Color)
		names := colorChannels[space]
		inner := *p.env
		inner.channels = map[string]Value{"alpha": {Kind: NumberValue, Num: from.Color.A}}
		for i, n := range names {
			inner.channels[n] = Value{Kind: NumberValue, Num: ch[i]}
		}
		env = &inner
	}
	outer := p.env
	p.env = env
	defer func() { p.env = outer }()
	var parts []Value
	alpha := Value{Kind: NumberValue, Num: 1}
	slash, commas := false, false
	for {
		t, ok := p.peek()
		if !ok {
			return Value{}, fmt.Errorf("%s() has no )", space)
		}
		if t.kind == ')' {
			p.i++
			break
		}
		if t.kind == '/' && !slash && len(parts) == 3 {
			p.i++
			slash = true
			v, err := p.term()
			if err != nil {
				return Value{}, err
			}
			alpha = v
			continue
		}
		if t.kind == ',' {
			p.i++
			commas = true
			continue
		}
		if len(parts) == 4 || slash {
			return Value{}, fmt.Errorf("%s() takes three channels and an alpha after /", space)
		}
		v, err := p.term()
		if err != nil {
			return Value{}, err
		}
		parts = append(parts, v)
	}
	if commas && len(parts) == 4 {
		alpha, parts = parts[3], parts[:3]
	}
	if len(parts) != 3 {
		return Value{}, fmt.Errorf("%s() takes three channels, such as %s", space, colorExample(space))
	}
	var f [3]float64
	for i, v := range parts {
		if v.Kind != NumberValue {
			return Value{}, fmt.Errorf("%s() takes numbers, not %s", space, v)
		}
		f[i] = channel(space, i, v)
	}
	if alpha.Kind != NumberValue {
		return Value{}, fmt.Errorf("an alpha is a number, not %s", alpha)
	}
	a := alpha.Num
	if alpha.Unit == "%" {
		a /= 100
	}
	a = clamp01(a)
	var c Color
	switch space {
	case "rgb":
		c = Color{f[0] / 255, f[1] / 255, f[2] / 255, a}
	case "hsl":
		c = fromHSL(f[0], f[1]/100, f[2]/100, a)
	case "oklch":
		c = fromOklch(f[0], math.Max(0, f[1]), f[2], a)
	default:
		c = fromOklab(f[0], f[1], f[2], a)
	}
	return Value{Kind: ColorValue, Color: c}, nil
}

func colorExample(space string) string {
	switch space {
	case "rgb":
		return "rgb(217 119 6 / 50%)"
	case "hsl":
		return "hsl(32 95% 44%)"
	case "oklch":
		return "oklch(0.67 0.16 58)"
	}
	return "oklab(0.67 0.08 0.14)"
}

// channelsOf are c's channels in space, as relative colors name them:
// rgb's from 0 to 255, hsl's saturation and lightness from 0 to 100.
func channelsOf(space string, c Color) [3]float64 {
	switch space {
	case "rgb":
		return [3]float64{c.R * 255, c.G * 255, c.B * 255}
	case "hsl":
		h, s, l := c.hsl()
		return [3]float64{h, s * 100, l * 100}
	case "oklch":
		l, ch, h := c.oklch()
		return [3]float64{l, ch, h}
	}
	l, a, b := c.oklab()
	return [3]float64{l, a, b}
}

// channel is the channel at index i of space v gives, its percentage
// turned to the channel's range.
func channel(space string, i int, v Value) float64 {
	if v.Unit != "%" {
		return v.Num
	}
	switch space {
	case "rgb":
		return v.Num * 255 / 100
	case "hsl":
		return v.Num
	case "oklch":
		return v.Num / 100 * [3]float64{1, 0.4, 360}[i]
	}
	return v.Num / 100 * [3]float64{1, 0.4, 0.4}[i]
}

// colorMix reads the rest of color-mix(in space, a [p], b [p]).
func (p *exprParser) colorMix() (Value, error) {
	t, err := p.next()
	if err != nil || t.kind != 'w' || t.text != "in" {
		return Value{}, errors.New("color-mix starts with in and a space, such as color-mix(in oklch, var(--brand) 40%, white)")
	}
	t, err = p.next()
	if err != nil {
		return Value{}, err
	}
	space := t.text
	switch space {
	case "srgb", "srgb-linear", "oklab", "oklch":
	default:
		return Value{}, fmt.Errorf("color-mix cannot mix in %q; use srgb, srgb-linear, oklab or oklch", space)
	}
	if err := p.expect(','); err != nil {
		return Value{}, err
	}
	var colors [2]Color
	var shares [2]float64
	var given [2]bool
	for i := range 2 {
		for {
			v, err := p.term()
			if err != nil {
				return Value{}, err
			}
			switch {
			case v.Kind == ColorValue:
				colors[i] = v.Color
			case v.Kind == NumberValue && v.Unit == "%" && !given[i]:
				shares[i], given[i] = v.Num/100, true
			default:
				return Value{}, fmt.Errorf("color-mix mixes two colors, each with an optional percentage, not %s", v)
			}
			t, err := p.next()
			if err != nil {
				return Value{}, err
			}
			if i == 0 && t.kind == ',' || i == 1 && t.kind == ')' {
				break
			}
			p.i--
		}
	}
	switch {
	case !given[0] && !given[1]:
		shares = [2]float64{0.5, 0.5}
	case !given[1]:
		shares[1] = 1 - shares[0]
	case !given[0]:
		shares[0] = 1 - shares[1]
	}
	total := shares[0] + shares[1]
	if total <= 0 {
		return Value{}, errors.New("color-mix's percentages add up to nothing")
	}
	c := mixColors(space, colors[0], colors[1], shares[1]/total)
	if total < 1 {
		c.A *= total
	}
	return Value{Kind: ColorValue, Color: c}, nil
}
