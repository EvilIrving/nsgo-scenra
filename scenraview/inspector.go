package scenraview

import (
	"encoding/base64"
	"fmt"
	"maps"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	inspectorWidth                = 280
	inspectorMinWidth core.Points = 220
	inspectorMaxWidth core.Points = 520
	layersHeight      core.Points = 260
	layersMinHeight   core.Points = 120
	layersMaxHeight   core.Points = 640
	propsMinHeight    core.Points = 120
	layerIndent       core.Points = 10
	layerChevronSize  core.Points = 14
	svgPreviewHeight  core.Points = 88

	layerScreenPrefix = "screen:"
	layerFlowPrefix   = "flow:"
)

func screenLayerKey(i int) string { return layerScreenPrefix + strconv.Itoa(i) }
func flowLayerKey(i int) string   { return layerFlowPrefix + strconv.Itoa(i) }

func parseScreenLayer(key string) (int, bool) {
	s, ok := strings.CutPrefix(key, layerScreenPrefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

func parseFlowLayer(key string) (int, bool) {
	s, ok := strings.CutPrefix(key, layerFlowPrefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

// inspector is the right sidebar: the layers of the open file on top,
// over the properties of what is selected in it.
func inspector(cx *core.Scope, e *Editor, floating bool) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	treeSel := ui.NewSelection(cx, false)
	// containerSel keeps a screen or flow root selected in the tree,
	// which the document's element and node selections do not hold.
	containerSel := core.NewSignal(cx, "")
	collapsed := core.NewSignalFunc(cx, map[string]bool(nil), maps.Equal[map[string]bool])
	shown := core.NewMemo(cx, e.cur)

	hasDoc := func() bool {
		return !e.empty() && e.page.Get() == "" && !e.cur().unread()
	}

	// Switching documents clears local tree state and resets expansion.
	cx.Effect(func() {
		shown.Get()
		core.Untracked(cx, func() bool {
			containerSel.Set("")
			collapsed.Set(nil)
			return true
		})
	})

	// Reveal expands every ancestor of key so it is visible in the tree.
	reveal := func(key string) {
		cur := collapsed.GetUntracked()
		if len(cur) == 0 {
			return
		}
		var next map[string]bool
		clear := func(k string) {
			if cur[k] {
				if next == nil {
					next = maps.Clone(cur)
				}
				delete(next, k)
			}
		}
		if screen, path, ok := splitKey(key); ok {
			clear(screenLayerKey(screen))
			if at, err := flowfile.ParsePath(path); err == nil {
				for i := 1; i < len(at); i++ {
					clear(elementKey(screen, flowfile.FormatPath(at[:i])))
				}
			}
		} else if flow, _, ok := splitNode(key); ok {
			clear(flowLayerKey(flow))
		}
		if next != nil {
			collapsed.Set(next)
		}
	}

	// Follow the canvas selection in the layers tree.
	cx.Effect(func() {
		if !hasDoc() {
			core.Untracked(cx, func() bool {
				containerSel.Set("")
				if treeSel.Len() > 0 {
					treeSel.Clear()
				}
				return true
			})
			return
		}
		d := e.cur()
		f := d.doc.Get()
		var key string
		if f.Kind == flowfile.Chart {
			key = d.selected.Get()
		} else {
			key = d.element.Get()
		}
		core.Untracked(cx, func() bool {
			if key != "" {
				containerSel.Set("")
				reveal(key)
				if !treeSel.Has(key) {
					treeSel.Set(key)
				}
				return true
			}
			// Keep a screen or flow root selected while it still exists in the tree.
			if c := containerSel.GetUntracked(); c != "" {
				valid := false
				if i, ok := parseScreenLayer(c); ok && f.Kind != flowfile.Chart && len(f.Screens) > 1 && i < len(f.Screens) {
					valid = true
				} else if i, ok := parseFlowLayer(c); ok && f.Kind == flowfile.Chart && len(f.Flows) > 1 && i < len(f.Flows) {
					valid = true
				}
				if valid {
					if !treeSel.Has(c) {
						treeSel.Set(c)
					}
					return true
				}
				containerSel.Set("")
			}
			if treeSel.Len() > 0 {
				treeSel.Clear()
			}
			return true
		})
	})

	// Follow clicks in the layers tree on the canvas.
	cx.Effect(func() {
		keys := treeSel.Keys()
		if len(keys) == 0 {
			return
		}
		key, ok := keys[0].(string)
		if !ok || key == "" {
			return
		}
		core.Untracked(cx, func() bool {
			if !hasDoc() {
				return true
			}
			d := e.shown()
			f := d.doc.GetUntracked()
			if _, ok := parseScreenLayer(key); ok {
				containerSel.Set(key)
				if d.element.GetUntracked() != "" {
					d.element.Set("")
				}
				return true
			}
			if _, ok := parseFlowLayer(key); ok {
				containerSel.Set(key)
				if d.selected.GetUntracked() != "" {
					d.selected.Set("")
				}
				return true
			}
			containerSel.Set("")
			if f.Kind == flowfile.Chart {
				if d.selected.GetUntracked() != key {
					d.selected.Set(key)
					e.revealNode(key)
				}
				return true
			}
			if d.element.GetUntracked() != key {
				d.element.Set(key)
			}
			return true
		})
	})

	roots := func() []string {
		if !hasDoc() {
			return nil
		}
		f := e.cur().doc.Get()
		if f.Kind == flowfile.Chart {
			if len(f.Flows) == 1 {
				nodes := f.Flows[0].Nodes
				out := make([]string, len(nodes))
				for j, n := range nodes {
					out[j] = nodeKey(0, n.ID)
				}
				return out
			}
			out := make([]string, len(f.Flows))
			for i := range f.Flows {
				out[i] = flowLayerKey(i)
			}
			return out
		}
		if len(f.Screens) == 1 {
			els := f.Screens[0].UI
			out := make([]string, len(els))
			for j := range els {
				out[j] = elementKey(0, strconv.Itoa(j))
			}
			return out
		}
		out := make([]string, len(f.Screens))
		for i := range f.Screens {
			out[i] = screenLayerKey(i)
		}
		return out
	}

	children := func(key string) []string {
		if !hasDoc() {
			return nil
		}
		f := e.cur().doc.Get()
		if f.Kind == flowfile.Chart {
			if i, ok := parseFlowLayer(key); ok && i < len(f.Flows) {
				nodes := f.Flows[i].Nodes
				out := make([]string, len(nodes))
				for j, n := range nodes {
					out[j] = nodeKey(i, n.ID)
				}
				return out
			}
			return nil
		}
		if i, ok := parseScreenLayer(key); ok && i < len(f.Screens) {
			els := f.Screens[i].UI
			out := make([]string, len(els))
			for j := range els {
				out[j] = elementKey(i, strconv.Itoa(j))
			}
			return out
		}
		if screen, path, ok := splitKey(key); ok && screen < len(f.Screens) {
			if el, ok := flowfile.ElementAt(f.Screens[screen].UI, path); ok && len(el.Children) > 0 {
				out := make([]string, len(el.Children))
				for j := range el.Children {
					out[j] = elementKey(screen, path+"."+strconv.Itoa(j))
				}
				return out
			}
		}
		return nil
	}

	labelOf := func(key string) string {
		if !hasDoc() {
			return ""
		}
		return layerLabel(e.cur().doc.Get(), e.assets.Get(), i18n.Language(cx), key, tr)
	}

	iconOf := func(key string) (func() *core.SVG, func() core.Color) {
		if !hasDoc() {
			return lucide.Square, colors.Muted
		}
		return layerIcon(e.cur().doc.Get(), key, colors)
	}

	sectionHeader := func(title string) core.Node {
		return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Padding: core.Edges{Left: 12, Right: 12, Top: 10, Bottom: 4}, FlexShrink: core.Shrink(0)},
			Children: []core.Node{
				core.Text{Content: title, Style: ui.TypeCaption.Merge(core.Style{FontWeight: ui.Semibold}), StyleFunc: ui.Colored(colors.Muted)},
			}}
	}

	emptyNote := func(text, testID string) core.Node {
		return core.View{TestID: testID, Style: core.Style{Padding: core.Symmetric(8, 12)}, Children: []core.Node{
			core.Text{Content: text, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		}}
	}

	setExpanded := func(key string, open bool) {
		next := maps.Clone(collapsed.GetUntracked())
		if next == nil {
			next = map[string]bool{}
		}
		if open {
			delete(next, key)
		} else {
			next[key] = true
		}
		collapsed.Set(next)
	}

	var expandedIDs []string
	var buildItems func(keys []string) []base.TreeItem
	buildItems = func(keys []string) []base.TreeItem {
		out := make([]base.TreeItem, 0, len(keys))
		for _, key := range keys {
			item := base.TreeItem{ID: key, Label: labelOf(key)}
			if kids := children(key); len(kids) > 0 {
				if !collapsed.Get()[key] {
					expandedIDs = append(expandedIDs, key)
					item.Children = buildItems(kids)
				} else {
					item.Children = []base.TreeItem{{ID: key + "\x00"}}
				}
			}
			out = append(out, item)
		}
		return out
	}
	walked := core.NewMemoFunc(cx, func() []base.TreeItem {
		expandedIDs = nil
		return buildItems(roots())
	}, func(a, b []base.TreeItem) bool { return false })

	rowSurface := core.Style{
		Direction: core.Row, AlignItems: core.AlignCenter,
		MinHeight: core.Pt(ui.RowHeight - 8), Padding: core.Symmetric(0, 4),
		CornerRadius: ui.RadiusControl, MinWidth: core.Pt(0), Cursor: core.CursorDefault,
	}
	layersTree := base.Tree{
		TestID:        "layers",
		Label:         tr.Layers(),
		EstimatedSize: 28,
		Items:         walked.Get,
		Expanded: func() []string {
			walked.Get()
			return expandedIDs
		},
		Selected: func() *string {
			if key, ok := treeSel.Cursor().(string); ok {
				return &key
			}
			return nil
		},
		OnSelectedChange: func(id string) { treeSel.Set(id) },
		OnExpand:         func(id string) { setExpanded(id, true) },
		OnCollapse:       func(id string) { setExpanded(id, false) },
		Empty:            emptyNote(tr.LayersEmpty(), "layers-empty"),
		Style:            core.Style{MinHeight: core.Pt(0), CornerRadius: ui.RadiusControl}.Merge(ui.FillRest),
		StyleFunc:        func() core.Style { return core.Style{FocusVisible: ui.FocusRing(cx, 2)} },
		ListStyle:        core.Style{Padding: core.All(4)},
		ItemStyle:        core.Style{CornerRadius: ui.RadiusControl, MinWidth: core.Pt(0)},
		ItemStyleFunc:    func() core.Style { return core.Style{FocusVisible: ui.FocusRing(cx, -2)} },
		Row: func(cx *core.Scope, r base.TreeRow) core.Node {
			key := func() string { return r.Entry().ID }
			chevron := base.Button{
				Label:                       tr.Expand(),
				NoFocus:                     true,
				Expanded:                    r.Expanded,
				AccessibilityElementsHidden: func() bool { return !r.Entry().Folder },
				OnPress:                     func(core.PressEvent) { r.Toggle() },
				Style: core.Style{
					Width: core.Pt(layerChevronSize), Height: core.Pt(layerChevronSize),
					FlexShrink: core.NoShrink, CornerRadius: ui.RadiusSmall,
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					s := core.Style{Color: colors.Muted()}
					if !r.Entry().Folder {
						s.Opacity, s.Cursor = core.Alpha(0), core.CursorDefault
					}
					if r.Expanded() {
						s.Transform = core.Transform{Rotate: 90}
					}
					return s
				},
				Children: []core.Node{ui.Icon(lucide.ChevronRight, 11, ui.Inherited)},
			}
			if !ui.ReduceMotion(cx) {
				chevron.Style.Transition = core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionTransform}
			}
			row := core.View{
				Style: rowSurface,
				StyleFunc: func() core.Style {
					c := colors.Now()
					return core.Style{
						Color:    c.Text,
						Selected: &core.Style{Background: ui.Alpha(c.Text, 0.1)},
						Focus:    &core.Style{OutlineWidth: 2, OutlineColor: c.Info, OutlineOffset: -2},
					}
				},
				Selected: func() bool { return treeSel.Has(key()) },
				OnPress: func(ev core.PressEvent) {
					treeSel.Set(key())
					r.TakeKeys()
					if ev.Clicks == 2 {
						r.Toggle()
					}
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
						StyleFunc: func() core.Style {
							return core.Style{Padding: core.Edges{Left: core.Points(r.Entry().Depth) * layerIndent}}
						},
						Children: []core.Node{
							chevron,
							core.Dynamic(func(cx *core.Scope) core.Node {
								svg, tint := iconOf(key())
								return ui.Icon(svg, 13, tint)
							}),
							core.Text{
								ContentFunc: func() string { return labelOf(key()) },
								MaxLines:    1,
								Style:       ui.TypeBody.Merge(core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}),
								StyleFunc:   ui.Colored(colors.Text),
							},
							layerBadges(cx, func() layerMarks {
								if !hasDoc() {
									return layerMarks{}
								}
								return marksOf(e.cur().doc.Get(), key())
							}),
						},
					},
				},
			}
			return ui.ContextMenu{
				Trigger: row,
				Children: []core.Node{
					ui.MenuItem{
						Text:     tr.ExportPNG(),
						Icon:     lucide.ImageDown,
						OnSelect: func() { e.ExportLayerPNG(key()) },
						TestID:   "layer-export-png",
					},
				},
			}
		},
	}

	propsBody := core.Dynamic(func(cx *core.Scope) core.Node {
		if !hasDoc() {
			return emptyNote(tr.NoSelection(), "properties-empty")
		}
		d := e.cur()
		f := d.doc.Get()
		if f.Kind == flowfile.Chart {
			if key := d.selected.Get(); key != "" {
				if n, ok := nodeOf(f, key); ok {
					return nodeProperties(cx, n, tr)
				}
			}
			if i, ok := parseFlowLayer(containerSel.Get()); ok && i < len(f.Flows) {
				return flowProperties(cx, f.Flows[i], tr)
			}
			if len(f.Flows) == 1 {
				return flowProperties(cx, f.Flows[0], tr)
			}
			return emptyNote(tr.NoSelection(), "properties-empty")
		}
		if key := d.element.Get(); key != "" {
			if el, ok := elementOf(f, key); ok {
				return elementProperties(cx, f, e.assets.Get(), key, el, tr)
			}
		}
		if i, ok := parseScreenLayer(containerSel.Get()); ok && i < len(f.Screens) {
			return screenProperties(cx, f, i, tr)
		}
		if len(f.Screens) == 1 {
			return screenProperties(cx, f, 0, tr)
		}
		return emptyNote(tr.NoSelection(), "properties-empty")
	})

	var totalHeight core.Points
	setLayersHeight := func(h core.Points, save bool) {
		if totalHeight > 0 {
			if limit := max(layersMinHeight, totalHeight-propsMinHeight); h > limit {
				h = limit
			}
		}
		e.setLayersHeight(h, save)
	}

	layersPanel := core.View{
		TestID: "layers-panel",
		Style:  core.Style{FlexShrink: core.Shrink(0), Overflow: core.Hidden},
		StyleFunc: func() core.Style {
			h := e.layersHeight.Get()
			return core.Style{
				Height: core.Pt(h), MinHeight: core.Pt(h),
				Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: colors.Line()},
			}
		},
		Children: []core.Node{
			sectionHeader(tr.Layers()),
			layersTree,
			panelResizeHandle(cx, base.Vertical, base.HandleTrailing, 1, tr.ResizeLayers(), "layers-resize",
				e.layersHeight.GetUntracked, setLayersHeight, layersHeight),
		},
	}

	propsPanel := core.View{
		TestID: "properties-panel",
		Style:  ui.FillRest.Merge(core.Style{Overflow: core.Hidden}),
		Children: []core.Node{
			sectionHeader(tr.Properties()),
			ui.ScrollView{
				TestID:       "properties",
				Style:        ui.FillRest,
				EdgeColor:    colors.Surface,
				ContentStyle: core.Style{Padding: core.Edges{Left: 12, Right: 12, Top: 4, Bottom: 12}, Gap: 12},
				Children:     []core.Node{propsBody},
			},
		},
	}

	style := core.Style{FlexShrink: core.Shrink(0)}
	if floating {
		// A card stacks its content, which must fill the card's height,
		// not its own, for the properties to scroll.
		style = ui.FillRest
	}
	return core.View{TestID: "inspector", Style: style,
		OnLayout: func(b core.Bounds) { totalHeight = b.Size.Height },
		StyleFunc: func() core.Style {
			w := e.inspectorWidth.Get()
			s := core.Style{Width: core.Pt(w), MinWidth: core.Pt(w)}
			if floating {
				return s
			}
			return s.Merge(core.Style{Background: colors.Surface(), Borders: core.Edges{Left: 1}, BorderColors: core.EdgeColors{Left: colors.Line()}})
		},
		Children: []core.Node{
			layersPanel,
			propsPanel,
			panelResizeHandle(cx, base.Horizontal, base.HandleLeading, -1, tr.ResizeInspector(), "inspector-resize",
				e.inspectorWidth.GetUntracked, e.setInspectorWidth, inspectorWidth),
		}}
}

// layerLabel is the display label of a layer row in the tree.
func layerLabel(f flowfile.File, pics assets, lang, key string, tr locales.Messages) string {
	if f.Kind == flowfile.Chart {
		if i, ok := parseFlowLayer(key); ok && i < len(f.Flows) {
			fl := f.Flows[i]
			if name := pics.named(lang, fl.Key, fl.Name); name != "" {
				return name
			}
			if fl.ID != "" {
				return fl.ID
			}
			return tr.Flows()
		}
		if n, ok := nodeOf(f, key); ok {
			if n.Label != "" {
				return n.Label
			}
			return n.ID
		}
		return ""
	}
	if i, ok := parseScreenLayer(key); ok && i < len(f.Screens) {
		s := f.Screens[i]
		if name := pics.named(lang, s.Key, s.Name); name != "" {
			return name
		}
		if s.ID != "" {
			return s.ID
		}
		return string(f.Kind)
	}
	el, ok := elementOf(f, key)
	if !ok {
		return ""
	}
	if name := el.Attr("name"); name != "" {
		return name
	}
	switch el.Kind {
	case "text":
		if k := el.Attr("key"); k != "" {
			return pics.say(lang, k, el.Text)
		}
		if el.Text != "" {
			return el.Text
		}
	case "use", "icon", "slot", "fill":
		if el.Text != "" {
			return el.Text
		}
	case "image", "video", "model":
		if el.Text != "" {
			return el.Text
		}
		if src := el.Attr("src"); src != "" {
			return src
		}
	case "box":
		if out := el.Attr("outlet"); out != "" {
			return out
		}
		if panel := el.Attr("panel"); panel != "" {
			return panel
		}
		// A box is named by what it holds first, as a design's boxes seldom have names of their own.
		if what := heldName(el.Children, pics, lang); what != "" {
			return what
		}
	}
	return el.Kind
}

// heldName is the first words, component or icon in els and what they hold, depth first, "" for none.
func heldName(els []flowfile.Element, pics assets, lang string) string {
	for _, el := range els {
		switch el.Kind {
		case "text":
			if k := el.Attr("key"); k != "" {
				if s := pics.say(lang, k, el.Text); s != "" {
					return s
				}
			}
			if el.Text != "" {
				return el.Text
			}
		case "use", "icon":
			if el.Text != "" {
				return el.Text
			}
		}
		if what := heldName(el.Children, pics, lang); what != "" {
			return what
		}
	}
	return ""
}

// layerIcon is the icon and tint of a layer row in the tree.
func layerIcon(f flowfile.File, key string, colors ui.Colors) (func() *core.SVG, func() core.Color) {
	if f.Kind == flowfile.Chart {
		if _, ok := parseFlowLayer(key); ok {
			return lucide.Workflow, colors.Muted
		}
		if n, ok := nodeOf(f, key); ok {
			switch n.Kind {
			case "start":
				return lucide.Play, colors.Up
			case "end":
				return lucide.Flag, colors.Danger
			case "decision":
				return lucide.Split, colors.Warn
			case "data":
				return lucide.Database, colors.Info
			case "note":
				return lucide.StickyNote, colors.Muted
			}
			return lucide.ListChecks, colors.Accent
		}
		return lucide.ListChecks, colors.Muted
	}
	if i, ok := parseScreenLayer(key); ok && i < len(f.Screens) {
		if f.Kind == flowfile.Component {
			return lucide.Component, colors.Muted
		}
		if f.Screens[i].In != "" {
			return lucide.PanelsTopLeft, colors.Muted
		}
		return deviceIcon(f.Screens[i].Device), colors.Muted
	}
	el, ok := elementOf(f, key)
	if !ok {
		return lucide.Square, colors.Muted
	}
	switch el.Kind {
	case "box":
		if el.Attr("outlet") != "" {
			return lucide.Frame, colors.Muted
		}
		return lucide.Square, colors.Muted
	case "text":
		return lucide.Type, colors.Muted
	case "icon":
		return lucide.Shapes, colors.Muted
	case "image":
		return lucide.Image, colors.Muted
	case "video":
		return lucide.Video, colors.Muted
	case "model":
		return lucide.Box, colors.Muted
	case "svg":
		return lucide.PenTool, colors.Muted
	case "use":
		return lucide.Component, ui.Fixed(componentColor)
	case "slot":
		return lucide.SquareDashed, colors.Muted
	case "fill":
		return lucide.SquarePlus, colors.Muted
	}
	return lucide.Square, colors.Muted
}

// propField shows a read-only Sketch-style inspector cell with a muted label
// over a subtle inset value box.
func propField(cx *core.Scope, label, value string, code bool, testID string) core.Node {
	colors := ui.ColorsOf(cx)
	valStyle := ui.TypeBody
	if code {
		valStyle = ui.TypeCode
	}
	return propCell(cx, label, testID, core.Text{
		Content:   value,
		Style:     valStyle.Merge(core.Style{MinWidth: core.Pt(0)}),
		StyleFunc: ui.Colored(colors.Text),
	})
}

// propIconField shows a read-only Sketch-style inspector cell with a leading
// icon beside the value.
func propIconField(cx *core.Scope, label, value string, icon func() *core.SVG, tint func() core.Color, testID string) core.Node {
	colors := ui.ColorsOf(cx)
	return propCell(cx, label, testID, core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, MinWidth: core.Pt(0)},
		Children: []core.Node{
			core.View{Style: core.Style{FlexShrink: core.Shrink(0)}, Children: []core.Node{ui.Icon(icon, 14, tint)}},
			core.Text{Content: value, Style: ui.TypeCode.Merge(core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}), StyleFunc: ui.Colored(colors.Text)},
		},
	})
}

// propTapField shows an element's tap as what it does, in words, with the attribute as written in its tooltip; a tap that does not parse shows as written.
func propTapField(cx *core.Scope, tr locales.Messages, tap string) core.Node {
	colors := ui.ColorsOf(cx)
	t, err := flowfile.ParseTap(tap)
	if err != nil {
		return propIconField(cx, tr.PropTap(), tap, lucide.MousePointerClick, colors.Muted, "prop-tap")
	}
	return propCell(cx, tr.PropTap(), "prop-tap", ui.Tooltip{Text: tap, Placement: core.PlaceBottom, Trigger: core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, MinWidth: core.Pt(0)},
		Children: []core.Node{
			core.View{Style: core.Style{FlexShrink: core.Shrink(0)}, Children: []core.Node{ui.Icon(lucide.MousePointerClick, 14, colors.Muted)}},
			core.Text{Content: tapLabel(tr, t), TestID: "prop-tap-text", Style: ui.TypeBody.Merge(core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}), StyleFunc: ui.Colored(colors.Text)},
		},
	}})
}

// tapLabel says what the tap t does.
func tapLabel(tr locales.Messages, t flowfile.Tap) string {
	switch t.Action {
	case flowfile.TapOpen:
		return tr.TapOpens(t.Target)
	case flowfile.TapClose:
		switch t.Target {
		case "":
			return tr.TapCloses()
		case flowfile.Window:
			return tr.TapClosesWindow()
		}
		return tr.TapClosesDesign(t.Target)
	}
	return tr.TapShows(t.Target)
}

// deviceName is the name of a design's device, as the sidebar's tabs give it; one Scenra does not know shows as written.
func deviceName(tr locales.Messages, device string) string {
	switch device {
	case "", "phone":
		return tr.PhoneScreens()
	case "tablet":
		return tr.TabletScreens()
	case "desktop":
		return tr.DesktopScreens()
	}
	return device
}

// propCell wraps a read-only inspector value box under its caption label.
func propCell(cx *core.Scope, label, testID string, content core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{TestID: testID, Style: core.Style{Gap: 3, MinWidth: core.Pt(0)}, Children: []core.Node{
		core.Text{Content: label, MaxLines: 1, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		core.View{
			Style: core.Style{
				Padding:        core.Symmetric(5, 8),
				MinHeight:      core.Pt(26),
				CornerRadius:   ui.RadiusControl,
				BorderWidth:    1,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors.Inset(), BorderColor: colors.Line()}
			},
			Children: []core.Node{content},
		},
	}}
}

// propSVGPreview renders an inline SVG preview in a read-only inset well.
func propSVGPreview(cx *core.Scope, label string, doc *core.SVG, caption, testID string) core.Node {
	colors := ui.ColorsOf(cx)
	children := []core.Node{
		core.Text{Content: label, MaxLines: 1, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		core.View{
			Style: core.Style{
				Padding:        core.All(10),
				CornerRadius:   ui.RadiusControl,
				BorderWidth:    1,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Overflow:       core.Hidden,
			},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors.Inset(), BorderColor: colors.Line()}
			},
			Children: []core.Node{
				core.SVGView{
					SVG:       doc,
					TestID:    testID + "-preview",
					Style:     core.Style{Width: core.Pct(100), Height: core.Pt(svgPreviewHeight)},
					StyleFunc: ui.Colored(colors.Text),
				},
			},
		},
	}
	if caption != "" {
		children = append(children, core.Text{
			Content:   caption,
			MaxLines:  1,
			Style:     ui.TypeCode.Merge(core.Style{FontSize: 11, MinWidth: core.Pt(0)}),
			StyleFunc: ui.Colored(colors.Muted),
		})
	}
	return core.View{TestID: testID, Style: core.Style{Gap: 4, MinWidth: core.Pt(0)}, Children: children}
}

// propGrid arranges compact read-only cells into 2-column Sketch-style rows.
func propGrid(cells []core.Node) []core.Node {
	var rows []core.Node
	for i := 0; i < len(cells); i += 2 {
		if i+1 < len(cells) {
			rows = append(rows, core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignStart, Gap: 8},
				Children: []core.Node{
					core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)}, Children: []core.Node{cells[i]}},
					core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)}, Children: []core.Node{cells[i+1]}},
				},
			})
		} else {
			rows = append(rows, cells[i])
		}
	}
	return rows
}

// propGroups stacks non-empty property groups separated by subtle hairline dividers.
func propGroups(cx *core.Scope, groups ...[]core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	var out []core.Node
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		if len(out) == 0 {
			out = append(out, core.View{Style: core.Style{Gap: 8}, Children: g})
		} else {
			out = append(out, core.View{
				Style: core.Style{Padding: core.Edges{Top: 10}, Gap: 8},
				StyleFunc: func() core.Style {
					return core.Style{Borders: core.Edges{Top: 1}, BorderColors: core.EdgeColors{Top: colors.Line()}}
				},
				Children: g,
			})
		}
	}
	return core.View{Style: core.Style{Gap: 10}, Children: out}
}

// parseSVGSource parses an SVG from an inline <svg> document, a
// data:image/svg+xml URI (raw, URL-encoded or base64), or a project .svg asset.
func parseSVGSource(value string, pics assets) (*core.SVG, bool) {
	s := strings.TrimSpace(value)
	if s == "" {
		return nil, false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "<svg") || strings.HasPrefix(lower, "<?xml") {
		doc, err := core.ParseSVG([]byte(s))
		return doc, err == nil
	}
	if strings.HasPrefix(lower, "data:image/svg+xml") {
		header, payload, ok := strings.Cut(s, ",")
		if !ok {
			return nil, false
		}
		var raw []byte
		if strings.Contains(strings.ToLower(header), ";base64") {
			clean := strings.Map(func(r rune) rune {
				if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
					return -1
				}
				return r
			}, payload)
			var err error
			if raw, err = base64.StdEncoding.DecodeString(clean); err != nil {
				if raw, err = base64.RawStdEncoding.DecodeString(clean); err != nil {
					if raw, err = base64.URLEncoding.DecodeString(clean); err != nil {
						return nil, false
					}
				}
			}
		} else {
			if strings.Contains(payload, "%") {
				if unescaped, err := url.PathUnescape(payload); err == nil {
					payload = unescaped
				}
			}
			raw = []byte(payload)
		}
		doc, err := core.ParseSVG(raw)
		return doc, err == nil
	}
	if p, ok := flowfile.AssetPath(s); ok && strings.EqualFold(path.Ext(p), ".svg") {
		if pic, ok := pics[p]; ok {
			if data := pic.bytes(); len(data) > 0 {
				doc, err := core.ParseSVG(data)
				return doc, err == nil
			}
		}
	}
	return nil, false
}

// svgCaption returns a short file-path caption for an SVG source, omitting
// raw inline XML and data URIs.
func svgCaption(src string) string {
	s := strings.TrimSpace(src)
	lower := strings.ToLower(s)
	if s == "" || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "<svg") || strings.HasPrefix(lower, "<?xml") {
		return ""
	}
	return s
}

// elementProperties renders the read-only Sketch-style properties of a selected
// design or component element.
func elementProperties(cx *core.Scope, f flowfile.File, pics assets, key string, el flowfile.Element, tr locales.Messages) core.Node {
	colors := ui.ColorsOf(cx)
	identity := []core.Node{
		propField(cx, tr.PropKind(), el.Kind, true, "prop-kind"),
		propField(cx, tr.PropPath(), keyLabel(f, key), true, "prop-path"),
	}
	shortAttrs := []struct {
		key   string
		label string
	}{
		{"name", tr.PropName()},
		{"key", tr.PropKey()},
		{"outlet", tr.PropOutlet()},
		{"panel", tr.PropPanel()},
		{"glass", tr.PropGlass()},
		{"mode", tr.PropMode()},
	}
	seen := map[string]bool{
		"note": true, "src": true, "tap": true, "class": true,
		"camera": el.Kind == "model", "scene-camera": el.Kind == "model", "spin": el.Kind == "model",
		"lighting": el.Kind == "model", "shading": el.Kind == "model",
		"sky": el.Kind == "model", "grid": el.Kind == "model", "floor": el.Kind == "model",
		"isolate": el.Kind == "model", "hide": el.Kind == "model",
		"params": el.Kind == "model", "seed": el.Kind == "model",
		"anim": el.Kind == "model", "anim-time": el.Kind == "model",
	}
	for _, spec := range shortAttrs {
		seen[spec.key] = true
		if v := el.Attr(spec.key); v != "" {
			identity = append(identity, propField(cx, spec.label, v, true, "prop-"+spec.key))
		}
	}

	var content []core.Node
	if el.Text != "" {
		switch el.Kind {
		case "use":
			content = append(content, propIconField(cx, tr.PropComponent(), el.Text, lucide.Component, ui.Fixed(componentColor), "prop-text"))
		case "icon":
			content = append(content, propIconField(cx, tr.PropIcon(), el.Text, iconNamed(el.Text), colors.Text, "prop-text"))
		case "slot", "fill":
			content = append(content, propField(cx, tr.PropSlot(), el.Text, true, "prop-text"))
		case "svg":
			if doc, ok := parseSVGSource(el.Text, pics); ok {
				content = append(content, propSVGPreview(cx, tr.PropText(), doc, "", "prop-text"))
			} else {
				content = append(content, propField(cx, tr.PropText(), el.Text, true, "prop-text"))
			}
		default:
			content = append(content, propField(cx, tr.PropText(), el.Text, false, "prop-text"))
		}
	}
	if src := el.Attr("src"); src != "" {
		if doc, ok := parseSVGSource(src, pics); ok {
			content = append(content, propSVGPreview(cx, tr.PropSrc(), doc, svgCaption(src), "prop-src"))
		} else {
			content = append(content, propField(cx, tr.PropSrc(), src, true, "prop-src"))
		}
	}
	if el.Kind == "model" {
		camera := el.Camera()
		modelFields := []core.Node{
			propField(cx, tr.PropCamera(), degrees(camera.Azimuth)+" "+degrees(camera.Elevation), true, "prop-camera"),
			propField(cx, tr.PropSpin(), tr.DegreesPerSecond(degrees(el.Spin())), true, "prop-spin"),
		}
		for _, spec := range []struct {
			key   string
			label string
		}{
			{"scene-camera", tr.PropSceneCamera()},
			{"lighting", tr.PropLighting()},
			{"shading", tr.PropShading()},
			{"sky", tr.PropSky()},
			{"grid", tr.PropGrid()},
			{"floor", tr.PropFloor()},
			{"seed", tr.PropSeed()},
			{"anim-time", tr.PropAnimTime()},
		} {
			if v := el.Attr(spec.key); v != "" {
				modelFields = append(modelFields, propField(cx, spec.label, v, true, "prop-"+spec.key))
			}
		}
		content = append(content, propGrid(modelFields)...)
		for _, spec := range []struct {
			key   string
			label string
		}{
			{"anim", tr.PropAnim()},
			{"isolate", tr.PropIsolate()},
			{"hide", tr.PropHide()},
			{"params", tr.PropParams()},
		} {
			if v := el.Attr(spec.key); v != "" {
				content = append(content, propField(cx, spec.label, v, true, "prop-"+spec.key))
			}
		}
	}
	if note := el.Attr("note"); note != "" {
		content = append(content, propField(cx, tr.Note(), note, false, "prop-note"))
	}

	var style []core.Node
	if tap := el.Attr("tap"); tap != "" {
		style = append(style, propTapField(cx, tr, tap))
	}
	if class := el.Attr("class"); class != "" {
		style = append(style, propField(cx, tr.PropClass(), class, true, "prop-class"))
	}
	for _, k := range slices.Sorted(maps.Keys(el.Attrs)) {
		if seen[k] || el.Attrs[k] == "" {
			continue
		}
		v := el.Attrs[k]
		if doc, ok := parseSVGSource(v, pics); ok {
			style = append(style, propSVGPreview(cx, k, doc, svgCaption(v), "prop-"+k))
		} else {
			style = append(style, propField(cx, k, v, true, "prop-"+k))
		}
	}
	return propGroups(cx, propGrid(identity), content, style)
}

// degrees writes an angle.
func degrees(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "°" }

// screenProperties renders the read-only Sketch-style properties of a selected
// screen or component root.
func screenProperties(cx *core.Scope, f flowfile.File, idx int, tr locales.Messages) core.Node {
	s := f.Screens[idx]
	short := []core.Node{
		propField(cx, tr.PropKind(), string(f.Kind), true, "prop-kind"),
	}
	if s.ID != "" {
		short = append(short, propField(cx, tr.PropID(), s.ID, true, "prop-id"))
	}
	if f.Kind == flowfile.Design {
		short = append(short, propField(cx, tr.PropDevice(), deviceName(tr, s.Device), false, "prop-device"))
	}
	if w, h := f.Size(idx); w > 0 || h > 0 {
		short = append(short, propField(cx, tr.PropSize(), fmt.Sprintf("%d × %d", w, h), true, "prop-size"))
	}
	if s.Name != "" {
		short = append(short, propField(cx, tr.PropName(), s.Name, false, "prop-name"))
	}
	if s.Key != "" {
		short = append(short, propField(cx, tr.PropKey(), s.Key, true, "prop-key"))
	}
	if s.In != "" {
		short = append(short, propField(cx, tr.PropIn(), s.In, true, "prop-in"))
	}
	if s.Mode != "" {
		short = append(short, propField(cx, tr.PropMode(), s.Mode, true, "prop-mode"))
	}
	var long []core.Node
	if s.Class != "" {
		long = append(long, propField(cx, tr.PropClass(), s.Class, true, "prop-class"))
	}
	if s.Backdrop != "" {
		long = append(long, propField(cx, tr.PropBackdrop(), s.Backdrop, true, "prop-backdrop"))
	}
	if len(s.Variants) > 0 {
		ids := make([]string, len(s.Variants))
		for i, v := range s.Variants {
			ids[i] = v.ID
		}
		long = append(long, propField(cx, tr.PropVariants(), strings.Join(ids, ", "), true, "prop-variants"))
	}
	return propGroups(cx, propGrid(short), long)
}

// flowProperties renders the read-only Sketch-style properties of a selected flow root.
func flowProperties(cx *core.Scope, fl flowfile.Flow, tr locales.Messages) core.Node {
	var short []core.Node
	if fl.ID != "" {
		short = append(short, propField(cx, tr.PropID(), fl.ID, true, "prop-id"))
	}
	dir := tr.DirectionDown()
	if fl.Direction == flowfile.Right {
		dir = tr.LeftToRight()
	}
	short = append(short, propField(cx, tr.PropDirection(), dir, false, "prop-direction"))
	if fl.Name != "" {
		short = append(short, propField(cx, tr.PropName(), fl.Name, false, "prop-name"))
	}
	if fl.Key != "" {
		short = append(short, propField(cx, tr.PropKey(), fl.Key, true, "prop-key"))
	}
	return propGroups(cx, propGrid(short))
}

// nodeProperties renders the read-only Sketch-style properties of a selected flow node.
func nodeProperties(cx *core.Scope, n flowfile.Node, tr locales.Messages) core.Node {
	kind := n.Kind
	if kind == "" {
		kind = "task"
	}
	short := []core.Node{
		propField(cx, tr.PropID(), n.ID, true, "prop-id"),
		propField(cx, tr.PropKind(), kind, true, "prop-kind"),
	}
	if n.Status != "" {
		short = append(short, propField(cx, tr.PropStatus(), statusLabel(n.Status, tr), false, "prop-status"))
	}
	var long []core.Node
	if n.Label != "" {
		long = append(long, propField(cx, tr.PropLabel(), n.Label, false, "prop-label"))
	}
	if n.Note != "" {
		long = append(long, propField(cx, tr.Note(), n.Note, false, "prop-note"))
	}
	return propGroups(cx, propGrid(short), long)
}

// layerMarks says which indicators appear on the right of a layer row.
type layerMarks struct {
	note, tap bool
}

func marksOf(f flowfile.File, key string) layerMarks {
	if f.Kind == flowfile.Chart {
		if n, ok := nodeOf(f, key); ok {
			return layerMarks{note: n.Note != ""}
		}
		return layerMarks{}
	}
	el, ok := elementOf(f, key)
	if !ok {
		return layerMarks{}
	}
	_, hasTap := el.Tap()
	if !hasTap {
		for _, o := range el.Overrides() {
			if o.Attr == "tap" && o.Value != "" {
				hasTap = true
				break
			}
		}
	}
	return layerMarks{
		note: el.Attr("note") != "",
		tap:  hasTap,
	}
}

func layerBadges(cx *core.Scope, marks func() layerMarks) core.Node {
	colors := ui.ColorsOf(cx)
	badge := func(show func() bool, icon func() *core.SVG, color func() core.Color, testID string) core.Node {
		return core.Show{When: show, Then: func(*core.Scope) core.Node {
			return core.View{TestID: testID, Style: core.Style{FlexShrink: core.Shrink(0)}, Children: []core.Node{
				ui.Icon(icon, 12, color),
			}}
		}}
	}
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FlexShrink: core.Shrink(0)}, Children: []core.Node{
		badge(func() bool { return marks().tap }, lucide.MousePointerClick, colors.Muted, "layer-badge-tap"),
		badge(func() bool { return marks().note }, lucide.StickyNote, colors.Warn, "layer-badge-note"),
	}}
}

func statusLabel(status string, tr locales.Messages) string {
	switch status {
	case "todo":
		return tr.StatusTodo()
	case "doing":
		return tr.StatusDoing()
	case "done":
		return tr.StatusDone()
	case "blocked":
		return tr.StatusBlocked()
	case "skipped":
		return tr.StatusSkipped()
	}
	return status
}
