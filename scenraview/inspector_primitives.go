package scenraview

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

func primitivePropertyFields(
	cx *core.Scope,
	elKind string,
	fieldGroup func(string) string,
	getAttr func(string) string,
	setAttr func(attr, val, group string) bool,
	disabled func() bool,
	tr locales.Messages,
) []core.Node {
	boolChip := func(attr, label string) core.Node {
		return propChip(cx, label, "prop-"+attr, nil,
			func() bool { return getAttr(attr) == "true" },
			disabled,
			func() {
				next := "true"
				if getAttr(attr) == "true" {
					next = "false"
				}
				setAttr(attr, next, "")
			},
		)
	}
	textAttr := func(attr, label string, code bool) core.Node {
		grp := fieldGroup(attr)
		return propEditInput(cx, propInputOptions{
			label: label, testID: "prop-" + attr, inputTestID: "prop-" + attr + "-input",
			code: code, liveGroup: grp, disabled: disabled,
			get:    func() string { return getAttr(attr) },
			commit: func(v, g string) bool { return setAttr(attr, strings.TrimSpace(v), g) },
		})
	}
	selectAttr := func(attr, label string, opts []string) core.Node {
		options := make([]ui.Option[string], 0, len(opts)+1)
		options = append(options, ui.Option[string]{Value: "", Label: tr.InspNone()})
		for _, o := range opts {
			options = append(options, ui.Option[string]{Value: o, Label: o})
		}
		return propSelectCell(cx, label, "prop-"+attr, options,
			func() string { return getAttr(attr) },
			func(v string) { setAttr(attr, v, "") },
			disabled,
		)
	}

	var out []core.Node
	switch elKind {
	case "chart":
		out = append(out,
			selectAttr("type", tr.PropChartType(), []string{"line", "area", "bar", "pie", "donut", "sparkline"}),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("legend", tr.PropLegend()),
				boolChip("smooth", tr.PropSmooth()),
			}},
		)
	case "table":
		out = append(out,
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("striped", tr.PropStriped()),
				boolChip("sortable", tr.PropSortable()),
				boolChip("selectable", tr.PropSelectable()),
			}},
		)
	case "map":
		out = append(out,
			selectAttr("theme", tr.PropMapTheme(), []string{"light", "dark", "muted", "satellite"}),
			textAttr("zoom", tr.PropZoom(), true),
		)
	case "overlay":
		out = append(out,
			selectAttr("kind", tr.PropOverlayKind(), []string{"sheet", "dialog", "popover", "drawer"}),
			selectAttr("side", tr.PropOverlaySide(), []string{"bottom", "top", "left", "right", "center"}),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("open", tr.PropOpen()),
			}},
			textAttr("trigger", tr.PropTrigger(), true),
		)
	case "switch", "checkbox":
		out = append(out,
			textAttr("label", tr.PropLabel(), false),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("checked", tr.PropChecked()),
				boolChip("disabled", tr.PropDisabled()),
			}},
			textAttr("trigger", tr.PropTrigger(), true),
		)
	case "slider", "progress":
		out = append(out,
			textAttr("label", tr.PropLabel(), false),
			textAttr("value", tr.PropValue(), true),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("disabled", tr.PropDisabled()),
			}},
		)
	case "input":
		out = append(out,
			textAttr("label", tr.PropLabel(), false),
			textAttr("value", tr.PropValue(), false),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("disabled", tr.PropDisabled()),
			}},
		)
	case "select", "radio", "segmented":
		out = append(out,
			textAttr("label", tr.PropLabel(), false),
			textAttr("value", tr.PropValue(), false),
			textAttr("options", tr.PropOptions(), true),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6, Wrap: core.Wrap}, Children: []core.Node{
				boolChip("disabled", tr.PropDisabled()),
			}},
		)
	case "avatar":
		out = append(out, textAttr("label", tr.PropLabel(), false))
	}
	return out
}
