// Command scenra is a desktop app designer with an AI assistant: a folder
// of Scenra files, each a design or a flow chart, as a tree on the left,
// the file chosen beside it, and on the right a conversation with a coding
// agent, such as Claude Code or Codex, run through Agio, which edits the
// folder's files as the scenra skill among the app's resources teaches.
// Each folder opens in a tab of its own, scenraview's Window, beside a
// home page of the folders opened lately, with the app's menu, its
// settings in a dialog and usage statistics.
package main

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kilncli"
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	chatlocales "github.com/nsgo-dev/nsgo-agio/chatview/locales"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo-agio/quota"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/cli"
	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/models"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
	words "github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

func main() {
	// Started through the kiln link agents run, the app is the kiln command line, before anything of the app starts.
	kilncli.Dispatch()
	// A command acts on the running app, or checks files, instead of starting it.
	if code, ok := cli.Main(os.Args[1:]); ok {
		os.Exit(code)
	}
	if cli.HandOff(os.Args[1:]) {
		return
	}
	agent.Client = agent.ClientInfo{Name: "scenra", Title: "Scenra", Version: "1"}
	// Folders named on the command line open too, and a command's arguments never do.
	nsgo.Run(App, append([]nsgo.Option{nsgo.WindowSize(1440, 900), nsgo.WindowConstraints(core.WindowConstraints{MinWidth: 1000, MinHeight: 480}),
		nsgo.WindowTitleBar(core.TitleBarHidden, scenraview.HeaderHeight), nsgo.LaunchFiles(cli.LaunchFiles)},
		demoOptions()...)...)
}

// keyFrame is the storage key of the window's frame, where it opens again.
const keyFrame = "window.frame"

// App opens the window showing Root where it was last, as only the app's function can before the window shows.
func App(app *core.Scope) {
	frame := core.NewPersisted(app, keyFrame, core.WindowFrame{}, core.PersistOptions{})
	desktop.SetMainWindowFrame(app, core.Untracked(app, frame.Get))
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			if f := desktop.Frame(cx); f.Width > 0 {
				_ = frame.Set(f)
			}
		})
		return Root(cx)
	})
}

// shown are the tabs of the window shown last, which tests reach.
var shown *tabs

// noAgentMode reports whether Scenra starts without the built-in coding agents,
// keeping the canvas, 3D preview and loopback control server running.
func noAgentMode() bool {
	return os.Getenv("SCENRA_NO_AGENT") == "1" || slices.Contains(os.Args[1:], "--no-agent")
}

// Root is the app's window: its tabs in its title bar, the home page
// first, over the one shown, and the name of its file in the title. The
// agents' accounts' limits are read with their own credentials unless
// no-agent mode disables the built-in assistant.
func Root(cx *core.Scope) core.Node {
	if noAgentMode() {
		return rootWithOptions(cx, host.Options{}, true)
	}
	home, _ := os.UserHomeDir()
	return rootWithOptions(cx, host.Options{Dir: home, ReadQuota: quota.Reader(home)}, false)
}

// root is Root with the agents agents runs.
func root(cx *core.Scope, agents host.Options) core.Node {
	return rootWithOptions(cx, agents, false)
}

// rootWithOptions is root, skipping the built-in agents when noAgent is true.
func rootWithOptions(cx *core.Scope, agents host.Options, noAgent bool) core.Node {
	rememberLanguage(cx)
	rememberAppearance(cx)
	toasts := ui.NewToaster(cx)
	settingsOpen, settingsPage := core.NewSignal(cx, false), core.NewSignal(cx, "")
	prefs := newPrefsStore(cx, settingsPage)
	stats := newUsage(cx)
	var m *chatview.Model
	var srv *scenraview.Server
	if demoBuild {
		m = demoAgents(cx)
		prefs.model = m
	} else {
		var err error
		if srv, err = scenraview.Listen(); err == nil {
			// Register srv cleanup before startAgents so LIFO disposal closes host h first.
			cx.Cleanup(func() { srv.Close() })
		}
		if !noAgent {
			m = startAgents(cx, agents, prefs, srv)
		}
	}
	var namer *namer
	if m != nil {
		namer = newNamer(cx, m, prefs)
	}
	var t *tabs
	settings := func() { settingsOpen.Set(true) }
	agentSettings := func() {
		if list := prefs.get().agents(); m != nil && len(list) > 0 {
			settingsPage.Set(providerCategory(list[0].ID))
		} else {
			settingsPage.Set("general")
		}
		settingsOpen.Set(true)
	}
	kilnModels := models.New(cx.CacheDir())
	// Each tab's editor works in its own folder, which its conversations
	// name to the server.
	t = newTabs(cx, toasts, newRecents(cx), kilnModels, func(cx *core.Scope, dir string) *scenraview.Editor {
		e := scenraview.New(cx, scenraview.Options{
			Agents:     m,
			Server:     srv,
			OpenAgents: agentSettings,
			Toaster:    toasts,
			Models:     kilnModels,
			Remember:   "editor",
			OnSend:     stats.sent,
			Folder:     dir,
			// The keys the menu and the bindings below give the canvas's tools.
			Keys: scenraview.Keys{ZoomIn: "mod+=", ZoomOut: "mod+-", Fit: "mod+2", ActualSize: "mod+1", Wireframe: "mod+y"},
		})
		stats.watch(cx, e)
		return e
	})
	shown = t
	if srv != nil {
		startControl(cx, srv, t)
	}
	stats.start()
	demoOpen(t)
	// Scenra files or folders opened from the Finder, or named on the
	// command line.
	desktop.OnOpenFiles(cx, func(paths []string) {
		for _, path := range paths {
			if err := t.openPath(path); err != nil {
				t.failed(path, err)
			}
		}
	})
	// Closing the window asks before stopping agents at work, saves every tab's changes, and stays open when saving fails.
	if w := desktop.CurrentWindow(cx); w != nil {
		w.OnClosing(cx, func(c *desktop.WindowClosing) {
			if !t.stopping && core.Untracked(cx, t.working) {
				c.Cancel()
				tr := locales.For(cx)
				t.confirmStop(tr.StopWindowTitle(), tr.StopAndClose(), func(stop bool) {
					if stop {
						t.stopping = true
						cx.CloseWindow()
					}
				})
				return
			}
			if !t.saveAll() {
				t.stopping = false
				c.Cancel()
			}
		})
	}
	// Quitting asks the same, unless the system ends the session, and saves every tab's changes itself, as macOS quits without closing the window; it keeps running when saving fails.
	desktop.OnQuitRequest(cx, func(q *desktop.QuitRequest) {
		switch {
		case q.Forced():
			t.saveAll()
		case t.stopping || !core.Untracked(cx, t.working):
			if !t.saveAll() {
				q.Cancel()
			}
		default:
			done := q.Defer()
			tr := locales.For(cx)
			t.confirmStop(tr.StopWindowTitle(), tr.StopAndQuit(), func(stop bool) {
				t.stopping = stop && t.saveAll()
				done(t.stopping)
			})
		}
	})

	titleBar := desktop.IsAvailable(cx)
	if titleBar {
		desktop.SetTitleBar(cx, desktop.TitleBarHidden, scenraview.HeaderHeight)
		cx.Effect(func() {
			e := t.editorShown()
			title := locales.For(cx).AppName()
			if e != nil {
				title = e.Title()
			}
			switch {
			case e == nil, e.Showcase(), e.VariablesShown(), e.MotionLabShown(), e.AuditShown():
			case e.Empty():
				title = filepath.Base(e.Folder())
			case e.Edited():
				title += " — " + words.For(cx).Edited()
			}
			desktop.SetTitle(cx, title)
		})
		install := commandInstaller(cx, toasts, agents)
		cx.Effect(func() { desktop.SetApplicationMenu(cx, menu(cx, t, settings, install, m != nil)) })
		cx.Effect(func() { desktop.SetDockMenu(cx, dockMenu(cx, t)) })
		// Windows and Linux leave an editing role's keys to the focused field alone, so Undo and Redo reach the document by keys of their own (https://github.com/nsgo-dev/nsgo/issues/3599).
		if cx.Env().OS() != core.OSMacOS {
			bindMenuKeys(cx, func() []desktop.MenuItem {
				var history []desktop.MenuItem
				for _, it := range menu(cx, t, settings, nil, m != nil) {
					for _, sub := range it.Items {
						if sub.Role == desktop.MenuUndo || sub.Role == desktop.MenuRedo {
							history = append(history, sub)
						}
					}
				}
				return history
			})
		}
	} else {
		bindMenuKeys(cx, func() []desktop.MenuItem { return menu(cx, t, settings, nil, m != nil) })
	}

	// A new language builds the window's views again in it; the tabs'
	// editors, made in scopes of their own, keep their documents and
	// conversations.
	return core.Dynamic(func(cx *core.Scope) core.Node {
		i18n.Language(cx)
		// What it builds mounts untracked, outside this function.
		return core.Func(func(cx *core.Scope) core.Node {
			colors := ui.ColorsOf(cx)
			var settingsView core.Node
			if m != nil {
				settingsView = settingsDialog(cx, m, prefs, namer, settingsOpen)
			} else {
				settingsView = pureSettingsDialog(cx, settingsPage, settingsOpen)
			}
			return core.View{Style: ui.FillRest, StyleFunc: ui.Filled(colors.Background), Children: []core.Node{
				tabBar(cx, t, titleBar, settings),
				core.View{Style: ui.FillRest, Children: []core.Node{
					layer(func() bool { return t.shown.Get() == nil }, homePage(cx, t)),
					core.Each(t.open.Get, func(tb *tab) *tab { return tb }, func(cx *core.Scope, item func() *tab, _ func() int) core.Node {
						tb := item()
						return layer(func() bool { return t.shown.Get() == tb }, scenraview.Window{Editor: tb.e, NoHeader: true})
					}),
				}},
				settingsView,
				ui.Toasts{Toaster: toasts, Placement: ui.ToastBottomStart},
			}}
		})
	})
}

// pureSettingsDialog shows the non-agent settings when Scenra runs without
// the built-in assistant, avoiding chatview.SettingsDialog's non-nil Model requirement.
func pureSettingsDialog(cx *core.Scope, category *core.Signal[string], open *core.Signal[bool]) core.Node {
	query := core.NewSignal(cx, "")
	return ui.SettingsDialog{
		Open:         open.Get,
		OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
		Label:        chatlocales.For(cx).Settings(),
		TestID:       "settings-dialog",
		Content: func(narrow func() bool) core.Node {
			return core.Dynamic(func(cx *core.Scope) core.Node {
				i18n.Language(cx)
				cx.Dark()
				updatesKey(cx)
				tr := locales.For(cx)
				msgs := chatlocales.For(cx)
				general := ui.SettingsCategory{ID: "general", Title: tr.SettingsGeneral(), Section: tr.SettingsApplication(), Icon: lucide.Settings, Groups: []ui.SettingsGroup{{
					ID: "general", Items: []ui.SettingsItem{{
						ID: "language", Title: tr.LanguageSection(), Keywords: append(searchWords(tr.LanguageKeywords(), "language"), languageNames()...), Control: core.Func(languageSelect),
					}, {
						ID: "theme", Title: tr.Theme(), Keywords: searchWords(tr.ThemeKeywords(), "theme", "appearance", "dark", "light", tr.ThemeLight(), tr.ThemeDark()),
						Control: core.Func(themeSelect),
					}}}}}
				stats := ui.SettingsCategory{ID: "stats", Title: tr.StatsSection(), Section: tr.AboutSection(), Icon: lucide.ChartColumn, Groups: []ui.SettingsGroup{{
					ID: "stats", Items: []ui.SettingsItem{{
						ID: "send", Title: tr.StatsSend(), Description: tr.StatsDetail(), Keywords: searchWords(tr.StatsKeywords(), "statistics", "privacy"), Control: core.Func(statsSwitch),
					}}}}}
				about := aboutSettings(cx)
				about.Section = tr.AboutSection()
				return ui.Settings{
					Categories:        []ui.SettingsCategory{general, stats, about},
					Category:          category,
					Query:             query,
					Narrow:            narrow,
					TestID:            "settings",
					Title:             msgs.Settings(),
					SearchLabel:       msgs.SearchSettings(),
					SearchPlaceholder: msgs.SearchSettings(),
					ResultsTitle:      msgs.SettingsResults(),
					EmptyText:         msgs.NoMatchingSettings(),
					OnClose:           func() { open.Set(false) },
					CloseLabel:        msgs.CloseSettings(),
				}
			})
		},
	}
}

// layer is a page of the window, over the others while shown says so;
// hidden ones stay laid out, keeping their state and their canvases'
// views.
func layer(shown func() bool, page core.Node) core.Node {
	return core.View{StyleFunc: func() core.Style {
		st := core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)}
		if !shown() {
			st.Visibility = core.VisibilityHidden
		}
		return st
	}, Children: []core.Node{page}}
}

// tabBar is the bar of the window's tabs: the home page's, then one per
// open folder, marked while its file has unsaved changes, which closes
// from its button, and at its end the button opening the settings. As the
// window's title bar,
// with titleBar, it drags the window and keeps clear of its controls.
func tabBar(cx *core.Scope, t *tabs, titleBar bool, settings func()) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	inset, drag := core.Edges{}, core.WindowDragInherit
	if titleBar {
		drag = core.WindowDragOn
	}
	bar := func() core.Edges {
		if titleBar {
			return desktop.TitleBar(cx)
		}
		return inset
	}
	// A tab is a rectangle the bar's height, edged apart from the next,
	// whose shown one takes the page's background.
	look := func(shown func() bool) func() core.Style {
		return func() core.Style {
			st := core.Style{BorderColors: core.EdgeColors{Right: colors.Line()}}
			if shown() {
				st.Background = colors.Background()
			} else {
				st.Hover = &core.Style{Background: ui.Alpha(colors.Text(), .06)}
			}
			return st
		}
	}
	label := func(text func() string, shown func() bool) core.Node {
		return core.Text{ContentFunc: text, MaxLines: 1,
			Style: ui.TypeBody.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}),
			StyleFunc: func() core.Style {
				if shown() {
					return core.Style{Color: colors.Text()}
				}
				return core.Style{Color: colors.Muted()}
			}}
	}
	face := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexGrow: 1, Borders: core.Edges{Right: 1}}
	// A tab takes the pointer from the bar, which drags the window.
	own := func(n core.Node) core.Node {
		return core.View{Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			Style: core.Style{MinWidth: core.Pt(0), FlexShrink: core.Shrink(1)}, Children: []core.Node{n}}
	}
	home := func() bool { return t.shown.Get() == nil }
	homeTab := own(ui.Press{OnPress: func() { t.shown.Set(nil) }, Label: tr.Home(), TestID: "tab-home", Selected: home, Scale: 1,
		Style: face.Merge(core.Style{Padding: core.Symmetric(0, 16)}), StyleFunc: look(home),
		Children: []core.Node{ui.Icon(lucide.House, 15, colors.Muted), label(tr.Home, home)}})
	folders := core.Each(t.open.Get, func(tb *tab) *tab { return tb }, func(cx *core.Scope, item func() *tab, _ func() int) core.Node {
		tb := item()
		shown := func() bool { return t.shown.Get() == tb }
		name := label(func() string { return filepath.Base(tb.e.Folder()) }, shown)
		return own(tabMenu(cx, t, tb, ui.Press{OnPress: func() { t.shown.Set(tb) }, LabelFunc: func() string { return filepath.Base(tb.e.Folder()) },
			TestID: "tab", Selected: shown, Scale: 1,
			Style: face.Merge(core.Style{MaxWidth: core.Pt(220), MinWidth: core.Pt(0), Padding: core.Edges{Left: 14, Right: 8}}), StyleFunc: look(shown),
			Children: []core.Node{
				ui.Icon(lucide.Folder, 14, colors.Muted),
				name,
				core.Show{When: tb.e.AgentsWorking, Then: func(*core.Scope) core.Node {
					return ui.Spinner{Size: 12, LineWidth: 1.5, Tint: colors.Muted, Label: tr.AgentWorking(), TestID: "tab-working", Style: core.Style{FlexShrink: core.Shrink(0)}}
				}},
				core.Show{When: tb.e.Edited, Then: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Width: core.Pt(7), Height: core.Pt(7), CornerRadius: 3.5, FlexShrink: core.Shrink(0)},
						StyleFunc: ui.Filled(colors.Muted), Label: words.For(cx).Edited(), TestID: "tab-edited"}
				}},
				ui.Spacer{},
				ui.IconButton{Icon: lucide.X, Label: tr.CloseTab(), Size: 20, Tint: colors.Muted, OnPress: func() { t.close(tb) }, TestID: "close-tab"},
			}}))
	})
	return core.View{TestID: "tabs", Label: tr.Tabs(), Desktop: core.DesktopViewProps{WindowDrag: drag},
		StyleFunc: func() core.Style {
			b := bar()
			return core.Style{Direction: core.Row, AlignItems: core.AlignStretch, FlexShrink: core.Shrink(0),
				Height: core.Pt(max(scenraview.HeaderHeight, b.Top)), Padding: core.Edges{Left: b.Left, Right: b.Right + 8},
				Background: ui.Chrome(cx), Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: colors.Line()}}
		},
		Children: []core.Node{homeTab, folders, ui.Spacer{},
			core.View{Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff}, Style: core.Style{FlexShrink: core.Shrink(0), JustifyContent: core.JustifyCenter}, Children: []core.Node{
				ui.IconButton{Icon: lucide.Settings, Label: tr.SettingsTitle(), Size: 28, Tint: colors.Muted, OnPress: settings, TestID: "open-settings"},
			}}}}
}

// menu is the application menu, whose document's items act on the tab shown; install, where not nil, puts the command line on the PATH, which only macOS asks for, as Windows and Linux packages put it there. hasAgent enables assistant items.
func menu(cx *core.Scope, t *tabs, settings, install func(), hasAgent bool) []desktop.MenuItem {
	tr, w := locales.For(cx), words.For(cx)
	e := t.editorShown()
	// is says what f says of the tab shown, false on the home page; do
	// does f there.
	is := func(f func(*scenraview.Editor) bool) bool { return e != nil && f(e) }
	do := func(f func(*scenraview.Editor)) func() {
		return func() {
			if e != nil {
				f(e)
			}
		}
	}
	// when does f there while ok says it may, as an editing role's OnSelect runs whatever the item shows.
	when := func(ok func(*scenraview.Editor) bool, f func(*scenraview.Editor)) func() {
		return func() {
			if e != nil && core.Untracked(cx, func() bool { return ok(e) }) {
				f(e)
			}
		}
	}
	open := func(url string) func() { return func() { cx.OpenURL(url, nil) } }
	home := e == nil
	closeLabel := tr.CloseTab()
	if home {
		closeLabel = tr.CloseWindow()
	}
	tabbed := len(t.open.Get()) > 0
	// Redo takes Ctrl+Shift+Z beside Windows and Linux's Ctrl+Y, which draws wireframes.
	redoKey := ""
	if cx.Env().OS() != core.OSMacOS {
		redoKey = "mod+shift+z"
	}
	app := []desktop.MenuItem{{Role: desktop.MenuAbout}, {Label: tr.CheckForUpdates(), OnSelect: func() { updater.Check(cx) }}}
	// The system is known once the window shows, so it is read here, where the menu follows it.
	if install != nil && cx.Env().OS() == core.OSMacOS {
		app = append(app, desktop.MenuItem{Label: tr.InstallCommand(), OnSelect: install})
	}
	app = append(app, desktop.MenuItem{Separator: true},
		desktop.MenuItem{Label: w.Settings(), Shortcut: "mod+,", OnSelect: settings}, desktop.MenuItem{Separator: true},
		desktop.MenuItem{Role: desktop.MenuHide}, desktop.MenuItem{Role: desktop.MenuHideOthers}, desktop.MenuItem{Role: desktop.MenuShowAll}, desktop.MenuItem{Separator: true},
		desktop.MenuItem{Role: desktop.MenuQuit})
	return []desktop.MenuItem{
		{Label: tr.AppName(), Items: app},
		{Label: tr.FileMenu(), Items: []desktop.MenuItem{
			{Label: w.NewChat(), Shortcut: "mod+n", Disabled: !hasAgent || !is(func(e *scenraview.Editor) bool { return e.Folder() != "" }), OnSelect: do((*scenraview.Editor).NewChat)},
			{Label: w.OpenFolder(), Shortcut: "mod+o", OnSelect: t.pick},
			{Label: tr.OpenRecent(), Items: recentMenu(cx, t)},
			{Label: tr.ReopenClosedTab(), Shortcut: "mod+shift+t", Disabled: !t.canReopen(), OnSelect: t.reopen},
			{Separator: true},
			{Label: w.Save(), Shortcut: "mod+s", Disabled: home, OnSelect: do((*scenraview.Editor).Save)},
			{Label: w.ExportPNG(), Shortcut: "mod+shift+e", Disabled: !is((*scenraview.Editor).CanExportPNG), OnSelect: do((*scenraview.Editor).ExportSelectedPNG)},
			{Label: w.ExportWithOptions(), Disabled: home, OnSelect: do((*scenraview.Editor).ShowExportDialog)},
			{Separator: true},
			{Label: closeLabel, Shortcut: "mod+w", OnSelect: t.closeShown},
		}},
		// Undo and Redo go to the focused field first, else to the document shown.
		{Label: tr.EditMenu(), Items: []desktop.MenuItem{
			{Role: desktop.MenuUndo, OnSelect: when((*scenraview.Editor).CanUndo, (*scenraview.Editor).Undo)},
			{Role: desktop.MenuRedo, Shortcut: redoKey, OnSelect: when((*scenraview.Editor).CanRedo, (*scenraview.Editor).Redo)},
			{Separator: true},
			{Role: desktop.MenuCut}, {Role: desktop.MenuCopy}, {Role: desktop.MenuPaste}, {Role: desktop.MenuSelectAll},
			{Separator: true},
			{Label: tr.FindInConversation(), Shortcut: "mod+f", Disabled: !hasAgent || !is(func(e *scenraview.Editor) bool { return e.Folder() != "" }), OnSelect: do((*scenraview.Editor).FindInConversation)},
		}},
		{Label: tr.ViewMenu(), Items: []desktop.MenuItem{
			{Label: w.ActualSize(), Shortcut: "mod+1", Disabled: home, OnSelect: do((*scenraview.Editor).ActualSize)},
			{Label: w.Fit(), Shortcut: "mod+2", Disabled: home, OnSelect: do((*scenraview.Editor).Fit)},
			{Label: w.ZoomIn(), Shortcut: "mod+=", Disabled: home, OnSelect: do((*scenraview.Editor).ZoomIn)},
			{Label: w.ZoomOut(), Shortcut: "mod+-", Disabled: home, OnSelect: do((*scenraview.Editor).ZoomOut)},
			{Separator: true},
			{Label: w.HidePanels(), Shortcut: "mod+b", Checkable: true, Checked: is((*scenraview.Editor).PanelsHidden), Disabled: home, OnSelect: do((*scenraview.Editor).TogglePanels)},
			{Label: w.Components(), Shortcut: "mod+shift+k", Disabled: !is((*scenraview.Editor).HasComponents), OnSelect: do((*scenraview.Editor).ShowComponents)},
			{Label: w.Variables(), Disabled: !is(func(e *scenraview.Editor) bool { return e.Folder() != "" }), OnSelect: do((*scenraview.Editor).ShowVariables)},
			{Label: w.MotionLab(), Disabled: home, OnSelect: do((*scenraview.Editor).ShowMotionLab)},
			{Label: w.DesignAudit(), Disabled: home, OnSelect: do((*scenraview.Editor).ShowAudit)},
			{Label: w.HideOutlines(), Checkable: true, Checked: is((*scenraview.Editor).OutlinesHidden), Disabled: home, OnSelect: do((*scenraview.Editor).ToggleOutlines)},
			{Label: w.Wireframe(), Shortcut: "mod+y", Checkable: true, Checked: is((*scenraview.Editor).Wireframe), Disabled: home, OnSelect: do((*scenraview.Editor).ToggleWireframe)},
			{Separator: true},
			{Label: w.LeftToRight(), Checkable: true, Checked: is((*scenraview.Editor).LeftToRight), Disabled: !is((*scenraview.Editor).FlowOpen), OnSelect: do((*scenraview.Editor).ToggleDirection)},
		}},
		{Label: w.Assistant(), Items: []desktop.MenuItem{
			{Label: tr.AskAssistant(), Shortcut: "mod+l", Disabled: !hasAgent || !is(func(e *scenraview.Editor) bool { return e.Folder() != "" }), OnSelect: do((*scenraview.Editor).FocusAssistant)},
			{Label: tr.StopAgent(), Shortcut: "mod+.", Disabled: !is((*scenraview.Editor).Working), OnSelect: do((*scenraview.Editor).StopAssistant)},
		}},
		{Label: tr.WindowMenu(), Role: desktop.MenuWindowMenu, Items: []desktop.MenuItem{
			{Role: desktop.MenuMinimize}, {Role: desktop.MenuZoom}, {Role: desktop.MenuToggleFullScreen},
			{Separator: true},
			{Label: tr.ShowNextTab(), Shortcut: "ctrl+tab", Disabled: !tabbed, OnSelect: func() { t.step(1) }},
			{Label: tr.ShowPreviousTab(), Shortcut: "ctrl+shift+tab", Disabled: !tabbed, OnSelect: func() { t.step(-1) }},
			{Separator: true},
			{Role: desktop.MenuBringAllToFront},
		}},
		{Label: tr.HelpMenu(), Role: desktop.MenuHelpMenu, Items: []desktop.MenuItem{
			{Label: tr.Website(), OnSelect: open(websiteURL)},
			{Label: tr.ReleaseNotes(), OnSelect: open(releasesURL)},
			{Label: tr.ReportIssue(), OnSelect: open(issuesURL)},
		}},
	}
}

// recentLimitMenu is how many recent folders Open Recent and the Dock menu offer.
const recentLimitMenu = 10

// recentMenu is Open Recent's items: the folders opened lately, named as the home page names them unless two share a name, then Clear Menu.
func recentMenu(cx *core.Scope, t *tabs) []desktop.MenuItem {
	tr := locales.For(cx)
	list := t.recent.list.Get()
	items := recentItems(t, list, recentLimitMenu)
	if len(items) > 0 {
		items = append(items, desktop.MenuItem{Separator: true})
	}
	return append(items, desktop.MenuItem{Label: tr.ClearRecentMenu(), Disabled: len(list) == 0, OnSelect: func() {
		t.recent.set(nil)
		desktop.ClearRecentFiles(cx)
	}})
}

// recentItems are items opening the first n of list's folders, each named by its folder's name, or its path where names repeat.
func recentItems(t *tabs, list []recentFolder, n int) []desktop.MenuItem {
	list = list[:min(n, len(list))]
	names := map[string]int{}
	for _, f := range list {
		names[filepath.Base(f.Folder)]++
	}
	var items []desktop.MenuItem
	for _, f := range list {
		dir, label := f.Folder, filepath.Base(f.Folder)
		if names[label] > 1 {
			label = homeRelative(dir)
		}
		items = append(items, desktop.MenuItem{Label: label, OnSelect: func() { t.openFolder(dir) }})
	}
	return items
}

// dockMenu is the app icon's menu: Open Folder… over the folders opened lately.
func dockMenu(cx *core.Scope, t *tabs) []desktop.MenuItem {
	items := []desktop.MenuItem{{Label: words.For(cx).OpenFolder(), OnSelect: t.pick}}
	if recent := recentItems(t, t.recent.list.Get(), 5); len(recent) > 0 {
		items = append(append(items, desktop.MenuItem{Separator: true}), recent...)
	}
	return items
}

// bindMenuKeys binds the shortcuts of items where no menu shows them, as in the web demo: each chooses the item items holds as the key is pressed, so what it does and whether it is disabled follow the tab shown.
func bindMenuKeys(cx *core.Scope, items func() []desktop.MenuItem) {
	mac := cx.Env().OS() == core.OSMacOS
	shortcut := func(it desktop.MenuItem) string {
		if it.Shortcut == "" && it.Role != desktop.MenuRoleNone {
			return it.Role.Shortcut(mac)
		}
		return it.Shortcut
	}
	var find func([]desktop.MenuItem, string) (desktop.MenuItem, bool)
	find = func(list []desktop.MenuItem, key string) (desktop.MenuItem, bool) {
		for _, it := range list {
			if it.OnSelect != nil && shortcut(it) == key {
				return it, true
			}
			if found, ok := find(it.Items, key); ok {
				return found, true
			}
		}
		return desktop.MenuItem{}, false
	}
	var keys []string
	var walk func([]desktop.MenuItem)
	walk = func(list []desktop.MenuItem) {
		for _, it := range list {
			if key := shortcut(it); key != "" && it.OnSelect != nil && !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
			walk(it.Items)
		}
	}
	walk(core.Untracked(cx, items))
	for _, key := range keys {
		cx.OnKey(key, func() {
			if it, ok := find(core.Untracked(cx, items), key); ok && !it.Disabled {
				it.OnSelect()
			}
		})
	}
}

// tabMenu is a folder tab's face with its context menu: where the folder is on a desktop, its path, and closing it or the others.
func tabMenu(cx *core.Scope, t *tabs, tb *tab, face core.Node) core.Node {
	tr := locales.For(cx)
	reveal := tr.ShowInFileManager()
	switch cx.Env().OS() {
	case core.OSMacOS:
		reveal = tr.RevealInFinder()
	case core.OSWindows:
		reveal = tr.ShowInExplorer()
	}
	var items []core.Node
	// Only a desktop has a file manager to show the folder in.
	if desktop.IsAvailable(cx) {
		items = append(items, ui.MenuItem{Text: reveal, Icon: lucide.FolderOpen, TestID: "tab-reveal", OnSelect: func() {
			desktop.RevealFile(cx, tb.folder, func(err error) {
				if err != nil {
					t.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: tr.RevealFailed(err.Error())})
				}
			})
		}})
	}
	// The trigger grows as the face did in its place, so the tab keeps the bar's height.
	return ui.ContextMenu{Trigger: face, TestID: "tab-menu", Style: core.Style{FlexGrow: 1, MinWidth: core.Pt(0)}, Children: append(items,
		ui.MenuItem{Text: tr.CopyPath(), Icon: lucide.Copy, TestID: "tab-copy-path", OnSelect: func() { cx.SetClipboard(tb.folder) }},
		ui.MenuSeparator{},
		ui.MenuItem{Text: tr.CloseTab(), TestID: "tab-close", OnSelect: func() { t.close(tb) }},
		ui.MenuItem{Text: tr.CloseOtherTabs(), TestID: "tab-close-others", Disabled: func() bool { return len(t.open.Get()) < 2 }, OnSelect: func() { t.closeOthers(tb) }},
	)}
}
