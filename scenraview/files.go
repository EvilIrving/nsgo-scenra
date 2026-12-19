package scenraview

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// watchEvery is how often the editor looks whether the open files
// changed, as agents write them; fsWatchEvery is the gentler interval
// used when reading from Options.Files so remote filesystems are not spammed.
const (
	watchEvery   = 250 * time.Millisecond
	fsWatchEvery = 2 * time.Second
)

// stamp tells a file's versions apart.
type stamp struct {
	size int64
	mod  time.Time
}

// diffEvery is how often the editor asks Git what changed in the open
// folder, at most.
const diffEvery = 3 * time.Second

// scanEvery is how many times the editor looks at the open files for
// each time it reads the open folder for its Scenra files.
const scanEvery = 4

// sameScanCache reports whether two scan caches hold the exact same paths at
// the exact same file stamps, so watch can skip posting to the UI thread when
// nothing on disk changed.
func sameScanCache(a, b map[string]scanned) bool {
	return maps.EqualFunc(a, b, func(x, y scanned) bool { return x.stamp == y.stamp })
}

// watch reads the open files again as they change, and the open folder
// for its Scenra files, off the UI's goroutine, until the editor's scope
// ends.
func (e *Editor) watch() {
	done := make(chan struct{})
	e.cx.Cleanup(func() { close(done) })
	interval, scanMod := watchEvery, scanEvery
	if e.opts.Files != nil {
		interval, scanMod = fsWatchEvery, 1
	}
	checkShown := func() {
		e.mu.Lock()
		doc, path, prev, wasGone, dir := e.shownDoc, e.shownPath, e.shownStamp, e.shownGone, e.scanning
		e.mu.Unlock()
		if doc == nil || path == "" {
			return
		}
		t := e.treeFor(dir)
		info, err := t.statInfo(path)
		if errors.Is(err, fs.ErrNotExist) {
			e.cx.Post(func() {
				if e.shown() == doc {
					e.lost(doc)
				}
			})
			return
		}
		if err != nil {
			return
		}
		now := stamp{info.Size(), info.ModTime()}
		if now == prev || now == (stamp{}) {
			if wasGone {
				e.cx.Post(func() {
					if e.shown() == doc {
						doc.gone = false
						e.setShownGone(doc, false)
					}
				})
			}
			return
		}
		data, err := t.readFile(path)
		if err != nil {
			return
		}
		e.cx.Post(func() {
			if e.shown() == doc {
				e.applyReload(doc, now, data)
			}
		})
	}
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		var prevCache map[string]scanned
		var prevNested []string
		var prevTabs []sideTab
		var diffs, prevDiffs changes
		var diffed time.Time
		ticks, last := 0, ""
		for {
			forced := false
			select {
			case <-done:
				return
			case <-tick.C:
				checkShown()
				if ticks++; ticks%scanMod != 0 {
					continue
				}
			case <-e.rescan:
				forced = true
				checkShown()
			}
			e.mu.Lock()
			dir, sub, cache := e.scanning, e.sub, e.scanCache
			e.mu.Unlock()
			if dir == "" {
				continue
			}
			t := e.treeFor(dir)
			root := t.projectRoot(dir, sub)
			files, parts, pics, nextCache, docs, nested := t.scan(root, cache)
			e.mu.Lock()
			if e.scanning == dir && e.sub == sub {
				e.scanCache = nextCache
			}
			e.mu.Unlock()
			proj := t.projectDir(dir)
			tabs := t.tabsOf(proj, t.projectsIn(proj))
			first := root != last
			last = root
			// Git runs less often than the scan, as commits change what
			// it tells without changing the files; never on Options.Files.
			if e.opts.Files == nil && (first || time.Since(diffed) >= diffEvery) {
				diffs, diffed = gitChanges(root), time.Now()
			}
			if !first && !forced &&
				sameScanCache(prevCache, nextCache) &&
				slices.Equal(nested, prevNested) &&
				slices.Equal(tabs, prevTabs) &&
				sameChanges(diffs, prevDiffs) {
				continue
			}
			prevCache, prevNested, prevTabs, prevDiffs = nextCache, nested, tabs, diffs
			found := diffs
			e.cx.Post(func() { e.scannedFiles(dir, sub, root, files, nested, tabs, parts, docs, pics, found, first) })
		}
	}()
}

// mark notes the version of d's file the document holds, after reading
// or writing it.
func (d *document) mark() {
	if d.path != "" {
		st, _ := d.e.tree().stat(d.path)
		d.setStamp(st)
	}
}

// reload reads d's file again when it changed since it was last read or
// written, as an agent writing it does. The user's unsaved changes keep
// the document as it is. A file that does not parse leaves the document
// alone and tells of the error once, which the agent hears through the
// server too; the workspace tells of it while the file never parsed. A
// document that never parsed takes the file as it was opened, with no
// change to undo back to nothing.
func (e *Editor) reload(d *document) {
	path := d.path
	if path == "" {
		return
	}
	t := e.tree()
	info, err := t.statInfo(path)
	if errors.Is(err, fs.ErrNotExist) {
		e.lost(d)
		return
	}
	d.gone = false
	e.setShownGone(d, false)
	if d.dirty.GetUntracked() || err != nil {
		return
	}
	now := stamp{info.Size(), info.ModTime()}
	if now == d.stamp || now == (stamp{}) {
		return
	}
	data, err := t.readFile(path)
	if err != nil {
		return
	}
	e.applyReload(d, now, data)
}

// applyReload applies file bytes read at stamp now to document d on the UI
// goroutine.
func (e *Editor) applyReload(d *document, now stamp, data []byte) {
	d.gone = false
	e.setShownGone(d, false)
	if d.dirty.GetUntracked() {
		return
	}
	if now == d.stamp || now == (stamp{}) {
		return
	}
	d.setStamp(now)
	f, err := flowfile.Parse(string(data))
	unread := core.Untracked(e.cx, d.unread)
	if err != nil {
		if d.broken.GetUntracked() != err.Error() {
			d.broken.Set(err.Error())
			if !unread {
				e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).OpenFailed(err.Error())})
			}
		}
		return
	}
	if unread {
		e.cx.Batch(func() {
			d.broken.Set("")
			d.doc.Set(f)
			e.reloads.Update(func(n int) int { return n + 1 })
		})
		e.cx.Post(e.camera.Fit)
		return
	}
	d.broken.Set("")
	if f.Format() == d.doc.GetUntracked().Format() {
		return
	}
	e.cx.Batch(func() {
		d.change(f, e.a.group())
		d.dirty.Set(false)
		e.reloads.Update(func(n int) int { return n + 1 })
	})
}

// lost tells that the file of the document shown was moved or deleted, as an agent moving a file does, once. A document without changes closes, as there is nothing left to show, leaving a page over it showing; one with changes stays, which leaving drops and saving writes back where it was.
func (e *Editor) lost(d *document) {
	if d.gone || d != e.shown() {
		return
	}
	d.gone = true
	e.setShownGone(d, true)
	tr := locales.For(e.cx)
	name := keyName(d.name())
	if !d.dirty.GetUntracked() {
		e.cx.Batch(func() {
			e.setTrail(nil)
			e.setActive(nil)
		})
		e.toasts.Show(ui.ToastContent{Type: ui.ToastWarning, Title: tr.FileGone(name)})
		return
	}
	e.toasts.Show(ui.ToastContent{Type: ui.ToastWarning, Title: tr.FileGoneEdited(name), Action: tr.Restore(), OnAction: func() {
		if d == e.shown() && d.gone {
			e.Save()
		}
	}})
}

// saveQuietly writes the document shown to its file when the user
// changed it, without telling of it, so what an agent reads is what the
// user sees.
func (e *Editor) saveQuietly() { e.SaveChanges() }

// locked says the user cannot change the documents now, as the agent is
// at work in the folder.
func (e *Editor) locked() bool { return e.a.busy() }

// agentAtWork says an agent of any of the folder's conversations is at work now, as the backend has it for the one shown, for actions to check.
func (e *Editor) agentAtWork() bool { return e.a.busy() || core.Untracked(e.cx, e.a.anyWorking) }

// Write replaces the Scenra file at path, relative to the project shown with slashes, with data, or makes it, as an agent writing it does, so the editor shows it at once: the file shown reads it again as a change undo reverts, and a file made where the sidebar lists it shows. It fails, writing nothing, on a path outside the project, through a link too, on data that does not parse, and while the file shown has changes the user has not saved, which it would otherwise read only once they save. It runs on the UI goroutine.
func (e *Editor) Write(path string, data []byte) error {
	_, _, err := e.write(path, data)
	return err
}

// write is Write, telling the file's absolute path and whether it made it.
func (e *Editor) write(path string, data []byte) (string, bool, error) {
	abs, rel, err := e.target(path)
	if err != nil {
		return "", false, err
	}
	if _, err := flowfile.Parse(string(data)); err != nil {
		return "", false, fmt.Errorf("%s was not written, as what it was given does not parse: %w", rel, err)
	}
	d := e.shown()
	// Another name of the file shown, such as a link to it in the project or one differing in case where the file system ignores case, writes the file shown, keeping the link and the user's unsaved changes alike.
	if d.path != "" && d.path != abs && sameFile(d.path, abs) {
		abs = d.path
	}
	if d.path == abs && d.dirty.GetUntracked() {
		return "", false, fmt.Errorf("%s has changes the user has not saved", rel)
	}
	_, err = os.Stat(abs)
	made := errors.Is(err, fs.ErrNotExist)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", false, err
	}
	if err := writeFile(abs, string(data)); err != nil {
		return "", false, err
	}
	if d.path == abs {
		// The file's stamp may not change within the clock's resolution, so it reads again whatever it holds.
		d.setStamp(stamp{})
		e.reload(d)
	}
	e.scanNow()
	if made && inLayout(rel) {
		if err := e.OpenPath(abs); err != nil {
			return abs, made, err
		}
	}
	return abs, made, nil
}

// sameFile says the paths a and b name one file that exists.
func sameFile(a, b string) bool {
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// target is the absolute path of the Scenra file at path, relative to the project shown with slashes, and that path cleaned, or why it is no file Write may write.
func (e *Editor) target(path string) (string, string, error) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "", "", errors.New("no folder is open")
	}
	root := projectRoot(dir, e.project.GetUntracked())
	local := filepath.FromSlash(path)
	if filepath.IsAbs(path) || !filepath.IsLocal(local) {
		return "", "", fmt.Errorf("%s is not a path in %s, the project Scenra shows of the folder, such as main.scenra", path, root)
	}
	rel := filepath.ToSlash(filepath.Clean(local))
	if filepath.Ext(rel) != ".scenra" {
		return "", "", fmt.Errorf("%s is not a Scenra file", rel)
	}
	abs := filepath.Join(root, local)
	if !within(realPath(root), realPath(abs)) {
		return "", "", fmt.Errorf("%s leads out of %s through a link", rel, root)
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return "", "", fmt.Errorf("%s is a folder", rel)
	}
	return abs, rel, nil
}

// problemsOf has done hear the problems of the Scenra file at path, absolute, in the project shown, as get_view tells them, including 3D model checks and how its designs lay out; read hears them first, before layout and model checks finish.
func (e *Editor) problemsOf(path string, read, done func(string)) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		read("No folder is open in Scenra.\n")
		done("No folder is open in Scenra.\n")
		return
	}
	root, files, parts, pics := e.readFolder(dir)
	rel := e.relTo(root, path)
	if !slices.ContainsFunc(files, func(f fileView) bool { return f.path == rel }) {
		// A file of a project nested in the one shown is that project's, which CheckWith tells of off the UI goroutine.
		models := e.opts.Models
		read("Checking " + rel + "…\n")
		go func() {
			text, _, err := CheckedWith(path, CheckOptions{Models: models})
			if err != nil {
				text = err.Error() + "\n"
			}
			e.cx.Post(func() { done(text) })
		}()
		return
	}
	keep := func(f fileView) bool { return f.path == rel }
	text := problems(files, parts, pics, e.designs.GetUntracked(), keep)
	used := usedModels(files, pics, keep)
	tell := func(text string) string {
		if text == "" {
			return "No problems found.\n"
		}
		return text
	}
	var targets []layoutTarget
	for _, f := range files {
		if f.path == rel {
			targets = targetsOf(f.path, f.file, e.allDesigns())
		}
	}
	e.gatherAsync(root, text, used, targets, func(s string) { read(tell(s)) }, func(s string) { done(tell(s)) })
}

// Working says the agent is at work in the folder, while which the user
// cannot change its files; a caller reading it follows.
func (e *Editor) Working() bool { return e.a.working() }

// AgentsWorking says an agent of any of the folder's conversations is at work, the one shown or another the user left running, which closing the folder would stop; a caller reading it follows.
func (e *Editor) AgentsWorking() bool { return e.a.anyWorking() }

// viewOf is what the Server tells an agent: what the user sees of the
// open folder, and the problems of its files, without how they lay out,
// with all the notes.
func (e *Editor) viewOf() string { return e.viewNoting(NotesAll) }

// viewNoting is what viewOf tells, with the notes notes says.
func (e *Editor) viewNoting(notes string) string {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "No folder is open in Scenra.\n"
	}
	root, files, parts, pics := e.readFolder(dir)
	return view(dir, root, e.nested.GetUntracked(), files, parts, pics, e.designs.GetUntracked(), notes)
}

// viewLaidOut has done hear what viewNoting tells, the problems of the 3D models its designs use, and what is wrong
// with how the folder's designs and components lay out; read hears what
// viewNoting tells first, before layout and model checks finish.
func (e *Editor) viewLaidOut(notes string, read, done func(string)) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		read(e.viewNoting(notes))
		done(e.viewNoting(notes))
		return
	}
	root, files, parts, pics := e.readFolder(dir)
	text := view(dir, root, e.nested.GetUntracked(), files, parts, pics, e.designs.GetUntracked(), notes)
	used := usedModels(files, pics, func(fileView) bool { return true })
	ds := e.allDesigns()
	var targets []layoutTarget
	for _, f := range files {
		targets = append(targets, targetsOf(f.path, f.file, ds)...)
	}
	e.gatherAsync(root, text, used, targets, read, done)
}

// gatherAsync runs layout probing on the UI goroutine and 3D model checking off the UI goroutine in parallel, invoking read immediately with base (and a note when model checking is running) and done once both finish.
func (e *Editor) gatherAsync(root, base string, used []usedModel, targets []layoutTarget, read, done func(string)) {
	_, checksModels := e.opts.Models.(ModelChecker)
	if !checksModels || len(used) == 0 {
		read(base)
		e.layOut(targets, func(out []laidOut) {
			if out == nil {
				done(base)
				return
			}
			done(base + layoutSection(out))
		})
		return
	}
	var names []string
	for _, u := range used {
		names = append(names, u.rel)
	}
	pendingNote := fmt.Sprintf("Still checking 3D models (%s); call %s again shortly for their problems.\n", strings.Join(names, ", "), ToolView)
	read(base + pendingNote)

	layoutDone, modelsDone := false, false
	var layoutText, modelText string
	finish := func() {
		if layoutDone && modelsDone {
			done(base + modelText + layoutText)
		}
	}
	e.layOut(targets, func(out []laidOut) {
		if out != nil {
			layoutText = layoutSection(out)
		}
		layoutDone = true
		if !modelsDone {
			read(base + pendingNote + layoutText)
		}
		finish()
	})
	models := e.opts.Models
	// Use the editor's scope context so a slow sculpt check finishes populating its cache even if the caller's wait timer fires first.
	ctx := e.cx.Context()
	go func() {
		mt := checkUsedModels(ctx, root, models, used)
		e.cx.Post(func() {
			if e.cx.Disposed() {
				return
			}
			modelText = mt
			modelsDone = true
			finish()
		})
	}()
}

// layoutOf has done hear how the designs of the file at path, relative
// to the open folder, lay out, only that with id when it is set, or its
// component, as variant draws it when set; or what is wrong. Only the
// element at the path element and what it holds tell, when it is set,
// down to depth levels under it unless depth is negative.
func (e *Editor) layoutOf(path, id, variant string, element string, depth int, done func(text string, failed bool)) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		done("No folder is open in Scenra.", true)
		return
	}
	_, files, _, _ := e.readFolder(dir)
	i := slices.IndexFunc(files, func(f fileView) bool { return f.path == path || f.path == path+".scenra" })
	if i < 0 {
		done(fmt.Sprintf("There is no Scenra file %s in the open folder.", path), true)
		return
	}
	f := files[i]
	if f.file.Kind == "" || f.file.Kind == flowfile.Chart {
		done(fmt.Sprintf("%s holds no design or component to lay out.", f.path), true)
		return
	}
	var targets []layoutTarget
	for _, t := range targetsOf(f.path, f.file, e.allDesigns()) {
		switch {
		case t.component != "" && t.variant != variant:
		case t.component == "" && id != "" && !strings.HasSuffix(t.name, "#"+id) && !(id == f.file.Screens[0].ID && !f.file.Several()):
		default:
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		done(fmt.Sprintf("%s has no design %q or variant %q.", f.path, id, variant), true)
		return
	}
	e.layOut(targets, func(out []laidOut) {
		if out == nil {
			done("Scenra could not lay the file out, as no workspace shows it.", true)
			return
		}
		var b strings.Builder
		for _, l := range out {
			text, ok := layoutText(l, element, depth)
			if !ok {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(text)
		}
		if b.Len() == 0 {
			done(fmt.Sprintf("%s has no element %s; get_layout without element lists the paths there are.", f.path, element), true)
			return
		}
		done(b.String(), false)
	})
}

// readFolder reads the project of the open folder dir again, as an agent
// may just have written it: the project's folder, its files as the
// server tells of them, its components and its pictures.
func (e *Editor) readFolder(dir string) (string, []fileView, components, assets) {
	var files []fileView
	// What the agent just wrote counts.
	e.reload(e.shown())
	sub := e.project.GetUntracked()
	t := e.treeFor(dir)
	root := t.projectRoot(dir, sub)
	e.mu.Lock()
	cache := e.scanCache
	e.mu.Unlock()
	found, parts, pics, nextCache, docs, nested := t.scan(root, cache)
	e.mu.Lock()
	if e.scanning == dir && e.sub == sub {
		e.scanCache = nextCache
	}
	e.mu.Unlock()
	e.scannedFiles(dir, sub, root, found, nested, nil, parts, docs, pics, e.changes.GetUntracked(), false)
	shown := e.shown()
	for _, en := range found {
		path := t.joinRel(root, en.path)
		fv := fileView{path: en.path}
		if c, ok := nextCache[path]; ok {
			if c.file != nil {
				fv.file = *c.file
			} else {
				fv.broken = c.err
			}
		} else {
			fv = t.fileViewOf(root, en)
		}
		if shown.path == path {
			at := shown.at()
			fv.file, fv.broken, fv.shown, fv.unsaved = shown.doc.GetUntracked(), shown.broken.GetUntracked(), &at, shown.dirty.GetUntracked()
		}
		files = append(files, fv)
	}
	return root, files, parts, pics
}

// fileViewOf is the Scenra file en a scan of root found, as the server
// tells of it, read from the device.
func fileViewOf(root string, en entry) fileView { return disk.fileViewOf(root, en) }

func (t tree) fileViewOf(root string, en entry) fileView {
	fv := fileView{path: en.path}
	if f, err := t.readFlow(t.joinRel(root, en.path)); err != nil {
		fv.broken = err.Error()
	} else {
		fv.file = f
	}
	return fv
}
