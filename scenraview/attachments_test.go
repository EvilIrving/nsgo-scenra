package scenraview

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agio "github.com/nsgo-dev/nsgo-agio"
	agentio "github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// flaky is a backend whose sends fail while fail is set.
type flaky struct {
	agio.Backend
	fail atomic.Bool
}

func (f *flaky) Send(id string, m agio.Message) error {
	if f.fail.Load() {
		return errors.New("the agent is unreachable")
	}
	return f.Backend.Send(id, m)
}

// startAttaching starts an app as startAssistant does, its backend's sends failing at will, with a folder open and the pastes' cache in a folder of the test's.
func startAttaching(t *testing.T) (*nsgotest.App, *Editor, *scripted, *flaky) {
	cache := t.TempDir()
	userCacheDir = func() (string, error) { return cache, nil }
	t.Cleanup(func() { userCacheDir = os.UserCacheDir })
	d := &scripted{}
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	h := host.New(host.Options{Env: []string{}, Tools: []agentio.Tool{agentio.Claude}, Drivers: map[agentio.Tool]agentio.Driver{agentio.Claude: d},
		Home: t.TempDir(), MCPServers: []agentio.MCPServer{srv.Agent()}})
	t.Cleanup(func() { h.Close() })
	b := &flaky{Backend: h}
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Agents: chatview.Bind(cx, b), Remember: "editor"})
		srv.Attach(e)
		return core.View{Style: ui.FillRest, Children: []core.Node{Window{Editor: e}, ui.Toasts{Toaster: e.Toaster()}}}
	}, nsgotest.Size(1280, 800))
	app.WaitUntil(5*time.Second, func() bool { return h.State().Ready() })
	openPath(t, app, e, t.TempDir())
	waitComposer(app)
	return app, e, d, b
}

// pngFile is a small PNG.
func pngFile(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = 0xc0
	}
	img.Set(1, 1, color.RGBA{R: 0xff, A: 0xff})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fileURL is the file: URL a drop gives of path.
func fileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// showsImage reports whether v or a view in it is an image.
func showsImage(v *nsgotest.View) bool {
	if v.Kind == nsgotest.KindImage {
		return true
	}
	return slices.ContainsFunc(v.Children, showsImage)
}

// lastTurn is the last turn of the conversation shown.
func lastTurn(e *Editor) (files []string, prompt string) {
	c := e.a.m.Backend().State().Conversation(e.a.agent.GetUntracked())
	if c == nil || len(c.Turns) == 0 {
		return nil, ""
	}
	t := c.Turns[len(c.Turns)-1]
	return t.Files, t.Prompt
}

func TestFilesAttachByDropAndPicker(t *testing.T) {
	app, e, d, _ := startAttaching(t)
	dir := t.TempDir()
	shot := filepath.Join(dir, "shot.png")
	notes := filepath.Join(dir, "notes.txt")
	big := filepath.Join(dir, "big.mov")
	folder := filepath.Join(dir, "reference screens")
	os.WriteFile(shot, pngFile(t), 0o644)
	os.WriteFile(notes, []byte("Sign-in needs a passkey."), 0o644)
	os.Mkdir(folder, 0o755)
	f, _ := os.Create(big)
	f.Truncate(maxAttachmentSize + 1)
	f.Close()

	// Files dropped on the card attach; a folder does not, and the user hears why.
	app.DropFiles("id:assistant", fileURL(shot), fileURL(folder))
	app.WaitFor("id:attachment-shot.png", time.Second)
	app.WaitFor("text:reference screens is a folder", time.Second)
	if app.Exists("id:attachment-reference screens") {
		t.Fatal("a folder was attached")
	}
	// The image's chip shows it.
	app.WaitUntil(5*time.Second, func() bool { return showsImage(app.Find("id:attachment-shot.png")) })

	// The picker attaches what the user picks, all but what is too large.
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: notes}, {Path: big}, {Path: shot}} }
	app.Focus("id:composer-input")
	app.Press("id:attach-files")
	if len(app.FilePicks) != 1 || app.FilePicks[0].Limit != maxAttachments {
		t.Fatalf("picks %+v", app.FilePicks)
	}
	app.WaitFor("id:attachment-notes.txt", time.Second)
	app.WaitFor("text:big.mov is larger than 20 MB", time.Second)
	if app.Exists("id:attachment-big.mov") || len(app.Query("id:attachment-shot.png")) != 1 {
		t.Fatal("the picked files attached wrongly")
	}

	// A chip's button takes its file off the message.
	app.Press("role:button Remove notes.txt")
	app.WaitForGone("id:attachment-notes.txt", time.Second)

	// Files alone send, and the turn shows them as history does.
	d.script(reply{text: "A tidy sign-in."})
	app.Press("id:composer >> role:button Send")
	app.WaitFor("text:A tidy sign-in.", 5*time.Second)
	if files, prompt := lastTurn(e); !slices.Equal(files, []string{shot}) || prompt != "See the attached files." {
		t.Fatalf("sent %q with %q", prompt, files)
	}
	app.Find("id:conversation >> text:shot.png")
	if app.Exists("id:attachments") {
		t.Fatal("the sent files stay in the composer")
	}

	// With text, both go.
	os.WriteFile(notes, []byte("Two steps."), 0o644)
	app.DropFiles("id:assistant", fileURL(notes))
	d.script(reply{text: "Noted."})
	send(app, "Use these notes")
	app.WaitFor("text:Noted.", 5*time.Second)
	if files, prompt := lastTurn(e); !slices.Equal(files, []string{notes}) || prompt != "Use these notes" {
		t.Fatalf("sent %q with %q", prompt, files)
	}
}

func TestTooManyFilesAreRefused(t *testing.T) {
	app, _, _, _ := startAttaching(t)
	dir := t.TempDir()
	var uris []string
	for i := range maxAttachments + 2 {
		path := filepath.Join(dir, string(rune('a'+i))+".txt")
		os.WriteFile(path, []byte("x"), 0o644)
		uris = append(uris, fileURL(path))
	}
	app.DropFiles("id:assistant", uris...)
	app.WaitFor("text:at most 10 files", time.Second)
	if n := len(app.Find("id:attachments").Children); n != maxAttachments {
		t.Fatalf("%d files attached", n)
	}
}

func TestPastedImagesAttach(t *testing.T) {
	app, _, _, _ := startAttaching(t)
	app.Focus("id:composer-input")
	app.Paste("id:composer-input", core.PasteEvent{Files: []core.PastedFile{{MIME: "image/png", Data: pngFile(t)}}})
	app.WaitFor("id:attachments >> text:/^pasted-.*\\.png$/", time.Second)
	dir, _ := pastedDir()
	pasted, _ := filepath.Glob(filepath.Join(dir, "*", "pasted-*.png"))
	if len(pasted) != 1 {
		t.Fatalf("pasted files %q", pasted)
	}
	// Removed unsent, a pasted image is deleted.
	app.Press("role:button /^Remove pasted-/")
	app.WaitForGone("id:attachments", time.Second)
	if _, err := os.Stat(pasted[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pasted image stays: %v", err)
	}
}

func TestFailedMessagesKeepTheirFiles(t *testing.T) {
	app, e, _, b := startAttaching(t)
	shot := filepath.Join(t.TempDir(), "shot.png")
	os.WriteFile(shot, pngFile(t), 0o644)
	app.DropFiles("id:assistant", fileURL(shot))
	app.WaitFor("id:attachment-shot.png", time.Second)
	b.fail.Store(true)
	send(app, "Draw this")
	// The draft and its files come back together.
	app.WaitUntil(5*time.Second, func() bool {
		return app.Find("id:composer-input").Text == "Draw this" && app.Exists("id:attachment-shot.png")
	})
	if files, _ := lastTurn(e); files != nil {
		t.Fatalf("a failed message reached the conversation with %q", files)
	}
}

func TestOnlyPastedFilesAreDeleted(t *testing.T) {
	cache := t.TempDir()
	userCacheDir = func() (string, error) { return cache, nil }
	t.Cleanup(func() { userCacheDir = os.UserCacheDir })
	dir, err := pastedDir()
	if err != nil {
		t.Fatal(err)
	}
	// The user's own files stay, even in the cache, in the pastes' folder or in a folder of its own there.
	own := filepath.Join(cache, "screens", "shot.png")
	near := filepath.Join(dir, "notes.txt")
	nested := filepath.Join(dir, "screens", "shot.png")
	for _, path := range []string{own, near, nested} {
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte("x"), 0o644)
		removePasted(path)
	}
	discard([]attachment{{path: own, pasted: true}, {path: nested, pasted: true}})
	for _, path := range []string{own, near, nested} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s was deleted: %v", path, err)
		}
	}
	// What writePasted wrote goes with its folder.
	path, err := writePasted(core.PastedFile{Name: "..", MIME: "image/png", Data: pngFile(t)}, 0)
	if err != nil || filepath.Dir(filepath.Dir(path)) != dir {
		t.Fatalf("wrote %q: %v", path, err)
	}
	removePasted(path)
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pasted file's folder stays: %v", err)
	}
}

func TestEachConversationKeepsItsFiles(t *testing.T) {
	app, e, d, _ := startAttaching(t)
	d.script(reply{text: "Sure."})
	send(app, "Sketch a sign-in screen")
	app.WaitFor("text:Sure.", 5*time.Second)
	first := e.a.agent.GetUntracked()
	shot := filepath.Join(t.TempDir(), "shot.png")
	os.WriteFile(shot, pngFile(t), 0o644)
	app.DropFiles("id:assistant", fileURL(shot))
	app.WaitFor("id:attachment-shot.png", time.Second)

	// Another conversation starts without them, and they show again with their thumbnail back in theirs.
	app.Press("id:new-chat")
	app.WaitUntil(5*time.Second, func() bool { return e.a.agent.GetUntracked() != first })
	app.WaitForGone("id:attachments", time.Second)
	app.Post(func() { e.a.show(first) })
	app.WaitUntil(5*time.Second, func() bool {
		return app.Exists("id:attachment-shot.png") && showsImage(app.Find("id:attachment-shot.png"))
	})
}

func TestRemovedConversationsDeleteTheirPastedFiles(t *testing.T) {
	app, e, d, _ := startAttaching(t)
	d.script(reply{text: "Sure."})
	send(app, "Sketch a sign-in screen")
	app.WaitFor("text:Sure.", 5*time.Second)
	first := e.a.agent.GetUntracked()
	app.Focus("id:composer-input")
	app.Paste("id:composer-input", core.PasteEvent{Files: []core.PastedFile{{MIME: "image/png", Data: pngFile(t)}}})
	app.WaitFor("id:attachments", time.Second)
	dir, _ := pastedDir()
	pasted, _ := filepath.Glob(filepath.Join(dir, "*", "pasted-*.png"))
	if len(pasted) != 1 {
		t.Fatalf("pasted files %q", pasted)
	}

	// Kept while another conversation shows, the image goes with its conversation.
	app.Press("id:new-chat")
	app.WaitUntil(5*time.Second, func() bool { return e.a.agent.GetUntracked() != first })
	if _, err := os.Stat(pasted[0]); err != nil {
		t.Fatalf("the image of a conversation not shown went: %v", err)
	}
	app.Post(func() { e.a.remove(first) })
	app.WaitUntil(5*time.Second, func() bool {
		_, err := os.Stat(pasted[0])
		return errors.Is(err, os.ErrNotExist)
	})
}
