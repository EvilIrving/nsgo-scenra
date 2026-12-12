package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/oneo-me/nsgo-agio/agent"
	"github.com/oneo-me/nsgo-agio/host"
	"github.com/oneo-me/nsgo-agio/mcp"
	"github.com/oneo-me/nsgo-agio/quota"

	"github.com/oneo-me/nsgo-scenra/cmd/scenra/cli"
	"github.com/oneo-me/nsgo-scenra/scenraview"
)

// TestMain gives the platform the main thread under nsgo test -target, keeps the sessions the app publishes for the command line out of the user's own folder, and keeps the command line from starting the app or waiting for the user's own.
func TestMain(m *testing.M) {
	nsgotest.MainFunc(func() int {
		dir, err := os.MkdirTemp("", "scenra-control-")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		cli.Dir = func() (string, error) { return dir, nil }
		cli.LaunchApp = func(bool) error { return errors.New("tests start no app") }
		cli.AppRunning = func() bool { return false }
		return m.Run()
	})
}

// fake is an agent CLI that offers a model and starts no session.
type fake struct{}

func (fake) Tool() agent.Tool { return agent.Claude }
func (fake) Catalog(context.Context, string) (agent.Catalog, error) {
	return agent.Catalog{Model: "opus", Models: []agent.Model{{Tool: agent.Claude, ID: "opus", Name: "Opus"}}}, nil
}
func (fake) Start(agent.StartOptions, func(agent.Event), func(error)) (agent.Session, agent.Info, error) {
	return nil, agent.Info{}, errors.New("no sessions")
}
func (fake) History(string, string) ([]agent.Event, error) { return nil, nil }

// testRoot is the app with the fake agent.
func testRoot(t *testing.T) func(cx *core.Scope) core.Node { return testRootWith(t, fake{}) }

// testRootWith is the app with the agent d enabled as a provider unless
// storage already sets providers or legacy naming settings.
func testRootWith(t *testing.T, d agent.Driver) func(cx *core.Scope) core.Node {
	home := t.TempDir()
	return func(cx *core.Scope) core.Node {
		st := cx.Storage()
		if _, hasProviders := st.GetItem(keyProviders); !hasProviders {
			if _, hasLegacy := st.GetItem(keyLegacyNamingModel); !hasLegacy {
				raw, _ := json.Marshal([]modelProvider{{ID: "claude", Agent: agent.Claude}})
				st.SetItem(keyProviders, string(raw))
			}
		}
		return root(cx, host.Options{Env: []string{}, Home: home, Tools: []agent.Tool{agent.Claude}, Drivers: map[agent.Tool]agent.Driver{agent.Claude: d}})
	}
}

// turn is what a scripted agent does for a prompt: write text to file, unless "", then end its turn, unless hold keeps it working until it stops.
type turn struct {
	file, text string
	hold       bool
}

// scripted is an agent CLI answering each prompt with the next of its turns.
type scripted struct {
	mu      sync.Mutex
	turns   []turn
	started int
}

func (d *scripted) Tool() agent.Tool { return agent.Claude }
func (d *scripted) Catalog(context.Context, string) (agent.Catalog, error) {
	return fake{}.Catalog(context.Background(), "")
}
func (d *scripted) Start(o agent.StartOptions, onEvent func(agent.Event), _ func(error)) (agent.Session, agent.Info, error) {
	d.mu.Lock()
	d.started++
	cursor := "session-" + strconv.Itoa(d.started)
	d.mu.Unlock()
	return &scriptedSession{d: d, emit: onEvent}, agent.Info{Cursor: cursor, Settings: o.Settings}, nil
}
func (d *scripted) History(string, string) ([]agent.Event, error) { return nil, nil }

type scriptedSession struct {
	d    *scripted
	emit func(agent.Event)
}

func (s *scriptedSession) Prompt(context.Context, agent.Prompt) error {
	s.d.mu.Lock()
	var r turn
	if len(s.d.turns) > 0 {
		r, s.d.turns = s.d.turns[0], s.d.turns[1:]
	}
	s.d.mu.Unlock()
	s.emit(agent.Event{Type: agent.Started})
	go func() {
		if r.file != "" {
			os.WriteFile(r.file, []byte(r.text), 0o644)
		}
		if !r.hold {
			// The editor reads what the agent wrote as part of its turn before the turn ends.
			time.Sleep(500 * time.Millisecond)
			s.emit(agent.Event{Type: agent.TextDone, Segment: "text", Text: "Done."})
			s.emit(agent.Event{Type: agent.Settled})
		}
	}()
	return nil
}
func (s *scriptedSession) Abort(context.Context) error                     { return nil }
func (s *scriptedSession) Configure(context.Context, agent.Settings) error { return nil }
func (s *scriptedSession) Close(time.Duration)                             {}

// macOS starts the app as on a Mac, with its menu bar and main window.
var macOS = nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})

// send types text in the composer of the tab shown and sends it once the agents are found.
func send(app *nsgotest.App, text string) {
	app.WaitFor("id:composer", 5*time.Second)
	app.Type("id:composer", text)
	app.WaitUntil(5*time.Second, func() bool {
		b := app.Query("id:composer >> role:button Send")
		return len(b) == 1 && !b[0].Props.Disabled
	})
	app.Press("id:composer >> role:button Send")
}

// menuItem is the application menu's item at path.
func menuItem(t *testing.T, app *nsgotest.App, path ...string) nsgotest.MenuItem {
	t.Helper()
	items := app.Menu
	var found nsgotest.MenuItem
	for _, label := range path {
		i := slices.IndexFunc(items, func(it nsgotest.MenuItem) bool { return it.Label == label })
		if i < 0 {
			t.Fatalf("no menu item %q", path)
		}
		found, items = items[i], items[i].Items
	}
	return found
}

// testRootWith is the app with the fake agent and storage, where pick
// answers the folder picker.
func startApp(t *testing.T, opts ...nsgotest.Option) *nsgotest.App {
	return nsgotest.Start(t, testRoot(t), append([]nsgotest.Option{nsgotest.Size(1280, 800)}, opts...)...)
}

// folder makes a folder of name holding a design file.
func folder(t *testing.T, name string) string {
	dir := filepath.Join(t.TempDir(), name)
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "home.scenra"), []byte("design\ntext \"Welcome to "+name+"\"\n"), 0o644)
	return dir
}

// tabNames are the names of the open tabs, in order.
func tabNames(app *nsgotest.App) []string {
	var names []string
	for _, v := range app.Query("id:tabs >> id:tab") {
		names = append(names, v.Props.Label)
	}
	return names
}

func TestSettingsRemoveAgentProvider(t *testing.T) {
	app := startApp(t)
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-provider:claude")
	// The agent's models load before it is removed.
	app.WaitFor("text:Models · 1/1 enabled", 5*time.Second)
	app.Press("id:remove-provider")
	app.WaitUntil(5*time.Second, func() bool { v, _ := app.Storage().GetItem(keyProviders); return v == "[]" })
	app.WaitFor("id:settings >> text:No providers", 5*time.Second)
}

// TestTheAssistantLeadsToTheAgentsTurnedOff opens the settings from the assistant's notice that every agent is off.
func TestTheAssistantLeadsToTheAgentsTurnedOff(t *testing.T) {
	app := startApp(t, nsgotest.Storage(map[string]string{keyProviders: "[]"}))
	dir := folder(t, "alpha")
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.Press("id:home-open-folder")
	app.WaitFor("id:composer-input", 5*time.Second)
	app.Focus("id:composer-input")
	app.WaitFor("text:The coding agents are turned off. Turn one on in the agents' settings.", 5*time.Second)
	app.Press("id:agent-settings")
	app.WaitFor("id:settings >> role:button Add provider", time.Second)
}

// TestSettingsShowTheAccountsLimits lists only the limits of enabled providers' accounts, updating as providers are added or removed.
func TestSettingsShowTheAccountsLimits(t *testing.T) {
	read := func(_ context.Context, _ []string, p quota.Provider) (quota.Usage, error) {
		switch p {
		case quota.Claude:
			return quota.Usage{Plan: "Max", Windows: []quota.Window{{Minutes: 300, Percent: 25, ResetsAt: time.Now().Add(2 * time.Hour)}}}, nil
		case quota.Codex:
			return quota.Usage{}, quota.ErrExpired
		}
		return quota.Usage{}, quota.ErrNoCredentials
	}
	home := t.TempDir()
	raw, _ := json.Marshal([]modelProvider{{ID: "claude", Agent: agent.Claude}})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return root(cx, host.Options{Env: []string{}, Home: home, Tools: []agent.Tool{agent.Claude, agent.Codex},
			Drivers: map[agent.Tool]agent.Driver{agent.Claude: fake{}}, ReadQuota: read})
	}, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{keyProviders: string(raw)}))
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-accounts")
	app.WaitFor("id:settings >> id:quota-claude >> text:75% left", 5*time.Second)
	if app.Exists("id:settings >> id:quota-codex") {
		t.Fatal("disabled Codex quota showed in accounts settings")
	}
	// Adding Codex refreshes its quota and shows it in Accounts.
	app.Press("role:button Add provider")
	app.Press("role:menuitem Codex")
	app.Press("id:settings-nav-accounts")
	app.WaitFor("id:settings >> id:quota-codex", 5*time.Second)
	// Removing Claude hides its quota while keeping Codex's.
	app.Press("id:settings-nav-provider:claude")
	app.Press("id:remove-provider")
	app.Press("id:settings-nav-accounts")
	app.WaitUntil(5*time.Second, func() bool { return !app.Exists("id:settings >> id:quota-claude") })
	app.WaitFor("id:settings >> id:quota-codex", 5*time.Second)
}

// TestSettingsAccountsSayWhenNoneAreRead notes the limits to come while none are read.
func TestSettingsAccountsSayWhenNoneAreRead(t *testing.T) {
	app := startApp(t)
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-accounts")
	app.WaitFor("id:settings >> text:No usage limits have been read yet. They show here once an enabled provider you are signed in to reports them.", time.Second)
}

// TestSettingsAbout shows the version, the check for updates and where Scenra lives.
func TestSettingsAbout(t *testing.T) {
	app := startApp(t)
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-about")
	app.WaitFor("id:about-version", time.Second)
	for _, id := range []string{"about-header", "about-check-updates", "about-website", "about-releases", "about-source", "about-issues", "about-license", "about-nsgo"} {
		app.WaitFor("id:"+id, time.Second)
	}
}

// TestSettingsAutomaticUpdates turns the automatic checks off and on, saying when the last one ran, and shows no such switch where the app does not update itself.
func TestSettingsAutomaticUpdates(t *testing.T) {
	checked := time.Date(2026, 1, 5, 13, 7, 0, 0, time.Local)
	app := startApp(t, nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, AutomaticChecks: true, LastCheck: checked}))
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-about")
	app.WaitFor("id:auto-check-updates", time.Second)
	app.WaitFor("id:settings >> text:Last checked Jan 5, 2026, 1:07 PM", time.Second)
	if !app.Find("id:auto-check-updates").Props.Checked {
		t.Fatal("automatic checks show off")
	}
	app.Press("id:auto-check-updates")
	app.WaitUntil(time.Second, func() bool { return !app.Find("id:auto-check-updates").Props.Checked })
	app.Press("id:auto-check-updates")
	app.WaitUntil(time.Second, func() bool { return app.Find("id:auto-check-updates").Props.Checked })

	dev := startApp(t, nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterDevelopment}))
	dev.Press("id:open-settings")
	dev.WaitFor("id:settings", time.Second)
	dev.Press("id:settings-nav-about")
	dev.WaitFor("id:about-version", time.Second)
	if len(dev.Query("id:auto-check-updates")) > 0 {
		t.Fatal("a development build offers automatic checks")
	}
}

// TestSettingsAutomaticDownloadsFollowTheChecks offers Sparkle's automatic downloads only while it checks on its own.
func TestSettingsAutomaticDownloadsFollowTheChecks(t *testing.T) {
	app := startApp(t, nsgotest.Environment(core.Environment{OS: core.OSMacOS}),
		nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, NativePreferences: true, AutomaticChecks: true}))
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-about")
	app.WaitFor("id:auto-download-updates", time.Second)
	if app.Find("id:auto-download-updates").Props.Disabled {
		t.Fatal("automatic downloads are off limits while the app checks on its own")
	}
	app.Press("id:auto-download-updates")
	app.WaitUntil(time.Second, func() bool { return app.Find("id:auto-download-updates").Props.Checked })
	app.Press("id:auto-check-updates")
	app.WaitUntil(time.Second, func() bool { return app.Find("id:auto-download-updates").Props.Disabled })
}

// TestSettingsSearchInChinese finds the settings by Chinese words their titles do not hold.
func TestSettingsSearchInChinese(t *testing.T) {
	app := startApp(t, nsgotest.Storage(map[string]string{keyLanguage: "zh-Hans"}))
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	for word, row := range map[string]string{"外观": "settings-general-theme", "隐私": "settings-stats-send", "重命名": "settings-naming-model", "升级": "settings-about-version"} {
		app.Clear("id:settings-search")
		app.Type("id:settings-search", word)
		app.WaitFor("id:"+row, time.Second)
	}
}

func TestSettingsTurnOffTheStatistics(t *testing.T) {
	app := startApp(t)
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-stats")
	app.Press("id:settings >> label:Send usage statistics")
	if v, _ := app.Storage().GetItem(keyStats); v != "off" {
		t.Fatalf("stats = %q, want off", v)
	}
	app.Press("id:settings >> label:Send usage statistics")
	if _, ok := app.Storage().GetItem(keyStats); ok {
		t.Fatal("stats still stored after turning them back on")
	}
}

// TestThemeSetting shows the appearance chosen in the settings and starts
// in it again.
func TestThemeSetting(t *testing.T) {
	app := startApp(t)
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:theme")
	app.Press("text:Dark")
	if v, _ := app.Storage().GetItem(keyTheme); v != "dark" {
		t.Fatalf("theme = %q, want dark", v)
	}
	app.WaitFor("id:theme >> text:Dark", time.Second)

	again := startApp(t, nsgotest.Storage(map[string]string{keyTheme: "light"}))
	again.Press("id:open-settings")
	again.WaitFor("id:theme >> text:Light", time.Second)
	again.Press("id:theme")
	again.Press("id:theme-0")
	if _, ok := again.Storage().GetItem(keyTheme); ok {
		t.Fatal("following the system keeps a theme")
	}
}

// TestLanguageSetting shows the language chosen in the settings, keeping
// the open tabs and showing the designs' messages in it, and starts in it
// again.
func TestLanguageSetting(t *testing.T) {
	app := startApp(t)
	a := folder(t, "alpha")
	os.WriteFile(filepath.Join(a, "home.scenra"), []byte("design\ntext \"Welcome to alpha\"\ntext key=greeting\n"), 0o644)
	os.Mkdir(filepath.Join(a, "locales"), 0o755)
	os.WriteFile(filepath.Join(a, "locales", "en.yaml"), []byte("greeting: Hello\n"), 0o644)
	os.WriteFile(filepath.Join(a, "locales", "zh-Hans.yaml"), []byte("greeting: 你好\n"), 0o644)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: a}} }
	app.Press("id:home-open-folder")
	app.WaitFor("id:files >> label:home", 5*time.Second)
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	app.Find("design >> text:Hello")
	// The settings open over the tab shown.
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:language")
	app.Press("text:简体中文")
	if v, _ := app.Storage().GetItem(keyLanguage); v != "zh-Hans" {
		t.Fatalf("language = %q, want zh-Hans", v)
	}
	// The settings stay open in the new language, and the tab with its
	// file.
	app.WaitFor("id:settings >> text:语言", time.Second)
	app.Press("id:settings-close")
	app.WaitUntil(time.Second, func() bool { return len(app.Query("id:settings")) == 0 })
	app.WaitFor("design >> text:你好", time.Second)

	again := startApp(t, nsgotest.Storage(map[string]string{keyLanguage: "zh-Hans"}))
	again.Press("id:open-settings")
	again.WaitFor("id:settings >> text:语言", time.Second)
	again.Press("id:language")
	again.Press("id:language-0")
	if _, ok := again.Storage().GetItem(keyLanguage); ok {
		t.Fatal("following the system keeps a language")
	}
	again.WaitFor("id:settings >> text:Language", time.Second)
}

// TestRecentFoldersGoneStayOnTheHomePage keeps a folder not there, as on a drive unmounted, faded among the recent ones until the user removes it.
func TestRecentFoldersGoneStayOnTheHomePage(t *testing.T) {
	a, gone := folder(t, "alpha"), filepath.Join(t.TempDir(), "gone")
	data, _ := json.Marshal([]recentFolder{{Folder: gone}, {Folder: a}})
	app := startApp(t, nsgotest.Storage(map[string]string{keyRecent: string(data)}))
	app.WaitFor("id:recent-alpha", time.Second)
	app.WaitFor("id:recent-gone >> id:recent-cover-missing", time.Second)
	recent := func() []recentFolder {
		kept, _ := app.Storage().GetItem(keyRecent)
		var list []recentFolder
		json.Unmarshal([]byte(kept), &list)
		return list
	}
	if list := recent(); len(list) != 2 {
		t.Fatalf("recent kept = %v", list)
	}
	// Opening it says it is gone in the user's words and opens no tab.
	app.Press("id:recent-gone")
	app.WaitFor("text:“gone” was moved or deleted", time.Second)
	if names := tabNames(app); len(names) != 0 {
		t.Fatalf("tabs = %v", names)
	}
	app.RightClick("id:recent-gone")
	app.Press("id:recent-remove")
	app.WaitUntil(time.Second, func() bool { return !app.Exists("id:recent-gone") })
	if list := recent(); len(list) != 1 || list[0].Folder != a {
		t.Fatalf("recent kept = %v", list)
	}
}

// TestRecentCardMenu shows a recent folder in the file manager, copies its path and clears the list.
func TestRecentCardMenu(t *testing.T) {
	a, bare := folder(t, "alpha"), filepath.Join(t.TempDir(), "bare")
	os.Mkdir(bare, 0o755)
	data, _ := json.Marshal([]recentFolder{{Folder: a, Opened: time.Date(2024, 3, 5, 12, 0, 0, 0, time.Local)}, {Folder: bare}})
	app := startApp(t, nsgotest.Storage(map[string]string{keyRecent: string(data)}))
	app.WaitFor("id:recent-alpha >> text:Mar 5, 2024", time.Second)
	// A folder without designs shows a placeholder for its cover.
	app.WaitFor("id:recent-bare >> id:recent-cover-empty", 5*time.Second)
	app.RightClick("id:recent-alpha")
	app.Press("id:recent-copy-path")
	if app.Clipboard != a {
		t.Fatalf("clipboard = %q, want %q", app.Clipboard, a)
	}
	app.RightClick("id:recent-alpha")
	app.Press("id:recent-reveal")
	app.WaitUntil(time.Second, func() bool { return slices.Contains(app.RevealedFiles, a) })
	app.RightClick("id:recent-alpha")
	app.Press("id:recent-clear")
	app.WaitFor("id:recent-empty", time.Second)
}

// TestARecentFolderOpensOnItsLastDesign shows the file a recent folder showed last when it opens in a new tab.
func TestARecentFolderOpensOnItsLastDesign(t *testing.T) {
	a := folder(t, "alpha")
	// A second file, which the folder would not open on by itself.
	last := filepath.Join(a, "zeta.scenra")
	os.WriteFile(last, []byte("design\ntext \"Last seen\"\n"), 0o644)
	data, _ := json.Marshal([]recentFolder{{Folder: a, File: last}})
	app := startApp(t, nsgotest.Storage(map[string]string{keyRecent: string(data)}))
	app.Press("id:recent-alpha")
	// The card's cover draws the same design, so the tab's own file is what tells.
	app.WaitUntil(5*time.Second, func() bool { tb := shown.shown.GetUntracked(); return tb != nil && tb.e.Path() == last })
	app.WaitFor("design >> text:Last seen", time.Second)
	// The tab outlives the card it opened from.
	app.Press("id:tab-home")
	app.RightClick("id:recent-alpha")
	app.Press("id:recent-clear")
	app.WaitFor("id:recent-empty", time.Second)
	if open := shown.open.GetUntracked(); len(open) != 1 || open[0].cx.Disposed() {
		t.Fatal("the tab's scope went with the card it opened from")
	}
	app.Press("id:tab")
	app.WaitFor("design >> text:Last seen", time.Second)
	if tb := shown.shown.GetUntracked(); tb == nil || tb.e.Path() != last {
		t.Fatal("the tab lost its file with the card it opened from")
	}
}

// TestRestoredTabsKeepTheRecentOrder leaves the recent folders in the order the user opened them, whatever order the tabs open again in.
func TestRestoredTabsKeepTheRecentOrder(t *testing.T) {
	a, b := folder(t, "alpha"), folder(t, "beta")
	recent, _ := json.Marshal([]recentFolder{{Folder: a}, {Folder: b}})
	tabs, _ := json.Marshal([]savedTab{{Folder: a}, {Folder: b}})
	app := startApp(t, nsgotest.Storage(map[string]string{keyRecent: string(recent), keyTabs: string(tabs)}))
	app.WaitUntil(5*time.Second, func() bool { return len(tabNames(app)) == 2 })
	kept, _ := app.Storage().GetItem(keyRecent)
	var list []recentFolder
	json.Unmarshal([]byte(kept), &list)
	if len(list) != 2 || list[0].Folder != a || list[1].Folder != b {
		t.Fatalf("recent = %v", list)
	}
}

// droppedFileURL formats the absolute path as a native drop would.
func droppedFileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// TestAnotherFileDroppedOnTheHomePageOpensNothing refuses a file other than a Scenra file rather than opening the folder it is in.
func TestAnotherFileDroppedOnTheHomePageOpensNothing(t *testing.T) {
	app := startApp(t)
	a := folder(t, "alpha")
	notes := filepath.Join(a, "notes.txt")
	os.WriteFile(notes, []byte("notes"), 0o644)
	app.DropFiles("id:home-drop", droppedFileURL(notes))
	app.WaitFor("text:“notes.txt” is not a folder or Scenra file", time.Second)
	app.DropFiles("id:home-drop", "https://example.com/notes.txt")
	app.WaitFor("text:Only files on this computer can be opened", time.Second)
	if names := tabNames(app); len(names) != 0 {
		t.Fatalf("tabs = %v", names)
	}
	app.Find("id:recent-empty")
}

func TestAFolderDroppedOnTheHomePageOpens(t *testing.T) {
	app := startApp(t)
	a := folder(t, "alpha")
	app.DropFiles("id:home-drop", droppedFileURL(a))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	if names := tabNames(app); !slices.Equal(names, []string{"alpha"}) {
		t.Fatalf("tabs = %v", names)
	}
}

func TestTheCanvasRunsUnderTheFloatingPanels(t *testing.T) {
	app := startApp(t)
	shown.openFolder(folder(t, "alpha"))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	// The workspace fills the window under the panels; the camera keeps
	// clear of the side panels while the assistant's composer floats over
	// its bottom without taking room from it.
	app.WaitFor("id:composer", 5*time.Second)
	files, insp, composer := app.Find("id:files").Bounds(), app.Find("id:inspector").Bounds(), app.Find("id:composer").Bounds()
	camera := app.Find("id:design-camera-pointer").Bounds()
	workspace := app.Find("id:workspace").Bounds()
	if camera.Origin.X < files.Origin.X+files.Size.Width || camera.Origin.X+camera.Size.Width > insp.Origin.X {
		t.Fatalf("camera %v overlaps side panels %v and %v", camera, files, insp)
	}
	if camera.Origin.Y+camera.Size.Height != workspace.Origin.Y+workspace.Size.Height || camera.Origin.Y+camera.Size.Height <= composer.Origin.Y+composer.Size.Height {
		t.Fatalf("camera %v does not run under the floating composer %v to the bottom of workspace %v", camera, composer, workspace)
	}
	// The canvas toolbar centers horizontally across the camera.
	firstTool, lastTool := app.Find("id:design-zoom-out").Bounds(), app.Find("id:design-export-png").Bounds()
	toolbarCenter := (firstTool.Origin.X + lastTool.Origin.X + lastTool.Size.Width) / 2
	cameraCenter := camera.Origin.X + camera.Size.Width/2
	if d := toolbarCenter - cameraCenter; d < -1 || d > 1 {
		t.Fatalf("canvas toolbar center %v is not centered in camera %v (center %v)", toolbarCenter, camera, cameraCenter)
	}
	// Only the composer shows until the assistant has the focus.
	if app.Exists("id:conversation") {
		t.Fatal("the conversation shows before the composer has the focus")
	}
	if home := app.Find("id:tabs").Bounds(); workspace.Size.Width != home.Size.Width {
		t.Fatal("the workspace does not run under the panels")
	}
}

func TestFoldersOpenInTabsFromTheHomePage(t *testing.T) {
	app := startApp(t)
	app.Find("id:recent-empty")
	a, b := folder(t, "alpha"), folder(t, "beta")
	pick := a
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: pick}} }
	app.Press("id:home-open-folder")
	app.WaitFor("id:files >> label:home", 5*time.Second)
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	app.Press("id:tab-home")
	app.WaitFor("id:recent-alpha", time.Second)
	pick = b
	app.Press("id:home-open-folder")
	app.WaitFor("id:files >> label:home", 5*time.Second)
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome to beta", time.Second)
	if names := tabNames(app); !slices.Equal(names, []string{"alpha", "beta"}) {
		t.Fatalf("tabs = %v", names)
	}
	// Each tab's editor names its own folder to the agents.
	editors := shown.editors()
	if len(editors) != 2 || editors[0].ID() == "" || editors[0].ID() == editors[1].ID() {
		t.Fatal("the tabs' editors share an ID")
	}
	if app.Exists("text:Welcome to alpha") {
		t.Fatal("a hidden tab shows")
	}

	// A recent folder opens in the tab it has, which shows again.
	app.Press("id:tab-home")
	app.WaitFor("id:recent-beta", time.Second)
	app.Find("id:recent-alpha >> id:recent-cover >> text:Welcome to alpha")
	app.Press("id:recent-alpha")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	if names := tabNames(app); len(names) != 2 {
		t.Fatalf("opening an open folder opened another tab: %v", names)
	}

	// The tabs open again at the next start, the one shown too.
	tabs, _ := app.Storage().GetItem(keyTabs)
	recent, _ := app.Storage().GetItem(keyRecent)
	again := startApp(t, nsgotest.Storage(map[string]string{keyTabs: tabs, keyShown: a, keyRecent: recent}))
	again.WaitFor("design >> text:Welcome to alpha", 5*time.Second)
	if names := tabNames(again); !slices.Equal(names, []string{"alpha", "beta"}) {
		t.Fatalf("tabs again = %v", names)
	}

	// Closing the tab shown shows the next, then the home page.
	again.Press("id:tab >> nth=0 >> id:close-tab")
	again.WaitFor("design >> text:Welcome to beta", time.Second)
	again.Press("id:close-tab")
	again.WaitFor("id:home", time.Second)
	if names := tabNames(again); len(names) != 0 {
		t.Fatalf("tabs left = %v", names)
	}
}

func TestNativeGetImage(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("native capture test")
	}
	srv, err := scenraview.Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dir := filepath.Join(t.TempDir(), "native-png")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "design device=desktop\n" +
		"box class=\"p-4 gap-3 bg-white\"\n" +
		"  text \"Hello\" class=\"text-lg font-bold\"\n" +
		"  box class=\"w-[120px] h-[40px] bg-blue-500 rounded\"\n" +
		"    text \"Action\" class=\"text-white\"\n" +
		"  end\n" +
		"end\n"
	if err := os.WriteFile(filepath.Join(dir, "main.scenra"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var e *scenraview.Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = scenraview.New(cx, scenraview.Options{Folder: dir})
		srv.Attach(e)
		return scenraview.Window{Editor: e}
	}, nsgotest.Size(1280, 800))
	app.WaitFor("id:files >> label:main", 5*time.Second)

	var out string
	var failed bool
	var callErr error
	done := make(chan struct{})
	go func() {
		out, failed, callErr = mcp.CallTool(context.Background(), srv.Agent(), scenraview.ToolImage, map[string]any{
			"tab":     e.ID(),
			"path":    "main.scenra",
			"element": "0.1",
		})
		close(done)
	}()
	app.WaitUntil(10*time.Second, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
	if callErr != nil {
		t.Fatal(callErr)
	}
	if failed {
		t.Fatalf("native get_image failed: %s", out)
	}
	m := regexp.MustCompile(`to ([^\s]+\.png)\.`).FindStringSubmatch(out)
	if len(m) < 2 {
		t.Fatalf("no png path in %q", out)
	}
	t.Cleanup(func() { os.Remove(m[1]) })
	data, err := os.ReadFile(m[1])
	if err != nil {
		t.Fatalf("read png %s: %v", m[1], err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 120 || cfg.Height < 40 {
		t.Fatalf("native captured png = %+v (err=%v), want at least 120x40", cfg, err)
	}
}

// TestTheMenuMovesBetweenTabsAndOpensThemAgain switches tabs from the Window menu and its keys, reopens closed tabs and recent folders from the File menu, and links to help.
func TestTheMenuMovesBetweenTabsAndOpensThemAgain(t *testing.T) {
	app := startApp(t, macOS)
	a, b := folder(t, "alpha"), folder(t, "beta")
	os.Mkdir(filepath.Join(a, "components"), 0o755)
	os.WriteFile(filepath.Join(a, "components", "card.scenra"), []byte("component\nbox\n  text \"Card\"\nend\n"), 0o644)
	if menuItem(t, app, "File", "Close Window").Shortcut != "mod+w" || !menuItem(t, app, "Window", "Show Next Tab").Disabled {
		t.Fatal("the home page alone offers to close a tab or switch tabs")
	}
	shown.openFolder(a)
	shown.openFolder(b)
	app.WaitFor("id:files >> label:home", 5*time.Second)
	menuItem(t, app, "File", "Close Tab")
	if !menuItem(t, app, "View", "Components").Disabled {
		t.Fatal("Components is offered for a folder without components")
	}
	// Tabs wrap around past the home page.
	app.ChooseMenu("Window", "Show Next Tab")
	app.WaitFor("id:home", time.Second)
	app.Key("ctrl+tab")
	app.WaitUntil(time.Second, func() bool { return shown.shown.GetUntracked() == shown.open.GetUntracked()[0] })
	app.ChooseMenu("Window", "Show Previous Tab")
	app.WaitFor("id:home", time.Second)
	app.ChooseMenu("Window", "Show Next Tab")
	// The components page opens from the View menu.
	app.WaitUntil(5*time.Second, func() bool { return !menuItem(t, app, "View", "Components").Disabled })
	app.ChooseMenu("View", "Components")
	app.WaitUntil(time.Second, func() bool { return shown.editorShown().Showcase() })
	// A closed tab opens again, after the others.
	app.ChooseMenu("File", "Close Tab")
	app.WaitUntil(time.Second, func() bool { return slices.Equal(tabNames(app), []string{"beta"}) })
	app.ChooseMenu("File", "Reopen Closed Tab")
	app.WaitUntil(time.Second, func() bool { return slices.Equal(tabNames(app), []string{"beta", "alpha"}) })
	if !menuItem(t, app, "File", "Reopen Closed Tab").Disabled {
		t.Fatal("Reopen Closed Tab is offered with no tab closed")
	}
	// Recent folders open from the File menu, which clears them.
	app.ChooseMenu("File", "Close Tab")
	app.ChooseMenu("File", "Open Recent", "alpha")
	app.WaitUntil(time.Second, func() bool { return slices.Equal(tabNames(app), []string{"beta", "alpha"}) })
	app.ChooseMenu("File", "Open Recent", "Clear Menu")
	if items := menuItem(t, app, "File", "Open Recent").Items; len(items) != 1 || !items[0].Disabled {
		t.Fatalf("Open Recent after clearing = %+v", items)
	}
	app.ChooseMenu("Help", "Website")
	if !slices.Contains(app.OpenedURLs, websiteURL) {
		t.Fatalf("opened %v", app.OpenedURLs)
	}
}

// TestUndoGoesToTheDocumentFromTheEditMenu undoes what an agent wrote with the Edit menu's Undo and its key.
func TestUndoGoesToTheDocumentFromTheEditMenu(t *testing.T) {
	app := agentWroteWelcomeBack(t, macOS)
	app.ChooseMenu("Edit", "Undo")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	app.Key("mod+shift+z")
	app.WaitFor("design >> text:Welcome back", time.Second)
}

// TestUndoKeysGoToTheDocumentOnWindows undoes and redoes by keys where the menu leaves an editing role's keys to the focused field, and keeps Ctrl+Y for wireframes.
func TestUndoKeysGoToTheDocumentOnWindows(t *testing.T) {
	app := agentWroteWelcomeBack(t, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	app.Key("ctrl+z")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	app.Key("ctrl+shift+z")
	app.WaitFor("design >> text:Welcome back", time.Second)
	if menuItem(t, app, "Edit", "Redo").Shortcut != "mod+shift+z" {
		t.Fatal("Redo shows Ctrl+Y, which draws wireframes")
	}
	app.Key("ctrl+y")
	if !shown.editorShown().Wireframe() {
		t.Fatal("Ctrl+Y does not draw wireframes")
	}
}

// agentWroteWelcomeBack starts the app in env with an agent that has rewritten a design, and the focus off the composer, whose field would take Undo first.
func agentWroteWelcomeBack(t *testing.T, env nsgotest.Option) *nsgotest.App {
	d := &scripted{}
	app := nsgotest.Start(t, testRootWith(t, d), nsgotest.Size(1280, 800), env)
	a := folder(t, "alpha")
	path := filepath.Join(a, "home.scenra")
	shown.openFolder(a)
	app.WaitFor("id:files >> label:home", 5*time.Second)
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	d.turns = []turn{{file: path, text: "design\ntext \"Welcome back\"\n"}}
	send(app, "Say welcome back")
	app.WaitFor("design >> text:Welcome back", 5*time.Second)
	e := shown.editorShown()
	app.WaitUntil(5*time.Second, func() bool { return e.CanUndo() })
	// A press on the workspace takes the focus from the composer, whose field would take Undo first.
	app.MouseDownAt("id:workspace", core.Point{X: 300, Y: 60}, core.MouseButtonLeft)
	app.MouseUpAt("id:workspace", core.Point{X: 300, Y: 60}, core.MouseButtonLeft)
	return app
}

// TestClosingAsksBeforeStoppingAnAgent marks a tab whose agent works, and asks before a tab, the window or the app closing stops it.
func TestClosingAsksBeforeStoppingAnAgent(t *testing.T) {
	d := &scripted{turns: []turn{{hold: true}}}
	app := nsgotest.Start(t, testRootWith(t, d), nsgotest.Size(1280, 800), macOS)
	shown.openFolder(folder(t, "alpha"))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	send(app, "Draw a sign-in screen")
	app.WaitFor("id:tab >> id:tab-working", 5*time.Second)
	if menuItem(t, app, "Assistant", "Stop Agent").Disabled {
		t.Fatal("Stop Agent is not offered while the agent works")
	}
	// The tab stays open until the user agrees.
	// A second close while the first asks asks no more.
	app.Press("id:close-tab")
	app.Press("id:close-tab")
	if alerts := app.Alerts(); len(alerts) != 1 || alerts[0].Title != "Stop the agent working in alpha?" {
		t.Fatalf("alerts = %+v", alerts)
	}
	app.Answer(0)
	if len(tabNames(app)) != 1 {
		t.Fatal("canceling closed the tab")
	}
	// So do the window and the app.
	if app.CloseWindow() {
		t.Fatal("the window closed while its agent works")
	}
	app.Answer(0)
	app.RequestQuit(false)
	app.Answer(0)
	if app.Quits != 0 {
		t.Fatal("the app quit while its agent works")
	}
	app.Press("id:close-tab")
	app.Answer(1)
	app.WaitFor("id:home", time.Second)
	if len(tabNames(app)) != 0 {
		t.Fatal("agreeing left the tab open")
	}
}

// TestStopAgentEndsTheTurn stops the agent from the Assistant menu, which leaves the tab closing without asking.
func TestStopAgentEndsTheTurn(t *testing.T) {
	d := &scripted{turns: []turn{{hold: true}}}
	app := nsgotest.Start(t, testRootWith(t, d), nsgotest.Size(1280, 800), macOS)
	shown.openFolder(folder(t, "alpha"))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	send(app, "Draw a sign-in screen")
	app.WaitFor("id:tab-working", 5*time.Second)
	app.ChooseMenu("Assistant", "Stop Agent")
	app.WaitUntil(5*time.Second, func() bool { return !app.Exists("id:tab-working") })
	app.Press("id:close-tab")
	if len(app.Alerts()) != 0 {
		t.Fatal("closing asked with no agent at work")
	}
	app.WaitFor("id:home", time.Second)
}

// TestFolderTabsContextMenu copies a tab's path, shows its folder and closes the other tabs.
func TestFolderTabsContextMenu(t *testing.T) {
	app := startApp(t, macOS)
	a, b := folder(t, "alpha"), folder(t, "beta")
	shown.openFolder(a)
	shown.openFolder(b)
	app.WaitFor("id:files >> label:home", 5*time.Second)
	if tab, home := app.Find("id:tab >> nth=0").Frame.Size.Height, app.Find("id:tab-home").Frame.Size.Height; tab != home {
		t.Fatalf("a folder tab is %v tall, the home tab %v", tab, home)
	}
	app.RightClick("id:tab >> nth=0")
	app.Press("role:menuitem Copy Path")
	if app.Clipboard != a {
		t.Fatalf("clipboard = %q", app.Clipboard)
	}
	app.RightClick("id:tab >> nth=0")
	app.Press("role:menuitem Reveal in Finder")
	if !slices.Equal(app.RevealedFiles, []string{a}) {
		t.Fatalf("revealed %v", app.RevealedFiles)
	}
	app.RightClick("id:tab >> nth=0")
	app.Press("role:menuitem Close Other Tabs")
	app.WaitUntil(time.Second, func() bool { return slices.Equal(tabNames(app), []string{"alpha"}) })
}

// TestTheWebDemoBindsTheMenusKeys finds the menu's shortcuts without a menu bar.
func TestTheWebDemoBindsTheMenusKeys(t *testing.T) {
	app := startApp(t)
	shown.openFolder(folder(t, "alpha"))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	e := shown.editorShown()
	app.Key("mod+y")
	if !e.Wireframe() {
		t.Fatal("mod+y does not draw wireframes")
	}
	app.Key("mod+w")
	app.WaitFor("id:home", time.Second)
	app.Key("mod+shift+t")
	app.WaitUntil(time.Second, func() bool { return slices.Equal(tabNames(app), []string{"alpha"}) })
}

// TestCloseOtherTabsAsksOnce closes the other tabs, one of whose agents works, after asking once.
func TestCloseOtherTabsAsksOnce(t *testing.T) {
	d := &scripted{turns: []turn{{hold: true}}}
	app := nsgotest.Start(t, testRootWith(t, d), nsgotest.Size(1280, 800), macOS)
	shown.openFolder(folder(t, "alpha"))
	shown.openFolder(folder(t, "beta"))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	send(app, "Draw a sign-in screen")
	app.WaitFor("id:tab-working", 5*time.Second)
	app.RightClick("id:tab >> nth=0")
	app.Press("role:menuitem Close Other Tabs")
	if alerts := app.Alerts(); len(alerts) != 1 || alerts[0].Title != "Stop the agents still working?" {
		t.Fatalf("alerts = %+v", alerts)
	}
	app.Answer(1)
	app.WaitUntil(time.Second, func() bool { return slices.Equal(tabNames(app), []string{"alpha"}) })
}

// TestClosingAsksWhileAnotherConversationWorks marks and asks about a tab whose agent works in a conversation the user left for a new one.
func TestClosingAsksWhileAnotherConversationWorks(t *testing.T) {
	d := &scripted{turns: []turn{{hold: true}}}
	app := nsgotest.Start(t, testRootWith(t, d), nsgotest.Size(1280, 800), macOS)
	shown.openFolder(folder(t, "alpha"))
	app.WaitFor("id:files >> label:home", 5*time.Second)
	send(app, "Draw a sign-in screen")
	app.WaitFor("id:tab-working", 5*time.Second)
	app.ChooseMenu("File", "New Chat")
	app.WaitUntil(5*time.Second, func() bool { return menuItem(t, app, "Assistant", "Stop Agent").Disabled })
	if !app.Exists("id:tab-working") {
		t.Fatal("the tab hides that an agent works in another conversation")
	}
	app.Press("id:close-tab")
	if len(app.Alerts()) != 1 {
		t.Fatal("closing stopped the agent of another conversation without asking")
	}
}

// TestQuittingSavesEveryTab saves the changes of the tabs as the app quits, which on macOS closes no window first.
func TestQuittingSavesEveryTab(t *testing.T) {
	app := agentWroteWelcomeBack(t, macOS)
	path := filepath.Join(shown.editorShown().Folder(), "home.scenra")
	app.ChooseMenu("Edit", "Undo")
	app.WaitFor("design >> text:Welcome to alpha", time.Second)
	app.RequestQuit(false)
	if b, _ := os.ReadFile(path); app.Quits != 1 || !regexp.MustCompile("Welcome to alpha").Match(b) {
		t.Fatalf("quits = %d, file = %q", app.Quits, b)
	}
}
