package scenraview

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestAuditPaneHelpers(t *testing.T) {
	if n, ok := auditPaneParseBudget(""); !ok || n != 0 {
		t.Fatalf("empty budget = (%d, %v), want (0, true)", n, ok)
	}
	if n, ok := auditPaneParseBudget(" 491520 "); !ok || n != 491520 {
		t.Fatalf("valid budget = (%d, %v), want (491520, true)", n, ok)
	}
	if _, ok := auditPaneParseBudget("-1"); ok {
		t.Fatal("negative budget should fail")
	}
	if _, ok := auditPaneParseBudget("abc"); ok {
		t.Fatal("non-numeric budget should fail")
	}

	issues := []auditIssue{
		{Severity: "error", Rule: "contrast-aa", Message: "low contrast"},
		{Severity: "warning", Rule: "touch-target", Message: "small tap"},
		{Severity: "warning", Rule: "dark-mode", Message: "fixed white"},
		{Severity: "error", Rule: "unknown-class", Message: "bad class"},
	}
	errs, warns, byRule := auditPaneCounts(issues)
	if errs != 2 || warns != 2 || byRule["contrast-aa"] != 1 || byRule["dark-mode"] != 1 {
		t.Fatalf("unexpected counts: errs=%d warns=%d byRule=%v", errs, warns, byRule)
	}
	if got := auditPaneFilterIssues(issues, auditPaneSeverityError, ""); len(got) != 2 {
		t.Fatalf("error filter len = %d, want 2", len(got))
	}
	if got := auditPaneFilterIssues(issues, auditPaneSeverityWarn, "touch-target"); len(got) != 1 || got[0].Rule != "touch-target" {
		t.Fatalf("warn+rule filter = %+v, want touch-target", got)
	}
}

func TestAuditPaneRefreshFiltersAndNavigation(t *testing.T) {
	bigPNG := testPNG(t, 48, 48)
	dir := folderOfFiles(t, map[string]string{
		"assets/big.png": string(bigPNG),
		"alpha.scenra": `design name="Alpha" device=phone width=390 height=500
box class="bg-white p-4 gap-2"
  text "Dim" class="text-zinc-300"
  box class="w-[24px] h-[24px] bg-primary" tap="open beta"
  end
  image "Big" src="assets/big.png" class="w-16 h-16"
end
`,
		"beta.scenra": `design name="Beta" device=phone
text "Clean" class="text-foreground"
`,
	})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		return core.View{
			Style:    core.Style{Width: core.Pt(960), Height: core.Pt(700)},
			Children: []core.Node{auditPane(cx, e)},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(960, 700))

	openPath(t, app, e, filepath.Join(dir, "beta.scenra"))
	app.WaitFor("id:audit-pane >> id:audit-rule-summary", 5*time.Second)

	// Lower budget to 16 bytes and refresh so asset-budget triggers on alpha.scenra.
	app.Clear("id:audit-budget-input")
	app.Type("id:audit-budget-input", "16")
	app.Press("id:audit-refresh")
	app.WaitFor("id:audit-rule-asset-budget >> text:1", 5*time.Second)

	// Filter to Warning only and then by asset-budget rule.
	app.Press("id:audit-severity-warning")
	app.Settle()
	app.Press("id:audit-rule-asset-budget")
	app.WaitFor("id:audit-issue-0", 5*time.Second)
	row := app.Find("id:audit-issue-0")
	if row == nil {
		t.Fatal("expected filtered asset-budget issue row")
	}

	// Clicking the issue opens alpha.scenra and clears any page overlay.
	app.Press("id:audit-issue-0")
	app.Settle()
	var openedPath string
	app.Post(func() { openedPath = e.Path() })
	app.Settle()
	if !strings.HasSuffix(openedPath, "alpha.scenra") {
		t.Fatalf("clicking issue opened %q, want alpha.scenra", openedPath)
	}

	// Switch rule filter off, switch to Error, and click an element issue to select it.
	app.Press("id:audit-rule-asset-budget")
	app.Press("id:audit-severity-error")
	app.WaitFor("id:audit-issue-0", 5*time.Second)
	app.Press("id:audit-issue-0")
	app.Settle()

	var selEl string
	app.Post(func() { selEl = e.shown().element.GetUntracked() })
	app.Settle()
	if selEl == "" {
		t.Fatal("expected clicking error issue to select offending element")
	}

	// Switching scope to Current File checks only the opened file (alpha.scenra).
	app.Press("id:audit-scope-file")
	app.WaitFor("id:audit-pane >> text:1 file checked", 5*time.Second)

	// Invalid budget shows validation error without crashing.
	app.Clear("id:audit-budget-input")
	app.Type("id:audit-budget-input", "nope")
	app.Press("id:audit-refresh")
	app.WaitFor("id:audit-error", 5*time.Second)
}
