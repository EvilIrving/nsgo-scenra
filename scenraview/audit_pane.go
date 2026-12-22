package scenraview

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	auditPaneDefaultBudget = 491520
	auditPaneScopeFile     = "file"
	auditPaneScopeProject  = "project"
	auditPaneSeverityAll   = "all"
	auditPaneSeverityError = "error"
	auditPaneSeverityWarn  = "warning"
)

var auditPaneRuleOrder = []string{
	"contrast-aa",
	"touch-target",
	"dark-mode",
	"asset-budget",
	"unknown-class",
	"layout",
	"font",
	"parse",
}

func auditPaneParseBudget(raw string) (int, bool) {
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

func auditPaneRuleLabel(rule string, tr locales.Messages) string {
	switch rule {
	case "contrast-aa":
		return tr.AuditRuleContrastAA()
	case "touch-target":
		return tr.AuditRuleTouchTarget()
	case "dark-mode":
		return tr.AuditRuleDarkMode()
	case "asset-budget":
		return tr.AuditRuleAssetBudget()
	case "unknown-class":
		return tr.AuditRuleUnknownClass()
	case "layout":
		return tr.AuditRuleLayout()
	case "font":
		return tr.AuditRuleFont()
	case "parse":
		return tr.AuditRuleParse()
	}
	return rule
}

func auditPaneCounts(issues []auditIssue) (errs, warns int, byRule map[string]int) {
	byRule = make(map[string]int, len(auditPaneRuleOrder))
	for _, iss := range issues {
		switch iss.Severity {
		case auditPaneSeverityError:
			errs++
		case auditPaneSeverityWarn:
			warns++
		}
		byRule[iss.Rule]++
	}
	return errs, warns, byRule
}

func auditPaneFilterIssues(issues []auditIssue, severity, rule string) []auditIssue {
	var out []auditIssue
	for _, iss := range issues {
		if severity != auditPaneSeverityAll && iss.Severity != severity {
			continue
		}
		if rule != "" && iss.Rule != rule {
			continue
		}
		out = append(out, iss)
	}
	return out
}

func auditPaneOpenIssue(e *Editor, projectRoot string, iss auditIssue) {
	if iss.File == "" {
		return
	}
	root := projectRoot
	if root == "" {
		root = e.root.GetUntracked()
	}
	if root == "" {
		return
	}
	absPath := e.tree().joinRel(root, iss.File)
	if err := e.OpenPath(absPath); err != nil {
		e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).OpenFailed(err.Error())})
		return
	}
	if iss.Design != "" {
		_ = e.FocusDesign(iss.Design)
	} else {
		_ = e.FocusDesign("")
	}
	if iss.Element != "" {
		_ = e.SelectElement(iss.Design, iss.Element)
	}
}

// auditPane renders the visual Design Audit panel for page == "audit".
func auditPane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	scope := core.NewSignal(cx, auditPaneScopeProject)
	budgetText := core.NewSignal(cx, strconv.Itoa(auditPaneDefaultBudget))
	severity := core.NewSignal(cx, auditPaneSeverityAll)
	ruleFilter := core.NewSignal(cx, "")
	running := core.NewSignal(cx, false)
	errMsg := core.NewSignal(cx, "")
	result := core.NewSignal[*auditResponse](cx, nil)

	alive := true
	runSeq := 0
	cx.Cleanup(func() { alive = false })

	runAudit := func() {
		dir := e.folder.GetUntracked()
		if dir == "" {
			result.Set(nil)
			errMsg.Set("")
			running.Set(false)
			return
		}
		budget, ok := auditPaneParseBudget(budgetText.GetUntracked())
		if !ok {
			errMsg.Set(tr.AuditBudgetInvalid())
			running.Set(false)
			return
		}
		opts := AuditOptions{MaxAssetBytes: budget}
		if scope.GetUntracked() == auditPaneScopeFile {
			p := e.shown().path
			if p == "" {
				result.Set(nil)
				errMsg.Set(tr.AuditNoFileSelected())
				running.Set(false)
				return
			}
			opts.Path = e.rel(p)
		}
		runSeq++
		seq := runSeq
		running.Set(true)
		errMsg.Set("")
		e.auditOf(opts, func(text string, failed bool) {
			if !alive || seq != runSeq {
				return
			}
			running.Set(false)
			if failed {
				errMsg.Set(text)
				return
			}
			var resp auditResponse
			if err := json.Unmarshal([]byte(text), &resp); err != nil {
				errMsg.Set(err.Error())
				return
			}
			result.Set(&resp)
		})
	}

	lastFolder := ""
	cx.Effect(func() {
		dir := e.folder.Get()
		if dir == "" {
			lastFolder = ""
			result.Set(nil)
			errMsg.Set("")
			return
		}
		if dir != lastFolder {
			lastFolder = dir
			cx.Post(runAudit)
		}
	})

	controls := core.View{
		Style: core.Style{
			Direction:  core.Row,
			Wrap:       core.Wrap,
			AlignItems: core.AlignCenter,
			Gap:        12,
			Padding:    core.Symmetric(14, 24),
			Borders:    core.Edges{Bottom: 1},
		},
		StyleFunc: func() core.Style {
			return core.Style{BorderColors: core.EdgeColors{Bottom: colors.Line()}}
		},
		Children: []core.Node{
			core.Text{
				Content:   tr.DesignAudit(),
				Style:     ui.TypeTitle,
				StyleFunc: ui.Colored(colors.Text),
			},
			ui.Tabs[string]{
				Variant: ui.TabsSegmented,
				Size:    ui.SizeSmall,
				Label:   tr.AuditScopeLabel(),
				TestID:  "audit-scope",
				Options: []ui.Option[string]{
					{Value: auditPaneScopeFile, Label: tr.AuditScopeCurrentFile(), TestID: "audit-scope-file"},
					{Value: auditPaneScopeProject, Label: tr.AuditScopeWholeProject(), TestID: "audit-scope-project"},
				},
				Value: scope.Get,
				OnChange: func(next string) {
					scope.Set(next)
					runAudit()
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
				Children: []core.Node{
					core.Text{
						Content:   tr.AuditBudgetLabel(),
						Style:     ui.TypeCaption,
						StyleFunc: ui.Colored(colors.Muted),
					},
					ui.Input{
						Value:       budgetText.Get,
						OnChange:    budgetText.Set,
						OnSubmit:    func(string) { runAudit() },
						Placeholder: tr.AuditBudgetHint(),
						Label:       tr.AuditBudgetLabel(),
						TestID:      "audit-budget-input",
						Style:       core.Style{Width: core.Pt(110), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12, FontVariant: core.FontTabularNums},
					},
				},
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			ui.Button{
				Text:      tr.AuditRefresh(),
				BusyLabel: tr.AuditRunning(),
				Icon:      lucide.RefreshCw,
				Variant:   ui.ButtonSecondary,
				Size:      ui.SizeSmall,
				Busy:      running.Get,
				Disabled:  func() bool { return e.folder.Get() == "" },
				OnPress:   runAudit,
				TestID:    "audit-refresh",
			},
		},
	}

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if e.folder.Get() == "" {
			return auditPaneEmpty(cx, lucide.FolderOpen, tr.AuditNoFolder(), colors.Muted, "audit-empty")
		}
		if msg := errMsg.Get(); msg != "" {
			return auditPaneEmpty(cx, lucide.CircleAlert, msg, colors.Danger, "audit-error")
		}
		resp := result.Get()
		if resp == nil {
			if running.Get() {
				return auditPaneEmpty(cx, lucide.RefreshCw, tr.AuditRunning(), colors.Muted, "audit-loading")
			}
			return auditPaneEmpty(cx, lucide.ShieldCheck, tr.AuditNoIssues(), colors.Muted, "audit-empty")
		}

		errs, warns, byRule := auditPaneCounts(resp.Issues)
		filtered := auditPaneFilterIssues(resp.Issues, severity.Get(), ruleFilter.Get())

		summaryBar := core.View{
			Style: core.Style{Gap: 10, Padding: core.Symmetric(14, 24), Borders: core.Edges{Bottom: 1}},
			StyleFunc: func() core.Style {
				return core.Style{BorderColors: core.EdgeColors{Bottom: colors.Line()}}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 12},
					Children: []core.Node{
						ui.Tabs[string]{
							Variant: ui.TabsSegmented,
							Size:    ui.SizeSmall,
							TestID:  "audit-severity",
							Options: []ui.Option[string]{
								{Value: auditPaneSeverityAll, Label: fmt.Sprintf("%s (%d)", tr.AuditSeverityAll(), len(resp.Issues)), TestID: "audit-severity-all"},
								{Value: auditPaneSeverityError, Label: fmt.Sprintf("%s (%d)", tr.AuditSeverityError(), errs), TestID: "audit-severity-error"},
								{Value: auditPaneSeverityWarn, Label: fmt.Sprintf("%s (%d)", tr.AuditSeverityWarning(), warns), TestID: "audit-severity-warning"},
							},
							Value:    severity.Get,
							OnChange: severity.Set,
						},
						core.Text{
							Content:   tr.AuditCheckedFiles(resp.CheckedFiles),
							Style:     ui.TypeCaption.Merge(core.Style{FontVariant: core.FontTabularNums}),
							StyleFunc: ui.Colored(colors.Muted),
						},
						core.Text{
							Content:   tr.AuditIssueSummary(len(resp.Issues), errs, warns),
							Style:     ui.TypeCaption.Merge(core.Style{FontVariant: core.FontTabularNums}),
							StyleFunc: ui.Colored(colors.Muted),
						},
					},
				},
				auditPaneRuleStrip(cx, byRule, ruleFilter, tr),
			},
		}

		var list core.Node
		switch {
		case len(resp.Issues) == 0:
			list = auditPaneEmpty(cx, lucide.ShieldCheck, tr.AuditNoIssues(), colors.Up, "audit-clean")
		case len(filtered) == 0:
			list = auditPaneEmpty(cx, lucide.Search, tr.AuditNoMatchingIssues(), colors.Muted, "audit-no-match")
		default:
			rows := make([]core.Node, 0, len(filtered))
			for i, iss := range filtered {
				rows = append(rows, auditPaneIssueRow(cx, e, resp.ProjectRoot, iss, i, tr))
			}
			list = ui.ScrollView{
				TestID:       "audit-issues",
				Style:        ui.FillRest,
				ContentStyle: core.Style{Padding: core.Symmetric(12, 24), Gap: 8},
				Children:     rows,
			}
		}

		return core.View{
			Style:    ui.FillRest,
			Children: []core.Node{summaryBar, list},
		}
	})

	return core.View{
		TestID: "audit-pane",
		Style:  ui.FillRest,
		Children: []core.Node{
			backdrop(e, colors.Background),
			controls,
			body,
		},
	}
}

func auditPaneRuleStrip(cx *core.Scope, byRule map[string]int, active *core.Signal[string], tr locales.Messages) core.Node {
	colors := ui.ColorsOf(cx)
	chips := make([]core.Node, 0, len(auditPaneRuleOrder))
	for _, rule := range auditPaneRuleOrder {
		rule := rule
		count := byRule[rule]
		selected := func() bool { return active.Get() == rule }
		chips = append(chips, base.Button{
			TestID:   "audit-rule-" + rule,
			Selected: selected,
			OnPress: func(core.PressEvent) {
				if active.GetUntracked() == rule {
					active.Set("")
				} else {
					active.Set(rule)
				}
			},
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          6,
				Padding:      core.Symmetric(3, 8),
				CornerRadius: ui.RadiusFull,
				BorderWidth:  1,
				Cursor:       core.CursorPointer,
			},
			StyleFunc: func() core.Style {
				if selected() {
					return core.Style{
						Background:  ui.Mix(colors.Background(), colors.Accent(), 0.14),
						BorderColor: colors.Accent(),
					}
				}
				return core.Style{
					Background:  colors.Surface(),
					BorderColor: colors.Border(),
					Hover:       &core.Style{Background: colors.Hover()},
				}
			},
			Children: []core.Node{
				core.Text{
					Content:   auditPaneRuleLabel(rule, tr),
					Style:     ui.TypeCaption,
					StyleFunc: ui.Colored(colors.Text),
				},
				core.Text{
					Content: strconv.Itoa(count),
					Style:   ui.TypeCaption.Merge(core.Style{FontWeight: ui.Medium, FontVariant: core.FontTabularNums}),
					StyleFunc: func() core.Style {
						if count > 0 {
							return core.Style{Color: colors.Text()}
						}
						return core.Style{Color: colors.Muted()}
					},
				},
			},
		})
	}
	return core.View{
		TestID:   "audit-rule-summary",
		Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6},
		Children: chips,
	}
}

func auditPaneIssueRow(cx *core.Scope, e *Editor, projectRoot string, iss auditIssue, idx int, tr locales.Messages) core.Node {
	colors := ui.ColorsOf(cx)
	variant := ui.BadgeWarn
	if iss.Severity == auditPaneSeverityError {
		variant = ui.BadgeDanger
	}
	var locParts []string
	if iss.File != "" {
		locParts = append(locParts, iss.File)
	}
	if iss.Design != "" {
		locParts = append(locParts, "#"+iss.Design)
	}
	if iss.Element != "" {
		locParts = append(locParts, iss.Element)
	}
	locText := strings.Join(locParts, "  ")

	meta := []core.Node{
		ui.Badge{Text: strings.ToUpper(iss.Severity), Variant: variant},
		ui.Badge{Text: auditPaneRuleLabel(iss.Rule, tr), Variant: ui.BadgeNeutral},
	}
	if locText != "" {
		meta = append(meta, core.Text{
			Content:   locText,
			MaxLines:  1,
			Style:     ui.TypeCode.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}),
			StyleFunc: ui.Colored(colors.Muted),
		})
	}

	content := []core.Node{
		core.View{
			Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 6},
			Children: meta,
		},
		core.Text{
			Content:   iss.Message,
			Style:     ui.TypeBody,
			StyleFunc: ui.Colored(colors.Text),
		},
	}
	if iss.Actual != "" || iss.Expected != "" {
		var details []string
		if iss.Actual != "" {
			details = append(details, iss.Actual)
		}
		if iss.Expected != "" {
			details = append(details, "-> "+iss.Expected)
		}
		content = append(content, core.Text{
			Content:   strings.Join(details, "  "),
			Style:     ui.TypeCaption.Merge(core.Style{FontFamily: ui.Mono}),
			StyleFunc: ui.Colored(colors.Muted),
		})
	}

	return base.Button{
		TestID:  fmt.Sprintf("audit-issue-%d", idx),
		OnPress: func(core.PressEvent) { auditPaneOpenIssue(e, projectRoot, iss) },
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          10,
			Padding:      core.Symmetric(10, 12),
			CornerRadius: ui.RadiusControl,
			BorderWidth:  1,
			Cursor:       core.CursorPointer,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Background:  colors.Surface(),
				BorderColor: colors.Border(),
				Hover:       &core.Style{Background: colors.Hover()},
				Active:      &core.Style{Background: colors.Pressed()},
			}
		},
		Children: []core.Node{
			core.View{
				Style:    core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 4},
				Children: content,
			},
			ui.Icon(lucide.ArrowRight, 14, colors.Muted),
		},
	}
}

func auditPaneEmpty(cx *core.Scope, icon func() *core.SVG, text string, tint func() core.Color, testID string) core.Node {
	return core.View{
		TestID: testID,
		Style: core.Style{
			FlexGrow:       1,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Padding:        core.All(32),
			Gap:            10,
		},
		Children: []core.Node{
			ui.Icon(icon, 28, tint),
			core.Text{
				Content:   text,
				Style:     ui.TypeBody.Merge(core.Style{TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(420)}),
				StyleFunc: ui.Colored(tint),
			},
		},
	}
}
