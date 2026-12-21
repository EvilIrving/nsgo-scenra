package scenraview

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	agio "github.com/nsgo-dev/nsgo-agio"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/transcript"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// assistant gives the open folder conversations of Options.Agents about
// it, one shown at a time, each starting its agent with its first message.
// The agent edits the folder's files itself, as the app's skill teaches,
// and asks the app's Server what the user sees. The conversations whose
// agents started a session are kept by folder, so opening the folder again
// resumes them.
type assistant struct {
	cx *core.Scope
	e  *Editor
	m  *chatview.Model
	// agent is the ID of the conversation shown, "" until there is one;
	// creating says one is being made.
	agent    *core.Signal[string]
	creating bool
	// dir is the folder whose conversations the backend holds, and
	// restoring how many of its saved ones are still being resumed.
	dir       string
	restoring int
	// saved are the conversations kept by folder, newest first, which key,
	// when set, keeps in the storage; resumed are the cursors the
	// conversations resumed this run were saved with first, by ID.
	saved   map[string][]savedChat
	key     string
	resumed map[string]string
	// gone are the conversations being removed, which are no longer kept.
	gone map[string]bool
	// last is the agent, model and its settings chosen last, which new
	// conversations start with and choiceKey, when set, keeps in the
	// storage.
	last      choice
	choiceKey string
	// state scrolls the transcript shown, nil while none shows; composer
	// is the composer's editor, which focused says has the focus, or a
	// view of the assistant has, and popups the pickers and menus it
	// opens.
	state    *chat.ConversationState
	card     *core.Ref
	composer *core.Ref
	focused  *core.Signal[bool]
	popups   []*core.Signal[bool]
	// drop attaches the files dropped on the assistant's card to the composer's message, which dragging says are being dragged over it; the composer sets both.
	drop     func(uris []string)
	dragging *core.Signal[bool]
	// clock ticks each second while the conversation shown runs, for
	// its timer.
	clock *core.Signal[time.Time]
	// unseen is the conversation whose run ended while the conversation
	// hid, "" once the assistant has the focus again or another
	// conversation shows, so the composer at rest says how it ended.
	unseen *core.Signal[string]
	// draft is the composer's draft, nil until the composer shows.
	draft *core.Signal[string]
}

// choice is a conversation's model, as its agent.Key naming its agent,
// reasoning effort and service tier.
type choice struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	Tier   string `json:"tier,omitempty"`
}

// savedChat is what resumes a conversation: its agent's session, those of
// the agents it switched from, and its choices.
type savedChat struct {
	Title   string         `json:"title,omitempty"`
	Model   string         `json:"model"`
	Effort  string         `json:"effort,omitempty"`
	Tier    string         `json:"tier,omitempty"`
	Cursor  string         `json:"cursor"`
	Earlier []agio.Session `json:"earlier,omitempty"`
	Created time.Time      `json:"created,omitzero"`
	Updated time.Time      `json:"updated,omitzero"`
}

// first names a saved conversation by its first session, which stays as
// its agent switches, while Cursor names the latest.
func (s savedChat) first() string {
	if len(s.Earlier) > 0 {
		return s.Earlier[0].Cursor
	}
	return s.Cursor
}

// same reports whether s and o resume the same way.
func (s savedChat) same(o savedChat) bool {
	return s.Title == o.Title && s.Model == o.Model && s.Effort == o.Effort && s.Tier == o.Tier && s.Cursor == o.Cursor &&
		slices.Equal(s.Earlier, o.Earlier) && s.Created.Equal(o.Created) && s.Updated.Equal(o.Updated)
}

// firstSession is c's first session, as savedChat.first names it.
func firstSession(c *agio.Conversation) string {
	if len(c.Earlier) > 0 {
		return c.Earlier[0].Cursor
	}
	return c.Cursor
}

func newAssistant(cx *core.Scope, e *Editor) *assistant {
	a := &assistant{cx: cx, e: e, m: e.opts.Agents, agent: core.NewSignal(cx, ""),
		saved: map[string][]savedChat{}, resumed: map[string]string{}, gone: map[string]bool{},
		card: &core.Ref{}, composer: &core.Ref{}, focused: core.NewSignal(cx, false), clock: core.NewSignal(cx, time.Now()), unseen: core.NewSignal(cx, "")}
	if a.m == nil {
		return a
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				cx.Post(func() {
					if a.busy() {
						a.clock.Set(time.Now())
					}
				})
			case <-done:
				return
			}
		}
	}()
	cx.Cleanup(func() { close(done) })
	if e.opts.Remember != "" {
		a.key = e.opts.Remember + ".chats"
		a.choiceKey = e.opts.Remember + ".choice"
		a.reload()
	}
	// The open folder gets its conversations, whose agents stop as the
	// editor goes.
	cx.Effect(func() {
		dir := e.folder.Get()
		cx.Untrack(func() { a.open(dir) })
	})
	cx.Cleanup(func() {
		for _, c := range a.chats() {
			id := c.ID
			a.m.Do(func(b agio.Backend) error { return b.Remove(id) }, nil)
		}
	})
	// What resumes them follows the backend.
	cx.Effect(func() {
		s := a.m.State()
		cx.Untrack(func() { a.note(s) })
	})
	// What the user chooses in the conversation shown is what new ones
	// start with; what it shows first is only what it was made or
	// resumed with, or known once the agents' models load.
	var seen string
	var was choice
	cx.Effect(func() {
		id := a.agent.Get()
		c := a.m.Conversation(id)
		now := choice{Model: c.Model, Effort: c.Effort, Tier: c.Tier}
		cx.Untrack(func() {
			if id != "" && id == seen && was.Model != "" && now.Model != "" && now != was {
				a.choose(now)
			}
			seen, was = id, now
		})
	})
	// A run of the conversation shown that ends while the conversation
	// hides leaves word of it, unless the user stopped it.
	var ran string
	cx.Effect(func() {
		id := a.agent.Get()
		c := a.m.Conversation(id)
		cx.Untrack(func() {
			// Word of another conversation's run would show this one.
			if u := a.unseen.Get(); u != "" && u != id {
				a.unseen.Set("")
			}
			if !c.Running && ran == id && id != "" && !a.expanded() && len(c.Turns) > 0 && c.Turns[len(c.Turns)-1].Status != transcript.Cancelled {
				a.unseen.Set(id)
			}
			ran = ""
			if c.Running {
				ran = id
			}
		})
	})
	return a
}

// reload reads again the conversations kept and the choice made last,
// which other editors under the same keys change too.
func (a *assistant) reload() {
	st := a.cx.Storage()
	if a.key != "" {
		saved := map[string][]savedChat{}
		if data, ok := st.GetItem(a.key); ok {
			json.Unmarshal([]byte(data), &saved)
		}
		a.saved = saved
	}
	if a.choiceKey != "" {
		if data, ok := st.GetItem(a.choiceKey); ok {
			json.Unmarshal([]byte(data), &a.last)
		}
	}
}

// choose keeps c as the choice new conversations start with.
func (a *assistant) choose(c choice) {
	if c == a.last {
		return
	}
	a.last = c
	if a.choiceKey == "" {
		return
	}
	if data, err := json.Marshal(c); err == nil {
		a.cx.Storage().SetItem(a.choiceKey, string(data))
	}
}

// prompt names the editor and keeps the launch argument on one line.
func (a *assistant) prompt(dir string) string {
	if a.e.opts.Server == nil {
		return designInstructions(dir)
	}
	return "You are designing in Scenra. On your first turn, including after resuming, call Scenra's " + ToolView +
		" with tab " + folderID(dir) + " and include_instructions=true. Read its design instructions and check the selection before editing. Use that tab for every Scenra tool."
}

// designInstructions are the workflow for designing in the editor of dir.
func designInstructions(dir string) string {
	return "You are an app designer working in Scenra, a design and flow editor. The user has the folder " + dir + ` open in it, in the tab ` + folderID(dir) + `, beside this conversation, which is about the folder's Scenra files, kept in its design folder when it has none of its own, as ` + ToolView + ` tells: each holds one design of a screen or one flow chart. Edit and make them as the scenra skill says, and ask the scenra MCP server's ` + ToolView + ` tool what the user sees and has selected before you change them, as the scenra-app skill says. Give each of its tools tab "` + folderID(dir) + `", as other tabs show other folders.

Discuss the app with the user: ask about its screens, what each shows, the steps, decisions, actors and edge cases of what happens on them when they are unclear, suggest improvements, and draw as you agree. Reply in the user's language.`
}

// open shows the conversations about the folder dir in place of the
// previous folder's, whose agents stop: its saved ones resumed, the
// newest shown, or a new one.
func (a *assistant) open(dir string) {
	if dir == a.dir {
		return
	}
	for _, c := range a.chats() {
		id := c.ID
		a.m.Do(func(b agio.Backend) error { return b.Remove(id) }, nil)
	}
	a.dir, a.restoring = dir, 0
	a.agent.Set("")
	if dir == "" {
		return
	}
	saved := a.saved[dir]
	if len(saved) == 0 {
		a.create()
		return
	}
	a.restoring = len(saved)
	for _, s := range slices.Backward(saved) {
		c := agio.Create{Dir: dir, Title: s.Title, SystemPrompt: a.prompt(dir), Model: s.Model, Effort: s.Effort, Tier: s.Tier,
			Cursor: s.Cursor, Earlier: s.Earlier, Created: s.Created, Updated: s.Updated}
		var id string
		a.m.Do(func(b agio.Backend) (err error) {
			id, err = b.Create(c)
			return err
		}, func(err error) {
			if a.dir != dir {
				if err == nil {
					a.m.Do(func(b agio.Backend) error { return b.Remove(id) }, nil)
				}
				return
			}
			if err == nil {
				a.resumed[id] = s.first()
			}
			if a.restoring--; a.restoring == 0 {
				a.showLatest()
			}
		})
	}
}

// showLatest shows the folder's latest conversation, or a new one.
func (a *assistant) showLatest() {
	if chats := a.chats(); len(chats) > 0 {
		a.agent.Set(chats[0].ID)
		return
	}
	a.create()
}

// chats are the conversations about the open folder, the latest first,
// as the backend has them now.
func (a *assistant) chats() []*agio.Conversation {
	if a.m == nil || a.dir == "" {
		return nil
	}
	return folderChats(a.m.Backend().State(), a.dir)
}

// folderChats are s's conversations about the folder dir, the latest
// first.
func folderChats(s agio.State, dir string) []*agio.Conversation {
	var chats []*agio.Conversation
	for _, c := range s.Conversations {
		if c.Dir == dir {
			chats = append(chats, c)
		}
	}
	slices.SortStableFunc(chats, func(x, y *agio.Conversation) int { return lastActive(y).Compare(lastActive(x)) })
	return chats
}

// lastActive is when c last changed.
func lastActive(c *agio.Conversation) time.Time {
	if c.Updated.After(c.Created) {
		return c.Updated
	}
	return c.Created
}

// chatTitle names c: its title, else its first message's first line, ""
// before it has either.
func chatTitle(c *agio.Conversation) string {
	if c.Title != "" {
		return c.Title
	}
	if len(c.Turns) == 0 {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(c.Turns[0].Prompt), "\n")
	if r := []rune(line); len(r) > 60 {
		line = string(r[:60]) + "…"
	}
	return line
}

// note keeps what resumes the open folder's conversations whose agents
// started a session, and those saved that could not be resumed, such as
// while the agent is turned off.
func (a *assistant) note(s agio.State) {
	if a.dir == "" {
		return
	}
	var kept []savedChat
	live := map[string]bool{}
	for _, c := range folderChats(s, a.dir) {
		if a.gone[c.ID] {
			continue
		}
		live[firstSession(c)], live[a.resumed[c.ID]] = true, true
		if (c.Cursor != "" || len(c.Earlier) > 0) && c.Model != "" {
			kept = append(kept, savedChat{Title: chatTitle(c), Model: c.Model, Effort: c.Effort, Tier: c.Tier,
				Cursor: c.Cursor, Earlier: c.Earlier, Created: c.Created, Updated: c.Updated})
		}
	}
	for _, c := range a.saved[a.dir] {
		if !live[c.first()] {
			kept = append(kept, c)
		}
	}
	slices.SortStableFunc(kept, func(x, y savedChat) int { return y.Updated.Compare(x.Updated) })
	a.keep(kept)
}

// keep saves chats as the open folder's, among the other folders' kept
// since.
func (a *assistant) keep(chats []savedChat) {
	if slices.EqualFunc(chats, a.saved[a.dir], savedChat.same) {
		return
	}
	a.reload()
	if len(chats) == 0 {
		delete(a.saved, a.dir)
	} else {
		a.saved[a.dir] = chats
	}
	if a.key == "" {
		return
	}
	if data, err := json.Marshal(a.saved); err == nil {
		a.cx.Storage().SetItem(a.key, string(data))
	}
}

// create starts a conversation about the open folder, working in it, with
// the choice made last, and shows it.
func (a *assistant) create() {
	dir := a.dir
	if a.m == nil || dir == "" || a.creating {
		return
	}
	a.creating = true
	a.reload()
	c := agio.Create{Dir: dir, SystemPrompt: a.prompt(dir), Model: a.last.Model, Effort: a.last.Effort, Tier: a.last.Tier}
	a.m.Create(c, func(id string) {
		a.creating = false
		if a.dir != dir {
			a.m.Do(func(b agio.Backend) error { return b.Remove(id) }, nil)
			return
		}
		a.agent.Set(id)
	})
}

// newChat shows a new conversation, unless the one shown is still new,
// and puts the focus in the composer.
func (a *assistant) newChat() {
	if a.m == nil || a.restoring > 0 {
		return
	}
	a.focus()
	if c := a.m.Backend().State().Conversation(a.agent.GetUntracked()); c != nil && !c.Bound && len(c.Turns) == 0 {
		return
	}
	a.create()
}

// restWidth is the docked composer's widest while the conversation
// hides, and chatHeight the conversation's height over it.
const (
	restWidth  core.Points = 400
	chatHeight core.Points = 520
)

// openLayout is how the docked conversation and composer open and close.
// Only frames change, so nothing appears or goes.
var openLayout = core.LayoutAnimation{Update: &core.LayoutTransition{Curve: core.LayoutEaseInEaseOut, Duration: 240 * time.Millisecond}}

// setFocused says whether the assistant has the focus, opening or
// closing the conversation smoothly as that changes.
func (a *assistant) setFocused(on bool) {
	if on {
		a.unseen.Set("")
	}
	if on == a.focused.GetUntracked() {
		return
	}
	a.cx.AnimateLayout(openLayout)
	a.focused.Set(on)
}

// focus puts the focus in the composer, which shows the conversation.
func (a *assistant) focus() {
	a.setFocused(true)
	a.composer.Focus()
}

// collapse takes the focus from the assistant, which hides the
// conversation and leaves the composer.
func (a *assistant) collapse() {
	if !core.Untracked(a.cx, a.expanded) {
		return
	}
	a.cx.Batch(func() {
		a.setFocused(false)
		for _, p := range slices.Clone(a.popups) {
			p.Set(false)
		}
	})
	if a.card.HoldsFocus() {
		if r := core.FocusedRef(a.cx); r != nil {
			r.Blur()
		}
	} else if a.composer.HoldsFocus() {
		a.composer.Blur()
	}
}

// expanded says the conversation shows over the composer: while the
// focus is in the assistant or one of its popups is open.
func (a *assistant) expanded() bool {
	open := a.focused.Get()
	for _, p := range a.popups {
		open = p.Get() || open
	}
	return open
}

// popup is whether a picker or menu of the assistant is open, which keeps
// the conversation showing as the focus moves into it.
func (a *assistant) popup(cx *core.Scope) *core.Signal[bool] {
	p := core.NewSignal(cx, false)
	a.popups = append(a.popups, p)
	cx.Cleanup(func() { a.popups = slices.DeleteFunc(a.popups, func(q *core.Signal[bool]) bool { return q == p }) })
	return p
}

// now is the time, following the clock while the agent works.
func (a *assistant) now() time.Time {
	a.clock.Get()
	return time.Now()
}

// show shows the conversation id.
func (a *assistant) show(id string) { a.agent.Set(id) }

// remove forgets the conversation id and stops its agent, showing the
// latest of the others, or a new one.
func (a *assistant) remove(id string) {
	c := a.m.Backend().State().Conversation(id)
	if c == nil {
		return
	}
	a.keep(slices.DeleteFunc(slices.Clone(a.saved[a.dir]), func(s savedChat) bool {
		first := s.first()
		return first != "" && (first == firstSession(c) || first == a.resumed[id])
	}))
	delete(a.resumed, id)
	a.gone[id] = true
	a.m.Do(func(b agio.Backend) error { return b.Remove(id) }, func(error) {
		delete(a.gone, id)
		if a.agent.GetUntracked() == id {
			a.showLatest()
		}
	})
}

// ask sends prompt to the conversation, saving the documents first; nil
// without agents.
func (a *assistant) ask() func(prompt string) {
	if a.m == nil {
		return nil
	}
	return func(prompt string) {
		// The conversation shows either way, so what keeps the agent from
		// working shows with it.
		a.focus()
		id := a.agent.GetUntracked()
		s := a.m.Backend().State()
		c := s.Conversation(id)
		if c == nil || c.Running || !(s.Ready() || c.Bound) {
			return
		}
		a.sent()
		a.m.Do(func(b agio.Backend) error { return b.Send(id, agio.Message{Text: prompt}) }, nil)
	}
}

// openAgents shows the app's settings of the agents, nil when the app
// gives none.
func (a *assistant) openAgents() func() {
	if open := a.e.opts.OpenAgents; open != nil {
		return open
	}
	return a.e.opts.OpenSettings
}

// suggest puts prompt in the composer, with the focus, for the user to
// send or change.
func (a *assistant) suggest(prompt string) {
	if a.draft != nil {
		a.draft.Set(prompt)
	}
	a.focus()
}

// sent saves the documents, so what the agent reads is what the user
// sees, and keeps the conversation's choice, as a message is sent.
func (a *assistant) sent() {
	a.e.saveQuietly()
	if c := a.m.Backend().State().Conversation(a.agent.GetUntracked()); c != nil && c.Model != "" {
		a.choose(choice{Model: c.Model, Effort: c.Effort, Tier: c.Tier})
	}
	if a.e.opts.OnSend != nil {
		a.e.opts.OnSend()
	}
}

// working says the agent is at work, while which the user cannot edit
// the files; a caller reading it follows.
func (a *assistant) working() bool {
	if a.m == nil {
		return false
	}
	id := a.agent.Get()
	return id != "" && a.m.Conversation(id).Running
}

// anyWorking says an agent of a conversation about the folder is at work, shown or not; a caller reading it follows.
func (a *assistant) anyWorking() bool {
	if a.m == nil {
		return false
	}
	for _, c := range folderChats(a.m.State(), a.e.folder.Get()) {
		if c.Running {
			return true
		}
	}
	return false
}

// busy is working as the backend has it now, which the model follows a
// little later, for actions to check.
func (a *assistant) busy() bool {
	if a.m == nil {
		return false
	}
	c := a.m.Backend().State().Conversation(a.agent.GetUntracked())
	return c != nil && c.Running
}

// stop stops the agent of the conversation shown while it works.
func (a *assistant) stop() {
	if !a.busy() {
		return
	}
	id := a.agent.GetUntracked()
	a.m.Do(func(b agio.Backend) error { return b.Stop(id) }, nil)
}

// group is the undo group of a change the agent made now: its running
// turn, whose changes undo together, else none.
func (a *assistant) group() string {
	if a.m == nil {
		return ""
	}
	// The backend's state, as the model's follows it a little later.
	c := a.m.Backend().State().Conversation(a.agent.GetUntracked())
	if c == nil || !c.Running || len(c.Turns) == 0 {
		return ""
	}
	t := c.Turns[len(c.Turns)-1]
	if t.Status != transcript.Running {
		return ""
	}
	return c.ID + "/" + t.ID
}

// assistantPane is the conversation about the open folder. Docked, it
// is a composer, over which the conversation and its header show while
// the assistant has the focus; else the conversation shows over the
// composer under a header that is the window's title bar with titleBar,
// or, while no folder is open, a way to open one.
func assistantPane(cx *core.Scope, a *assistant, titleBar, docked bool) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	e := a.e
	_, drag := chrome(cx, titleBar && !docked)
	actions := []core.Node{ui.Spacer{},
		ui.IconButton{Icon: lucide.MessageSquarePlus, Label: tr.NewChat(), OnPress: a.newChat, TestID: "new-chat"}}
	if open := e.opts.OpenSettings; open != nil {
		actions = append(actions, ui.IconButton{Icon: lucide.Settings, Label: tr.Settings(), OnPress: open, TestID: "open-settings"})
	}
	header := core.View{Desktop: core.DesktopViewProps{WindowDrag: drag},
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.Shrink(0), Borders: core.Edges{Bottom: 1}},
		StyleFunc: func() core.Style {
			bar, _ := chrome(cx, titleBar && !docked)
			st := core.Style{Height: core.Pt(max(HeaderHeight, bar.Top)), Padding: core.Edges{Left: 12, Right: 8 + bar.Right},
				BorderColors: core.EdgeColors{Bottom: colors.Line()}}
			if !docked {
				st.Background = ui.Chrome(cx)
			}
			return st
		},
		Children: append([]core.Node{
			ui.Icon(lucide.Sparkles, 16, colors.Muted),
			chatPicker(cx, a),
		}, actions...)}
	placeholder := func(detail string, actions ...core.Node) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(32), Gap: 12},
			Children: []core.Node{
				ui.Icon(lucide.Workflow, 32, colors.Muted),
				ui.Text(tr.EmptyTitle(), 16, ui.Semibold, colors.Text),
				core.Text{Content: detail, Style: core.Style{FontSize: 13, LineHeight: 20, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(320)},
					StyleFunc: ui.Colored(colors.Muted)},
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, JustifyContent: core.JustifyCenter, Gap: 8, Margin: core.Edges{Top: 4}}, Children: actions},
			}}
	}
	// The transcript is built again for another conversation, as its
	// scrolling is its own; the composer stays.
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		id := a.agent.Get()
		switch {
		case e.folder.Get() == "":
			return placeholder(tr.NoFolder(),
				ui.Button{Text: tr.OpenFolder(), Icon: lucide.FolderOpen, Variant: ui.ButtonPrimary, OnPress: e.OpenFolder, TestID: "chat-open-folder"})
		case a.m == nil || id == "":
			return placeholder(tr.EmptyDetail())
		}
		state := chat.NewConversationState(cx)
		a.state = state
		cx.Cleanup(func() {
			if a.state == state {
				a.state = nil
			}
		})
		suggestion := func(text string) core.Node {
			return ui.Button{Text: text, Variant: ui.ButtonSecondary, Size: ui.SizeSmall, OnPress: func() { a.suggest(text) }}
		}
		return transcriptView(cx, a, id, state, placeholder(tr.EmptyDetail(),
			suggestion(tr.SuggestSignIn()), suggestion(tr.SuggestOnboarding()), suggestion(tr.SuggestCheckout())))
	})
	if a.m == nil {
		return core.View{Style: ui.FillRest, StyleFunc: ui.Filled(colors.Background), Children: []core.Node{header, body}}
	}
	if !docked {
		editor := composer(cx, a, a.composer, nil, func() bool { return true })
		bottom := core.Show{When: func() bool { return e.folder.Get() != "" }, Then: func(*core.Scope) core.Node {
			card := core.View{Style: core.Style{FlexShrink: core.NoShrink, Margin: core.Edges{Right: 12, Bottom: 12, Left: 12}, Padding: core.Edges{Top: 12, Right: 12, Bottom: 12, Left: 16},
				CornerRadius: 24, BorderWidth: 1},
				StyleFunc: func() core.Style {
					return a.dropLit(cx, core.Style{Background: colors.Surface(), BorderColor: colors.Border()})
				},
				Children: []core.Node{editor}}
			a.droppable(&card)
			return card
		}}
		return core.View{Style: ui.FillRest, StyleFunc: ui.Filled(colors.Background), Children: []core.Node{header, body, bottom}}
	}
	// Escape leaves the composer alone.
	cx.OnKey("escape", a.collapse)
	editor := composer(cx, a, a.composer, func() { a.setFocused(true) }, a.expanded)
	// The conversation and the composer are one card. The conversation
	// stays laid out while it hides, so it opens by growing alone.
	conversation := core.View{TestID: "assistant-chat", Children: []core.Node{header, body},
		StyleFunc: func() core.Style {
			st := core.Style{MinHeight: core.Pt(0), FlexShrink: core.Shrink(1), Overflow: core.Hidden, Height: core.Pt(0)}
			if a.expanded() {
				st.Height = core.Pt(chatHeight)
			}
			return st
		}}
	card := core.View{Ref: a.card, TestID: "assistant", Style: core.Style{Width: core.Pct(100), MaxHeight: core.Pct(100), MinHeight: core.Pt(0), CornerRadius: 24, OutlineWidth: 1},
		StyleFunc: func() core.Style {
			st := core.Style{Background: colors.Background(), OutlineColor: colors.Line(), MaxWidth: core.Pt(restWidth),
				Shadows: []core.BoxShadow{ui.Shadow(0, 1, 2, 0, ui.Black(0.05)), ui.Shadow(0, 4, 16, 0, ui.Black(0.08))}}
			if a.expanded() {
				st.MaxWidth = core.Pt(chatWidth)
			}
			return a.dropLit(cx, st)
		},
		OnFocusIn: func() { a.setFocused(true) },
		OnFocusOut: func() {
			// Opening or closing a popover inside the card can clear focus
			// transiently (on macOS overlay panels, or when a focused popup
			// control unmounts); collapse only when focus moves outside.
			if core.FocusedRef(cx) != nil && !a.card.HoldsFocus() {
				a.collapse()
			}
		},
		OnMouseDown: func(core.MouseButtonEvent) { a.setFocused(true) },
		Children: []core.Node{core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), CornerRadius: 24, Overflow: core.Hidden}, Children: []core.Node{
			conversation,
			core.View{Style: core.Style{FlexShrink: core.NoShrink, Padding: core.Edges{Top: 12, Right: 12, Bottom: 12, Left: 16}}, Children: []core.Node{editor}},
		}}},
	}
	a.droppable(&card)
	return card
}

// chatPicker names the conversation shown and, from a menu, shows or
// deletes another about the folder, once the user confirms; the
// assistant's name while there are none.
func chatPicker(cx *core.Scope, a *assistant) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	// doomed is the conversation the user asked to delete, which the
	// alert names while it is open.
	confirming := a.popup(cx)
	var doomed, doomedTitle string
	label := func(c *agio.Conversation) string {
		if t := chatTitle(c); t != "" {
			return t
		}
		return tr.NewChat()
	}
	// The items are built again only as the list or its names change.
	key := core.NewMemo(cx, func() string {
		if a.m == nil || a.e.folder.Get() == "" {
			return ""
		}
		var b strings.Builder
		for _, c := range folderChats(a.m.State(), a.e.folder.Get()) {
			b.WriteString(c.ID + "\x00" + label(c) + "\x00")
		}
		return b.String()
	})
	alert := ui.AlertDialog{Open: confirming.Get, OnOpenChange: func(o bool, _ base.Reason) { confirming.Set(o) },
		Title: tr.RemoveChatTitle(), DescriptionFunc: func() string { confirming.Get(); return tr.RemoveChatDetail(doomedTitle) }, TestID: "remove-chat-alert",
		Actions: []ui.AlertAction{
			{Text: tr.Cancel(), Variant: ui.ButtonSecondary, Role: core.AlertCancel, Default: true, TestID: "remove-chat-cancel"},
			{Text: tr.Delete(), Variant: ui.ButtonDanger, Role: core.AlertDestructive, TestID: "remove-chat-confirm",
				OnPress: func() { a.remove(doomed) }},
		}}
	picker := core.Dynamic(func(cx *core.Scope) core.Node {
		if key.Get() == "" || a.agent.Get() == "" {
			return ui.Text(tr.Assistant(), 13, ui.Semibold, colors.Text)
		}
		open := a.popup(cx)
		var items []core.Node
		for _, c := range core.Untracked(cx, func() []*agio.Conversation { return folderChats(a.m.State(), a.e.folder.GetUntracked()) }) {
			id, title := c.ID, label(c)
			// The times are read again each time the menu opens.
			when := ui.Textf(func() string { open.Get(); return ago(tr, lastActive(a.m.Conversation(id))) }, 12, ui.Regular, colors.Faint)
			when.Style.FlexShrink = core.NoShrink
			items = append(items, ui.MenuItem{Text: title, TestID: "chat-" + id,
				Checked: func() bool { return a.agent.Get() == id }, OnSelect: func() { a.show(id) },
				Trailing: row(4, when, ui.IconButton{Icon: lucide.Trash, Label: tr.RemoveChat(), Size: 22, Tint: colors.Muted,
					OnPress: func() {
						open.Set(false)
						doomed, doomedTitle = id, title
						confirming.Set(true)
					}, TestID: "remove-chat-" + id})})
		}
		items = append(items, ui.MenuSeparator{},
			ui.MenuItem{Text: tr.NewChat(), Icon: lucide.MessageSquarePlus, OnSelect: a.newChat, TestID: "chats-new"})
		name := ui.Textf(func() string { return label(a.m.Conversation(a.agent.Get())) }, 13, ui.Semibold, colors.Text)
		name.MaxLines = 1
		name.TestID = "chat-title"
		name.Style = name.Style.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})
		face := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, MinWidth: core.Pt(0), FlexShrink: core.Shrink(1),
			Padding: core.Symmetric(3, 6), CornerRadius: ui.RadiusControl},
			StyleFunc: func() core.Style { return core.Style{Hover: &core.Style{Background: ui.Alpha(colors.Text(), .08)}} },
			Children:  []core.Node{name, ui.Icon(lucide.ChevronDown, 14, colors.Muted)}}
		return ui.Menu{Open: open.Get, OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) }, Face: face, Label: tr.Chats(), Placement: core.PlaceBottom, Align: core.AlignStart, MaxHeight: 360,
			Children: items, TestID: "chats"}
	})
	return core.Group{picker, alert}
}

// ago says briefly how long ago t was, as a list of conversations dates
// them.
func ago(tr locales.Messages, t time.Time) string {
	d := time.Since(t)
	switch {
	case t.IsZero() || d < time.Minute:
		return tr.AgoNow()
	case d < time.Hour:
		return tr.AgoMinutes(int(d / time.Minute))
	case d < 24*time.Hour:
		return tr.AgoHours(int(d / time.Hour))
	}
	return tr.AgoDays(int(d / (24 * time.Hour)))
}
