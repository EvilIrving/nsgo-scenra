// Package scenraview gives NSGo apps support for Scenra files: an Editor
// of a folder of them that opens, edits, saves and undoes them, with an
// assistant that draws in the folder, and views of it that an app shows
// as Scenra's Window or lays out itself. The app supplies the agents and
// keeps its own menus, settings and window.
package scenraview

import (
	"math"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// The views show an Editor. An app composes them, or shows its Window;
// each follows the document the editor shows.

// Header names the document shown and switches between a design and its
// flow. As the window's TitleBar, it drags the window and keeps clear of
// the window controls.
type Header struct {
	Editor   *Editor
	TitleBar bool
}

// Render implements core.Node.
func (h Header) Render(cx *core.Scope) core.Node { return header(cx, h.Editor, h.TitleBar) }

// Sidebar is the open folder's Scenra files as a tree, which shows the
// one chosen and makes new ones.
type Sidebar struct{ Editor *Editor }

// Render implements core.Node.
func (s Sidebar) Render(cx *core.Scope) core.Node { return sidebar(cx, s.Editor, false) }

// Inspector is the layers of the open file over the properties of what
// is selected in it.
type Inspector struct{ Editor *Editor }

// Render implements core.Node.
func (i Inspector) Render(cx *core.Scope) core.Node { return inspector(cx, i.Editor, false) }

// Workspace is the file the Sidebar opened: a design or a flow chart;
// or, while none is, a way to open a folder or make a file.
type Workspace struct{ Editor *Editor }

// Render implements core.Node.
func (w Workspace) Render(cx *core.Scope) core.Node { return workspacePane(cx, w.Editor) }

// Assistant is the conversation about the open folder, which draws in
// it, over its composer. As the window's TitleBar, its header drags the
// window and keeps clear of the window controls.
type Assistant struct {
	Editor   *Editor
	TitleBar bool
}

// Render implements core.Node.
func (a Assistant) Render(cx *core.Scope) core.Node {
	return assistantPane(cx, a.Editor.a, a.TitleBar, false)
}

// Window is Scenra's layout: the Workspace filling it, under the Header
// over the Sidebar, which floats over the Workspace as a card, and the
// assistant's composer floating at the window's bottom center, which
// grows into one card with the conversation while the assistant has the
// focus. The canvases
// draw under them but center clear of them. With TitleBar, its top is
// the window's title bar. NoHeader leaves the Header out, for an app
// naming the document elsewhere, such as in its tabs. While the editor's
// PanelsHidden, the Header and Workspace fill it; the panels stay
// mounted, keeping the tree's and the conversation's state.
type Window struct {
	Editor   *Editor
	TitleBar bool
	NoHeader bool
}

// floatGap is how far a floating panel keeps from the window's edges and
// the workspace; composerBottom keeps the floating composer clear of the
// bottom edge.
const (
	floatGap       core.Points = 8
	composerBottom core.Points = 24
)

// The bounds of the canvases' zoom, which their tools stop at; camera.State does not expose its own (https://github.com/nsgo-dev/nsgo/issues/3595).
const (
	minZoom = .1
	maxZoom = 4
)

// canvasToolbar centers a floating strip of tools at the top of a canvas
// without taking pointer events beside it; room, when set, hears how far
// it reaches into the canvas from its top.
func canvasToolbar(cx *core.Scope, room *core.Signal[core.Points], tools ...core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	fin := ui.FinOf(cx)
	var measured func(core.Bounds)
	if room != nil {
		measured = func(b core.Bounds) { room.Set(floatGap + b.Size.Height) }
	}
	return core.View{
		OnLayout: measured,
		Style: core.Style{
			Position: core.Absolute, Top: core.Pt(floatGap), Left: core.Pt(0), Right: core.Pt(0),
			AlignItems: core.AlignCenter, PointerEvents: core.PointerEventsBoxNone,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{
					Direction: core.Row, Gap: 2, Padding: core.All(4),
					CornerRadius: ui.RadiusControl + 4, BorderWidth: 1,
				},
				StyleFunc: func() core.Style {
					return fin.Raised().Over(core.Style{Background: colors.Surface(), BorderColor: colors.Border()})
				},
				Children: tools,
			},
		},
	}
}

// keyed is a tool's tooltip: its label and the key the host binds to it, as the platform writes it, since ui.IconButton has no Shortcut (https://github.com/nsgo-dev/nsgo/issues/3597).
func keyed(cx *core.Scope, label, key string) func() string {
	return func() string {
		if key == "" {
			return label
		}
		return label + "  " + cx.KeyLabel(key)
	}
}

// zoomTools are a canvas's zoom tools: zooming out, the zoom shown, which shows the content at its size, zooming in, which stop at the zoom's bounds, and fitting; while enabled says no, when set, they are off. Their test IDs start with prefix.
func zoomTools(cx *core.Scope, e *Editor, c *paneCamera, prefix string, enabled func() bool) []core.Node {
	tr := locales.For(cx)
	keys := e.opts.Keys
	off := func(at func() bool) func() bool {
		return func() bool { return enabled != nil && !enabled() || at != nil && at() }
	}
	percent := func() string { return tr.ZoomPercent(strconv.Itoa(int(math.Round(c.state.Zoom() * 100)))) }
	return []core.Node{
		ui.IconButton{Icon: lucide.ZoomOut, Label: tr.ZoomOut(), Tooltip: keyed(cx, tr.ZoomOut(), keys.ZoomOut), OnPress: c.state.ZoomOut,
			Disabled: off(func() bool { return c.state.Zoom() <= minZoom }), TestID: prefix + "zoom-out"},
		ui.Tooltip{TextFunc: keyed(cx, tr.ActualSize(), keys.ActualSize), Placement: core.PlaceBottom, Trigger: ui.Button{
			TextFunc: percent, Label: tr.ActualSize(), Variant: ui.ButtonGhost, OnPress: c.actualSize, Disabled: off(nil), TestID: prefix + "zoom-level",
			TextStyle: core.Style{FontVariant: core.FontTabularNums}, Style: core.Style{MinWidth: core.Pt(52)}}},
		ui.IconButton{Icon: lucide.ZoomIn, Label: tr.ZoomIn(), Tooltip: keyed(cx, tr.ZoomIn(), keys.ZoomIn), OnPress: c.state.ZoomIn,
			Disabled: off(func() bool { return c.state.Zoom() >= maxZoom }), TestID: prefix + "zoom-in"},
		ui.IconButton{Icon: lucide.Scan, Label: tr.Fit(), Tooltip: keyed(cx, tr.Fit(), keys.Fit), OnPress: c.fit, Disabled: off(nil), TestID: prefix + "fit"},
	}
}

// toolbarMenuFace draws a toolbar menu trigger with the same size and hover/selected
// states as a ghost ui.IconButton.
func toolbarMenuFace(cx *core.Scope, icon func() *core.SVG, label string, selected func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	face := core.View{
		Style: core.Style{
			Width: core.Pt(28), Height: core.Pt(28),
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			CornerRadius: 8,
		},
		StyleFunc: func() core.Style {
			var bg core.Color
			var hover, press float32 = 0.08, 0.14
			if selected != nil && selected() {
				bg = ui.Alpha(colors.Text(), 0.1)
				hover, press = 0.14, 0.18
			}
			return core.Style{
				Background: bg,
				Hover:      &core.Style{Background: ui.Alpha(colors.Text(), hover)},
				Active:     &core.Style{Background: ui.Alpha(colors.Text(), press)},
			}
		},
		Children: []core.Node{ui.IconOf(icon, 16.8, colors.Text)},
	}
	return ui.Tooltip{Text: label, Placement: core.PlaceBottom, Trigger: face}
}

// designLocaleTool is a toolbar menu button for quickly switching the language
// designs render in (defaulting to following the app). It hides when the open
// project has no locale catalogs.
func designLocaleTool(cx *core.Scope, e *Editor, prefix string) core.Node {
	tr := locales.For(cx)
	langs := core.NewMemoFunc(cx, func() []string { return e.assets.Get().languages() }, slices.Equal[[]string])
	return core.Dynamic(func(cx *core.Scope) core.Node {
		list := langs.Get()
		if len(list) == 0 {
			return core.Group{}
		}
		open := core.NewSignal(cx, false)
		active := func() bool {
			lang := e.DesignLocale()
			return lang != "" && slices.Contains(list, lang)
		}
		items := make([]core.Node, 0, len(list)+2)
		items = append(items,
			ui.MenuItem{
				Text:     tr.FollowApp(),
				Checked:  func() bool { return !active() },
				OnSelect: func() { e.SetDesignLocale("") },
				TestID:   prefix + "-locale-app",
			},
			ui.MenuSeparator{},
		)
		for _, lang := range list {
			lang := lang
			items = append(items, ui.MenuItem{
				Text:     languageDisplayName(lang),
				Checked:  func() bool { return e.DesignLocale() == lang },
				OnSelect: func() { e.SetDesignLocale(lang) },
				TestID:   prefix + "-locale-" + lang,
			})
		}
		return ui.Menu{
			Open:         open.Get,
			OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			Face:         toolbarMenuFace(cx, lucide.Languages, tr.DesignLanguage(), active),
			Label:        tr.DesignLanguage(),
			Placement:    core.PlaceBottom,
			Align:        core.AlignCenter,
			MaxHeight:    320,
			Children:     items,
			TestID:       prefix + "-locale",
		}
	})
}

// designThemeTool is a toolbar menu button for quickly switching the light/dark
// appearance designs render in (defaulting to following the app).
func designThemeTool(cx *core.Scope, e *Editor, prefix string) core.Node {
	tr := locales.For(cx)
	open := core.NewSignal(cx, false)
	icon := func() *core.SVG {
		switch e.DesignTheme() {
		case core.AppearanceLight:
			return lucide.Sun()
		case core.AppearanceDark:
			return lucide.Moon()
		default:
			return lucide.SunMoon()
		}
	}
	active := func() bool { return e.DesignTheme() != core.AppearanceSystem }
	return ui.Menu{
		Open:         open.Get,
		OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
		Face:         toolbarMenuFace(cx, icon, tr.DesignTheme(), active),
		Label:        tr.DesignTheme(),
		Placement:    core.PlaceBottom,
		Align:        core.AlignCenter,
		Children: []core.Node{
			ui.MenuItem{
				Text:     tr.FollowApp(),
				Icon:     lucide.SunMoon,
				Checked:  func() bool { return e.DesignTheme() == core.AppearanceSystem },
				OnSelect: func() { e.SetDesignTheme(core.AppearanceSystem) },
				TestID:   prefix + "-theme-app",
			},
			ui.MenuSeparator{},
			ui.MenuItem{
				Text:     tr.ThemeLight(),
				Icon:     lucide.Sun,
				Checked:  func() bool { return e.DesignTheme() == core.AppearanceLight },
				OnSelect: func() { e.SetDesignTheme(core.AppearanceLight) },
				TestID:   prefix + "-theme-light",
			},
			ui.MenuItem{
				Text:     tr.ThemeDark(),
				Icon:     lucide.Moon,
				Checked:  func() bool { return e.DesignTheme() == core.AppearanceDark },
				OnSelect: func() { e.SetDesignTheme(core.AppearanceDark) },
				TestID:   prefix + "-theme-dark",
			},
		},
		TestID: prefix + "-theme",
	}
}

// designExportTool is a toolbar button for exporting the open design or its
// selected layer as a PNG image.
func designExportTool(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	return core.Dynamic(func(cx *core.Scope) core.Node {
		canExport := e.CanExportPNG()
		if !canExport {
			return ui.IconButton{
				Icon:     lucide.ImageDown,
				Label:    tr.ExportPNG(),
				Disabled: func() bool { return true },
				TestID:   "design-export-png",
			}
		}
		hasSel := !e.empty() && e.cur().element.Get() != ""
		if !hasSel {
			return core.View{
				Style: core.Style{Direction: core.Row, Gap: 2},
				Children: []core.Node{
					ui.IconButton{
						Icon:    lucide.ImageDown,
						Label:   tr.ExportPNG(),
						OnPress: e.ExportPNG,
						TestID:  "design-export-png",
					},
					ui.IconButton{
						Icon:    lucide.SlidersHorizontal,
						Label:   tr.ExportWithOptions(),
						OnPress: e.ShowExportDialog,
						TestID:  "design-export-options",
					},
				},
			}
		}
		open := core.NewSignal(cx, false)
		return ui.Menu{
			Open:         open.Get,
			OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			Face:         toolbarMenuFace(cx, lucide.ImageDown, tr.ExportPNG(), nil),
			Label:        tr.ExportPNG(),
			Placement:    core.PlaceBottom,
			Align:        core.AlignCenter,
			Children: []core.Node{
				ui.MenuItem{
					Text:     tr.ExportSelectionPNG(),
					Icon:     lucide.ImageDown,
					OnSelect: e.ExportSelectedPNG,
					TestID:   "design-export-selection",
				},
				ui.MenuItem{
					Text:     tr.ExportDesignPNG(),
					Icon:     lucide.ImageDown,
					OnSelect: e.ExportPNG,
					TestID:   "design-export-design",
				},
				ui.MenuSeparator{},
				ui.MenuItem{
					Text:     tr.ExportWithOptions(),
					Icon:     lucide.SlidersHorizontal,
					OnSelect: e.ShowExportDialog,
					TestID:   "design-export-options",
				},
			},
			TestID: "design-export-png",
		}
	})
}

// Render implements core.Node.
func (w Window) Render(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	e := w.Editor
	shown := func() bool { return !e.PanelsHidden() }
	// The inspector shows only with a file to inspect.
	inspected := func() bool { return shown() && !e.empty() }
	docked := func() bool { return shown() && e.a.m != nil && e.folder.Get() != "" }
	// What the panels and the Header cover of the Workspace, which its
	// canvases lay out clear of.
	header := core.NewSignal(cx, core.Points(0))
	cx.Effect(func() {
		in := core.Edges{Top: header.Get()}
		if shown() {
			in.Left = floatGap + e.sidebarWidth.Get()
		}
		if inspected() {
			in.Right = floatGap + e.inspectorWidth.Get()
		}
		core.Untracked(cx, func() bool { e.insets.Set(in); return true })
	})
	// The composer's height at rest, which the canvases fit clear of, as the conversation opens only while the assistant has the focus.
	composer := core.NewSignal(cx, core.Points(0))
	cx.Effect(func() {
		var covered core.Points
		if docked() && composer.Get() > 0 {
			covered = composerBottom + composer.Get()
		}
		core.Untracked(cx, func() bool { e.covered.Set(covered); return true })
	})
	cx.Cleanup(func() {
		e.insets.Set(core.Edges{})
		e.covered.Set(0)
	})
	fill := core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)}
	// The panels' layer lets the pointer through to the Workspace but
	// where a panel is.
	through := core.Style{PointerEvents: core.PointerEventsBoxNone}
	// A press or focus elsewhere leaves the assistant, as the platform keeps
	// the focus in its composer on a press away.
	leave := func(core.MouseButtonEvent) { e.a.collapse() }
	leaveFocus := func() { e.a.collapse() }
	return core.View{Style: ui.FillRest, StyleFunc: ui.Filled(colors.Inset), Children: []core.Node{
		core.View{TestID: "workspace", Style: fill, OnMouseDown: leave, OnFocusIn: leaveFocus, Children: []core.Node{Workspace{e}}},
		core.View{Style: fill.Merge(through), Children: []core.Node{
			core.Show{When: func() bool { return !w.NoHeader }, Then: func(*core.Scope) core.Node {
				return core.View{OnLayout: func(b core.Bounds) { header.Set(b.Size.Height) }, OnMouseDown: leave, OnFocusIn: leaveFocus,
					Children: []core.Node{Header{Editor: e, TitleBar: w.TitleBar}}}
			}},
			core.View{Style: ui.FillRest.Merge(through).Merge(core.Style{Direction: core.Row}), Children: []core.Node{
				core.View{OnMouseDown: leave, OnFocusIn: leaveFocus, StyleFunc: func() core.Style {
					if shown() {
						return core.Style{Direction: core.Row, FlexShrink: core.Shrink(0), Padding: core.Edges{Left: floatGap, Top: floatGap, Bottom: floatGap}}
					}
					return core.Style{Display: core.DisplayNone}
				}, Children: []core.Node{floatingCard(cx, colors.Surface, sidebar(cx, e, true))}},
				core.View{Style: ui.FillRest.Merge(through)},
				core.View{OnMouseDown: leave, OnFocusIn: leaveFocus, StyleFunc: func() core.Style {
					if inspected() {
						return core.Style{Direction: core.Row, FlexShrink: core.Shrink(0), Padding: core.Edges{Right: floatGap, Top: floatGap, Bottom: floatGap}}
					}
					return core.Style{Display: core.DisplayNone}
				}, Children: []core.Node{floatingCard(cx, colors.Surface, inspector(cx, e, true))}},
			}},
		}},
		// The assistant centers in the window, as far from its sides as
		// the sidebar keeps from the left.
		core.View{Style: through, StyleFunc: func() core.Style {
			if !docked() {
				return core.Style{Display: core.DisplayNone}
			}
			right := floatGap
			if inspected() {
				right += floatGap + e.inspectorWidth.Get()
			}
			return core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(header.Get()), Right: core.Pt(0), Bottom: core.Pt(0),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, Padding: core.Edges{Top: floatGap, Right: right, Bottom: composerBottom, Left: 2*floatGap + e.sidebarWidth.Get()}}
		}, Children: []core.Node{core.View{Style: through.Merge(core.Style{Width: core.Pct(100), MaxHeight: core.Pct(100), MinHeight: core.Pt(0), AlignItems: core.AlignCenter}), OnLayout: func(b core.Bounds) {
			if !core.Untracked(cx, e.a.expanded) {
				composer.Set(b.Size.Height)
			}
		}, Children: []core.Node{assistantPane(cx, e.a, false, true)}}}},
		exportDialog(cx, e, e.exportOpen),
	}}
}

// panelResizeHandle sits along a panel's edge to drag-resize its dimension and
// double-click to restore the default size.
func panelResizeHandle(cx *core.Scope, axis base.Axis, edge base.HandleEdge, delta core.Points, label, testID string, size func() core.Points, set func(core.Points, bool), resetSize core.Points) core.Node {
	colors := ui.ColorsOf(cx)
	state := core.NewSignal(cx, base.HandleIdle)
	var start core.Points
	lineStyle := core.Style{Width: core.Pt(2)}
	if axis == base.Vertical {
		lineStyle = core.Style{Height: core.Pt(2)}
	}
	return base.ResizeHandle{
		Axis:          axis,
		Edge:          edge,
		Thickness:     6,
		Label:         label,
		TestID:        testID,
		OnStateChange: state.Set,
		OnDragStart:   func() { start = size() },
		OnDragMove:    func(offset core.Points) { set(start+delta*offset, false) },
		OnDragEnd:     func(offset core.Points) { set(start+delta*offset, true) },
		OnDoublePress: func() { set(resetSize, true) },
		Style:         lineStyle,
		StyleFunc: func() core.Style {
			switch state.Get() {
			case base.HandleHovered, base.HandlePressed:
				return core.Style{Background: ui.Alpha(colors.Accent(), 0.45)}
			case base.HandleDragging:
				return core.Style{Background: colors.Accent()}
			default:
				return core.Style{Background: core.Transparent}
			}
		},
	}
}

// floatingCard is a panel floating over the workspace: rounded, edged and
// shadowed, on fill. The shadow is the card's and the clip its content's,
// so the shadow falls outside.
func floatingCard(cx *core.Scope, fill func() core.Color, panel core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Style: ui.FillRest.Merge(core.Style{CornerRadius: ui.RadiusCard, OutlineWidth: 1}),
		StyleFunc: func() core.Style {
			return core.Style{Background: fill(), OutlineColor: colors.Line(), Shadows: []core.BoxShadow{
				ui.Shadow(0, 1, 2, 0, ui.Black(0.05)),
				ui.Shadow(0, 4, 16, 0, ui.Black(0.08)),
			}}
		},
		Children: []core.Node{core.View{Style: ui.FillRest.Merge(core.Style{CornerRadius: ui.RadiusCard, Overflow: core.Hidden}), Children: []core.Node{panel}}},
	}
}
