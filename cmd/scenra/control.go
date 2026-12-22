package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/cli"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// toolCloseTab is the Control-only host tool that closes an open tab.
const toolCloseTab = "close_tab"

// startControl lets the command line act on the window for as long as cx lasts: srv's Control serves the editors' tools and the app's own, and a session file only the user reads tells the command line how to reach it. Agents never get it, though the user's commands they run may use it, as they may write the files anyway.
func startControl(cx *core.Scope, srv *scenraview.Server, t *tabs) {
	none := map[string]any{"type": "object", "properties": map[string]any{}}
	c, err := srv.Control(cx, scenraview.ControlOptions{
		Tools: []mcp.Tool{
			{Name: cli.ToolTabs, Description: "List the open tabs as JSON: each one's ID, folder, file shown, and whether it shows, has unsaved changes and has an agent at work.", InputSchema: none},
			{Name: cli.ToolOpen, Description: "Open a folder, or a Scenra file in the tab of its project, and show its tab; answer the tab as JSON.", InputSchema: map[string]any{"type": "object", "required": []string{"path"},
				"properties": map[string]any{
					"path":  map[string]any{"type": "string", "description": "The absolute path of the folder or Scenra file"},
					"focus": map[string]any{"type": "boolean", "description": "Whether to bring the window to the front"},
				}}},
			{Name: toolCloseTab, Description: "Close a tab, saving its unsaved changes first, and answer the closed tab as JSON. Refuses while an agent is at work or when saving fails unless force is true.", InputSchema: map[string]any{"type": "object",
				"properties": map[string]any{
					"tab":    map[string]any{"type": "string", "description": "The ID of the Scenra tab to close"},
					"folder": map[string]any{"type": "string", "description": "The absolute path of the folder open in the tab to close"},
					"cwd":    map[string]any{"type": "string", "description": "An absolute working directory; closes the tab whose folder holds it, when no other names one"},
					"force":  map[string]any{"type": "boolean", "description": "Close even while an agent is at work or saving fails"},
				}}},
			{Name: cli.ToolHome, Description: "Show the home page, of the folders opened lately.", InputSchema: none},
		},
		Handle: func(name string, args json.RawMessage, done func(string, bool)) {
			switch name {
			case cli.ToolTabs:
				done(t.list(), false)
			case cli.ToolOpen:
				done(t.openTool(args))
			case toolCloseTab:
				done(t.closeTabTool(args))
			case cli.ToolHome:
				t.shown.Set(nil)
				done("Scenra shows its home page.", false)
			default:
				done("error: no tool "+name, true)
			}
		},
		Shown:  func() *scenraview.Editor { return core.Untracked(cx, t.editorShown) },
		Reveal: t.reveal,
	})
	if err != nil {
		return
	}
	m := c.Endpoint()
	remove, err := cli.Publish(cli.Session{PID: os.Getpid(), URL: m.URL, Token: strings.TrimPrefix(m.Headers["Authorization"], "Bearer "),
		Development: core.App().Development})
	if err != nil {
		return
	}
	cx.Cleanup(remove)
}

// reveal shows the tab of e, where the window is, as every command but open leaves it.
func (t *tabs) reveal(e *scenraview.Editor) {
	for _, tb := range t.open.GetUntracked() {
		if tb.e == e && t.shown.GetUntracked() != tb {
			t.shown.Set(tb)
		}
	}
}

// list is the open tabs, in order, as JSON of []cli.Tab.
func (t *tabs) list() string {
	out := []cli.Tab{}
	for _, tb := range t.open.GetUntracked() {
		out = append(out, t.info(tb))
	}
	data, _ := json.Marshal(out)
	return string(data)
}

// info is tb as the command line reads it.
func (t *tabs) info(tb *tab) cli.Tab {
	return core.Untracked(t.cx, func() cli.Tab {
		return cli.Tab{ID: tb.e.ID(), Folder: tb.folder, File: tb.e.Path(), Shown: tb == t.shown.Get(), Unsaved: tb.e.Edited(), Working: tb.e.AgentsWorking()}
	})
}

// openTool answers the command line's open: it shows the tab of the path args name, bringing the window to the front only when they ask to, as no other command does, and answers the tab, or why the path did not open, which the user then sees no toast of.
func (t *tabs) openTool(args json.RawMessage) (string, bool) {
	var a struct {
		Path  string `json:"path"`
		Focus bool   `json:"focus"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "error: " + err.Error(), true
	}
	if !filepath.IsAbs(a.Path) {
		return "error: the path to open must be absolute, not " + a.Path, true
	}
	tb, err := t.showPath(a.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "error: " + a.Path + " does not exist", true
	case errors.Is(err, errNotScenra):
		return "error: " + a.Path + " is not a folder or Scenra file", true
	case err != nil:
		return "error: could not open " + a.Path + ": " + err.Error(), true
	}
	if a.Focus {
		desktop.OrderFront(t.cx)
	}
	data, _ := json.Marshal(t.info(tb))
	return string(data), false
}

// closeTabTool answers the control server's close_tab: it resolves the target
// tab, refuses while an agent works or saving fails unless force is set, saves
// changes, removes the tab without a modal dialog, and answers its JSON summary.
func (t *tabs) closeTabTool(args json.RawMessage) (string, bool) {
	var a struct {
		Tab    string `json:"tab"`
		Folder string `json:"folder"`
		Cwd    string `json:"cwd"`
		Force  bool   `json:"force"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return "error: " + err.Error(), true
		}
	}
	tb, missing := t.findTab(a.Tab, a.Folder, a.Cwd)
	if tb == nil {
		return missing, true
	}
	if core.Untracked(t.cx, tb.e.AgentsWorking) && !a.Force {
		return "error: an agent is at work in the folder; wait or pass force=true", true
	}
	saved := tb.e.SaveChanges()
	if !saved && !a.Force {
		return "error: could not save changes in " + tb.folder + "; save them or pass force=true", true
	}
	info := t.info(tb)
	if saved {
		t.closeNow(tb)
	} else {
		t.dropTab(tb)
	}
	data, _ := json.Marshal(info)
	return string(data), false
}

// findTab resolves a tab by ID, symlink-safe folder match, deepest folder
// holding cwd, or finally the tab currently shown.
func (t *tabs) findTab(tabID, folder, cwd string) (*tab, string) {
	open := t.open.GetUntracked()
	if len(open) == 0 {
		return nil, "error: no folder is open in Scenra"
	}
	switch {
	case tabID != "":
		for _, tb := range open {
			if tb.e.ID() == tabID {
				return tb, ""
			}
		}
		return nil, "error: no Scenra tab " + tabID + " is open"
	case folder != "":
		want := resolvePath(folder)
		for _, tb := range open {
			if tb.folder != "" && resolvePath(tb.folder) == want {
				return tb, ""
			}
		}
		return nil, "error: no Scenra tab has " + want + " open"
	}
	if cwd != "" {
		target := resolvePath(cwd)
		var best *tab
		depth := -1
		for _, tb := range open {
			if tb.folder == "" {
				continue
			}
			dir := resolvePath(tb.folder)
			if pathWithin(dir, target) && len(dir) > depth {
				best, depth = tb, len(dir)
			}
		}
		if best != nil {
			return best, ""
		}
	}
	if tb := t.shown.GetUntracked(); tb != nil {
		return tb, ""
	}
	return nil, "error: Scenra shows no folder; name one with tab or folder, or call from a working directory in one"
}

// dropTab removes tb like closeNow without requiring SaveChanges to succeed,
// used when close_tab is forced after saving failed.
func (t *tabs) dropTab(tb *tab) {
	open := t.open.GetUntracked()
	i := slices.Index(open, tb)
	if i < 0 {
		return
	}
	rest := slices.Delete(slices.Clone(open), i, i+1)
	closed := append(slices.Clone(t.closed.GetUntracked()), savedTab{Folder: tb.folder, File: core.Untracked(t.cx, tb.e.Path)})
	if len(closed) > closedLimit {
		closed = closed[len(closed)-closedLimit:]
	}
	t.cx.Batch(func() {
		t.open.Set(rest)
		t.closed.Set(closed)
		if t.shown.GetUntracked() == tb {
			switch {
			case i < len(rest):
				t.shown.Set(rest[i])
			case len(rest) > 0:
				t.shown.Set(rest[len(rest)-1])
			default:
				t.shown.Set(nil)
			}
		}
	})
	t.cx.Post(tb.cx.Dispose)
}

// resolvePath makes path absolute with existing symlinks resolved, matching
// scenraview's path comparison.
func resolvePath(path string) string {
	path, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rest := ""
	for p := path; ; {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// pathWithin reports whether p is dir or inside dir, both passed through resolvePath.
func pathWithin(dir, p string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
