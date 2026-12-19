package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// scenraExt is the extension of the Scenra files the app opens.
const scenraExt = ".scenra"

// errNotScenra is why a file other than a Scenra file does not open, and errNotLocal why a dropped URL naming no file on this computer does not.
var (
	errNotScenra = errors.New("not a folder or Scenra file")
	errNotLocal  = errors.New("not a local file")
)

// The storage keys of the tabs open at quit, and of the one shown, by its
// folder.
const (
	keyTabs  = "tabs"
	keyShown = "tabs.shown"
)

// closedLimit is how many closed tabs Reopen Closed Tab remembers.
const closedLimit = 20

// tab is a folder open beside the home page, in an editor of its own
// whose scope lasts until the tab closes, so each folder keeps its
// document, history and conversations.
type tab struct {
	folder string
	cx     *core.Scope
	e      *scenraview.Editor
}

// savedTab is what opens a tab again: its folder and the file shown.
type savedTab struct {
	Folder string `json:"folder"`
	File   string `json:"file,omitempty"`
}

// tabs are the window's tabs after the home page, which is always first.
type tabs struct {
	cx     *core.Scope
	toasts *ui.Toaster
	open   *core.Signal[[]*tab]
	// shown is the tab shown, nil for the home page.
	shown *core.Signal[*tab]
	// editor is an editor of the folder, made in the tab's scope.
	editor func(cx *core.Scope, folder string) *scenraview.Editor
	recent *recents
	// models draws the 3D models of the recent folders' covers.
	models scenraview.Models
	// closed are the tabs closed in this run, the latest last, which Reopen Closed Tab opens again.
	closed *core.Signal[[]savedTab]
	// asking is set while the user is asked whether to stop agents at work, so another close or quit meanwhile asks no second time.
	asking bool
	// stopping is set once the user agreed to stop the agents at work as the window closes or the app quits, so the close or quit that follows asks no more.
	stopping bool
}

func newTabs(cx *core.Scope, toasts *ui.Toaster, recent *recents, models scenraview.Models, editor func(cx *core.Scope, folder string) *scenraview.Editor) *tabs {
	t := &tabs{cx: cx, toasts: toasts, recent: recent, models: models, editor: editor,
		open: core.NewSignalFunc(cx, []*tab(nil), slices.Equal[[]*tab]), shown: core.NewSignal[*tab](cx, nil),
		closed: core.NewSignalFunc(cx, []savedTab(nil), slices.Equal[[]savedTab])}
	t.restore()
	// The tabs and their files open again at the next start.
	cx.Effect(func() {
		var saved []savedTab
		for _, tb := range t.open.Get() {
			saved = append(saved, savedTab{Folder: tb.folder, File: tb.e.Path()})
		}
		shown := ""
		if tb := t.shown.Get(); tb != nil {
			shown = tb.folder
		}
		core.Untracked(cx, func() bool {
			st := cx.Storage()
			data, _ := json.Marshal(saved)
			st.SetItem(keyTabs, string(data))
			st.SetItem(keyShown, shown)
			return true
		})
	})
	return t
}

// restore opens the tabs kept at the last quit whose folders are still
// there, and shows the one shown then, leaving the recent folders in the
// order the user last opened them.
func (t *tabs) restore() {
	st := t.cx.Storage()
	data, _ := st.GetItem(keyTabs)
	var saved []savedTab
	json.Unmarshal([]byte(data), &saved)
	shown, _ := st.GetItem(keyShown)
	for _, s := range saved {
		if info, err := os.Stat(s.Folder); err != nil || !info.IsDir() {
			continue
		}
		tb := t.add(s.Folder)
		if s.File != "" && tb.e.Contains(s.File) {
			tb.e.OpenPath(s.File)
		}
		if s.Folder == shown {
			t.shown.Set(tb)
		}
	}
}

// editorShown is the editor of the tab shown, nil on the home page, which
// a caller reading it follows.
func (t *tabs) editorShown() *scenraview.Editor {
	if tb := t.shown.Get(); tb != nil {
		return tb.e
	}
	return nil
}

// editors are the editors of the open tabs, for actions.
func (t *tabs) editors() []*scenraview.Editor {
	var out []*scenraview.Editor
	for _, tb := range t.open.GetUntracked() {
		out = append(out, tb.e)
	}
	return out
}

// add opens a tab of the folder dir after the others, without showing
// it.
func (t *tabs) add(dir string) *tab {
	// The tab's scope and all its editor makes belong to the tabs, not to whatever view's handler opens it, such as a recent folder's card, which leaving the list would otherwise close the tab with.
	var cx *core.Scope
	t.cx.Run(func() { cx = t.cx.Child() })
	tb := &tab{folder: dir, cx: cx}
	cx.Run(func() {
		tb.e = t.editor(cx, dir)
		// The file shown is the folder's cover among the recent ones, and a document the system offers again.
		cx.Effect(func() {
			path := tb.e.Path()
			cx.Untrack(func() {
				t.recent.cover(dir, path)
				// Only files: macOS records no folders there (https://github.com/nsgo-dev/nsgo/issues/3596), so the folders themselves go in the app's own Open Recent and Dock menus.
				if path != "" {
					desktop.AddRecentFile(cx, path)
				}
			})
		})
	})
	t.open.Set(append(slices.Clone(t.open.GetUntracked()), tb))
	return tb
}

// openFolder shows the tab of the folder dir, opening one first unless
// there is, on the file it showed last.
func (t *tabs) openFolder(dir string) *tab { return t.showFolder(dir, true) }

// showFolder is openFolder, where a new tab opens on the file the folder showed last only when last is set, as a caller opening a file of its own does not want.
func (t *tabs) showFolder(dir string, last bool) *tab {
	tb, err := t.folderTab(dir, last)
	if err != nil {
		t.failed(dir, err)
	}
	return tb
}

// folderTab is showFolder telling why the folder did not open rather than the user.
func (t *tabs) folderTab(dir string, last bool) (*tab, error) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = t.named(abs)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		if err == nil {
			err = fs.ErrNotExist
		}
		return nil, err
	}
	i := slices.IndexFunc(t.open.GetUntracked(), func(tb *tab) bool { return tb.folder == dir })
	var tb *tab
	t.cx.Batch(func() {
		file := t.recent.file(dir)
		if i >= 0 {
			tb = t.open.GetUntracked()[i]
		} else {
			tb = t.add(dir)
			if last && file != "" && tb.e.Contains(file) {
				tb.e.OpenPath(file)
			}
		}
		t.recent.touch(dir)
		t.shown.Set(tb)
	})
	return tb, nil
}

// failed tells that the folder or file at path, "" when the picker failed, did not open, in words the user reads rather than the system's, offering to forget a recent folder no longer there.
func (t *tabs) failed(path string, err error) {
	tr := locales.For(t.cx)
	name := filepath.Base(path)
	c := ui.ToastContent{Type: ui.ToastError}
	switch {
	case errors.Is(err, errNotLocal):
		c.Title = tr.NotLocalFile()
	case path == "":
		c.Title, c.Description = tr.OpenFolderFailed(), err.Error()
	case errors.Is(err, fs.ErrNotExist):
		c.Title = tr.PathGone(name)
		if t.recent.has(path) {
			c.Action, c.OnAction = tr.RemoveRecent(), func() { t.recent.remove(path) }
		}
	case errors.Is(err, errNotScenra):
		c.Title = tr.NotScenraFile(name)
	default:
		c.Title, c.Description = tr.OpenPathFailed(name), err.Error()
	}
	t.toasts.Show(c)
}

// openPath shows the folder at path in its tab, or the Scenra file at path in the tab whose project holds it, else in a new tab of its project; any other file fails with errNotScenra rather than opening the folder it is in. It tells why the path did not open rather than the user.
func (t *tabs) openPath(path string) error {
	_, err := t.showPath(path)
	return err
}

// showPath is openPath, returning the tab shown.
func (t *tabs) showPath(path string) (*tab, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = t.named(abs)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return t.folderTab(path, true)
	}
	if !strings.EqualFold(filepath.Ext(path), scenraExt) {
		return nil, errNotScenra
	}
	i := slices.IndexFunc(t.open.GetUntracked(), func(tb *tab) bool { return core.Untracked(t.cx, func() bool { return tb.e.Contains(path) }) })
	var tb *tab
	if i >= 0 {
		tb = t.open.GetUntracked()[i]
		t.shown.Set(tb)
	} else if tb, err = t.folderTab(scenraview.ProjectOf(path), false); err != nil {
		return nil, err
	}
	return tb, tb.e.OpenPath(path)
}

// named is the absolute path as the open tab whose folder holds it names it, the deepest such folder winning, or else path: a folder has several names, such as a link to it or /tmp and /private/tmp on macOS, and a tab knows it by the one it was opened by, so another name would open a second tab of the same files.
func (t *tabs) named(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	named, depth := path, -1
	for _, tb := range t.open.GetUntracked() {
		dir, err := filepath.EvalSymlinks(tb.folder)
		if err != nil || len(dir) <= depth {
			continue
		}
		if rel, err := filepath.Rel(dir, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			named, depth = filepath.Join(tb.folder, rel), len(dir)
		}
	}
	return named
}

// pick asks for a folder and shows its tab.
func (t *tabs) pick() {
	t.cx.PickDirectories(core.PickDirectoriesOptions{}, func(dirs []core.Directory, err error) {
		switch {
		case err != nil:
			t.failed("", err)
		case len(dirs) > 0 && dirs[0].Path != "":
			t.openFolder(dirs[0].Path)
		}
	})
}

// close closes tb once its changes are saved, showing the tab after it,
// else the one before or the home page, and stops its folder's agents,
// asking first while its agent works; it stays open when saving fails.
func (t *tabs) close(tb *tab) {
	if !core.Untracked(t.cx, tb.e.AgentsWorking) {
		t.closeNow(tb)
		return
	}
	tr := locales.For(t.cx)
	t.confirmStop(tr.StopTabTitle(filepath.Base(tb.folder)), tr.StopAndClose(), func(stop bool) {
		if stop {
			t.closeNow(tb)
		}
	})
}

// closeNow closes tb as close does, without asking.
func (t *tabs) closeNow(tb *tab) {
	open := t.open.GetUntracked()
	i := slices.Index(open, tb)
	// A tab closed while the user was asked about it is gone already.
	if i < 0 || !tb.e.SaveChanges() {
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
	// Its views go first, so none reads the editor once it is gone.
	t.cx.Post(tb.cx.Dispose)
}

// closeOthers closes every tab but tb, asking once first while an agent of theirs works.
func (t *tabs) closeOthers(tb *tab) {
	others := slices.DeleteFunc(slices.Clone(t.open.GetUntracked()), func(o *tab) bool { return o == tb })
	closeAll := func() {
		for _, o := range others {
			t.closeNow(o)
		}
	}
	if !slices.ContainsFunc(others, func(o *tab) bool { return core.Untracked(t.cx, o.e.AgentsWorking) }) {
		closeAll()
		return
	}
	tr := locales.For(t.cx)
	t.confirmStop(tr.StopWindowTitle(), tr.StopAndClose(), func(stop bool) {
		if stop {
			closeAll()
		}
	})
}

// canReopen says a tab closed in this run can open again; a caller reading it follows.
func (t *tabs) canReopen() bool { return len(t.closed.Get()) > 0 }

// reopen opens the tab closed last again, with the file it showed.
func (t *tabs) reopen() {
	closed := t.closed.GetUntracked()
	if len(closed) == 0 {
		return
	}
	s := closed[len(closed)-1]
	t.closed.Set(slices.Clone(closed[:len(closed)-1]))
	if tb := t.openFolder(s.Folder); tb != nil && s.File != "" && core.Untracked(t.cx, func() bool { return tb.e.Contains(s.File) }) {
		tb.e.OpenPath(s.File)
	}
}

// step shows the tab delta places after the one shown, the home page counting as the first, wrapping around at the ends.
func (t *tabs) step(delta int) {
	pages := append([]*tab{nil}, t.open.GetUntracked()...)
	i := slices.Index(pages, t.shown.GetUntracked())
	t.shown.Set(pages[((i+delta)%len(pages)+len(pages))%len(pages)])
}

// working says an open tab's agent is at work; a caller reading it follows.
func (t *tabs) working() bool {
	for _, tb := range t.open.Get() {
		if tb.e.AgentsWorking() {
			return true
		}
	}
	return false
}

// confirmStop asks the user whether to stop agents at work, titled title, with the action stopping them named action, and tells done the answer; while the user is asked already, done hears no at once.
func (t *tabs) confirmStop(title, action string, done func(stop bool)) {
	if t.asking {
		done(false)
		return
	}
	t.asking = true
	tr := locales.For(t.cx)
	base.ShowAlertDialog(t.cx, base.AlertDialog{Title: title, Description: tr.StopDetail(), Actions: []core.AlertAction{
		{Label: tr.Cancel(), Role: core.AlertCancel},
		{Label: action, Role: core.AlertDestructive},
	}}, func(label string) {
		t.asking = false
		done(label == action)
	})
}

// closeShown closes the tab shown, and the window on the home page.
func (t *tabs) closeShown() {
	if tb := t.shown.GetUntracked(); tb != nil {
		t.close(tb)
		return
	}
	t.cx.CloseWindow()
}

// saveAll saves the changes of every tab, and says none are left.
func (t *tabs) saveAll() bool {
	ok := true
	for _, e := range t.editors() {
		ok = e.SaveChanges() && ok
	}
	return ok
}
