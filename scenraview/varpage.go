package scenraview

import (
	"maps"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// variablesPane is the open folder's variables as a table, as Figma's
// variables are: a row of each, under its group, with its value in light
// and in dark, in the modes the tabs of the other axes pick, and the
// expression the file gives it there when that says more than the
// value. It reads the variables as the scan does, so it follows the
// file as the agent writes it.
func variablesPane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	picked := core.NewSignalFunc(cx, map[string]string(nil), maps.Equal[map[string]string])
	message := func(icon func() *core.SVG, text string) core.Node {
		return core.View{TestID: "variables-message", Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 10},
			Children: []core.Node{
				ui.Icon(icon, 28, colors.Muted),
				core.Text{Content: text, Style: core.Style{FontSize: 13, LineHeight: 19, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(360)},
					StyleFunc: ui.Colored(colors.Muted)},
			}}
	}
	file := core.NewMemoFunc(cx, func() asset { return e.assets.Get()[flowfile.VariablesFile] },
		func(a, b asset) bool { return a.stamp == b.stamp })
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		a := file.Get()
		switch {
		case a.err != "":
			return problemPane(cx, e, func() string { return tr.VariablesBroken(a.err) }, e.a.ask(),
				func() string { return tr.FixFilePrompt(flowfile.VariablesFile, a.err) }, "variables-broken")
		case a.vars == nil || len(a.vars.Names) == 0:
			return message(lucide.Palette, tr.VariablesEmpty())
		}
		vars := a.vars
		var tabs []core.Node
		for _, ax := range vars.Axes {
			var options []ui.Option[string]
			for _, m := range ax.Modes {
				options = append(options, ui.Option[string]{Value: m, Label: m})
			}
			tabs = append(tabs, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
				core.Text{Content: ax.Name, Style: ui.TypeLabel, StyleFunc: ui.Colored(colors.Muted)},
				ui.Tabs[string]{Variant: ui.TabsSegmented, Options: options, Label: ax.Name, TestID: "variables-axis-" + ax.Name,
					Value: func() string {
						if m, ok := picked.Get()[ax.Name]; ok && slices.Contains(ax.Modes, m) {
							return m
						}
						return ax.Modes[0]
					},
					OnChange: func(m string) {
						next := maps.Clone(picked.GetUntracked())
						if next == nil {
							next = map[string]string{}
						}
						next[ax.Name] = m
						picked.Set(next)
					}},
			}})
		}
		table := core.Dynamic(func(cx *core.Scope) core.Node {
			var words []string
			for _, ax := range vars.Axes {
				if m, ok := picked.Get()[ax.Name]; ok {
					words = append(words, m)
				}
			}
			return variablesTable(cx, vars, vars.WithModes(vars.Defaults(), strings.Join(words, " ")))
		})
		kids := []core.Node{}
		if len(tabs) > 0 {
			kids = append(kids, core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 24}, Children: tabs})
		}
		return ui.ScrollView{TestID: "variables", Style: ui.FillRest,
			ContentStyle: core.Style{Padding: core.Symmetric(24, 32), Gap: 20, MaxWidth: core.Pt(1080)},
			Children:     append(kids, table)}
	})
	return core.View{Style: ui.FillRest, Children: []core.Node{backdrop(e, colors.Background), body}}
}

// variableColumns are how wide the name and value columns of the
// variables' table are beside each other.
const (
	variableNameWidth = 220
	variableValueGrow = 1
)

// variablesTable is a row of each of vars, in modes, under the heading of
// its group, with its value in light and in dark.
func variablesTable(cx *core.Scope, vars *flowfile.Variables, modes []string) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	base := core.DefaultTheme()
	light := vars.Resolve(append(slices.Clone(modes), "light"), themeColors(base, false))
	dark := vars.Resolve(append(slices.Clone(modes), "dark"), themeColors(base, true))
	line := func() core.Style {
		return core.Style{Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: colors.Line()}}
	}
	head := core.View{Style: core.Style{Direction: core.Row, Gap: 16, Padding: core.Symmetric(8, 0)}, StyleFunc: line, Children: []core.Node{
		core.Text{Content: tr.VariableName(), Style: ui.TypeCaption.Merge(core.Style{Width: core.Pt(variableNameWidth), FlexShrink: core.Shrink(0)}), StyleFunc: ui.Colored(colors.Muted)},
		core.Text{Content: tr.VariableLight(), Style: ui.TypeCaption.Merge(core.Style{FlexGrow: variableValueGrow, FlexBasis: core.Pt(0)}), StyleFunc: ui.Colored(colors.Muted)},
		core.Text{Content: tr.VariableDark(), Style: ui.TypeCaption.Merge(core.Style{FlexGrow: variableValueGrow, FlexBasis: core.Pt(0)}), StyleFunc: ui.Colored(colors.Muted)},
	}}
	rows := []core.Node{head}
	group := ""
	for _, name := range vars.Names {
		if g := vars.Group(name); g != group {
			group = g
			if g != "" {
				rows = append(rows, core.Text{Content: g, TestID: "variables-group-" + g,
					Style: ui.TypeLabel.Merge(core.Style{Padding: core.Edges{Top: 16, Bottom: 4}}), StyleFunc: ui.Colored(colors.Text)})
			}
		}
		appearanceModes := func(m string) []string { return append(slices.Clone(modes), m) }
		cell := func(r flowfile.Resolved, m, testID string) core.Node {
			src, _ := vars.Source(name, appearanceModes(m))
			return variableCell(cx, r, name, src, testID)
		}
		label := name
		if group != "" {
			label = strings.TrimPrefix(name, group+"-")
		}
		rows = append(rows, core.View{TestID: "variable-" + name, Style: core.Style{Direction: core.Row, Gap: 16, AlignItems: core.AlignCenter, Padding: core.Symmetric(10, 0)},
			StyleFunc: line, Children: []core.Node{
				core.Text{Content: label, MaxLines: 1, Label: name,
					Style: ui.TypeCode.Merge(core.Style{Width: core.Pt(variableNameWidth), FlexShrink: core.Shrink(0)}), StyleFunc: ui.Colored(colors.Text)},
				cell(light, "light", "variable-"+name+"-light"),
				cell(dark, "dark", "variable-"+name+"-dark"),
			}})
	}
	return core.View{Children: rows}
}

// variableCell is the value of the variable name r has, with a swatch of
// a color, a bar as long as a length and a font's own letters, and the
// expression src the file gives it when it is no plain value; or why it
// has none.
func variableCell(cx *core.Scope, r flowfile.Resolved, name, src, testID string) core.Node {
	colors := ui.ColorsOf(cx)
	grow := core.Style{FlexGrow: variableValueGrow, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10}
	v, ok := r.Values[name]
	if !ok {
		return core.View{TestID: testID, Style: grow, Children: []core.Node{
			ui.Icon(lucide.TriangleAlert, 14, colors.Danger),
			core.Text{Content: r.Problems[name], MaxLines: 2, Style: ui.TypeCaption.Merge(core.Style{FlexShrink: core.Shrink(1)}), StyleFunc: ui.Colored(colors.Danger)},
		}}
	}
	var kids []core.Node
	switch v.Kind {
	case flowfile.ColorValue:
		kids = append(kids, core.View{TestID: testID + "-swatch",
			Style:     core.Style{Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 6, BorderWidth: 1, FlexShrink: core.Shrink(0), Background: core.Color(v.Color.RGBA())},
			StyleFunc: func() core.Style { return core.Style{BorderColor: colors.Border()} }})
	case flowfile.LengthValue:
		kids = append(kids, core.View{Style: core.Style{Width: core.Pt(24), AlignItems: core.AlignStart, FlexShrink: core.Shrink(0)}, Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(core.Points(min(max(v.Num, 1), 24))), Height: core.Pt(6), CornerRadius: 3},
				StyleFunc: ui.Filled(colors.Muted)}}})
	case flowfile.StringValue:
		if strings.HasPrefix(name, "font") {
			kids = append(kids, core.Text{Content: "Aa", Style: core.Style{FontSize: 16, LineHeight: 24, FontFamily: v.Str, Width: core.Pt(24), FlexShrink: core.Shrink(0)},
				StyleFunc: ui.Colored(colors.Text)})
		}
	}
	text := []core.Node{core.Text{Content: v.String(), MaxLines: 1, Style: ui.TypeCode, StyleFunc: ui.Colored(colors.Text)}}
	if s := strings.TrimSpace(src); s != "" && s != v.String() {
		text = append(text, core.Text{Content: s, MaxLines: 1, Style: ui.TypeCaption.Merge(core.Style{FontFamily: ui.Mono}), StyleFunc: ui.Colored(colors.Muted)})
	}
	kids = append(kids, core.View{Style: core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: text})
	return core.View{TestID: testID, Style: grow, Children: kids}
}
