package scenraview

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// The composer's attachments are files the user adds to a message with the picker, a drop on the composer's card or a paste, sent as paths in agio.Message.Files; agents get the images among them inline.

const (
	// maxAttachments and maxAttachmentSize bound a message's files, as agents take a few files of moderate size.
	maxAttachments          = 10
	maxAttachmentSize int64 = 20 << 20
	// pastedAge is how long pasted images stay in the cache, so the agent and the transcript can still read those a message sent.
	pastedAge = 7 * 24 * time.Hour
)

// attachment is a file waiting in the composer: pasted says the composer wrote it to pastedDir, so removing it unsent deletes it.
type attachment struct {
	path, name string
	size       int64
	image      bool
	pasted     bool
}

// pending are the files of the conversation shown, waiting to be sent.
type pending struct {
	cx     *core.Scope
	toasts *ui.Toaster
	files  *core.Signal[[]attachment]
}

func newPending(cx *core.Scope, toasts *ui.Toaster) *pending {
	return &pending{cx: cx, toasts: toasts, files: core.NewSignalFunc(cx, []attachment(nil), slices.Equal)}
}

// paths are the files' paths, as a message sends them.
func paths(files []attachment) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.path
	}
	return out
}

// fail tells the user why a file was not attached.
func (p *pending) fail(title string) {
	p.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: title})
}

// addPaths attaches the files at paths, skipping folders, files already attached, files too large and those past the limit, and saying why.
func (p *pending) addPaths(paths []string) {
	tr := locales.For(p.cx)
	files := slices.Clone(p.files.GetUntracked())
	full := false
	for _, path := range paths {
		name := filepath.Base(path)
		info, err := os.Stat(path)
		switch {
		case err != nil:
			p.fail(tr.AttachFailed(name))
			continue
		case info.IsDir():
			p.fail(tr.AttachFolder(name))
			continue
		case info.Size() > maxAttachmentSize:
			p.fail(tr.AttachTooLarge(int(maxAttachmentSize>>20), name))
			continue
		case slices.ContainsFunc(files, func(a attachment) bool { return a.path == path }):
			continue
		case len(files) >= maxAttachments:
			full = true
			continue
		}
		files = append(files, attachment{path: path, name: name, size: info.Size(), image: drawable(name)})
	}
	if full {
		p.fail(tr.AttachTooMany(maxAttachments))
	}
	p.files.Set(files)
}

// addURIs attaches the files URLs from a drop or a paste name.
func (p *pending) addURIs(uris []string) {
	tr := locales.For(p.cx)
	var paths []string
	for _, uri := range uris {
		f, err := core.FileFromURL(uri)
		if err == nil && f.Path != "" {
			paths = append(paths, f.Path)
			continue
		}
		// A folder is not a file, which FileFromURL refuses; say so by its name.
		if u, perr := url.Parse(uri); perr == nil && u.Scheme == "file" {
			if droppedFolder(uri, u) {
				p.fail(tr.AttachFolder(pathBase(u.Path)))
				continue
			}
			p.fail(tr.AttachFailed(pathBase(u.Path)))
			continue
		}
		p.fail(tr.AttachFailed(uri))
	}
	p.addPaths(paths)
}

// droppedFolder recognizes the local directory a native file drop names.
func droppedFolder(raw string, u *url.URL) bool {
	path := filepath.FromSlash(u.Path)
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(u.Path, "/") || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" ||
			strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return false
		}
		local := u.Host == "" || strings.EqualFold(u.Host, "localhost")
		switch {
		case local && len(filepath.VolumeName(path[1:])) == 2:
			path = path[1:]
		case u.Host != "":
			path = `\\` + u.Host + path
		}
		if !filepath.IsAbs(path) {
			return false
		}
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// paste attaches what the user pasted that is not text: images and files copied in other apps, written to pastedDir, and files copied in a file manager.
func (p *pending) paste(e core.PasteEvent) {
	tr := locales.For(p.cx)
	var written []string
	for i, f := range e.Files {
		if int64(len(f.Data)) > maxAttachmentSize {
			p.fail(tr.AttachTooLarge(int(maxAttachmentSize>>20), pastedName(f, i)))
			continue
		}
		path, err := writePasted(f, i)
		if err != nil {
			p.fail(tr.AttachFailed(pastedName(f, i)))
			continue
		}
		written = append(written, path)
	}
	before := len(p.files.GetUntracked())
	p.addPaths(written)
	// Those the composer wrote are its own to delete; any it could not attach go now.
	files := slices.Clone(p.files.GetUntracked())
	for i := before; i < len(files); i++ {
		if slices.Contains(written, files[i].path) {
			files[i].pasted = true
		}
	}
	for _, path := range written {
		if !slices.ContainsFunc(files, func(a attachment) bool { return a.path == path }) {
			removePasted(path)
		}
	}
	p.files.Set(files)
	p.addURIs(e.URIs)
}

// pick attaches the files the user picks in the system's picker, the composer's conversation staying open while it shows.
func (p *pending) pick(open *core.Signal[bool]) {
	tr := locales.For(p.cx)
	open.Set(true)
	p.cx.PickFiles(core.PickFilesOptions{Multiple: true, Limit: maxAttachments, Title: tr.AttachFiles(), Button: tr.Attach()}, func(files []core.File, err error) {
		open.Set(false)
		if err != nil {
			p.fail(tr.PickFailed(err.Error()))
			return
		}
		var paths []string
		for _, f := range files {
			if f.Path != "" {
				paths = append(paths, f.Path)
			}
		}
		p.addPaths(paths)
	})
}

// remove takes the file at path off the message, deleting it when the composer pasted it.
func (p *pending) remove(path string) {
	files := slices.Clone(p.files.GetUntracked())
	i := slices.IndexFunc(files, func(a attachment) bool { return a.path == path })
	if i < 0 {
		return
	}
	if files[i].pasted {
		removePasted(path)
	}
	p.files.Set(slices.Delete(files, i, i+1))
}

// discard deletes the pasted files among files, which will not be sent.
func discard(files []attachment) {
	for _, f := range files {
		if f.pasted {
			removePasted(f.path)
		}
	}
}

// chips shows the files waiting, each with a thumbnail when it is an image, its name, its size and a way to remove it.
func (p *pending) chips(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	return core.Dynamic(func(cx *core.Scope) core.Node {
		files := p.files.Get()
		if len(files) == 0 {
			return core.Group(nil)
		}
		nodes := make([]core.Node, len(files))
		for i, f := range files {
			path := f.path
			chip := chat.Attachment{Label: f.name, Detail: fileSize(f.size), RemoveLabel: tr.RemoveAttachment(f.name), OnRemove: func() { p.remove(path) }}
			if f.image {
				// NSGo loads and caches the file off the UI's goroutine, so the app holds none of its bytes.
				chip.Image = core.ImageSource{URI: path}
			}
			nodes[i] = core.View{TestID: "attachment-" + f.name, Style: core.Style{MinWidth: core.Pt(0), FlexShrink: core.Shrink(1)}, Children: []core.Node{chip}}
		}
		return core.View{TestID: "attachments", Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6, MinWidth: core.Pt(0)}, Children: nodes}
	})
}

// droppable makes card take files dropped on it into the composer, lit while they are dragged over it.
func (a *assistant) droppable(card *core.View) {
	if a.drop == nil {
		return
	}
	card.OnFileDragEnter = func() { a.dragging.Set(true) }
	card.OnFileDragLeave = func() { a.dragging.Set(false) }
	card.OnFileDrop = func(uris []string) {
		a.dragging.Set(false)
		a.drop(uris)
	}
}

// dropLit lights st, a card's style, while files are dragged over it.
func (a *assistant) dropLit(cx *core.Scope, st core.Style) core.Style {
	if a.dragging == nil || !a.dragging.Get() {
		return st
	}
	colors := ui.ColorsOf(cx)
	st.Background = ui.Mix(colors.Background(), colors.Accent(), 0.06)
	st.OutlineColor = ui.Alpha(colors.Accent(), 0.8)
	st.BorderColor = ui.Alpha(colors.Accent(), 0.8)
	return st
}

// drawable says whether NSGo draws the image file name as a thumbnail.
func drawable(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

// userCacheDir is where pastedDir is kept, the user's cache.
var userCacheDir = os.UserCacheDir

// sweepPasted deletes, once a run, what pastes left in dir longer than pastedAge ago.
var sweepPasted sync.Once

// pastedDir holds the files the composer writes from pastes.
func pastedDir() (string, error) {
	cache, err := userCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "scenra", "pasted")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	sweepPasted.Do(func() {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > pastedAge {
				os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	})
	return dir, nil
}

// pastedName is the name the pasted file f, the i-th of a paste, is attached by: its own, else one from its type.
func pastedName(f core.PastedFile, i int) string {
	if name := filepath.Base(strings.ReplaceAll(f.Name, `\`, "/")); f.Name != "" && name != "." && name != ".." && name != "/" {
		return name
	}
	ext := ".bin"
	switch strings.ToLower(f.MIME) {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	case "image/tiff":
		ext = ".tiff"
	case "text/plain":
		ext = ".txt"
	case "application/pdf":
		ext = ".pdf"
	}
	stem := "pasted-" + time.Now().Format("20060102-150405")
	if i > 0 {
		stem += fmt.Sprintf("-%d", i+1)
	}
	return stem + ext
}

// writePasted writes the pasted file f to a folder of its own in pastedDir, keeping its name.
func writePasted(f core.PastedFile, i int) (string, error) {
	dir, err := pastedDir()
	if err != nil {
		return "", err
	}
	sub, err := os.MkdirTemp(dir, "p-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(sub, pastedName(f, i))
	if err := os.WriteFile(path, f.Data, 0o600); err != nil {
		os.RemoveAll(sub)
		return "", err
	}
	return path, nil
}

// removePasted deletes the pasted file at path with the folder writePasted made for it, and nothing outside pastedDir: the user's own files are never deleted.
func removePasted(path string) {
	sub := filepath.Dir(path)
	if dir, err := pastedDir(); err == nil && filepath.Dir(sub) == dir && strings.HasPrefix(filepath.Base(sub), "p-") {
		os.RemoveAll(sub)
	}
}

// fileSize is a size as chips show it.
func fileSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d B", n)
}
