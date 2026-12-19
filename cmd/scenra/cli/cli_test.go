package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"

	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// sessionsIn points Dir at a folder of the test's and returns it, and fails starting the app, as tests start none.
func sessionsIn(t *testing.T) string {
	dir := filepath.Join(t.TempDir(), "control")
	old, launch, running := Dir, LaunchApp, AppRunning
	Dir = func() (string, error) { return dir, nil }
	LaunchApp = func(bool) error { return errors.New("tests start no app") }
	AppRunning = func() bool { return false }
	t.Cleanup(func() { Dir, LaunchApp, AppRunning = old, launch, running })
	return dir
}

// app publishes a control server whose tools call answers, standing in for the running app, and returns what it was called with.
func app(t *testing.T, call func(ctx context.Context, name string, args json.RawMessage) (string, bool)) *[]map[string]any {
	var calls []map[string]any
	var tools []mcp.Tool
	for _, name := range []string{ToolTabs, ToolOpen, ToolHome, scenraview.ToolView, scenraview.ToolLayout, scenraview.ToolImage, scenraview.ToolWrite, scenraview.ToolEdit} {
		tools = append(tools, mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}})
	}
	srv, err := mcp.Listen(mcp.Options{Name: "fake", Tools: tools, Call: func(ctx context.Context, name string, args json.RawMessage) (string, bool) {
		var a map[string]any
		json.Unmarshal(args, &a)
		a["tool"] = name
		calls = append(calls, a)
		return call(ctx, name, args)
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	m := srv.Agent()
	remove, err := Publish(Session{PID: os.Getpid(), URL: m.URL, Token: strings.TrimPrefix(m.Headers["Authorization"], "Bearer "), Development: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	return &calls
}

// runCLI runs the command line with args and returns its exit code and what it wrote.
func runCLI(args ...string) (int, string, string) { return feedCLI("", args...) }

// feedCLI is runCLI reading in on standard input.
func feedCLI(in string, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Run(args, strings.NewReader(in), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestPublishWritesForTheUserAlone(t *testing.T) {
	dir := sessionsIn(t)
	remove, err := Publish(Session{PID: os.Getpid(), URL: "http://127.0.0.1:1/mcp", Token: "secret", Development: true})
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), strconv.Itoa(os.Getpid())+"-") || filepath.Ext(entries[0].Name()) != ".json" {
		t.Fatalf("published %v", entries)
	}
	path := filepath.Join(dir, entries[0].Name())
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
			t.Fatalf("the folder's mode is %v", info.Mode().Perm())
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Fatalf("the file's mode is %v", info.Mode().Perm())
		}
	}
	var s Session
	data, _ := os.ReadFile(path)
	if json.Unmarshal(data, &s) != nil || s.Token != "secret" || s.PID != os.Getpid() || !s.Development {
		t.Fatalf("published %s", data)
	}
	remove()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left %v", entries)
	}
}

func TestNoAppIsUnreachable(t *testing.T) {
	dir := sessionsIn(t)
	if code, _, errOut := runCLI("view"); code != ExitUnreachable || !strings.Contains(errOut, "Scenra is not running, and did not start: tests start no app") {
		t.Fatalf("view without sessions = %d %q", code, errOut)
	}
	// A session whose process is gone goes; one whose server does not answer stays, as its app may be starting or closing.
	os.MkdirAll(dir, 0o700)
	gone := filepath.Join(dir, "gone.json")
	os.WriteFile(gone, []byte(`{"pid":2147483646,"url":"http://127.0.0.1:1/mcp","token":"x"}`), 0o600)
	quiet := filepath.Join(dir, "quiet.json")
	os.WriteFile(quiet, []byte(`{"pid":`+strconv.Itoa(os.Getpid())+`,"url":"http://127.0.0.1:1/mcp","token":"x"}`), 0o600)
	if code, out, _ := runCLI("tabs", "--json", "--no-launch"); code != ExitUnreachable || !strings.Contains(out, "Scenra is not running, or did not answer") {
		t.Fatalf("tabs of no app answering = %d %q", code, out)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatal("the session of a process gone stays")
	}
	if _, err := os.Stat(quiet); err != nil {
		t.Fatal("the session of a live process went")
	}
}

func TestTheCommandsCallTheApp(t *testing.T) {
	sessionsIn(t)
	wd, _ := os.Getwd()
	png := filepath.Join(t.TempDir(), "rendered.png")
	os.WriteFile(png, []byte("png"), 0o600)
	calls := app(t, func(_ context.Context, name string, args json.RawMessage) (string, bool) {
		switch name {
		case ToolTabs:
			return `[{"id":"1a2b3c4d","folder":"/p/alpha","file":"/p/alpha/home.scenra","shown":true,"unsaved":true},{"id":"5e6f7a8b","folder":"/p/beta","working":true}]`, false
		case scenraview.ToolImage:
			return "Rendered home.scenra (10×10 points) to " + png + ". Read this PNG file to inspect it.", false
		case scenraview.ToolLayout:
			return "error: no such design", true
		}
		return "The open folder is /p/alpha; the paths below are relative to it.\n", false
	})
	if code, out, _ := runCLI("tabs"); code != ExitOK || out != "* 1a2b3c4d  /p/alpha  home.scenra  (unsaved)\n  5e6f7a8b  /p/beta  (agent working)\n" {
		t.Fatalf("tabs = %d %q", code, out)
	}
	var tabs []Tab
	if code, out, _ := runCLI("tabs", "--json"); code != ExitOK || json.Unmarshal([]byte(out), &tabs) != nil || len(tabs) != 2 || !tabs[1].Working {
		t.Fatalf("tabs --json = %d %q", code, out)
	}
	if code, out, _ := runCLI("view", "--notes", "none", "--folder", "."); code != ExitOK || !strings.HasPrefix(out, "The open folder is /p/alpha") {
		t.Fatalf("view = %d %q", code, out)
	}
	if c := (*calls)[len(*calls)-1]; c["notes"] != "none" || c["folder"] != wd || c["cwd"] != wd {
		t.Fatalf("view called with %v", c)
	}
	// A file there names its tab by its absolute path; one that is not is relative to the tab's project.
	if code, _, errOut := runCLI("layout", "cli.go", "--design", "login", "--depth", "0", "--tab", "1a2b3c4d"); code != ExitFailed || errOut != "error: no such design\n" {
		t.Fatalf("layout = %d %q", code, errOut)
	}
	if c := (*calls)[len(*calls)-1]; c["path"] != filepath.Join(wd, "cli.go") || c["design"] != "login" || c["depth"] != float64(0) || c["tab"] != "1a2b3c4d" {
		t.Fatalf("layout called with %v", c)
	}
	if code, out, _ := runCLI("layout", "views/home.scenra", "--json"); code != ExitFailed || !strings.Contains(out, `"error": "error: no such design"`) {
		t.Fatalf("layout --json = %d %q", code, out)
	}
	if c := (*calls)[len(*calls)-1]; c["path"] != "views/home.scenra" || c["depth"] != nil || c["design"] != nil {
		t.Fatalf("layout called with %v", c)
	}
	// An image goes where -o says, and the app's copy goes.
	out := filepath.Join(t.TempDir(), "out.png")
	var image struct{ Path string }
	if code, text, _ := runCLI("image", "home.scenra", "-o", out, "--json"); code != ExitOK || json.Unmarshal([]byte(text), &image) != nil || image.Path != out {
		t.Fatalf("image = %d %q", code, text)
	}
	if data, _ := os.ReadFile(out); string(data) != "png" {
		t.Fatalf("wrote %q", data)
	}
	if _, err := os.Stat(png); !os.IsNotExist(err) {
		t.Fatal("the app's copy stays")
	}
}

func TestSlowAppsTimeOut(t *testing.T) {
	sessionsIn(t)
	app(t, func(ctx context.Context, _ string, _ json.RawMessage) (string, bool) {
		<-ctx.Done()
		return "", true
	})
	start := time.Now()
	if code, _, errOut := runCLI("view", "--timeout", "100ms"); code != ExitTimeout || !strings.Contains(errOut, "did not answer within 100ms") || time.Since(start) > 5*time.Second {
		t.Fatalf("view of a slow app = %d %q", code, errOut)
	}
}

func TestCheckNeedsNoApp(t *testing.T) {
	sessionsIn(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "good.scenra"), []byte("design\ntext \"Hi\"\n"), 0o644)
	if code, out, _ := runCLI("check", dir); code != ExitOK || !strings.Contains(out, "No problems found.") {
		t.Fatalf("check of a good folder = %d %q", code, out)
	}
	os.WriteFile(filepath.Join(dir, "bad.scenra"), []byte("design\ntext \"x\" class=\"bg-nope\"\n"), 0o644)
	if code, out, _ := runCLI("check", filepath.Join(dir, "bad.scenra")); code != ExitFailed || !strings.Contains(out, "bg-nope") {
		t.Fatalf("check of a bad file = %d %q", code, out)
	}
	var results []struct {
		Path     string
		Problems bool
		Error    string
	}
	if code, out, _ := runCLI("check", "--json", filepath.Join(dir, "good.scenra"), filepath.Join(dir, "gone")); code != ExitFailed || json.Unmarshal([]byte(out), &results) != nil ||
		len(results) != 2 || results[0].Problems || results[1].Error == "" {
		t.Fatalf("check --json = %d %q", code, out)
	}
}

func TestCheckReports3DModelProblems(t *testing.T) {
	sessionsIn(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "home.scenra"), []byte("design\nmodel \"Mug\" src=assets/mug.cad.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "mug.cad.yaml"), []byte("version: 1\nbadKey: 1\nparts:\n  - name: cup\n    primitive: box\n    size: [1, 1, 1]\n"), 0o644)
	code, out, _ := runCLI("check", dir)
	if code != ExitFailed || !strings.Contains(out, "assets/mug.cad.yaml:2:") || strings.Contains(out, "kiln spec") {
		t.Fatalf("check of broken model = %d\n%s", code, out)
	}
	os.WriteFile(filepath.Join(dir, "assets", "mug.cad.yaml"), []byte("version: 1\nparts:\n  - name: cup\n    primitive: box\n    size: [1, 1, 1]\n"), 0o644)
	if code, out, _ := runCLI("check", dir); code != ExitOK || !strings.Contains(out, "No problems found.") {
		t.Fatalf("check of fixed model = %d\n%s", code, out)
	}
}

func TestUsage(t *testing.T) {
	sessionsIn(t)
	if _, ok := Main([]string{"/some/folder"}); ok {
		t.Fatal("a path is taken for a command")
	}
	if _, ok := Main(nil); ok {
		t.Fatal("no arguments are taken for a command")
	}
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"help"}, ExitOK, "scenra <command>"},
		{[]string{"help", "layout"}, ExitOK, "-depth"},
		{[]string{"view", "-h"}, ExitOK, ""},
		{[]string{"nope"}, ExitUsage, "no command nope"},
		{[]string{"view", "extra"}, ExitUsage, "takes no arguments"},
		{[]string{"layout"}, ExitUsage, "takes one FILE"},
		{[]string{"view", "--nope"}, ExitUsage, "flag provided but not defined"},
		{[]string{"check"}, ExitUsage, "takes a folder or file"},
		{[]string{"open"}, ExitUsage, "takes one folder or FILE"},
		{[]string{"home", "x"}, ExitUsage, "takes no arguments"},
		// Only commands about a tab take one.
		{[]string{"open", ".", "--tab", "1a2b3c4d"}, ExitUsage, "flag provided but not defined: -tab"},
	} {
		code, out, errOut := runCLI(c.args...)
		if code != c.code || !strings.Contains(out+errOut, c.want) {
			t.Fatalf("%v = %d %q %q", c.args, code, out, errOut)
		}
	}
}

func TestOpenAndHome(t *testing.T) {
	sessionsIn(t)
	wd, _ := os.Getwd()
	calls := app(t, func(_ context.Context, name string, args json.RawMessage) (string, bool) {
		var a struct{ Path string }
		json.Unmarshal(args, &a)
		switch {
		case name == ToolHome:
			return "Scenra shows its home page.", false
		case strings.HasSuffix(a.Path, "gone"):
			return "error: " + a.Path + " does not exist", true
		}
		data, _ := json.Marshal(Tab{ID: "1a2b3c4d", Folder: a.Path, File: filepath.Join(a.Path, "home.scenra"), Shown: true})
		return string(data), false
	})
	// The app takes the path whole, and brings the window to the front unless told not to.
	if code, out, _ := runCLI("open", "."); code != ExitOK || out != "* 1a2b3c4d  "+wd+"  home.scenra\n" {
		t.Fatalf("open = %d %q", code, out)
	}
	if c := (*calls)[len(*calls)-1]; c["tool"] != ToolOpen || c["path"] != wd || c["focus"] != true || c["tab"] != nil {
		t.Fatalf("open called with %v", c)
	}
	var tab Tab
	if code, out, _ := runCLI("open", "--no-focus", "--json", "."); code != ExitOK || json.Unmarshal([]byte(out), &tab) != nil || tab.Folder != wd {
		t.Fatalf("open --json = %d %q", code, out)
	}
	if c := (*calls)[len(*calls)-1]; c["focus"] != false {
		t.Fatalf("open --no-focus called with %v", c)
	}
	if code, _, errOut := runCLI("open", "gone"); code != ExitFailed || errOut != "error: "+filepath.Join(wd, "gone")+" does not exist\n" {
		t.Fatalf("open of nothing = %d %q", code, errOut)
	}
	if code, out, _ := runCLI("home"); code != ExitOK || out != "Scenra shows its home page.\n" {
		t.Fatalf("home = %d %q", code, out)
	}
}

func TestCommandsStartTheApp(t *testing.T) {
	sessionsIn(t)
	folder := filepath.Join(t.TempDir(), "alpha")
	old := launchWait
	t.Cleanup(func() { launchWait = old })
	var focused []bool
	started := make(chan *[]map[string]any, 1)
	LaunchApp = func(focus bool) error {
		focused = append(focused, focus)
		// The app publishes its session a while after it starts.
		go func() {
			time.Sleep(300 * time.Millisecond)
			started <- app(t, func(context.Context, string, json.RawMessage) (string, bool) {
				tab, _ := json.Marshal(Tab{ID: "1a2b3c4d", Folder: folder, Shown: true})
				return string(tab), false
			})
		}()
		return nil
	}
	if code, out, errOut := runCLI("open", folder); code != ExitOK || !strings.Contains(out, "1a2b3c4d") {
		t.Fatalf("open of no app = %d %q %q", code, out, errOut)
	}
	calls := <-started
	if len(*calls) != 1 || (*calls)[0]["path"] != folder {
		t.Fatalf("the app started was called with %v", *calls)
	}
	// It runs now, so nothing starts again; only open starts it in front.
	if code, _, _ := runCLI("open", "--no-focus", folder); code != ExitOK || len(focused) != 1 || !focused[0] {
		t.Fatalf("started %v", focused)
	}

	sessionsIn(t)
	launchWait = 300 * time.Millisecond
	launched := 0
	LaunchApp = func(focus bool) error {
		launched++
		if focus {
			t.Error("home started the app in front")
		}
		return nil
	}
	if code, _, errOut := runCLI("home"); code != ExitUnreachable || errOut != "scenra: Scenra did not start within 300ms\n" || launched != 1 {
		t.Fatalf("home of an app not starting = %d %q", code, errOut)
	}
	if code, _, _ := runCLI("home", "--no-launch"); code != ExitUnreachable || launched != 1 {
		t.Fatalf("home --no-launch started the app")
	}

	// A copy running that publishes no session, as one before the command line, is waited for, never joined by another.
	AppRunning = func() bool { return true }
	if code, _, errOut := runCLI("home"); code != ExitUnreachable || launched != 1 || !strings.Contains(errOut, "does not answer the command line") {
		t.Fatalf("home beside a copy not answering = %d %q, started %d times", code, errOut, launched)
	}
	// One still starting answers once it publishes its session.
	go func() {
		time.Sleep(100 * time.Millisecond)
		app(t, func(context.Context, string, json.RawMessage) (string, bool) { return "home", false })
	}()
	if code, out, errOut := runCLI("home"); code != ExitOK || launched != 1 {
		t.Fatalf("home beside a copy starting = %d %q %q, started %d times", code, out, errOut, launched)
	}
}

func TestLaunchFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "home.scenra")
	os.WriteFile(file, nil, 0o644)
	if got := LaunchFiles([]string{dir, file, filepath.Join(dir, "gone"), "-flag"}); len(got) != 2 || got[0] != dir || got[1] != file {
		t.Fatalf("launch files %v", got)
	}
	if got := LaunchFiles([]string{"open", dir}); got != nil {
		t.Fatalf("a command opens %v", got)
	}
}

func TestHandOff(t *testing.T) {
	sessionsIn(t)
	const id = "me.oneo.nsgo-scenra"
	var opened [][]string
	old := runOpen
	runOpen = func(args ...string) error { opened = append(opened, args); return nil }
	t.Cleanup(func() { runOpen = old })
	bundle := "/Applications/Scenra.app/Contents/MacOS/Scenra"
	dir := t.TempDir()
	// Nothing runs to hand to.
	if handOff(nil, "darwin", id, false, 4242, bundle) {
		t.Fatal("handed off to no app")
	}
	calls := app(t, func(context.Context, string, json.RawMessage) (string, bool) { return "[]", false })
	// Only an installed build answering takes it, and app() publishes a development one.
	if handOff(nil, "darwin", id, false, 4242, bundle) || len(*calls) != 0 {
		t.Fatal("handed off to a development build")
	}
	srv, err := mcp.Listen(mcp.Options{Name: "fake", Tools: []mcp.Tool{{Name: ToolTabs, InputSchema: map[string]any{"type": "object"}}},
		Call: func(context.Context, string, json.RawMessage) (string, bool) { return "[]", false }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	m := srv.Agent()
	remove, err := Publish(Session{PID: os.Getpid(), URL: m.URL, Token: strings.TrimPrefix(m.Headers["Authorization"], "Bearer ")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	for _, c := range []struct {
		goos string
		dev  bool
		ppid int
		exe  string
	}{
		{"linux", false, 4242, bundle},
		{"darwin", true, 4242, bundle},
		{"darwin", false, 1, bundle},
		{"darwin", false, 4242, "/usr/local/bin/scenra"},
	} {
		if handOff(nil, c.goos, id, c.dev, c.ppid, c.exe) {
			t.Fatalf("%+v handed off", c)
		}
	}
	if !handOff([]string{dir, "-x"}, "darwin", id, false, 4242, bundle) || len(opened) != 1 || strings.Join(opened[0], " ") != "-b "+id+" "+dir {
		t.Fatalf("handed off with %v", opened)
	}
}

func TestWriteAndEdit(t *testing.T) {
	sessionsIn(t)
	wd, _ := os.Getwd()
	calls := app(t, func(_ context.Context, name string, args json.RawMessage) (string, bool) {
		var a struct{ Path, Action string }
		json.Unmarshal(args, &a)
		switch {
		case name == scenraview.ToolEdit:
			return "Scenra saved home.scenra.", false
		case strings.Contains(a.Path, "unsaved"):
			return "error: home.scenra has changes the user has not saved", true
		}
		return "Scenra wrote " + a.Path + ".\nNo problems found.\n", false
	})
	last := func() map[string]any { return (*calls)[len(*calls)-1] }
	// A file goes whole to the app, with its path from the working directory when its folder is there.
	if code, out, _ := feedCLI("design\n", "write", "new.scenra"); code != ExitOK || out != "Scenra wrote "+filepath.Join(wd, "new.scenra")+".\nNo problems found.\n" {
		t.Fatalf("write = %d %q", code, out)
	}
	if c := last(); c["tool"] != scenraview.ToolWrite || c["content"] != "design\n" || c["force"] != nil || c["cwd"] != wd {
		t.Fatalf("write called with %v", c)
	}
	// Else, or when the flags name the tab, the path is the project's.
	feedCLI("design\n", "write", "views/new.scenra")
	if c := last(); c["path"] != "views/new.scenra" {
		t.Fatalf("write of a folder not here called with %v", c)
	}
	feedCLI("design\n", "write", "new.scenra", "--tab", "1a2b3c4d", "--force")
	if c := last(); c["path"] != "new.scenra" || c["tab"] != "1a2b3c4d" || c["force"] != true {
		t.Fatalf("write --tab --force called with %v", c)
	}
	// Even a file there is here.
	feedCLI("design\n", "write", "cli_test.go", "--folder", wd)
	if c := last(); c["path"] != "cli_test.go" {
		t.Fatalf("write --folder of a file here called with %v", c)
	}
	// An empty file is written too, as content.
	feedCLI("", "write", "empty.scenra")
	if c := last(); c["content"] != "" {
		t.Fatalf("write of nothing called with %v", c)
	}
	if code, _, errOut := feedCLI("design\n", "write", "unsaved.scenra"); code != ExitFailed || errOut != "error: home.scenra has changes the user has not saved\n" {
		t.Fatalf("a refused write = %d %q", code, errOut)
	}
	for _, action := range []string{scenraview.EditSave, scenraview.EditUndo, scenraview.EditRedo} {
		if code, out, _ := runCLI(action); code != ExitOK || out != "Scenra saved home.scenra.\n" || last()["action"] != action {
			t.Fatalf("%s = %d %q, called with %v", action, code, out, last())
		}
	}
	for _, args := range [][]string{{"write"}, {"save", "x"}, {"redo", "x"}} {
		if code, _, _ := runCLI(args...); code != ExitUsage {
			t.Fatalf("%v = %d", args, code)
		}
	}
}
