package scenraview

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/datatable"
	"github.com/nsgo-dev/nsgo/base/plot"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// PrimitiveState is the minimal runtime state interface used by interactive
// controls and overlays so primitives.go stays decoupled from concrete state
// stores.
type PrimitiveState interface {
	Bool(id string, fallback bool) bool
	SetBool(id string, v bool)
	String(id string, fallback string) string
	SetString(id string, v string)
	Float(id string, fallback float64) float64
	SetFloat(id string, v float64)
	OverlayOpen(id string, fallback bool) bool
	SetOverlayOpen(id string, open bool)
}

type primitiveEnv struct {
	CX          *core.Scope
	Key         string
	Vars        *flowfile.Variables
	Modes       []string
	Dark        bool
	Lang        string
	Palette     ui.Palette
	SurfaceBG   core.Color
	Interactive bool
	Wireframe   bool
	ArtboardW   float64
	ReadAsset   func(relPath string) ([]byte, bool)
	Say         func(key, fallback string) string
	State       PrimitiveState
	OnLayout    func(core.Bounds)
	TestID      string
	Hide        func() core.Style
}

// isOverlayTrigger reports whether el names an overlay trigger target via trigger=.
func isOverlayTrigger(el flowfile.Element) bool {
	return strings.TrimSpace(el.Attr("trigger")) != ""
}

// renderPrimitiveSummary returns a short human-readable summary of a client
// primitive element for inspector rows and layout descriptions.
func renderPrimitiveSummary(el flowfile.Element) string {
	switch el.Kind {
	case "scroll":
		axis := el.Attr("axis")
		if axis == "" {
			axis = "y"
		}
		parts := []string{"scroll " + axis}
		if snap := el.Attr("snap"); snap != "" && snap != "none" {
			parts = append(parts, "snap="+snap)
		}
		if el.Attr("sticky") == "true" {
			parts = append(parts, "sticky")
		}
		return strings.Join(parts, ", ")
	case "chart":
		t := el.Attr("type")
		if t == "" {
			t = "line"
		}
		if spec, err := flowfile.ParseChartData(el); err == nil {
			if len(spec.Rows) > 0 {
				return fmt.Sprintf("chart %s (%d series, %d rows)", t, len(spec.Data), len(spec.Rows))
			}
			if spec.Src != "" {
				return fmt.Sprintf("chart %s (%s)", t, filepath.Base(spec.Src))
			}
		}
		return "chart " + t
	case "table":
		if spec, err := flowfile.ParseTableData(el); err == nil {
			if len(spec.Columns) > 0 || len(spec.Rows) > 0 {
				return fmt.Sprintf("table (%dx%d)", len(spec.Columns), len(spec.Rows))
			}
			if spec.Src != "" {
				return fmt.Sprintf("table (%s)", filepath.Base(spec.Src))
			}
		}
		return "table"
	case "calendar":
		mode := el.Attr("mode")
		if mode == "" {
			mode = "single"
		}
		parts := []string{"calendar " + mode}
		if sel := el.Attr("selected"); sel != "" {
			parts = append(parts, sel)
		}
		if m := el.Attr("months"); m != "" && m != "1" {
			parts = append(parts, m+"mo")
		}
		return strings.Join(parts, ", ")
	case "map":
		theme := el.Attr("theme")
		if theme == "" {
			theme = "auto"
		}
		if spec, err := flowfile.ParseMapSpec(el); err == nil {
			return fmt.Sprintf("map %s (%d pins, %d route pts)", theme, len(spec.Pins), len(spec.Route))
		}
		return "map " + theme
	case "overlay":
		kind := el.Attr("kind")
		if kind == "" {
			kind = "sheet"
		}
		state := "closed"
		if el.Attr("open") == "true" {
			state = "open"
		}
		if side := el.Attr("side"); side != "" {
			return fmt.Sprintf("overlay %s %s (%s)", kind, side, state)
		}
		return fmt.Sprintf("overlay %s (%s)", kind, state)
	case "switch", "checkbox":
		lbl := primitiveLabelText(el, primitiveEnv{})
		state := "off"
		if el.Attr("checked") == "true" {
			state = "on"
		}
		if lbl != "" {
			return fmt.Sprintf("%s %q (%s)", el.Kind, lbl, state)
		}
		return fmt.Sprintf("%s (%s)", el.Kind, state)
	case "slider", "progress":
		lbl := primitiveLabelText(el, primitiveEnv{})
		val := el.Attr("value")
		if val == "" {
			val = "0"
		}
		if el.Kind == "progress" && el.Attr("ring") == "true" {
			if lbl != "" {
				return fmt.Sprintf("progress ring %q (%s)", lbl, val)
			}
			return fmt.Sprintf("progress ring (%s)", val)
		}
		if lbl != "" {
			return fmt.Sprintf("%s %q (%s)", el.Kind, lbl, val)
		}
		return fmt.Sprintf("%s (%s)", el.Kind, val)
	case "input":
		lbl := el.Attr("label")
		if lbl == "" {
			lbl = el.Attr("placeholder")
		}
		if lbl == "" {
			lbl = el.Text
		}
		kind := "input"
		if el.Attr("multiline") == "true" {
			kind = "input multiline"
		}
		if lbl != "" {
			return fmt.Sprintf("%s %q", kind, lbl)
		}
		return kind
	case "select", "radio", "segmented":
		lbl := primitiveLabelText(el, primitiveEnv{})
		opts := flowfile.ParseOptions(el.Attr("options"))
		if lbl != "" {
			return fmt.Sprintf("%s %q (%d opts)", el.Kind, lbl, len(opts))
		}
		return fmt.Sprintf("%s (%d opts)", el.Kind, len(opts))
	case "avatar":
		lbl := primitiveLabelText(el, primitiveEnv{})
		if lbl != "" {
			return fmt.Sprintf("avatar %q", lbl)
		}
		if src := el.Attr("src"); src != "" {
			return fmt.Sprintf("avatar (%s)", filepath.Base(src))
		}
		return "avatar"
	default:
		return el.Kind
	}
}

// renderPrimitive renders any of Scenra's 15 client primitive element kinds
// (scroll, chart, table, calendar, map, overlay, switch, slider, input,
// select, checkbox, radio, segmented, progress, avatar). It returns
// (nil, false) for all other kinds so callers fall through to their existing
// element switch.
func renderPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv, renderChildren func(el flowfile.Element) []core.Node) (core.Node, bool) {
	switch el.Kind {
	case "scroll":
		return renderScrollPrimitive(el, class, style, env, renderChildren), true
	case "chart":
		return renderChartPrimitive(el, class, style, env), true
	case "table":
		return renderTablePrimitive(el, class, style, env), true
	case "calendar":
		return renderCalendarPrimitive(el, class, style, env), true
	case "map":
		return renderMapPrimitive(el, class, style, env), true
	case "overlay":
		return renderOverlayPrimitive(el, class, style, env, renderChildren), true
	case "switch":
		return renderSwitchPrimitive(el, class, style, env), true
	case "slider":
		return renderSliderPrimitive(el, class, style, env), true
	case "input":
		return renderInputPrimitive(el, class, style, env), true
	case "select":
		return renderSelectPrimitive(el, class, style, env), true
	case "checkbox":
		return renderCheckboxPrimitive(el, class, style, env), true
	case "radio":
		return renderRadioPrimitive(el, class, style, env), true
	case "segmented":
		return renderSegmentedPrimitive(el, class, style, env), true
	case "progress":
		return renderProgressPrimitive(el, class, style, env), true
	case "avatar":
		return renderAvatarPrimitive(el, class, style, env), true
	default:
		return nil, false
	}
}

func resolvePrimitivePalette(env primitiveEnv) (ui.Palette, bool) {
	dark := env.Dark
	p := env.Palette
	if p.Background == 0 && env.CX != nil {
		p = ui.ColorsOf(env.CX).Now()
		if !dark && env.CX.Dark() {
			dark = true
		}
	}
	if p.Background == 0 {
		if dark {
			p = ui.Palette{
				Background:  core.RGB(0x0f0f14),
				Surface:     core.RGB(0x1b1a23),
				Inset:       core.RGB(0x14131b),
				Raised:      core.RGB(0x23222d),
				Field:       core.RGB(0x1f1e28),
				FieldBorder: core.RGBA(0xf4f3f8, 0.18),
				Border:      core.RGBA(0xf4f3f8, 0.14),
				Line:        core.RGBA(0xf4f3f8, 0.10),
				Text:        core.RGB(0xf4f3f8),
				Muted:       core.RGBA(0xf4f3f8, 0.60),
				Faint:       core.RGBA(0xf4f3f8, 0.38),
				Accent:      core.RGB(0x60a5fa),
				AccentFill:  core.RGB(0x3b82f6),
				OnAccent:    core.RGB(0xffffff),
				Hover:       core.RGBA(0xf4f3f8, 0.08),
				Pressed:     core.RGBA(0xf4f3f8, 0.14),
				Selection:   core.RGBA(0x60a5fa, 0.24),
				Up:          core.RGB(0x4ade80),
				Warn:        core.RGB(0xfbbf24),
				Danger:      core.RGB(0xfb7185),
			}
		} else {
			p = ui.Palette{
				Background:  core.RGB(0xf4f4f6),
				Surface:     core.RGB(0xffffff),
				Inset:       core.RGB(0xededf1),
				Raised:      core.RGB(0xffffff),
				Field:       core.RGB(0xffffff),
				FieldBorder: core.RGBA(0x111114, 0.16),
				Border:      core.RGBA(0x111114, 0.12),
				Line:        core.RGBA(0x111114, 0.09),
				Text:        core.RGB(0x111114),
				Muted:       core.RGBA(0x111114, 0.58),
				Faint:       core.RGBA(0x111114, 0.36),
				Accent:      core.RGB(0x2563eb),
				AccentFill:  core.RGB(0x2563eb),
				OnAccent:    core.RGB(0xffffff),
				Hover:       core.RGBA(0x111114, 0.05),
				Pressed:     core.RGBA(0x111114, 0.10),
				Selection:   core.RGBA(0x2563eb, 0.14),
				Up:          core.RGB(0x16a34a),
				Warn:        core.RGB(0xd97706),
				Danger:      core.RGB(0xe11d48),
			}
		}
	}
	if p.Surface == 0 {
		p.Surface = p.Background
	}
	if p.Text == 0 {
		if dark {
			p.Text = core.RGB(0xf4f3f8)
		} else {
			p.Text = core.RGB(0x111114)
		}
	}
	if p.Muted == 0 {
		p.Muted = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.55)
	}
	if p.Border == 0 {
		p.Border = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.16)
	}
	if p.Line == 0 {
		p.Line = p.Border
	}
	if p.Inset == 0 {
		p.Inset = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Background), 0.65)
	}
	if p.Hover == 0 {
		p.Hover = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.06)
	}
	if p.Selection == 0 {
		accent := opaqueColor(p.Accent)
		if accent == 0 {
			accent = core.RGB(0x2563eb)
		}
		p.Selection = accent.Faded(0.18)
	}
	if p.Accent == 0 {
		if dark {
			p.Accent = core.RGB(0x60a5fa)
		} else {
			p.Accent = core.RGB(0x2563eb)
		}
	}
	if p.AccentFill == 0 {
		p.AccentFill = p.Accent
	}
	if p.OnAccent == 0 {
		p.OnAccent = ensureContrast(core.RGB(0xffffff), p.AccentFill, 4.5)
	}
	return p, dark
}

func primitiveLabelText(el flowfile.Element, env primitiveEnv) string {
	fallback := el.Attr("label")
	if fallback == "" {
		fallback = el.Text
	}
	if key := el.Attr("key"); key != "" && env.Say != nil {
		return env.Say(key, fallback)
	}
	return fallback
}

func primitiveSay(env primitiveEnv, key, fallback string) string {
	if key != "" && env.Say != nil {
		return env.Say(key, fallback)
	}
	return fallback
}

func primitiveStateKey(el flowfile.Element, env primitiveEnv) string {
	if env.Key != "" {
		return env.Key
	}
	if id := el.Attr("id"); id != "" {
		return id
	}
	if name := el.Attr("name"); name != "" {
		return name
	}
	return el.Kind + ":" + el.Attr("label")
}

func primitiveReadAsset(env primitiveEnv, src string) ([]byte, bool) {
	if env.ReadAsset == nil || strings.TrimSpace(src) == "" {
		return nil, false
	}
	if norm, ok := flowfile.AssetPath(src); ok {
		if data, found := env.ReadAsset(norm); found {
			return data, true
		}
	}
	return env.ReadAsset(src)
}

func parsePrimitiveColor(raw string, dark bool, env primitiveEnv) (core.Color, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	var base *core.Theme
	if env.Vars != nil {
		base = themeOf(env.Vars, env.Modes)
	}
	if c, isCur, ok := colorResolveToken(s, env.Vars, env.Modes, dark, base); ok && !isCur {
		return c, true
	}
	if c, isCur, ok := colorParseCSS(s, env.Vars, env.Modes, dark, base); ok && !isCur {
		return c, true
	}
	return 0, false
}

func primitiveBoolBinding(el flowfile.Element, env primitiveEnv, attr string, fallback bool) (get func() bool, set func(bool)) {
	if raw := el.Attr(attr); raw == "true" {
		fallback = true
	} else if raw == "false" {
		fallback = false
	}
	key := primitiveStateKey(el, env)
	disabled := el.Attr("disabled") == "true"
	get = func() bool {
		if env.State != nil {
			return env.State.Bool(key, fallback)
		}
		return fallback
	}
	if env.State != nil && env.Interactive && !disabled {
		set = func(v bool) {
			env.State.SetBool(key, v)
		}
	}
	return get, set
}

func primitiveStringBinding(el flowfile.Element, env primitiveEnv, attr, fallback string) (get func() string, set func(string)) {
	if raw := el.Attr(attr); raw != "" {
		fallback = raw
	}
	key := primitiveStateKey(el, env)
	disabled := el.Attr("disabled") == "true"
	get = func() string {
		if env.State != nil {
			return env.State.String(key, fallback)
		}
		return fallback
	}
	if env.State != nil && env.Interactive && !disabled {
		set = func(v string) {
			env.State.SetString(key, v)
		}
	}
	return get, set
}

func primitiveFloatBinding(el flowfile.Element, env primitiveEnv, attr string, fallback float64) (get func() float64, set func(float64)) {
	if raw := strings.TrimSpace(el.Attr(attr)); raw != "" {
		if n, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			fallback = n
		}
	}
	key := primitiveStateKey(el, env)
	disabled := el.Attr("disabled") == "true"
	get = func() float64 {
		if env.State != nil {
			return env.State.Float(key, fallback)
		}
		return fallback
	}
	if env.State != nil && env.Interactive && !disabled {
		set = func(v float64) {
			env.State.SetFloat(key, v)
		}
	}
	return get, set
}

func withAccentTheme(p ui.Palette, dark bool, build func(*core.Scope) core.Node) core.Node {
	accent := opaqueColor(p.Accent)
	accentFill := opaqueColor(p.AccentFill)
	if accentFill == 0 {
		accentFill = accent
	}
	if accent == 0 {
		accent = accentFill
	}
	if accent == 0 {
		return core.Func(build)
	}
	onAccent := opaqueColor(p.OnAccent)
	if onAccent == 0 {
		onAccent = ensureContrast(core.RGB(0xffffff), accentFill, 4.5)
	}
	return core.Func(func(cx *core.Scope) core.Node {
		cur := cx.Theme()
		if cur == nil {
			cur = core.DefaultTheme()
		}
		curPal := &cur.Light
		if dark {
			curPal = &cur.Dark
		}
		if curPal.Accent != accent || curPal.Colors["accentFill"] != accentFill || curPal.AccentText != onAccent {
			cp := cur.Clone()
			pal := &cp.Light
			if dark {
				pal = &cp.Dark
			}
			pal.Accent = accent
			pal.AccentText = onAccent
			pal.Selection = accent.Faded(0.22)
			pal.Focus = accent.Faded(0.65)
			pal.SetColor("accentFill", accentFill)
			cx.SetTheme(cp)
		}
		return build(cx)
	})
}

func wrapPrimitiveFrame(node core.Node, class string, style core.Style, env primitiveEnv, extraStyle core.Style) core.Node {
	merged := extraStyle.Merge(style)
	if !env.Interactive {
		// Controls stay crisp and full-opacity in static mockup mode.
		return core.View{
			Class:         class,
			Style:         merged,
			StyleFunc:     env.Hide,
			OnLayout:      env.OnLayout,
			PointerEvents: core.PointerEventsNone,
			TestID:        env.TestID,
			Children:      []core.Node{node},
		}
	}
	return core.View{
		Class:     class,
		Style:     merged,
		StyleFunc: env.Hide,
		OnLayout:  env.OnLayout,
		TestID:    env.TestID,
		Children:  []core.Node{node},
	}
}

// --- 1. Scroll & Sticky ---

func renderScrollPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv, renderChildren func(el flowfile.Element) []core.Node) core.Node {
	p, _ := resolvePrimitivePalette(env)
	axis := el.Attr("axis")
	if axis == "" {
		axis = "y"
	}
	snap := el.Attr("snap")
	hideBar := el.Attr("scrollbar") == "hidden"

	var kids []core.Node
	if renderChildren != nil {
		kids = renderChildren(el)
	}
	// Wrap children flagged sticky=true or class="sticky" with an explicit
	// start-edge inset so NSGo's pinRange activates native sticky behavior.
	horizontal := axis == "x"
	for i := 0; i < len(kids) && i < len(el.Children); i++ {
		ch := el.Children[i]
		if ch.Attr("sticky") == "true" || specHasClassToken(ch.Attr("class"), "sticky") {
			stickyStyle := core.Style{Position: core.Sticky, ZIndex: 10}
			if horizontal {
				stickyStyle.Left = core.Pt(0)
			} else {
				stickyStyle.Top = core.Pt(0)
			}
			kids[i] = core.View{Style: stickyStyle, Children: []core.Node{kids[i]}}
		}
	}

	behavior := core.ScrollBehavior{}
	switch snap {
	case "page":
		behavior.Paging = true
	case "start":
		behavior.SnapToAlignment = core.SnapStart
		if env.ArtboardW > 0 && horizontal {
			behavior.SnapToInterval = core.Points(env.ArtboardW)
		}
	case "center":
		behavior.SnapToAlignment = core.SnapCenter
		if env.ArtboardW > 0 && horizontal {
			behavior.SnapToInterval = core.Points(env.ArtboardW)
		}
	}

	mergedStyle := style
	if env.Wireframe {
		mergedStyle.BorderWidth = 1
		mergedStyle.BorderStyle = core.BorderDashed
		mergedStyle.BorderColor = p.Muted
	}

	if axis == "both" {
		inner := core.Scroll{
			Horizontal:    true,
			HideIndicator: hideBar,
			Behavior:      behavior,
			Children:      kids,
		}
		outer := core.Scroll{
			Class:         class,
			Horizontal:    false,
			HideIndicator: hideBar,
			Behavior:      behavior,
			Style:         mergedStyle,
			StyleFunc:     env.Hide,
			OnLayout:      env.OnLayout,
			TestID:        env.TestID,
			Children:      []core.Node{inner},
		}
		return outer
	}

	return core.Scroll{
		Class:         class,
		Horizontal:    horizontal,
		HideIndicator: hideBar,
		Behavior:      behavior,
		Style:         mergedStyle,
		StyleFunc:     env.Hide,
		OnLayout:      env.OnLayout,
		TestID:        env.TestID,
		Children:      kids,
	}
}

// --- 2. Chart (all 14 base/plot visualizations) ---

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	mx := max(r, max(g, b))
	mn := min(r, min(g, b))
	l = (mx + mn) / 2
	d := mx - mn
	if d == 0 {
		return 0, 0, l
	}
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func hslToRGB(h, s, l float64) (r, g, b float64) {
	if s == 0 {
		return l, l, l
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		if t < 0 {
			t += 1
		}
		if t > 1 {
			t -= 1
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6
		default:
			return p
		}
	}
	return hue(h + 1.0/3.0), hue(h), hue(h - 1.0/3.0)
}

func renderChartPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	spec, err := specLoadChartData(el, env)
	chartType := spec.Type
	if chartType == "" {
		chartType = "line"
	}

	isSparkline := chartType == "sparkline"
	defaultH := core.Points(180)
	if isSparkline {
		defaultH = 40
	}
	plotStyle := core.Style{FlexGrow: 1, AlignSelf: core.AlignStretch}
	if !specHasClassPrefix(class, "h-", "min-h-", "size-") && style.Height == (core.Length{}) && style.MinHeight == (core.Length{}) {
		plotStyle.MinHeight = core.Pt(defaultH)
	}

	if err != nil || len(spec.Rows) == 0 {
		return renderChartPlaceholder(chartType, class, style, plotStyle, env, p, dark)
	}

	chartSurface := opaqueColor(p.Surface)
	if style.Background != 0 && style.Background&0xff >= 0xfa {
		chartSurface = opaqueColor(style.Background)
	}
	palette := specChartSeriesColors(spec, dark, chartSurface, func(raw string) (core.Color, bool) {
		return parsePrimitiveColor(raw, dark, env)
	})
	colorAt := func(i int) core.Color { return palette[i%len(palette)] }
	gridColor := ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.10)
	axisLineColor := ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.18)
	axisTextColor := ensureContrast(p.Muted, opaqueColor(p.Surface), 3.0)
	if dark {
		gridColor = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.12)
		axisLineColor = ui.Mix(opaqueColor(p.Surface), opaqueColor(p.Text), 0.22)
	}

	showGrid, showAxes, smooth := specChartChromeDefaults(spec, chartType)
	curve := plot.CurveNatural
	if !smooth {
		curve = plot.CurveLinear
	}
	showTooltip := env.Interactive && !isSparkline
	if spec.Tooltip != nil {
		showTooltip = *spec.Tooltip && env.Interactive
	}

	var hovered *core.Signal[int]
	if showTooltip && env.CX != nil {
		hovered = core.NewSignal(env.CX, -1)
	}

	labels := spec.Labels
	seriesNames := make([]string, len(spec.Data))
	for i, s := range spec.Data {
		seriesNames[i] = s.Name
	}

	var tooltipNode core.Node
	if hovered != nil {
		tooltipNode = core.Dynamic(func(*core.Scope) core.Node {
			idx := hovered.Get()
			if idx < 0 || idx >= len(spec.Rows) {
				return core.Group{}
			}
			var lines []core.Node
			if idx < len(labels) && labels[idx] != "" {
				lines = append(lines, core.Text{
					Content: labels[idx],
					Style:   core.Style{FontSize: 11, FontWeight: ui.Semibold, Color: p.Text},
				})
			}
			for si, s := range spec.Data {
				if idx < len(s.Values) && !math.IsNaN(s.Values[idx]) {
					lines = append(lines, core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							core.View{Style: core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4, Background: colorAt(si)}},
							core.Text{
								Content: fmt.Sprintf("%s: %s", specHumanizeSeriesLabel(s.Name), specFormatCompactNumber(s.Values[idx])),
								Style:   core.Style{FontSize: 11, Color: p.Muted},
							},
						},
					})
				}
			}
			return core.View{
				Style: core.Style{
					Padding:      core.Symmetric(6, 8),
					CornerRadius: 8,
					BorderWidth:  1,
					BorderColor:  p.Border,
					Background:   p.Surface,
					Gap:          2,
					Shadows:      []core.BoxShadow{ui.Shadow(0, 4, 12, 0, ui.Black(0.16))},
				},
				Children: lines,
			}
		})
	}

	axisLabelStyle := core.Style{FontSize: 10, LineHeight: 13, Color: axisTextColor, Padding: core.All(4)}
	axisLineStyle := core.Style{Background: axisLineColor}
	gridStyle := core.Style{Stroke: core.PaintColor(gridColor), StrokeWidth: 1}
	formatX := func(v float64, idx int) string {
		if idx >= 0 && idx < len(labels) {
			return labels[idx]
		}
		i := int(math.Round(v))
		if i >= 0 && i < len(labels) {
			return labels[i]
		}
		return specFormatCompactNumber(v)
	}
	formatY := func(v float64, _ int) string { return specFormatCompactNumber(v) }

	addCartesianChrome := func(children []core.Node, horizontal bool) []core.Node {
		if showGrid {
			children = append([]core.Node{plot.Grid{Ticks: 4, Style: gridStyle}}, children...)
		}
		if showAxes {
			if horizontal {
				children = append(children,
					plot.Axis{Placement: plot.AxisBottom, Ticks: 4, Format: formatY, LabelStyle: axisLabelStyle, LineStyle: axisLineStyle},
					plot.Axis{Placement: plot.AxisLeft, Format: formatX, LabelStyle: axisLabelStyle, LineStyle: axisLineStyle},
				)
			} else {
				children = append(children,
					plot.Axis{Placement: plot.AxisBottom, Format: formatX, LabelStyle: axisLabelStyle, LineStyle: axisLineStyle},
					plot.Axis{Placement: plot.AxisLeft, Ticks: 4, Format: formatY, LabelStyle: axisLabelStyle, LineStyle: axisLineStyle},
				)
			}
		}
		return children
	}

	var plotNode core.Node
	chartMargin := core.Edges{}
	if showAxes && !isSparkline {
		chartMargin = core.Edges{Left: 36, Bottom: 22, Top: 8, Right: 10}
	}

	switch chartType {
	case "sparkline":
		var vals []float64
		if len(spec.Data) > 0 {
			vals = spec.Data[0].Values
		}
		c := colorAt(0)
		alpha := float32(0.18)
		if dark {
			alpha = 0.24
		}
		plotNode = plot.Plot{
			Count:   func() int { return len(vals) },
			NoHover: true,
			Style:   plotStyle,
			Children: []core.Node{
				plot.Area{Y1: func() []float64 { return vals }, Curve: curve, Style: core.Style{Fill: core.PaintColor(c.Faded(alpha))}},
				plot.Line{Y: func() []float64 { return vals }, Curve: curve, Style: core.Style{Stroke: core.PaintColor(c), StrokeWidth: 1.75}},
			},
		}

	case "line":
		var children []core.Node
		for i, s := range spec.Data {
			vals := s.Values
			c := colorAt(i)
			children = append(children, plot.Line{
				Y:     func() []float64 { return vals },
				Curve: curve,
				Style: core.Style{Stroke: core.PaintColor(c), StrokeWidth: 2},
			})
		}
		children = addCartesianChrome(children, false)
		plotNode = plot.Plot{
			Count:            func() int { return len(labels) },
			NoHover:          !showTooltip,
			Tooltip:          tooltipNode,
			TooltipPlacement: plot.TooltipPointer,
			OnHoverChange:    hoverSetter(hovered),
			CrossLineStyle:   core.Style{Width: core.Pt(1), Background: p.Border},
			DotStyle:         core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4, BorderWidth: 1.5, BorderColor: p.Surface},
			Style:            plotStyle.Merge(core.Style{Margin: chartMargin}),
			Children:         children,
		}

	case "area":
		var children []core.Node
		for i, s := range spec.Data {
			vals := s.Values
			c := colorAt(i)
			alpha := float32(0.16)
			if dark {
				alpha = 0.22
			}
			children = append(children, plot.Area{
				Y1:    func() []float64 { return vals },
				Curve: curve,
				Style: core.Style{Fill: core.PaintColor(c.Faded(alpha)), Stroke: core.PaintColor(c), StrokeWidth: 2},
			})
		}
		children = addCartesianChrome(children, false)
		plotNode = plot.Plot{
			Count:            func() int { return len(labels) },
			NoHover:          !showTooltip,
			Tooltip:          tooltipNode,
			TooltipPlacement: plot.TooltipPointer,
			OnHoverChange:    hoverSetter(hovered),
			CrossLineStyle:   core.Style{Width: core.Pt(1), Background: p.Border},
			DotStyle:         core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 4, BorderWidth: 1.5, BorderColor: p.Surface},
			Style:            plotStyle.Merge(core.Style{Margin: chartMargin}),
			Children:         children,
		}

	case "bar", "stacked", "grouped":
		var children []core.Node
		singleMultiColor := chartType == "bar" && len(spec.Data) == 1 && len(spec.Colors) > 1 && len(palette) > 1
		var barCats []string
		if singleMultiColor {
			barCats = make([]string, len(spec.Data[0].Values))
			for r := range barCats {
				barCats[r] = strconv.Itoa(r)
			}
		}
		for i, s := range spec.Data {
			vals := s.Values
			c := colorAt(i)
			stack := ""
			if chartType == "stacked" {
				stack = "stack"
			}
			corners := plot.Corners{TopLeft: 4, TopRight: 4}
			if chartType == "stacked" && i < len(spec.Data)-1 {
				corners = plot.Corners{}
			}
			barMark := plot.Bar{
				Value:    func() []float64 { return vals },
				Stack:    stack,
				Corners:  corners,
				HoverDim: 0.35,
				Style:    core.Style{Fill: core.PaintColor(c)},
			}
			if singleMultiColor {
				barMark.Color = func() []string { return barCats }
				barMark.Style = core.Style{}
			}
			children = append(children, barMark)
		}
		children = addCartesianChrome(children, false)
		groupPad := float32(0)
		if chartType == "grouped" {
			groupPad = 0.14
		}
		barPlot := plot.Plot{
			Count: func() int { return len(labels) },
			XScale: func() plot.Scale {
				return plot.BandScale(plot.Band{Domain: labels, PaddingInner: 0.25, PaddingOuter: 0.15, GroupPadding: groupPad})
			},
			YScale:           func() plot.Scale { return plot.LinearScale() },
			NoHover:          !showTooltip,
			Tooltip:          tooltipNode,
			TooltipPlacement: plot.TooltipTop,
			CrossLineStyle:   core.Style{Width: core.Pt(1), Background: core.Transparent},
			OnHoverChange:    hoverSetter(hovered),
			Style:            plotStyle.Merge(core.Style{Margin: chartMargin}),
			Children:         children,
		}
		if singleMultiColor {
			barPlot.ColorScale = func() plot.ColorScale { return plot.OrdinalColors(barCats, palette...) }
		}
		plotNode = barPlot

	case "hbar":
		var children []core.Node
		singleMultiColor := len(spec.Data) == 1 && len(spec.Colors) > 1 && len(palette) > 1
		var barCats []string
		if singleMultiColor {
			barCats = make([]string, len(spec.Data[0].Values))
			for r := range barCats {
				barCats[r] = strconv.Itoa(r)
			}
		}
		for i, s := range spec.Data {
			vals := s.Values
			c := colorAt(i)
			barMark := plot.Bar{
				Value:    func() []float64 { return vals },
				Corners:  plot.Corners{TopRight: 4, BottomRight: 4},
				HoverDim: 0.35,
				Style:    core.Style{Fill: core.PaintColor(c)},
			}
			if singleMultiColor {
				barMark.Color = func() []string { return barCats }
				barMark.Style = core.Style{}
			}
			children = append(children, barMark)
		}
		children = addCartesianChrome(children, true)
		margin := core.Edges{}
		if showAxes {
			margin = core.Edges{Left: 64, Bottom: 22, Top: 8, Right: 12}
		}
		hbarPlot := plot.Plot{
			Count:  func() int { return len(labels) },
			XScale: func() plot.Scale { return plot.LinearScale() },
			YScale: func() plot.Scale {
				return plot.BandScale(plot.Band{Domain: labels, PaddingInner: 0.25, PaddingOuter: 0.15})
			},
			NoHover:          !showTooltip,
			Tooltip:          tooltipNode,
			TooltipPlacement: plot.TooltipPointer,
			CrossLineStyle:   core.Style{Width: core.Pt(1), Background: core.Transparent},
			OnHoverChange:    hoverSetter(hovered),
			Style:            plotStyle.Merge(core.Style{Margin: margin}),
			Children:         children,
		}
		if singleMultiColor {
			hbarPlot.ColorScale = func() plot.ColorScale { return plot.OrdinalColors(barCats, palette...) }
		}
		plotNode = hbarPlot

	case "pie", "donut":
		var vals []float64
		if len(spec.Data) > 0 {
			vals = spec.Data[0].Values
		}
		cats := make([]string, len(vals))
		for i := range vals {
			if i < len(labels) && strings.TrimSpace(labels[i]) != "" {
				cats[i] = labels[i]
			} else {
				cats[i] = strconv.Itoa(i + 1)
			}
		}
		seriesNames = cats
		var innerFn func() core.Length
		if chartType == "donut" {
			pct := float32(58)
			if spec.Inner != nil {
				pct = float32(*spec.Inner * 100)
			}
			if pct > 92 {
				pct = 92
			}
			if pct < 0 {
				pct = 0
			}
			innerFn = func() core.Length { return core.Pct(pct) }
		}
		plotNode = plot.Plot{
			Count:          func() int { return len(vals) },
			ColorScale:     func() plot.ColorScale { return plot.OrdinalColors(cats, palette...) },
			NoHover:        !showTooltip,
			Tooltip:        tooltipNode,
			CrossLineStyle: core.Style{Width: core.Pt(1), Background: core.Transparent},
			OnHoverChange:  hoverSetter(hovered),
			Style:          plotStyle,
			Children: []core.Node{
				plot.Pie{
					Value:        func() []float64 { return vals },
					Color:        func() []string { return cats },
					InnerRadius:  innerFn,
					PadAngle:     func() float32 { return 0.025 },
					CornerRadius: 2,
					HoverLift:    4,
					HoverDim:     0.35,
				},
			},
		}

	case "scatter":
		xs, ys, sizes, numericX := extractScatterData(spec)
		var children []core.Node
		dot := plot.Dot{
			Value:    func() []float64 { return ys },
			R:        4.5,
			HoverDim: 0.4,
			Style:    core.Style{Fill: core.PaintColor(colorAt(0).Faded(0.85)), Stroke: core.PaintColor(p.Surface), StrokeWidth: 1},
		}
		if len(sizes) > 0 {
			dot.Sizes = func() []float64 { return sizes }
			dot.RScale = &plot.RadiusScale{Min: 3, Max: 14}
		}
		children = append(children, dot)
		children = addCartesianChrome(children, false)
		xScale := func() plot.Scale {
			if numericX {
				return plot.LinearScale()
			}
			return plot.PointScale()
		}
		var xFn func() []float64
		if numericX {
			xFn = func() []float64 { return xs }
		}
		plotNode = plot.Plot{
			Count:            func() int { return len(ys) },
			X:                xFn,
			XScale:           xScale,
			YScale:           func() plot.Scale { return plot.LinearScale() },
			NoHover:          !showTooltip,
			Tooltip:          tooltipNode,
			TooltipPlacement: plot.TooltipPointer,
			CrossLineStyle:   core.Style{Width: core.Pt(1), Background: core.Transparent},
			OnHoverChange:    hoverSetter(hovered),
			Style:            plotStyle.Merge(core.Style{Margin: chartMargin}),
			Children:         children,
		}

	case "heatmap":
		hx, hy, hv, xDomain, yDomain, hLabels := extractHeatmapData(spec)
		low := ui.Mix(opaqueColor(p.Surface), colorAt(0), 0.14)
		mid := ui.Mix(opaqueColor(p.Surface), colorAt(0), 0.52)
		high := colorAt(0)
		children := []core.Node{
			plot.Cell{
				X:              func() []string { return hx },
				Y:              func() []string { return hy },
				Value:          func() []float64 { return hv },
				Corners:        plot.AllCorners(3),
				Label:          func() []string { return hLabels },
				LabelStyle:     core.Style{FontSize: 10, Color: ensureContrast(p.Text, low, 4.5)},
				DarkLabelStyle: core.Style{Color: core.RGB(0xffffff)},
				HoverDim:       0.3,
			},
		}
		if showAxes {
			children = append(children,
				plot.Axis{Placement: plot.AxisBottom, Format: func(_ float64, i int) string {
					if i >= 0 && i < len(xDomain) {
						return xDomain[i]
					}
					return ""
				}, LabelStyle: axisLabelStyle},
				plot.Axis{Placement: plot.AxisLeft, Format: func(_ float64, i int) string {
					if i >= 0 && i < len(yDomain) {
						return yDomain[i]
					}
					return ""
				}, LabelStyle: axisLabelStyle},
			)
		}
		margin := core.Edges{}
		if showAxes {
			margin = core.Edges{Left: 48, Bottom: 22, Top: 6, Right: 6}
		}
		plotNode = plot.Plot{
			Count: func() int { return len(hv) },
			XScale: func() plot.Scale {
				return plot.BandScale(plot.Band{Domain: xDomain, PaddingInner: 0.08, PaddingOuter: 0.04})
			},
			YScale: func() plot.Scale {
				return plot.BandScale(plot.Band{Domain: yDomain, PaddingInner: 0.08, PaddingOuter: 0.04})
			},
			ColorScale: func() plot.ColorScale { return plot.SequentialColors(low, mid, high) },
			NoHover:    !showTooltip,
			Style:      plotStyle.Merge(core.Style{Margin: margin}),
			Children:   children,
		}

	case "radar":
		maxVal := 1.0
		for _, s := range spec.Data {
			for _, v := range s.Values {
				if !math.IsNaN(v) && v > maxVal {
					maxVal = v
				}
			}
		}
		rings := []float64{maxVal * 0.25, maxVal * 0.5, maxVal * 0.75, maxVal}
		children := []core.Node{
			plot.RadialGrid{
				Rings:  func() []float64 { return rings },
				Spokes: true,
				Style:  core.Style{Stroke: core.PaintColor(gridColor), StrokeWidth: 1},
			},
		}
		for i, s := range spec.Data {
			vals := s.Values
			c := colorAt(i)
			children = append(children, plot.RadialLine{
				Radius:   func() []float64 { return vals },
				Closed:   true,
				Dot:      true,
				DotStyle: core.Style{Width: core.Pt(5), Height: core.Pt(5), CornerRadius: 3, Background: c},
				Style:    core.Style{Fill: core.PaintColor(c.Faded(0.18)), Stroke: core.PaintColor(c), StrokeWidth: 2},
			})
		}
		plotNode = plot.Plot{
			Count:    func() int { return len(labels) },
			YScale:   func() plot.Scale { return plot.LinearScale(0, maxVal) },
			NoHover:  !showTooltip,
			Style:    plotStyle,
			Children: children,
		}

	case "sankey":
		nodeNames, links := extractSankeyData(spec)
		seriesNames = nodeNames
		if len(nodeNames) == 0 || len(links) == 0 {
			return renderChartPlaceholder(chartType, class, style, plotStyle, env, p, dark)
		}
		plotNode = plot.Plot{
			Count:   func() int { return len(nodeNames) },
			NoHover: !showTooltip,
			Style:   plotStyle,
			Children: []core.Node{
				plot.Sankey{
					Links:            func() []plot.SankeyLink { return links },
					NodeWidth:        16,
					NodePadding:      10,
					NodeCornerRadius: 3,
					HoverDim:         0.55,
					NodeLabel:        func() []string { return nodeNames },
					NodeStyleOf: func(row int) core.Style {
						return core.Style{Fill: core.PaintColor(colorAt(row))}
					},
					LinkStyleOf: func(link int) core.Style {
						src := links[link].Source
						return core.Style{Fill: core.PaintColor(colorAt(src).Faded(0.32))}
					},
					NodeLabelStyle: core.Style{FontSize: 10, LineHeight: 13, Color: p.Text, Padding: core.Symmetric(0, 6)},
				},
			},
		}

	case "treemap":
		ids, parents, vals, tLabels := extractTreemapData(spec)
		seriesNames = tLabels
		if len(vals) == 0 {
			return renderChartPlaceholder(chartType, class, style, plotStyle, env, p, dark)
		}
		plotNode = plot.Plot{
			Count:      func() int { return len(vals) },
			ColorScale: func() plot.ColorScale { return plot.OrdinalColors(tLabels, palette...) },
			NoHover:    !showTooltip,
			Style:      plotStyle,
			Children: []core.Node{
				plot.Treemap{
					ID:              func() []string { return ids },
					Parent:          func() []string { return parents },
					Value:           func() []float64 { return vals },
					Color:           func() []string { return tLabels },
					Label:           func() []string { return tLabels },
					PaddingInner:    []core.Points{2},
					Corners:         plot.AllCorners(4),
					HoverDim:        0.35,
					LabelStyle:      core.Style{FontSize: 11, FontWeight: ui.Medium, Color: ensureContrast(p.Text, p.Surface, 4.5), Padding: core.All(6)},
					DarkLabelStyle:  core.Style{Color: core.RGB(0xffffff)},
					ValueLabel:      func(_ int, v float64) string { return specFormatCompactNumber(v) },
					ValueLabelStyle: core.Style{FontSize: 10, Color: core.RGBA(0xffffff, 0.85)},
				},
			},
		}

	default:
		return renderChartPlaceholder(chartType, class, style, plotStyle, env, p, dark)
	}

	legendPos := specResolveLegendPosition(spec.Legend, chartType, len(seriesNames))
	content := plotNode
	if legendPos != "" && len(seriesNames) > 0 {
		legendNode := buildChartLegend(seriesNames, palette, legendPos == "left" || legendPos == "right", p)
		switch legendPos {
		case "top":
			content = core.View{Style: core.Style{FlexGrow: 1, Gap: 8}, Children: []core.Node{legendNode, plotNode}}
		case "left":
			content = core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1, Gap: 12, AlignItems: core.AlignStretch}, Children: []core.Node{legendNode, plotNode}}
		case "right":
			content = core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1, Gap: 12, AlignItems: core.AlignStretch}, Children: []core.Node{plotNode, legendNode}}
		default:
			content = core.View{Style: core.Style{FlexGrow: 1, Gap: 8}, Children: []core.Node{plotNode, legendNode}}
		}
	}

	frameStyle := core.Style{FlexGrow: 1}
	if !isSparkline {
		frameStyle.CornerRadius = 10
		frameStyle.BorderCurve = core.BorderCurveContinuous
	}
	if env.Wireframe {
		frameStyle.BorderWidth = 1
		frameStyle.BorderStyle = core.BorderDashed
		frameStyle.BorderColor = p.Muted
	}
	return wrapPrimitiveFrame(content, class, style, env, frameStyle)
}

func hoverSetter(sig *core.Signal[int]) func(int) {
	if sig == nil {
		return nil
	}
	return func(i int) { sig.Set(i) }
}

func buildChartLegend(names []string, palette []core.Color, vertical bool, p ui.Palette) core.Node {
	items := make([]core.Node, 0, len(names))
	for i, name := range names {
		if name == "" {
			continue
		}
		c := palette[i%len(palette)]
		items = append(items, core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: c, FlexShrink: core.NoShrink}},
				core.Text{Content: specHumanizeSeriesLabel(name), MaxLines: 1, Style: core.Style{FontSize: 11, LineHeight: 14, Color: p.Muted}},
			},
		})
	}
	st := core.Style{Direction: core.Row, Wrap: core.Wrap, ColumnGap: 12, RowGap: 4, AlignItems: core.AlignCenter}
	if vertical {
		st = core.Style{Gap: 6, FlexShrink: core.NoShrink, AlignSelf: core.AlignCenter}
	}
	return core.View{Style: st, Children: items}
}

func extractScatterData(spec flowfile.ChartSpec) (xs, ys, sizes []float64, numericX bool) {
	n := len(spec.Rows)
	ys = make([]float64, n)
	xs = make([]float64, n)
	numericCount := 0
	if spec.XField != "" {
		for i, row := range spec.Rows {
			if v, ok := row.Numeric[spec.XField]; ok {
				xs[i] = v
				numericCount++
			} else {
				xs[i] = float64(i)
			}
		}
		numericX = numericCount == n
	}
	if len(spec.Data) > 0 {
		copy(ys, spec.Data[0].Values)
	}
	if len(spec.Data) > 1 {
		sizes = spec.Data[1].Values
	}
	return xs, ys, sizes, numericX
}

func extractHeatmapData(spec flowfile.ChartSpec) (xs, ys []string, vals []float64, xDom, yDom, labels []string) {
	// Long form: explicit x, y, single value series.
	if spec.XField != "" && spec.Series != "" && len(spec.Data) == 1 {
		xSeen := map[string]bool{}
		ySeen := map[string]bool{}
		for i, row := range spec.Rows {
			xv := row.Fields[spec.XField]
			yv := row.Fields[spec.Series]
			xs = append(xs, xv)
			ys = append(ys, yv)
			if !xSeen[xv] {
				xSeen[xv] = true
				xDom = append(xDom, xv)
			}
			if !ySeen[yv] {
				ySeen[yv] = true
				yDom = append(yDom, yv)
			}
			v := math.NaN()
			if i < len(spec.Data[0].Values) {
				v = spec.Data[0].Values[i]
			}
			vals = append(vals, v)
			labels = append(labels, specFormatCompactNumber(v))
		}
		return xs, ys, vals, xDom, yDom, labels
	}
	// Matrix form: row labels on Y, series names on X.
	for _, s := range spec.Data {
		xDom = append(xDom, s.Name)
	}
	yDom = slices.Clone(spec.Labels)
	for ri, yl := range yDom {
		for _, s := range spec.Data {
			xs = append(xs, s.Name)
			ys = append(ys, yl)
			v := math.NaN()
			if ri < len(s.Values) {
				v = s.Values[ri]
			}
			vals = append(vals, v)
			labels = append(labels, specFormatCompactNumber(v))
		}
	}
	return xs, ys, vals, xDom, yDom, labels
}

func extractSankeyData(spec flowfile.ChartSpec) ([]string, []plot.SankeyLink) {
	if len(spec.Columns) < 3 || len(spec.Rows) == 0 {
		return nil, nil
	}
	srcCol, dstCol, valCol := spec.Columns[0], spec.Columns[1], spec.Columns[2]
	if slices.Contains(spec.Columns, "source") {
		srcCol = "source"
	}
	if slices.Contains(spec.Columns, "target") {
		dstCol = "target"
	}
	if len(spec.YFields) > 0 {
		valCol = spec.YFields[0]
	} else if slices.Contains(spec.Columns, "value") {
		valCol = "value"
	}
	nodeIdx := map[string]int{}
	var nodes []string
	ensure := func(name string) int {
		if idx, ok := nodeIdx[name]; ok {
			return idx
		}
		idx := len(nodes)
		nodeIdx[name] = idx
		nodes = append(nodes, name)
		return idx
	}
	adj := map[int][]int{}
	var reaches func(from, target int, seen map[int]bool) bool
	reaches = func(from, target int, seen map[int]bool) bool {
		if from == target {
			return true
		}
		if seen[from] {
			return false
		}
		seen[from] = true
		for _, next := range adj[from] {
			if reaches(next, target, seen) {
				return true
			}
		}
		return false
	}
	var links []plot.SankeyLink
	for _, row := range spec.Rows {
		sn := strings.TrimSpace(row.Fields[srcCol])
		tn := strings.TrimSpace(row.Fields[dstCol])
		v, ok := row.Numeric[valCol]
		if sn == "" || tn == "" || !ok || v <= 0 {
			continue
		}
		si := ensure(sn)
		ti := ensure(tn)
		// Guard against cycles so plot.Sankey never logs warnings or drops layout.
		if si == ti || reaches(ti, si, map[int]bool{}) {
			continue
		}
		adj[si] = append(adj[si], ti)
		links = append(links, plot.SankeyLink{Source: si, Target: ti, Value: v})
	}
	return nodes, links
}

func extractTreemapData(spec flowfile.ChartSpec) (ids, parents []string, vals []float64, labels []string) {
	idCol := spec.XField
	if idCol == "" {
		for _, cand := range []string{"id", "label", "name"} {
			if slices.Contains(spec.Columns, cand) {
				idCol = cand
				break
			}
		}
	}
	parentCol := ""
	if slices.Contains(spec.Columns, "parent") {
		parentCol = "parent"
	}
	for i, row := range spec.Rows {
		id := ""
		if idCol != "" {
			id = row.Fields[idCol]
		}
		if id == "" && i < len(spec.Labels) {
			id = spec.Labels[i]
		}
		if id == "" {
			id = strconv.Itoa(i + 1)
		}
		parent := ""
		if parentCol != "" {
			parent = row.Fields[parentCol]
		}
		v := 0.0
		if len(spec.Data) > 0 && i < len(spec.Data[0].Values) && !math.IsNaN(spec.Data[0].Values[i]) {
			v = spec.Data[0].Values[i]
		}
		ids = append(ids, id)
		parents = append(parents, parent)
		vals = append(vals, v)
		labels = append(labels, id)
	}
	return ids, parents, vals, labels
}

func renderChartPlaceholder(chartType, class string, style, plotStyle core.Style, env primitiveEnv, p ui.Palette, dark bool) core.Node {
	canvas := core.Canvas{
		Style: core.Style{FlexGrow: 1},
		Draw: func(d *core.Drawing, sz core.Size) {
			w, h := float32(sz.Width), float32(sz.Height)
			if w <= 0 || h <= 0 {
				return
			}
			bg := opaqueColor(p.Inset)
			ink := ui.Mix(bg, opaqueColor(p.Text), 0.24)
			accent := opaqueColor(p.Accent)
			if env.Wireframe {
				accent = ink
			}
			d.BeginPath().RoundRect(0, 0, w, h, 8).SetFillColor(bg).Fill()
			if chartType == "pie" || chartType == "donut" {
				r := min(w, h) * 0.28
				cx, cy := w/2, h/2
				d.BeginPath().Arc(cx, cy, r, 0, 2*math.Pi, false).SetStrokeColor(ink).SetLineWidth(10).Stroke()
				d.BeginPath().Arc(cx, cy, r, -math.Pi/2, math.Pi*0.4, false).SetStrokeColor(accent).SetLineWidth(10).Stroke()
			} else {
				padX := min(w*0.1, 20)
				padY := min(h*0.18, 22)
				innerW, innerH := w-2*padX, h-2*padY
				if innerW > 10 && innerH > 10 {
					vals := []float32{0.35, 0.58, 0.42, 0.78, 0.62, 0.85}
					if chartType == "bar" || chartType == "stacked" || chartType == "grouped" || chartType == "hbar" {
						bw := innerW / float32(len(vals)) * 0.6
						step := innerW / float32(len(vals))
						for i, v := range vals {
							bh := innerH * v
							d.BeginPath().RoundRect(padX+float32(i)*step, padY+innerH-bh, bw, bh, 3).SetFillColor(ink).Fill()
						}
					} else {
						d.BeginPath()
						for i, v := range vals {
							px := padX + innerW*float32(i)/float32(len(vals)-1)
							py := padY + innerH*(1-v)
							if i == 0 {
								d.MoveTo(px, py)
							} else {
								d.LineTo(px, py)
							}
						}
						d.SetStrokeColor(accent).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).Stroke()
					}
				}
			}
			_ = dark
		},
	}
	frameStyle := plotStyle.Merge(core.Style{
		CornerRadius: 10,
		BorderCurve:  core.BorderCurveContinuous,
		BorderWidth:  1,
		BorderColor:  p.Border,
		Overflow:     core.Hidden,
	})
	return wrapPrimitiveFrame(canvas, class, style, env, frameStyle)
}

// --- 3. Table (base/datatable) ---

func renderTablePrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	parsedTable, err := specParseTable(el, env)
	spec := parsedTable.Spec
	defaultStyle := core.Style{
		CornerRadius: 10,
		BorderCurve:  core.BorderCurveContinuous,
		BorderWidth:  1,
		BorderColor:  p.Border,
		Overflow:     core.Hidden,
		Background:   p.Surface,
	}
	if !specHasClassPrefix(class, "h-", "min-h-", "size-") && style.Height == (core.Length{}) && style.MinHeight == (core.Length{}) {
		rowEst := core.Points(max(len(spec.Rows), 3)*34 + 38)
		if rowEst > 320 {
			rowEst = 320
		}
		defaultStyle.MinHeight = core.Pt(rowEst)
	}
	if err != nil || len(spec.Columns) == 0 {
		empty := core.View{
			Style:    core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(16)},
			Children: []core.Node{core.Text{Content: "No table data", Style: core.Style{FontSize: 12, Color: p.Muted}}},
		}
		return wrapPrimitiveFrame(empty, class, style, env, defaultStyle)
	}

	explicitWidths := parsedTable.ExplicitWidths
	initAvail := 0.0
	if pt, ok := style.Width.Points(); ok && pt > 0 {
		initAvail = float64(pt)
	} else if cw, _, hasW, _ := specParseClassDimensions(class); hasW && cw > 0 {
		initAvail = float64(cw)
	} else if env.ArtboardW > 0 {
		initAvail = math.Max(float64(len(spec.Columns))*72, env.ArtboardW-32)
	}
	var tableW *core.Signal[core.Points]
	if env.CX != nil {
		tableW = core.NewSignal(env.CX, core.Points(initAvail))
	}
	buildColumns := func() []datatable.Column {
		avail := initAvail
		if tableW != nil {
			avail = float64(tableW.Get())
		}
		widths := specDistributeTableColumnWidths(explicitWidths, avail)
		cols := make([]datatable.Column, len(spec.Columns))
		for i, c := range spec.Columns {
			align := datatable.AlignStartColumn
			switch strings.ToLower(c.Align) {
			case "center":
				align = datatable.AlignCenterColumn
			case "right", "end":
				align = datatable.AlignEndColumn
			}
			cols[i] = datatable.Column{
				Key:        c.Key,
				Title:      primitiveSay(env, c.Key, c.Label),
				Width:      widths[i],
				Align:      align,
				Sortable:   spec.Sortable,
				Fixed:      i < spec.PinLeft,
				FixedRight: spec.PinRight > 0 && i >= len(spec.Columns)-spec.PinRight,
			}
		}
		return cols
	}

	rows := spec.Rows
	var sortSig *core.Signal[datatable.Sort]
	if spec.Sortable && env.CX != nil {
		sortSig = core.NewSignal(env.CX, datatable.Sort{})
	}
	computeOrder := func() []int {
		order := make([]int, len(rows))
		for i := range order {
			order[i] = i
		}
		if sortSig == nil {
			return order
		}
		st := sortSig.Get()
		if st.Key == "" {
			return order
		}
		ci := slices.IndexFunc(spec.Columns, func(c flowfile.TableColumn) bool { return c.Key == st.Key })
		if ci < 0 {
			return order
		}
		sort.SliceStable(order, func(i, j int) bool {
			a, b := "", ""
			if ci < len(rows[order[i]]) {
				a = rows[order[i]][ci]
			}
			if ci < len(rows[order[j]]) {
				b = rows[order[j]][ci]
			}
			na, ea := strconv.ParseFloat(strings.ReplaceAll(a, ",", ""), 64)
			nb, eb := strconv.ParseFloat(strings.ReplaceAll(b, ",", ""), 64)
			less := a < b
			if ea == nil && eb == nil {
				less = na < nb
			}
			if st.Descending {
				return !less && a != b
			}
			return less
		})
		return order
	}
	sortedOrder := computeOrder
	if env.CX != nil {
		sortedMemo := core.NewMemoFunc(env.CX, computeOrder, slices.Equal[[]int])
		sortedOrder = sortedMemo.Get
	}

	tableStyles := func() datatable.Styles {
		surface := opaqueColor(p.Surface)
		text := opaqueColor(p.Text)
		headerBg := ui.Mix(surface, text, 0.04)
		oddBg := ui.Mix(surface, text, 0.025)
		border := ui.Mix(surface, text, 0.11)
		if dark {
			headerBg = ui.Mix(surface, text, 0.07)
			oddBg = ui.Mix(surface, text, 0.04)
			border = ui.Mix(surface, text, 0.14)
		}
		return datatable.Styles{
			Header:             core.Style{Background: headerBg, Borders: core.Edges{Bottom: 1}, BorderColor: border},
			HeaderCell:         core.Style{Padding: core.Symmetric(0, 12), Color: p.Muted, FontSize: 12, FontWeight: ui.Semibold, Borders: core.Edges{Right: 1}, BorderColor: border},
			HeaderCellSorted:   core.Style{Color: p.Text},
			HeaderCellSelected: core.Style{Background: p.Selection},
			SortIndicator:      core.Style{Color: p.Muted},
			SortAscending:      core.Style{Selected: &core.Style{Color: p.Accent}},
			SortDescending:     core.Style{Selected: &core.Style{Color: p.Accent}},
			Row:                core.Style{Background: surface, Borders: core.Edges{Bottom: 1}, BorderColor: border},
			RowOdd:             core.Style{Background: oddBg},
			RowHover:           core.Style{Background: p.Hover},
			RowSelected:        core.Style{Background: p.Selection},
			Cell:               core.Style{Padding: core.Symmetric(0, 12), Color: text, FontSize: 13},
			CellSelected:       core.Style{Background: p.Selection, BorderWidth: 1, BorderColor: p.Accent},
			CellColumnSelected: core.Style{Background: p.Selection},
			RowHeader:          core.Style{Background: headerBg, Color: p.Muted, FontSize: 11, Borders: core.Edges{Right: 1, Bottom: 1}, BorderColor: border},
			RowHeaderCorner:    core.Style{Background: headerBg, Borders: core.Edges{Right: 1, Bottom: 1}, BorderColor: border},
			FixedEdge:          core.Style{Background: border},
			Empty:              core.Style{Color: p.Muted, FontSize: 13, Padding: core.All(16)},
			CellTooltip:        core.Style{Background: surface, Color: text, BorderWidth: 1, BorderColor: border, CornerRadius: 6, Padding: core.Symmetric(4, 8), FontSize: 12},
		}
	}

	dt := datatable.DataTable{
		Columns:         buildColumns,
		RowCount:        func() int { return len(rows) },
		RowHeight:       34,
		HeaderHeight:    36,
		NoResizeColumns: !env.Interactive,
		NoMoveColumns:   !env.Interactive,
		Stripe:          func() bool { return spec.Striped },
		StylesFunc:      tableStyles,
		Style:           core.Style{FlexGrow: 1},
		OnLayout: func(b core.Bounds) {
			if tableW != nil && b.Size.Width > 0 && math.Abs(float64(b.Size.Width-tableW.GetUntracked())) > 0.5 {
				tableW.Set(b.Size.Width)
			}
		},
		Text: func(row, column int) string {
			order := sortedOrder()
			if row < 0 || row >= len(order) {
				return ""
			}
			r := rows[order[row]]
			if column < 0 || column >= len(r) {
				return ""
			}
			return r[column]
		},
		Empty: core.Text{Content: "No rows", Style: core.Style{FontSize: 12, Color: p.Muted}},
	}
	if sortSig != nil {
		dt.Sort = sortSig.Get
		if env.Interactive {
			dt.OnSortChange = sortSig.Set
		}
	}
	switch spec.Selectable {
	case "row":
		dt.NoColumnSelect = true
	case "multi":
		dt.MultiSelect = true
		dt.NoColumnSelect = true
	case "cell":
		dt.CellSelect = func() bool { return true }
	default:
		dt.NoRowSelect = true
		dt.NoColumnSelect = true
	}

	return wrapPrimitiveFrame(dt, class, style, env, defaultStyle)
}

// --- 4. Calendar (ui.Calendar + month grid) ---

func renderCalendarPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	calSpec := specParseCalendar(el, env)
	lang, mode, months, firstDay := calSpec.Lang, calSpec.Mode, calSpec.Months, calSpec.FirstDayOfWeek
	getStr, setStr := primitiveStringBinding(el, env, "selected", el.Attr("selected"))

	if mode == "month" {
		return renderMonthPickerPrimitive(el, class, style, env, p, lang, getStr, setStr)
	}

	dv := calSpec.Value
	var valFn func() base.DateValue
	if env.State != nil {
		valFn = func() base.DateValue {
			return specParseDateValue(getStr(), mode)
		}
	}
	var onChange func(base.DateValue)
	if setStr != nil {
		onChange = func(next base.DateValue) {
			setStr(specFormatDateValue(next))
		}
	}
	const (
		calMonthW core.Points = 238
		calBodyH  core.Points = 192
		calGap    core.Points = 16
	)
	nMonths := core.Points(max(months, 1))
	calW := nMonths*calMonthW + (nMonths-1)*calGap
	prevLbl, nextLbl := specCalendarNavLabels(lang)
	cell := core.Style{
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
		CornerRadius:   ui.RadiusControl - 2,
		Disabled:       &core.Style{Opacity: core.Alpha(0.45)},
	}
	strong := core.Style{
		Hover:  &core.Style{Background: p.Hover},
		Active: &core.Style{Background: p.Pressed},
	}
	cal := base.Calendar{
		Value:        valFn,
		DefaultValue: dv,
		Range:        mode == "range",
		OnChange:     onChange,
		Style:        core.Style{AlignSelf: core.AlignStart, Width: core.Pt(calW)},
		CalendarConfig: base.CalendarConfig{
			NumberOfMonths: months,
			FirstDayOfWeek: firstDay,
			PreviousLabel:  prevLbl,
			NextLabel:      nextLbl,
			HeaderStyle:    core.Style{Height: core.Pt(32), Margin: core.Edges{Bottom: 8}},
			BodyStyle:      core.Style{Height: core.Pt(calBodyH), Gap: calGap},
			ItemStyle:      cell,
			ItemStyleOf: func(kind base.CalendarItemKind) core.Style {
				switch kind {
				case base.CalendarWeekday:
					return core.Style{MinHeight: core.Pt(16), Margin: core.Edges{Bottom: 8}}
				case base.CalendarPrevious, base.CalendarNext:
					return strong.Merge(core.Style{Width: core.Pt(28), Height: core.Pt(32)})
				case base.CalendarMonthToggle, base.CalendarYearToggle:
					return strong.Merge(core.Style{Height: core.Pt(32), Padding: core.Symmetric(0, 6)})
				case base.CalendarDay:
					return strong.Merge(core.Style{
						MinHeight:   core.Pt(28),
						BorderWidth: 1,
						BorderColor: core.Transparent,
						Color:       p.Text,
						Selected:    &core.Style{Background: p.AccentFill, Color: p.OnAccent},
						Data: []core.DataStyle{
							{Name: "outside", Style: &core.Style{Color: p.Faint}},
							{Name: "range-middle", Style: &core.Style{Background: ui.Alpha(p.Accent, 0.16), Color: p.Text}},
							{Name: "today", Style: &core.Style{BorderColor: p.Accent}},
						},
					})
				default:
					return strong.Merge(core.Style{
						MinHeight: core.Pt(36),
						Color:     p.Text,
						Selected:  &core.Style{Background: p.AccentFill, Color: p.OnAccent},
					})
				}
			},
			RenderItem: func(e base.CalendarEntry) core.Node {
				switch e.Kind {
				case base.CalendarPrevious:
					return core.Icon{SVG: lucide.ChevronLeft(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: p.Muted}}
				case base.CalendarNext:
					return core.Icon{SVG: lucide.ChevronRight(), Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: p.Muted}}
				case base.CalendarMonthToggle:
					return core.Text{Content: specCalendarMonthTitle(lang, e.Year, e.Month, months > 1), MaxLines: 1, Style: core.Style{FontSize: 13, FontWeight: ui.Medium, Color: p.Text}}
				case base.CalendarYearToggle:
					return core.Text{Content: strconv.Itoa(e.Value), MaxLines: 1, Style: core.Style{FontSize: 13, FontWeight: ui.Medium, Color: p.Text}}
				case base.CalendarWeekday:
					return core.Text{Content: specCalendarWeekdayLabel(lang, e.Value), MaxLines: 1, Style: core.Style{FontSize: 10.5, Color: p.Muted}}
				case base.CalendarMonth:
					return core.Text{Content: specCalendarMonthName(lang, e.Value, true), MaxLines: 1, Style: core.Style{FontSize: 13}}
				default:
					return core.Text{Content: strconv.Itoa(e.Value), MaxLines: 1, Style: core.Style{FontSize: 13}}
				}
			},
		},
	}
	frameStyle := core.Style{
		Padding:      core.All(10),
		CornerRadius: 12,
		BorderCurve:  core.BorderCurveContinuous,
		BorderWidth:  1,
		BorderColor:  p.Border,
		Background:   p.Surface,
		AlignSelf:    core.AlignStart,
	}
	return wrapPrimitiveFrame(withAccentTheme(p, dark, func(*core.Scope) core.Node { return cal }), class, style, env, frameStyle)
}

func renderMonthPickerPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv, p ui.Palette, lang string, getStr func() string, setStr func(string)) core.Node {
	_ = el
	initial := specParseDateValue(getStr(), "month")
	year := time.Now().Year()
	if !initial.Start.IsZero() {
		year = initial.Start.Year()
	}
	var yearSig *core.Signal[int]
	if env.CX != nil {
		yearSig = core.NewSignal(env.CX, year)
	}
	currentYear := func() int {
		if yearSig != nil {
			return yearSig.Get()
		}
		return year
	}
	prevYrLabel, nextYrLabel := specCalendarYearNavLabels(lang)
	var rows []core.Node
	for r := range 4 {
		var cells []core.Node
		for c := range 3 {
			m := r*3 + c + 1
			name := specCalendarMonthName(lang, m, true)
			cells = append(cells, core.View{
				Style: core.Style{
					FlexGrow:       1,
					Height:         core.Pt(36),
					CornerRadius:   8,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					sel := specParseDateValue(getStr(), "month")
					if !sel.Start.IsZero() && sel.Start.Year() == currentYear() && int(sel.Start.Month()) == m {
						return core.Style{Background: p.AccentFill}
					}
					return core.Style{Background: p.Inset}
				},
				OnPress: func(core.PressEvent) {
					if setStr != nil {
						setStr(fmt.Sprintf("%04d-%02d", currentYear(), m))
					}
				},
				Children: []core.Node{
					core.Text{
						Content: name,
						Style:   core.Style{FontSize: 13, FontWeight: ui.Medium},
						StyleFunc: func() core.Style {
							sel := specParseDateValue(getStr(), "month")
							if !sel.Start.IsZero() && sel.Start.Year() == currentYear() && int(sel.Start.Month()) == m {
								return core.Style{Color: p.OnAccent}
							}
							return core.Style{Color: p.Text}
						},
					},
				},
			})
		}
		rows = append(rows, core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: cells})
	}
	header := core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Margin: core.Edges{Bottom: 8}},
		Children: []core.Node{
			ui.IconButton{
				Icon:  lucide.ChevronLeft,
				Label: prevYrLabel,
				OnPress: func() {
					if yearSig != nil && env.Interactive {
						yearSig.Update(func(y int) int { return y - 1 })
					}
				},
			},
			core.Text{
				ContentFunc: func() string { return strconv.Itoa(currentYear()) },
				Style:       core.Style{FontSize: 14, FontWeight: ui.Semibold, Color: p.Text},
			},
			ui.IconButton{
				Icon:  lucide.ChevronRight,
				Label: nextYrLabel,
				OnPress: func() {
					if yearSig != nil && env.Interactive {
						yearSig.Update(func(y int) int { return y + 1 })
					}
				},
			},
		},
	}
	body := core.View{
		Style:    core.Style{Width: core.Pt(238), Gap: 6},
		Children: append([]core.Node{header}, rows...),
	}
	frameStyle := core.Style{
		Padding:      core.All(12),
		CornerRadius: 12,
		BorderCurve:  core.BorderCurveContinuous,
		BorderWidth:  1,
		BorderColor:  p.Border,
		Background:   p.Surface,
		AlignSelf:    core.AlignStart,
	}
	return wrapPrimitiveFrame(body, class, style, env, frameStyle)
}

// --- 5. Map (offline vector Canvas) ---

type mapThemePalette struct {
	land       core.Color
	water      core.Color
	waterEdge  core.Color
	park       core.Color
	parkEdge   core.Color
	block      core.Color
	roadMinor  core.Color
	roadMajor  core.Color
	roadCasing core.Color
	route      core.Color
	routeGlow  core.Color
	pin        core.Color
	pinInner   core.Color
	pillBg     core.Color
	pillBorder core.Color
	pillText   core.Color
	gridMeta   core.Color
}

func resolveMapPalette(theme string, dark bool) mapThemePalette {
	switch specMapThemeFor(theme, dark) {
	case "dark":
		return mapThemePalette{
			land:       core.RGB(0x161922),
			water:      core.RGB(0x12263a),
			waterEdge:  core.RGB(0x1e3f5e),
			park:       core.RGB(0x182b24),
			parkEdge:   core.RGB(0x244236),
			block:      core.RGB(0x1c202c),
			roadMinor:  core.RGB(0x252b3b),
			roadMajor:  core.RGB(0x3a435a),
			roadCasing: core.RGB(0x10131a),
			route:      core.RGB(0x60a5fa),
			routeGlow:  core.RGBA(0x60a5fa, 0.25),
			pin:        core.RGB(0xfb7185),
			pinInner:   core.RGB(0x161922),
			pillBg:     core.RGB(0x1e222f),
			pillBorder: core.RGBA(0xffffff, 0.16),
			pillText:   core.RGB(0xf4f5f8),
			gridMeta:   core.RGBA(0xffffff, 0.45),
		}
	case "muted":
		return mapThemePalette{
			land:       core.RGB(0xe6e7ea),
			water:      core.RGB(0xd1d8df),
			waterEdge:  core.RGB(0xbac4cf),
			park:       core.RGB(0xd9dfd7),
			parkEdge:   core.RGB(0xc5cfc2),
			block:      core.RGB(0xdddfe3),
			roadMinor:  core.RGB(0xf2f3f5),
			roadMajor:  core.RGB(0xfbfbfc),
			roadCasing: core.RGB(0xc8cbd1),
			route:      core.RGB(0x475569),
			routeGlow:  core.RGBA(0x475569, 0.18),
			pin:        core.RGB(0x334155),
			pinInner:   core.RGB(0xffffff),
			pillBg:     core.RGB(0xffffff),
			pillBorder: core.RGBA(0x0f172a, 0.16),
			pillText:   core.RGB(0x1e293b),
			gridMeta:   core.RGBA(0x0f172a, 0.42),
		}
	default: // light
		return mapThemePalette{
			land:       core.RGB(0xf2efe9),
			water:      core.RGB(0xc3ddf2),
			waterEdge:  core.RGB(0x9bc4e6),
			park:       core.RGB(0xd5e8cd),
			parkEdge:   core.RGB(0xb9d6ad),
			block:      core.RGB(0xe8e4dc),
			roadMinor:  core.RGB(0xfaf8f4),
			roadMajor:  core.RGB(0xffffff),
			roadCasing: core.RGB(0xd8d3c8),
			route:      core.RGB(0x2563eb),
			routeGlow:  core.RGBA(0x2563eb, 0.20),
			pin:        core.RGB(0xe11d48),
			pinInner:   core.RGB(0xffffff),
			pillBg:     core.RGB(0xffffff),
			pillBorder: core.RGBA(0x111827, 0.14),
			pillText:   core.RGB(0x111827),
			gridMeta:   core.RGBA(0x111827, 0.42),
		}
	}
}

func mercatorWorld(c flowfile.MapCoord, zoom float64) (x, y float64) {
	scale := 256.0 * math.Pow(2, zoom)
	x = (c.Lng + 180.0) / 360.0 * scale
	latRad := clampF(c.Lat, -85.0511, 85.0511) * math.Pi / 180.0
	y = (1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * scale
	return x, y
}

func resolveMapViewport(spec flowfile.MapSpec) (center flowfile.MapCoord, zoom float64) {
	center = flowfile.MapCoord{Lat: 37.7749, Lng: -122.4194}
	zoom = 13
	if spec.HasCenter {
		center = spec.Center
	} else if len(spec.Pins) > 0 || len(spec.Route) > 0 {
		minLat, maxLat := 90.0, -90.0
		minLng, maxLng := 180.0, -180.0
		expand := func(lat, lng float64) {
			minLat = math.Min(minLat, lat)
			maxLat = math.Max(maxLat, lat)
			minLng = math.Min(minLng, lng)
			maxLng = math.Max(maxLng, lng)
		}
		for _, pin := range spec.Pins {
			expand(pin.Lat, pin.Lng)
		}
		for _, pt := range spec.Route {
			expand(pt.Lat, pt.Lng)
		}
		center = flowfile.MapCoord{Lat: (minLat + maxLat) / 2, Lng: (minLng + maxLng) / 2}
		if !spec.HasZoom {
			span := math.Max(maxLat-minLat, maxLng-minLng)
			switch {
			case span > 10:
				zoom = 4
			case span > 2:
				zoom = 7
			case span > 0.4:
				zoom = 10
			case span > 0.08:
				zoom = 12
			case span > 0.02:
				zoom = 13.5
			case span > 0.005:
				zoom = 15
			default:
				zoom = 14
			}
		}
	}
	if spec.HasZoom {
		zoom = spec.Zoom
	}
	return center, clampF(zoom, 1, 19)
}

func drawVectorMap(d *core.Drawing, sz core.Size, spec flowfile.MapSpec, dark, wireframe bool) {
	w, h := float64(sz.Width), float64(sz.Height)
	if w <= 0 || h <= 0 {
		return
	}
	mp := resolveMapPalette(spec.Theme, dark)
	if wireframe {
		mp.land = core.RGB(0xffffff)
		mp.water = core.RGBA(0x000000, 0.04)
		mp.waterEdge = core.RGBA(0x000000, 0.25)
		mp.park = core.RGBA(0x000000, 0.03)
		mp.parkEdge = core.RGBA(0x000000, 0.20)
		mp.block = core.RGBA(0x000000, 0.05)
		mp.roadMinor = core.RGBA(0x000000, 0.14)
		mp.roadMajor = core.RGBA(0x000000, 0.35)
		mp.roadCasing = core.RGBA(0x000000, 0)
		mp.route = core.RGB(0x111114)
		mp.routeGlow = core.RGBA(0x111114, 0.12)
		mp.pin = core.RGB(0x111114)
		mp.pinInner = core.RGB(0xffffff)
		mp.pillBg = core.RGB(0xffffff)
		mp.pillBorder = core.RGB(0x111114)
		mp.pillText = core.RGB(0x111114)
		mp.gridMeta = core.RGBA(0x111114, 0.5)
	}

	center, zoom := resolveMapViewport(spec)
	cxW, cyW := mercatorWorld(center, zoom)
	project := func(c flowfile.MapCoord) (float32, float32) {
		wx, wy := mercatorWorld(c, zoom)
		return float32(w/2 + (wx - cxW)), float32(h/2 + (wy - cyW))
	}

	// Deterministic subtle variation keyed off center coordinates.
	phase := math.Sin(center.Lat*12.7+center.Lng*7.3) * 0.5

	d.Save()
	// Clip to bounds.
	d.BeginPath().Rect(0, 0, float32(w), float32(h)).Clip()

	// 1. Land background.
	d.BeginPath().Rect(0, 0, float32(w), float32(h)).SetFillColor(mp.land).Fill()

	// 2. Subtle water body polygon along one edge.
	d.BeginPath()
	d.MoveTo(float32(w*0.72), float32(-4))
	d.QuadTo(float32(w*(0.62+phase*0.08)), float32(h*0.36), float32(w*(0.78+phase*0.06)), float32(h*0.64))
	d.QuadTo(float32(w*0.92), float32(h*0.84), float32(w*0.82), float32(h+4))
	d.LineTo(float32(w+4), float32(h+4))
	d.LineTo(float32(w+4), float32(-4))
	d.ClosePath()
	d.SetFillColor(mp.water).Fill()
	d.SetStrokeColor(mp.waterEdge).SetLineWidth(1).Stroke()

	// 3. Soft park / green polygons.
	parks := [][4]float64{
		{0.08, 0.14 + phase*0.04, 0.17, 0.22},
		{0.38, 0.62 - phase*0.03, 0.19, 0.18},
		{0.52, 0.08, 0.13, 0.13},
	}
	for _, pk := range parks {
		px := float32(pk[0] * w)
		py := float32(pk[1] * h)
		pw := float32(pk[2] * w)
		ph := float32(pk[3] * h)
		d.BeginPath().RoundRect(px, py, pw, ph, 10).SetFillColor(mp.park).Fill()
		d.SetStrokeColor(mp.parkEdge).SetLineWidth(0.75).Stroke()
	}

	// 4. Urban building block footprints at street zoom.
	step := clampF(26+math.Mod(zoom*7, 18), 26, 44)
	if zoom >= 11 {
		for gx := step * 0.3; gx < w*0.7; gx += step {
			for gy := step * 0.3; gy < h; gy += step {
				hash := math.Abs(math.Sin(gx*0.13 + gy*0.29 + center.Lat*5))
				if hash < 0.38 {
					continue
				}
				bw := float32(step * (0.45 + 0.25*hash))
				bh := float32(step * (0.42 + 0.22*(1-hash)))
				d.BeginPath().RoundRect(float32(gx+4), float32(gy+4), bw, bh, 2).SetFillColor(mp.block).Fill()
			}
		}
	}

	// 5. Minor street grid aligned around viewport center.
	offX := math.Mod(cxW, step)
	offY := math.Mod(cyW, step)
	d.BeginPath()
	for x := -offX; x < w+step; x += step {
		d.MoveTo(float32(x), 0).LineTo(float32(x), float32(h))
	}
	for y := -offY; y < h+step; y += step {
		d.MoveTo(0, float32(y)).LineTo(float32(w), float32(y))
	}
	d.SetStrokeColor(mp.roadMinor).SetLineWidth(1.2).Stroke()

	// 6. Major arterial roads with casing.
	drawRoad := func(x1, y1, cx1, cy1, x2, y2 float32, width float32) {
		if mp.roadCasing != 0 {
			d.BeginPath().MoveTo(x1, y1).QuadTo(cx1, cy1, x2, y2).
				SetStrokeColor(mp.roadCasing).SetLineWidth(width + 2).SetLineCap(core.CapRound).Stroke()
		}
		d.BeginPath().MoveTo(x1, y1).QuadTo(cx1, cy1, x2, y2).
			SetStrokeColor(mp.roadMajor).SetLineWidth(width).SetLineCap(core.CapRound).Stroke()
	}
	drawRoad(0, float32(h*0.34), float32(w*0.42), float32(h*(0.30+phase*0.05)), float32(w), float32(h*0.44), 3.6)
	drawRoad(float32(w*0.26), 0, float32(w*(0.30-phase*0.05)), float32(h*0.52), float32(w*0.36), float32(h), 3.2)
	drawRoad(0, float32(h*0.76), float32(w*0.50), float32(h*0.66), float32(w), float32(h*0.80), 2.6)

	// 7. Route polyline.
	if len(spec.Route) >= 2 {
		traceRoute := func() {
			d.BeginPath()
			for i, pt := range spec.Route {
				px, py := project(pt)
				if i == 0 {
					d.MoveTo(px, py)
				} else {
					d.LineTo(px, py)
				}
			}
		}
		d.SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
		traceRoute()
		d.SetStrokeColor(mp.routeGlow).SetLineWidth(7).Stroke()
		traceRoute()
		d.SetStrokeColor(mp.route).SetLineWidth(3).Stroke()
		sx, sy := project(spec.Route[0])
		ex, ey := project(spec.Route[len(spec.Route)-1])
		d.BeginPath().Ellipse(sx, sy, 4.5, 4.5).SetFillColor(mp.pinInner).Fill().SetStrokeColor(mp.route).SetLineWidth(2.2).Stroke()
		d.BeginPath().Ellipse(ex, ey, 4.5, 4.5).SetFillColor(mp.route).Fill().SetStrokeColor(mp.pinInner).SetLineWidth(1.5).Stroke()
	}

	// 8. Teardrop location pins + high-contrast label pills.
	d.SetTextAlign(core.TextAlignLeft)
	d.SetTextBaseline(core.BaselineAlphabetic)
	for _, pin := range spec.Pins {
		px, py := project(flowfile.MapCoord{Lat: pin.Lat, Lng: pin.Lng})
		// Soft drop shadow ellipse under tip.
		d.BeginPath().Ellipse(px, py+1, 5.5, 2.2).SetFillColor(core.RGBA(0x000000, 0.22)).Fill()
		// Teardrop path anchored at (px, py).
		d.BeginPath()
		d.MoveTo(px, py)
		d.CubicTo(px-2.5, py-5.5, px-9.5, py-11.5, px-9.5, py-17.5)
		d.Arc(px, py-17.5, 9.5, math.Pi, 2*math.Pi, false)
		d.CubicTo(px+9.5, py-11.5, px+2.5, py-5.5, px, py)
		d.ClosePath()
		d.SetFillColor(mp.pin).Fill()
		d.SetStrokeColor(mp.pinInner).SetLineWidth(1.5).Stroke()
		// Inner dot.
		d.BeginPath().Ellipse(px, py-17.5, 3.6, 3.6).SetFillColor(mp.pinInner).Fill()

		if pin.Label != "" {
			tw := float32(estimateTextWidth(pin.Label, 10.5, true))
			pw := tw + 12
			ph := float32(18)
			lx := float32(clampF(float64(px-pw/2), 6, math.Max(6, w-float64(pw)-6)))
			ly := float32(clampF(float64(py-32-ph), 6, math.Max(6, h-float64(ph)-6)))
			d.BeginPath().RoundRect(lx, ly, pw, ph, 6).SetFillColor(mp.pillBg).Fill()
			d.SetStrokeColor(mp.pillBorder).SetLineWidth(1).Stroke()
			d.SetFillColor(ensureContrast(mp.pillText, mp.pillBg, 4.5))
			d.FillText(pin.Label, lx+6, ly+12.5, core.Font{Size: 10.5, Weight: core.FontWeightSemibold})
		}
	}

	// 9. Subtle scale bar + zoom badge in bottom corner.
	barW := float32(48)
	bx := float32(10)
	by := float32(h - 10)
	d.BeginPath().MoveTo(bx, by-3).LineTo(bx, by).LineTo(bx+barW, by).LineTo(bx+barW, by-3).
		SetStrokeColor(mp.gridMeta).SetLineWidth(1.25).Stroke()

	d.Restore()
}

func renderMapPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	spec, err := flowfile.ParseMapSpec(el)
	if err != nil {
		spec = flowfile.MapSpec{}
	}
	canvas := core.Canvas{
		Style: core.Style{FlexGrow: 1},
		Draw: func(d *core.Drawing, sz core.Size) {
			drawVectorMap(d, sz, spec, dark, env.Wireframe)
		},
	}
	frameStyle := core.Style{
		CornerRadius: 12,
		BorderCurve:  core.BorderCurveContinuous,
		BorderWidth:  1,
		BorderColor:  p.Border,
		Overflow:     core.Hidden,
	}
	if !specHasClassPrefix(class, "h-", "min-h-", "size-") && style.Height == (core.Length{}) && style.MinHeight == (core.Length{}) {
		frameStyle.MinHeight = core.Pt(180)
	}
	return wrapPrimitiveFrame(canvas, class, style, env, frameStyle)
}

// --- 6. Overlay (sheet / dialog / popover / drawer / toast) ---

func renderOverlayPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv, renderChildren func(el flowfile.Element) []core.Node) core.Node {
	p, dark := resolvePrimitivePalette(env)
	ov := specParseOverlay(el, dark)
	kind, side, defaultOpen := ov.Kind, ov.Side, ov.Open
	key := primitiveStateKey(el, env)
	isOpen := func() bool {
		if env.State != nil {
			return env.State.OverlayOpen(key, defaultOpen)
		}
		return defaultOpen
	}
	dismiss := func() {
		if env.State != nil && env.Interactive {
			env.State.SetOverlayOpen(key, false)
		}
	}
	var kids []core.Node
	if renderChildren != nil {
		kids = renderChildren(el)
	}
	if ov.NeedsGrabber {
		grabber := core.View{
			Style: core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Bottom: 8}},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(36), Height: core.Pt(4), CornerRadius: 2, Background: p.Border}},
			},
		}
		kids = append([]core.Node{grabber}, kids...)
	}

	scrimColor := ov.Scrim
	toastChildHasSurface := ov.ToastChildHasSurface
	panelStyle := core.Style{
		Background:  p.Surface,
		BorderWidth: 1,
		BorderColor: p.Border,
		BorderCurve: core.BorderCurveContinuous,
		Padding:     core.All(16),
		Gap:         10,
		Shadows:     []core.BoxShadow{ui.Shadow(0, 12, 32, 0, ui.Black(0.24))},
	}
	if toastChildHasSurface {
		panelStyle = core.Style{
			Background: core.Transparent,
			Gap:        0,
		}
	}
	backdropStyle := core.Style{
		Position:   core.Absolute,
		Top:        core.Pt(0),
		Left:       core.Pt(0),
		Right:      core.Pt(0),
		Bottom:     core.Pt(0),
		ZIndex:     100,
		Background: scrimColor,
	}

	toastPad := core.All(16)
	if kind == "toast" {
		if specHasClassPrefix(class, "bottom-", "mb-", "pb-") {
			toastPad.Bottom = 0
		}
		if specHasClassPrefix(class, "top-", "mt-", "pt-") {
			toastPad.Top = 0
		}
		if specHasClassPrefix(class, "left-", "right-", "inset-x-", "px-", "mx-") {
			toastPad.Left = 0
			toastPad.Right = 0
		}
	}

	switch side {
	case "bottom":
		backdropStyle.JustifyContent = core.JustifyEnd
		if kind == "toast" {
			backdropStyle.AlignItems = core.AlignCenter
			backdropStyle.Padding = toastPad
			if !toastChildHasSurface {
				panelStyle.CornerRadius = 14
				panelStyle.Padding = core.Symmetric(10, 14)
			}
		} else {
			panelStyle.CornerRadii = core.Corners{TopLeft: 20, TopRight: 20}
			panelStyle.Width = core.Pct(100)
		}
	case "top":
		backdropStyle.JustifyContent = core.JustifyStart
		if kind == "toast" {
			backdropStyle.AlignItems = core.AlignCenter
			backdropStyle.Padding = toastPad
			if !toastChildHasSurface {
				panelStyle.CornerRadius = 14
				panelStyle.Padding = core.Symmetric(10, 14)
			}
		} else {
			panelStyle.CornerRadii = core.Corners{BottomLeft: 20, BottomRight: 20}
			panelStyle.Width = core.Pct(100)
		}
	case "left":
		backdropStyle.Direction = core.Row
		backdropStyle.JustifyContent = core.JustifyStart
		panelStyle.Height = core.Pct(100)
		panelStyle.Width = core.Pct(78)
		panelStyle.MaxWidth = core.Pt(300)
	case "right":
		backdropStyle.Direction = core.Row
		backdropStyle.JustifyContent = core.JustifyEnd
		panelStyle.Height = core.Pct(100)
		panelStyle.Width = core.Pct(78)
		panelStyle.MaxWidth = core.Pt(300)
	default: // center
		backdropStyle.AlignItems = core.AlignCenter
		backdropStyle.JustifyContent = core.JustifyCenter
		backdropStyle.Padding = core.All(20)
		panelStyle.CornerRadius = 16
		panelStyle.Width = core.Pct(100)
		panelStyle.MaxWidth = core.Pt(380)
	}

	panel := core.View{
		Class:    class,
		Style:    panelStyle.Merge(style),
		TestID:   env.TestID,
		OnLayout: env.OnLayout,
		// Absorb presses inside the panel so they do not dismiss via the backdrop.
		OnPress:  func(core.PressEvent) {},
		Children: kids,
	}

	var scrimPress func(core.PressEvent)
	if env.Interactive && kind != "toast" {
		scrimPress = func(core.PressEvent) { dismiss() }
	}
	scrim := core.View{
		Style:    backdropStyle,
		OnPress:  scrimPress,
		Children: []core.Node{panel},
	}
	if kind == "toast" {
		scrim.PointerEvents = core.PointerEventsNone
	}
	if env.Hide != nil {
		scrim.StyleFunc = env.Hide
	}
	return core.Show{
		When: isOpen,
		Then: func(*core.Scope) core.Node { return scrim },
	}
}

// --- 7..15. Interactive Client Controls ---

func renderSwitchPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	label := primitiveLabelText(el, env)
	disabled := el.Attr("disabled") == "true"
	checked, setChecked := primitiveBoolBinding(el, env, "checked", false)
	sw := withAccentTheme(p, dark, func(*core.Scope) core.Node {
		return ui.Switch{
			Checked:  checked,
			OnChange: setChecked,
			Disabled: func() bool { return disabled },
			Label:    label,
		}
	})
	var node core.Node = sw
	if label != "" {
		node = core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 12},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{FontSize: 14, Color: p.Text, FlexShrink: core.Shrink(1)}},
				sw,
			},
		}
	}
	return wrapPrimitiveFrame(node, class, style, env, core.Style{})
}

func renderSliderPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	slSpec := specParseSlider(el, class, style, 0, 0, env)
	label, minVal, maxVal, stepVal, disabled, vertical := slSpec.Label, slSpec.Min, slSpec.Max, slSpec.Step, slSpec.Disabled, slSpec.Vertical
	val, setVal := primitiveFloatBinding(el, env, "value", (minVal+maxVal)/2)
	axis := base.Horizontal
	slStyle := core.Style{FlexGrow: 1}
	if vertical {
		axis = base.Vertical
		slStyle = core.Style{FlexGrow: 1, AlignSelf: core.AlignCenter}
	}
	var sl core.Node
	if vertical {
		const (
			vSliderTrack core.Points = 4
			vSliderKnob  core.Points = 16
			vSliderTicks             = 60
		)
		sl = withAccentTheme(p, dark, func(cx *core.Scope) core.Node {
			colors := ui.ColorsOf(cx)
			var marks []core.Node
			if stepVal > 0 && !math.IsInf(stepVal, 0) {
				n := math.Floor((maxVal - minVal) / stepVal)
				if n >= 0 && n <= vSliderTicks {
					count := int(n)
					for i := 0; i <= count; i++ {
						f := 1 - float32(float64(i)*stepVal/(maxVal-minVal))
						marks = append(marks, core.View{
							PointerEvents: core.PointerEventsNone,
							Style: core.Style{
								Position:     core.Absolute,
								Width:        core.Pt(2),
								Height:       core.Pt(2),
								CornerRadius: 1,
								Left:         core.Pt(vSliderTrack/2 + 10),
								Top:          core.Pct(f * 100),
								Margin:       core.Edges{Top: -1},
							},
							StyleFunc: ui.Filled(colors.Track),
						})
					}
				}
			}
			var onChange func(base.SliderValue)
			if setVal != nil {
				onChange = func(v base.SliderValue) { setVal(v.End) }
			}
			return base.Slider{
				Axis:               base.Vertical,
				Value:              func() base.SliderValue { return base.SingleValue(val()) },
				OnChange:           onChange,
				Min:                func() float64 { return minVal },
				Max:                func() float64 { return maxVal },
				Step:               func() float64 { return stepVal },
				Disabled:           func() bool { return disabled },
				Label:              label,
				Marks:              marks,
				Style:              core.Style{Width: core.Pt(vSliderKnob + 4), MinHeight: core.Pt(32), FlexGrow: 1, AlignSelf: core.AlignCenter, Disabled: ui.Dimmed()},
				TrackStyle:         core.Style{FlexGrow: 1, Direction: core.Row, JustifyContent: core.JustifyCenter},
				IndicatorStyle:     core.Style{Width: core.Pt(vSliderTrack), CornerRadius: vSliderTrack / 2, Margin: core.Edges{Top: vSliderKnob / 2, Bottom: vSliderKnob / 2}},
				IndicatorStyleFunc: ui.Filled(colors.Line),
				RangeStyle:         core.Style{CornerRadius: vSliderTrack / 2},
				RangeStyleFunc:     ui.Filled(colors.AccentFill),
				ThumbStyle:         core.Style{Width: core.Pt(vSliderKnob), Height: core.Pt(vSliderKnob), CornerRadius: vSliderKnob / 2},
				ThumbStyleFunc: func() core.Style {
					return ui.FinOf(cx).Knob().Over(core.Style{
						Background:   colors.Knob(),
						BorderWidth:  1,
						BorderColor:  colors.Border(),
						FocusVisible: ui.FocusRing(cx, 2),
						Active:       &core.Style{Transform: core.Transform{Scale: 1.25, TranslateXPercent: -50, TranslateYPercent: -50}, Shadows: []core.BoxShadow{ui.Shadow(0, 6, 14, -3, ui.Black(0.18))}},
					})
				},
			}
		})
	} else {
		sl = withAccentTheme(p, dark, func(*core.Scope) core.Node {
			return ui.Slider{
				Axis:     axis,
				Value:    val,
				OnChange: setVal,
				Min:      minVal,
				Max:      maxVal,
				Step:     stepVal,
				Disabled: func() bool { return disabled },
				Label:    label,
				Style:    slStyle,
			}
		})
	}
	var node core.Node = sl
	if label != "" {
		if vertical {
			node = core.View{
				Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, Gap: 4, MinHeight: core.Pt(0)},
				Children: []core.Node{
					core.Text{
						Content:  label,
						MaxLines: 1,
						Style: core.Style{
							FontSize:   11,
							LineHeight: 14,
							Color:      p.Text,
							TextAlign:  core.TextAlignCenter,
							WhiteSpace: core.WhiteSpaceNoWrap,
							FlexShrink: core.NoShrink,
						},
					},
					sl,
					core.Text{
						ContentFunc: func() string { return specFormatCompactNumber(val()) },
						MaxLines:    1,
						Style: core.Style{
							FontSize:   11,
							LineHeight: 13,
							Color:      p.Muted,
							TextAlign:  core.TextAlignCenter,
							WhiteSpace: core.WhiteSpaceNoWrap,
							FlexShrink: core.NoShrink,
						},
					},
				},
			}
		} else {
			node = core.View{
				Style: core.Style{Gap: 4},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
						Children: []core.Node{
							core.Text{Content: label, Style: core.Style{FontSize: 13, Color: p.Text}},
							core.Text{ContentFunc: func() string { return specFormatCompactNumber(val()) }, Style: core.Style{FontSize: 12, Color: p.Muted}},
						},
					},
					sl,
				},
			}
		}
	}
	extra := core.Style{}
	if vertical {
		extra.AlignItems = core.AlignCenter
	}
	return wrapPrimitiveFrame(node, class, style, env, extra)
}

func renderInputPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, _ := resolvePrimitivePalette(env)
	label := primitiveLabelText(el, env)
	placeholder := el.Attr("placeholder")
	multiline := el.Attr("multiline") == "true"
	disabled := el.Attr("disabled") == "true"
	val, setVal := primitiveStringBinding(el, env, "value", "")
	in := ui.Input{
		Value:        val,
		DefaultValue: el.Attr("value"),
		Placeholder:  placeholder,
		Multiline:    multiline,
		Readonly:     !env.Interactive,
		Disabled:     func() bool { return disabled },
		OnChange:     setVal,
		Label:        label,
		Style:        core.Style{FlexGrow: 1},
	}
	var node core.Node = in
	if label != "" {
		node = core.View{
			Style: core.Style{Gap: 6},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{FontSize: 12, FontWeight: ui.Medium, Color: p.Muted}},
				in,
			},
		}
	}
	return wrapPrimitiveFrame(node, class, style, env, core.Style{})
}

func renderSelectPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, _ := resolvePrimitivePalette(env)
	label := primitiveLabelText(el, env)
	placeholder := el.Attr("placeholder")
	disabled := el.Attr("disabled") == "true"
	rawOpts := flowfile.ParseOptions(el.Attr("options"))
	opts := make([]ui.Option[string], len(rawOpts))
	for i, o := range rawOpts {
		opts[i] = ui.Option[string]{Value: o, Label: primitiveSay(env, "", o)}
	}
	fallback := el.Attr("value")
	if fallback == "" && placeholder == "" && len(rawOpts) > 0 {
		fallback = rawOpts[0]
	}
	val, setVal := primitiveStringBinding(el, env, "value", fallback)
	sel := ui.Select[string]{
		Options:     opts,
		Value:       val,
		OnChange:    setVal,
		Placeholder: placeholder,
		Disabled:    func() bool { return disabled },
		Label:       label,
		Style:       core.Style{Width: core.Pct(100)},
	}
	var node core.Node = sel
	if label != "" {
		node = core.View{
			Style: core.Style{Gap: 6},
			Children: []core.Node{
				core.Text{Content: label, Style: core.Style{FontSize: 12, FontWeight: ui.Medium, Color: p.Muted}},
				sel,
			},
		}
	}
	return wrapPrimitiveFrame(node, class, style, env, core.Style{})
}

func renderCheckboxPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	label := primitiveLabelText(el, env)
	disabled := el.Attr("disabled") == "true"
	checked, setChecked := primitiveBoolBinding(el, env, "checked", false)
	cb := withAccentTheme(p, dark, func(*core.Scope) core.Node {
		return ui.Checkbox{
			Checked:  checked,
			OnChange: setChecked,
			Disabled: func() bool { return disabled },
			Text:     label,
			Label:    label,
		}
	})
	return wrapPrimitiveFrame(cb, class, style, env, core.Style{})
}

func renderRadioPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	label := primitiveLabelText(el, env)
	disabled := el.Attr("disabled") == "true"
	horizontal := el.Attr("variant") == "row" || el.Attr("variant") == "horizontal"
	rawOpts := flowfile.ParseOptions(el.Attr("options"))
	fallback := el.Attr("value")
	if fallback == "" && len(rawOpts) > 0 {
		fallback = rawOpts[0]
	}
	val, setVal := primitiveStringBinding(el, env, "value", fallback)
	rg := withAccentTheme(p, dark, func(*core.Scope) core.Node {
		items := make([]core.Node, len(rawOpts))
		for i, opt := range rawOpts {
			o := opt
			var onChange func(bool)
			if setVal != nil {
				onChange = func(checked bool) {
					if checked {
						setVal(o)
					}
				}
			}
			items[i] = ui.Radio{
				Checked:  func() bool { return val() == o },
				Disabled: func() bool { return disabled },
				OnChange: onChange,
				Text:     o,
				Label:    o,
			}
		}
		return ui.RadioGroup{
			Horizontal: horizontal,
			Label:      label,
			Children:   items,
		}
	})
	return wrapPrimitiveFrame(rg, class, style, env, core.Style{})
}

func renderSegmentedPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	seg := specParseSegmented(el, env)
	label, disabled, rawOpts, fallback := seg.Label, seg.Disabled, seg.Options, seg.Selected
	opts := make([]ui.Option[string], len(rawOpts))
	for i, o := range rawOpts {
		opt := ui.Option[string]{Value: o, Label: o}
		if disabled {
			opt.Disabled = func() bool { return true }
		}
		opts[i] = opt
	}
	val, setVal := primitiveStringBinding(el, env, "value", fallback)
	tabs := withAccentTheme(p, dark, func(*core.Scope) core.Node {
		return ui.Tabs[string]{
			Variant:        ui.TabsSegmented,
			Options:        opts,
			Value:          val,
			OnChange:       setVal,
			Equal:          true,
			Label:          label,
			IndicatorStyle: core.Style{Background: p.AccentFill},
			TabStyle:       core.Style{Selected: &core.Style{Color: p.OnAccent}},
			Style:          core.Style{Width: core.Pct(100)},
		}
	})
	extra := core.Style{}
	if disabled {
		extra.Opacity = core.Alpha(0.5)
	}
	return wrapPrimitiveFrame(tabs, class, style, env, extra)
}

func renderProgressPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	pg := specParseProgress(el, class, env)
	label, minVal, maxVal := pg.Label, pg.Min, pg.Max
	rawVal, _ := primitiveFloatBinding(el, env, "value", minVal)
	pct := func() float32 {
		span := maxVal - minVal
		if span <= 0 {
			return 0
		}
		v := (rawVal() - minVal) / span * 100
		return float32(clampF(v, 0, 100))
	}
	if pg.Ring {
		size := pg.RingSize
		ring := ui.ProgressRing{
			Value: pct,
			Size:  size,
			Tint:  func() core.Color { return p.Accent },
			Label: label,
		}
		var node core.Node = ring
		if pg.ShowCenterLabel {
			fontSize := max(core.Points(9), size*0.24)
			centerText := core.Text{
				ContentFunc: func() string {
					if label != "" && len([]rune(label)) <= 5 {
						return label
					}
					return fmt.Sprintf("%d%%", int(pct()+0.5))
				},
				MaxLines: 1,
				Style:    core.Style{FontSize: fontSize, FontWeight: ui.Semibold, Color: p.Text},
			}
			node = core.View{
				Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{
					ring,
					core.View{
						PointerEvents: core.PointerEventsNone,
						Style:         core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
						Children:      []core.Node{centerText},
					},
				},
			}
		}
		return wrapPrimitiveFrame(node, class, style, env, core.Style{})
	}
	bar := withAccentTheme(p, dark, func(*core.Scope) core.Node {
		return ui.Progress{
			Value: pct,
			Label: label,
			Style: core.Style{FlexGrow: 1},
		}
	})
	var node core.Node = bar
	if label != "" {
		node = core.View{
			Style: core.Style{Gap: 6},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
					Children: []core.Node{
						core.Text{Content: label, Style: core.Style{FontSize: 12, Color: p.Text}},
						core.Text{ContentFunc: func() string { return fmt.Sprintf("%d%%", int(pct()+0.5)) }, Style: core.Style{FontSize: 12, Color: p.Muted}},
					},
				},
				bar,
			},
		}
	}
	return wrapPrimitiveFrame(node, class, style, env, core.Style{})
}

func renderAvatarPrimitive(el flowfile.Element, class string, style core.Style, env primitiveEnv) core.Node {
	p, dark := resolvePrimitivePalette(env)
	av := specParseAvatar(el, class, style, env)
	name, src, defaultSize, size, cornerR := av.Name, av.Src, av.DefaultSize, av.Size, av.CornerRadius
	status := ui.AvatarNoStatus
	switch av.Status {
	case specAvatarOnline:
		status = ui.AvatarOnline
	case specAvatarOffline:
		status = ui.AvatarOffline
	}
	cw, ch, _, _ := specParseClassDimensions(class)
	styleW, hasStyleW := style.Width.Points()
	styleH, hasStyleH := style.Height.Points()
	hasAnyW, hasAnyH := av.HasAnyW, av.HasAnyH
	hasClassW, hasClassH := cw > 0, ch > 0

	frameStyle := core.Style{
		CornerRadius:   cornerR,
		FlexShrink:     core.NoShrink,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
	}
	if !hasAnyW && !hasAnyH {
		frameStyle.Width = core.Pt(defaultSize)
		frameStyle.Height = core.Pt(defaultSize)
	} else if !hasAnyW && hasStyleH && styleH > 0 {
		frameStyle.Width = core.Pt(styleH)
	} else if !hasAnyH && hasStyleW && styleW > 0 {
		frameStyle.Height = core.Pt(styleW)
	} else if !hasAnyW && hasClassH && ch > 0 {
		frameStyle.Width = core.Pt(ch)
	} else if !hasAnyH && hasClassW && cw > 0 {
		frameStyle.Height = core.Pt(cw)
	}

	fillFull := core.Style{Width: core.Pct(100), Height: core.Pct(100)}
	mediaStyle := core.Style{
		Width:          core.Pct(100),
		Height:         core.Pct(100),
		CornerRadius:   cornerR,
		Overflow:       core.Hidden,
		Background:     p.Inset,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
	}

	var media core.Node
	if src != "" {
		if data, ok := primitiveReadAsset(env, src); ok && len(data) > 0 {
			if flowfile.IsSVGAsset(src) || looksLikeSVGBytes(data) {
				theme := core.DefaultTheme()
				if env.Vars != nil {
					theme = themeOf(env.Vars, env.Modes)
				}
				resolved := svgResolveVars(string(data), env.Vars, env.Modes, dark, theme)
				if doc, err := core.ParseSVG([]byte(resolved)); err == nil {
					media = core.SVGView{SVG: doc, Style: fillFull, Label: name}
				}
			} else {
				media = core.Image{
					Source:     core.ImageSource{Data: data},
					ResizeMode: core.Cover,
					Style:      fillFull,
					Label:      name,
				}
			}
		} else if strings.Contains(src, "://") || strings.HasPrefix(strings.ToLower(src), "data:") {
			media = ui.Avatar{
				Name:   name,
				Image:  core.Src(src),
				Size:   size,
				Label:  name,
				Style:  fillFull,
				Status: ui.AvatarNoStatus,
			}
		}
	}
	if media == nil {
		fontSize := max(core.Points(8), 6+size*0.16)
		media = core.Text{
			Content:  av.Initials,
			MaxLines: 1,
			Style:    core.Style{FontSize: fontSize, LineHeight: fontSize + 2, FontWeight: ui.Medium, Color: p.Text},
		}
	}

	children := []core.Node{core.View{Style: mediaStyle, Children: []core.Node{media}}}
	if status != ui.AvatarNoStatus {
		dot := min(core.Points(14), max(core.Points(8), 4+size/6))
		inset := max(core.Points(0), (size-48)/10)
		edge := core.Points(2)
		if size < 32 {
			edge = 1.5
		}
		tone := p.Up
		if status == ui.AvatarOffline {
			tone = p.Faint
		}
		children = append(children, core.View{
			Style: core.Style{
				Position:     core.Absolute,
				Right:        core.Pt(inset),
				Bottom:       core.Pt(inset),
				Width:        core.Pt(dot),
				Height:       core.Pt(dot),
				CornerRadius: dot / 2,
				BorderWidth:  edge,
				BorderColor:  p.Surface,
				Background:   tone,
			},
		})
	}
	wrapper := core.View{
		Style:    core.Style{Width: core.Pct(100), Height: core.Pct(100), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
		Children: children,
	}
	return wrapPrimitiveFrame(wrapper, class, style, env, frameStyle)
}
