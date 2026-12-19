package scenraview

import (
	"io/fs"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// The sidebar's tabs each list one kind of the folder's files: the
// screens of its own project or of one nested in it, by screensTab of
// its folder, or the views, components or flows of its own, which the
// nested ones share. Each kind is a tab rather than a group of one list,
// so a project of several platforms reads as its platforms and the
// pieces they share.
const (
	tabScreens    = "screens:"
	tabViews      = "views"
	tabComponents = "components"
	tabFlows      = "flows"
)

// screensTab is the key of the tab of the screens of the project at sub,
// relative to the folder's own with slashes, "" for that one.
func screensTab(sub string) string { return tabScreens + sub }

// tabProject is the folder of the project whose files the tab at key
// lists, relative to the folder's own with slashes.
func tabProject(key string) string {
	sub, _ := strings.CutPrefix(key, tabScreens)
	if sub == key {
		return ""
	}
	return sub
}

// sideTab is a tab of the sidebar, and the device of the first screen it
// lists for one of screens, which its icon shows.
type sideTab struct {
	key, device string
}

// SidebarTab is a tab of the sidebar, listing one kind of the open folder's files.
type SidebarTab struct {
	Key     string
	Kind    string
	Project string
	Device  string
	Label   string
}

// tabKind is the kind of files a sidebar tab lists: "screens", "flows",
// "views" or "components".
func tabKind(key string) string {
	switch key {
	case tabViews:
		return tabViews
	case tabComponents:
		return tabComponents
	case tabFlows:
		return tabFlows
	}
	return "screens"
}

// tabsOf are the tabs of the project at root and those nested in it at
// projects: its screens when it has any and each nested project's, then
// its flows, views and components, which always show, so every project
// has the same tabs, unless it has no Scenra file at all.
func tabsOf(root string, projects []string) []sideTab { return disk.tabsOf(root, projects) }

func (t tree) tabsOf(root string, projects []string) []sideTab {
	out := []sideTab{}
	if device, ok := t.firstScreen(root); ok {
		out = append(out, sideTab{screensTab(""), device})
	}
	for _, sub := range projects {
		device, _ := t.firstScreen(t.joinRel(root, sub))
		out = append(out, sideTab{screensTab(sub), device})
	}
	kinds := []string{tabFlows, tabViews, tabComponents}
	if len(out) == 0 && !slices.ContainsFunc(kinds, func(kind string) bool { return t.hasScenra(t.join(root, kind)) }) {
		return out
	}
	for _, kind := range kinds {
		out = append(out, sideTab{key: kind})
	}
	return out
}

// firstScreen is the device of the first design at the top of the
// folder dir, and whether it has one.
func firstScreen(dir string) (string, bool) { return disk.firstScreen(dir) }

func (t tree) firstScreen(dir string) (string, bool) {
	entries, _ := t.readDir(dir)
	for _, en := range entries {
		if en.IsDir() || skipped(en.Name()) || !strings.HasSuffix(en.Name(), ".scenra") {
			continue
		}
		if f, err := t.readFlow(t.join(dir, en.Name())); err == nil && f.Kind == flowfile.Design && len(f.Screens) > 0 {
			return f.Screens[0].Device, true
		}
	}
	return "", false
}

// hasScenra says the folder dir holds a Scenra file at its top.
func hasScenra(dir string) bool { return disk.hasScenra(dir) }

func (t tree) hasScenra(dir string) bool {
	entries, _ := t.readDir(dir)
	return slices.ContainsFunc(entries, func(en fs.DirEntry) bool {
		return !en.IsDir() && !skipped(en.Name()) && strings.HasSuffix(en.Name(), ".scenra")
	})
}

// tabOf is the key of the tab listing the file at path, "" when it is in
// no project of the folder.
func (e *Editor) tabOf(path string) string {
	sub, ok := e.projectOf(path)
	switch {
	case !ok:
		return ""
	case sub != "":
		return screensTab(sub)
	}
	rel := e.relTo(e.tree().projectDir(e.folder.GetUntracked()), path)
	switch {
	case isViewFile(rel):
		return tabViews
	case isComponentFile(rel):
		return tabComponents
	case isFlowFile(rel):
		return tabFlows
	}
	return screensTab("")
}

// tabFiles are the files among files, the project shown's, that the tab
// at key lists: those of its kind, or the designs at the top for one of
// screens.
func tabFiles(key string, files []entry) []entry {
	var of func(string) bool
	switch key {
	case tabViews:
		of = isViewFile
	case tabComponents:
		of = isComponentFile
	case tabFlows:
		of = isFlowFile
	default:
		of = func(p string) bool { return !strings.Contains(p, "/") }
	}
	var out []entry
	for _, f := range files {
		if of(f.path) {
			out = append(out, f)
		}
	}
	return out
}

// follow shows the tab listing the file at path, which is shown, and
// its project, keeping the file the tab shown showed to show again.
func (e *Editor) follow(path string) {
	key := e.tabOf(path)
	if key == "" || key == e.tab.GetUntracked() {
		return
	}
	e.keepShown()
	e.tab.Set(key)
	if sub := tabProject(key); sub != e.project.GetUntracked() {
		e.setProject(sub)
	}
}

// keepShown keeps the file the tab shown shows, which showing it again
// shows.
func (e *Editor) keepShown() {
	if e.lastShown == nil {
		e.lastShown = map[string]string{}
	}
	e.lastShown[e.tab.GetUntracked()] = e.shown().path
}

// showTab shows the tab at key in place of the one shown, once the
// changes of the document shown are saved, showing the file it showed
// last; it stays when saving fails. The assistant still works in the
// open folder, so its conversations stay.
func (e *Editor) showTab(key string) bool {
	if key == e.tab.GetUntracked() {
		return true
	}
	if !e.SaveChanges() {
		return false
	}
	e.keepShown()
	e.setTrail(nil)
	var last *document
	e.cx.Batch(func() {
		e.setActive(nil)
		e.page.Set("")
		e.tab.Set(key)
		if sub := tabProject(key); sub != e.project.GetUntracked() {
			e.setProject(sub)
		}
		if path := e.lastShown[key]; path != "" && e.tabOf(path) == key {
			if d, err := e.load(path); err == nil {
				last = d
			}
		}
	})
	if last != nil {
		e.show(last)
	}
	return true
}

// takeTabs takes the tabs a scan found, showing the first when the one
// shown lists nothing any more while no file shows, or lists a project
// gone.
func (e *Editor) takeTabs(tabs []sideTab) {
	e.tabs.Set(tabs)
	key := e.tab.GetUntracked()
	if len(tabs) == 0 || slices.ContainsFunc(tabs, func(t sideTab) bool { return t.key == key }) {
		return
	}
	if e.empty() || tabProject(key) != "" {
		e.showTab(tabs[0].key)
	}
}

// Tabs are the sidebar's tabs for the open folder, with labels localized for cx.
func (e *Editor) Tabs(cx *core.Scope) []SidebarTab {
	tr := locales.For(cx)
	tabs := e.tabs.Get()
	out := make([]SidebarTab, 0, len(tabs))
	for _, t := range tabs {
		var label string
		switch t.key {
		case tabViews:
			label = tr.Views()
		case tabComponents:
			label = tr.Components()
		case tabFlows:
			label = tr.Flows()
		default:
			// Platforms go by their devices, unless two share one.
			shared := slices.ContainsFunc(tabs, func(o sideTab) bool {
				return o.key != t.key && strings.HasPrefix(o.key, tabScreens) && o.device == t.device
			})
			switch sub := tabProject(t.key); {
			case shared && sub != "":
				label = sub
			case shared:
				label = tr.Screens()
			case t.device == "desktop":
				label = tr.DesktopScreens()
			case t.device == "tablet":
				label = tr.TabletScreens()
			default:
				label = tr.PhoneScreens()
			}
		}
		out = append(out, SidebarTab{
			Key:     t.key,
			Kind:    tabKind(t.key),
			Project: tabProject(t.key),
			Device:  t.device,
			Label:   label,
		})
	}
	return out
}

// ActiveTab is the key of the sidebar tab currently shown.
func (e *Editor) ActiveTab() string { return e.tab.Get() }

// SelectTab switches the sidebar to the tab with key, saving changes to the
// open document first; it returns false when saving fails.
func (e *Editor) SelectTab(key string) bool { return e.showTab(key) }

// sideTabs are the icons atop the sidebar switching between its tabs,
// while it has several.
func sideTabs(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	icon := func(t SidebarTab) func() *core.SVG {
		switch t.Key {
		case tabViews:
			return lucide.PanelsTopLeft
		case tabComponents:
			return lucide.Component
		case tabFlows:
			return lucide.Workflow
		}
		return deviceIcon(t.Device)
	}
	return core.Show{When: func() bool { return len(e.tabs.Get()) > 1 }, Then: func(*core.Scope) core.Node {
		return ui.Tabs[string]{Variant: ui.TabsSegmented, Equal: true, Label: tr.Projects(), TestID: "sidebar-tabs",
			Style: core.Style{Margin: core.Edges{Left: 12, Right: 12, Bottom: 8}},
			OptionsFunc: func() []ui.Option[string] {
				tabs := e.Tabs(cx)
				options := make([]ui.Option[string], 0, len(tabs))
				for _, t := range tabs {
					options = append(options, ui.Option[string]{Value: t.Key, Label: t.Label, TestID: "tab-" + strings.TrimSuffix(strings.ReplaceAll(t.Key, ":", "-"), "-"),
						Content: ui.Tooltip{Text: t.Label, Placement: core.PlaceBottom, Trigger: ui.Icon(icon(t), 16, ui.Inherited)}})
				}
				return options
			},
			Value:    e.ActiveTab,
			OnChange: func(key string) { e.SelectTab(key) }}
	}}
}
