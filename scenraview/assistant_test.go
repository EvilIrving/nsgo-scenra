package scenraview

import (
	"context"
	"encoding/json"
	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	agio "github.com/nsgo-dev/nsgo-agio"
	agentio "github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo-agio/transcript"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// step is what a scripted agent does: write text to file, or, with view,
// ask the server what the user sees.
type step struct {
	file, text string
	view       bool
}

// reply is what a scripted agent does for a prompt: its steps, then the
// text it answers once hold, when set, closes, or the error it fails with.
type reply struct {
	steps []step
	hold  chan struct{}
	text  string
	err   string
}

// scripted is a fake Claude Code, or of tool when set, answering each
// prompt with the next reply, keeping the sessions' options, the prompts
// and what the server told it.
type scripted struct {
	tool    agentio.Tool
	mu      sync.Mutex
	replies []reply
	started []agentio.StartOptions
	prompts []string
	views   []string
}

// script queues replies for the prompts to come.
func (d *scripted) script(replies ...reply) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.replies = append(d.replies, replies...)
}

func (d *scripted) get() (started []agentio.StartOptions, prompts, views []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.started), slices.Clone(d.prompts), slices.Clone(d.views)
}

func (d *scripted) Tool() agentio.Tool {
	if d.tool != "" {
		return d.tool
	}
	return agentio.Claude
}

func (d *scripted) Catalog(context.Context, string) (agentio.Catalog, error) {
	if tool := d.Tool(); tool != agentio.Claude {
		return agentio.Catalog{Model: "gpt", Models: []agentio.Model{{Tool: tool, ID: "gpt", Name: "GPT"}}}, nil
	}
	return agentio.Catalog{Model: "opus", Models: []agentio.Model{{Tool: agentio.Claude, ID: "opus", Name: "Opus"},
		{Tool: agentio.Claude, ID: "sonnet", Name: "Sonnet", Efforts: []string{"low", "high"}, DefaultEffort: "low"}}}, nil
}

func (d *scripted) Start(o agentio.StartOptions, onEvent func(agentio.Event), onExit func(error)) (agentio.Session, agentio.Info, error) {
	d.mu.Lock()
	d.started = append(d.started, o)
	cursor := o.Cursor
	if cursor == "" {
		cursor = "session-" + strconv.Itoa(len(d.started))
		if d.tool != "" {
			cursor = string(d.tool) + "-" + cursor
		}
	}
	d.mu.Unlock()
	return &scriptedSession{d: d, o: o, emit: onEvent}, agentio.Info{Cursor: cursor, Settings: o.Settings}, nil
}

func (d *scripted) History(string, string) ([]agentio.Event, error) { return nil, nil }

type scriptedSession struct {
	d    *scripted
	o    agentio.StartOptions
	emit func(agentio.Event)
}

func (s *scriptedSession) Prompt(_ context.Context, p agentio.Prompt) error {
	d := s.d
	d.mu.Lock()
	d.prompts = append(d.prompts, p.Text)
	var r reply
	if len(d.replies) > 0 {
		r, d.replies = d.replies[0], d.replies[1:]
	}
	d.mu.Unlock()
	s.emit(agentio.Event{Type: agentio.Started})
	// The steps wait for the UI, so they run once Prompt returns.
	go func() {
		var server agentio.MCPServer
		for _, m := range s.o.MCPServers {
			if m.Name == ServerName {
				server = m
			}
		}
		includeInstructions := true
		for _, st := range r.steps {
			if !st.view {
				os.WriteFile(st.file, []byte(st.text), 0o644)
				continue
			}
			out, _, err := mcp.CallTool(context.Background(), server, ToolView, map[string]any{
				"tab": promptTab(s.o.SystemPrompt), "include_instructions": includeInstructions,
			})
			includeInstructions = false
			if err != nil {
				out = "error: " + err.Error()
			}
			d.mu.Lock()
			d.views = append(d.views, out)
			d.mu.Unlock()
		}
		if r.hold != nil {
			<-r.hold
		}
		if r.err != "" {
			s.emit(agentio.Event{Type: agentio.Error, Text: r.err})
		} else {
			s.emit(agentio.Event{Type: agentio.TextDone, Segment: "text", Text: r.text})
		}
		s.emit(agentio.Event{Type: agentio.Settled})
	}()
	return nil
}

// promptTab is the tab a system prompt names, as an agent reads it.
func promptTab(prompt string) string {
	_, rest, _ := strings.Cut(prompt, " with tab ")
	tab, _, _ := strings.Cut(rest, " ")
	return tab
}

func (s *scriptedSession) Abort(context.Context) error                       { return nil }
func (s *scriptedSession) Configure(context.Context, agentio.Settings) error { return nil }
func (s *scriptedSession) Close(time.Duration)                               {}

// askedSettings counts the times the test app's assistant opened the
// settings.
var askedSettings int

// startAssistant starts an app of the Window whose assistant's agent is a
// scripted one, which asks a Server what the user sees.
func startAssistant(t *testing.T, opts ...nsgotest.Option) (*nsgotest.App, *Editor, *scripted) {
	d := &scripted{}
	app, e := startAgents(t, []*scripted{d}, opts...)
	return app, e, d
}

// startAgents is startAssistant with the scripted agents ds.
func startAgents(t *testing.T, ds []*scripted, opts ...nsgotest.Option) (*nsgotest.App, *Editor) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	var tools []agentio.Tool
	drivers := map[agentio.Tool]agentio.Driver{}
	for _, d := range ds {
		tools = append(tools, d.Tool())
		drivers[d.Tool()] = d
	}
	h := host.New(host.Options{Env: []string{}, Tools: tools, Drivers: drivers,
		Home: t.TempDir(), MCPServers: []agentio.MCPServer{srv.Agent()}})
	t.Cleanup(func() { h.Close() })
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Agents: chatview.Bind(cx, h), Server: srv, OpenSettings: func() { askedSettings++ }, Remember: "editor"})
		return core.View{Style: ui.FillRest, Children: []core.Node{Window{Editor: e}, ui.Toasts{Toaster: e.Toaster()}}}
	}, append([]nsgotest.Option{nsgotest.Size(1280, 800)}, opts...)...)
	app.WaitUntil(5*time.Second, func() bool {
		s := h.State()
		for _, d := range ds {
			if !slices.ContainsFunc(s.Tools, func(t agio.Tool) bool { return t.Tool == d.Tool() && t.Ready() }) {
				return false
			}
		}
		return true
	})
	return app, e
}

// pressWorkspace presses the workspace beside the assistant, as a user
// leaving it does.
func pressWorkspace(app *nsgotest.App) {
	app.MouseDownAt("id:workspace", core.Point{X: 300, Y: 60}, core.MouseButtonLeft)
	app.MouseUpAt("id:workspace", core.Point{X: 300, Y: 60}, core.MouseButtonLeft)
}

// chatOpen reports whether the conversation shows over the composer.
func chatOpen(app *nsgotest.App) bool {
	views := app.Query("id:assistant-chat")
	return len(views) > 0 && views[0].Bounds().Size.Height > 0
}

// waitComposer waits for the assistant's composer.
func waitComposer(app *nsgotest.App) {
	app.WaitUntil(5*time.Second, func() bool { return len(app.Query("id:composer")) > 0 })
}

// send types text in the assistant's composer and sends it.
func send(app *nsgotest.App, text string) {
	waitComposer(app)
	app.Type("id:composer", text)
	// The folder's first conversation may still be starting.
	app.WaitUntil(5*time.Second, func() bool { return app.Exists("role:button Send") && app.Enabled("role:button Send") })
	app.Press("role:button Send")
}

func TestAssistantDrawsInTheFolder(t *testing.T) {
	app, e, d := startAssistant(t)
	// A conversation is about a folder.
	dir := t.TempDir()
	openPath(t, app, e, dir)
	waitComposer(app)
	// Only the composer shows until the assistant has the focus.
	app.Settle()
	// It is narrow, its editor beside Send, and widens with the
	// conversation's choices.
	if w := app.Find("id:assistant").Bounds().Size.Width; w > restWidth || app.Exists("id:model-picker") || chatOpen(app) {
		t.Fatalf("the composer at rest is %v wide, its choices showing: %v", w, app.Exists("id:model-picker"))
	}
	app.Focus("id:composer-input")
	app.WaitFor("text:Let's design an app together", 5*time.Second)
	app.WaitFor("id:model-picker", time.Second)
	if w := app.Find("id:assistant").Bounds().Size.Width; w != chatWidth || !chatOpen(app) {
		t.Fatalf("the open assistant is %v wide", w)
	}
	// It centers between the sidebar and the window's edge, as no file leaves the inspector out, with extra room above the bottom.
	left, right := 2*floatGap+sidebarWidth, floatGap
	if b := app.Find("id:assistant").Bounds(); b.Origin.X+b.Size.Width/2 != left+(1280-left-right)/2 || 800-(b.Origin.Y+b.Size.Height) != composerBottom {
		t.Fatalf("the assistant is at %v", b)
	}
	app.Find("id:composer >> text:Send")
	asked := askedSettings
	app.Press("id:open-settings")
	if askedSettings != asked+1 {
		t.Fatal("the assistant's settings button did nothing")
	}
	// A press on the workspace leaves the composer alone.
	pressWorkspace(app)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	app.Focus("id:composer-input")
	app.WaitFor("text:Let's design an app together", time.Second)
	path := filepath.Join(dir, "orders.scenra")
	hold := make(chan struct{})
	d.script(reply{steps: []step{
		{view: true},
		{file: path, text: "flow\nnode order \"Order placed\" kind=start\n"},
		{view: true},
		{file: path, text: "flow\nnode order \"Order placed\" kind=start\nnode ship \"Ship order\"\norder -> ship\n"},
		{view: true},
	}, hold: hold, text: "I drew **two steps**."})
	send(app, "Chart an order flow")
	// A file the agent makes opens, and what it writes shows as it
	// writes it.
	app.WaitFor("flow >> label:Ship order", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool { _, _, views := d.get(); return len(views) == 3 })
	if _, _, views := d.get(); !strings.HasPrefix(views[0], designInstructions(dir)+"\n\n") ||
		!strings.Contains(views[0], "no Scenra files yet") || !strings.Contains(views[2], "flow orders.scenra open") ||
		strings.Contains(views[2], "You are an app designer") {
		t.Fatalf("views %q", views)
	}
	app.Find("id:files >> label:orders")
	// The user cannot change the files while the agent works, and the
	// composer offers Stop.
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })
	app.WaitFor("id:composer >> text:Stop", time.Second)
	app.Post(e.Undo)
	app.Settle()
	app.Find("flow >> label:Ship order")
	if core.Untracked(e.cx, e.CanUndo) {
		t.Fatal("undo is offered while the agent works")
	}
	close(hold)
	app.WaitFor("text:two steps", 5*time.Second)
	// The agent works in the folder, told of it.
	started, _, _ := d.get()
	if len(started) != 1 || started[0].Dir != dir || len(started[0].MCPServers) != 1 ||
		strings.ContainsAny(started[0].SystemPrompt, "\r\n") || !strings.Contains(started[0].SystemPrompt, "include_instructions=true") {
		t.Fatalf("started %+v", started)
	}

	// What the turn wrote after the file opened undoes together.
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.CanUndo) })
	app.Post(e.Undo)
	app.WaitForGone("flow >> label:Ship order", time.Second)

	// A new chat is another conversation, which shows with the focus in
	// the composer, and the first stays a choice of the header's menu.
	app.Focus("id:composer-input")
	app.Press("id:new-chat")
	app.WaitFor("text:Let's design an app together", 5*time.Second)
	pressWorkspace(app)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	app.Post(e.NewChat)
	app.WaitFor("text:Let's design an app together", time.Second)
	if !core.Untracked(e.cx, func() bool { return e.a.composer.HoldsFocus() }) {
		t.Fatal("a new chat leaves the focus out of the composer")
	}
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:chat-title").Text == "New Chat" })
	app.Press("id:chats")
	app.Press("text:Chart an order flow")
	app.WaitFor("text:two steps", 5*time.Second)
}

func TestConversationsResumeWithTheFolder(t *testing.T) {
	app, e, d := startAssistant(t)
	dir := t.TempDir()
	openPath(t, app, e, dir)
	d.script(reply{text: "Sure."}, reply{text: "Done."})
	send(app, "Sketch a sign-in screen")
	app.WaitFor("text:Sure.", 5*time.Second)
	app.Press("id:new-chat")
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:chat-title").Text == "New Chat" })
	send(app, "Sketch a menu")
	app.WaitFor("text:Done.", 5*time.Second)
	var stored string
	app.WaitUntil(5*time.Second, func() bool {
		stored, _ = app.Storage().GetItem("editor.chats")
		return strings.Contains(stored, "session-1") && strings.Contains(stored, "session-2")
	})

	// Another start resumes both, the latest shown.
	again, e2, d2 := startAssistant(t, nsgotest.Storage(map[string]string{keyFolder: dir, "editor.chats": stored}))
	waitComposer(again)
	again.Focus("id:composer-input")
	again.WaitUntil(5*time.Second, func() bool {
		started, _, _ := d2.get()
		return len(again.Query("id:chat-title")) > 0 && again.Find("id:chat-title").Text == "Sketch a menu" && len(started) == 0
	})
	again.Press("id:chats")
	again.Find("text:Sketch a sign-in screen")
	// Each says when it last changed.
	again.Find("id:chat-" + e2.a.agent.GetUntracked() + " >> text:now")
	// Deleting one asks first, then forgets it and shows the other.
	shown := e2.a.agent.GetUntracked()
	again.Press("id:remove-chat-" + shown)
	again.WaitFor("id:remove-chat-alert >> text:Delete this conversation?", time.Second)
	again.Find("text:“Sketch a menu” can no longer be resumed once it is deleted.")
	again.Press("id:remove-chat-cancel")
	again.WaitForGone("id:remove-chat-alert", time.Second)
	if stored, _ := again.Storage().GetItem("editor.chats"); !strings.Contains(stored, "session-2") || e2.a.agent.GetUntracked() != shown {
		t.Fatal("cancelling deleted the conversation")
	}
	again.Press("id:chats")
	again.Press("id:remove-chat-" + shown)
	again.Press("id:remove-chat-confirm")
	again.WaitUntil(5*time.Second, func() bool {
		stored, _ := again.Storage().GetItem("editor.chats")
		return again.Find("id:chat-title").Text == "Sketch a sign-in screen" && !strings.Contains(stored, "session-2")
	})
}

func TestNewConversationsStartWithTheChoiceMadeLast(t *testing.T) {
	app, e, d := startAssistant(t)
	dir := t.TempDir()
	openPath(t, app, e, dir)
	waitComposer(app)
	shown := func(a *assistant) *agio.Conversation {
		return a.m.Backend().State().Conversation(a.agent.GetUntracked())
	}
	model, effort := agentio.Key(agentio.Claude, "sonnet"), "high"
	app.Post(func() {
		id := e.a.agent.GetUntracked()
		e.a.m.Do(func(b agio.Backend) error { return b.Choose(id, agio.Choice{Model: &model, Effort: &effort}) }, nil)
	})
	d.script(reply{text: "Sure."})
	send(app, "Sketch a sign-in screen")
	app.WaitFor("text:Sure.", 5*time.Second)
	app.Press("id:new-chat")
	app.WaitUntil(5*time.Second, func() bool { c := shown(e.a); return c != nil && len(c.Turns) == 0 })
	if c := shown(e.a); c.Model != model || c.Effort != effort {
		t.Fatalf("the new conversation chose %q %q", c.Model, c.Effort)
	}
	stored, _ := app.Storage().GetItem("editor.choice")

	// Another start remembers it.
	again, e2, _ := startAssistant(t, nsgotest.Storage(map[string]string{"editor.choice": stored}))
	openPath(t, again, e2, t.TempDir())
	again.WaitUntil(5*time.Second, func() bool { c := shown(e2.a); return c != nil && c.Model == model && c.Effort == effort })
}

func TestAScreenShowsOverTheComponentsMadeWithIt(t *testing.T) {
	app, e, d := startAssistant(t)
	dir := t.TempDir()
	openPath(t, app, e, dir)
	os.MkdirAll(filepath.Join(dir, "components"), 0o755)
	d.script(reply{steps: []step{
		{file: filepath.Join(dir, "components", "tab-bar.scenra"), text: "component\ntext \"Home tab\"\n"},
		{file: filepath.Join(dir, "about.scenra"), text: "design\nuse tab-bar\n"},
		{view: true},
	}, text: "Drew it."})
	send(app, "Design an about screen")
	app.WaitFor("text:Drew it.", 5*time.Second)
	app.WaitFor("design >> text:Home tab", 5*time.Second)
	if got := shownName(app); got != "about" {
		t.Fatalf("the header names %q", got)
	}
}

func TestSendingSavesWhatTheUserChanged(t *testing.T) {
	path := writeFlow(t, "shop.scenra", "design\nbox class=\"flex-1 gap-4 p-6 bg-nope\"\n  text \"Welcome\" note=\"Friendlier\"\nend\n")
	app, e, d := startAssistant(t)
	openPath(t, app, e, path)
	app.WaitFor("design >> text:Welcome", time.Second)
	app.Press("id:element-0/0.0")
	app.Post(func() {
		f := e.shown().doc.GetUntracked().Clone()
		els, err := flowfile.SetNote(f.Screens[0].UI, "0.0", "Warm greeting")
		if err != nil {
			t.Fatal(err)
		}
		f.Screens[0].UI = els
		e.shown().change(f, "")
	})
	app.Settle()
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "Warm greeting") {
		t.Fatal("the change was saved before a message was sent")
	}
	d.script(reply{steps: []step{{view: true}}, text: "Seen."})
	send(app, "What do you see?")
	app.WaitFor("text:Seen.", 5*time.Second)
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), `note="Warm greeting"`) {
		t.Fatalf("sending did not save the change:\n%s", data)
	}
	if core.Untracked(e.cx, e.Edited) {
		t.Fatal("the document still has unsaved changes")
	}
	// The agent hears of the selection, the note and what draws nothing.
	_, _, views := d.get()
	for _, want := range []string{"design shop.scenra open", "selected element 0.0", `shop.scenra, element 0.0: "Warm greeting"`, "shop.scenra: bg-nope"} {
		if !strings.Contains(views[0], want) {
			t.Fatalf("the view tells nothing of %q:\n%s", want, views[0])
		}
	}
}

func TestAgentsHearOfFilesThatDoNotParse(t *testing.T) {
	path := writeFlow(t, "plan.scenra", "flow\nnode a \"Research\"\n")
	other := filepath.Join(filepath.Dir(path), "other.scenra")
	app, e, d := startAssistant(t)
	openPath(t, app, e, path)
	app.WaitFor("flow >> label:Research", time.Second)
	d.script(reply{steps: []step{{file: path, text: "flow\nnode a \"Research\nscreen\n"}, {file: other, text: "box\n"}, {view: true}}, text: "Oops."})
	send(app, "Break it")
	app.WaitFor("text:Oops.", 5*time.Second)
	if _, _, views := d.get(); !strings.Contains(views[0], "do not parse") || !strings.Contains(views[0], "plan.scenra: line 2") || !strings.Contains(views[0], "other.scenra: line 1") {
		t.Fatalf("views %q", views)
	}
	// The editor keeps the last version that parsed.
	app.Find("flow >> label:Research")
}

func TestAFileThatDoesNotParseShowsWhyAndTheAssistantFixesIt(t *testing.T) {
	path := writeFlow(t, "home.scenra", "design\nbox\n")
	app, e, d := startAssistant(t)
	openPath(t, app, e, path)
	app.WaitFor("id:file-broken", time.Second)
	if got := app.Find("id:file-problem").Text; !strings.Contains(got, "line 2") {
		t.Fatalf("the problem shown is %q", got)
	}
	if got := shownName(app); got != "home" {
		t.Fatalf("the header names %q", got)
	}
	// Saving leaves the file as it is.
	app.Post(e.Save)
	app.Settle()
	if data, _ := os.ReadFile(path); string(data) != "design\nbox\n" {
		t.Fatalf("saving wrote the file:\n%s", data)
	}

	d.script(reply{steps: []step{{view: true}, {file: path, text: "design\nbox\n  text \"Fixed\"\nend\n"}}, text: "Fixed it."})
	waitComposer(app)
	app.Press("id:fix-file")
	app.WaitFor("text:Fixed it.", 5*time.Second)
	if _, prompts, _ := d.get(); len(prompts) != 1 || !strings.HasPrefix(prompts[0], "Fix home.scenra, which Scenra cannot open: line 2") {
		t.Fatalf("prompts %q", prompts)
	}
	if _, _, views := d.get(); !strings.Contains(views[0], "home.scenra open, which has never parsed") {
		t.Fatalf("views %q", views)
	}
	// The fixed file shows, with nothing to undo back to.
	app.WaitFor("design >> text:Fixed", 5*time.Second)
	app.WaitForGone("id:file-broken", time.Second)
	if core.Untracked(e.cx, e.CanUndo) {
		t.Fatal("undo is offered back to the broken file")
	}
}

func TestServerTellsOfTheFolder(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	var tab string
	ask := func() (string, bool) {
		out, failed, err := mcp.CallTool(context.Background(), srv.Agent(), ToolView, map[string]any{"tab": tab})
		if err != nil {
			t.Fatal(err)
		}
		return out, failed
	}
	if out, failed := ask(); !failed || !strings.Contains(out, "no Scenra editor") {
		t.Fatalf("a call without an editor: %q", out)
	}
	dir := folderOfFiles(t, map[string]string{"plan.scenra": "design\ntext \"x\" class=\"bg-nope\"\nuse card\nuse gone\n" +
		"image \"Cup\" src=\"assets/cup.png\"\nimage \"Lost\" src=\"assets/lost.jpg\"\nimage \"Stray\" src=\"a/stray.png\"\n",
		"components/card.scenra": "component\nuse card\n", "stray.scenra": "component\n", "views/a/nested.scenra": "design\n", "deep.scenra": "design name=\"A/B/C\"\n",
		"loose-flow.scenra": "flow\n", "flows/screen.scenra": "design\n", "flows/pay.scenra": "flow name=\"A/B/Pay\"\n",
		"hosted.scenra": "design in=\"plan#content\"\n", "views/lonely.scenra": "design\n", "views/deep.scenra": "design\n",
		"assets/cup.png": "cup", "a/stray.png": "stray"})
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		srv.Attach(e)
		return core.View{}
	})
	// The app answers while the test drives it.
	answer := func() (out string, failed bool) {
		done := make(chan struct{})
		go func() { out, failed = ask(); close(done) }()
		app.WaitUntil(5*time.Second, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		return out, failed
	}
	if out, failed := answer(); !failed || !strings.Contains(out, "give tab") {
		t.Fatalf("a call naming no tab: %q", out)
	}
	openPath(t, app, e, dir)
	tab = "0000"
	if out, failed := answer(); !failed || !strings.Contains(out, "no Scenra tab 0000") {
		t.Fatalf("a call naming another tab: %q", out)
	}
	tab = e.ID()
	out, failed := answer()
	for _, want := range []string{"no file open", "plan.scenra: bg-nope", "draw with use <name>: card.",
		`plan.scenra: use "card": components use each other`, `plan.scenra: use "gone": there is no components/gone.scenra`,
		`components/card.scenra: use "card": components use each other`, "stray.scenra: a component outside components/",
		"which the editor does not show", "- views/a/nested.scenra\n", `deep.scenra: name="A/B/C"`,
		`plan.scenra: src "assets/lost.jpg": there is no assets/lost.jpg`,
		`plan.scenra: src "a/stray.png": put the picture in assets/`, "which the editor lists with the wrong kind",
		"- loose-flow.scenra\n", "- flows/screen.scenra\n",
		"so the top lists only those:\n- hosted.scenra\n- views/deep.scenra\n- views/lonely.scenra\n",
		"which taps and in= never reach, as they name the one at the top; rename one:\n- views/deep.scenra\n"} {
		if failed || !strings.Contains(out, want) {
			t.Fatalf("the view tells nothing of %q: %s", want, out)
		}
	}
	// A flow's name has no groups to nest.
	if strings.Contains(out, "flows/pay.scenra") {
		t.Fatalf("the view tells of a flow in its place: %s", out)
	}
}

func TestTheViewNamesTheDesignsOfAFile(t *testing.T) {
	f, err := flowfile.Parse("design sign-in\ntext \"In\" tap=\"open #reset\"\n\ndesign sign-up\ntext \"Up\" tap=\"open home#top\" note=\"Up there\"\nuse tag\n")
	if err != nil {
		t.Fatal(err)
	}
	home, _ := flowfile.Parse("design top\ntext \"Home\" tap=\"open auth#sign-up\" note=\"Down here\"\n")
	tag, _ := flowfile.Parse("component\ntext \"Tag\" note=\"Tagged\"\n")
	pill, _ := flowfile.Parse("component\ntext \"Pill\" note=\"Unused\"\n")
	flows, _ := flowfile.Parse("flow pay\nnode a\n\nflow refund\nnode b\n")
	out := view("/p", "/p", nil, []fileView{{path: "auth.scenra", file: f, shown: &location{element: "1/0"}}, {path: "home.scenra", file: home},
		{path: "flows/pay.scenra", file: flows}}, nil, nil, nil, NotesAll)
	for _, want := range []string{"design auth.scenra open, which holds the designs sign-in, sign-up.", "selected element 0 of design sign-up:",
		`auth.scenra, design sign-up, element 0: "Up there"`, `auth.scenra: tap "open #reset": auth has no design reset`} {
		if !strings.Contains(out, want) {
			t.Errorf("the view tells nothing of %q:\n%s", want, out)
		}
	}
	// Notes may be left out, problems never.
	files := []fileView{{path: "auth.scenra", file: f, shown: &location{}}, {path: "home.scenra", file: home},
		{path: "components/tag.scenra", file: tag}, {path: "components/pill.scenra", file: pill}}
	parts := components{"tag": {UI: tag.Screens[0].UI}, "pill": {UI: pill.Screens[0].UI}}
	for notes, want := range map[string][]string{NotesAll: {"Up there", "Down here", "Tagged", "Unused"}, NotesOpen: {"Up there", "Tagged"}, NotesNone: nil} {
		out := view("/p", "/p", nil, files, parts, nil, nil, notes)
		for _, note := range []string{"Up there", "Down here", "Tagged", "Unused"} {
			if strings.Contains(out, note) != slices.Contains(want, note) {
				t.Errorf("notes=%s tells of %q wrongly:\n%s", notes, note, out)
			}
		}
		if !strings.Contains(out, "has no design reset") {
			t.Errorf("notes=%s drops a problem:\n%s", notes, out)
		}
	}
	if _, taps, _ := strings.Cut(out, "Taps that lead nowhere:"); strings.Contains(taps, "home#top") || strings.Contains(taps, "auth#sign-up") {
		t.Errorf("taps that lead somewhere are reported:\n%s", out)
	}
	out = view("/p", "/p", nil, []fileView{{path: "flows/pay.scenra", file: flows, shown: &location{node: "1/b"}}}, nil, nil, nil, NotesAll)
	if !strings.Contains(out, `selected node "b" of flow refund`) || !strings.Contains(out, "which holds the flows pay, refund") {
		t.Errorf("the view of flows:\n%s", out)
	}
}

func TestTheServerTellsEachTabOfItsOwnFolder(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	dirs := []string{t.TempDir(), t.TempDir()}
	var editors []*Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		for _, dir := range dirs {
			e := New(cx, Options{Folder: dir})
			srv.Attach(e)
			editors = append(editors, e)
		}
		return core.View{}
	})
	for i, e := range editors {
		var out string
		done := make(chan struct{})
		go func() {
			out, _, _ = mcp.CallTool(context.Background(), srv.Agent(), ToolView, map[string]any{"tab": e.ID()})
			close(done)
		}()
		app.WaitUntil(5*time.Second, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		if want := "The open folder is " + dirs[i] + ";"; !strings.Contains(out, want) {
			t.Fatalf("tab %d tells of another folder: %s", i, out)
		}
	}
}

func TestTurnsCopyTheirReplyAndRetryAFailure(t *testing.T) {
	app, e, d := startAssistant(t)
	openPath(t, app, e, t.TempDir())
	d.script(reply{text: "Drew **the menu**."}, reply{err: "rate limited"}, reply{text: "Drew the cart."})
	send(app, "Sketch a menu")
	app.WaitFor("text:Drew the menu.", 5*time.Second)
	turns := func() []*transcript.Turn { return e.a.m.Backend().State().Conversation(e.a.agent.GetUntracked()).Turns }
	first := turns()[0].ID
	app.Press("id:turn-actions-" + first + " >> label:Copy")
	if got := app.Clipboard; got != "Drew **the menu**." {
		t.Fatalf("copy put %q on the clipboard", got)
	}
	if app.Exists("id:turn-actions-" + first + " >> label:Retry") {
		t.Fatal("a reply that came offers a retry")
	}
	// A failed turn sends its message again.
	send(app, "Sketch a cart")
	app.WaitFor("text:rate limited", 5*time.Second)
	failed := turns()[1].ID
	app.WaitFor("id:turn-actions-"+failed+" >> label:Retry", time.Second)
	app.Press("id:turn-actions-" + failed + " >> label:Retry")
	app.WaitFor("text:Drew the cart.", 5*time.Second)
	if _, prompts, _ := d.get(); len(prompts) != 3 || !strings.HasSuffix(prompts[2], "Sketch a cart") {
		t.Fatalf("prompts %q", prompts)
	}
}

func TestTheDockedAssistantSaysHowARunItHidEnded(t *testing.T) {
	app, e, d := startAssistant(t)
	openPath(t, app, e, t.TempDir())
	hold, again := make(chan struct{}), make(chan struct{})
	d.script(reply{hold: hold, text: "Which screens come first?\nThen I draw them."}, reply{hold: again, err: "the agent crashed"})
	send(app, "Plan an app")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })
	pressWorkspace(app)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	if app.Exists("id:assistant-unseen") {
		t.Fatal("the composer tells of a run still going")
	}
	// Asking to fix a file while the agent works opens the conversation,
	// which says why nothing more is sent.
	app.Post(func() { e.a.ask()("Fix it") })
	app.WaitUntil(time.Second, func() bool { return chatOpen(app) })
	pressWorkspace(app)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	close(hold)
	// The composer at rest tells the reply's first line, which opens the
	// conversation.
	app.WaitFor("id:assistant-unseen >> text:Which screens come first?", 5*time.Second)
	app.Press("id:assistant-unseen")
	app.WaitUntil(time.Second, func() bool { return chatOpen(app) && !app.Exists("id:assistant-unseen") })
	if _, prompts, _ := d.get(); len(prompts) != 1 {
		t.Fatalf("prompts %q", prompts)
	}
	// A failure says why.
	send(app, "Go on")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })
	pressWorkspace(app)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	close(again)
	app.WaitFor("id:assistant-unseen >> text:the agent crashed", 5*time.Second)
}

func TestAnEmptyConversationSuggestsWhatToAsk(t *testing.T) {
	app, e, _ := startAssistant(t)
	openPath(t, app, e, t.TempDir())
	waitComposer(app)
	app.Focus("id:composer-input")
	app.WaitFor("text:Let's design an app together", 5*time.Second)
	app.Press("role:button Draw the onboarding flow for new users")
	app.WaitUntil(time.Second, func() bool { return app.Find("id:composer-input").Text == "Draw the onboarding flow for new users" })
	if !core.Untracked(e.cx, func() bool { return e.a.composer.HoldsFocus() }) {
		t.Fatal("a suggestion leaves the focus out of the composer")
	}
}

func TestConversationsResumeAcrossTheirAgents(t *testing.T) {
	claude, codex := &scripted{}, &scripted{tool: agentio.Codex}
	app, e := startAgents(t, []*scripted{claude, codex})
	dir := t.TempDir()
	openPath(t, app, e, dir)
	claude.script(reply{text: "Sure."})
	send(app, "Sketch a sign-in screen")
	app.WaitFor("text:Sure.", 5*time.Second)
	model := agentio.Key(agentio.Codex, "gpt")
	app.Post(func() {
		id := e.a.agent.GetUntracked()
		e.a.m.Do(func(b agio.Backend) error { return b.Choose(id, agio.Choice{Model: &model}) }, nil)
	})
	codex.script(reply{text: "Done."})
	app.WaitUntil(5*time.Second, func() bool {
		return e.a.m.Backend().State().Conversation(e.a.agent.GetUntracked()).Model == model
	})
	send(app, "Add a password field")
	app.WaitFor("text:Done.", 5*time.Second)
	var stored string
	app.WaitUntil(5*time.Second, func() bool {
		stored, _ = app.Storage().GetItem("editor.chats")
		return strings.Contains(stored, "codex-session-1")
	})
	var saved map[string][]savedChat
	if err := json.Unmarshal([]byte(stored), &saved); err != nil || len(saved[dir]) != 1 || len(saved[dir][0].Earlier) != 1 || saved[dir][0].Earlier[0].Cursor != "session-1" {
		t.Fatalf("saved %s", stored)
	}

	// Another start resumes it as one conversation, with both agents'
	// sessions.
	claude2, codex2 := &scripted{}, &scripted{tool: agentio.Codex}
	again, e2 := startAgents(t, []*scripted{claude2, codex2}, nsgotest.Storage(map[string]string{keyFolder: dir, "editor.chats": stored}))
	again.WaitUntil(5*time.Second, func() bool {
		chats := core.Untracked(e2.cx, e2.a.chats)
		return len(chats) == 1 && chats[0].Cursor == "codex-session-1" && len(chats[0].Earlier) == 1
	})
	codex2.script(reply{steps: []step{{view: true}}, text: "Continuing the design."})
	send(again, "Continue the design")
	again.WaitFor("text:Continuing the design.", 5*time.Second)
	started, _, views := codex2.get()
	if len(started) != 1 || started[0].Cursor != "codex-session-1" ||
		len(views) != 1 || !strings.HasPrefix(views[0], designInstructions(dir)+"\n\n") {
		t.Fatalf("resumed starts %+v, views %q", started, views)
	}
}

func TestTheBannerSaysWhyNoAgentCanRun(t *testing.T) {
	app, e, _ := startAssistant(t)
	found := agio.Tool{Tool: agentio.Claude, Path: "/bin/claude"}
	codex := agio.Tool{Tool: agentio.Codex, Path: "/bin/codex"}
	expired := agio.Tool{Tool: agentio.Claude, Path: "/bin/claude", Catalog: agentio.Catalog{Models: []agentio.Model{{Tool: agentio.Claude, ID: "opus"}}}}
	conv := &agio.Conversation{ID: "c", Model: agentio.Key(agentio.Claude, "opus")}
	for _, c := range []struct {
		state agio.State
		want  []string
	}{
		{agio.State{Tools: []agio.Tool{{Tool: agentio.Claude}}}, []string{"No coding agent found. Install a supported one, such as Claude Code, Codex or Grok Build, then look again."}},
		{agio.State{Tools: []agio.Tool{withErr(found, "cannot list models"), withOff(codex)}}, []string{"Claude Code: cannot list models"}},
		{agio.State{Tools: []agio.Tool{withOff(found), withOff(codex)}}, []string{"The coding agents are turned off. Turn one on in the agents' settings."}},
		{agio.State{Tools: []agio.Tool{withModelsOff(expired)}}, []string{"No models are enabled. Enable them in Settings › Agents."}},
		{agio.State{Tools: []agio.Tool{expired}, Quotas: []agio.Quota{{Provider: "claude", Expired: true}}, Conversations: []*agio.Conversation{conv}},
			nil},
	} {
		var got []string
		app.Post(func() {
			for _, n := range notices(locales.For(e.cx), c.state, "c", "") {
				got = append(got, n.text)
			}
		})
		app.Settle()
		if !slices.Equal(got, c.want) {
			t.Errorf("notices %q, want %q", got, c.want)
		}
	}
}

func withErr(t agio.Tool, err string) agio.Tool { t.Err = err; return t }
func withOff(t agio.Tool) agio.Tool             { t.Disabled = true; return t }
func withModelsOff(t agio.Tool) agio.Tool {
	for _, m := range t.Catalog.Models {
		t.DisabledModels = append(t.DisabledModels, m.ID)
	}
	return t
}

// TestAgoDatesBriefly dates a conversation's last change in the menu's units, a time never set as now.
func TestAgoDatesBriefly(t *testing.T) {
	tr := locales.In("en")
	now := time.Now()
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Time{}, "now"},
		{now.Add(-30 * time.Second), "now"},
		{now.Add(-5 * time.Minute), "5m"},
		{now.Add(-3 * time.Hour), "3h"},
		{now.Add(-50 * time.Hour), "2d"},
	} {
		if got := ago(tr, c.at); got != c.want {
			t.Errorf("ago(%v) = %q, want %q", now.Sub(c.at), got, c.want)
		}
	}
}

// TestHostsFocusStopAndSearchTheAssistant opens the conversation, finds in it and stops its agent from the host's actions, as a menu does.
func TestHostsFocusStopAndSearchTheAssistant(t *testing.T) {
	app, e, d := startAssistant(t)
	openPath(t, app, e, t.TempDir())
	waitComposer(app)
	app.Post(e.FocusAssistant)
	app.WaitUntil(time.Second, func() bool { return chatOpen(app) })
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	d.script(reply{hold: hold, text: "Done."})
	send(app, "Draw a sign-in screen")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })
	app.Post(e.FindInConversation)
	app.WaitUntil(time.Second, func() bool { return e.a.state != nil && e.a.state.SearchOpen() })
	app.Post(e.StopAssistant)
	app.WaitUntil(5*time.Second, func() bool { return !core.Untracked(e.cx, e.Working) })
}

func TestTurnStatsAndGatewayModelGrouping(t *testing.T) {
	tr := locales.In("en")
	now := time.Now()
	if got := turnStats(tr, &transcript.Turn{Status: transcript.Completed}, now); len(got) != 0 {
		t.Fatalf("empty turnStats = %v", got)
	}
	done := &transcript.Turn{
		Status:     transcript.Completed,
		Input:      1200,
		Output:     300,
		Paced:      300,
		Generating: 3 * time.Second,
	}
	if got, want := turnStats(tr, done, now), []string{"1.5k tokens", "100 tok/s"}; !slices.Equal(got, want) {
		t.Fatalf("completed turnStats = %v, want %v", got, want)
	}
	running := &transcript.Turn{
		Status: transcript.Running,
		Input:  1000,
		Stream: transcript.Stream{Bytes: 400, Since: now.Add(-2 * time.Second)},
	}
	if got, want := turnStats(tr, running, now), []string{"1.1k tokens", "50 tok/s"}; !slices.Equal(got, want) {
		t.Fatalf("running turnStats = %v, want %v", got, want)
	}
	burst := &transcript.Turn{
		Status:     transcript.Completed,
		Input:      500,
		Output:     10000,
		Paced:      10000,
		Generating: time.Second,
	}
	if got, want := turnStats(tr, burst, now), []string{"10.5k tokens"}; !slices.Equal(got, want) {
		t.Fatalf("burst turnStats = %v, want %v (speed above MaxSpeed omitted)", got, want)
	}

	models := []agentio.Model{
		{Tool: agentio.Claude, ID: "opus", Name: "Opus", Provider: "Anthropic"},
		{Tool: agentio.Claude, ID: "a", Name: "everyapi/gpt-6.2-astra", Provider: "everyapi"},
		{Tool: agentio.Claude, ID: "haiku", Name: "Haiku", Provider: "Anthropic"},
		{Tool: agentio.Claude, ID: "b", Name: "everyapi/kimi-k3", Provider: "everyapi"},
		{Tool: agentio.Codex, ID: "gpt", Name: "GPT"},
	}
	var grouped []string
	for _, m := range byGroup(models) {
		grouped = append(grouped, modelGroup(m)+" "+m.ID)
	}
	want := []string{"Claude Code opus", "Claude Code haiku", "Claude Code · everyapi a", "Claude Code · everyapi b", "Codex gpt"}
	if !slices.Equal(grouped, want) {
		t.Fatalf("byGroup = %v, want %v", grouped, want)
	}
	if reflect.ValueOf(modelIcon(agentio.Model{Tool: agentio.Claude, Provider: "everyapi"})).Pointer() != reflect.ValueOf(chatview.EveryAPIIcon()).Pointer() {
		t.Fatal("EveryAPI gateway model did not use chatview.EveryAPIIcon")
	}
}

func TestAssistantPopoversKeepComposerExpanded(t *testing.T) {
	app, e, _ := startAssistant(t, nsgotest.Idiom(core.IdiomDesktop))
	openPath(t, app, e, t.TempDir())
	waitComposer(app)
	app.Focus("id:composer-input")
	app.WaitFor("id:model-picker", time.Second)
	if !chatOpen(app) {
		t.Fatal("assistant did not expand on focus")
	}

	// Opening the model list and pressing another button inside the dialog
	// closes the model list without collapsing the composer.
	app.Press("id:model-picker")
	app.WaitFor("id:model-claude:sonnet", time.Second)
	asked := askedSettings
	app.Press("id:open-settings")
	app.WaitForGone("id:model-claude:sonnet", time.Second)
	if askedSettings != asked+1 || !chatOpen(app) || !app.Exists("id:model-picker") {
		t.Fatalf("pressing a dialog button with the model list open collapsed the assistant: asked=%d open=%v picker=%v",
			askedSettings-asked, chatOpen(app), app.Exists("id:model-picker"))
	}

	// Choosing a model with reasoning efforts keeps the composer expanded
	// and shows the effort picker.
	app.Press("id:model-picker")
	app.WaitFor("id:model-claude:sonnet", time.Second)
	app.Press("id:model-claude:sonnet")
	app.WaitFor("id:effort-picker", 2*time.Second)
	if !chatOpen(app) {
		t.Fatal("choosing a model collapsed the assistant")
	}

	// Opening the model list and clicking directly on the effort picker
	// closes the model list, opens the effort picker, and keeps the composer expanded.
	app.Press("id:model-picker")
	app.WaitFor("id:model-claude:opus", time.Second)
	app.Press("id:effort-picker")
	app.WaitForGone("id:model-claude:opus", time.Second)
	app.WaitFor("id:effort-picker-bar", time.Second)
	if !chatOpen(app) {
		t.Fatal("switching from model list to effort picker collapsed the assistant")
	}

	// Clicking the composer input closes the effort picker without collapsing
	// the composer; opening the effort picker again keeps the composer
	// expanded, even if the platform blurs the prior responder before focusing the panel.
	app.Press("id:composer-input")
	app.WaitForGone("id:effort-picker-bar", time.Second)
	if !chatOpen(app) {
		t.Fatal("clicking composer input with effort picker open collapsed the assistant")
	}
	app.Press("id:effort-picker")
	app.WaitFor("id:effort-picker-bar", time.Second)
	if !chatOpen(app) {
		t.Fatal("opening the effort picker collapsed the assistant")
	}
	app.Post(func() {
		if r := core.FocusedRef(e.cx); r != nil {
			r.Blur()
		}
	})
	app.Settle()
	if !chatOpen(app) || !app.Exists("id:effort-picker-bar") {
		t.Fatalf("transient blur while effort picker was open collapsed the assistant: open=%v bar=%v",
			chatOpen(app), app.Exists("id:effort-picker-bar"))
	}

	// Collapsing the assistant closes the effort picker so expanding the
	// composer again does not show it by default.
	app.Post(e.a.collapse)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	if app.Exists("id:effort-picker-bar") {
		t.Fatal("effort picker stayed open after collapse")
	}
	app.Focus("id:composer-input")
	app.WaitFor("id:effort-picker", time.Second)
	if !chatOpen(app) || app.Exists("id:effort-picker-bar") {
		t.Fatalf("reopening the composer showed a stale effort popover: open=%v bar=%v",
			chatOpen(app), app.Exists("id:effort-picker-bar"))
	}

	// Moving focus to another pane of the window still collapses the assistant.
	app.Press("id:effort-picker")
	app.WaitFor("id:effort-picker-bar", time.Second)
	pressWorkspace(app)
	app.WaitUntil(time.Second, func() bool { return !chatOpen(app) })
	app.Focus("id:composer-input")
	app.WaitFor("id:effort-picker", time.Second)
	if app.Exists("id:effort-picker-bar") {
		t.Fatal("reopening after workspace click showed a stale effort popover")
	}
}
