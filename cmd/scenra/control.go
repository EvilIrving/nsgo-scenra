package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/cli"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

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
			{Name: cli.ToolHome, Description: "Show the home page, of the folders opened lately.", InputSchema: none},
		},
		Handle: func(name string, args json.RawMessage, done func(string, bool)) {
			switch name {
			case cli.ToolTabs:
				done(t.list(), false)
			case cli.ToolOpen:
				done(t.openTool(args))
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
