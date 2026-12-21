package scenraview

import (
	_ "embed"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	agio "github.com/nsgo-dev/nsgo-agio"
	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/transcript"
	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// The assistant draws its conversations itself with NSGo's ui/chat, so
// its composer stays one view across conversations and can float alone
// at the bottom of the window while the transcript hides.

// chatWidth is the reading width of the transcript and the composer's
// widest.
const chatWidth core.Points = 720

// transcriptView shows the conversation id's turns, scrolled by state,
// or, before the first, the assistant's greeting.
func transcriptView(cx *core.Scope, a *assistant, id string, state *chat.ConversationState, empty core.Node) core.Node {
	m := a.m
	tr := locales.For(cx)
	conv := func() *agio.Conversation { return m.Conversation(id) }
	turns := core.NewMemoFunc(cx, func() []string {
		var ids []string
		for _, t := range conv().Turns {
			ids = append(ids, t.ID)
		}
		return ids
	}, slices.Equal).Get
	return core.View{Style: ui.FillRest, Children: []core.Node{
		chat.Conversation{State: state, JumpLabel: tr.JumpLatest(), ContentWidth: chatWidth, TestID: "conversation", Children: []core.Node{
			core.Show{When: func() bool { return conv().Loading }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{AlignSelf: core.AlignCenter}, Children: []core.Node{ui.Spinner{Size: 20, Label: tr.LoadingHistory()}}}
			}},
			core.Each(turns, func(t string) string { return t }, func(cx *core.Scope, t func() string, _ func() int) core.Node {
				return chatTurn(cx, a, id, state, core.Untracked(cx, t))
			}),
		}},
		core.Show{When: func() bool { c := conv(); return len(c.Turns) == 0 && !c.Loading }, Then: func(*core.Scope) core.Node {
			return core.View{NoFocus: true, Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				Children: []core.Node{empty}}
		}},
	}}
}

// chatTurn shows the turn tid of the conversation id.
func chatTurn(cx *core.Scope, a *assistant, id string, state *chat.ConversationState, tid string) core.Node {
	m := a.m
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	current := func() *transcript.Turn {
		for _, t := range m.Conversation(id).Turns {
			if t.ID == tid {
				return t
			}
		}
		return &transcript.Turn{ID: tid}
	}
	final := func() *transcript.Segment { return current().Final() }
	markdown := func(text string) chat.View {
		return func(cx *core.Scope) core.Node { return markdownView(cx, func() string { return text }) }
	}
	return chat.Turn{Conversation: state, TestID: "turn-" + tid,
		Status: func() chat.Status { return chatStatus(current().Status) },
		Summary: func() string {
			t := current()
			if !t.Started.IsZero() && t.Ended.After(t.Started) {
				return tr.WorkedFor(duration(tr, t.Ended.Sub(t.Started)))
			}
			return tr.Worked()
		},
		Working: func() string {
			if m.Conversation(id).Starting {
				return tr.StartingStatus()
			}
			return tr.WorkingFor(duration(tr, a.now().Sub(current().Started)))
		},
		Prompt: func(cx *core.Scope) core.Node {
			t := core.Untracked(cx, current)
			text := wrapped(t.Prompt, 13.5, colors.Text)
			if len(t.Files) == 0 {
				return text
			}
			chips := make([]core.Node, len(t.Files))
			for i, f := range t.Files {
				chips[i] = chat.Attachment{Label: pathBase(f)}
			}
			return column(6, core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: chips}, text)
		},
		Steps:    func() []chat.Step { return steps(tr, current(), markdown) },
		HasFinal: func() bool { return final() != nil },
		Final: func(cx *core.Scope) core.Node {
			return markdownView(cx, func() string {
				if s := final(); s != nil {
					return s.Text
				}
				return ""
			})
		},
		Footer: func(cx *core.Scope) core.Node {
			return core.Dynamic(func(cx *core.Scope) core.Node {
				t := current()
				switch {
				case t.Err != "":
					return row(8, ui.Icon(lucide.CircleAlert, 14, colors.Danger), wrapped(t.Err, 13, colors.Danger))
				case t.Status == transcript.Cancelled && !t.Started.IsZero():
					return ui.Text(tr.StoppedAfter(duration(tr, t.Ended.Sub(t.Started))), 13, ui.Regular, colors.Muted)
				case t.Status == transcript.Completed || t.Status == transcript.Running:
					var now time.Time
					if t.Status == transcript.Running && !t.Stream.Since.IsZero() {
						now = a.now()
					}
					// What the turn's model calls read and wrote, and how fast, live while it runs.
					if stats := turnStats(tr, t, now); len(stats) > 0 {
						return ui.Text(strings.Join(stats, " · "), 11.5, ui.Regular, colors.Muted)
					}
				}
				return core.Group(nil)
			})
		},
		Actions:     func(cx *core.Scope) core.Node { return turnActions(cx, a, id, state, current) },
		ShowActions: func() bool { return current().Status != transcript.Running }}
}

// turnActions copy a turn's reply and, for the latest turn when it failed
// or was stopped, send its message again.
func turnActions(cx *core.Scope, a *assistant, id string, state *chat.ConversationState, current func() *transcript.Turn) core.Node {
	m := a.m
	key := func() string {
		t := current()
		return fmt.Sprint(t.Final() != nil, t.Status)
	}
	return region(cx, key, func(cx *core.Scope) core.Node {
		t := current()
		tid := t.ID
		actions := chat.Actions{TestID: "turn-actions-" + tid}
		if t.Final() != nil {
			actions.Text = func() string {
				if f := current().Final(); f != nil {
					return f.Text
				}
				return ""
			}
		}
		if t.Status == transcript.Failed || t.Status == transcript.Cancelled {
			// sending holds the retry from the press until the request
			// fails, as the model learns of the new turn only after the
			// backend has it, so a second press would send the message twice.
			sending := core.NewSignal(cx, false)
			actions.CanRetry = func() bool {
				c := m.Conversation(id)
				n := len(c.Turns)
				return !sending.Get() && n > 0 && c.Turns[n-1].ID == tid && !c.Running && !c.Starting
			}
			canRetry := actions.CanRetry
			actions.OnRetry = func() {
				if !core.Untracked(cx, canRetry) || a.agent.GetUntracked() != id {
					return
				}
				msg := agio.Message{Text: t.Prompt, Files: t.Files}
				sending.Set(true)
				state.JumpToLatest()
				a.sent()
				m.Do(func(b agio.Backend) error { return b.Send(id, msg) }, func(err error) {
					if err != nil {
						sending.Set(false)
					}
				})
			}
		}
		if actions.Text == nil && actions.OnRetry == nil {
			return core.Group(nil)
		}
		return actions
	})
}

// composerLine is a line of the composer's editor.
const composerLine core.Points = 20

// composer is the editor of the conversation shown, unframed, which
// stays as another shows, keeping each one's draft and attachments. While open says, it grows to
// its lines and shows the conversation's choices under them and, above
// it, what keeps it from working; else it is one line beside Send.
func composer(cx *core.Scope, a *assistant, ref *core.Ref, onFocus func(), open func() bool) core.Node {
	m := a.m
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	drafts := map[string]string{}
	draft := core.NewSignal(cx, "")
	attached := map[string][]attachment{}
	files := newPending(cx, a.e.toasts)
	shown := a.agent.GetUntracked()
	// The draft and files of a conversation removed go with it, pasted files deleted. Seen keeps the conversations the backend had, as one just created may not show in its state yet, and a lost remote backend's state says nothing of them.
	seen := map[string]bool{}
	prune := func() {
		s := m.State()
		if s.Err != "" {
			return
		}
		for _, c := range s.Conversations {
			seen[c.ID] = true
		}
		for id := range seen {
			if id != shown && s.Conversation(id) == nil {
				discard(attached[id])
				delete(attached, id)
				delete(drafts, id)
				delete(seen, id)
			}
		}
	}
	cx.Effect(func() {
		id := a.agent.Get()
		cx.Untrack(func() {
			// What was typed or attached before a conversation showed, as the
			// folder's first one starts, is the first one's.
			if shown == "" && drafts[id] == "" && len(attached[id]) == 0 {
				shown = id
				return
			}
			drafts[shown], attached[shown] = draft.Get(), files.files.Get()
			shown = id
			draft.Set(drafts[id])
			files.files.Set(attached[id])
			prune()
		})
	})
	a.draft = draft
	cx.Effect(func() {
		m.State()
		cx.Untrack(prune)
	})
	// Pasted files never sent go with the editor.
	cx.Cleanup(func() {
		if a.draft == draft {
			a.draft = nil
		}
		discard(files.files.GetUntracked())
		for id, f := range attached {
			if id != shown {
				discard(f)
			}
		}
	})
	a.drop, a.dragging = files.addURIs, core.NewSignal(cx, false)
	conv := func() *agio.Conversation { return m.Conversation(a.agent.Get()) }
	empty := func() bool { return strings.TrimSpace(draft.Get()) == "" && len(files.files.Get()) == 0 }
	running := func() bool { c := conv(); return c.Running || c.Starting }
	canSend := func() bool {
		s := m.State()
		return !empty() && a.agent.Get() != "" && s.Err == "" && (s.Ready() || conv().Bound)
	}
	send := func() {
		id := a.agent.GetUntracked()
		text := strings.TrimSpace(draft.GetUntracked())
		sent := files.files.GetUntracked()
		if !core.Untracked(cx, canSend) {
			return
		}
		draft.Set("")
		files.files.Set(nil)
		if s := a.state; s != nil {
			s.JumpToLatest()
		}
		a.sent()
		msg := agio.Message{Text: text, Files: paths(sent)}
		if text == "" {
			// Agio sends no message without text.
			msg.Text = tr.AttachedOnly()
		}
		m.Do(func(b agio.Backend) error { return b.Send(id, msg) }, func(err error) {
			if err == nil {
				return
			}
			if cx.Disposed() {
				discard(sent)
				return
			}
			// A message that was not sent returns to its conversation's composer: its text unless the user wrote another since, its files before those added since.
			restore := func(d string, f []attachment) (string, []attachment) {
				if d == "" {
					d = text
				}
				out := slices.Clone(sent)
				for _, x := range f {
					if !slices.ContainsFunc(out, func(y attachment) bool { return y.path == x.path }) {
						out = append(out, x)
					}
				}
				return d, out
			}
			if a.agent.GetUntracked() == id {
				d, f := restore(draft.GetUntracked(), files.files.GetUntracked())
				draft.Set(d)
				files.files.Set(f)
				return
			}
			drafts[id], attached[id] = restore(drafts[id], attached[id])
			prune()
		})
	}
	stop := func() {
		id := a.agent.GetUntracked()
		m.Do(func(b agio.Backend) error { return b.Stop(id) }, nil)
	}
	submit := core.SubmitBehaviorNewline
	if cx.Env().Desktop() {
		submit = core.SubmitBehaviorSubmit
	}
	lines := core.NewSignal(cx, composerLine)
	editor := core.Input{Value: draft.Get, OnChange: draft.Set, Multiline: true, SubmitBehavior: submit, Label: tr.MessageInput(), TestID: "composer-input", Ref: ref,
		PlaceholderFunc: func() string {
			s := m.State()
			c := conv()
			switch {
			case s.Discovering && !s.Ready():
				return tr.LookingForAgents()
			case c.Running:
				return tr.InterruptPlaceholder()
			case len(c.Turns) == 0:
				return tr.NewPlaceholder()
			}
			return tr.ReplyPlaceholder()
		},
		OnSubmit: func(string) { send() },
		OnPaste:  files.paste,
		OnFocus: func() {
			if onFocus != nil {
				onFocus()
			}
		},
		OnContentSizeChange: func(s core.Size) { lines.Set(min(10*composerLine, max(composerLine, s.Height))) },
		Style:               core.Style{MinWidth: core.Pt(0), FontSize: 14, LineHeight: composerLine, TextAlignVertical: core.TextAlignVerticalTop},
		StyleFunc: func() core.Style {
			// Closed, it keeps to one line, which scrolls.
			h := composerLine
			if open() {
				h = lines.Get()
			}
			st := core.Style{Height: core.Pt(h), Color: colors.Text(), PlaceholderColor: colors.Faint(), SelectionColor: cx.Palette().Selection, CaretColor: colors.Accent()}
			if open() {
				st.Width = core.Pct(100)
			} else {
				st.FlexGrow, st.FlexShrink, st.FlexBasis = 1, core.Shrink(1), core.Pt(0)
			}
			return st
		}}
	picking := a.popup(cx)
	// Unmount the choices row while collapsed so controls with internal
	// popup state (EffortPicker, Picker, ContextMeter) close with the card
	// and never reopen stale on the next expand.
	tools := core.Show{When: open, Then: func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 4},
			Children: []core.Node{
				ui.IconButton{Icon: lucide.Paperclip, Label: tr.AttachFiles(), Size: 26, Tint: colors.Muted, OnPress: func() { files.pick(picking) }, TestID: "attach-files"},
				core.Dynamic(func(cx *core.Scope) core.Node { return choices(cx, a, a.agent.Get()) }),
				core.View{Style: core.Style{FlexGrow: 1}},
				contextMeter(cx, a),
			},
		}
	}}
	stopMode := core.NewMemo(cx, func() bool { return running() && empty() }).Get
	action := core.Dynamic(func(cx *core.Scope) core.Node {
		if stopMode() {
			return ui.Button{Text: tr.Stop(), Variant: ui.ButtonDanger, OnPress: stop,
				Style: core.Style{CornerRadius: 14, FlexShrink: core.NoShrink}}
		}
		return ui.Button{Text: tr.Send(), Variant: ui.ButtonPrimary, Disabled: func() bool { return !canSend() }, OnPress: send,
			Style: core.Style{CornerRadius: 14, FlexShrink: core.NoShrink}}
	})
	// Closed, the editor's line centers beside Send; open, Send ends the
	// choices' row under the editor.
	row := core.View{TestID: "composer", Children: []core.Node{editor, tools, action},
		Style: core.Style{Direction: core.Row, Wrap: core.Wrap, RowGap: 8, ColumnGap: 8, MinWidth: core.Pt(0), FlexShrink: core.NoShrink},
		StyleFunc: func() core.Style {
			if open() {
				return core.Style{AlignItems: core.AlignEnd}
			}
			return core.Style{AlignItems: core.AlignCenter}
		}}
	return column(8, core.Show{When: open, Then: func(cx *core.Scope) core.Node { return banner(cx, a) }},
		core.Show{When: func() bool { return !open() && a.unseen.Get() != "" }, Then: func(cx *core.Scope) core.Node { return ended(cx, a) }},
		files.chips(cx), row)
}

// ended says, while the conversation hides, how the run that ended unseen
// went: the reply's first line, or its error, opening the conversation
// when pressed.
func ended(cx *core.Scope, a *assistant) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	last := func() *transcript.Turn {
		c := a.m.Conversation(a.unseen.Get())
		if n := len(c.Turns); n > 0 {
			return c.Turns[n-1]
		}
		return &transcript.Turn{}
	}
	failed := func() bool { return last().Status == transcript.Failed }
	return region(cx, func() string { return fmt.Sprint(failed()) }, func(cx *core.Scope) core.Node {
		icon, tint := lucide.CircleCheck, colors.Accent
		if failed() {
			icon, tint = lucide.CircleAlert, colors.Danger
		}
		text := ui.Textf(func() string {
			t := last()
			switch {
			case t.Status == transcript.Failed && t.Err != "":
				return t.Err
			case t.Status == transcript.Failed:
				return tr.RunFailed()
			case t.Final() != nil:
				return agent.FirstLine(t.Final().Text)
			}
			return tr.RunDone()
		}, 13, ui.Regular, colors.Muted)
		text.MaxLines = 1
		text.Style = text.Style.Merge(core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})
		return core.View{Role: core.RoleButton, Label: tr.ShowReply(), TestID: "assistant-unseen", OnPress: func(core.PressEvent) { a.focus() },
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, MinWidth: core.Pt(0), Padding: core.Symmetric(4, 6), Margin: core.Edges{Left: -6, Right: -6}, CornerRadius: 8},
			StyleFunc: func() core.Style {
				return core.Style{Hover: &core.Style{Background: ui.Alpha(colors.Text(), .05)}, Focus: ui.FocusRing(cx, -2)}
			},
			Children: []core.Node{ui.Icon(icon, 14, tint), text}}
	})
}

// banner shows what keeps the assistant from working: a lost connection,
// a failed request, or agents failing, turned off, offering no models or not found.
func banner(cx *core.Scope, a *assistant) core.Node {
	m := a.m
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	settings := a.openAgents()
	rows := func() []notice { return notices(tr, m.State(), a.agent.Get(), m.Notice()) }
	key := func() string { return fmt.Sprint(rows()) }
	return region(cx, key, func(cx *core.Scope) core.Node {
		var nodes []core.Node
		for _, n := range rows() {
			tint := colors.Danger
			if n.muted {
				tint = colors.Muted
			}
			// The text takes the row's room so every notice's button sits at its end.
			text := wrapped(n.text, 13, tint)
			text.Style = text.Style.Merge(core.Style{FlexGrow: 1})
			children := []core.Node{ui.Icon(lucide.CircleAlert, 14, tint), text}
			if n.look {
				children = append(children, ui.Button{Text: tr.LookAgain(), Size: ui.SizeSmall, Icon: lucide.RefreshCw, TestID: "look-again",
					OnPress: func() { m.Do(func(b agio.Backend) error { b.Discover(); return nil }, nil) }})
			}
			if n.settings && settings != nil {
				children = append(children, ui.Button{Text: tr.AgentSettings(), Size: ui.SizeSmall, Variant: ui.ButtonSecondary, Icon: lucide.Settings, TestID: "agent-settings",
					OnPress: settings})
			}
			nodes = append(nodes, row(8, children...))
		}
		if len(nodes) == 0 {
			return core.Group(nil)
		}
		return chat.GlassPanel{Children: []core.Node{column(8, nodes...)}}
	})
}

// notice is a row of the banner: its text, muted when it is no failure,
// and whether it offers to look for the agents again or their settings.
type notice struct {
	text                  string
	muted, look, settings bool
}

// notices are the banner's rows for the state s, the conversation id shown
// and the last request's failure.
func notices(tr locales.Messages, s agio.State, id, failure string) []notice {
	var out []notice
	if s.Err != "" {
		out = append(out, notice{text: s.Err})
	}
	c := s.Conversation(id)
	if c != nil && c.Err != "" {
		out = append(out, notice{text: c.Err})
	}
	if failure != "" {
		out = append(out, notice{text: failure})
	}
	if !s.Discovering && !s.Ready() && s.Err == "" {
		// A tool counts as found as the agents' settings count it; one
		// turned off is not looked for, so it counts as off either way.
		found, off := false, false
		var failing []notice
		for _, t := range s.Tools {
			switch {
			case t.Disabled:
				off = true
			case t.Path == "" && len(t.Catalog.Models) == 0:
			case t.Err != "":
				failing = append(failing, notice{text: tr.AgentFailed(t.Tool.Name(), t.Err)})
			default:
				found = true
			}
		}
		switch {
		case len(failing) > 0:
			failing[len(failing)-1].look, failing[len(failing)-1].settings = true, true
			out = append(out, failing...)
		case found:
			out = append(out, notice{text: tr.NoEnabledModels(), muted: true, settings: true})
		case off:
			out = append(out, notice{text: tr.AgentsOff(), muted: true, settings: true})
		default:
			out = append(out, notice{text: tr.NoAgents(), muted: true, look: true})
		}
	}
	// An account's expired sign-in is no notice: Agio reads the stored token without refreshing it, which the agent's CLI does as it runs, so a run still works and a real failure shows as the run's error.
	return out
}

// choices are the model, reasoning level and service tier pickers of the
// conversation id.
func choices(cx *core.Scope, a *assistant, id string) core.Node {
	m := a.m
	tr := locales.For(cx)
	if id == "" {
		return core.Group(nil)
	}
	conv := func() *agio.Conversation { return m.Conversation(id) }
	choose := func(c agio.Choice) { m.Do(func(b agio.Backend) error { return b.Choose(id, c) }, nil) }
	return core.Show{When: func() bool { return m.State().Ready() }, Then: func(cx *core.Scope) core.Node {
		key := func() string {
			s := m.State()
			info, known := s.Model(conv().Model)
			var tiers []string
			for _, t := range info.Tiers {
				tiers = append(tiers, t.ID)
			}
			return fmt.Sprint(known, info.Efforts, tiers)
		}
		extras := region(cx, key, func(cx *core.Scope) core.Node {
			s := m.State()
			info, known := s.Model(conv().Model)
			var nodes []core.Node
			if known && len(info.Efforts) > 1 {
				var levels []chat.Option
				for _, level := range info.Efforts {
					levels = append(levels, chat.Option{ID: level, Label: thinkingLabel(tr, level)})
				}
				effort := func() string { return conv().Effort }
				nodes = append(nodes, chat.EffortPicker{Label: tr.Thinking(), Icon: lucide.Brain, Levels: levels, Selected: effort, TestID: "effort-picker",
					Tooltip:  func() string { return tr.Thinking() + " · " + thinkingLabel(tr, effort()) },
					OnChange: func(level string) { choose(agio.Choice{Effort: &level}) }})
			}
			if known && len(info.Tiers) > 0 {
				const standard = "\x00standard"
				options := []chat.Option{{ID: standard, Label: tr.TierStandard()}}
				for _, t := range info.Tiers {
					options = append(options, chat.Option{ID: t.ID, Label: tierLabel(tr, t)})
				}
				selected := func() string {
					if tier := conv().Tier; tier != "" {
						return tier
					}
					return standard
				}
				nodes = append(nodes, chat.Picker{Icon: lucide.Zap, Options: options, Selected: selected, Width: 260, TestID: "tier-picker",
					Label: func() string {
						id := selected()
						for _, o := range options {
							if o.ID == id {
								return o.Label
							}
						}
						return tr.TierStandard()
					},
					OnChange: func(id string) {
						if id == standard {
							id = ""
						}
						choose(agio.Choice{Tier: &id})
					}})
			}
			return core.Group(nodes)
		})
		return core.Group{
			modelPopover(cx, a, id, func(key string) { choose(agio.Choice{Model: &key}) }),
			extras,
		}
	}}
}

// modelPopover chooses a model among those the conversation id may
// choose, with a search across them, under headings of their tool and,
// for pi, provider.
func modelPopover(cx *core.Scope, a *assistant, id string, choose func(key string)) core.Node {
	m := a.m
	tr := locales.For(cx)
	query := core.NewSignal(cx, "")
	selected := func() string { return m.Conversation(id).Model }
	label := func() string {
		key := selected()
		if info, ok := m.State().Model(key); ok {
			return info.Name
		}
		if key != "" {
			_, model := agent.ParseKey(key)
			return model
		}
		return tr.ChooseModel()
	}
	icon := func() *core.SVG {
		key := selected()
		if info, ok := m.State().Model(key); ok {
			return modelIcon(info)()
		}
		tool, _ := agent.ParseKey(key)
		return toolIcon(tool)()
	}
	chip := chat.Chip{TextFunc: label, Caret: true, Yield: true, Leading: leading(icon)}
	models := func() string {
		c := m.Conversation(id)
		var b strings.Builder
		for _, mo := range offered(m.State(), c.Model) {
			b.WriteString(mo.Key() + " ")
		}
		return fmt.Sprint(locked(c), b.String())
	}
	open := a.popup(cx)
	return chat.ChipPopover{Open: open.Get, OnOpenChange: func(o bool) { open.Set(o); query.Set("") }, Chip: chip, Label: tr.ChooseModel(),
		Width: 300, TestID: "model-picker",
		Children: []core.Node{
			core.View{Style: core.Style{Padding: core.Edges{Top: 8, Right: 8, Left: 8}}, Children: []core.Node{
				ui.Input{Value: query.Get, OnChange: query.Set, Label: tr.SearchModels(), Placeholder: tr.SearchModels(), AutoFocus: true}}},
			core.Scroll{Style: core.Style{MaxHeight: core.Pt(260)}, Children: []core.Node{
				core.View{Style: core.Style{Padding: core.Edges{Top: 4, Right: 8, Bottom: 8, Left: 8}, Gap: 1}, Children: []core.Node{
					core.Dynamic(func(cx *core.Scope) core.Node {
						q := strings.ToLower(strings.TrimSpace(query.Get()))
						return region(cx, func() string { return q + "\x00" + selected() + "\x00" + models() }, func(cx *core.Scope) core.Node {
							return modelRows(cx, a, id, q, core.Untracked(cx, selected), func(key string) { open.Set(false); choose(key) }, func() { open.Set(false) })
						})
					})}}}},
		}}
}

// locked reports whether the conversation keeps its agent for now.
func locked(c *agio.Conversation) bool {
	return c.Bound && (c.Running || c.Starting || c.Loading)
}

// modelRows lists the offered models matching the search under their
// headings, or, with none turned on, a way to the agents' settings, after
// which close closes the list.
func modelRows(cx *core.Scope, a *assistant, id, query, selected string, choose func(key string), close func()) core.Node {
	m := a.m
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	s := m.State()
	c := m.Conversation(id)
	tool, _ := agent.ParseKey(c.Model)
	var rows []core.Node
	group, count := "", 0
	for _, mo := range byGroup(offered(s, c.Model)) {
		if locked(c) && mo.Tool != tool {
			continue // a conversation switches its agent only between runs
		}
		if query != "" && !strings.Contains(strings.ToLower(mo.Name+" "+mo.ID+" "+modelGroup(mo)), query) {
			continue
		}
		key := mo.Key()
		if heading := modelGroup(mo); count == 0 || heading != group {
			rows = append(rows, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, MinWidth: core.Pt(0),
				Padding: core.Edges{Top: 8, Right: 8, Bottom: 4, Left: 8}}, Children: []core.Node{fillLine(heading, 12, colors.Muted)}})
			group = heading
		}
		count++
		content := []core.Node{mark(cx, modelIcon(mo), 14), fillLine(mo.Name, 13, colors.Text)}
		if mo.ContextWindow > 0 {
			content = append(content, ui.Text(formatTokens(mo.ContextWindow), 12, ui.Regular, colors.Muted))
		}
		rows = append(rows, optionRow(cx, mo.Name, "model-"+key, key == selected, func() { choose(key) }, content...))
	}
	if count == 0 {
		empty := tr.NoResults()
		settings := a.openAgents()
		switch {
		case query != "":
			settings = nil
		case s.Discovering:
			empty, settings = tr.LoadingModels(), nil
		default:
			empty = tr.NoEnabledModels()
		}
		t := ui.Text(empty, 13, ui.Regular, colors.Muted)
		if settings == nil {
			t.Style.Padding = core.All(8)
			return t
		}
		return core.View{Style: core.Style{Padding: core.All(8), Gap: 8, AlignItems: core.AlignStart}, Children: []core.Node{t,
			ui.Button{Text: tr.AgentSettings(), Size: ui.SizeSmall, Variant: ui.ButtonSecondary, Icon: lucide.Settings, TestID: "models-settings",
				OnPress: func() { close(); settings() }}}}
	}
	return core.View{Style: core.Style{Gap: 1}, Children: rows}
}

// byGroup puts each group's models together, the groups in the order they
// first come, so a group is headed once.
func byGroup(models []agent.Model) []agent.Model {
	order := map[string]int{}
	for _, mo := range models {
		if _, ok := order[modelGroup(mo)]; !ok {
			order[modelGroup(mo)] = len(order)
		}
	}
	slices.SortStableFunc(models, func(x, y agent.Model) int { return order[modelGroup(x)] - order[modelGroup(y)] })
	return models
}

// optionRow is a row styled as chat.Picker's, with the choice's content
// and a check mark while selected.
func optionRow(cx *core.Scope, label, testID string, selected bool, press func(), content ...core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	check := core.Node(core.View{Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), FlexShrink: core.NoShrink}})
	if selected {
		check = ui.Icon(lucide.Check, 12, colors.Accent)
	}
	return core.View{Role: core.RoleButton, Label: label, Selected: func() bool { return selected }, TestID: testID,
		OnPress: func(core.PressEvent) { press() },
		Style:   core.Style{Direction: core.Row, MinWidth: core.Pt(0), Padding: core.Symmetric(8, 8), CornerRadius: 8, AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink},
		StyleFunc: func() core.Style {
			return core.Style{Hover: &core.Style{Background: ui.Alpha(colors.Text(), .05)}, Focus: ui.FocusRing(cx, -2)}
		}, Children: append(content, check)}
}

// offered are the models a conversation may choose: those turned on, and
// its own.
func offered(s agio.State, current string) []agent.Model {
	models := s.Models()
	if m, ok := s.Model(current); ok && !slices.ContainsFunc(models, func(o agent.Model) bool { return o.Key() == current }) {
		i := slices.IndexFunc(models, func(o agent.Model) bool { return o.Tool == m.Tool })
		if i < 0 {
			i = len(models)
		}
		models = slices.Insert(models, i, m)
	}
	return models
}

// contextMeter shows how much of the model's context window the
// conversation shown uses.
func contextMeter(cx *core.Scope, a *assistant) core.Node {
	tr := locales.For(cx)
	usage := func() (window, tokens int64) {
		c := a.m.Conversation(a.agent.Get())
		return c.ContextWindow, c.ContextTokens
	}
	fraction := func() float64 {
		if window, tokens := usage(); window > 0 {
			return math.Min(1, float64(tokens)/float64(window))
		}
		return -1
	}
	return chat.ContextMeter{Label: tr.ContextWindow(), Title: tr.ContextWindow(), Fraction: fraction,
		Value: func() string {
			window, tokens := usage()
			if window <= 0 {
				return formatTokens(tokens)
			}
			return fmt.Sprintf("%s / %s (%d%%)", formatTokens(tokens), formatTokens(window), int(math.Round(fraction()*100)))
		},
		Tooltip: func() string {
			if window, _ := usage(); window > 0 {
				return tr.ContextUsed(int(math.Round(fraction() * 100)))
			}
			return ""
		}}
}

// region builds its nodes again only when key changes, keeping what the
// user is doing inside it, such as a picker's search, across other
// changes. key says everything build reads.
func region(cx *core.Scope, key func() string, build func(cx *core.Scope) core.Node) core.Node {
	memo := core.NewMemo(cx, key)
	return core.Dynamic(func(cx *core.Scope) core.Node {
		memo.Get()
		var node core.Node
		cx.Untrack(func() { node = build(cx) })
		return node
	})
}

// activityKind maps tool names, which drivers align with pi's built-in
// tools, to the kinds activities are grouped and counted by.
func activityKind(s *transcript.Segment) string {
	if s.Kind == transcript.Thinking {
		return "think"
	}
	switch strings.ToLower(s.Tool) {
	case "bash":
		return "run"
	case "read":
		return "read"
	case "edit", "write":
		return "edit"
	case "grep", "find", "web_search":
		return "search"
	case "ls":
		return "list"
	}
	return "tool"
}

func actionName(tr locales.Messages, kind string) string {
	switch kind {
	case "think":
		return tr.ActionThink()
	case "run":
		return tr.ActionRun()
	case "read":
		return tr.ActionRead()
	case "edit":
		return tr.ActionEdit()
	case "search":
		return tr.ActionSearch()
	case "list":
		return tr.ActionList()
	}
	return tr.ActionTool()
}

func activityCount(tr locales.Messages, kind string, count int) string {
	switch kind {
	case "run":
		return tr.CountRun(count)
	case "read":
		return tr.CountRead(count)
	case "edit":
		return tr.CountEdit(count)
	case "search":
		return tr.CountSearch(count)
	case "list":
		return tr.CountList(count)
	}
	return tr.CountTool(count)
}

// groupTitle summarizes a group, such as "Ran 2 commands · 1 file read".
func groupTitle(tr locales.Messages, group []*transcript.Segment, running bool) string {
	counts := map[string]int{}
	var order []string
	pending := false
	for _, s := range group {
		kind := activityKind(s)
		if kind == "think" {
			continue // reasoning is not something the agent ran
		}
		if counts[kind] == 0 {
			order = append(order, kind)
		}
		counts[kind]++
		pending = pending || s.Status == transcript.Running
	}
	if len(order) == 0 {
		return tr.Thought()
	}
	var parts []string
	for _, kind := range order {
		parts = append(parts, activityCount(tr, kind, counts[kind]))
	}
	activities := strings.Join(parts, " · ")
	if running && pending {
		return tr.Running(activities)
	}
	return tr.Ran(activities)
}

// steps groups consecutive thinking and tool segments into activity
// groups; intermediate assistant text stays prose between them.
func steps(tr locales.Messages, t *transcript.Turn, markdown func(text string) chat.View) []chat.Step {
	final := t.Final()
	running := t.Status == transcript.Running
	var out []chat.Step
	var group []*transcript.Segment
	flush := func() {
		if len(group) == 0 {
			return
		}
		step := chat.Step{ID: "g-" + group[0].ID, Title: groupTitle(tr, group, running)}
		for _, s := range group {
			step.Activities = append(step.Activities, activity(tr, s))
		}
		out = append(out, step)
		group = nil
	}
	for _, s := range t.Segments {
		if s == final {
			continue
		}
		if s.Kind == transcript.Text {
			flush()
			out = append(out, chat.Step{ID: s.ID, Message: markdown(s.Text)})
			continue
		}
		group = append(group, s)
	}
	flush()
	if n := len(out); n > 0 && running && len(out[n-1].Activities) > 0 {
		// A live group shows the latest activity as its title.
		if last := t.Segments[len(t.Segments)-1]; last.Kind != transcript.Text {
			if last.Kind == transcript.Thinking {
				out[n-1].Title = tr.ThinkingStatus()
			} else {
				act := activity(tr, last)
				out[n-1].Title = strings.TrimSpace(act.Action + " " + act.Detail)
			}
		}
	}
	return out
}

func activity(tr locales.Messages, s *transcript.Segment) chat.Activity {
	kind := activityKind(s)
	act := chat.Activity{ID: s.ID, Action: actionName(tr, kind), Status: chatStatus(s.Status)}
	body := s.Text
	switch kind {
	case "think":
		act.Icon, act.Detail = lucide.Brain, agent.FirstLine(s.Text)
		act.Content = func(cx *core.Scope) core.Node { return segmentBody(cx, body, false) }
		return act
	case "run":
		act.Icon, act.Detail = lucide.Terminal, s.Preview
	case "read":
		act.Icon, act.Detail = lucide.FileText, pathBase(s.Preview)
	case "edit":
		act.Icon, act.Detail = lucide.FilePen, pathBase(s.Preview)
	case "search":
		act.Icon, act.Detail = lucide.Search, s.Preview
	case "list":
		act.Icon, act.Detail = lucide.FolderOpen, s.Preview
	default:
		act.Icon, act.Detail = lucide.Wrench, strings.TrimSpace(s.Tool+" "+s.Preview)
	}
	if strings.TrimSpace(s.Text) != "" {
		act.Mono, act.MaxHeight = true, 320
		act.Content = func(cx *core.Scope) core.Node { return segmentBody(cx, body, true) }
	}
	return act
}

// chatStatus is a turn's or segment's status in chat's terms.
func chatStatus(s transcript.Status) chat.Status {
	switch s {
	case transcript.Completed:
		return chat.Completed
	case transcript.Failed:
		return chat.Failed
	case transcript.Cancelled:
		return chat.Cancelled
	}
	return chat.Running
}

func duration(tr locales.Messages, d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return tr.DurationSeconds(int(d / time.Second))
	case d < time.Hour:
		return tr.DurationMinutes(int(d/time.Minute), int(d%time.Minute)/int(time.Second))
	case d < 48*time.Hour:
		return tr.DurationHours(int(d/time.Hour), int(d%time.Hour)/int(time.Minute))
	}
	return tr.DurationDays(int(d / (24 * time.Hour)))
}

func thinkingLabel(tr locales.Messages, level string) string {
	switch level {
	case "":
		return tr.Thinking()
	case "minimal":
		return tr.ThinkingMinimal()
	case "low":
		return tr.ThinkingLow()
	case "medium":
		return tr.ThinkingMedium()
	case "high":
		return tr.ThinkingHigh()
	case "xhigh":
		return tr.ThinkingXhigh()
	case "max":
		return tr.ThinkingMax()
	case "ultra":
		return tr.ThinkingUltra()
	}
	return level
}

// tierLabel translates the tiers whose meaning is known.
func tierLabel(tr locales.Messages, t agent.Tier) string {
	switch t.ID {
	case "priority", "fast":
		return tr.TierFast()
	}
	return t.Name
}

// modelGroup heads a model's tool, with the provider for tools that route
// to several, as in "pi · anthropic", and for Claude Code's models served
// by a gateway, as in "Claude Code · everyapi".
func modelGroup(m agent.Model) string {
	routed := m.Tool == agent.Pi || m.Tool == agent.Builtin || m.Tool == agent.Claude && m.Provider != "Anthropic"
	if routed && m.Provider != "" {
		return m.Tool.Name() + " · " + m.Provider
	}
	return m.Tool.Name()
}

// turnStats are a turn's tokens, read and written, and how fast its model
// writes: while a call streams, that call's pace from the estimate of what
// it wrote; otherwise over the writing time of the calls that could be
// timed, never over time spent waiting for a call. None while the agent
// reports and streams none.
func turnStats(tr locales.Messages, t *transcript.Turn, now time.Time) []string {
	total := t.Input + t.Output + t.Stream.Tokens()
	if total <= 0 {
		return nil
	}
	stats := []string{tr.TurnTokens(formatTokens(total))}
	var speed float64
	switch {
	case t.Status == transcript.Running && !t.Stream.Since.IsZero():
		// Under half a second is too little text to tell a pace.
		if took := now.Sub(t.Stream.Since); took >= time.Second/2 {
			speed = float64(t.Stream.Tokens()) / took.Seconds()
		}
	case t.Generating > 0:
		speed = float64(t.Paced) / t.Generating.Seconds()
	}
	if speed > 0 && speed <= transcript.MaxSpeed {
		format := "%.0f"
		if speed < 10 {
			format = "%.1f"
		}
		stats = append(stats, tr.TurnSpeed(fmt.Sprintf(format, speed)))
	}
	return stats
}

func formatTokens(n int64) string {
	switch {
	case n >= 999_500:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// pathBase is a path's last element, on any system's paths.
func pathBase(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if p == "" {
		return ""
	}
	return path.Base(p)
}

// markdownView shows assistant text, selectable across its blocks.
func markdownView(cx *core.Scope, text func() string) core.Node {
	return ui.TextView{MarkdownFunc: text, Selectable: true, OnLinkPress: func(e textview.LinkPressEvent) { cx.OpenURL(e.URL, nil) }}
}

// segmentBody is the thinking or tool body: plain, selectable and bounded.
func segmentBody(cx *core.Scope, text string, mono bool) core.Node {
	t := wrapped(strings.TrimRight(text, "\n"), 12, ui.ColorsOf(cx).Muted)
	if mono {
		t.Style.FontFamily = core.FontMonospace
	}
	return t
}

// wrapped is selectable text that wraps and gives way to what is beside
// it.
func wrapped(text string, size core.Points, color func() core.Color) core.Text {
	t := ui.Text(text, size, ui.Regular, color)
	t.Style = t.Style.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})
	t.Selectable = core.SelectableOn
	return t
}

// fillLine is one line of text that takes the room left and ends in an
// ellipsis.
func fillLine(text string, size core.Points, color func() core.Color) core.Node {
	t := ui.Text(text, size, ui.Regular, color)
	t.MaxLines = 1
	t.Style = t.Style.Merge(core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})
	return t
}

func row(gap core.Points, children ...core.Node) core.View {
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: gap, MinWidth: core.Pt(0)}, Children: children}
}

func column(gap core.Points, children ...core.Node) core.View {
	return core.View{Style: core.Style{Gap: gap, MinWidth: core.Pt(0)}, Children: children}
}

// The agents' marks, in their own brand colors; the monochrome ones use
// currentColor, which follows the text.
var (
	//go:embed agenticons/pi.svg
	piSVG []byte
	//go:embed agenticons/codex.svg
	codexSVG []byte
	//go:embed agenticons/claude.svg
	claudeSVG []byte
	//go:embed agenticons/codebuddy.svg
	codeBuddySVG []byte
	//go:embed agenticons/xai.svg
	xaiSVG []byte
	//go:embed agenticons/opencode.svg
	openCodeSVG []byte
	//go:embed agenticons/antigravity.svg
	antigravitySVG []byte
	//go:embed agenticons/kiro.svg
	kiroSVG []byte

	piIcon          = lazySVG(piSVG)
	codexIcon       = lazySVG(codexSVG)
	claudeIcon      = lazySVG(claudeSVG)
	codeBuddyIcon   = lazySVG(codeBuddySVG)
	xaiIcon         = lazySVG(xaiSVG)
	openCodeIcon    = lazySVG(openCodeSVG)
	antigravityIcon = lazySVG(antigravitySVG)
	kiroIcon        = lazySVG(kiroSVG)
)

// toolIcon is a tool's mark, or a generic one for tools without one.
func toolIcon(tool agent.Tool) func() *core.SVG {
	switch tool {
	case agent.Builtin:
		return lucide.Terminal
	case agent.Pi:
		return piIcon
	case agent.Codex:
		return codexIcon
	case agent.Claude:
		return claudeIcon
	case agent.OpenCode:
		return openCodeIcon
	case agent.Grok:
		return xaiIcon
	case agent.Antigravity:
		return antigravityIcon
	case agent.Kiro:
		return kiroIcon
	case agent.CodeBuddy:
		return codeBuddyIcon
	}
	return lucide.Bot
}

// modelIcon is a model's mark: its provider's under pi, which routes to
// several, else its tool's.
func modelIcon(m agent.Model) func() *core.SVG {
	if m.Tool == agent.Pi && m.Provider != "" {
		switch m.Provider {
		case "anthropic":
			return claudeIcon
		case "openai", "openai-codex", "azure-openai-responses":
			return codexIcon
		case "xai":
			return xaiIcon
		}
		return piIcon
	}
	// A model an agent reaches through EveryAPI wears its mark.
	if m.Provider == "everyapi" {
		return chatview.EveryAPIIcon()
	}
	return toolIcon(m.Tool)
}

// mark draws a mark at size, its currentColor the text's.
func mark(cx *core.Scope, icon func() *core.SVG, size core.Points) core.Node {
	return core.Icon{SVGFunc: icon, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), FlexShrink: core.NoShrink},
		StyleFunc: ui.Colored(ui.ColorsOf(cx).Text)}
}

// leading is a mark as a chip's leading content.
func leading(icon func() *core.SVG) func(cx *core.Scope, size core.Points) core.Node {
	return func(cx *core.Scope, size core.Points) core.Node { return mark(cx, icon, size-1) }
}

// lazySVG parses once on first use, outside package initialization.
func lazySVG(data []byte) func() *core.SVG {
	return sync.OnceValue(func() *core.SVG {
		svg, err := core.ParseSVG(data)
		if err != nil {
			panic(err)
		}
		return svg
	})
}
