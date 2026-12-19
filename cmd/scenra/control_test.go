package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/cli"
)

// runCLI runs the command line with args while app runs, and returns its exit code and what it wrote.
func runCLI(app *nsgotest.App, args ...string) (int, string, string) {
	return feedCLI(app, "", args...)
}

// feedCLI is runCLI reading in on standard input.
func feedCLI(app *nsgotest.App, in string, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- cli.Run(args, strings.NewReader(in), &out, &errOut) }()
	var code int
	app.WaitUntil(10*time.Second, func() bool {
		select {
		case code = <-done:
			return true
		default:
			return false
		}
	})
	return code, out.String(), errOut.String()
}

func TestTheCommandLineReadsTheWindow(t *testing.T) {
	app := startApp(t, macOS)
	a, b := folder(t, "alpha"), folder(t, "beta")
	for _, dir := range []string{a, b} {
		if err := shown.openPath(filepath.Join(dir, "home.scenra")); err != nil {
			t.Fatal(err)
		}
	}
	app.WaitFor("design >> text:Welcome to beta", 5*time.Second)

	// The session is the user's alone.
	dir, _ := cli.Dir()
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("sessions %v", entries)
	}
	if info, _ := os.Stat(filepath.Join(dir, entries[0].Name())); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("the session's mode is %v", info.Mode().Perm())
	}

	code, out, errOut := runCLI(app, "tabs", "--json")
	var tabs []cli.Tab
	if code != cli.ExitOK || json.Unmarshal([]byte(out), &tabs) != nil || len(tabs) != 2 {
		t.Fatalf("tabs = %d %q %q", code, out, errOut)
	}
	if tabs[0].Folder != a || tabs[0].Shown || tabs[0].File != filepath.Join(a, "home.scenra") || tabs[1].Folder != b || !tabs[1].Shown {
		t.Fatalf("tabs %+v", tabs)
	}
	if code, out, _ := runCLI(app, "tabs"); code != cli.ExitOK || !strings.Contains(out, "* "+tabs[1].ID+"  "+b+"  home.scenra\n") {
		t.Fatalf("tabs = %q", out)
	}
	// The working directory of the tests is in no tab, so the tab shown answers.
	if code, out, _ := runCLI(app, "view", "--notes", "none"); code != cli.ExitOK || !strings.Contains(out, "The open folder is "+b+";") || !strings.Contains(out, "home.scenra open") {
		t.Fatalf("view = %d %q", code, out)
	}
	if code, out, _ := runCLI(app, "view", "--folder", a); code != cli.ExitOK || !strings.Contains(out, "The open folder is "+a+";") {
		t.Fatalf("view --folder = %d %q", code, out)
	}
	if code, out, _ := runCLI(app, "view", "--tab", tabs[0].ID); code != cli.ExitOK || !strings.Contains(out, "The open folder is "+a+";") {
		t.Fatalf("view --tab = %d %q", code, out)
	}
	if code, _, errOut := runCLI(app, "view", "--tab", "0000"); code != cli.ExitFailed || !strings.Contains(errOut, "no Scenra tab 0000") {
		t.Fatalf("view of a tab not open = %d %q", code, errOut)
	}
	// A file names the tab holding it, hidden or not, which lays it out.
	if code, out, errOut := runCLI(app, "layout", filepath.Join(a, "home.scenra")); code != cli.ExitOK || !strings.Contains(out, "Welcome to alpha") {
		t.Fatalf("layout = %d %q %q", code, out, errOut)
	}
	if code, _, errOut := runCLI(app, "layout", filepath.Join(t.TempDir(), "x.scenra")); code != cli.ExitFailed || !strings.Contains(errOut, "no Scenra tab has a folder holding") {
		t.Fatalf("layout of a file in no tab = %d %q", code, errOut)
	}
}

// fronted counts the times the window came to the front.
func fronted(app *nsgotest.App) int {
	n := 0
	for _, s := range app.Surfaces() {
		for _, r := range s.Window() {
			if r.Action == nsgotest.WindowOrderFront {
				n++
			}
		}
	}
	return n
}

func TestTheCommandLineOpensFolders(t *testing.T) {
	app := startApp(t, macOS)
	a, b := folder(t, "alpha"), folder(t, "beta")
	front := fronted(app)

	// A folder opens in a tab of its own, in front.
	code, out, errOut := runCLI(app, "open", a, "--json")
	var tab cli.Tab
	if code != cli.ExitOK || json.Unmarshal([]byte(out), &tab) != nil || tab.Folder != a || !tab.Shown {
		t.Fatalf("open = %d %q %q", code, out, errOut)
	}
	app.WaitUntil(5*time.Second, func() bool { return slices.Equal(tabNames(app), []string{"alpha"}) })
	if fronted(app) != front+1 {
		t.Fatal("open left the window behind")
	}
	// A file opens in the tab of its project, and without focus the window stays where it is.
	if code, out, _ := runCLI(app, "open", "--no-focus", filepath.Join(b, "home.scenra")); code != cli.ExitOK || !strings.HasPrefix(out, "* ") || !strings.Contains(out, b+"  home.scenra") {
		t.Fatalf("open --no-focus = %d %q", code, out)
	}
	app.WaitFor("design >> text:Welcome to beta", 5*time.Second)
	if code, _, _ := runCLI(app, "open", a, "--no-focus"); code != cli.ExitOK || len(shown.open.GetUntracked()) != 2 || shown.shown.GetUntracked().folder != a {
		t.Fatal("open of a folder open made another tab")
	}
	// Another name of a folder open, or of a file in it, shows its tab too.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(a, link); err == nil {
		if code, out, errOut := runCLI(app, "open", "--no-focus", link); code != cli.ExitOK || len(shown.open.GetUntracked()) != 2 || !strings.Contains(out, a) {
			t.Fatalf("open of a link to a folder open = %d %q %q", code, out, errOut)
		}
		runCLI(app, "open", "--no-focus", b)
		if code, out, errOut := runCLI(app, "open", "--no-focus", filepath.Join(link, "home.scenra")); code != cli.ExitOK || len(shown.open.GetUntracked()) != 2 || shown.shown.GetUntracked().folder != a {
			t.Fatalf("open of a file through a link = %d %q %q", code, out, errOut)
		}
	}
	// What does not open says why, with no toast.
	other := filepath.Join(a, "notes.txt")
	os.WriteFile(other, []byte("x"), 0o644)
	if code, _, errOut := runCLI(app, "open", other); code != cli.ExitFailed || errOut != "error: "+other+" is not a folder or Scenra file\n" {
		t.Fatalf("open of a text file = %d %q", code, errOut)
	}
	if code, _, errOut := runCLI(app, "open", filepath.Join(a, "gone")); code != cli.ExitFailed || !strings.Contains(errOut, "does not exist") {
		t.Fatalf("open of nothing = %d %q", code, errOut)
	}
	if len(app.Query("text:“notes.txt” is not a folder or Scenra file")) > 0 {
		t.Fatal("a toast told the user too")
	}

	// Home shows the home page, and only open brought the window to the front.
	if code, out, _ := runCLI(app, "home"); code != cli.ExitOK || out != "Scenra shows its home page.\n" {
		t.Fatalf("home = %d %q", code, out)
	}
	app.WaitUntil(5*time.Second, func() bool { return shown.shown.GetUntracked() == nil })
	runCLI(app, "tabs")
	runCLI(app, "view", "--folder", a)
	if fronted(app) != front+1 {
		t.Fatalf("the window came to the front %d times", fronted(app)-front)
	}
}

func TestTheCommandLineSteersTheWindow(t *testing.T) {
	app := startApp(t, macOS)
	a, b := folder(t, "alpha"), folder(t, "beta")
	os.WriteFile(filepath.Join(a, "multi.scenra"), []byte("design first\nbox\n  text \"One\"\nend\ndesign second\ntext \"Two\"\n"), 0o644)
	for _, dir := range []string{a, b} {
		if err := shown.openPath(filepath.Join(dir, "home.scenra")); err != nil {
			t.Fatal(err)
		}
	}
	app.WaitFor("design >> text:Welcome to beta", 5*time.Second)
	front := fronted(app)

	// show brings the tab of the file forward, where the window is.
	if code, out, errOut := runCLI(app, "show", filepath.Join(a, "multi.scenra"), "--design", "second"); code != cli.ExitOK || out != "Scenra shows design second of multi.scenra.\n" {
		t.Fatalf("show = %d %q %q", code, out, errOut)
	}
	app.WaitUntil(5*time.Second, func() bool { return shown.shown.GetUntracked().folder == a })
	app.WaitFor("design >> text:Two", 5*time.Second)
	if code, _, errOut := runCLI(app, "show", "--design", "third"); code != cli.ExitFailed || !strings.Contains(errOut, "multi.scenra has no design third") {
		t.Fatalf("show of no design = %d %q", code, errOut)
	}

	// select acts on the tab shown, and the view tells what it selected.
	if code, out, errOut := runCLI(app, "select", "--element", "0", "--design", "first"); code != cli.ExitOK || !strings.Contains(out, "Element 0 of design first in multi.scenra is selected.") {
		t.Fatalf("select = %d %q %q", code, out, errOut)
	}
	if code, out, _ := runCLI(app, "view", "--notes", "none"); code != cli.ExitOK || !strings.Contains(out, "The user has selected element 0 of design first") {
		t.Fatalf("view after select = %d %q", code, out)
	}
	if code, _, errOut := runCLI(app, "select", "--node", "x"); code != cli.ExitFailed || !strings.Contains(errOut, "whose elements are selected rather than nodes") {
		t.Fatalf("select of a node in designs = %d %q", code, errOut)
	}
	for _, args := range [][]string{{"select"}, {"select", "--element", "0", "--clear"}, {"zoom", "sideways"}, {"set", "theme", "blue"}, {"set", "wireframe"}, {"show", "a.scenra", "b.scenra"}} {
		if code, _, _ := runCLI(app, args...); code != cli.ExitUsage {
			t.Fatalf("%v = %d", args, code)
		}
	}
	if code, out, _ := runCLI(app, "select", "--clear"); code != cli.ExitOK || out != "Nothing is selected in multi.scenra.\n" {
		t.Fatalf("select --clear = %d %q", code, out)
	}

	// set changes the tab it names, which comes forward too.
	if code, out, errOut := runCLI(app, "set", "wireframe", "on", "--folder", b); code != cli.ExitOK || !strings.HasPrefix(out, "wireframe on, outlines on, panels on, theme app, lang app") {
		t.Fatalf("set wireframe = %d %q %q", code, out, errOut)
	}
	if tb := shown.shown.GetUntracked(); tb.folder != b || !tb.e.Wireframe() {
		t.Fatalf("set left %s shown, wireframe %v", tb.folder, tb.e.Wireframe())
	}
	if code, _, errOut := runCLI(app, "set", "lang", "fr"); code != cli.ExitFailed || !strings.Contains(errOut, "the project has no messages to show designs in fr") {
		t.Fatalf("set lang fr = %d %q", code, errOut)
	}
	if code, out, _ := runCLI(app, "zoom", "in"); code != cli.ExitOK || out != "Scenra zoomed in.\n" {
		t.Fatalf("zoom in = %d %q", code, out)
	}
	if fronted(app) != front {
		t.Fatalf("the window came to the front %d times", fronted(app)-front)
	}
}

func TestTheCommandLineEdits(t *testing.T) {
	app := startApp(t, macOS)
	a, b := folder(t, "alpha"), folder(t, "beta")
	for _, dir := range []string{a, b} {
		if err := shown.openPath(filepath.Join(dir, "home.scenra")); err != nil {
			t.Fatal(err)
		}
	}
	app.WaitFor("design >> text:Welcome to beta", 5*time.Second)
	front := fronted(app)

	// What is written shows at once, in the tab of the file, which undo takes back.
	if code, out, errOut := feedCLI(app, "design\ntext \"Rewritten\"\n", "write", filepath.Join(a, "home.scenra")); code != cli.ExitOK || out != "Scenra wrote home.scenra and shows it.\nNo problems found.\n" {
		t.Fatalf("write = %d %q %q", code, out, errOut)
	}
	app.WaitFor("design >> text:Rewritten", 5*time.Second)
	if code, out, errOut := runCLI(app, "undo"); code != cli.ExitOK || !strings.Contains(out, "Scenra undid a change of home.scenra") {
		t.Fatalf("undo = %d %q %q", code, out, errOut)
	}
	app.WaitFor("design >> text:Welcome to alpha", 5*time.Second)
	if code, out, _ := runCLI(app, "tabs"); code != cli.ExitOK || !strings.Contains(out, a+"  home.scenra  (unsaved)") {
		t.Fatalf("tabs after undo = %q", out)
	}
	// Unsaved changes refuse a write, unless forced, which saves them first.
	if code, _, errOut := feedCLI(app, "design\n", "write", "home.scenra", "--folder", a); code != cli.ExitFailed || !strings.Contains(errOut, "home.scenra has changes the user has not saved") {
		t.Fatalf("write over unsaved changes = %d %q", code, errOut)
	}
	if code, out, errOut := feedCLI(app, "design\ntext \"New\"\n", "write", "views/new.scenra", "--folder", a, "--force"); code != cli.ExitOK || !strings.HasPrefix(out, "Scenra made views/new.scenra and shows it.\n") {
		t.Fatalf("write --force = %d %q %q", code, out, errOut)
	}
	app.WaitFor("design >> text:New", 5*time.Second)
	if data, _ := os.ReadFile(filepath.Join(a, "home.scenra")); !strings.Contains(string(data), "Welcome to alpha") {
		t.Fatalf("forcing saved %q", data)
	}
	if code, out, _ := runCLI(app, "save"); code != cli.ExitOK || out != "views/new.scenra has no unsaved changes.\n" {
		t.Fatalf("save = %d %q", code, out)
	}
	if code, _, errOut := runCLI(app, "redo"); code != cli.ExitFailed || !strings.Contains(errOut, "has no change to redo") {
		t.Fatalf("redo = %d %q", code, errOut)
	}
	for _, args := range [][]string{{"write"}, {"write", "a.scenra", "b.scenra"}, {"save", "x"}, {"undo", "x"}} {
		if code, _, _ := runCLI(app, args...); code != cli.ExitUsage {
			t.Fatalf("%v = %d", args, code)
		}
	}
	if fronted(app) != front {
		t.Fatalf("the window came to the front %d times", fronted(app)-front)
	}
}
