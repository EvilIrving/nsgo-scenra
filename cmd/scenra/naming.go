package main

import (
	"context"
	"strings"
	"time"

	agio "github.com/nsgo-dev/nsgo-agio"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/naming"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
)

// namingSample is the message the settings' test asks a title for.
const namingSample = "Design the screens of an app for ordering coffee"

// namingTimeout bounds how long a conversation waits for its title.
const namingTimeout = 20 * time.Second

// namer titles each new conversation with the naming model once its first
// message is sent. The host has titled it with that message by then, which
// it keeps without a naming model, when naming fails or once its agent
// renamed it.
type namer struct {
	cx    *core.Scope
	m     *chatview.Model
	prefs *prefsStore
	// fresh are the conversations seen with no message, which a resumed
	// one never is, and those whose first message waits for a migrated API key.
	fresh map[string]bool
	// failure is why naming last failed, "" once it succeeds.
	failure *core.Signal[string]
	// tested is the title the settings' test got, "" until it gets one.
	tested *core.Signal[string]
	// testing says the settings' test is waiting for its title, which run tells from the tests pressed before it.
	testing *core.Signal[bool]
	run     int
}

func newNamer(cx *core.Scope, m *chatview.Model, prefs *prefsStore) *namer {
	n := &namer{cx: cx, m: m, prefs: prefs, fresh: map[string]bool{}, failure: core.NewSignal(cx, ""), tested: core.NewSignal(cx, ""),
		testing: core.NewSignal(cx, false)}
	prefs.onChange = n.changed
	// A migrated key's arrival looks again at the conversations that waited for it.
	cx.Effect(func() {
		s := m.State()
		prefs.legacyKeyLoaded.Get()
		cx.Untrack(func() { n.look(s) })
	})
	return n
}

// errorText is err's message, "" for nil.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// provider is the naming model the settings chose, in the titles' language,
// before reading a CLI's relay credentials from disk.
func (n *namer) provider() (modelProvider, naming.Provider) {
	s := n.prefs.get()
	language := s.TitleLanguage
	if language == "" {
		language = i18n.Language(n.cx)
	}
	if strings.HasPrefix(language, "zh") {
		language = "zh-Hans"
	} else {
		language = "en"
	}
	p := naming.Provider{Effort: s.NamingEffort, TitleLanguage: language}
	var pr modelProvider
	if found, mo, ok := s.providerModel(s.NamingModel); ok {
		pr = found
		p.BaseURL, p.APIKey, p.Model = pr.url(), strings.TrimSpace(pr.APIKey), strings.TrimSpace(mo.Model)
	}
	return pr, p
}

// look starts naming the conversations whose first message was sent since
// it last looked, or holds them until any migrated API key is read.
func (n *namer) look(s agio.State) {
	fresh := map[string]bool{}
	for _, c := range s.Conversations {
		switch {
		case len(c.Turns) == 0:
			fresh[c.ID] = c.Cursor == "" && !c.Loading
		case n.fresh[c.ID] && !n.prefs.legacyKeyLoaded.Get():
			fresh[c.ID] = true
		case n.fresh[c.ID]:
			if pr, p := n.provider(); p.Configured() {
				go n.name(pr, p, c.ID, c.Title, c.Turns[0].Prompt)
			}
		}
	}
	n.fresh = fresh
}

// name asks for a title, which replaces the one taken from the first
// message unless the conversation was renamed since.
func (n *namer) name(pr modelProvider, p naming.Provider, id, title, prompt string) {
	req := p
	req.BaseURL, req.APIKey = pr.endpoint()
	ctx, cancel := context.WithTimeout(context.Background(), namingTimeout)
	defer cancel()
	named, err := req.Suggest(ctx, prompt)
	if err == nil {
		b := n.m.Backend()
		if c := b.State().Conversation(id); c != nil && c.Title == title {
			err = b.Choose(id, agio.Choice{Title: &named})
		}
	}
	n.cx.Post(func() {
		if _, cur := n.provider(); p != cur {
			return
		}
		n.failure.Set(errorText(err))
	})
}

// test asks the naming model for a title of a sample message, which the settings show, or why it failed.
func (n *namer) test() {
	pr, p := n.provider()
	n.run++
	run := n.run
	n.testing.Set(true)
	n.tested.Set("")
	n.failure.Set("")
	go func() {
		req := p
		req.BaseURL, req.APIKey = pr.endpoint()
		ctx, cancel := context.WithTimeout(context.Background(), namingTimeout)
		defer cancel()
		named, err := req.Suggest(ctx, namingSample)
		n.cx.Post(func() {
			if run != n.run {
				return
			}
			n.testing.Set(false)
			if _, cur := n.provider(); p != cur {
				return
			}
			n.failure.Set(errorText(err))
			if err == nil {
				n.tested.Set(named)
			}
		})
	}()
}

// changed forgets what the last naming and test said, as the settings changed since.
func (n *namer) changed() {
	n.failure.Set("")
	n.tested.Set("")
}

// namingSettings chooses the titles' language, the model naming new
// conversations from the added model services, and its reasoning effort,
// tests it, and says why naming last failed.
func namingSettings(cx *core.Scope, n *namer) ui.SettingsCategory {
	tr := locales.For(cx)
	keywords := searchWords(tr.NamingKeywords(), "naming", "title", "OpenAI", "model", "API")
	titleLanguage := func(cx *core.Scope) core.Node {
		tr := locales.For(cx)
		options := []ui.Option[string]{
			{Value: "", Label: tr.TitleLanguageInterface()},
		}
		for _, lang := range locales.Catalog.Languages() {
			options = append(options, ui.Option[string]{Value: lang, Label: locales.In(lang).LanguageName()})
		}
		return ui.Select[string]{
			Options:  options,
			Label:    tr.TitleLanguage(),
			TestID:   "title-language",
			Style:    core.Style{Width: core.Pt(160), MaxWidth: core.Pct(100)},
			Value:    func() string { return n.prefs.read().TitleLanguage },
			OnChange: func(v string) { n.prefs.change(func(s *providerPrefs) { s.TitleLanguage = v }) },
		}
	}
	namingModel := core.Dynamic(func(cx *core.Scope) core.Node {
		tr := locales.For(cx)
		s := n.prefs.read()
		options := []ui.Option[modelReference]{{Label: tr.NamingModelNone()}}
		for _, p := range s.services() {
			for _, pm := range p.Models {
				if !pm.Disabled && strings.TrimSpace(pm.Model) != "" {
					options = append(options, ui.Option[modelReference]{
						Value: modelReference{Provider: p.ID, Model: pm.ID},
						Label: n.prefs.providerName(cx, p) + " · " + pm.label(),
					})
				}
			}
		}
		return ui.Select[modelReference]{
			Options:  options,
			Label:    tr.NamingModelChoice(),
			TestID:   "naming-model",
			Style:    core.Style{Width: core.Pt(192), MaxWidth: core.Pct(100)},
			Value:    func() modelReference { return n.prefs.read().NamingModel },
			OnChange: func(ref modelReference) { n.prefs.change(func(s *providerPrefs) { s.NamingModel = ref }) },
		}
	})
	// An effort is sent only once chosen, as models without reasoning
	// reject one.
	effort := core.Func(func(cx *core.Scope) core.Node {
		tr := locales.For(cx)
		names := []string{tr.NamingEffortOff(), tr.NamingEffortLow(), tr.NamingEffortMedium(), tr.NamingEffortHigh(), tr.NamingEffortMax()}
		efforts := make([]ui.Option[string], len(naming.Efforts))
		for i, e := range naming.Efforts {
			efforts[i] = ui.Option[string]{Value: e, Label: names[i]}
		}
		set := func(v string) { n.prefs.change(func(s *providerPrefs) { s.NamingEffort = v }) }
		return ui.Select[string]{
			Options:     efforts,
			Value:       func() string { return n.prefs.read().NamingEffort },
			OnChange:    set,
			OnClear:     func() { set("") },
			Label:       tr.NamingEffort(),
			Placeholder: tr.NamingEffortDefault(),
			TestID:      "naming-effort",
			Style:       core.Style{Width: core.Pt(160), MaxWidth: core.Pct(100)},
		}
	})
	colors := ui.ColorsOf(cx)
	caption := func(id string, color func() core.Color, text func() string) core.Node {
		return core.Show{When: func() bool { return text() != "" }, Then: func(cx *core.Scope) core.Node {
			return core.Text{TestID: id, Style: ui.TypeCaption.Merge(core.Style{TextAlign: core.TextAlignEnd}), StyleFunc: ui.Colored(color), ContentFunc: text}
		}}
	}
	test := ui.Button{Text: tr.NamingTest(), Variant: ui.ButtonSecondary, TestID: "naming-test", OnPress: n.test,
		Disabled: func() bool {
			n.prefs.rev.Get()
			_, p := n.provider()
			return !n.prefs.legacyKeyLoaded.Get() || !p.Configured()
		}, Busy: n.testing.Get, BusyLabel: tr.NamingTesting()}
	outcome := core.View{Style: core.Style{Gap: 4, AlignItems: core.AlignEnd, MaxWidth: core.Pt(320)}, Children: []core.Node{
		caption("naming-tested", colors.Up, func() string {
			if title := n.tested.Get(); title != "" {
				return tr.NamingTested(title)
			}
			return ""
		}),
		caption("naming-failure", colors.Danger, func() string {
			if failure := n.failure.Get(); failure != "" {
				return tr.NamingFailed(failure)
			}
			return ""
		}),
	}}
	description := tr.NamingDetail()
	if failure := n.failure.Get(); failure != "" {
		description += " " + tr.NamingFailed(failure)
	}
	return ui.SettingsCategory{
		ID: "naming", Title: tr.NamingSection(), Icon: lucide.Sparkles,
		Groups: []ui.SettingsGroup{{ID: "naming", Items: []ui.SettingsItem{
			{ID: "title-language", Title: tr.TitleLanguage(), Description: tr.TitleLanguageDescription(), Keywords: keywords, Control: core.Func(titleLanguage)},
			{ID: "model", Title: tr.NamingModel(), Description: description, Keywords: keywords, Control: namingModel},
			{ID: "effort", Title: tr.NamingEffort(), Description: tr.NamingEffortDescription(), Keywords: keywords, Control: effort},
			{ID: "test", Title: tr.NamingTestTitle(), Keywords: keywords, Control: core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12}, Children: []core.Node{outcome, test}}},
		}}},
	}
}
