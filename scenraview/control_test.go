package scenraview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func controlSymlink(t *testing.T, target, link string) bool {
	t.Helper()
	err := os.Symlink(target, link)
	const privilegeNotHeld = syscall.Errno(1314)
	if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
		t.Log("Skipping symlink assertions because Windows denied symbolic link creation")
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

// await is what f returns, run on another goroutine while app runs.
func await[T any](app *nsgotest.App, f func() T) T {
	done := make(chan T, 1)
	go func() { done <- f() }()
	var v T
	app.WaitUntil(10*time.Second, func() bool {
		select {
		case v = <-done:
			return true
		default:
			return false
		}
	})
	return v
}

func TestControlNamesTheTab(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	outer := folderOfFiles(t, map[string]string{"home.scenra": "design\ntext \"Outer\"\n", "inner/home.scenra": "design\ntext \"Inner\"\n"})
	inner := filepath.Join(outer, "inner")
	var a, b *Editor
	var ctl *Control
	var handled []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		acx := cx.Child()
		acx.Run(func() { a = New(acx, Options{Folder: outer}); srv.Attach(a) })
		bcx := cx.Child()
		bcx.Run(func() { b = New(bcx, Options{Folder: inner}); srv.Attach(b) })
		ctl, err = srv.Control(cx, ControlOptions{
			Tools: []mcp.Tool{{Name: "echo", InputSchema: map[string]any{"type": "object"}}},
			Handle: func(name string, args json.RawMessage, done func(string, bool)) {
				handled = append(handled, name)
				done("echo "+string(args), false)
			},
			Shown: func() *Editor { return a },
		})
		if err != nil {
			t.Fatal(err)
		}
		return core.View{}
	})
	openPath(t, app, a, filepath.Join(outer, "home.scenra"))
	call := func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		type result struct {
			text   string
			failed bool
			err    error
		}
		r := await(app, func() result {
			text, failed, err := mcp.CallTool(context.Background(), ctl.Endpoint(), tool, args)
			return result{text, failed, err}
		})
		if r.err != nil {
			t.Fatalf("%s %v: %v", tool, args, r.err)
		}
		return r.text, r.failed
	}
	opened := func(dir string) string { return "The open folder is " + dir + ";" }
	type viewCase struct {
		args map[string]any
		want string
	}
	views := []viewCase{
		{map[string]any{}, opened(outer)},
		{map[string]any{"tab": b.ID()}, opened(inner)},
		{map[string]any{"tab": b.ID(), "folder": outer}, opened(inner)},
		{map[string]any{"path": filepath.Join(outer, "home.scenra"), "cwd": inner}, opened(outer)},
		{map[string]any{"cwd": filepath.Join(inner, "not", "made")}, opened(inner)},
		{map[string]any{"cwd": t.TempDir()}, opened(outer)},
	}
	link := filepath.Join(t.TempDir(), "link")
	linked := controlSymlink(t, outer, link)
	if linked {
		views = append(views,
			viewCase{map[string]any{"folder": link}, opened(outer)},
			viewCase{map[string]any{"path": filepath.Join(link, "inner", "home.scenra")}, opened(inner)},
		)
	}
	for _, c := range views {
		if out, failed := call(ToolView, c.args); failed || !strings.Contains(out, c.want) {
			t.Fatalf("get_view %v = %q, want %q", c.args, out, c.want)
		}
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"tab": "0000"}, "no Scenra tab 0000"},
		{map[string]any{"folder": t.TempDir()}, "no Scenra tab has"},
		{map[string]any{"path": filepath.Join(t.TempDir(), "x.scenra")}, "no Scenra tab has a folder holding"},
	} {
		if out, failed := call(ToolView, c.args); !failed || !strings.Contains(out, c.want) {
			t.Fatalf("get_view %v = %q, want a failure %q", c.args, out, c.want)
		}
	}
	root := outer
	if linked {
		root = link
	}
	if out, failed := call(ToolLayout, map[string]any{"tab": a.ID(), "path": filepath.Join(root, "home.scenra")}); !failed || !strings.Contains(out, "no workspace shows it") {
		t.Fatalf("get_layout of an absolute path = %q", out)
	}
	if out, failed := call(ToolLayout, map[string]any{"tab": a.ID(), "path": filepath.Join(t.TempDir(), "x.scenra")}); !failed || !strings.Contains(out, "is not in "+outer) {
		t.Fatalf("get_layout of a path outside = %q", out)
	}
	// The host's tools answer on the UI's goroutine; others are no tools.
	if out, failed := call("echo", map[string]any{"x": 1}); failed || out != `echo {"x":1}` || len(handled) != 1 {
		t.Fatalf("echo = %q, handled %v", out, handled)
	}
	if err := await(app, func() error {
		_, _, err := mcp.CallTool(context.Background(), ctl.Endpoint(), "nope", nil)
		return err
	}); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("an unknown tool = %v", err)
	}

	// The view tells of changes the user has not saved.
	if out, _ := call(ToolView, map[string]any{"notes": NotesNone}); strings.Contains(out, "without saving") {
		t.Fatalf("a saved file is told unsaved: %s", out)
	}
	app.Post(func() {
		f, _ := flowfile.Parse("design\ntext \"Edited\"\n")
		a.shown().change(f, "")
	})
	if out, _ := call(ToolView, map[string]any{"notes": NotesNone}); !strings.Contains(out, "The user changed home.scenra without saving it") {
		t.Fatalf("unsaved changes go untold: %s", out)
	}
}

func TestCallsEndWhenTheirTabCloses(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dir := folderOfFiles(t, map[string]string{"home.scenra": "design\n"})
	var ecx *core.Scope
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ecx = cx.Child()
		// Attach ties to the scope running, as an app's tabs attach their editors.
		ecx.Run(func() { e = New(ecx, Options{Folder: dir}); srv.Attach(e) })
		return core.View{}
	})
	at, _ := srv.editor(e.ID())
	if out, failed := answer(context.Background(), at, "nope", nil); !failed || !strings.Contains(out, "no tool nope") {
		t.Fatalf("an unknown tool = %q", out)
	}
	app.Post(ecx.Dispose)
	app.Settle()
	// The call posted to the scope gone would otherwise wait for its caller to give up.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	out, failed := answer(ctx, at, ToolView, json.RawMessage(`{}`))
	if !failed || !strings.Contains(out, "closed before it answered") || time.Since(start) > 5*time.Second {
		t.Fatalf("a call of a closed tab = %q after %s", out, time.Since(start))
	}
	if _, missing := srv.editor(at.e.ID()); !strings.Contains(missing, "is open") {
		t.Fatalf("a closed tab is still attached: %q", missing)
	}
}

func TestControlSteersTheEditor(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dir := folderOfFiles(t, map[string]string{
		"multi.scenra":         "design first\nbox\n  text \"One\"\n  text \"Uno\"\nend\ndesign second\ntext \"Two\"\n",
		"flows/pay.scenra":     "flow pay\nnode a \"A\"\nnode b \"B\"\na -> b\n\nflow refund\nnode c \"C\"\n",
		"flows/broken.scenra":  "flow\nnode a \"A\nnode b\n",
		"locales/en.yaml":      "hi: Hello\n",
		"locales/zh-Hans.yaml": "hi: Hi\n",
	})
	var e *Editor
	var ctl *Control
	var revealed []*Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Folder: dir})
		srv.Attach(e)
		ctl, err = srv.Control(cx, ControlOptions{Shown: func() *Editor { return e }, Reveal: func(r *Editor) { revealed = append(revealed, r) }})
		if err != nil {
			t.Fatal(err)
		}
		return core.View{}
	})
	app.WaitUntil(5*time.Second, func() bool { return len(e.assets.GetUntracked().languages()) == 2 })
	call := func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		type result struct {
			text   string
			failed bool
			err    error
		}
		r := await(app, func() result {
			text, failed, err := mcp.CallTool(context.Background(), ctl.Endpoint(), tool, args)
			return result{text, failed, err}
		})
		if r.err != nil {
			t.Fatalf("%s %v: %v", tool, args, r.err)
		}
		return r.text, r.failed
	}
	ok := func(tool string, args map[string]any, want string) {
		t.Helper()
		if out, failed := call(tool, args); failed || !strings.Contains(out, want) {
			t.Fatalf("%s %v = %q, want %q", tool, args, out, want)
		}
	}
	fails := func(tool string, args map[string]any, want string) {
		t.Helper()
		if out, failed := call(tool, args); !failed || !strings.Contains(out, want) {
			t.Fatalf("%s %v = %q, want a failure %q", tool, args, out, want)
		}
	}
	untracked := func(f func() string) string {
		var v string
		app.Post(func() { v = f() })
		app.Settle()
		return v
	}
	multi := filepath.Join(dir, "multi.scenra")

	// show opens a file and fits one of its designs, and the host reveals the tab it changed.
	ok(ToolShow, map[string]any{"path": "multi.scenra", "design": "second"}, "Scenra shows design second of multi.scenra.")
	if got := untracked(func() string { return e.shown().path + " " + e.focus.GetUntracked().id }); got != multi+" second" || len(revealed) != 1 || revealed[0] != e {
		t.Fatalf("show left %q, revealed %v", got, revealed)
	}
	ok(ToolShow, map[string]any{"path": multi}, "Scenra shows multi.scenra whole.")
	fails(ToolShow, map[string]any{"design": "third"}, "multi.scenra has no design third; it holds first, second")
	fails(ToolShow, map[string]any{"path": "nope.scenra"}, "there is no nope.scenra in "+dir)
	fails(ToolShow, map[string]any{"path": "../x.scenra"}, "is not in "+dir)
	fails(ToolShow, map[string]any{"path": "locales/en.yaml"}, "locales/en.yaml is not a Scenra file")
	if len(revealed) != 2 {
		t.Fatalf("failed calls revealed the tab: %d", len(revealed))
	}
	// A file that never parsed shows whole, as the sidebar shows it, so its user can have it fixed; it has no design to fit.
	ok(ToolShow, map[string]any{"path": "flows/broken.scenra"}, "Scenra shows flows/broken.scenra whole.")
	fails(ToolShow, map[string]any{"design": "first"}, "broken.scenra has never parsed")
	fails(ToolShow, map[string]any{"path": "multi.scenra", "design": "third"}, "multi.scenra has no design third")
	if len(revealed) != 4 {
		t.Fatalf("showing a file but not its design revealed the tab %d times, not 4", len(revealed))
	}

	// select checks the element or node is there, keeping the selection when it is not.
	fails(ToolSelect, map[string]any{"element": "0.1"}, "multi.scenra holds several designs, first, second; name one")
	ok(ToolSelect, map[string]any{"element": "0.1", "design": "first"}, "Element 0.1 of design first in multi.scenra is selected.")
	fails(ToolSelect, map[string]any{"element": "0.7", "design": "first"}, "design first has no element 0.7")
	fails(ToolSelect, map[string]any{"node": "a"}, "holds designs, whose elements are selected rather than nodes")
	if got := untracked(func() string { return e.shown().element.GetUntracked() }); got != "0/0.1" {
		t.Fatalf("the selection is %q", got)
	}
	fails(ToolSelect, map[string]any{"element": "0", "node": "a"}, "select takes one of element, node or clear")
	ok(ToolSelect, map[string]any{"path": "flows/pay.scenra", "design": "pay", "node": "b"}, "Node b of flow pay in flows/pay.scenra is selected.")
	fails(ToolSelect, map[string]any{"design": "refund", "node": "a"}, "flow refund has no node a")
	if got := untracked(func() string { return e.shown().selected.GetUntracked() }); got != "0/b" {
		t.Fatalf("the node selected is %q", got)
	}
	if out, _ := call(ToolView, map[string]any{"notes": NotesNone}); !strings.Contains(out, `The user has selected node "b" of flow pay.`) {
		t.Fatalf("the view tells no selection: %s", out)
	}
	ok(ToolSelect, map[string]any{"clear": true}, "Nothing is selected in flows/pay.scenra.")
	if got := untracked(func() string { return e.shown().selected.GetUntracked() }); got != "" {
		t.Fatalf("clear left %q selected", got)
	}

	// set_view changes what it names and tells every setting.
	ok(ToolSetView, map[string]any{"wireframe": true, "outlines": false, "panels": false, "theme": "dark", "lang": "zh-Hans"}, "wireframe on, outlines off, panels off, theme dark, lang zh-Hans")
	if got := untracked(func() string {
		return fmt.Sprintf("%v %v %v %v %s", e.Wireframe(), e.OutlinesHidden(), e.PanelsHidden(), e.DesignTheme() == core.AppearanceDark, e.DesignLocale())
	}); got != "true true true true zh-Hans" {
		t.Fatalf("set_view left %s", got)
	}
	ok(ToolSetView, map[string]any{"panels": true, "theme": ThemeApp, "lang": LangApp}, "wireframe on, outlines off, panels on, theme app, lang app")
	fails(ToolSetView, map[string]any{"lang": "fr"}, "the project has no messages in fr; it has them in en, zh-Hans")
	fails(ToolSetView, map[string]any{"theme": "blue"}, "theme takes light, dark or app, not blue")
	fails(ToolSetView, map[string]any{}, "set_view takes wireframe, outlines, panels, theme or lang")

	// The app's tests see the camera move, as this editor draws nowhere.
	ok(ToolZoom, map[string]any{"to": ZoomIn}, "Scenra zoomed in.")
	fails(ToolZoom, map[string]any{"to": "sideways"}, "zoom takes to: in, out, fit, actual")

	// Agents get none of these tools.
	for _, tool := range tools() {
		if slices.Contains([]string{ToolShow, ToolSelect, ToolSetView, ToolZoom}, tool.Name) {
			t.Fatalf("agents get %s", tool.Name)
		}
	}
	at, _ := srv.editor(e.ID())
	if out, failed := answer(context.Background(), at, ToolShow, json.RawMessage(`{}`)); !failed || !strings.Contains(out, "no tool show") {
		t.Fatalf("the agents' server answers show: %q", out)
	}
}

func TestTheControlZoomsTheCanvas(t *testing.T) {
	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "home.scenra", "design height=1600\ntext \"Tall\"\n"))
	app.WaitFor("design >> text:Tall", time.Second)
	waitComposer(app)
	app.Settle()
	zoom := func() float64 { _, _, z := e.designCanvas.state.Camera(); return z }
	steer := func(to string) {
		t.Helper()
		var err error
		app.Post(func() { _, err = e.steer(ToolZoom, steering{To: to}) })
		app.Settle()
		if err != nil {
			t.Fatal(err)
		}
	}
	steer(ZoomActual)
	if z := zoom(); z != 1 {
		t.Fatalf("the actual size is at %v", z)
	}
	steer(ZoomIn)
	if z := zoom(); z <= 1 {
		t.Fatalf("zooming in went to %v", z)
	}
	steer(ZoomFit)
	fit := zoom()
	steer(ZoomOut)
	if z := zoom(); z >= fit {
		t.Fatalf("zooming out of %v went to %v", fit, z)
	}
}

func TestControlWritesAndEdits(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dir := folderOfFiles(t, map[string]string{"home.scenra": "design\ntext \"One\"\n", "notes.txt": "x"})
	outside := t.TempDir()
	var e *Editor
	var ctl *Control
	revealed := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Folder: dir})
		srv.Attach(e)
		ctl, err = srv.Control(cx, ControlOptions{Shown: func() *Editor { return e }, Reveal: func(*Editor) { revealed++ }})
		if err != nil {
			t.Fatal(err)
		}
		return core.View{}
	})
	home := filepath.Join(dir, "home.scenra")
	openPath(t, app, e, home)
	call := func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		type result struct {
			text   string
			failed bool
			err    error
		}
		r := await(app, func() result {
			text, failed, err := mcp.CallTool(context.Background(), ctl.Endpoint(), tool, args)
			return result{text, failed, err}
		})
		if r.err != nil {
			t.Fatalf("%s %v: %v", tool, args, r.err)
		}
		return r.text, r.failed
	}
	ok := func(tool string, args map[string]any, want ...string) {
		t.Helper()
		out, failed := call(tool, args)
		for _, w := range want {
			if failed || !strings.Contains(out, w) {
				t.Fatalf("%s %v = %q, want %q", tool, args, out, w)
			}
		}
	}
	fails := func(tool string, args map[string]any, want string) {
		t.Helper()
		if out, failed := call(tool, args); !failed || !strings.Contains(out, want) {
			t.Fatalf("%s %v = %q, want a failure %q", tool, args, out, want)
		}
	}
	untracked := func(f func() string) string {
		var v string
		app.Post(func() { v = f() })
		app.Settle()
		return v
	}
	shownText := func() string {
		return untracked(func() string { d := e.shown(); return d.path + " " + d.doc.GetUntracked().Format() })
	}
	disk := func(path string) string { data, _ := os.ReadFile(path); return string(data) }

	// The file shown takes what is written at once, as a change undo reverts, and the file keeps it as written.
	two := "design\n# kept as written\ntext \"Two\"\n"
	ok(ToolWrite, map[string]any{"path": "home.scenra", "content": two}, "Scenra wrote home.scenra and shows it.\nNo problems found.")
	if got := shownText(); !strings.Contains(got, `"Two"`) || disk(home) != two || revealed != 1 {
		t.Fatalf("after writing it shows %q, the file holds %q, revealed %d", got, disk(home), revealed)
	}
	ok(ToolEdit, map[string]any{"action": EditUndo}, "Scenra undid a change of home.scenra")
	if got := shownText(); !strings.Contains(got, `"One"`) || untracked(func() string { return fmt.Sprint(e.Edited()) }) != "true" {
		t.Fatalf("undo left %q", got)
	}
	// Changes the user has not saved refuse a write, which forcing saves first.
	fails(ToolWrite, map[string]any{"path": "home.scenra", "content": two}, "home.scenra has changes the user has not saved")
	if disk(home) != two {
		t.Fatal("a refused write wrote")
	}
	ok(ToolEdit, map[string]any{"action": EditRedo}, "Scenra redid a change of home.scenra")
	fails(ToolEdit, map[string]any{"action": EditRedo}, "home.scenra has no change to redo")
	ok(ToolEdit, map[string]any{"action": EditSave}, "Scenra saved home.scenra.")
	ok(ToolEdit, map[string]any{"action": EditSave}, "home.scenra has no unsaved changes.")
	// A link to the file shown writes the file shown, keeping the link.
	alias := filepath.Join(dir, "alias.scenra")
	if controlSymlink(t, "home.scenra", alias) {
		ok(ToolWrite, map[string]any{"path": "alias.scenra", "content": "design\ntext \"Linked\"\n"}, "Scenra wrote home.scenra and shows it.")
		if info, err := os.Lstat(alias); err != nil || info.Mode()&os.ModeSymlink == 0 || !strings.Contains(disk(home), `"Linked"`) || !strings.Contains(shownText(), `"Linked"`) {
			t.Fatalf("writing through a link left the file %q and shows %q (%v)", disk(home), shownText(), err)
		}
	}
	fails(ToolEdit, map[string]any{"action": "print"}, "edit takes action: save, undo, redo")
	app.Post(func() {
		f, _ := flowfile.Parse("design\ntext \"Three\"\n")
		e.shown().change(f, "")
	})
	app.Settle()
	// A new file shows at once, and its problems answer, the layout's left out as nothing lays this editor out.
	ok(ToolWrite, map[string]any{"path": filepath.Join(dir, "views", "bad.scenra"), "content": "design\ntext \"x\" class=\"bg-nope\"\n", "force": true},
		"Scenra made views/bad.scenra and shows it.", "bg-nope")
	if !strings.Contains(disk(home), `"Three"`) {
		t.Fatalf("forcing saved nothing: %q", disk(home))
	}
	if got := shownText(); !strings.HasPrefix(got, filepath.Join(dir, "views", "bad.scenra")+" ") {
		t.Fatalf("the new file shows not: %q", got)
	}
	if info, err := os.Stat(filepath.Join(dir, "views", "bad.scenra")); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Fatalf("the new file's permissions are %v", info.Mode().Perm())
	}
	// A file in a folder the sidebar does not list is made, not shown.
	ok(ToolWrite, map[string]any{"path": "flows/old/a.scenra", "content": "design\n"}, "Scenra made flows/old/a.scenra.\n", "Files in folders, which the editor does not show")
	// One of a project nested in the one shown tells that project's problems.
	ok(ToolWrite, map[string]any{"path": "drafts/a.scenra", "content": "design\n"}, "Scenra made drafts/a.scenra.\n", "is a.scenra of the project in "+filepath.Join(dir, "drafts"), "No problems found.")

	// Nothing is written outside the project, through a link neither, nor what does not parse or is no Scenra file.
	fails(ToolWrite, map[string]any{"path": "../x.scenra", "content": "design\n"}, "is not a path in "+dir)
	fails(ToolWrite, map[string]any{"tab": e.ID(), "path": filepath.Join(outside, "x.scenra"), "content": "design\n"}, "is not in "+dir)
	if controlSymlink(t, outside, filepath.Join(dir, "out")) {
		fails(ToolWrite, map[string]any{"path": "out/x.scenra", "content": "design\n"}, "out/x.scenra leads out of "+dir+" through a link")
	}
	fails(ToolWrite, map[string]any{"path": "notes.txt", "content": "design\n"}, "notes.txt is not a Scenra file")
	fails(ToolWrite, map[string]any{"path": "home.scenra", "content": "design\ntext \"open\n"}, "home.scenra was not written, as what it was given does not parse")
	fails(ToolWrite, map[string]any{"path": "home.scenra"}, "write_file takes path and content")
	if _, err := os.Stat(filepath.Join(outside, "x.scenra")); err == nil || !strings.Contains(disk(home), `"Three"`) {
		t.Fatal("a refused write wrote")
	}

	// Agents get none of these tools.
	for _, tool := range tools() {
		if tool.Name == ToolWrite || tool.Name == ToolEdit {
			t.Fatalf("agents get %s", tool.Name)
		}
	}
}

func TestWritingWaitsForTheAgent(t *testing.T) {
	app, e, d := startAssistant(t)
	dir := folderOfFiles(t, map[string]string{"home.scenra": "design\ntext \"One\"\n"})
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	waitComposer(app)
	hold := make(chan struct{})
	d.script(reply{hold: hold, text: "Done."})
	send(app, "Wait")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })
	write := func(force bool) error {
		var err error
		app.Post(func() { _, _, err = e.writeAsked("home.scenra", "design\ntext \"Two\"\n", force) })
		app.Settle()
		return err
	}
	if err := write(false); err == nil || !strings.Contains(err.Error(), "an agent is at work in the folder") {
		t.Fatalf("a write while the agent works = %v", err)
	}
	var undone error
	app.Post(func() { _, undone = e.edit(EditUndo) })
	app.Settle()
	if undone == nil || !strings.Contains(undone.Error(), "an agent is at work in the folder; undo waits") {
		t.Fatalf("undo while the agent works = %v", undone)
	}
	if err := write(true); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("design >> text:Two", 5*time.Second)
	close(hold)
	app.WaitFor("text:Done.", 5*time.Second)
}
