package main

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
	words "github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// Sizes of a recent folder's card and of its cover.
const (
	cardWidth   core.Points = 248
	coverHeight core.Points = 156
)

// homePage is the tab always first: the folders opened lately as cards,
// the latest first, each opening in a tab of its own, with a way to open
// another; before any is opened, that way is the page's one action.
func homePage(cx *core.Scope, t *tabs) core.Node {
	tr, w := locales.For(cx), words.For(cx)
	colors := ui.ColorsOf(cx)
	none := func() bool { return len(t.recent.list.Get()) == 0 }
	openFolder := ui.Button{Text: w.OpenFolder(), Icon: lucide.FolderOpen, Variant: ui.ButtonOutline, OnPress: t.pick, TestID: "home-open-folder"}
	empty := core.View{TestID: "recent-empty", Style: core.Style{AlignItems: core.AlignCenter, Gap: 16, Padding: core.Symmetric(64, 0)}, Children: []core.Node{
		ui.Icon(lucide.FolderOpen, 32, colors.Muted),
		core.Text{Content: tr.RecentEmpty(), Style: core.Style{FontSize: 13, LineHeight: 19, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(360)},
			StyleFunc: ui.Colored(colors.Muted)},
		ui.Button{Text: w.OpenFolder(), Icon: lucide.FolderOpen, OnPress: t.pick, TestID: "home-open-folder"},
	}}
	cards := core.View{TestID: "recent", Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 20}, Children: []core.Node{
		core.Each(t.recent.list.Get, func(f recentFolder) string { return f.Folder }, func(cx *core.Scope, item func() recentFolder, _ func() int) core.Node {
			return recentCard(cx, t, item)
		}),
	}}
	// A folder or a Scenra file dropped on the page opens as the Finder's
	// do, outlining the page while one is dragged over it.
	dragging := core.NewSignal(cx, false)
	drop := func(uris []string) {
		dragging.Set(false)
		for _, uri := range uris {
			path, err := fileURLPath(uri)
			if err == nil {
				err = t.openPath(path)
			}
			if err != nil {
				t.failed(path, err)
			}
		}
	}
	target := core.View{TestID: "home-drop-target", Style: core.Style{Position: core.Absolute, Top: core.Pt(8), Right: core.Pt(8), Bottom: core.Pt(8), Left: core.Pt(8),
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8, CornerRadius: 12, Borders: core.All(2), BorderStyle: core.BorderDashed, PointerEvents: core.PointerEventsNone},
		StyleFunc: func() core.Style {
			return core.Style{Background: ui.Alpha(colors.Accent(), .06), BorderColor: colors.Accent()}
		},
		Children: []core.Node{
			ui.Icon(lucide.FolderDown, 28, colors.Accent),
			ui.Text(tr.DropToOpen(), 13, ui.Medium, colors.Accent),
		}}
	return core.View{TestID: "home-drop", Style: ui.FillRest, OnFileDrop: drop,
		OnFileDragEnter: func() { dragging.Set(true) }, OnFileDragLeave: func() { dragging.Set(false) },
		Children: []core.Node{
			ui.ScrollView{TestID: "home", Style: ui.FillRest, Children: []core.Node{
				core.View{Style: core.Style{Padding: core.All(32), Gap: 20}, Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12}, Children: []core.Node{
						ui.Text(tr.Recent(), 20, ui.Semibold, colors.Text),
						ui.Spacer{},
						core.Show{When: func() bool { return !none() }, Then: func(*core.Scope) core.Node { return openFolder }},
					}},
					core.Show{When: none,
						Then: func(*core.Scope) core.Node { return empty },
						Else: func(*core.Scope) core.Node { return cards }},
				}},
			}},
			core.Show{When: dragging.Get, Then: func(*core.Scope) core.Node { return target }},
		}}
}

// fileURLPath is the local path a file: URL dropped from another app
// names, which may be a folder, unlike what core.FileFromURL opens.
func fileURLPath(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return "", errNotLocal
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
		if u.Host != "" && u.Host != "localhost" {
			path = "//" + u.Host + "/" + path
		}
	}
	return filepath.FromSlash(path), nil
}

// recentCard is a folder opened lately: its cover, a design of the file
// it showed last, over its name, where it is and when it was opened,
// which opens it in its tab, and from its context menu shows it in the
// file manager, copies its path or leaves the list. A folder not there,
// as on a drive unmounted, shows faded until it is back.
func recentCard(cx *core.Scope, t *tabs, item func() recentFolder) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	dir := item().Folder
	missing := core.NewSignal(cx, !isDir(dir))
	file := core.NewMemo(cx, func() string { return item().File })
	cover := core.Dynamic(func(cx *core.Scope) core.Node {
		icon, id := lucide.LayoutTemplate, "recent-cover-empty"
		if missing.Get() {
			icon, id = lucide.FolderX, "recent-cover-missing"
		}
		return scenraview.Cover{Folder: dir, File: file.Get(), Models: t.models, TestID: "recent-cover",
			Style: core.Style{Height: core.Pt(coverHeight)},
			Empty: core.View{TestID: id, Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{ui.Icon(icon, 28, colors.Muted)}}}
	})
	name := core.Text{Content: filepath.Base(dir), MaxLines: 1, Style: ui.TypeBody.Merge(core.Style{FontWeight: ui.Medium}), StyleFunc: ui.Colored(colors.Text)}
	where := core.Text{Content: homeRelative(filepath.Dir(dir)), MaxLines: 1, EllipsizeMode: core.EllipsizeMiddle,
		Style: ui.TypeCaption.Merge(ui.FillRest), StyleFunc: ui.Colored(colors.Muted)}
	opened := core.Text{TestID: "recent-opened", ContentFunc: func() string { return openedDate(cx, item().Opened) }, MaxLines: 1,
		Style: ui.TypeCaption.Merge(core.Style{FlexShrink: core.NoShrink}), StyleFunc: ui.Colored(colors.Muted)}
	open := func() {
		if t.openFolder(dir) == nil {
			missing.Set(!isDir(dir))
		} else {
			missing.Set(false)
		}
	}
	face := ui.Press{OnPress: open, Label: filepath.Base(dir), TestID: "recent-" + filepath.Base(dir), Scale: 0.99,
		Style: core.Style{Width: core.Pt(cardWidth), CornerRadius: 10, Borders: core.All(1), Overflow: core.Hidden},
		StyleFunc: func() core.Style {
			st := core.Style{Background: colors.Surface(), BorderColor: colors.Line(),
				Hover: &core.Style{BorderColor: colors.Accent()}}
			if missing.Get() {
				st.Opacity = core.Alpha(.55)
			}
			return st
		},
		Children: []core.Node{
			core.View{StyleFunc: func() core.Style {
				return core.Style{Background: colors.Inset(), BorderColors: core.EdgeColors{Bottom: colors.Line()}}
			}, Children: []core.Node{cover}},
			core.View{Style: core.Style{Padding: core.Symmetric(10, 12), Gap: 2}, Children: []core.Node{
				name,
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{where, opened}},
			}},
		}}
	reveal := tr.ShowInFolder()
	if runtime.GOOS == "darwin" {
		reveal = tr.ShowInFinder()
	}
	return ui.ContextMenu{Trigger: ui.Tooltip{Text: homeRelative(dir), Trigger: face}, Children: []core.Node{
		ui.MenuItem{Text: reveal, Icon: lucide.FolderSearch, Disabled: missing.Get, OnSelect: func() {
			desktop.RevealFile(cx, dir, func(err error) {
				if err != nil {
					t.failed(dir, err)
				}
			})
		}, TestID: "recent-reveal"},
		ui.MenuItem{Text: tr.CopyPath(), Icon: lucide.Copy, OnSelect: func() { cx.SetClipboard(dir) }, TestID: "recent-copy-path"},
		ui.MenuSeparator{},
		ui.MenuItem{Text: tr.RemoveRecent(), Icon: lucide.X, OnSelect: func() { t.recent.remove(dir) }, TestID: "recent-remove"},
		ui.MenuItem{Text: tr.ClearRecent(), Icon: lucide.ListX, OnSelect: func() { t.recent.set(nil) }, TestID: "recent-clear"},
	}}
}

// openedDate is when a recent folder was opened, as the language writes a short date, with its year only when not this one; "" for none kept.
func openedDate(cx *core.Scope, opened time.Time) string {
	if opened.IsZero() {
		return ""
	}
	opened = opened.Local()
	skeleton := "MMMd"
	if opened.Year() != cx.Now().Local().Year() {
		skeleton = "yMMMd"
	}
	return i18n.FormatDate(i18n.Language(cx), opened, i18n.DateOptions{Skeleton: skeleton})
}

// homeRelative is path with the home folder written ~.
func homeRelative(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home); ok && (rest == "" || strings.HasPrefix(rest, string(filepath.Separator))) {
		return "~" + rest
	}
	return path
}
