package scenraview

import (
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	sidebarWidth                = 240
	sidebarMinWidth core.Points = 180
	sidebarMaxWidth core.Points = 480
)

// deviceIcon is the icon of a design's device.
func deviceIcon(device string) func() *core.SVG {
	switch device {
	case "tablet":
		return lucide.Tablet
	case "desktop":
		return lucide.Monitor
	}
	return lucide.Smartphone
}

// SidebarEntry is a Scenra file listed in the active sidebar tab.
type SidebarEntry struct {
	Path   string
	Full   string
	Name   string
	Group  string
	Kind   flowfile.Kind
	Device string
	IsView bool
}

// SidebarGroup is a named group of files in the active sidebar tab, with Name
// "" for ungrouped files.
type SidebarGroup struct {
	Name  string
	Files []SidebarEntry
}

// SidebarGroups are the grouped, localized entries for the active sidebar tab.
func (e *Editor) SidebarGroups(cx *core.Scope) []SidebarGroup {
	folder := e.folder.Get()
	root := e.root.Get()
	t := e.treeFor(folder)
	gs := groupFiles(localized(tabFiles(e.tab.Get(), e.files.Get()), e.assets.Get(), i18n.Language(cx)))
	out := make([]SidebarGroup, 0, len(gs))
	for _, g := range gs {
		files := make([]SidebarEntry, 0, len(g.files))
		for _, en := range g.files {
			group, name := groupOf(en.title())
			full := en.path
			if folder != "" && root != "" {
				if r, ok := t.rel(folder, t.joinRel(root, en.path)); ok {
					full = r
				}
			}
			files = append(files, SidebarEntry{
				Path:   en.path,
				Full:   full,
				Name:   name,
				Group:  group,
				Kind:   en.kind,
				Device: en.screen().Device,
				IsView: isViewFile(en.path),
			})
		}
		out = append(out, SidebarGroup{Name: g.name, Files: files})
	}
	return out
}

// ShowsVariables reports whether the sidebar shows the variables row for the
// active tab: atop the components, or atop the folder's own files when it has
// no components tab.
func (e *Editor) ShowsVariables() bool {
	if e.folder.Get() == "" {
		return false
	}
	key := e.tab.Get()
	return key == tabComponents || tabProject(key) == "" && !slices.ContainsFunc(e.tabs.Get(), func(t sideTab) bool { return t.key == tabComponents })
}

// VariableCount is the number of variables in the open project's variables.yaml.
func (e *Editor) VariableCount() int {
	if v := e.assets.Get().variables(); v != nil {
		return len(v.Names)
	}
	return 0
}

// SelectedEntry is the path of the open file relative to the active project
// root with slashes, or "" when no file is open or a page such as Variables or
// Components covers it.
func (e *Editor) SelectedEntry() string {
	if e.page.Get() != "" {
		return ""
	}
	d := e.cur()
	if d == e.blank {
		return ""
	}
	return e.relTo(e.root.Get(), d.path)
}

// EntryPath is the full path of rel in the active project: an OS path on the
// local disk, or a slash-separated path in Options.Files.
func (e *Editor) EntryPath(rel string) string {
	root := e.root.GetUntracked()
	if root == "" {
		return ""
	}
	return e.tree().joinRel(root, rel)
}

// OpenEntry opens the file at rel relative to the active project root. If that
// file is already open while a page such as Variables or Components covers it,
// OpenEntry clears the page to return to the file.
func (e *Editor) OpenEntry(rel string) {
	if path := e.EntryPath(rel); path != "" {
		e.open(path)
	}
}

// entryIcon is the icon of a file of the tree: a view's, its design's
// device, a component's, a flow's, or one of a file that does not parse.
func entryIcon(en SidebarEntry) func() *core.SVG {
	switch en.Kind {
	case flowfile.Design:
		if en.IsView {
			return lucide.PanelsTopLeft
		}
		return deviceIcon(en.Device)
	case flowfile.Component:
		return lucide.Component
	case flowfile.Chart:
		return lucide.Workflow
	}
	return lucide.FileX
}

// variablesItem is the sidebar's ID of the row showing the variables,
// which no file's path can be.
const variablesItem = "\x00variables"

// sidebar is the tabs of the open folder's kinds of files over the files
// of the tab shown, in the groups their names give them, in which
// choosing a file shows it, with the lines Git says each changed; or,
// while no folder is open, a way to open one.
func sidebar(cx *core.Scope, e *Editor, floating bool) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	groups := core.NewMemoFunc(cx, func() []SidebarGroup {
		return e.SidebarGroups(cx)
	}, func(a, b []SidebarGroup) bool { return false })
	row := func(cx *core.Scope, en SidebarEntry) core.Node {
		return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
			Children: []core.Node{
				ui.IconOf(entryIcon(en), 14, colors.Muted),
				core.Text{Content: en.Name, MaxLines: 1,
					Style: ui.TypeBody.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}), StyleFunc: ui.Colored(colors.Text)},
				core.View{Style: core.Style{FlexGrow: 1}},
				changeCounts(cx, func() (change, bool) { c, ok := e.changes.Get()[en.Path]; return c, ok }),
			}}
	}
	variables := ui.SidebarItem{ID: variablesItem, Text: tr.Variables(), TestID: "sidebar-variables",
		Content: core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
			Children: []core.Node{
				ui.IconOf(lucide.Palette, 14, colors.Muted),
				core.Text{Content: tr.Variables(), MaxLines: 1, Style: ui.TypeBody.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}),
					StyleFunc: ui.Colored(colors.Text)},
				core.View{Style: core.Style{FlexGrow: 1}},
				core.Text{ContentFunc: func() string { return strconv.Itoa(e.VariableCount()) },
					Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
			}}}
	sections := func() []ui.SidebarSection {
		gs := groups.Get()
		out := []ui.SidebarSection{{TestID: "files-top"}}
		if e.ShowsVariables() {
			out[0].Items = append(out[0].Items, variables)
		}
		for _, g := range gs {
			var items []ui.SidebarItem
			for _, en := range g.Files {
				items = append(items, ui.SidebarItem{ID: en.Path, Text: en.Name, TestID: "file", Content: row(cx, en), Menu: fileMenu(cx, e, en.Path)})
			}
			if g.Name == "" {
				out[0].Items = append(out[0].Items, items...)
				continue
			}
			out = append(out, ui.SidebarSection{Title: g.Name, Items: items, Collapsible: true, TestID: "group-" + g.Name})
		}
		if len(out) == 1 && len(out[0].Items) == 0 {
			note := tr.FilesEmpty()
			switch e.tab.Get() {
			case tabFlows:
				note = tr.FlowsEmpty()
			case tabViews:
				note = tr.ViewsEmpty()
			case tabComponents:
				note = tr.ComponentsNone()
			}
			out[0].Note = core.Text{Content: note, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}
		}
		// An empty section would still take the gap between sections.
		if len(out[0].Items) == 0 && out[0].Note == nil {
			out = out[1:]
		}
		return out
	}
	// The list marks the file shown or the variables while they show, and
	// choosing a file shows it.
	selected := func() string {
		if e.page.Get() == pageVariables {
			return variablesItem
		}
		return e.SelectedEntry()
	}
	choose := func(id string) {
		if id == variablesItem {
			e.ShowVariables()
			return
		}
		e.OpenEntry(id)
	}
	toolBtn := func(icon func() *core.SVG, label, testID string, selected func() bool, onPress func()) core.Node {
		return base.Button{
			TestID:   testID,
			Label:    label,
			Selected: selected,
			OnPress:  func(core.PressEvent) { onPress() },
			Style: core.Style{
				FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0),
				Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Gap: 5, Height: core.Pt(26), Padding: core.Symmetric(0, 6),
				CornerRadius: ui.RadiusSmall,
			},
			StyleFunc: func() core.Style {
				if selected() {
					return core.Style{Background: ui.Alpha(colors.Accent(), 0.14), Color: colors.Accent()}
				}
				return core.Style{
					Color: colors.Muted(),
					Hover: &core.Style{Background: colors.Hover(), Color: colors.Text()},
				}
			},
			Children: []core.Node{
				ui.Icon(icon, 13, func() core.Color {
					if selected() {
						return colors.Accent()
					}
					return colors.Muted()
				}),
				core.Text{
					Content:  label,
					MaxLines: 1,
					Style:    ui.TypeCaption.Merge(core.Style{FontWeight: ui.Medium}),
					StyleFunc: func() core.Style {
						if selected() {
							return core.Style{Color: colors.Accent()}
						}
						return core.Style{Color: colors.Text()}
					},
				},
			},
		}
	}
	quickTools := core.View{
		TestID: "sidebar-tools",
		Style: core.Style{
			Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4,
			Padding: core.Symmetric(6, 10), FlexShrink: core.NoShrink,
			Borders: core.Edges{Top: 1},
		},
		StyleFunc: func() core.Style {
			return core.Style{BorderColors: core.EdgeColors{Top: colors.Line()}}
		},
		Children: []core.Node{
			toolBtn(lucide.LayoutGrid, tr.Board(), "sidebar-board", e.BoardShown, e.ShowBoard),
			toolBtn(lucide.Activity, tr.Motion(), "sidebar-motion", e.MotionLabShown, e.ShowMotionLab),
			toolBtn(lucide.ShieldCheck, tr.Audit(), "sidebar-audit", e.AuditShown, e.ShowAudit),
		},
	}
	files := core.View{Style: ui.FillRest, Children: []core.Node{
		sideTabs(cx, e),
		ui.Sidebar{TestID: "files", SectionsFunc: sections, Selected: selected, OnSelect: choose},
		quickTools,
	}}
	noFolder := core.View{Style: core.Style{Padding: core.Symmetric(8, 12), Gap: 10}, Children: []core.Node{
		core.Text{Content: tr.NoFolder(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		ui.Button{Text: tr.OpenFolder(), Icon: lucide.FolderOpen, Variant: ui.ButtonOutline, OnPress: e.OpenFolder, TestID: "sidebar-open-folder"},
	}}
	style := core.Style{FlexShrink: core.Shrink(0), Padding: core.Edges{Top: 8}}
	if floating {
		// A card stacks its content, which must fill the card's height,
		// not its own, for the files to scroll.
		style = ui.FillRest.Merge(core.Style{Padding: core.Edges{Top: 8}})
	}
	return core.View{TestID: "sidebar", Style: style,
		StyleFunc: func() core.Style {
			w := e.sidebarWidth.Get()
			s := core.Style{Width: core.Pt(w), MinWidth: core.Pt(w)}
			// A floating sidebar is a card's, which draws its edge.
			if floating {
				return s
			}
			return s.Merge(core.Style{Background: colors.Surface(), Borders: core.Edges{Right: 1}, BorderColors: core.EdgeColors{Right: colors.Line()}})
		},
		Children: []core.Node{
			core.Show{When: func() bool { return e.folder.Get() == "" },
				Then: func(*core.Scope) core.Node { return noFolder },
				Else: func(*core.Scope) core.Node { return files }},
			panelResizeHandle(cx, base.Horizontal, base.HandleTrailing, 1, tr.ResizeSidebar(), "sidebar-resize",
				e.sidebarWidth.GetUntracked, e.setSidebarWidth, sidebarWidth),
		}}
}

// fileMenu is the context menu of the file at rel, relative to the open project with slashes: showing it in the platform's file manager, and copying its path, relative to the folder open, as the assistant names it.
func fileMenu(cx *core.Scope, e *Editor, rel string) []core.Node {
	tr := locales.For(cx)
	path := func() string { return e.EntryPath(rel) }
	var items []core.Node
	if e.opts.Files == nil {
		reveal := tr.ShowInFileManager()
		switch cx.Env().OS() {
		case core.OSMacOS:
			reveal = tr.RevealInFinder()
		case core.OSWindows:
			reveal = tr.ShowInExplorer()
		}
		items = append(items, ui.MenuItem{Text: reveal, Icon: lucide.FolderOpen, TestID: "file-reveal", OnSelect: func() {
			desktop.RevealFile(cx, path(), func(err error) {
				if err != nil {
					e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: tr.RevealFailed(err.Error())})
				}
			})
		}})
	}
	items = append(items, ui.MenuItem{Text: tr.CopyPath(), Icon: lucide.Copy, TestID: "file-copy-path", OnSelect: func() {
		cx.SetClipboard(e.relTo(e.folder.GetUntracked(), path()))
	}})
	return items
}

// changeCounts are the lines a file added and removed since the last
// commit, as Git tells them, nothing while it tells none.
func changeCounts(cx *core.Scope, of func() (change, bool)) core.Node {
	colors := ui.ColorsOf(cx)
	count := func(sign string, n func(change) int, color func() core.Color, testID string) core.Node {
		return core.Show{When: func() bool { c, ok := of(); return ok && n(c) > 0 }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: func() string { c, _ := of(); return sign + strconv.Itoa(n(c)) }, TestID: testID,
				Style: ui.TypeCaption.Merge(core.Style{FlexShrink: core.Shrink(0), FontVariant: core.FontTabularNums}), StyleFunc: ui.Colored(color)}
		}}
	}
	return core.View{Style: core.Style{Direction: core.Row, Gap: 4, FlexShrink: core.Shrink(0)}, Children: []core.Node{
		count("+", func(c change) int { return c.added }, colors.Up, "change-added"),
		count("−", func(c change) int { return c.removed }, colors.Down, "change-removed"),
	}}
}

// workspacePane is the file shown: a design, or a flow chart; or a way to
// open a folder, or what to do in the one open; or the folder's
// components together, or its variables.
func workspacePane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	message := func(icon func() *core.SVG, text string, actions ...core.Node) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 12},
			Children: []core.Node{
				ui.Icon(icon, 32, colors.Muted),
				core.Text{Content: text, Style: core.Style{FontSize: 13, LineHeight: 19, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(360)},
					StyleFunc: ui.Colored(colors.Muted)},
				core.View{Style: core.Style{Direction: core.Row, Gap: 8, Margin: core.Edges{Top: 4}}, Children: actions},
			}}
	}
	// The flow pane stays while documents change, as remounting a chart
	// trips NSGo; the design covers it while one shows.
	body := core.View{Style: ui.FillRest, Children: []core.Node{
		flowPane(cx, e),
		core.Show{When: func() bool { k := e.cur().doc.Get().Kind; return k == flowfile.Design || k == flowfile.Component }, Then: func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				Children: []core.Node{designPane(cx, e)}}
		}},
		core.Show{When: func() bool { return e.cur().unread() }, Then: func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				Children: []core.Node{backdrop(e, colors.Background), brokenPane(cx, e, e.a.ask())}}
		}},
	}}
	// The components and the variables cover the document while they show, which stays, as
	// its flow pane must.
	// What floats over the workspace covers its backdrop, which the
	// canvases draw on beyond their frames, laid out clear of it.
	return core.View{Style: ui.FillRest.Merge(core.Style{Overflow: core.Hidden}), StyleFunc: ui.Filled(colors.Inset), Children: []core.Node{core.View{
		StyleFunc: func() core.Style { return ui.FillRest.Merge(core.Style{Margin: e.insets.Get()}) }, Children: []core.Node{
			probeLayer(cx, e),
			core.Show{When: e.empty,
				Then: func(*core.Scope) core.Node {
					return core.Show{When: func() bool { return e.folder.Get() == "" },
						Then: func(*core.Scope) core.Node {
							return message(lucide.FolderOpen, tr.NoFolder(),
								ui.Button{Text: tr.OpenFolder(), Icon: lucide.FolderOpen, Variant: ui.ButtonPrimary, OnPress: e.OpenFolder, TestID: "open-folder-start"})
						},
						Else: func(*core.Scope) core.Node {
							// A folder with no files yet starts with the assistant, which makes them.
							return core.Show{When: func() bool { return len(e.files.Get()) == 0 && e.a.m != nil },
								Then: func(*core.Scope) core.Node {
									return message(lucide.FileStack, tr.NoFileOpen(),
										ui.Button{Text: tr.AskAssistant(), Icon: lucide.Sparkles, Variant: ui.ButtonPrimary, OnPress: e.a.focus, TestID: "ask-assistant-start"})
								},
								Else: func(*core.Scope) core.Node { return message(lucide.FileStack, tr.NoFileOpen()) }}
						}}
				},
				Else: func(*core.Scope) core.Node { return body }},
			core.Show{When: func() bool { return e.page.Get() == pageComponents && e.folder.Get() != "" }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
					Children: []core.Node{showcasePane(cx, e)}}
			}},
			core.Show{When: func() bool { return e.page.Get() == pageVariables && e.folder.Get() != "" }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
					Children: []core.Node{variablesPane(cx, e)}}
			}},
			core.Show{When: func() bool { return e.MotionLabShown() && e.folder.Get() != "" }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
					Children: []core.Node{motionLabPane(cx, e)}}
			}},
			core.Show{When: func() bool { return e.BoardShown() && e.folder.Get() != "" }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
					Children: []core.Node{boardPane(cx, e)}}
			}},
			core.Show{When: func() bool { return e.AuditShown() && e.folder.Get() != "" }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
					Children: []core.Node{auditPane(cx, e)}}
			}},
		}}}}
}

// backdrop fills the pane it is first in with color, out under what
// floats over the workspace.
func backdrop(e *Editor, color func() core.Color) core.Node {
	return core.View{NoFocus: true, PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
		in := e.insets.Get()
		return core.Style{Position: core.Absolute, Left: core.Pt(-in.Left), Top: core.Pt(-in.Top), Right: core.Pt(-in.Right), Bottom: core.Pt(-in.Bottom),
			Background: color()}
	}}
}

// overflowing lets a canvas draw beyond its frame, under what floats over
// the workspace, which clips it.
var overflowing = core.Style{Overflow: core.Visible}

// brokenPane tells why the file shown does not parse, as it never has,
// and with ask asks the assistant to fix it; the file shows once it
// parses.
func brokenPane(cx *core.Scope, e *Editor, ask func(prompt string)) core.Node {
	problem := func() string { return e.cur().broken.Get() }
	return problemPane(cx, e, problem, ask, func() string {
		d := e.shown()
		return locales.For(cx).FixFilePrompt(e.rel(d.path), d.broken.GetUntracked())
	}, "file-broken")
}

// problemPane tells problem, why a file of the folder does not read, and with ask asks the assistant to fix it with the prompt fix gives.
func problemPane(cx *core.Scope, e *Editor, problem func() string, ask func(prompt string), fix func() string, testID string) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: testID, Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 12},
		Children: []core.Node{
			ui.Icon(lucide.FileExclamationPoint, 32, colors.Danger),
			ui.Text(tr.FileBroken(), 15, ui.Semibold, colors.Text),
			core.Text{ContentFunc: problem, TestID: "file-problem", Style: ui.TypeCode.Merge(core.Style{TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(480)}),
				StyleFunc: ui.Colored(colors.Muted)},
			core.Show{When: func() bool { return ask != nil }, Then: func(*core.Scope) core.Node {
				return ui.Button{Text: tr.FixFile(), Icon: lucide.Sparkles, Variant: ui.ButtonPrimary, TestID: "fix-file",
					Disabled: e.Working,
					OnPress:  func() { ask(fix()) }}
			}},
		}}
}
