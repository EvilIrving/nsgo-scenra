package main

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
)

// statsSwitch turns the usage statistics on or off.
func statsSwitch(cx *core.Scope) core.Node {
	on := core.NewSignal(cx, statsOn(cx))
	return ui.Switch{Checked: on.Get, OnChange: func(v bool) { on.Set(v); setStatsOn(cx, v) },
		Label: locales.For(cx).StatsSend()}
}

// settingsDialog is the settings over the window, whichever tab shows: the
// language and theme, the naming model and accounts' limits, the added
// coding agents and model services under Providers, the usage statistics
// and the app's version and links. open and prefs.category live outside the
// views a new language builds again, so the dialog stays on its page.
func settingsDialog(cx *core.Scope, m *chatview.Model, prefs *prefsStore, n *namer, open *core.Signal[bool]) core.Node {
	return chatview.SettingsDialog{
		Model:          m,
		Open:           open,
		Category:       prefs.category,
		Key:            func() string { return settingsKey(cx, m, prefs, n) },
		SectionActions: prefs.sectionActions,
		HeaderActions:  prefs.headerActions,
		Settings: func([]ui.SettingsCategory) []ui.SettingsCategory {
			return settingsCategories(cx, m, prefs, n)
		},
	}
}

// settingsKey says what the settings' pages list; their controls bind the
// values they show, so typing keeps its place.
func settingsKey(cx *core.Scope, m *chatview.Model, prefs *prefsStore, n *namer) string {
	s := prefs.read()
	providers := s.allProviders()
	var b strings.Builder
	fmt.Fprint(&b, len(providers), n.failure.Get(), cx.Dark(), updatesKey(cx), ";")
	for _, p := range providers {
		// Not its models: their rows follow them in place.
		fmt.Fprint(&b, p.ID, p.Agent, prefs.fetching[p.ID], prefs.fetchFailed[p.ID], ";")
	}
	for _, p := range s.Pi {
		fmt.Fprint(&b, "pi", p.ID, len(p.Models), ";")
	}
	if m != nil {
		for _, t := range m.State().Tools {
			fmt.Fprint(&b, t.Tool, t.Path, ";")
		}
	}
	return b.String()
}

// searchWords are what a settings row is also found by: words in English, whatever the language shown, and the localized ones, separated by spaces.
func searchWords(localized string, english ...string) []string {
	return append(english, strings.Fields(localized)...)
}

// settingsCategories group the pages under Application, Assistant,
// Providers and About, following Agio's settings structure. The controls
// hold their state in scopes of their own, as the page is built again when
// the providers or agents change.
func settingsCategories(cx *core.Scope, m *chatview.Model, prefs *prefsStore, n *namer) []ui.SettingsCategory {
	tr := locales.For(cx)
	general := ui.SettingsCategory{ID: "general", Title: tr.SettingsGeneral(), Section: tr.SettingsApplication(), Icon: lucide.Settings, Groups: []ui.SettingsGroup{{
		ID: "general", Items: []ui.SettingsItem{{
			ID: "language", Title: tr.LanguageSection(), Keywords: append(searchWords(tr.LanguageKeywords(), "language"), languageNames()...), Control: core.Func(languageSelect),
		}, {
			ID: "theme", Title: tr.Theme(), Keywords: searchWords(tr.ThemeKeywords(), "theme", "appearance", "dark", "light", tr.ThemeLight(), tr.ThemeDark()),
			Control: core.Func(themeSelect),
		}}}}}
	naming := namingSettings(cx, n)
	naming.Section = tr.SettingsAssistant()
	accounts := accountsSettings(cx, m, prefs)
	accounts.Section = tr.SettingsAssistant()
	stats := ui.SettingsCategory{ID: "stats", Title: tr.StatsSection(), Section: tr.AboutSection(), Icon: lucide.ChartColumn, Groups: []ui.SettingsGroup{{
		ID: "stats", Items: []ui.SettingsItem{{
			ID: "send", Title: tr.StatsSend(), Description: tr.StatsDetail(), Keywords: searchWords(tr.StatsKeywords(), "statistics", "privacy"), Control: core.Func(statsSwitch),
		}}}}}
	about := aboutSettings(cx)
	about.Section = tr.AboutSection()

	out := []ui.SettingsCategory{general, naming, accounts}
	out = append(out, prefs.providerCategories(cx)...)
	return append(out, stats, about)
}

// accountsSettings are the limits of the enabled providers' accounts signed
// in, which tell when one runs out or its sign-in needs refreshing.
func accountsSettings(cx *core.Scope, m *chatview.Model, prefs *prefsStore) ui.SettingsCategory {
	tr := locales.For(cx)
	return ui.SettingsCategory{ID: "accounts", Title: tr.AccountsSection(), Icon: lucide.CircleUser, Groups: []ui.SettingsGroup{{
		ID: "accounts", Title: tr.UsageLimits(), Items: []ui.SettingsItem{{
			ID: "limits", Title: tr.UsageLimits(), Keywords: []string{"accounts", "quota", "limits", "usage", "sign in"},
			Content: core.Func(func(cx *core.Scope) core.Node { return accountLimits(cx, m, prefs) }),
		}}}}}
}

// accountLimits are the enabled providers' accounts' limits, or a note that
// none are read. Only whether there are any builds it again; Quotas follows
// the rest.
func accountLimits(cx *core.Scope, m *chatview.Model, prefs *prefsStore) core.Node {
	some := core.NewMemo(cx, func() bool {
		for _, q := range m.State().Quotas {
			if prefs.quotaEnabled(q.Provider) {
				return true
			}
		}
		return false
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if !some.Get() {
			empty := ui.Text(locales.For(cx).AccountsEmpty(), 13, ui.Regular, ui.ColorsOf(cx).Muted)
			empty.Style.Padding = core.All(12)
			return empty
		}
		return chatview.Quotas{Model: m}
	})
}
