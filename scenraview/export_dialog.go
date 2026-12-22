package scenraview

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"image/png"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	exportDlgScopeFile    = "file"
	exportDlgScopeElement = "element"
	exportDlgScopeFlow    = "flow"
)

var exportDlgPathRe = regexp.MustCompile(`\bto ([^\r\n]+?\.(?:png|jpe?g|svg|pdf))\b`)

type exportDlgDetected struct {
	fileRel     string
	kind        flowfile.Kind
	itemIDs     []string
	defaultID   string
	elementPath string
	scopes      []ui.Option[string]
	defaultMode string
}

type exportDlgBatchItem struct {
	designID string
	stem     string
}

type exportDlgResult struct {
	path   string
	dims   string
	bytes  int64
	isDir  bool
	detail string
}

func exportDlgFormatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB (%d B)", float64(n)/1024.0, n)
	default:
		return fmt.Sprintf("%.2f MB (%d B)", float64(n)/(1024.0*1024.0), n)
	}
}

func exportDlgExt(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "jpg", "jpeg":
		return ".jpg"
	case "svg":
		return ".svg"
	case "pdf":
		return ".pdf"
	default:
		return ".png"
	}
}

func exportDlgDetectTarget(e *Editor, tr locales.Messages) exportDlgDetected {
	d := e.shown()
	if d.path == "" {
		return exportDlgDetected{}
	}
	f := d.doc.GetUntracked()
	det := exportDlgDetected{
		fileRel:     e.rel(d.path),
		kind:        f.Kind,
		defaultMode: exportDlgScopeFile,
	}
	switch f.Kind {
	case flowfile.Chart:
		det.defaultMode = exportDlgScopeFlow
		det.scopes = []ui.Option[string]{
			{Value: exportDlgScopeFlow, Label: tr.ExportScopeFlow(), TestID: "export-scope-flow"},
		}
		for _, fl := range f.Flows {
			if fl.ID != "" {
				det.itemIDs = append(det.itemIDs, fl.ID)
			}
		}
		if idx, _, ok := splitNode(d.selected.GetUntracked()); ok && idx >= 0 && idx < len(f.Flows) {
			det.defaultID = f.Flows[idx].ID
		}
	case flowfile.Design, flowfile.Component:
		det.scopes = []ui.Option[string]{
			{Value: exportDlgScopeFile, Label: tr.ExportScopeFile(), TestID: "export-scope-file"},
		}
		for _, s := range f.Screens {
			if s.ID != "" {
				det.itemIDs = append(det.itemIDs, s.ID)
			}
		}
		if len(f.Screens) > 0 {
			det.defaultID = f.Screens[0].ID
		}
		if sel := d.element.GetUntracked(); sel != "" {
			if sIdx, elPath, ok := splitKey(sel); ok && sIdx >= 0 && sIdx < len(f.Screens) {
				det.defaultID = f.Screens[sIdx].ID
				det.elementPath = elPath
				det.scopes = append(det.scopes, ui.Option[string]{
					Value:  exportDlgScopeElement,
					Label:  tr.ExportScopeElement(),
					TestID: "export-scope-element",
				})
				det.defaultMode = exportDlgScopeElement
			}
		}
	}
	return det
}

func exportDlgParseMaxBytes(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func exportDlgParseOutputPath(text string) string {
	line := strings.TrimSpace(text)
	if idx := strings.Index(line, "\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if _, rest, ok := strings.Cut(line, ")"+renderedTo); ok {
		for _, suffix := range []string{renderedEnd, renderedJPEGEnd, "."} {
			if cut, found := strings.CutSuffix(rest, suffix); found {
				return strings.TrimSpace(cut)
			}
		}
		return strings.TrimSpace(rest)
	}
	m := exportDlgPathRe.FindStringSubmatch(line)
	if len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func exportDlgInspectFile(outPath, format string) (dims string, size int64) {
	info, err := os.Stat(outPath)
	if err != nil {
		return "", 0
	}
	size = info.Size()
	data, err := os.ReadFile(outPath)
	if err != nil {
		return "", size
	}
	switch strings.ToLower(format) {
	case "png":
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil {
			dims = fmt.Sprintf("%d×%d px", cfg.Width, cfg.Height)
		}
	case "jpg", "jpeg":
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err == nil {
			dims = fmt.Sprintf("%d×%d px", cfg.Width, cfg.Height)
		}
	case "svg":
		dims = "SVG vector"
	case "pdf":
		dims = "PDF vector"
	}
	return dims, size
}

func exportDlgResolveSingleOutput(root, rawOut, stem, format string) string {
	trimmed := strings.TrimSpace(rawOut)
	if trimmed == "" {
		return ""
	}
	check := trimmed
	if !filepath.IsAbs(check) && root != "" {
		check = filepath.Join(root, filepath.FromSlash(check))
	}
	if info, err := os.Stat(check); err == nil && info.IsDir() {
		return filepath.Join(trimmed, sanitizeExportName(stem)+exportDlgExt(format))
	}
	if strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, string(filepath.Separator)) {
		return filepath.Join(trimmed, sanitizeExportName(stem)+exportDlgExt(format))
	}
	return trimmed
}

func exportDlgBatchItems(docPath string, f flowfile.File) []exportDlgBatchItem {
	baseName := strings.TrimSuffix(pathpkg.Base(filepath.ToSlash(docPath)), ".scenra")
	if baseName == "" {
		baseName = "scenra"
	}
	if f.Kind == flowfile.Chart {
		if len(f.Flows) == 0 {
			return nil
		}
		items := make([]exportDlgBatchItem, 0, len(f.Flows))
		for i, fl := range f.Flows {
			stem := baseName
			if fl.ID != "" {
				if len(f.Flows) > 1 {
					stem += "-" + fl.ID
				}
			} else if len(f.Flows) > 1 {
				stem += fmt.Sprintf("-%d", i+1)
			}
			items = append(items, exportDlgBatchItem{designID: fl.ID, stem: stem})
		}
		return items
	}
	if len(f.Screens) == 0 {
		return nil
	}
	items := make([]exportDlgBatchItem, 0, len(f.Screens))
	for i, s := range f.Screens {
		stem := baseName
		if s.ID != "" {
			if len(f.Screens) > 1 {
				stem += "-" + s.ID
			}
		} else if len(f.Screens) > 1 {
			stem += fmt.Sprintf("-%d", i+1)
		}
		items = append(items, exportDlgBatchItem{designID: s.ID, stem: stem})
	}
	return items
}

func exportDlgFieldRow(cx *core.Scope, label string, control core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
		Children: []core.Node{
			core.Text{
				Content:   label,
				Style:     ui.TypeCaption.Merge(core.Style{Width: core.Pt(104), FlexShrink: core.Shrink(0)}),
				StyleFunc: ui.Colored(colors.Muted),
			},
			core.View{
				Style:    core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				Children: []core.Node{control},
			},
		},
	}
}

func exportDlgDefaultID(det exportDlgDetected) string {
	if det.defaultID != "" && slices.Contains(det.itemIDs, det.defaultID) {
		return det.defaultID
	}
	if len(det.itemIDs) > 0 {
		return det.itemIDs[0]
	}
	return ""
}

// exportDialog renders the modal multi-format export dialog for the open file.
func exportDialog(cx *core.Scope, e *Editor, open *core.Signal[bool]) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	scope := core.NewSignal(cx, exportDlgScopeFile)
	selectedID := core.NewSignal(cx, "")
	format := core.NewSignal(cx, "png")
	scaleText := core.NewSignal(cx, "2")
	theme := core.NewSignal(cx, "")
	lang := core.NewSignal(cx, "")
	mode := core.NewSignal(cx, "")
	quality := core.NewSignal(cx, float64(defaultJPEGQuality))
	maxBytesText := core.NewSignal(cx, "")
	outputText := core.NewSignal(cx, "")
	busy := core.NewSignal(cx, false)
	errMsg := core.NewSignal(cx, "")
	result := core.NewSignal[*exportDlgResult](cx, nil)

	alive := true
	cx.Cleanup(func() { alive = false })

	wasOpen := false
	lastFile := ""
	cx.Effect(func() {
		isOpen := open.Get()
		if !isOpen {
			wasOpen = false
			lastFile = ""
			return
		}
		doc := e.cur()
		_ = doc.doc.Get()
		_ = doc.element.Get()
		_ = doc.selected.Get()
		det := exportDlgDetectTarget(e, tr)
		opening := !wasOpen
		fileChanged := det.fileRel != lastFile
		if opening || fileChanged {
			scope.Set(det.defaultMode)
			selectedID.Set(exportDlgDefaultID(det))
			if opening {
				errMsg.Set("")
				result.Set(nil)
			}
		} else {
			cur := selectedID.GetUntracked()
			if len(det.itemIDs) == 0 {
				if cur != "" {
					selectedID.Set("")
				}
			} else if !slices.Contains(det.itemIDs, cur) && (cur != "" || det.kind != flowfile.Chart) {
				selectedID.Set(exportDlgDefaultID(det))
			}
		}
		wasOpen = true
		lastFile = det.fileRel
	})

	pickDir := func(onPicked func(dir string)) {
		cx.PickDirectories(core.PickDirectoriesOptions{
			Title: tr.ExportBatchPickDir(),
			Write: true,
		}, func(dirs []core.Directory, err error) {
			if !alive {
				return
			}
			if err != nil {
				errMsg.Set(err.Error())
				return
			}
			if len(dirs) > 0 && dirs[0].Path != "" {
				outputText.Set(dirs[0].Path)
				if onPicked != nil {
					onPicked(dirs[0].Path)
				}
			}
		})
	}

	buildOpts := func(det exportDlgDetected, designID, element, outPath string) (ImageOptions, bool) {
		maxBytes, ok := exportDlgParseMaxBytes(maxBytesText.GetUntracked())
		if !ok {
			errMsg.Set(tr.ExportInvalidMaxBytes())
			return ImageOptions{}, false
		}
		scale, _ := strconv.ParseFloat(scaleText.GetUntracked(), 64)
		if scale <= 0 {
			scale = 1
		}
		fmtVal := format.GetUntracked()
		return ImageOptions{
			Path:     det.fileRel,
			Design:   designID,
			Element:  element,
			Theme:    theme.GetUntracked(),
			Lang:     lang.GetUntracked(),
			Mode:     strings.TrimSpace(mode.GetUntracked()),
			Format:   fmtVal,
			Scale:    scale,
			Quality:  int(quality.GetUntracked()),
			MaxBytes: maxBytes,
			Output:   outPath,
		}, true
	}

	runSingle := func() {
		det := exportDlgDetectTarget(e, tr)
		if det.fileRel == "" {
			errMsg.Set(tr.ExportNoFile())
			return
		}
		designID := selectedID.GetUntracked()
		if len(det.itemIDs) > 0 && !slices.Contains(det.itemIDs, designID) && (designID != "" || det.kind != flowfile.Chart) {
			designID = exportDlgDefaultID(det)
		}
		element := ""
		if scope.GetUntracked() == exportDlgScopeElement && designID == det.defaultID {
			element = det.elementPath
		}
		stem := exportFileStem(det.fileRel, e.shown().doc.GetUntracked(), 0, element)
		if designID != "" && element == "" {
			stem = strings.TrimSuffix(pathpkg.Base(det.fileRel), ".scenra") + "-" + designID
		}
		resolvedOut := exportDlgResolveSingleOutput(e.root.GetUntracked(), outputText.GetUntracked(), stem, format.GetUntracked())
		opts, ok := buildOpts(det, designID, element, resolvedOut)
		if !ok {
			return
		}
		busy.Set(true)
		errMsg.Set("")
		result.Set(nil)
		e.exportImage(opts, func(text string, failed bool) {
			if !alive {
				return
			}
			busy.Set(false)
			if failed {
				errMsg.Set(text)
				return
			}
			outPath := opts.Output
			if outPath == "" {
				outPath = exportDlgParseOutputPath(text)
			}
			dims, size := exportDlgInspectFile(outPath, opts.Format)
			result.Set(&exportDlgResult{
				path:   outPath,
				dims:   dims,
				bytes:  size,
				detail: text,
			})
		})
	}

	runBatch := func(dir string) {
		det := exportDlgDetectTarget(e, tr)
		if det.fileRel == "" {
			errMsg.Set(tr.ExportNoFile())
			return
		}
		f := e.shown().doc.GetUntracked()
		items := exportDlgBatchItems(det.fileRel, f)
		if len(items) == 0 {
			errMsg.Set(tr.ExportNoFile())
			return
		}
		if _, ok := buildOpts(det, "", "", ""); !ok {
			return
		}
		busy.Set(true)
		errMsg.Set("")
		result.Set(nil)

		var totalBytes int64
		var errs []string
		okCount := 0
		var next func(i int)
		next = func(i int) {
			if !alive {
				return
			}
			if i >= len(items) {
				busy.Set(false)
				if len(errs) > 0 {
					errMsg.Set(tr.ExportBatchPartial(okCount, len(items), strings.Join(errs, "; ")))
				}
				result.Set(&exportDlgResult{
					path:   dir,
					bytes:  totalBytes,
					isDir:  true,
					detail: tr.ExportBatchDone(okCount, len(items), exportDlgFormatBytes(totalBytes), dir),
				})
				return
			}
			item := items[i]
			outPath := filepath.Join(dir, sanitizeExportName(item.stem)+exportDlgExt(format.GetUntracked()))
			opts, ok := buildOpts(det, item.designID, "", outPath)
			if !ok {
				busy.Set(false)
				return
			}
			e.exportImage(opts, func(text string, failed bool) {
				if !alive {
					return
				}
				if failed {
					errs = append(errs, fmt.Sprintf("%s: %s", item.stem, text))
				} else {
					okCount++
					if info, err := os.Stat(outPath); err == nil {
						totalBytes += info.Size()
					}
				}
				next(i + 1)
			})
		}
		next(0)
	}

	onExportAll := func() {
		out := strings.TrimSpace(outputText.GetUntracked())
		if out != "" {
			check := out
			if !filepath.IsAbs(check) {
				if root := e.root.GetUntracked(); root != "" {
					check = filepath.Join(root, filepath.FromSlash(check))
				}
			}
			if info, err := os.Stat(check); err == nil && info.IsDir() {
				runBatch(out)
				return
			}
			if strings.HasSuffix(out, "/") || strings.HasSuffix(out, string(filepath.Separator)) {
				runBatch(out)
				return
			}
		}
		pickDir(runBatch)
	}

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		doc := e.cur()
		_ = doc.doc.Get()
		_ = doc.element.Get()
		_ = doc.selected.Get()
		det := exportDlgDetectTarget(e, tr)
		if det.fileRel == "" {
			return core.Text{
				Content:   tr.ExportNoFile(),
				Style:     ui.TypeBody,
				StyleFunc: ui.Colored(colors.Muted),
			}
		}

		var rows []core.Node
		rows = append(rows, exportDlgFieldRow(cx, tr.ExportTargetLabel(), ui.Tabs[string]{
			Variant:  ui.TabsSegmented,
			Size:     ui.SizeSmall,
			TestID:   "export-scope",
			Options:  det.scopes,
			Value:    scope.Get,
			OnChange: scope.Set,
		}))

		if len(det.itemIDs) > 1 {
			opts := make([]ui.Option[string], 0, len(det.itemIDs)+1)
			if det.kind == flowfile.Chart {
				opts = append(opts, ui.Option[string]{Value: "", Label: tr.ExportAllFlows()})
			}
			for _, id := range det.itemIDs {
				opts = append(opts, ui.Option[string]{Value: id, Label: id})
			}
			rows = append(rows, exportDlgFieldRow(cx, tr.ExportDesignLabel(), ui.Select[string]{
				Options:  opts,
				Value:    selectedID.Get,
				OnChange: selectedID.Set,
				Label:    tr.ExportDesignLabel(),
				TestID:   "export-item-select",
				Style:    core.Style{Width: core.Pct(100), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12},
			}))
		}

		rows = append(rows, exportDlgFieldRow(cx, tr.ExportFormatLabel(), ui.Tabs[string]{
			Variant: ui.TabsSegmented,
			Size:    ui.SizeSmall,
			TestID:  "export-format",
			Options: []ui.Option[string]{
				{Value: "png", Label: "PNG", TestID: "export-format-png"},
				{Value: "jpeg", Label: "JPEG", TestID: "export-format-jpeg"},
				{Value: "svg", Label: "SVG", TestID: "export-format-svg"},
				{Value: "pdf", Label: "PDF", TestID: "export-format-pdf"},
			},
			Value:    format.Get,
			OnChange: format.Set,
		}))

		rows = append(rows, core.Show{
			When: func() bool { return format.Get() != "svg" && format.Get() != "pdf" },
			Then: func(cx *core.Scope) core.Node {
				return exportDlgFieldRow(cx, tr.ExportScaleLabel(), ui.Tabs[string]{
					Variant: ui.TabsSegmented,
					Size:    ui.SizeSmall,
					TestID:  "export-scale",
					Options: []ui.Option[string]{
						{Value: "1", Label: "@1x", TestID: "export-scale-1"},
						{Value: "2", Label: "@2x", TestID: "export-scale-2"},
						{Value: "3", Label: "@3x", TestID: "export-scale-3"},
					},
					Value:    scaleText.Get,
					OnChange: scaleText.Set,
				})
			},
		})

		rows = append(rows, exportDlgFieldRow(cx, tr.ExportThemeLabel(), ui.Tabs[string]{
			Variant: ui.TabsSegmented,
			Size:    ui.SizeSmall,
			TestID:  "export-theme",
			Options: []ui.Option[string]{
				{Value: "", Label: tr.ExportThemeFollow(), TestID: "export-theme-follow"},
				{Value: "light", Label: tr.ThemeLight(), TestID: "export-theme-light"},
				{Value: "dark", Label: tr.ThemeDark(), TestID: "export-theme-dark"},
			},
			Value:    theme.Get,
			OnChange: theme.Set,
		}))

		rows = append(rows, exportDlgFieldRow(cx, tr.ExportLangLabel(), ui.Select[string]{
			OptionsFunc: func() []ui.Option[string] {
				langs := e.langs.Get()
				opts := make([]ui.Option[string], 0, len(langs)+1)
				opts = append(opts, ui.Option[string]{Value: "", Label: tr.ExportLangFollow()})
				for _, l := range langs {
					opts = append(opts, ui.Option[string]{Value: l, Label: languageDisplayName(l)})
				}
				return opts
			},
			Value:    lang.Get,
			OnChange: lang.Set,
			Label:    tr.ExportLangLabel(),
			TestID:   "export-lang",
			Style:    core.Style{Width: core.Pct(100), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12},
		}))

		rows = append(rows, exportDlgFieldRow(cx, tr.ExportModeLabel(), ui.Input{
			Value:       mode.Get,
			OnChange:    mode.Set,
			Placeholder: tr.ExportModePlaceholder(),
			Label:       tr.ExportModeLabel(),
			TestID:      "export-mode",
			Style:       core.Style{Width: core.Pct(100), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12},
		}))

		rows = append(rows, core.Show{
			When: func() bool { return format.Get() == "jpeg" },
			Then: func(cx *core.Scope) core.Node {
				return exportDlgFieldRow(cx, tr.ExportQualityLabel(), core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
					Children: []core.Node{
						ui.Slider{
							Min:      1,
							Max:      100,
							Step:     1,
							Value:    quality.Get,
							OnChange: quality.Set,
							Label:    tr.ExportQualityLabel(),
							TestID:   "export-quality",
							Style:    core.Style{FlexGrow: 1},
						},
						ui.Textf(func() string {
							return strconv.Itoa(int(quality.Get()))
						}, 12, ui.Medium, colors.Text),
					},
				})
			},
		})

		rows = append(rows, exportDlgFieldRow(cx, tr.ExportMaxBytesLabel(), ui.Input{
			Value:       maxBytesText.Get,
			OnChange:    maxBytesText.Set,
			Placeholder: tr.ExportMaxBytesHint(),
			Label:       tr.ExportMaxBytesLabel(),
			TestID:      "export-max-bytes",
			Style:       core.Style{Width: core.Pct(100), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12, FontVariant: core.FontTabularNums},
		}))

		rows = append(rows, exportDlgFieldRow(cx, tr.ExportOutputLabel(), core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
			Children: []core.Node{
				ui.Input{
					Value:       outputText.Get,
					OnChange:    outputText.Set,
					Placeholder: tr.ExportOutputHint(),
					Label:       tr.ExportOutputLabel(),
					TestID:      "export-output",
					Style:       core.Style{FlexGrow: 1, MinWidth: core.Pt(0), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12},
				},
				ui.Button{
					Text:    tr.ExportBrowse(),
					Icon:    lucide.FolderOpen,
					Variant: ui.ButtonOutline,
					Size:    ui.SizeSmall,
					OnPress: func() { pickDir(nil) },
					TestID:  "export-browse",
				},
			},
		}))

		rows = append(rows, core.Show{
			When: func() bool { return errMsg.Get() != "" },
			Then: func(cx *core.Scope) core.Node {
				return core.View{
					TestID: "export-error",
					Style: core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Gap:          8,
						Padding:      core.Symmetric(8, 10),
						CornerRadius: ui.RadiusControl,
						BorderWidth:  1,
					},
					StyleFunc: func() core.Style {
						return core.Style{
							Background:  ui.Mix(colors.Background(), colors.Danger(), 0.1),
							BorderColor: ui.Mix(colors.Background(), colors.Danger(), 0.3),
						}
					},
					Children: []core.Node{
						ui.Icon(lucide.CircleAlert, 14, colors.Danger),
						core.Text{
							ContentFunc: errMsg.Get,
							Style:       ui.TypeCaption.Merge(core.Style{FlexShrink: core.Shrink(1)}),
							StyleFunc:   ui.Colored(colors.Danger),
						},
					},
				}
			},
		})

		rows = append(rows, core.Show{
			When: func() bool { return result.Get() != nil },
			Then: func(cx *core.Scope) core.Node {
				return core.Dynamic(func(cx *core.Scope) core.Node {
					res := result.Get()
					if res == nil {
						return core.Group{}
					}
					var summaryParts []string
					if res.dims != "" {
						summaryParts = append(summaryParts, res.dims)
					}
					if res.bytes > 0 {
						summaryParts = append(summaryParts, exportDlgFormatBytes(res.bytes))
					}
					headline := tr.ExportResultTitle()
					if res.isDir && res.detail != "" {
						headline = res.detail
					} else if len(summaryParts) > 0 {
						headline = fmt.Sprintf("%s  %s", tr.ExportResultTitle(), strings.Join(summaryParts, "  "))
					}
					return core.View{
						TestID: "export-result",
						Style: core.Style{
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Gap:          8,
							Padding:      core.Symmetric(8, 10),
							CornerRadius: ui.RadiusControl,
							BorderWidth:  1,
						},
						StyleFunc: func() core.Style {
							return core.Style{
								Background:  ui.Mix(colors.Background(), colors.Up(), 0.1),
								BorderColor: ui.Mix(colors.Background(), colors.Up(), 0.3),
							}
						},
						Children: []core.Node{
							ui.Icon(lucide.Check, 14, colors.Up),
							core.View{
								Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 2},
								Children: []core.Node{
									core.Text{
										Content:   headline,
										Style:     ui.TypeCaption.Merge(core.Style{FontWeight: ui.Medium, FontVariant: core.FontTabularNums}),
										StyleFunc: ui.Colored(colors.Text),
									},
									core.Show{
										When: func() bool { return res.path != "" && !res.isDir },
										Then: func(*core.Scope) core.Node {
											return core.Text{
												Content:   res.path,
												MaxLines:  2,
												Style:     ui.TypeCaption.Merge(core.Style{FontFamily: ui.Mono}),
												StyleFunc: ui.Colored(colors.Muted),
											}
										},
									},
								},
							},
							core.Show{
								When: func() bool { return res.path != "" },
								Then: func(*core.Scope) core.Node {
									return ui.Button{
										Text:    tr.ExportReveal(),
										Icon:    lucide.ExternalLink,
										Variant: ui.ButtonGhost,
										Size:    ui.SizeSmall,
										OnPress: func() { desktop.RevealFile(cx, res.path, nil) },
										TestID:  "export-reveal",
									}
								},
							},
						},
					}
				})
			},
		})

		return core.View{
			Style:    core.Style{Gap: 10},
			Children: rows,
		}
	})

	return ui.Dialog{
		Open:         open.Get,
		OnOpenChange: func(next bool, _ base.Reason) { open.Set(next) },
		Title:        tr.ExportTitle(),
		TestID:       "export-dialog",
		Style:        core.Style{Width: core.Pt(560)},
		Children:     []core.Node{body},
		Footer: []core.Node{
			ui.Button{
				Text:     tr.ExportAll(),
				Icon:     lucide.Layers,
				Variant:  ui.ButtonSecondary,
				Disabled: func() bool { return busy.Get() || e.empty() },
				OnPress:  onExportAll,
				TestID:   "export-all",
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			ui.Button{
				Text:    tr.ExportClose(),
				Variant: ui.ButtonGhost,
				OnPress: func() { open.Set(false) },
				TestID:  "export-cancel",
			},
			ui.Button{
				Text:      tr.ExportAction(),
				BusyLabel: tr.Exporting(),
				Icon:      lucide.Download,
				Variant:   ui.ButtonPrimary,
				Busy:      busy.Get,
				Disabled:  func() bool { return e.empty() },
				OnPress:   runSingle,
				TestID:    "export-confirm",
			},
		},
	}
}
