package scenraview

import (
	"io/fs"
	"slices"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// mutableFS is a goroutine-safe fs.FS backed by an fstest.MapFS for testing
// live reload and Refresh against Options.Files.
type mutableFS struct {
	mu    sync.RWMutex
	files fstest.MapFS
	reads map[string]int
}

func newMutableFS(files map[string]string) *mutableFS {
	m := fstest.MapFS{}
	now := time.Now()
	for p, body := range files {
		m[p] = &fstest.MapFile{Data: []byte(body), ModTime: now}
	}
	return &mutableFS{files: m, reads: map[string]int{}}
}

func (m *mutableFS) Open(name string) (fs.File, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.files.Open(name)
}

func (m *mutableFS) ReadFile(name string) ([]byte, error) {
	m.mu.Lock()
	m.reads[name]++
	data, err := m.files.ReadFile(name)
	m.mu.Unlock()
	return data, err
}

func (m *mutableFS) ReadDir(name string) ([]fs.DirEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.files.ReadDir(name)
}

func (m *mutableFS) Stat(name string) (fs.FileInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.files.Stat(name)
}

func (m *mutableFS) set(name, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mod := time.Now()
	if prev, ok := m.files[name]; ok && !mod.After(prev.ModTime) {
		mod = prev.ModTime.Add(time.Second)
	}
	m.files[name] = &fstest.MapFile{Data: []byte(body), ModTime: mod}
}

func (m *mutableFS) readCount(name string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.reads[name]
}

func TestOptionsFilesAndSidebarAPIs(t *testing.T) {
	repo := newMutableFS(map[string]string{
		"assets/logo.png":                "root-logo",
		"assets/icon.png":                "root-icon",
		"design/assets/icon.png":         "design-icon",
		"design/locales/en.yaml":         "title_main: Home Screen\ntitle_login: Auth / Sign In\ngreeting: Hello from FS\n",
		"design/variables.yaml":          "variables:\n  primary:\n    light: \"#2563eb\"\n    dark: \"#60a5fa\"\n  radius: 8px\n",
		"design/components/badge.scenra": "component name=\"Status / Badge\"\nbox class=\"p-1\"\n  text \"Badge\"\nend\n",
		"design/views/settings.scenra":   "design name=\"Settings View\"\nbox\n  text \"Settings Content\"\nend\n",
		"design/flows/checkout.scenra":   "flow name=\"Checkout\"\nnode start \"Start\"\nnode done \"Done\"\nstart -> done\n",
		"design/desktop/main.scenra": "design key=title_main device=desktop\n" +
			"box\n" +
			"  text key=greeting\n" +
			"  use badge\n" +
			"  box tap=\"open settings\"\n" +
			"    text \"Go Settings\"\n" +
			"  end\n" +
			"  image src=\"assets/logo.png\"\n" +
			"  image src=\"assets/icon.png\"\n" +
			"end\n",
		"design/desktop/login.scenra": "design key=title_login device=desktop\nbox\n  text \"Login Form\"\nend\n",
	})

	// Seed a bogus remembered local folder to verify Options.Files skips Remember
	// folder restoration and opens "." automatically when Folder == "".
	localDir := folderOfFiles(t, map[string]string{"other.scenra": "design\ntext \"Other\"\n"})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Storage().SetItem("testfs.folder", localDir)
		e = New(cx, Options{Files: repo, Remember: "testfs"})
		return core.View{Style: core.Style{FlexGrow: 1, Direction: core.Row}, Children: []core.Node{
			Workspace{e},
		}}
	}, nsgotest.Size(1200, 800))

	app.WaitUntil(5*time.Second, func() bool {
		return core.Untracked(e.cx, e.Scanned)
	})

	if got := core.Untracked(e.cx, e.Folder); got != "." {
		t.Fatalf("Folder = %q, want %q", got, ".")
	}

	// Tabs should discover desktop screens, flows, views, and components.
	var tabs []SidebarTab
	app.Post(func() { tabs = e.Tabs(e.cx) })
	app.Settle()
	wantKeys := []string{"screens:desktop", "flows", "views", "components"}
	var gotKeys []string
	for _, tab := range tabs {
		gotKeys = append(gotKeys, tab.Key)
	}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("Tabs keys = %v, want %v", gotKeys, wantKeys)
	}
	if tabs[0].Kind != "screens" || tabs[0].Project != "desktop" || tabs[0].Device != "desktop" || tabs[0].Label == "" {
		t.Fatalf("unexpected first tab: %+v", tabs[0])
	}
	if tabs[1].Kind != "flows" || tabs[2].Kind != "views" || tabs[3].Kind != "components" {
		t.Fatalf("unexpected tab kinds: %+v", tabs)
	}

	// Automatically selects the first platform tab when design/ has only nested platforms.
	if got := core.Untracked(e.cx, e.ActiveTab); got != "screens:desktop" {
		t.Fatalf("ActiveTab = %q, want %q", got, "screens:desktop")
	}

	// Check SidebarGroups on screens:desktop (ungrouped + grouped + localized).
	var groups []SidebarGroup
	app.Post(func() { groups = e.SidebarGroups(e.cx) })
	app.Settle()
	if len(groups) != 2 {
		t.Fatalf("SidebarGroups len = %d, want 2: %+v", len(groups), groups)
	}
	if groups[0].Name != "" || len(groups[0].Files) != 1 {
		t.Fatalf("ungrouped = %+v", groups[0])
	}
	mainEntry := groups[0].Files[0]
	if mainEntry.Path != "main.scenra" || mainEntry.Full != "design/desktop/main.scenra" ||
		mainEntry.Name != "Home Screen" || mainEntry.Group != "" ||
		mainEntry.Kind != flowfile.Design || mainEntry.Device != "desktop" || mainEntry.IsView {
		t.Fatalf("mainEntry = %+v", mainEntry)
	}
	if groups[1].Name != "Auth" || len(groups[1].Files) != 1 {
		t.Fatalf("grouped = %+v", groups[1])
	}
	loginEntry := groups[1].Files[0]
	if loginEntry.Path != "login.scenra" || loginEntry.Full != "design/desktop/login.scenra" ||
		loginEntry.Name != "Sign In" || loginEntry.Group != "Auth" {
		t.Fatalf("loginEntry = %+v", loginEntry)
	}

	// Repo-root assets/ inherited by design/desktop/, with design/assets/ taking precedence.
	var pics assets
	app.Post(func() { pics = e.assets.GetUntracked() })
	app.Settle()
	if got := string(pics["assets/logo.png"].bytes()); got != "root-logo" {
		t.Fatalf("inherited root logo = %q, want %q", got, "root-logo")
	}
	if got := string(pics["assets/icon.png"].bytes()); got != "design-icon" {
		t.Fatalf("overridden icon = %q, want %q", got, "design-icon")
	}

	// EntryPath returns slash path in Files.
	var entryPath string
	app.Post(func() { entryPath = e.EntryPath("main.scenra") })
	app.Settle()
	if entryPath != "design/desktop/main.scenra" {
		t.Fatalf("EntryPath = %q, want %q", entryPath, "design/desktop/main.scenra")
	}

	// Opening an already-scanned file via OpenEntry should hit scanCache without
	// blocking the UI thread on a new ReadFile call.
	readsBefore := repo.readCount("design/desktop/main.scenra")
	app.Post(func() { e.OpenEntry("main.scenra") })
	app.WaitFor("design >> text:Hello from FS", 5*time.Second)
	app.WaitFor("design >> text:Badge", 5*time.Second)
	if got := repo.readCount("design/desktop/main.scenra"); got != readsBefore {
		t.Fatalf("OpenEntry triggered ReadFile on cached file: reads %d -> %d", readsBefore, got)
	}
	if got := core.Untracked(e.cx, e.SelectedEntry); got != "main.scenra" {
		t.Fatalf("SelectedEntry = %q, want %q", got, "main.scenra")
	}

	// fileMenu omits Reveal in Finder when Options.Files != nil.
	var menuItems []core.Node
	app.Post(func() { menuItems = fileMenu(e.cx, e, "main.scenra") })
	app.Settle()
	if len(menuItems) != 1 {
		t.Fatalf("fileMenu len = %d, want 1 (Copy Path only)", len(menuItems))
	}

	// ShowsVariables is false on screens:desktop, true on components.
	if core.Untracked(e.cx, e.ShowsVariables) {
		t.Fatal("ShowsVariables = true on screens:desktop, want false")
	}
	if got := core.Untracked(e.cx, e.VariableCount); got != 2 {
		t.Fatalf("VariableCount = %d, want 2", got)
	}

	// ShowVariables clears SelectedEntry; OpenEntry of the same file returns to it.
	app.Post(e.ShowVariables)
	app.Settle()
	if !core.Untracked(e.cx, e.VariablesShown) {
		t.Fatal("VariablesShown = false after ShowVariables")
	}
	if got := core.Untracked(e.cx, e.SelectedEntry); got != "" {
		t.Fatalf("SelectedEntry while Variables shown = %q, want empty", got)
	}
	app.Post(func() { e.OpenEntry("main.scenra") })
	app.Settle()
	if core.Untracked(e.cx, e.VariablesShown) {
		t.Fatal("VariablesShown still true after OpenEntry of same file")
	}
	if got := core.Untracked(e.cx, e.SelectedEntry); got != "main.scenra" {
		t.Fatalf("SelectedEntry after returning from Variables = %q, want %q", got, "main.scenra")
	}

	// Tap navigation ("open settings") updates ActiveTab and SelectedEntry.
	app.Press("design >> text:Go Settings")
	app.WaitFor("design >> text:Settings Content", 5*time.Second)
	if got := core.Untracked(e.cx, e.ActiveTab); got != "views" {
		t.Fatalf("ActiveTab after tap open = %q, want %q", got, "views")
	}
	if got := core.Untracked(e.cx, e.SelectedEntry); got != "views/settings.scenra" {
		t.Fatalf("SelectedEntry after tap open = %q, want %q", got, "views/settings.scenra")
	}
	// The views tab's project scans again before the sidebar lists its files.
	var viewGroups []SidebarGroup
	app.WaitUntil(5*time.Second, func() bool {
		app.Post(func() { viewGroups = e.SidebarGroups(e.cx) })
		app.Settle()
		return len(viewGroups) > 0
	})
	if len(viewGroups) != 1 || len(viewGroups[0].Files) != 1 || !viewGroups[0].Files[0].IsView || viewGroups[0].Files[0].Full != "design/views/settings.scenra" {
		t.Fatalf("viewGroups = %+v", viewGroups)
	}

	// Return to main.scenra via Back, then double-click the component use to open it.
	app.Post(e.Back)
	app.WaitFor("design >> text:Hello from FS", 5*time.Second)
	if got := core.Untracked(e.cx, e.ActiveTab); got != "screens:desktop" {
		t.Fatalf("ActiveTab after Back = %q, want %q", got, "screens:desktop")
	}
	app.WaitUntil(5*time.Second, func() bool {
		return core.Untracked(e.cx, e.SelectedEntry) == "main.scenra"
	})

	// Double-click component use (badge) -> switches to components tab and selects badge.
	app.DoublePress("design >> text:Badge")
	app.WaitUntil(5*time.Second, func() bool {
		return core.Untracked(e.cx, e.ActiveTab) == "components" &&
			core.Untracked(e.cx, e.SelectedEntry) == "components/badge.scenra"
	})
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.ShowsVariables) })

	// Switch to flows tab, open checkout flow, ToggleDirection (in-memory edit),
	// Save (no-op on read-only FS), and switch back to desktop tab without error.
	var ok bool
	app.Post(func() { ok = e.SelectTab("flows") })
	app.Settle()
	if !ok {
		t.Fatal("SelectTab(flows) returned false")
	}
	app.WaitUntil(5*time.Second, func() bool {
		var gs []SidebarGroup
		gs = e.SidebarGroups(e.cx)
		return len(gs) == 1 && len(gs[0].Files) == 1 && gs[0].Files[0].Path == "flows/checkout.scenra"
	})
	app.Post(func() { e.OpenEntry("flows/checkout.scenra") })
	app.WaitUntil(5*time.Second, func() bool {
		return core.Untracked(e.cx, e.FlowOpen)
	})
	beforeDir := core.Untracked(e.cx, e.LeftToRight)
	app.Post(func() {
		e.ToggleDirection()
		e.Save()
	})
	app.Settle()
	if core.Untracked(e.cx, e.LeftToRight) == beforeDir {
		t.Fatal("ToggleDirection did not change flow direction")
	}
	app.Post(func() { ok = e.SelectTab("screens:desktop") })
	app.Settle()
	if !ok {
		t.Fatal("SelectTab after in-memory edit on read-only Files failed")
	}
	if app.Exists("text:Could not save") {
		t.Fatal("unexpected save error toast on read-only Options.Files")
	}
	app.WaitFor("design >> text:Hello from FS", 5*time.Second)

	// Live reload when mutable fs.FS changes, triggered via Refresh().
	repo.set("design/desktop/main.scenra", "design key=title_main device=desktop\nbox\n  text \"Updated Live\"\nend\n")
	repo.set("design/desktop/extra.scenra", "design name=\"Extra\" device=desktop\nbox\n  text \"Extra\"\nend\n")
	app.Post(e.Refresh)
	app.WaitFor("design >> text:Updated Live", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool {
		for _, g := range e.SidebarGroups(e.cx) {
			for _, f := range g.Files {
				if f.Path == "extra.scenra" {
					return true
				}
			}
		}
		return false
	})
}

func TestOptionsFilesFolderBoundLimitsAssetInheritance(t *testing.T) {
	repo := newMutableFS(map[string]string{
		"assets/logo.png":        "root-logo",
		"design/assets/icon.png": "design-icon",
		"design/main.scenra":     "design\nimage src=\"assets/logo.png\"\nimage src=\"assets/icon.png\"\n",
	})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Files: repo, Folder: "design"})
		return Workspace{e}
	})

	app.WaitUntil(5*time.Second, func() bool {
		return core.Untracked(e.cx, e.Scanned)
	})
	if got := core.Untracked(e.cx, e.Folder); got != "design" {
		t.Fatalf("Folder = %q, want %q", got, "design")
	}
	var pics assets
	app.Post(func() { pics = e.assets.GetUntracked() })
	app.Settle()
	if _, ok := pics["assets/logo.png"]; ok {
		t.Fatal("Folder=\"design\" escaped bound into repo-root assets/")
	}
	if got := string(pics["assets/icon.png"].bytes()); got != "design-icon" {
		t.Fatalf("design icon = %q, want %q", got, "design-icon")
	}
	var gs []SidebarGroup
	app.Post(func() { gs = e.SidebarGroups(e.cx) })
	app.Settle()
	if len(gs) != 1 || len(gs[0].Files) != 1 || gs[0].Files[0].Full != "main.scenra" {
		t.Fatalf("SidebarGroups = %+v", gs)
	}
}
