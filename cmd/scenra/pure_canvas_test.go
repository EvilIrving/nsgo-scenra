package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/cli"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

func controlEndpoint(t *testing.T, app *nsgotest.App) agent.MCPServer {
	t.Helper()
	dir, err := cli.Dir()
	if err != nil {
		t.Fatal(err)
	}
	var path string
	app.WaitUntil(5*time.Second, func() bool {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			return false
		}
		path = filepath.Join(dir, entries[0].Name())
		return true
	})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s cli.Session
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return agent.MCPServer{
		Name:    scenraview.ControlName,
		URL:     s.URL,
		Headers: map[string]string{"Authorization": "Bearer " + s.Token},
	}
}

func callControl(t *testing.T, app *nsgotest.App, ep agent.MCPServer, tool string, args any) (string, bool) {
	t.Helper()
	type result struct {
		text   string
		failed bool
		err    error
	}
	ch := make(chan result, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		text, failed, err := mcp.CallTool(ctx, ep, tool, args)
		ch <- result{text: text, failed: failed, err: err}
	}()
	var r result
	app.WaitUntil(10*time.Second, func() bool {
		select {
		case r = <-ch:
			return true
		default:
			return false
		}
	})
	if r.err != nil {
		t.Fatalf("CallTool(%s) error: %v", tool, r.err)
	}
	return r.text, r.failed
}

func TestNoAgentMode(t *testing.T) {
	origArgs := os.Args
	defer func() { os.Args = origArgs }()

	os.Args = []string{"scenra"}
	t.Setenv("SCENRA_NO_AGENT", "")
	if noAgentMode() {
		t.Fatal("noAgentMode() = true without env or flag")
	}

	t.Setenv("SCENRA_NO_AGENT", "1")
	if !noAgentMode() {
		t.Fatal("noAgentMode() = false with SCENRA_NO_AGENT=1")
	}

	t.Setenv("SCENRA_NO_AGENT", "0")
	if noAgentMode() {
		t.Fatal("noAgentMode() = true with SCENRA_NO_AGENT=0")
	}

	os.Args = []string{"scenra", "--no-agent"}
	if !noAgentMode() {
		t.Fatal("noAgentMode() = false with --no-agent")
	}
}

func TestPureCanvasControlAndCloseTab(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return rootWithOptions(cx, host.Options{}, true)
	}, nsgotest.Size(1280, 800), macOS)
	ep := controlEndpoint(t, app)

	// No tabs open initially; list_tabs returns [] and close_tab refuses.
	text, failed := callControl(t, app, ep, cli.ToolTabs, map[string]any{})
	var listed []cli.Tab
	if failed || json.Unmarshal([]byte(text), &listed) != nil || len(listed) != 0 {
		t.Fatalf("list_tabs = %q failed=%v", text, failed)
	}
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{}); !failed || !strings.HasPrefix(text, "error:") {
		t.Fatalf("close_tab with no tabs = %q failed=%v", text, failed)
	}

	// Settings dialog renders cleanly without built-in agents.
	app.Press("id:open-settings")
	app.WaitFor("id:settings", time.Second)
	app.Press("id:settings-nav-about")
	app.WaitFor("id:about-version", time.Second)
	app.Press("id:settings-close")
	app.WaitUntil(time.Second, func() bool { return !app.Exists("id:settings") })

	a := folder(t, "alpha")
	b := folder(t, "beta")
	nested := filepath.Join(a, "nested")
	if err := os.MkdirAll(filepath.Join(nested, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "home.scenra"), []byte("design\ntext \"Welcome to nested\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Open two folders via MCP control; no assistant composer renders.
	if text, failed = callControl(t, app, ep, cli.ToolOpen, map[string]any{"path": filepath.Join(a, "home.scenra"), "focus": false}); failed {
		t.Fatalf("open alpha failed: %s", text)
	}
	if text, failed = callControl(t, app, ep, cli.ToolOpen, map[string]any{"path": filepath.Join(b, "home.scenra"), "focus": false}); failed {
		t.Fatalf("open beta failed: %s", text)
	}
	app.WaitFor("design >> text:Welcome to beta", 5*time.Second)
	if app.Exists("id:composer") || app.Exists("id:assistant") {
		t.Fatal("assistant composer rendered in pure-canvas mode")
	}

	// get_view and write_file work via MCP control in pure-canvas mode.
	if text, failed = callControl(t, app, ep, scenraview.ToolView, map[string]any{"folder": a, "notes": scenraview.NotesNone}); failed || !strings.Contains(text, a) {
		t.Fatalf("get_view(alpha) = %q failed=%v", text, failed)
	}
	if text, failed = callControl(t, app, ep, scenraview.ToolWrite, map[string]any{
		"folder":  a,
		"path":    "home.scenra",
		"content": "design\ntext \"Updated alpha\"\n",
	}); failed {
		t.Fatalf("write_file(alpha) failed: %s", text)
	}
	app.WaitFor("design >> text:Updated alpha", 5*time.Second)
	if text, failed = callControl(t, app, ep, scenraview.ToolView, map[string]any{"folder": a, "notes": scenraview.NotesNone}); failed || !strings.Contains(text, "home.scenra") {
		t.Fatalf("get_view(alpha) after write = %q failed=%v", text, failed)
	}

	text, failed = callControl(t, app, ep, cli.ToolTabs, map[string]any{})
	if failed || json.Unmarshal([]byte(text), &listed) != nil || len(listed) != 2 {
		t.Fatalf("list_tabs = %q failed=%v", text, failed)
	}

	// Unknown tab / folder refuse with error.
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"tab": "no-such-tab"}); !failed || !strings.HasPrefix(text, "error:") {
		t.Fatalf("close_tab unknown tab = %q failed=%v", text, failed)
	}
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"folder": t.TempDir()}); !failed || !strings.HasPrefix(text, "error:") {
		t.Fatalf("close_tab unknown folder = %q failed=%v", text, failed)
	}

	// Close by tab ID and verify reopen history works.
	var closed cli.Tab
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"tab": listed[0].ID}); failed || json.Unmarshal([]byte(text), &closed) != nil || closed.Folder != a {
		t.Fatalf("close_tab by ID = %q failed=%v", text, failed)
	}
	if len(shown.open.GetUntracked()) != 1 || !shown.canReopen() {
		t.Fatalf("after close_tab by ID: open=%d canReopen=%v", len(shown.open.GetUntracked()), shown.canReopen())
	}
	shown.reopen()
	app.WaitUntil(5*time.Second, func() bool { return len(shown.open.GetUntracked()) == 2 })

	// Close by folder using a symlink when supported.
	target := a
	link := filepath.Join(t.TempDir(), "alpha-link")
	if err := os.Symlink(a, link); err == nil {
		target = link
	}
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"folder": target}); failed || json.Unmarshal([]byte(text), &closed) != nil || closed.Folder != a {
		t.Fatalf("close_tab by folder %q = %q failed=%v", target, text, failed)
	}
	if len(shown.open.GetUntracked()) != 1 {
		t.Fatalf("after close_tab by folder: open=%d", len(shown.open.GetUntracked()))
	}
	shown.reopen()
	app.WaitUntil(5*time.Second, func() bool { return len(shown.open.GetUntracked()) == 2 })

	// Close by deepest cwd holding the directory.
	if text, failed = callControl(t, app, ep, cli.ToolOpen, map[string]any{"path": nested, "focus": false}); failed {
		t.Fatalf("open nested failed: %s", text)
	}
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"cwd": filepath.Join(nested, "sub")}); failed || json.Unmarshal([]byte(text), &closed) != nil || closed.Folder != nested {
		t.Fatalf("close_tab by cwd = %q failed=%v", text, failed)
	}
	if len(shown.open.GetUntracked()) != 2 {
		t.Fatalf("after close_tab by cwd: open=%d", len(shown.open.GetUntracked()))
	}

	// Unsaved changes are saved before closing; closing without selector closes the shown tab.
	if text, failed = callControl(t, app, ep, cli.ToolOpen, map[string]any{"path": filepath.Join(a, "home.scenra"), "focus": false}); failed {
		t.Fatalf("open alpha failed: %s", text)
	}
	if text, failed = callControl(t, app, ep, scenraview.ToolWrite, map[string]any{
		"folder":  a,
		"path":    "home.scenra",
		"content": "design\ntext \"Second alpha\"\n",
	}); failed {
		t.Fatalf("second write_file(alpha) failed: %s", text)
	}
	app.WaitFor("design >> text:Second alpha", 5*time.Second)
	if text, failed = callControl(t, app, ep, scenraview.ToolEdit, map[string]any{"action": scenraview.EditUndo}); failed {
		t.Fatalf("undo alpha failed: %s", text)
	}
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{}); failed || json.Unmarshal([]byte(text), &closed) != nil || closed.Folder != a || closed.Unsaved {
		t.Fatalf("close_tab shown unsaved = %q failed=%v", text, failed)
	}
	data, err := os.ReadFile(filepath.Join(a, "home.scenra"))
	if err != nil || !strings.Contains(string(data), "Updated alpha") {
		t.Fatalf("unsaved change was not saved before close: %q err=%v", string(data), err)
	}

	// Closing the last tab shows the home page.
	if text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"folder": b}); failed || json.Unmarshal([]byte(text), &closed) != nil || closed.Folder != b {
		t.Fatalf("close_tab beta = %q failed=%v", text, failed)
	}
	app.WaitUntil(5*time.Second, func() bool { return len(shown.open.GetUntracked()) == 0 && shown.shown.GetUntracked() == nil })
}

func TestCloseTabRefusesWhileAgentWorking(t *testing.T) {
	d := &scripted{turns: []turn{{hold: true}}}
	app := nsgotest.Start(t, testRootWith(t, d), nsgotest.Size(1280, 800), macOS)
	ep := controlEndpoint(t, app)

	a := folder(t, "alpha")
	if text, failed := callControl(t, app, ep, cli.ToolOpen, map[string]any{"path": a, "focus": false}); failed {
		t.Fatalf("open alpha failed: %s", text)
	}
	send(app, "Keep working")
	app.WaitUntil(5*time.Second, func() bool { return shown.working() })

	text, failed := callControl(t, app, ep, toolCloseTab, map[string]any{"folder": a})
	if !failed || text != "error: an agent is at work in the folder; wait or pass force=true" {
		t.Fatalf("close_tab while working = %q failed=%v", text, failed)
	}
	if len(shown.open.GetUntracked()) != 1 {
		t.Fatalf("tab closed despite working agent")
	}

	text, failed = callControl(t, app, ep, toolCloseTab, map[string]any{"folder": a, "force": true})
	var closed cli.Tab
	if failed || json.Unmarshal([]byte(text), &closed) != nil || closed.Folder != a {
		t.Fatalf("close_tab force=true = %q failed=%v", text, failed)
	}
	app.WaitUntil(5*time.Second, func() bool { return len(shown.open.GetUntracked()) == 0 })
}
