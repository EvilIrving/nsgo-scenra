package scenraview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	agentio "github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// Control is a second MCP server on the loopback interface, for a host's own clients rather than its agents, such as a command line acting on the window: it answers the agents' tools about any editor attached to its Server, and the host's own tools. Agents never get its address or token, so tools a host adds that change what the user sees stay out of their reach.
//
// A call names its editor by tab, else by folder, the folder an editor has open, else by an absolute path, the file a tool takes, in an editor's folder, else by cwd, a working directory in an editor's folder, else it is about the editor the host shows. Paths compare with their links resolved, and the deepest folder holding a path wins.
type Control struct {
	s   *Server
	srv *mcp.Server
	cx  *core.Scope
	o   ControlOptions
	// gone closes as cx ends, so a host's tool it was to answer ends then.
	gone chan struct{}
}

// ControlOptions configure a Control.
type ControlOptions struct {
	// Tools are the host's own tools, which Handle answers on the UI goroutine of the scope the Control runs in, calling done once.
	Tools  []mcp.Tool
	Handle func(name string, arguments json.RawMessage, done func(text string, failed bool))
	// Shown is the editor the host shows, nil for none, which calls naming no editor otherwise are about. It runs on the UI goroutine.
	Shown func() *Editor
	// Reveal shows the host's tab of an editor a tool just changed, without bringing the window to the front, so the change is seen. It runs on the UI goroutine.
	Reveal func(*Editor)
}

// The tools a Control adds to the agents', which change what an editor shows rather than tell of it: ToolShow shows a file and one of its designs, ToolSelect selects an element or node of the file shown, ToolSetView changes how designs draw and whether the panels show, and ToolZoom moves the canvas's camera.
const (
	ToolShow    = "show"
	ToolSelect  = "select"
	ToolSetView = "set_view"
	ToolZoom    = "zoom"
)

// The tools a Control adds that change a project's files, as the user does: ToolWrite writes a Scenra file through the editor, which shows it at once, and ToolEdit saves the file shown, or undoes or redoes a change of it.
const (
	ToolWrite = "write_file"
	ToolEdit  = "edit"
)

// Edits ToolEdit takes.
const (
	EditSave = "save"
	EditUndo = "undo"
	EditRedo = "redo"
)

// Zooms ToolZoom takes.
const (
	ZoomIn     = "in"
	ZoomOut    = "out"
	ZoomFit    = "fit"
	ZoomActual = "actual"
)

// ThemeApp and LangApp have designs follow the app's appearance and language again, for ToolSetView.
const (
	ThemeApp = "app"
	LangApp  = "app"
)

// ControlName names the Control's server.
const ControlName = ServerName + "-control"

// Control starts a Control serving the editors attached to s, until cx ends.
func (s *Server) Control(cx *core.Scope, o ControlOptions) (*Control, error) {
	c := &Control{s: s, cx: cx, o: o, gone: make(chan struct{})}
	srv, err := mcp.Listen(mcp.Options{Name: ControlName, Tools: slices.Concat(controlTools(), steerTools(), editTools(), o.Tools), Call: c.call})
	if err != nil {
		return nil, err
	}
	c.srv = srv
	var once sync.Once
	cx.Cleanup(func() { once.Do(func() { srv.Close(); close(c.gone) }) })
	return c, nil
}

// Endpoint is how a client reaches the Control: its URL and the header carrying its token.
func (c *Control) Endpoint() agentio.MCPServer { return c.srv.Agent() }

// controlTools are the agents' tools, which may name their editor in the other ways Control takes.
func controlTools() []mcp.Tool {
	var out []mcp.Tool
	for _, t := range tools() {
		schema := maps.Clone(t.InputSchema)
		schema["properties"] = naming(schema["properties"].(map[string]any))
		schema["required"] = slices.DeleteFunc(slices.Clone(schema["required"].([]string)), func(s string) bool { return s == "tab" })
		t.InputSchema = schema
		out = append(out, t)
	}
	return out
}

// naming is props with the properties naming the editor a call is about in the ways Control takes.
func naming(props map[string]any) map[string]any {
	props = maps.Clone(props)
	props["tab"] = map[string]any{"type": "string", "description": "The ID of the Scenra tab the call is about"}
	props["folder"] = map[string]any{"type": "string", "description": "The absolute path of the folder open in the tab the call is about"}
	props["cwd"] = map[string]any{"type": "string", "description": "An absolute working directory; the call is about the tab whose folder holds it, when no other names one"}
	if p, ok := props["path"].(map[string]any); ok {
		p = maps.Clone(p)
		p["description"] = p["description"].(string) + ", or its absolute path, which names the tab holding it unless tab or folder does"
		props["path"] = p
	}
	return props
}

// steerTools are the tools changing what an editor shows, which only a Control offers.
func steerTools() []mcp.Tool {
	file := map[string]any{"type": "string", "description": "The Scenra file to show first, by its path in the project shown, such as main.scenra; the file shown when left out"}
	object := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": naming(props)}
	}
	onOff := func(what string) map[string]any { return map[string]any{"type": "boolean", "description": what} }
	return []mcp.Tool{{Name: ToolShow,
		Description: "Show a Scenra file in its tab, which comes forward in the window, and fit the canvas to one of its designs, or to the whole file.",
		InputSchema: object(map[string]any{"path": file,
			"design": map[string]any{"type": "string", "description": "The ID of the design to fit; the whole file when left out"},
		})}, {Name: ToolSelect,
		Description: "Select an element of a design, or a node of a flow, of a Scenra file as a click does, or nothing; it fails, changing nothing, when there is no such element or node.",
		InputSchema: object(map[string]any{"path": file,
			"design":  map[string]any{"type": "string", "description": "The ID of the design holding the element, or of the flow holding the node; needed in a file of several"},
			"element": map[string]any{"type": "string", "description": "The path of the element to select among the design's own, not those of a component or outlet it holds, such as 0.2.1"},
			"node":    map[string]any{"type": "string", "description": "The ID of the flow's node to select"},
			"clear":   map[string]any{"type": "boolean", "description": "Select nothing"},
		})}, {Name: ToolSetView,
		Description: "Change how the tab draws designs and whether it shows its panels, and tell how it does then; settings left out stay.",
		InputSchema: object(map[string]any{
			"wireframe": onOff("Whether designs draw as wireframes"),
			"outlines":  onOff("Whether components draw the dashed line marking their bounds"),
			"panels":    onOff("Whether the sidebar and assistant show beside the canvas"),
			"theme":     map[string]any{"type": "string", "enum": []string{"light", "dark", ThemeApp}, "description": "The appearance designs show in, app to follow the app's"},
			"lang":      map[string]any{"type": "string", "description": "The language designs show in, one the project has messages in, or app to follow the app's"},
		})}, {Name: ToolZoom,
		Description: "Zoom the canvas in or out, fit what it shows, or show it at its actual size.",
		InputSchema: map[string]any{"type": "object", "required": []string{"to"}, "properties": naming(map[string]any{
			"to": map[string]any{"type": "string", "enum": []string{ZoomIn, ZoomOut, ZoomFit, ZoomActual}},
		})}}}
}

// call answers a client's call.
func (c *Control) call(ctx context.Context, name string, arguments json.RawMessage) (string, bool) {
	switch name {
	case ToolView, ToolLayout, ToolImage, ToolModel, ToolShow, ToolSelect, ToolSetView, ToolZoom, ToolWrite, ToolEdit:
	default:
		return c.host(ctx, name, arguments)
	}
	var named struct{ Tab, Folder, Path, Cwd string }
	if err := json.Unmarshal(arguments, &named); err != nil {
		return "error: " + err.Error(), true
	}
	a, missing := c.editor(ctx, named.Tab, named.Folder, named.Path, named.Cwd)
	if a.e == nil {
		return missing, true
	}
	switch name {
	case ToolShow, ToolSelect, ToolSetView, ToolZoom:
		return c.steer(ctx, a, name, arguments)
	case ToolWrite:
		return c.write(ctx, a, arguments)
	case ToolEdit:
		return c.edit(ctx, a, arguments)
	}
	return answer(ctx, a, name, arguments)
}

// steering is what a tool changing what an editor shows asks.
type steering struct {
	Path, Design, Element, Node string
	Clear                       bool
	Wireframe, Outlines, Panels *bool
	Theme, Lang                 string
	To                          string
}

// steer answers a call of the tool name changing what the editor of at shows, on the UI's goroutine, and has the host reveal the editor once it did.
func (c *Control) steer(ctx context.Context, at attached, name string, arguments json.RawMessage) (string, bool) {
	var s steering
	if err := json.Unmarshal(arguments, &s); err != nil {
		return "error: " + err.Error(), true
	}
	if why := s.misused(name); why != "" {
		return "error: " + why, true
	}
	type reply struct {
		text   string
		failed bool
	}
	done := make(chan reply, 1)
	e := at.e
	e.cx.Post(func() {
		before := e.shown()
		text, err := e.steer(name, s)
		// A call failing after it showed another file, such as show naming a design the file lacks, still reveals the tab, as it changed.
		if c.o.Reveal != nil && (err == nil || e.shown() != before) {
			c.o.Reveal(e)
		}
		if err != nil {
			done <- reply{"error: " + err.Error(), true}
			return
		}
		done <- reply{text, false}
	})
	select {
	case r := <-done:
		return r.text, r.failed
	case <-at.gone:
		return "error: the Scenra tab closed before it answered", true
	case <-ctx.Done():
		return "error: " + ctx.Err().Error(), true
	}
}

// misused says why s is not what the tool name takes, "" when it is.
func (s steering) misused(name string) string {
	switch name {
	case ToolSelect:
		if n := btoi(s.Element != "") + btoi(s.Node != "") + btoi(s.Clear); n != 1 {
			return ToolSelect + " takes one of element, node or clear"
		}
	case ToolSetView:
		if s.Wireframe == nil && s.Outlines == nil && s.Panels == nil && s.Theme == "" && s.Lang == "" {
			return ToolSetView + " takes wireframe, outlines, panels, theme or lang"
		}
		if _, ok := themeNamed(s.Theme); s.Theme != "" && !ok {
			return "theme takes light, dark or " + ThemeApp + ", not " + s.Theme
		}
	case ToolZoom:
		if !slices.Contains([]string{ZoomIn, ZoomOut, ZoomFit, ZoomActual}, s.To) {
			return ToolZoom + " takes to: " + strings.Join([]string{ZoomIn, ZoomOut, ZoomFit, ZoomActual}, ", ")
		}
	}
	return ""
}

// btoi is 1 for true.
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// themeNamed is the appearance theme names for ToolSetView.
func themeNamed(theme string) (core.Appearance, bool) {
	if theme == ThemeApp {
		return core.AppearanceSystem, true
	}
	for a, name := range themeNames {
		if name == theme {
			return a, true
		}
	}
	return core.AppearanceSystem, false
}

// host answers a call of the host's tool name on the UI's goroutine.
func (c *Control) host(ctx context.Context, name string, arguments json.RawMessage) (string, bool) {
	if c.o.Handle == nil {
		return "error: no tool " + name, true
	}
	type reply struct {
		text   string
		failed bool
	}
	done := make(chan reply, 1)
	c.cx.Post(func() {
		var once sync.Once
		c.o.Handle(name, arguments, func(text string, failed bool) { once.Do(func() { done <- reply{text, failed} }) })
	})
	select {
	case r := <-done:
		return r.text, r.failed
	case <-c.gone:
		return "error: Scenra closed before it answered", true
	case <-ctx.Done():
		return "error: " + ctx.Err().Error(), true
	}
}

// editor is the editor a call names, in the order Control tells, or why there is none.
func (c *Control) editor(ctx context.Context, tab, folder, path, cwd string) (attached, string) {
	editors := c.s.attachedNow()
	if len(editors) == 0 {
		return attached{}, "error: no folder is open in Scenra"
	}
	switch {
	case tab != "":
		for _, a := range editors {
			if a.e.ID() == tab {
				return a, ""
			}
		}
		return attached{}, "error: no Scenra tab " + tab + " is open"
	case folder != "":
		folder = realPath(folder)
		for _, a := range editors {
			if dir := a.e.folderNow(); dir != "" && realPath(dir) == folder {
				return a, ""
			}
		}
		return attached{}, "error: no Scenra tab has " + folder + " open"
	}
	if path != "" && filepath.IsAbs(path) {
		if a, ok := editorHolding(editors, path); ok {
			return a, ""
		}
		return attached{}, "error: no Scenra tab has a folder holding " + path + " open"
	}
	if cwd != "" {
		if a, ok := editorHolding(editors, cwd); ok {
			return a, ""
		}
	}
	shown := make(chan *Editor, 1)
	c.cx.Post(func() {
		var e *Editor
		if c.o.Shown != nil {
			e = c.o.Shown()
		}
		shown <- e
	})
	var e *Editor
	select {
	case e = <-shown:
	case <-c.gone:
		return attached{}, "error: Scenra closed before it answered"
	case <-ctx.Done():
		return attached{}, "error: " + ctx.Err().Error()
	}
	for _, a := range c.s.attachedNow() {
		if e != nil && a.e == e {
			return a, ""
		}
	}
	return attached{}, "error: Scenra shows no folder; name one with tab or folder, or call from a working directory in one"
}

// editorHolding is the editor among editors whose open folder holds path most closely.
func editorHolding(editors []attached, path string) (attached, bool) {
	path = realPath(path)
	var best attached
	depth := -1
	for _, a := range editors {
		dir := a.e.folderNow()
		if dir == "" {
			continue
		}
		dir = realPath(dir)
		if within(dir, path) && len(dir) > depth {
			best, depth = a, len(dir)
		}
	}
	return best, depth >= 0
}

// steer does what the tool name asks with s, on the UI goroutine, and tells what the editor shows then.
func (e *Editor) steer(name string, s steering) (string, error) {
	switch name {
	case ToolShow:
		if err := e.showFile(s.Path); err != nil {
			return "", err
		}
		if err := e.FocusDesign(s.Design); err != nil {
			return "", err
		}
		if s.Design == "" {
			return fmt.Sprintf("Scenra shows %s whole.", e.rel(e.shown().path)), nil
		}
		return fmt.Sprintf("Scenra shows design %s of %s.", s.Design, e.rel(e.shown().path)), nil
	case ToolSelect:
		if err := e.showFile(s.Path); err != nil {
			return "", err
		}
		d := e.shown()
		var err error
		switch {
		case s.Clear:
			if _, err = d.readable(); err == nil {
				e.ClearSelection()
				return fmt.Sprintf("Nothing is selected in %s.", e.rel(d.path)), nil
			}
		case s.Node != "":
			err = e.SelectNode(s.Design, s.Node)
		default:
			err = e.SelectElement(s.Design, s.Element)
		}
		if err != nil {
			return "", err
		}
		f := d.doc.GetUntracked()
		if s.Node != "" {
			flow, _, _ := splitNode(d.selected.GetUntracked())
			return fmt.Sprintf("Node %s of %s in %s is selected.", s.Node, which(f, f.Flows[flow].ID), e.rel(d.path)), nil
		}
		screen, _, _ := splitKey(d.element.GetUntracked())
		return fmt.Sprintf("Element %s of %s in %s is selected.", s.Element, which(f, f.Screens[screen].ID), e.rel(d.path)), nil
	case ToolSetView:
		lang := s.Lang
		if lang == LangApp {
			lang = ""
		} else if langs := e.assets.GetUntracked().languages(); lang != "" && !slices.Contains(langs, lang) {
			if len(langs) == 0 {
				return "", fmt.Errorf("the project has no messages to show designs in %s; designs follow the app's language", lang)
			}
			return "", fmt.Errorf("the project has no messages in %s; it has them in %s", lang, strings.Join(langs, ", "))
		}
		e.cx.Batch(func() {
			if s.Wireframe != nil {
				e.SetWireframe(*s.Wireframe)
			}
			if s.Outlines != nil {
				e.SetOutlinesHidden(!*s.Outlines)
			}
			if s.Panels != nil {
				e.SetPanelsHidden(!*s.Panels)
			}
			if s.Theme != "" {
				a, _ := themeNamed(s.Theme)
				e.SetDesignTheme(a)
			}
			if s.Lang != "" {
				e.SetDesignLocale(lang)
			}
		})
		return e.viewSettings(), nil
	case ToolZoom:
		switch s.To {
		case ZoomIn:
			e.ZoomIn()
		case ZoomOut:
			e.ZoomOut()
		case ZoomFit:
			e.Fit()
		case ZoomActual:
			e.ActualSize()
		}
		return "Scenra zoomed " + s.To + ".", nil
	}
	return "", errors.New("no tool " + name)
}

// showFile shows the Scenra file at path, absolute or relative to the project shown, unless it shows already; "" leaves the file shown.
func (e *Editor) showFile(path string) error {
	if path == "" {
		return nil
	}
	dir := e.folder.GetUntracked()
	if dir == "" {
		return errors.New("no folder is open")
	}
	root := projectRoot(dir, e.project.GetUntracked())
	rel, ok := e.inProject(path)
	if !ok {
		return errors.New(strings.TrimSuffix(rel, "."))
	}
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return fmt.Errorf("%s is not in %s, the project Scenra shows of the folder", path, root)
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(abs)
	switch {
	case err != nil:
		return fmt.Errorf("there is no %s in %s", rel, root)
	case info.IsDir() || filepath.Ext(abs) != ".scenra":
		return fmt.Errorf("%s is not a Scenra file", rel)
	case e.shown().path == abs:
		e.page.Set("")
		return nil
	}
	if err := e.OpenPath(abs); err != nil {
		return err
	}
	if e.shown().path != abs {
		return fmt.Errorf("%s still shows, as its changes could not be saved", e.shown().name())
	}
	return nil
}

// viewSettings tells how the editor draws designs and whether it shows its panels.
func (e *Editor) viewSettings() string {
	onOff := func(on bool) string {
		if on {
			return "on"
		}
		return "off"
	}
	theme := ThemeApp
	if name, ok := themeNames[e.designTheme.GetUntracked()]; ok {
		theme = name
	}
	lang := e.designLocale.GetUntracked()
	if lang == "" {
		lang = LangApp
	}
	return fmt.Sprintf("wireframe %s, outlines %s, panels %s, theme %s, lang %s\n", onOff(e.wireframe.GetUntracked()), onOff(!e.outlinesHidden.GetUntracked()),
		onOff(!e.panelsHidden.GetUntracked()), theme, lang)
}

// editTools are the tools changing a project's files, which only a Control offers, as agents write the files themselves.
func editTools() []mcp.Tool {
	return []mcp.Tool{{Name: ToolWrite,
		Description: "Write a Scenra file of the project shown, or make it, through the editor, which shows it at once: the file shown takes it as a change undo reverts, and a new file shows. It refuses while the file shown has changes the user has not saved, or an agent is at work in the folder, unless forced, which saves those changes first; and content that does not parse. It answers the file's problems.",
		InputSchema: map[string]any{"type": "object", "required": []string{"path", "content"}, "properties": naming(map[string]any{
			"path":    map[string]any{"type": "string", "description": "The file's path in the project shown, such as main.scenra or views/detail.scenra"},
			"content": map[string]any{"type": "string", "description": "What the file is to hold"},
			"force":   map[string]any{"type": "boolean", "description": "Save the user's changes and write even while an agent is at work"},
		})}}, {Name: ToolEdit,
		Description: "Save the file shown, or undo or redo a change of it, as the menu's items do.",
		InputSchema: map[string]any{"type": "object", "required": []string{"action"}, "properties": naming(map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{EditSave, EditUndo, EditRedo}},
		})}}}
}

// onEditor has do answer on the UI goroutine of the editor of at, calling done once, and waits for it, until the caller gives up or the editor goes.
func onEditor(ctx context.Context, at attached, do func(done func(text string, failed bool))) (string, bool) {
	type reply struct {
		text   string
		failed bool
	}
	done := make(chan reply, 1)
	at.e.cx.Post(func() {
		var once sync.Once
		do(func(text string, failed bool) { once.Do(func() { done <- reply{text, failed} }) })
	})
	select {
	case r := <-done:
		return r.text, r.failed
	case <-at.gone:
		return "error: the Scenra tab closed before it answered", true
	case <-ctx.Done():
		return "error: " + ctx.Err().Error(), true
	}
}

// write answers a call of ToolWrite about the editor of at, and has the host reveal the editor once it wrote.
func (c *Control) write(ctx context.Context, at attached, arguments json.RawMessage) (string, bool) {
	var w struct {
		Path    string
		Content *string
		Force   bool
	}
	if err := json.Unmarshal(arguments, &w); err != nil {
		return "error: " + err.Error(), true
	}
	if w.Path == "" || w.Content == nil {
		return "error: " + ToolWrite + " takes path and content", true
	}
	e := at.e
	return onEditor(ctx, at, func(done func(string, bool)) {
		abs, said, err := e.writeAsked(w.Path, *w.Content, w.Force)
		if err != nil {
			done("error: "+err.Error(), true)
			return
		}
		if c.o.Reveal != nil {
			c.o.Reveal(e)
		}
		// The problems with whatever finished so far answer if laying out or model checks take too long.
		var mu sync.Mutex
		var latest string
		var timer *time.Timer
		e.problemsOf(abs, func(quick string) {
			mu.Lock()
			latest = quick
			if timer == nil {
				timer = time.AfterFunc(callLimit, func() {
					mu.Lock()
					t := latest
					mu.Unlock()
					done(said+"\n"+t, false)
				})
			}
			mu.Unlock()
		}, func(problems string) {
			mu.Lock()
			if timer != nil {
				timer.Stop()
			}
			mu.Unlock()
			done(said+"\n"+problems, false)
		})
	})
}

// writeAsked writes content to the Scenra file at path, absolute or relative to the project shown, as ToolWrite asks, on the UI goroutine, saving the user's changes first when force says to, and tells the file's absolute path and what it did.
func (e *Editor) writeAsked(path, content string, force bool) (string, string, error) {
	rel, ok := e.inProject(path)
	if !ok {
		return "", "", errors.New(strings.TrimSuffix(rel, "."))
	}
	if _, _, err := e.target(rel); err != nil {
		return "", "", err
	}
	// Content that cannot be written saves nothing either.
	if _, err := flowfile.Parse(content); err != nil {
		return "", "", fmt.Errorf("%s was not written, as what it was given does not parse: %w", rel, err)
	}
	d := e.shown()
	unsaved := d.dirty.GetUntracked() && !d.gone
	if !force {
		if unsaved {
			return "", "", fmt.Errorf("%s has changes the user has not saved; save them, or force writing, which saves them first", e.rel(d.path))
		}
		if e.agentAtWork() {
			return "", "", errors.New("an agent is at work in the folder; wait for it to finish, or force writing")
		}
	}
	if unsaved {
		if err := e.store(d); err != nil {
			return "", "", fmt.Errorf("%s could not be saved: %w", e.rel(d.path), err)
		}
	}
	abs, made, err := e.write(rel, []byte(content))
	if err != nil {
		return "", "", err
	}
	shows := e.shown().path == abs
	switch {
	case made && shows:
		return abs, fmt.Sprintf("Scenra made %s and shows it.", e.rel(abs)), nil
	case made:
		return abs, fmt.Sprintf("Scenra made %s.", e.rel(abs)), nil
	case shows:
		return abs, fmt.Sprintf("Scenra wrote %s and shows it.", e.rel(abs)), nil
	}
	return abs, fmt.Sprintf("Scenra wrote %s.", e.rel(abs)), nil
}

// edit answers a call of ToolEdit about the editor of at, and has the host reveal the editor once it changed.
func (c *Control) edit(ctx context.Context, at attached, arguments json.RawMessage) (string, bool) {
	var a struct{ Action string }
	if err := json.Unmarshal(arguments, &a); err != nil {
		return "error: " + err.Error(), true
	}
	if edits := []string{EditSave, EditUndo, EditRedo}; !slices.Contains(edits, a.Action) {
		return "error: " + ToolEdit + " takes action: " + strings.Join(edits, ", "), true
	}
	e := at.e
	return onEditor(ctx, at, func(done func(string, bool)) {
		text, err := e.edit(a.Action)
		if err != nil {
			done("error: "+err.Error(), true)
			return
		}
		if c.o.Reveal != nil {
			c.o.Reveal(e)
		}
		done(text, false)
	})
}

// edit saves the file shown, or undoes or redoes a change of it, as action says, on the UI goroutine, and tells what it did.
func (e *Editor) edit(action string) (string, error) {
	if e.active.GetUntracked() == nil {
		return "", errors.New("no file is open")
	}
	d := e.shown()
	name := e.rel(d.path)
	if action == EditSave {
		switch {
		case core.Untracked(e.cx, d.unread):
			return "", fmt.Errorf("%s has never parsed, so there is nothing to save", name)
		case !d.dirty.GetUntracked():
			return fmt.Sprintf("%s has no unsaved changes.", name), nil
		}
		if err := e.store(d); err != nil {
			return "", fmt.Errorf("%s could not be saved: %w", name, err)
		}
		return fmt.Sprintf("Scenra saved %s.", name), nil
	}
	stack, did := d.undos, "undid"
	if action == EditRedo {
		stack, did = d.redos, "redid"
	}
	switch {
	case e.locked():
		return "", fmt.Errorf("an agent is at work in the folder; %s waits until it finishes", action)
	case len(stack.GetUntracked()) == 0:
		return "", fmt.Errorf("%s has no change to %s", name, action)
	}
	if action == EditUndo {
		e.Undo()
	} else {
		e.Redo()
	}
	return fmt.Sprintf("Scenra %s a change of %s, which has unsaved changes now.", did, name), nil
}
