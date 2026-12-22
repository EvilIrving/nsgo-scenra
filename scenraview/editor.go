package scenraview

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo/base/camera"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"
	uiflow "github.com/nsgo-dev/nsgo/ui/flow"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// historyLimit is how many changes undo keeps.
const historyLimit = 200

// Options configure an Editor.
type Options struct {
	// Agents, when set, runs the assistant: a conversation about the open
	// folder, working in it, whose agent edits its files as the app's
	// skill teaches and asks the app's Server what the user sees. Without
	// it the editor has no assistant.
	Agents *chatview.Model
	// Server, when set, attaches the editor and gives its assistant design
	// instructions through get_view. The host gives the same server to Agents.
	Server *Server
	// OpenSettings, when set, shows where the app sets up the agents,
	// which the assistant's header offers.
	OpenSettings func()
	// OpenAgents, when set, shows the app's settings of the agents and
	// their models, which the assistant offers where none can run, apart
	// from OpenSettings so a host can leave the header without a settings
	// button; OpenSettings stands in for it when nil.
	OpenAgents func()
	// Toaster shows what failed to open or save, and what was saved; one
	// of the editor's own when nil, which Toaster returns for the app to
	// show.
	Toaster *ui.Toaster
	// Remember, when set, prefixes the storage keys under which the open
	// folder and the file shown open again at the next start, and those
	// keeping the folders' conversations and how components draw, which
	// editors given the same prefix share.
	Remember string
	// Folder, when set, is the folder the editor opens, in place of the
	// one Remember kept, as an app showing an editor per folder, such as
	// in tabs, gives each its own and keeps them itself.
	Folder string
	// Files, when set, holds the project in place of the local disk, which
	// the editor then never reads or writes; Folder is then a slash-separated
	// path in Files, "" or "." for its top.
	Files fs.FS
	// Models, when set, draws the 3D models of designs, which the user can turn then; without it they are placeholders.
	Models Models
	// OnSend, when set, hears of each message sent to the assistant.
	OnSend func()
	// OnElementMenu and OnNodeMenu, when set, hear a secondary click, as
	// a right click, on an element of a design shown or a node of a flow
	// chart shown, such as to open a menu of the host's there; clicks
	// elsewhere on the canvas are not heard.
	OnElementMenu func(ElementMenuEvent)
	OnNodeMenu    func(NodeMenuEvent)
	// Keys are the keys the host binds to the editor's actions, which the canvas's tools show in their tooltips; the editor binds none itself.
	Keys Keys
}

// Keys are keys a host binds to the editor's methods of the same names, as the platform's key strings, such as "mod+=", "" for none.
type Keys struct {
	ZoomIn, ZoomOut, Fit, ActualSize, Wireframe string
}

// ElementMenuEvent is a secondary click on the element at Path of the
// design at index Design of the file shown, Path joining a use's path and
// its component's for what a component holds. At is where in the window
// it was, where a menu opens.
type ElementMenuEvent struct {
	Design    int
	Path      string
	At        core.Point
	Modifiers core.Modifiers
}

// NodeMenuEvent is a secondary click on the node with ID Node of the flow
// at index Flow of the file shown. At is where in the window it was,
// where a menu opens.
type NodeMenuEvent struct {
	Flow      int
	Node      string
	At        core.Point
	Modifiers core.Modifiers
}

// document is the Scenra file shown: its content and path, its history
// and what the user selected in it.
type document struct {
	e   *Editor
	doc *core.Signal[flowfile.File]
	// path is the file the document came from, which saving writes
	// again; dirty says it changed since.
	path  string
	dirty *core.Signal[bool]
	// selected is the node of a flow the user or the assistant selected,
	// and element the path of a design's selected element.
	selected, element *core.Signal[string]
	// undos and redos are documents before and after changes.
	undos, redos *core.Signal[[]flowfile.File]
	// group is the key of the last change, whose undo later changes with
	// the same key join.
	group string
	// gone says the file was moved or deleted while the document showed, which saving writes back.
	gone bool
	// stamp is the version of the file the document was last read from
	// or written to, and broken why the file's latest version does not
	// parse, "" when it does. A document whose file never parsed holds
	// no file, which the workspace shows as broken.
	stamp  stamp
	broken *core.Signal[string]
}

// opened is a design a tap opened or opened from: its file's path and
// its ID, "" for the file's first.
type opened struct{ path, id string }

// focusing asks the canvas to show the design with id of the file shown,
// the whole file for ""; each request counts anew.
type focusing struct {
	id string
	n  int
}

// Editor is a folder of Scenra files and the one shown for editing, with
// an assistant that works in the folder. Showing another file saves the
// one shown. The views show an editor; an app showing one file opens just
// it and leaves out the Header.
type Editor struct {
	cx   *core.Scope
	opts Options
	// folder is the open folder, "" before one is, which the assistant
	// works in, and root the project shown, the folder's own, in it or
	// its design folder, or one nested in that, whose folder relative to
	// it with slashes is project, "" for the folder's own; tab is the key
	// of the sidebar's tab shown, of the tabs; files are the Scenra files found in root, parts the
	// components among them, designs the files of designs, by name, and
	// assets the pictures of its assets folder; changes are what Git says
	// changed in its files; nested are the folders of the projects nested
	// in root's, relative to it with slashes.
	folder  *core.Signal[string]
	root    *core.Signal[string]
	project *core.Signal[string]
	tab     *core.Signal[string]
	tabs    *core.Signal[[]sideTab]
	files   *core.Signal[[]entry]
	nested  *core.Signal[[]string]
	// lastShown is the file each tab, by its key, showed when another
	// was shown, which showing it again shows.
	lastShown map[string]string
	parts     *core.Signal[components]
	designs   *core.Signal[designs]
	assets    *core.Signal[assets]
	langs     *core.Memo[[]string]
	changes   *core.Signal[changes]
	active    *core.Signal[*document]
	// blank stands for the document shown while none is open.
	blank *document
	// page is the page of the folder shown in place of the document,
	// which stays open beneath it: components, variables, motion lab,
	// design audit, or board; "" for none.
	page *core.Signal[string]
	// exportOpen controls the multi-format export dialog.
	exportOpen *core.Signal[bool]
	// previewMode enables live interactive preview of primitives, overlays,
	// scroll containers, hover/active states, and tap transitions.
	previewMode  *core.Signal[bool]
	previewState *PreviewState
	// history tracks unified cross-file undo/redo snapshots (designs, flows,
	// variables.yaml, .scenra-board.yaml, vector and MCP edits).
	history    *EditHistory
	historyRev *core.Signal[int]
	// layoutGrid holds the active canvas column overlay ("", "4", or "12").
	layoutGrid *core.Signal[string]
	// styleClipboard stores Tailwind classes copied with Copy Style (⌥⌘C).
	styleClipboard *core.Signal[string]
	// multiSelected holds element keys added via Shift-click for align/distribute/boolean ops.
	multiSelected *core.Signal[[]string]
	// boardRev forces the Board view to reload after external or undo/redo edits.
	boardRev *core.Signal[int]
	// camera shows the flows of the file shown, and charts their
	// diagrams' states by index.
	camera *camera.State
	charts []*uiflow.State
	toasts *ui.Toaster
	// flowCanvas, designCanvas and showcaseCanvas are the cameras of the
	// panes mounted, which zooming moves on the one on top.
	flowCanvas, designCanvas, showcaseCanvas *paneCamera
	// trail is the designs whose taps opened the designs shown since,
	// which closing one returns through, and focus the design of the file
	// shown a tap opened, which the canvas moves to.
	trail []opened
	// trailed is how many designs the trail holds, for the views to follow.
	trailed *core.Signal[int]
	focus   *core.Signal[focusing]
	// reloads counts the times the file shown was read again as it
	// changed, which shows its taps again.
	reloads *core.Signal[int]
	// panelsHidden hides the Window's sidebar and assistant, leaving the
	// workspace the window's width.
	panelsHidden *core.Signal[bool]
	// insets are how far what floats over the workspace, such as
	// Window's panels, reaches into it from its edges: its canvases draw
	// under them but lay out and fit clear of them.
	insets *core.Signal[core.Edges]
	// covered is how far what floats over the workspace's bottom edge, such as Window's composer, reaches into it, which the canvases run under and fit clear of.
	covered *core.Signal[core.Points]
	// sidebarWidth, inspectorWidth and layersHeight are the resizable panel
	// dimensions, kept under the Remember prefix.
	sidebarWidth, inspectorWidth, layersHeight *core.Signal[core.Points]
	// outlinesHidden hides the dashed line marking a component's bounds,
	// kept under the Remember prefix.
	outlinesHidden *core.Signal[bool]
	// wireframe draws designs as outlines without fills, shadows, glass
	// or images, kept under the Remember prefix as are designLocale and designTheme.
	wireframe *core.Signal[bool]
	// designLocale overrides the language designs show in; "" follows the app.
	designLocale *core.Signal[string]
	// designTheme overrides the appearance designs show in; AppearanceSystem follows the app.
	designTheme *core.Signal[core.Appearance]
	a           *assistant
	// probe is what the unseen layer of the Workspace lays out, probes
	// those waiting for it, and probing counts the layers mounted.
	probe   *core.Signal[*probe]
	probes  []*probe
	probing int
	// capturing serializes offscreen PNG captures so temporary windows
	// never overlap. captureFn overrides wcx.Capture in headless tests.
	capturing bool
	captures  []func(release func())
	captureFn func(wcx *core.Scope, ref *core.Ref, size core.Size, done func([]byte, error))
	// scanning is the folder the scan reads and sub the project in it
	// shown, shared with its goroutine, and rescan asks it to read the
	// folder now.
	scanned       *core.Signal[bool]
	mu            sync.Mutex
	scanning, sub string
	scans         int
	scanCache     map[string]scanned
	shownDoc      *document
	shownPath     string
	shownStamp    stamp
	shownGone     bool
	rescan        chan struct{}
}

// New is an editor with no folder open, or with the one opts.Remember
// kept.
func New(cx *core.Scope, opts Options) *Editor {
	toasts := opts.Toaster
	if toasts == nil {
		toasts = ui.NewToaster(cx)
	}
	e := &Editor{cx: cx, opts: opts, folder: core.NewSignal(cx, ""), root: core.NewSignal(cx, ""), project: core.NewSignal(cx, ""), tab: core.NewSignal(cx, screensTab("")), tabs: core.NewSignalFunc(cx, []sideTab(nil), slices.Equal[[]sideTab]), files: core.NewSignalFunc(cx, []entry(nil), slices.Equal[[]entry]), nested: core.NewSignalFunc(cx, []string(nil), slices.Equal[[]string]),
		parts: core.NewSignalFunc(cx, components(nil), sameComponents), designs: core.NewSignalFunc(cx, designs(nil), sameDesigns), assets: core.NewSignalFunc(cx, assets(nil), sameAssets),
		changes: core.NewSignalFunc(cx, changes(nil), sameChanges),
		active:  core.NewSignal[*document](cx, nil),
		camera:  &camera.State{}, toasts: toasts, reloads: core.NewSignal(cx, 0), panelsHidden: core.NewSignal(cx, false), insets: core.NewSignal(cx, core.Edges{}), covered: core.NewSignal(cx, core.Points(0)), trailed: core.NewSignal(cx, 0), sidebarWidth: core.NewSignal(cx, core.Points(sidebarWidth)), inspectorWidth: core.NewSignal(cx, core.Points(inspectorWidth)), layersHeight: core.NewSignal(cx, core.Points(layersHeight)), outlinesHidden: core.NewSignal(cx, false), wireframe: core.NewSignal(cx, false), designLocale: core.NewSignal(cx, ""), designTheme: core.NewSignal(cx, core.AppearanceSystem), rescan: make(chan struct{}, 1),
		focus: core.NewSignal(cx, focusing{}), page: core.NewSignal(cx, ""), exportOpen: core.NewSignal(cx, false), probe: core.NewSignal[*probe](cx, nil), scanned: core.NewSignal(cx, false),
		previewMode: core.NewSignal(cx, false), previewState: NewPreviewState(cx),
		history: NewEditHistory(historyLimit), historyRev: core.NewSignal(cx, 0),
		layoutGrid: core.NewSignal(cx, ""), styleClipboard: core.NewSignal(cx, ""),
		multiSelected: core.NewSignalFunc(cx, []string(nil), slices.Equal[[]string]),
		boardRev:      core.NewSignal(cx, 0)}
	e.langs = core.NewMemoFunc(cx, func() []string { return e.assets.Get().languages() }, slices.Equal[[]string])
	e.blank = e.newDocument(flowfile.File{}, "")
	if opts.Server != nil {
		opts.Server.Attach(e)
	}
	e.a = newAssistant(cx, e)
	e.watch()
	// Another flow shows fitted, once the batch that opened it is over.
	cx.Effect(func() {
		e.cur()
		cx.Post(e.camera.Fit)
	})
	if opts.Remember != "" {
		if opts.Folder == "" && opts.Files == nil {
			e.remember(opts.Remember+".folder", opts.Remember+".file")
		}
		e.rememberOutlines(opts.Remember + ".outlines")
		rememberText(cx, opts.Remember+".wireframe", e.wireframe, func(on bool) string {
			if on {
				return "on"
			}
			return ""
		}, func(v string) bool { return v == "on" })
		rememberText(cx, opts.Remember+".designLocale", e.designLocale, func(lang string) string { return lang }, func(v string) string { return v })
		rememberText(cx, opts.Remember+".designTheme", e.designTheme, func(a core.Appearance) string { return themeNames[a] }, func(v string) core.Appearance {
			for a, name := range themeNames {
				if name == v {
					return a
				}
			}
			return core.AppearanceSystem
		})
		e.restoreSize(opts.Remember+".sidebarWidth", e.sidebarWidth, sidebarMinWidth, sidebarMaxWidth)
		e.restoreSize(opts.Remember+".inspectorWidth", e.inspectorWidth, inspectorMinWidth, inspectorMaxWidth)
		e.restoreSize(opts.Remember+".layersHeight", e.layersHeight, layersMinHeight, layersMaxHeight)
	}
	if opts.Folder != "" {
		e.setFolder(opts.Folder)
	} else if opts.Files != nil {
		e.setFolder(".")
	}
	return e
}

// tree is the file tree the editor reads from, bounded to the open folder.
func (e *Editor) tree() tree { return e.treeFor(e.folder.GetUntracked()) }

// treeFor is the file tree the editor reads from, bounded to dir.
func (e *Editor) treeFor(dir string) tree { return tree{files: e.opts.Files, bound: dir} }

// setActive sets the active document and mirrors its path and stamp under e.mu
// so watch can poll it off the UI goroutine.
func (e *Editor) setActive(d *document) {
	e.mu.Lock()
	e.shownDoc = d
	if d != nil {
		e.shownPath, e.shownStamp, e.shownGone = d.path, d.stamp, d.gone
	} else {
		e.shownPath, e.shownStamp, e.shownGone = "", stamp{}, false
	}
	e.mu.Unlock()
	e.active.Set(d)
}

func (e *Editor) setShownGone(d *document, gone bool) {
	e.mu.Lock()
	if e.shownDoc == d {
		e.shownGone = gone
	}
	e.mu.Unlock()
}

func (d *document) setStamp(st stamp) {
	d.stamp = st
	if d.e != nil {
		d.e.mu.Lock()
		if d.e.shownDoc == d {
			d.e.shownStamp = st
		}
		d.e.mu.Unlock()
	}
}

// ID names the editor to agents, which the Server's tools take to tell
// editors apart: its folder's, so a conversation resumed later names it
// alike; "" while no folder is open. Any goroutine may call it.
func (e *Editor) ID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return folderID(e.scanning)
}

// folderNow is the open folder, "" while none is, for goroutines other than the UI's.
func (e *Editor) folderNow() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.scanning
}

// folderID is the ID of an editor of the folder dir.
func folderID(dir string) string {
	if dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(dir))
	return hex.EncodeToString(sum[:4])
}

// remember opens the folder and the file shown when the app last quit,
// under the storage keys folder and file, and keeps them there.
func (e *Editor) remember(folder, file string) {
	cx := e.cx
	e.restore(folder, file)
	cx.Effect(func() {
		dir, shown := e.folder.Get(), e.cur().path
		core.Untracked(cx, func() bool {
			st := cx.Storage()
			st.SetItem(folder, dir)
			st.SetItem(file, shown)
			return true
		})
	})
}

// rememberOutlines hides the components' outlines when the storage keeps
// "off" under key, and keeps it there while they are hidden.
func (e *Editor) rememberOutlines(key string) {
	cx := e.cx
	v, _ := cx.Storage().GetItem(key)
	e.outlinesHidden.Set(v == "off")
	cx.Effect(func() {
		hidden := e.outlinesHidden.Get()
		core.Untracked(cx, func() bool {
			if hidden {
				cx.Storage().SetItem(key, "off")
			} else {
				cx.Storage().RemoveItem(key)
			}
			return true
		})
	})
}

// themeNames are the appearances designs show in as the storage keeps them; following the app keeps none.
var themeNames = map[core.Appearance]string{core.AppearanceLight: "light", core.AppearanceDark: "dark"}

// rememberText sets sig to what the storage keeps under key, read by parse, and keeps it there, written by format, as it changes; "" keeps nothing.
func rememberText[T comparable](cx *core.Scope, key string, sig *core.Signal[T], format func(T) string, parse func(string) T) {
	if v, ok := cx.Storage().GetItem(key); ok && v != "" {
		sig.Set(parse(v))
	}
	cx.Effect(func() {
		v := format(sig.Get())
		core.Untracked(cx, func() bool {
			if v == "" {
				cx.Storage().RemoveItem(key)
			} else {
				cx.Storage().SetItem(key, v)
			}
			return true
		})
	})
}

func clampSize(v, minV, maxV core.Points) core.Points {
	v = core.Points(math.Round(float64(v)))
	return min(max(v, minV), maxV)
}

// restoreSize loads a remembered panel dimension from storage into sig.
func (e *Editor) restoreSize(key string, sig *core.Signal[core.Points], minV, maxV core.Points) {
	v, ok := e.cx.Storage().GetItem(key)
	if !ok || v == "" {
		return
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return
	}
	sig.Set(clampSize(core.Points(n), minV, maxV))
}

func (e *Editor) setSidebarWidth(w core.Points, save bool) {
	w = clampSize(w, sidebarMinWidth, sidebarMaxWidth)
	e.sidebarWidth.Set(w)
	if save && e.opts.Remember != "" {
		e.cx.Storage().SetItem(e.opts.Remember+".sidebarWidth", strconv.Itoa(int(w)))
	}
}

func (e *Editor) setInspectorWidth(w core.Points, save bool) {
	w = clampSize(w, inspectorMinWidth, inspectorMaxWidth)
	e.inspectorWidth.Set(w)
	if save && e.opts.Remember != "" {
		e.cx.Storage().SetItem(e.opts.Remember+".inspectorWidth", strconv.Itoa(int(w)))
	}
}

func (e *Editor) setLayersHeight(h core.Points, save bool) {
	h = clampSize(h, layersMinHeight, layersMaxHeight)
	e.layersHeight.Set(h)
	if save && e.opts.Remember != "" {
		e.cx.Storage().SetItem(e.opts.Remember+".layersHeight", strconv.Itoa(int(h)))
	}
}

// Toaster shows the editor's messages.
func (e *Editor) Toaster() *ui.Toaster { return e.toasts }

// restore opens the folder the storage keeps under folderKey, and shows
// the file under fileKey unless it is gone.
func (e *Editor) restore(folderKey, fileKey string) {
	st := e.cx.Storage()
	dir, _ := st.GetItem(folderKey)
	if info, err := os.Stat(dir); dir == "" || err != nil || !info.IsDir() {
		return
	}
	e.setFolder(dir)
	path, _ := st.GetItem(fileKey)
	if path == "" || e.tabOf(path) == "" {
		return
	}
	e.follow(path)
	if d, err := e.load(path); err == nil {
		e.setActive(d)
	}
}

// readFile reads the Scenra file at path.
func readFile(path string) (flowfile.File, error) { return disk.readFlow(path) }

// load is a document of the Scenra file at path, broken when the file
// does not parse, so the user can have it fixed; it fails only when the
// file cannot be read.
func (e *Editor) load(path string) (*document, error) {
	if e.opts.Files != nil {
		e.mu.Lock()
		c, ok := e.scanCache[path]
		e.mu.Unlock()
		if ok && c.file != nil {
			d := e.makeDocument(*c.file, path)
			d.stamp = c.stamp
			return d, nil
		}
	}
	data, err := e.tree().readFile(path)
	if err != nil {
		return nil, err
	}
	f, err := flowfile.Parse(string(data))
	d := e.newDocument(f, path)
	if err != nil {
		d.doc.Set(flowfile.File{})
		d.broken.Set(err.Error())
	}
	return d, nil
}

// makeDocument constructs a document of f from path without stating it.
func (e *Editor) makeDocument(f flowfile.File, path string) *document {
	cx := e.cx
	never := func(a, b flowfile.File) bool { return false }
	stacks := func(a, b []flowfile.File) bool { return false }
	return &document{e: e, doc: core.NewSignalFunc(cx, f, never), path: path, dirty: core.NewSignal(cx, false),
		selected: core.NewSignal(cx, ""), element: core.NewSignal(cx, ""), broken: core.NewSignal(cx, ""),
		undos: core.NewSignalFunc(cx, []flowfile.File(nil), stacks), redos: core.NewSignalFunc(cx, []flowfile.File(nil), stacks)}
}

// newDocument is a document of f, from the file at path.
func (e *Editor) newDocument(f flowfile.File, path string) *document {
	d := e.makeDocument(f, path)
	d.mark()
	return d
}

// cur is the document shown, blank while none is open, which a caller
// reading it follows.
func (e *Editor) cur() *document {
	if d := e.active.Get(); d != nil {
		return d
	}
	return e.blank
}

// shown is the document shown, for actions.
func (e *Editor) shown() *document { return core.Untracked(e.cx, e.cur) }

// empty says no document is open.
func (e *Editor) empty() bool { return e.active.Get() == nil }

// show shows d in place of the document shown, whole.
func (e *Editor) show(d *document) {
	e.history.Clear()
	e.historyRev.Update(func(n int) int { return n + 1 })
	e.previewMode.Set(false)
	e.previewState.Reset()
	e.multiSelected.Set(nil)
	e.cx.Batch(func() {
		e.setActive(d)
		e.page.Set("")
		e.focusOn("")
	})
	e.cx.Post(e.camera.Fit)
}

// focusOn has the canvas show the design with id of the file shown, or
// the whole file for "".
func (e *Editor) focusOn(id string) {
	e.focus.Set(focusing{id, e.focus.GetUntracked().n + 1})
}

// inside says path is in the open project, not in one nested in it.
func (e *Editor) inside(path string) bool {
	dir := e.root.GetUntracked()
	if dir == "" {
		return false
	}
	t := e.tree()
	rel, ok := t.rel(dir, path)
	return ok && rel != ".." && !strings.HasPrefix(rel, "../") && t.nestedIn(dir, rel) == ""
}

// rel is path relative to the open project, with slashes.
func (e *Editor) rel(path string) string { return e.relTo(e.root.GetUntracked(), path) }

// relTo is path relative to dir, with slashes.
func (e *Editor) relTo(dir, path string) string {
	rel, ok := e.tree().rel(dir, path)
	if !ok {
		return path
	}
	return rel
}

// setFolder opens the folder at dir, whose project's files the scan
// finds.
func (e *Editor) setFolder(dir string) {
	dir = e.treeFor(dir).abs(dir)
	t := e.treeFor(dir)
	root := t.projectDir(dir)
	seeded := seedVariables(t, root)
	e.mu.Lock()
	e.scanning, e.sub, e.scanCache = dir, "", nil
	e.mu.Unlock()
	e.lastShown = nil
	e.history.Clear()
	e.historyRev.Update(func(n int) int { return n + 1 })
	e.previewMode.Set(false)
	e.previewState.Reset()
	e.multiSelected.Set(nil)
	e.cx.Batch(func() {
		e.folder.Set(dir)
		e.root.Set(root)
		e.project.Set("")
		e.tab.Set(screensTab(""))
		e.tabs.Set(nil)
		e.files.Set(nil)
		e.nested.Set(nil)
		e.parts.Set(nil)
		e.designs.Set(nil)
		e.assets.Set(seeded)
		e.changes.Set(nil)
		e.scanned.Set(false)
	})
	e.scanNow()
}

// openFolder opens the folder at dir in place of the open one, once the
// changes of the document shown are saved; the open folder stays when
// saving fails.
func (e *Editor) openFolder(dir string) bool {
	if e.treeFor(dir).abs(dir) == e.folder.GetUntracked() {
		return true
	}
	if !e.SaveChanges() {
		return false
	}
	e.setTrail(nil)
	e.history.Clear()
	e.historyRev.Update(func(n int) int { return n + 1 })
	e.previewMode.Set(false)
	e.previewState.Reset()
	e.multiSelected.Set(nil)
	e.cx.Batch(func() {
		e.setActive(nil)
		e.page.Set("")
		e.setFolder(dir)
	})
	return true
}

// setProject shows the project at sub, relative to the open folder's
// own with slashes, "" for that one, in place of the project shown,
// whose files the scan then finds.
func (e *Editor) setProject(sub string) {
	e.mu.Lock()
	e.sub = sub
	e.mu.Unlock()
	dir := e.folder.GetUntracked()
	t := e.treeFor(dir)
	root := t.projectRoot(dir, sub)
	seeded := seedVariables(t, root)
	e.history.Clear()
	e.historyRev.Update(func(n int) int { return n + 1 })
	e.previewMode.Set(false)
	e.previewState.Reset()
	e.multiSelected.Set(nil)
	e.cx.Batch(func() {
		e.project.Set(sub)
		e.root.Set(root)
		e.files.Set(nil)
		e.nested.Set(nil)
		e.parts.Set(nil)
		e.designs.Set(nil)
		e.assets.Set(seeded)
		e.changes.Set(nil)
	})
	e.scanNow()
}

// projectOf is the folder, relative to the open folder's own project with
// slashes, of the project holding the file at path: "" for that one's,
// or one nested in it; false when path is in none.
func (e *Editor) projectOf(path string) (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" || path == "" {
		return "", false
	}
	t := e.treeFor(dir)
	return t.projectHolding(t.projectDir(dir), path)
}

// OpenFolder asks for a folder and opens it.
func (e *Editor) OpenFolder() {
	e.cx.PickDirectories(core.PickDirectoriesOptions{}, func(dirs []core.Directory, err error) {
		switch {
		case err != nil:
			e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).OpenFailed(err.Error())})
		case len(dirs) > 0 && dirs[0].Path != "":
			e.openFolder(dirs[0].Path)
		}
	})
}

// ProjectOf is the folder an editor opens for the Scenra file at path,
// that of its project: the one holding it, or that folder's parent when
// it is the project's flows, views or components folder.
func ProjectOf(path string) string {
	dir := filepath.Dir(path)
	if slices.Contains([]string{flowsDir, viewsDir, flowfile.ComponentsDir}, filepath.Base(dir)) {
		return filepath.Dir(dir)
	}
	return dir
}

// OpenPath opens the folder at path, or shows the Scenra file at path,
// opening the project holding it first when it is not in the open one.
func (e *Editor) OpenPath(path string) error {
	t := e.tree()
	path = t.abs(path)
	info, err := t.statInfo(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		e.openFolder(path)
		return nil
	}
	d, err := e.load(path)
	if err != nil {
		return err
	}
	if _, ok := e.projectOf(path); !ok && !e.openFolder(t.projectOfFile(path)) {
		return nil
	}
	e.setTrail(nil)
	e.openDoc(d)
	return nil
}

// open shows the file at path, which the sidebar chose.
func (e *Editor) open(path string) {
	if e.shown().path == path {
		e.page.Set("")
		return
	}
	e.setTrail(nil)
	d, err := e.load(path)
	if err != nil {
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).OpenFailed(err.Error())})
		return
	}
	e.openDoc(d)
}

// openDoc shows d in place of the document shown, once its changes are
// saved; the document shown stays when saving fails.
func (e *Editor) openDoc(d *document) {
	if e.shown().path == d.path || !e.SaveChanges() {
		return
	}
	// A file of another tab, such as a shared view a tap opens, shows
	// that tab.
	e.history.Clear()
	e.historyRev.Update(func(n int) int { return n + 1 })
	e.previewMode.Set(false)
	e.previewState.Reset()
	e.multiSelected.Set(nil)
	e.cx.Batch(func() {
		e.follow(d.path)
		e.show(d)
	})
}

// designName is the name of the file of designs at path, which taps open
// its designs by: its file name without .scenra, at the top or in the
// views folder.
func (e *Editor) designName(path string) string {
	return nameOf(e.rel(path))
}

// designFile is the path of the file of designs named name, relative to
// the folder: the one at the top, or else the view of that name.
func (e *Editor) designFile(name string) string {
	files := e.files.GetUntracked()
	has := func(p string) bool { return slices.ContainsFunc(files, func(f entry) bool { return f.path == p }) }
	if top := flowfile.DesignPath(name); has(top) || !has(viewPath(name)) {
		return top
	}
	return viewPath(name)
}

// designPath is the path of the file of designs named name: the project
// shown's own, else a view of a project it is nested in, which it shares,
// else a screen of a project nested in it, which its views fill.
func (e *Editor) designPath(name string) string {
	root := e.root.GetUntracked()
	t := e.tree()
	own := t.joinRel(root, e.designFile(name))
	if t.exists(own) {
		return own
	}
	for up := t.parentProject(root); up != ""; up = t.parentProject(up) {
		if p := t.joinRel(up, viewPath(name)); t.fileExists(p) {
			return p
		}
	}
	for _, rel := range e.nested.GetUntracked() {
		if p := t.joinRel(root, rel+"/"+name+".scenra"); t.fileExists(p) {
			return p
		}
	}
	return own
}

// tapOpen shows the design t opens, as a tap in the design at index
// screen of the file shown opens it, which a close returns from: it
// moves to a design of the same file, and opens another's file.
func (e *Editor) tapOpen(t flowfile.Tap, screen int) {
	tr := locales.For(e.cx)
	shown := e.shown()
	f := shown.doc.GetUntracked()
	from := opened{path: shown.path}
	if screen < len(f.Screens) {
		from.id = f.Screens[screen].ID
	}
	name, id := t.Opens()
	if name == "" || name == e.designName(shown.path) {
		if _, ok := f.Screen(id); !ok {
			e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: tr.NoDesign(t.Target)})
			return
		}
		e.setTrail(append(e.trail, from))
		e.focusOn(id)
		return
	}
	path := e.designPath(name)
	d, err := e.load(path)
	if err == nil && d.broken.GetUntracked() == "" {
		if _, ok := d.doc.GetUntracked().Screen(id); !ok {
			err = os.ErrNotExist
		}
	}
	switch {
	case err != nil && errors.Is(err, os.ErrNotExist):
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: tr.NoDesign(t.Target)})
		return
	case err != nil:
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: tr.OpenFailed(err.Error())})
		return
	case d.broken.GetUntracked() == "" && d.doc.GetUntracked().Kind == flowfile.Chart:
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: tr.NoDesign(t.Target)})
		return
	}
	e.openDoc(d)
	if e.shown().path == path {
		e.setTrail(append(e.trail, from))
		e.focusOn(id)
	}
}

// setTrail replaces the trail of designs opened by taps.
func (e *Editor) setTrail(t []opened) {
	e.trail = t
	e.trailed.Set(len(t))
}

// Back shows the design whose tap opened the design shown, as a tap closing it does, and CanGoBack says there is one, which a caller reading it follows.
func (e *Editor) Back()           { e.tapClose() }
func (e *Editor) CanGoBack() bool { return e.trailed.Get() > 0 }

// tapClose shows the design whose tap opened the design shown, as a tap
// closing it does; it does nothing when the user opened the design shown.
func (e *Editor) tapClose() {
	n := len(e.trail)
	if n == 0 {
		return
	}
	back := e.trail[n-1]
	if back.path == e.shown().path {
		e.setTrail(e.trail[:n-1])
		e.focusOn(back.id)
		return
	}
	d, err := e.load(back.path)
	if err != nil {
		e.setTrail(nil)
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).OpenFailed(err.Error())})
		return
	}
	e.openDoc(d)
	if e.shown().path == back.path {
		e.setTrail(e.trail[:n-1])
		e.focusOn(back.id)
	}
}

// name is the document's file name.
func (d *document) name() string {
	if d.path == "" {
		return ""
	}
	return d.e.tree().base(d.path)
}

// unread says the document's file never parsed, so it holds nothing to
// show, edit or save; a caller reading it follows.
func (d *document) unread() bool { return d.broken.Get() != "" && d.doc.Get().Kind == "" }

// FocusDesign has the canvas show the design with id of the file shown, as a tap opening it does, or the whole file for "", which a file that never parsed shows too. It fails when no file shows or it has no such design.
func (e *Editor) FocusDesign(id string) error {
	d := e.shown()
	if d.path == "" {
		return errors.New("no file is open")
	}
	if id != "" {
		f, err := d.readable()
		if err != nil {
			return err
		}
		if f.Kind == flowfile.Chart {
			return fmt.Errorf("%s holds flows, not designs", d.name())
		}
		if _, ok := f.Screen(id); !ok {
			return fmt.Errorf("%s has no design %s; it holds %s", d.name(), id, ids(f))
		}
	}
	e.history.Clear()
	e.historyRev.Update(func(n int) int { return n + 1 })
	e.previewMode.Set(false)
	e.previewState.Reset()
	e.multiSelected.Set(nil)
	e.cx.Batch(func() {
		e.page.Set("")
		e.focusOn(id)
	})
	return nil
}

// SelectElement selects the element at path, such as 0.2.1, of the design with the ID design of the file shown, as a click on it does; design may be "" in a file of one. It fails, selecting nothing new, when there is no such element.
func (e *Editor) SelectElement(design, path string) error {
	d := e.shown()
	f, err := d.readable()
	if err != nil {
		return err
	}
	if f.Kind == flowfile.Chart {
		return fmt.Errorf("%s holds flows, whose nodes are selected rather than elements", d.name())
	}
	screen, err := d.named(design, len(f.Screens), func(i int) string { return f.Screens[i].ID })
	if err != nil {
		return err
	}
	key := elementKey(screen, path)
	if _, ok := elementOf(f, key); !ok {
		return fmt.Errorf("%s has no element %s", which(f, f.Screens[screen].ID), path)
	}
	e.page.Set("")
	d.show(location{element: key})
	return nil
}

// SelectNode selects the node with id of the flow with the ID flow of the file shown, and reveals it, as a click on it does; flow may be "" in a file of one. It fails, selecting nothing new, when there is no such node.
func (e *Editor) SelectNode(flow, id string) error {
	d := e.shown()
	f, err := d.readable()
	if err != nil {
		return err
	}
	if f.Kind != flowfile.Chart {
		return fmt.Errorf("%s holds %ss, whose elements are selected rather than nodes", d.name(), f.Kind)
	}
	i, err := d.named(flow, len(f.Flows), func(i int) string { return f.Flows[i].ID })
	if err != nil {
		return err
	}
	key := nodeKey(i, id)
	if _, ok := nodeOf(f, key); !ok {
		return fmt.Errorf("%s has no node %s", which(f, f.Flows[i].ID), id)
	}
	e.page.Set("")
	d.show(location{node: key})
	return nil
}

// ClearSelection selects nothing in the file shown.
func (e *Editor) ClearSelection() { e.shown().show(location{}) }

// readable is the document's file, or why there is none to act on: no file shows, or it never parsed.
func (d *document) readable() (flowfile.File, error) {
	switch {
	case d.path == "":
		return flowfile.File{}, errors.New("no file is open")
	case d.broken.GetUntracked() != "" && d.doc.GetUntracked().Kind == "":
		return flowfile.File{}, fmt.Errorf("%s has never parsed", d.name())
	}
	return d.doc.GetUntracked(), nil
}

// named is the index of the design or flow with id among the n of the document, whose IDs id gives; "" names the only one.
func (d *document) named(id string, n int, idOf func(int) string) (int, error) {
	f := d.doc.GetUntracked()
	if n == 0 {
		return 0, fmt.Errorf("%s holds no %ss", d.name(), f.Kind)
	}
	if id == "" {
		if n > 1 {
			return 0, fmt.Errorf("%s holds several %ss, %s; name one", d.name(), f.Kind, ids(f))
		}
		return 0, nil
	}
	for i := range n {
		if idOf(i) == id {
			return i, nil
		}
	}
	return 0, fmt.Errorf("%s has no %s %s; it holds %s", d.name(), f.Kind, id, ids(f))
}

// ids lists the IDs of f's designs or flows.
func ids(f flowfile.File) string {
	var out []string
	for _, s := range f.Screens {
		out = append(out, s.ID)
	}
	for _, d := range f.Flows {
		out = append(out, d.ID)
	}
	return strings.Join(out, ", ")
}

// at is what the user selected.
func (d *document) at() location {
	return location{node: d.selected.GetUntracked(), element: d.element.GetUntracked()}
}

// show selects the node of l, and the element, dropping what is gone.
func (d *document) show(l location) {
	f := d.doc.GetUntracked()
	if _, ok := nodeOf(f, l.node); !ok {
		l.node = ""
	}
	if _, ok := elementOf(f, l.element); !ok {
		l.element = ""
	}
	d.e.cx.Batch(func() {
		d.selected.Set(l.node)
		d.element.Set(l.element)
	})
	if l.node != "" && d.e.shown() == d {
		d.e.cx.Post(func() { d.e.revealNode(l.node) })
	}
}

// change replaces the document with an edit of it, which undo reverts.
// Consecutive changes of one nonempty group, such as an assistant's
// turn, undo together.
func (d *document) change(f flowfile.File, group string) {
	before := d.doc.GetUntracked()
	beforeText, afterText := before.Format(), f.Format()
	joined := group != "" && group == d.group && len(d.undos.GetUntracked()) > 0
	d.group = group
	if d.e != nil && d.e.history != nil {
		if joined {
			d.e.history.BeginCoalesce(group)
		}
		d.e.recordHistory(group, d.path, beforeText, afterText)
		if joined {
			d.e.history.EndCoalesce()
		}
	}
	d.e.cx.Batch(func() {
		if !joined {
			undos := append(d.undos.GetUntracked(), before)
			if len(undos) > historyLimit {
				undos = undos[len(undos)-historyLimit:]
			}
			d.undos.Set(undos)
		}
		d.redos.Set(nil)
		d.doc.Set(f)
		d.dirty.Set(true)
		d.show(d.at())
	})
}

func (d *document) undo() {
	if d.e != nil && d.e.history != nil && d.e.history.CanUndo() && len(d.undos.GetUntracked()) > 0 {
		if snap, ok := d.e.history.Undo(); ok && snap.Path != d.path {
			if err := d.e.applyHistorySnapshot(snap.Path, snap.Before); err == nil {
				d.e.historyRev.Update(func(n int) int { return n + 1 })
				return
			}
		} else if ok {
			d.e.historyRev.Update(func(n int) int { return n + 1 })
		}
	}
	d.step(d.undos, d.redos)
}

func (d *document) redo() {
	if d.e != nil && d.e.history != nil && d.e.history.CanRedo() && len(d.redos.GetUntracked()) > 0 {
		if snap, ok := d.e.history.Redo(); ok && snap.Path != d.path {
			if err := d.e.applyHistorySnapshot(snap.Path, snap.After); err == nil {
				d.e.historyRev.Update(func(n int) int { return n + 1 })
				return
			}
		} else if ok {
			d.e.historyRev.Update(func(n int) int { return n + 1 })
		}
	}
	d.step(d.redos, d.undos)
}

// step moves the document from one history stack to the other.
func (d *document) step(from, to *core.Signal[[]flowfile.File]) {
	list := from.GetUntracked()
	if len(list) == 0 || d.e.locked() {
		return
	}
	d.group = ""
	d.e.cx.Batch(func() {
		to.Set(append(to.GetUntracked(), d.doc.GetUntracked()))
		from.Set(list[: len(list)-1 : len(list)-1])
		d.doc.Set(list[len(list)-1])
		d.dirty.Set(true)
		d.show(d.at())
	})
}

func (e *Editor) recordHistory(label, path, before, after string) {
	if e.history == nil || before == after {
		return
	}
	e.history.Record(EditSnapshot{Label: label, Path: path, Before: before, After: after})
	if e.historyRev != nil {
		e.historyRev.Update(func(n int) int { return n + 1 })
	}
}

func (e *Editor) applyHistorySnapshot(path, content string) error {
	if path == "" {
		return errors.New("empty history path")
	}
	d := e.shown()
	if d.path != "" && (d.path == path || sameFile(d.path, path)) {
		f, err := flowfile.Parse(content)
		if err != nil {
			return err
		}
		e.cx.Batch(func() {
			d.doc.Set(f)
			d.dirty.Set(true)
			d.show(d.at())
		})
		return nil
	}
	if err := writeFile(path, content); err != nil {
		return err
	}
	if strings.HasSuffix(path, flowfile.BoardFile) && e.boardRev != nil {
		e.boardRev.Update(func(n int) int { return n + 1 })
	}
	e.scanNow()
	return nil
}

// Undo and Redo step through the unified history (active document, board,
// variables, and MCP edits).
func (e *Editor) Undo() {
	if e.locked() {
		return
	}
	d := e.shown()
	if e.page.GetUntracked() == "" && len(d.undos.GetUntracked()) > 0 {
		d.undo()
		return
	}
	if e.history != nil {
		if snap, ok := e.history.Undo(); ok {
			if err := e.applyHistorySnapshot(snap.Path, snap.Before); err != nil {
				e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: err.Error()})
			}
			e.historyRev.Update(func(n int) int { return n + 1 })
			return
		}
	}
	d.undo()
}

func (e *Editor) Redo() {
	if e.locked() {
		return
	}
	d := e.shown()
	if e.page.GetUntracked() == "" && len(d.redos.GetUntracked()) > 0 {
		d.redo()
		return
	}
	if e.history != nil {
		if snap, ok := e.history.Redo(); ok {
			if err := e.applyHistorySnapshot(snap.Path, snap.After); err != nil {
				e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: err.Error()})
			}
			e.historyRev.Update(func(n int) int { return n + 1 })
			return
		}
	}
	d.redo()
}

// SaveChanges saves the changes of the document shown, and says none
// are left unsaved.
func (e *Editor) SaveChanges() bool {
	if e.opts.Files != nil {
		return true
	}
	d := e.shown()
	return !d.dirty.GetUntracked() || d.gone || e.save(d)
}

// Save writes the document shown to its file.
func (e *Editor) Save() {
	if e.opts.Files != nil {
		return
	}
	if !e.empty() && !core.Untracked(e.cx, e.shown().unread) && e.save(e.shown()) {
		e.toasts.Show(ui.ToastContent{Type: ui.ToastSuccess, Title: locales.For(e.cx).Saved()})
	}
}

// save writes d to its file, and says it did. A document whose file
// never parsed leaves the file as it is.
func (e *Editor) save(d *document) bool {
	if err := e.store(d); err != nil {
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).SaveFailed(err.Error())})
		return false
	}
	return true
}

// store writes d to its file as save does, saying why it could not rather than telling the user.
func (e *Editor) store(d *document) error {
	if core.Untracked(e.cx, d.unread) {
		return nil
	}
	if err := writeFile(d.path, d.doc.GetUntracked().Format()); err != nil {
		return err
	}
	d.mark()
	d.gone = false
	d.dirty.Set(false)
	return nil
}

// writeFile replaces the file at path with text, leaving the old one whole if writing fails. The file keeps its permissions, and a new one gets those of a file an editor makes, rather than the temporary file's, which only its owner may read.
func writeFile(path, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".scenra-*")
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	err = tmp.Chmod(mode)
	if err == nil {
		_, err = tmp.WriteString(text)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
		// A reader of either file can briefly block replacement on Windows.
		const sharingViolation = syscall.Errno(32)
		for range 5 {
			if runtime.GOOS != "windows" || !(errors.Is(err, fs.ErrPermission) || errors.Is(err, sharingViolation)) {
				break
			}
			time.Sleep(10 * time.Millisecond)
			err = os.Rename(tmp.Name(), path)
		}
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// The editor's state, which a caller reading it follows, such as to name
// the window or turn menu items on and off.

// Folder is the open folder, "" before one is.
func (e *Editor) Folder() string { return e.folder.Get() }

// Empty says no file is open.
func (e *Editor) Empty() bool { return e.empty() }

// Name is the file name of the document shown, "" while none is, and
// Path its path.
func (e *Editor) Name() string { return e.cur().name() }
func (e *Editor) Path() string { return e.cur().path }

// Contains says path is in the open folder's project or one nested in
// it, where OpenPath shows a file without opening another folder.
func (e *Editor) Contains(path string) bool {
	path = e.tree().abs(path)
	if e.root.Get() == "" {
		return false
	}
	_, ok := e.projectOf(path)
	return ok
}

// Scanned reports whether at least one scan of the open folder has completed.
func (e *Editor) Scanned() bool { return e.scanned.Get() }

// Refresh triggers an immediate background rescan of the open folder.
func (e *Editor) Refresh() { e.scanNow() }

// Title is the name the document shown gives itself, or else its file
// name without the extension, "" while none is open; or the page's
// while one shows.
func (e *Editor) Title() string {
	switch e.page.Get() {
	case pageComponents:
		return locales.For(e.cx).Components()
	case pageVariables:
		return locales.For(e.cx).Variables()
	case pageMotion:
		return locales.For(e.cx).MotionLab()
	case pageAudit:
		return locales.For(e.cx).DesignAudit()
	case pageBoard:
		return locales.For(e.cx).Board()
	}
	f := e.cur().doc.Get()
	if name := e.assets.Get().named(i18n.Language(e.cx), f.TitleKey(), f.Title()); name != "" {
		return name
	}
	return keyName(e.cur().name())
}

// Edited says the document shown changed since it was last saved, which
// showing another file or folder, sending a message or Save saves.
func (e *Editor) Edited() bool { return e.cur().dirty.Get() }

// File is the document shown.
func (e *Editor) File() flowfile.File { return e.cur().doc.Get() }

// CanUndo and CanRedo say the document shown or unified history has a change to
// undo or to redo, which it does not while the agent works.
func (e *Editor) CanUndo() bool {
	if e.historyRev != nil {
		e.historyRev.Get()
	}
	return (len(e.cur().undos.Get()) > 0 || (e.history != nil && e.history.CanUndo())) && !e.Working()
}
func (e *Editor) CanRedo() bool {
	if e.historyRev != nil {
		e.historyRev.Get()
	}
	return (len(e.cur().redos.Get()) > 0 || (e.history != nil && e.history.CanRedo())) && !e.Working()
}

// FlowOpen says the document shown holds flows, and LeftToRight that the
// flow ToggleDirection turns first points right.
func (e *Editor) FlowOpen() bool { return e.cur().doc.Get().Kind == flowfile.Chart }
func (e *Editor) LeftToRight() bool {
	f := e.cur().doc.Get()
	which := toggled(f, e.cur().selected.Get())
	return len(which) > 0 && f.Flows[which[0]].Direction == flowfile.Right
}

// ZoomIn, ZoomOut, Fit and ActualSize move the camera of the canvas
// shown: the components, a design or the flow chart.
func (e *Editor) ZoomIn()     { e.canvas().state.ZoomIn() }
func (e *Editor) ZoomOut()    { e.canvas().state.ZoomOut() }
func (e *Editor) Fit()        { e.canvas().fit() }
func (e *Editor) ActualSize() { e.canvas().actualSize() }

// canvas is the camera of the canvas shown, as the components cover the
// document and a design covers the flow pane.
func (e *Editor) canvas() *paneCamera {
	switch {
	case e.showcaseCanvas != nil:
		return e.showcaseCanvas
	case e.designCanvas != nil:
		return e.designCanvas
	case e.flowCanvas != nil:
		return e.flowCanvas
	}
	return &paneCamera{state: e.camera, size: func() core.Size { return core.Size{} }}
}

// paneCamera is a pane's camera and the pane's size. A pane whose tools and composer float over its canvas gives room, how far they reach into it from its top and bottom, and content, the size of what it shows, so fitting keeps the content clear of them: NSGo's camera fits within a margin the same on every edge.
type paneCamera struct {
	state   *camera.State
	size    func() core.Size
	room    func() (top, bottom core.Points)
	content func() core.Size
	// fitted is where fitting last put the camera, from the pane's middle, which the camera keeps as the pane resizes, and holds says it moved it there; the camera stays fitted while it is still there. part is the part of the content fitted, the whole when whole.
	fitted [3]float64
	holds  bool
	part   core.Bounds
	whole  bool
}

// fit shows the whole content clear of what floats over the pane.
func (c *paneCamera) fit() {
	if c.content == nil {
		c.state.Fit()
		return
	}
	size := c.content()
	if size.Width <= 0 || size.Height <= 0 {
		c.state.Fit()
		return
	}
	c.fitBounds(core.Bounds{Size: size})
	c.whole = true
}

// fitBounds shows b, a part of the content, as the camera's FitBounds does, in the part of the pane what floats over it leaves clear.
func (c *paneCamera) fitBounds(b core.Bounds) {
	part := b
	pane := c.size()
	var top, bottom core.Points
	if c.room != nil {
		top, bottom = c.room()
	}
	w, h := float64(b.Size.Width), float64(b.Size.Height)
	if top+bottom > 0 && pane.Width > 0 && pane.Height > 0 && w > 0 && h > 0 {
		// The camera's own fit at the zoom that leaves the room clear, which FitBounds keeps for bounds grown by the room in the content's points; camera.View has one margin for every edge (https://github.com/nsgo-dev/nsgo/issues/3594).
		m := float64(designFitMargin)
		// The camera holds its zoom at minZoom however little room is left, so the bounds grow by the room at that zoom, which centers the content in the room even when it cannot fit.
		zoom := max(min((float64(pane.Width)-2*m)/w, (float64(pane.Height-top-bottom)-2*m)/h, 1), minZoom)
		b.Origin.Y -= core.Points(float64(top) / zoom)
		b.Size.Height += core.Points(float64(top+bottom) / zoom)
	}
	c.state.FitBounds(b)
	c.fitted, c.holds, c.part, c.whole = c.placed(), true, part, false
}

// placed is where the camera is from the pane's middle, and its zoom.
func (c *paneCamera) placed() [3]float64 {
	size := c.size()
	x, y, zoom := c.state.Camera()
	return [3]float64{x - float64(size.Width)/2, y - float64(size.Height)/2, zoom}
}

// stays says the camera is still where fitting put it.
func (c *paneCamera) stays() bool {
	if !c.holds {
		return false
	}
	at := c.placed()
	for i := range at {
		if math.Abs(at[i]-c.fitted[i]) > 1e-6 {
			return false
		}
	}
	return true
}

// refit fits the content again while the camera stays fitted, as the pane, the content or the room change size, which NSGo's camera does on its own only for its own fit.
func (c *paneCamera) refit() {
	switch {
	case !c.state.Moved(), c.whole && c.stays():
		c.fit()
	case c.stays():
		c.fitBounds(c.part)
	}
}

// mount keeps c in *at while the pane of cx shows.
func (c *paneCamera) mount(cx *core.Scope, at **paneCamera) {
	*at = c
	cx.Cleanup(func() {
		if *at == c {
			*at = nil
		}
	})
}

// actualSize shows the content at its size around the middle of the
// pane: a fit is no larger than the content's size, so fitting a point
// shows it at 100%.
func (c *paneCamera) actualSize() {
	size := c.size()
	x, y, zoom := c.state.Camera()
	mid := core.Point{X: core.Points((float64(size.Width)/2 - x) / zoom), Y: core.Points((float64(size.Height)/2 - y) / zoom)}
	c.state.FitBounds(core.Bounds{Origin: core.Point{X: mid.X - .5, Y: mid.Y - .5}, Size: core.Size{Width: 1, Height: 1}})
}

// PanelsHidden says the Window hides its sidebar and assistant, which TogglePanels or SetPanelsHidden shows again, so the workspace takes the window's width.
func (e *Editor) PanelsHidden() bool          { return e.panelsHidden.Get() }
func (e *Editor) TogglePanels()               { e.SetPanelsHidden(!e.panelsHidden.GetUntracked()) }
func (e *Editor) SetPanelsHidden(hidden bool) { e.panelsHidden.Set(hidden) }

// OutlinesHidden says components draw without the dashed line marking their bounds, which ToggleOutlines or SetOutlinesHidden draws again.
func (e *Editor) OutlinesHidden() bool          { return e.outlinesHidden.Get() }
func (e *Editor) ToggleOutlines()               { e.SetOutlinesHidden(!e.outlinesHidden.GetUntracked()) }
func (e *Editor) SetOutlinesHidden(hidden bool) { e.outlinesHidden.Set(hidden) }

// Wireframe says designs draw in wireframe mode, which ToggleWireframe and SetWireframe switch on and off.
func (e *Editor) Wireframe() bool      { return e.wireframe.Get() }
func (e *Editor) ToggleWireframe()     { e.SetWireframe(!e.wireframe.GetUntracked()) }
func (e *Editor) SetWireframe(on bool) { e.wireframe.Set(on) }

// DesignLocale is the language designs show in, "" to follow the app,
// which SetDesignLocale changes.
func (e *Editor) DesignLocale() string        { return e.designLocale.Get() }
func (e *Editor) SetDesignLocale(lang string) { e.designLocale.Set(lang) }

// DesignTheme is the appearance designs show in, core.AppearanceSystem
// to follow the app, which SetDesignTheme changes.
func (e *Editor) DesignTheme() core.Appearance     { return e.designTheme.Get() }
func (e *Editor) SetDesignTheme(a core.Appearance) { e.designTheme.Set(a) }

// shownLocale is the language designs show in: the one chosen in the
// toolbar when the project has a catalog for it, else the app's.
func (e *Editor) shownLocale(cx *core.Scope) string {
	if lang := e.designLocale.Get(); lang != "" && slices.Contains(e.langs.Get(), lang) {
		return lang
	}
	return i18n.Language(cx)
}

// ShowComponents shows every component of the open folder together, and
// Showcase says they show; choosing a file shows it again.
func (e *Editor) ShowComponents() {
	if e.folder.GetUntracked() != "" {
		e.page.Set(pageComponents)
	}
}
func (e *Editor) Showcase() bool { return e.page.Get() == pageComponents }

// The pages of a folder shown in place of the document.
const (
	pageComponents = "components"
	pageVariables  = "variables"
	pageMotion     = "motion"
	pageAudit      = "audit"
	pageBoard      = "board"
)

// PreviewMode reports whether live interactive preview mode is active.
func (e *Editor) PreviewMode() bool { return e.previewMode.Get() }

// TogglePreview toggles live interactive preview mode.
func (e *Editor) TogglePreview() { e.SetPreviewMode(!e.previewMode.GetUntracked()) }

// SetPreviewMode switches live interactive preview mode on or off.
func (e *Editor) SetPreviewMode(on bool) { e.previewMode.Set(on) }

// ResetPreview clears ephemeral interactive control, overlay, and navigation state.
func (e *Editor) ResetPreview() {
	if e.previewState != nil {
		e.previewState.Reset()
	}
}

// ShowBoard shows the infinite multi-screen project board, and BoardShown
// reports whether it is currently visible.
func (e *Editor) ShowBoard() {
	if e.folder.GetUntracked() != "" {
		e.page.Set(pageBoard)
	}
}
func (e *Editor) BoardShown() bool { return e.page.Get() == pageBoard }

// LayoutGrid returns the active canvas column overlay ("", "4", or "12").
func (e *Editor) LayoutGrid() string { return e.layoutGrid.Get() }

// SetLayoutGrid sets the canvas column overlay ("", "4", or "12").
func (e *Editor) SetLayoutGrid(mode string) {
	switch mode {
	case "", "4", "12":
		e.layoutGrid.Set(mode)
	}
}

// CycleLayoutGrid cycles the canvas column overlay between off, 4-col, and 12-col.
func (e *Editor) CycleLayoutGrid() {
	switch e.layoutGrid.GetUntracked() {
	case "":
		e.layoutGrid.Set("4")
	case "4":
		e.layoutGrid.Set("12")
	default:
		e.layoutGrid.Set("")
	}
}

// ShowVariables shows the open folder's variables, and VariablesShown
// says they show; choosing a file shows it again.
func (e *Editor) ShowVariables() {
	if e.folder.GetUntracked() != "" {
		e.page.Set(pageVariables)
	}
}
func (e *Editor) VariablesShown() bool { return e.page.Get() == pageVariables }

// ShowMotionLab shows the open folder's motion lab, and MotionLabShown
// says it shows; choosing a file shows it again.
func (e *Editor) ShowMotionLab() {
	if e.folder.GetUntracked() != "" {
		e.page.Set(pageMotion)
	}
}
func (e *Editor) MotionLabShown() bool { return e.page.Get() == pageMotion }

// ShowAudit shows the open folder's design audit, and AuditShown says
// it shows; choosing a file shows it again.
func (e *Editor) ShowAudit() {
	if e.folder.GetUntracked() != "" {
		e.page.Set(pageAudit)
	}
}
func (e *Editor) AuditShown() bool { return e.page.Get() == pageAudit }

// ShowExportDialog opens the multi-format export dialog.
func (e *Editor) ShowExportDialog() {
	if e.folder.GetUntracked() != "" {
		e.exportOpen.Set(true)
	}
}

// HasVariables says the open folder has a variables file.
func (e *Editor) HasVariables() bool {
	_, ok := e.assets.Get()[flowfile.VariablesFile]
	return ok
}

// HasComponents says the open folder has components.
func (e *Editor) HasComponents() bool { return len(componentEntries(e.files.Get())) > 0 }

// NewChat shows a new conversation about the folder, keeping the others
// in the assistant's list.
func (e *Editor) NewChat() { e.a.newChat() }

// FocusAssistant puts the focus in the assistant's composer, which shows the conversation.
func (e *Editor) FocusAssistant() { e.a.focus() }

// StopAssistant stops the agent of the conversation shown while it works.
func (e *Editor) StopAssistant() { e.a.stop() }

// FindInConversation shows the conversation and opens its find bar.
func (e *Editor) FindInConversation() {
	e.a.focus()
	if s := e.a.state; s != nil {
		s.OpenSearch()
	}
}
