package main

import (
	_ "embed"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
)

// Where the about page's links go.
const (
	websiteURL  = "https://nsgo.dev/scenra/"
	sourceURL   = "https://github.com/nsgo-dev/nsgo-scenra"
	releasesURL = sourceURL + "/releases"
	issuesURL   = sourceURL + "/issues/new"
	licenseURL  = sourceURL + "/blob/main/LICENSE"
	nsgoURL     = "https://github.com/nsgo-dev/nsgo"
)

// aboutIcon is the app's icon at 256 pixels, small enough to embed for the about page's header.
//
//go:embed about-icon.png
var aboutIcon []byte

// appVersion is the version the build carries, marked when it is not a release build.
func appVersion(tr locales.Messages) string {
	app := core.App()
	v := app.Version
	if v == "" {
		v = "?"
	}
	if app.Development {
		return tr.VersionDevelopment(v)
	}
	return tr.VersionValue(v)
}

// aboutSettings is the app's identity and version, where to update it, and where it and its source live.
func aboutSettings(cx *core.Scope) ui.SettingsCategory {
	tr := locales.For(cx)
	link := func(id, title string, icon func() *core.SVG, text, href string, keywords ...string) ui.SettingsItem {
		return ui.SettingsItem{ID: id, Title: title, Keywords: keywords, Leading: aboutIconTile(cx, icon),
			Control: aboutLink(cx, "about-"+id, text, href)}
	}
	updates := searchWords(tr.UpdateKeywords(), "version", "update", tr.CheckForUpdates())
	groups := []ui.SettingsGroup{{
		ID: "app", Items: []ui.SettingsItem{{
			ID: "version", Title: tr.Version(), Description: appVersion(tr), Keywords: updates, Content: aboutHeader(cx),
		}},
	}}
	if items := updateItems(cx, updates); len(items) > 0 {
		groups = append(groups, ui.SettingsGroup{ID: "updates", Items: items})
	}
	groups = append(groups, ui.SettingsGroup{
		ID: "links", Items: []ui.SettingsItem{
			link("website", tr.Website(), lucide.Globe, "nsgo.dev/scenra", websiteURL, searchWords(tr.WebsiteKeywords(), "website")...),
			link("releases", tr.ReleaseNotes(), lucide.ScrollText, "GitHub Releases", releasesURL, searchWords(tr.ReleaseKeywords(), "changelog", "release")...),
			link("source", tr.SourceCode(), lucide.CodeXml, "GitHub", sourceURL, searchWords(tr.SourceKeywords(), "github", "source")...),
			link("issues", tr.ReportIssue(), lucide.Bug, "GitHub Issues", issuesURL, searchWords(tr.IssueKeywords(), "feedback", "bug", "issue")...),
		},
	}, ui.SettingsGroup{
		ID: "legal", Items: []ui.SettingsItem{{
			ID: "license", Title: tr.License(), Keywords: searchWords(tr.LicenseKeywords(), "license", "MIT", "NSGo"), Content: aboutFooter(cx),
		}},
	})
	return ui.SettingsCategory{ID: "about", Title: tr.AboutSection(), Icon: lucide.Info, Groups: groups}
}

// updateItems turn checking for updates, and downloading them, on or off, saying when the last check ran. A copy its developer, a store or nothing updates has none, as the updater ignores the choice there.
func updateItems(cx *core.Scope, keywords []string) []ui.SettingsItem {
	tr := locales.For(cx)
	status := updater.Status(cx)
	if m := status.Capability.Managed; m != updater.ManagedSelf && m != updater.ManagedPage {
		return nil
	}
	items := []ui.SettingsItem{{
		ID: "auto-check", Title: tr.AutoCheckUpdates(), Description: lastChecked(cx, status), Keywords: keywords,
		Control: core.Func(func(cx *core.Scope) core.Node {
			return ui.Switch{Checked: func() bool { return updater.Status(cx).AutomaticChecks },
				OnChange: func(on bool) { updater.SetAutomaticChecks(cx, on) }, Label: tr.AutoCheckUpdates(), TestID: "auto-check-updates"}
		}),
	}}
	// A copy that installs its own updates downloads them on its own, and only while it checks on its own.
	if status.Capability.Managed == updater.ManagedSelf && status.Capability.Channels {
		items = append(items, ui.SettingsItem{ID: "auto-download", Title: tr.AutoDownloadUpdates(), Keywords: keywords,
			Control: core.Func(func(cx *core.Scope) core.Node {
				return ui.Switch{Checked: func() bool { return updater.Status(cx).AutomaticDownloads },
					Disabled: func() bool { return !updater.Status(cx).AutomaticChecks },
					OnChange: func(on bool) { updater.SetAutomaticDownloads(cx, on) }, Label: tr.AutoDownloadUpdates(), TestID: "auto-download-updates"}
			}),
		})
	}
	return items
}

// lastChecked says when the updater last checked, in the user's language and hour cycle.
func lastChecked(cx *core.Scope, status updater.State) string {
	tr := locales.For(cx)
	if status.LastCheck.IsZero() {
		return tr.NeverChecked()
	}
	lang := i18n.WithHourCycle(cx, i18n.Language(cx))
	return tr.LastChecked(i18n.FormatDate(lang, status.LastCheck.Local(), i18n.DateOptions{Date: i18n.MediumStyle, Time: i18n.ShortStyle}))
}

// updatesKey changes when what the updates' rows say does, so the settings page is built again with it.
func updatesKey(cx *core.Scope) string {
	s := updater.Status(cx)
	return strconv.Itoa(int(s.Capability.Managed)) + " " + strconv.FormatInt(s.LastCheck.Unix(), 10)
}

// aboutHeader is the app's icon, name and tagline over its version and the check for updates.
func aboutHeader(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: "about-header", Style: core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Top: 28, Bottom: 24}}, Children: []core.Node{
		core.Image{Source: core.ImageSource{Data: aboutIcon}, Label: tr.AppName(), Style: core.Style{Width: core.Pt(88), Height: core.Pt(88)}},
		core.Text{Content: tr.AppName(), Style: core.Style{FontSize: 24, LineHeight: 30, FontWeight: ui.Semibold, Margin: core.Edges{Top: 14}}},
		core.Text{Content: tr.Tagline(), Style: ui.TypeBody.Merge(core.Style{Margin: core.Edges{Top: 4}}), StyleFunc: ui.Colored(colors.Muted)},
		core.View{TestID: "about-version", Style: core.Style{Margin: core.Edges{Top: 14}, Padding: core.Symmetric(3, 10), CornerRadius: 999},
			StyleFunc: ui.Filled(colors.Inset), Children: []core.Node{
				core.Text{Content: appVersion(tr), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
			}},
		core.View{Style: core.Style{Margin: core.Edges{Top: 16}}, Children: []core.Node{
			ui.Button{Text: tr.CheckForUpdates(), Icon: lucide.RefreshCw, Variant: ui.ButtonSecondary,
				OnPress: func() { updater.Check(cx) }, TestID: "about-check-updates"},
		}},
	}}
}

// aboutIconTile is a link row's icon on a quiet square.
func aboutIconTile(cx *core.Scope, icon func() *core.SVG) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Style: core.Style{Width: core.Pt(28), Height: core.Pt(28), CornerRadius: 7, AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, FlexShrink: core.Shrink(0)}, StyleFunc: ui.Filled(colors.Inset),
		Children: []core.Node{ui.Icon(icon, 16, colors.Accent)}}
}

// aboutLink is a link row's destination with an arrow saying it leaves the app.
func aboutLink(cx *core.Scope, testID, text, href string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4}, Children: []core.Node{
		ui.Link{Text: text, Href: href, TestID: testID},
		ui.Icon(lucide.ArrowUpRight, 14, colors.Muted),
	}}
}

// aboutFooter is the license and what Scenra is built on, in small print.
func aboutFooter(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	text := func(s string) core.Node {
		return core.Text{Content: s, Style: ui.TypeBody, StyleFunc: ui.Colored(colors.Muted)}
	}
	link := func(id, s, href string) core.Node { return ui.Link{Text: s, Href: href, TestID: "about-" + id} }
	return core.View{Style: core.Style{AlignItems: core.AlignCenter, Gap: 4, Padding: core.Symmetric(16, 0)}, Children: []core.Node{
		core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
			text(tr.FreeAndOpenSource()), text("·"),
			link("license", tr.License(), licenseURL), text("·"),
			link("nsgo", tr.BuiltWith(), nsgoURL),
		}},
		text("© 2026 ONEO"),
	}}
}
