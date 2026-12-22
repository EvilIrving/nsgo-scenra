package scenraview

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// variablesPane is the open folder's editable Variables and Locales Studio:
// a segmented switcher chooses between variables.yaml (with mode tabs, light
// and dark values, and inline editing) and the merged locales/*.yaml catalog
// table. It follows the files as the user or agent updates them.
func variablesPane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	state := newVarStudioState(cx, e)
	tabBar := core.View{TestID: "variables-studio-bar",
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Padding: core.Edges{Top: 16, Right: 32, Bottom: 12, Left: 32},
			Borders: core.Edges{Bottom: 1}},
		StyleFunc: func() core.Style { return core.Style{BorderColors: core.EdgeColors{Bottom: colors.Line()}} },
		Children: []core.Node{
			ui.Tabs[string]{
				Variant: ui.TabsSegmented,
				Label:   tr.Variables(),
				TestID:  "variables-studio-tabs",
				Options: []ui.Option[string]{
					{Value: varStudioTabVariables, Label: tr.Variables()},
					{Value: varStudioTabLocales, Label: tr.LocalesTab()},
				},
				Value:    state.tab.Get,
				OnChange: state.tab.Set,
			},
		}}
	content := core.Dynamic(func(cx *core.Scope) core.Node {
		if state.tab.Get() == varStudioTabLocales {
			return localesTabPane(cx, e, state)
		}
		return variablesTabPane(cx, e, state)
	})
	return core.View{Style: ui.FillRest, Children: []core.Node{backdrop(e, colors.Background), tabBar, content}}
}

func variablesTabPane(cx *core.Scope, e *Editor, state *varStudioState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	file := core.NewMemoFunc(cx, func() struct {
		root string
		a    asset
	} {
		root := e.root.Get()
		if root == "" {
			root = e.studioRoot()
		}
		return struct {
			root string
			a    asset
		}{root: root, a: e.assets.Get()[flowfile.VariablesFile]}
	}, func(x, y struct {
		root string
		a    asset
	}) bool {
		return x.root == y.root && x.a.stamp == y.a.stamp
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		snap := file.Get()
		a, root := snap.a, snap.root
		if a.err != "" {
			return problemPane(cx, e, func() string { return tr.VariablesBroken(a.err) }, e.a.ask(),
				func() string { return tr.FixFilePrompt(flowfile.VariablesFile, a.err) }, "variables-broken")
		}
		rawData, localExists := readProjectFileBytes(root, flowfile.VariablesFile)
		_, _, hasParent := findInheritedFile(root, flowfile.VariablesFile)
		inheritedOnly := !localExists && hasParent
		if !localExists && !hasParent && (a.vars == nil || len(a.vars.Names) == 0) {
			return core.View{TestID: "variables-message", Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 12},
				Children: []core.Node{
					ui.Icon(lucide.Palette, 28, colors.Muted),
					core.Text{Content: tr.VariablesEmpty(), Style: core.Style{FontSize: 13, LineHeight: 19, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(360)},
						StyleFunc: ui.Colored(colors.Muted)},
					inlineErrorNode(cx, state.varPageErr, "variables-error"),
					ui.Button{Text: tr.CreateVariables(), Icon: lucide.Plus, Variant: ui.ButtonPrimary,
						Disabled: e.Working, TestID: "variables-create",
						OnPress: func() { state.createStarterVariables(e) }},
				}}
		}
		vars := a.vars
		kids := []core.Node{variablesToolbar(cx, e, state, vars, localExists)}
		if inheritedOnly {
			kids = append(kids, variablesInheritedBanner(cx, e, state))
		}
		kids = append(kids,
			inlineErrorNode(cx, state.varPageErr, "variables-error"),
			core.Show{When: func() bool { return localExists && state.showAddMode.Get() }, Then: func(cx *core.Scope) core.Node {
				return variableAddModeForm(cx, e, state)
			}},
			core.Show{When: func() bool { return localExists && state.showAddVar.Get() }, Then: func(cx *core.Scope) core.Node {
				return variableAddForm(cx, e, state)
			}},
		)
		if vars == nil || len(vars.Names) == 0 {
			kids = append(kids, core.View{TestID: "variables-message", Style: core.Style{Padding: core.Symmetric(32, 0), AlignItems: core.AlignCenter, Gap: 8},
				Children: []core.Node{
					ui.Icon(lucide.Palette, 24, colors.Muted),
					core.Text{Content: tr.VarEmptyWithFile(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				}})
		} else {
			table := core.Dynamic(func(cx *core.Scope) core.Node {
				var words []string
				for _, ax := range vars.Axes {
					if m, ok := state.picked.Get()[ax.Name]; ok {
						words = append(words, m)
					}
				}
				return variablesTable(cx, e, state, root, vars, vars.WithModes(vars.Defaults(), strings.Join(words, " ")), rawData, localExists)
			})
			kids = append(kids, table)
		}
		return ui.ScrollView{TestID: "variables", Style: ui.FillRest,
			ContentStyle: core.Style{Padding: core.Symmetric(24, 32), Gap: 20, MaxWidth: core.Pt(1080)},
			Children:     kids}
	})
}

// variableColumns are how wide the name and value columns of the
// variables' table are beside each other.
const (
	variableNameWidth    = 220
	variableValueGrow    = 1
	variableActionsWidth = 84
)

// variablesTable is a row of each of vars, in modes, under the heading of
// its group, with its value in light and in dark and inline edit/delete controls.
func variablesTable(cx *core.Scope, e *Editor, state *varStudioState, root string, vars *flowfile.Variables, modes []string, rawData []byte, writable bool) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	base := core.DefaultTheme()
	light := vars.Resolve(append(slices.Clone(modes), "light"), themeColors(base, false))
	dark := vars.Resolve(append(slices.Clone(modes), "dark"), themeColors(base, true))
	_, derivedFrom := inspectVariablesYAML(rawData, vars)
	line := func() core.Style {
		return core.Style{Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: colors.Line()}}
	}
	head := core.View{Style: core.Style{Direction: core.Row, Gap: 16, Padding: core.Symmetric(8, 0)}, StyleFunc: line, Children: []core.Node{
		core.Text{Content: tr.VariableName(), Style: ui.TypeCaption.Merge(core.Style{Width: core.Pt(variableNameWidth), FlexShrink: core.Shrink(0)}), StyleFunc: ui.Colored(colors.Muted)},
		core.Text{Content: tr.VariableLight(), Style: ui.TypeCaption.Merge(core.Style{FlexGrow: variableValueGrow, FlexBasis: core.Pt(0)}), StyleFunc: ui.Colored(colors.Muted)},
		core.Text{Content: tr.VariableDark(), Style: ui.TypeCaption.Merge(core.Style{FlexGrow: variableValueGrow, FlexBasis: core.Pt(0)}), StyleFunc: ui.Colored(colors.Muted)},
		core.View{Style: core.Style{Width: core.Pt(variableActionsWidth), FlexShrink: core.NoShrink}},
	}}
	rows := []core.Node{head}
	group := ""
	for _, name := range vars.Names {
		n := name
		if g := vars.Group(n); g != group {
			group = g
			if g != "" {
				rows = append(rows, core.Text{Content: g, TestID: "variables-group-" + g,
					Style: ui.TypeLabel.Merge(core.Style{Padding: core.Edges{Top: 16, Bottom: 4}}), StyleFunc: ui.Colored(colors.Text)})
			}
		}
		appearanceModes := func(m string) []string { return append(slices.Clone(modes), m) }
		cell := func(r flowfile.Resolved, m, testID string) core.Node {
			src, _ := vars.Source(n, appearanceModes(m))
			return variableCell(cx, r, n, src, testID)
		}
		label := n
		if group != "" {
			label = strings.TrimPrefix(n, group+"-")
		}
		_, isDerived := derivedFrom[n]
		dataArea := core.View{
			Style: core.Style{Direction: core.Row, Gap: 16, AlignItems: core.AlignCenter, FlexGrow: 1, MinWidth: core.Pt(0), CornerRadius: 6, Padding: core.Symmetric(4, 0)},
			StyleFunc: func() core.Style {
				if !writable {
					return core.Style{}
				}
				return core.Style{Hover: &core.Style{Background: colors.Hover()}}
			},
			Children: []core.Node{
				core.Text{Content: label, MaxLines: 1, Label: n,
					Style: ui.TypeCode.Merge(core.Style{Width: core.Pt(variableNameWidth), FlexShrink: core.Shrink(0)}), StyleFunc: ui.Colored(colors.Text)},
				cell(light, "light", "variable-"+n+"-light"),
				cell(dark, "dark", "variable-"+n+"-dark"),
			},
		}
		if writable {
			dataArea.OnPress = func(core.PressEvent) {
				if e.locked() {
					state.varPageErr.Set(tr.VarLocked())
					return
				}
				state.openVarEdit(root, vars, n)
			}
		}
		actions := core.Dynamic(func(cx *core.Scope) core.Node {
			if !writable {
				return core.View{Style: core.Style{Width: core.Pt(variableActionsWidth), FlexShrink: core.NoShrink}}
			}
			if !isDerived && state.confirmDeleteVar.Get() == n {
				return core.View{Style: core.Style{Width: core.Pt(variableActionsWidth), FlexShrink: core.NoShrink, Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, Gap: 2},
					Children: []core.Node{
						ui.IconButton{Icon: lucide.Check, Label: tr.Delete(), Size: 24, Tint: colors.Danger,
							Disabled: e.Working, TestID: "variable-delete-confirm-" + n,
							OnPress: func() { state.deleteVar(e, n) }},
						ui.IconButton{Icon: lucide.X, Label: tr.Cancel(), Size: 24, Tint: colors.Muted,
							TestID:  "variable-delete-cancel-" + n,
							OnPress: func() { state.confirmDeleteVar.Set("") }},
					}}
			}
			var btns []core.Node
			if isDerived {
				btns = append(btns, core.Text{Content: tr.VarFromShades(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)})
			}
			btns = append(btns, ui.IconButton{Icon: lucide.Pencil, Label: tr.ActionEdit(), Size: 24, Tint: colors.Muted,
				Disabled: e.Working, TestID: "variable-edit-" + n,
				OnPress: func() { state.openVarEdit(root, vars, n) }})
			if !isDerived {
				btns = append(btns, ui.IconButton{Icon: lucide.Trash, Label: tr.Delete(), Size: 24, Tint: colors.Muted,
					Disabled: e.Working, TestID: "variable-delete-" + n,
					OnPress: func() { state.confirmDeleteVar.Set(n) }})
			}
			return core.View{Style: core.Style{Width: core.Pt(variableActionsWidth), FlexShrink: core.NoShrink, Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, Gap: 2},
				Children: btns}
		})
		rows = append(rows, core.View{StyleFunc: line, Children: []core.Node{
			core.View{TestID: "variable-" + n, Style: core.Style{Direction: core.Row, Gap: 16, AlignItems: core.AlignCenter, Padding: core.Symmetric(6, 0)},
				Children: []core.Node{dataArea, actions}},
			core.Show{When: func() bool { return writable && state.editingVar.Get() == n }, Then: func(cx *core.Scope) core.Node {
				return variableInlineEditor(cx, e, state, n)
			}},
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
