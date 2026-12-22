package scenraview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func openVariablesPage(t *testing.T, app *nsgotest.App, e *Editor, dir string) {
	t.Helper()
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:tab-components", 5*time.Second)
	app.Press("id:tab-components")
	app.WaitFor("id:sidebar-variables", 5*time.Second)
	app.Press("id:sidebar-variables")
}

func TestVarStudioYAMLHelpers(t *testing.T) {
	// Starter YAML parses and resolves cleanly with zero problems.
	starter, err := flowfile.ParseVariables([]byte(starterVariablesYAML))
	if err != nil {
		t.Fatalf("starter ParseVariables: %v", err)
	}
	for _, want := range []string{"brand", "accent", "radius", "gutter"} {
		if !starter.Has(want) {
			t.Fatalf("starter missing --%s", want)
		}
	}
	if probs := starter.Problems(themeColors(core.DefaultTheme(), false)); len(probs) > 0 {
		t.Fatalf("starter problems: %v", probs)
	}

	// Add plain, grouped, and light/dark variables.
	data, err := addVariableYAML([]byte(starterVariablesYAML), "card-pad", "", true, "12px", nil)
	if err != nil {
		t.Fatalf("add plain: %v", err)
	}
	data, err = addVariableYAML(data, "lg", "space", true, "24px", nil)
	if err != nil {
		t.Fatalf("add grouped: %v", err)
	}
	data, err = addVariableYAML(data, "surface", "", false, "", []varCaseEntry{
		{Mode: "light", Expr: "#f8fafc"},
		{Mode: "dark", Expr: "#0f172a"},
	})
	if err != nil {
		t.Fatalf("add split: %v", err)
	}
	parsed, err := flowfile.ParseVariables(data)
	if err != nil {
		t.Fatalf("parse updated: %v", err)
	}
	if !parsed.Has("card-pad") || !parsed.Has("space-lg") || parsed.Group("space-lg") != "space" || !parsed.Has("surface") {
		t.Fatalf("missing expected vars in %s", data)
	}

	// Duplicate name and derived shade names are rejected.
	if _, err := addVariableYAML(data, "radius", "", true, "8px", nil); err == nil {
		t.Fatalf("expected duplicate error for radius")
	}
	if _, err := deleteVariableYAML(data, "accent-500"); err == nil {
		t.Fatalf("expected error deleting shade-derived accent-500")
	}

	// Invalid expressions and non-color appearance mismatches are rejected.
	for _, expr := range []string{"", "calc(1px + )", "var(--nowhere)", "#zzzzzz"} {
		if _, err := addVariableYAML(data, "bad", "", true, expr, nil); err == nil {
			t.Errorf("expected error for invalid expr %q", expr)
		}
	}
	if _, err := addVariableYAML(data, "adaptive-size", "", false, "", []varCaseEntry{
		{Mode: "light", Expr: "12px"},
		{Mode: "dark", Expr: "16px"},
	}); err != nil {
		t.Fatalf("expected non-color light/dark override to succeed, got %v", err)
	}

	// Update existing variables in place and add mode axis/entries.
	data, err = upsertVariableYAML(data, "radius", "", true, "14px", nil)
	if err != nil {
		t.Fatalf("edit radius: %v", err)
	}
	data, err = addModeYAML(data, "brand", "matcha")
	if err != nil {
		t.Fatalf("append mode matcha: %v", err)
	}
	data, err = addModeYAML(data, "density", "comfortable, compact")
	if err != nil {
		t.Fatalf("create density axis: %v", err)
	}
	if _, err := addModeYAML(data, "brand", "coffee"); err == nil {
		t.Fatalf("expected duplicate mode error")
	}
	if _, err := addModeYAML(data, "appearance", "dim"); err == nil {
		t.Fatalf("expected reserved appearance axis error")
	}
	parsed, err = flowfile.ParseVariables(data)
	if err != nil {
		t.Fatalf("parse after modes: %v", err)
	}
	if src, ok := parsed.Source("radius", []string{"light"}); !ok || src != "14px" {
		t.Fatalf("radius = (%q, %v), want 14px", src, ok)
	}
	if _, ok := parsed.AxisOf("matcha"); !ok {
		t.Fatalf("expected mode matcha on brand axis")
	}
	if _, ok := parsed.AxisOf("compact"); !ok {
		t.Fatalf("expected mode compact on density axis")
	}

	// Delete grouped variable prunes empty group mapping.
	data, err = deleteVariableYAML(data, "space-lg")
	if err != nil {
		t.Fatalf("delete space-lg: %v", err)
	}
	if strings.Contains(string(data), "space:") {
		t.Fatalf("expected empty space group pruned:\n%s", data)
	}

	// Locale helpers: tag normalization, canonical sorting, metadata preservation, delete.
	if tag, err := normalizeLocaleTag("pt-br"); err != nil || tag != "pt-BR" {
		t.Fatalf("normalizeLocaleTag(pt-br) = (%q, %v)", tag, err)
	}
	if tag, err := normalizeLocaleTag("zh-Hans"); err != nil || tag != "zh-Hans" {
		t.Fatalf("normalizeLocaleTag(zh-Hans) = (%q, %v)", tag, err)
	}
	if _, err := normalizeLocaleTag("!!!bad"); err == nil {
		t.Fatalf("expected invalid BCP 47 error")
	}

	locSrc := []byte("zeta: Last\nattach:\n  message: Attach\n  description: Button label\n")
	locOut, err := upsertLocaleKeyYAML(locSrc, "alpha", "First")
	if err != nil {
		t.Fatalf("upsert alpha: %v", err)
	}
	if iA, iAt, iZ := strings.Index(string(locOut), "alpha:"), strings.Index(string(locOut), "attach:"), strings.Index(string(locOut), "zeta:"); !(iA < iAt && iAt < iZ) {
		t.Fatalf("keys not sorted canonically:\n%s", locOut)
	}
	locOut, err = upsertLocaleKeyYAML(locOut, "attach", "Add file")
	if err != nil {
		t.Fatalf("update metadata message: %v", err)
	}
	if !strings.Contains(string(locOut), "description: Button label") || !strings.Contains(string(locOut), "message: Add file") {
		t.Fatalf("lost message metadata:\n%s", locOut)
	}
	if _, err := upsertLocaleKeyYAML(locOut, "bad-key", "Nope"); err == nil {
		t.Fatalf("expected invalid key error")
	}
	locOut, changed, err := deleteLocaleKeyYAML(locOut, "zeta")
	if err != nil || !changed {
		t.Fatalf("delete zeta = (%v, %v)", changed, err)
	}
	if strings.Contains(string(locOut), "zeta:") {
		t.Fatalf("zeta still present:\n%s", locOut)
	}
	if _, changed, err := deleteLocaleKeyYAML(locOut, "missingKey"); err != nil || changed {
		t.Fatalf("delete missingKey = (%v, %v)", changed, err)
	}
}

func TestVariablesStudioCreateAddEditDeleteAndModes(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\ntext \"Home\"\n",
	})
	app, e := startEditor(t)
	openVariablesPage(t, app, e, dir)

	// Empty folder offers Create variables.yaml starter button.
	app.WaitFor("id:variables-create", time.Second)
	app.Press("id:variables-create")
	app.WaitFor("id:variables >> id:variable-brand", 5*time.Second)
	app.Find("id:variable-accent")
	app.Find("id:variable-radius")
	app.Find("id:variable-gutter")

	varPath := filepath.Join(dir, flowfile.VariablesFile)
	beforeInvalid, err := os.ReadFile(varPath)
	if err != nil {
		t.Fatalf("read starter variables.yaml: %v", err)
	}

	// Reject invalid variable expression without modifying disk.
	app.Press("id:variables-add-toggle")
	app.WaitFor("id:variables-add-form", time.Second)
	app.Type("id:variables-add-name", "bad")
	app.Type("id:variables-add-expr", "var(--nowhere)")
	app.Press("id:variables-add-save")
	app.WaitFor("id:variables-add-error", time.Second)
	afterInvalid, _ := os.ReadFile(varPath)
	if string(afterInvalid) != string(beforeInvalid) {
		t.Fatalf("disk changed after invalid add:\n%s", afterInvalid)
	}

	// Add a valid grouped variable.
	app.Clear("id:variables-add-name")
	app.Type("id:variables-add-name", "lg")
	app.Type("id:variables-add-group", "space")
	app.Clear("id:variables-add-expr")
	app.Type("id:variables-add-expr", "20px")
	app.Press("id:variables-add-save")
	app.WaitFor("id:variables-group-space", 5*time.Second)
	app.Find("id:variable-space-lg-light >> text:20px")

	// Add a split Light / Dark variable.
	app.Press("id:variables-add-toggle")
	app.WaitFor("id:variables-add-form", time.Second)
	app.Press("id:variables-add-kind >> text:Light / Dark")
	app.WaitFor("id:variables-add-light", time.Second)
	app.Type("id:variables-add-name", "surface")
	app.Type("id:variables-add-light", "#f8fafc")
	app.Type("id:variables-add-dark", "#0f172a")
	app.Press("id:variables-add-save")
	app.WaitFor("id:variable-surface-light-swatch", 5*time.Second)
	if got := app.Find("id:variable-surface-dark-swatch").Style.Background; got != core.RGB(0x0f172a) {
		t.Fatalf("surface dark swatch = %v, want #0f172a", got)
	}

	// Inline edit rejects invalid expression without overwriting disk, then saves valid value.
	app.Press("id:variable-edit-radius")
	app.WaitFor("id:variable-edit-expr", time.Second)
	snapshot, _ := os.ReadFile(varPath)
	app.Clear("id:variable-edit-expr")
	app.Type("id:variable-edit-expr", "calc(1px + )")
	app.Press("id:variable-edit-save")
	app.WaitFor("id:variable-edit-error", time.Second)
	if cur, _ := os.ReadFile(varPath); string(cur) != string(snapshot) {
		t.Fatalf("disk changed after invalid inline edit:\n%s", cur)
	}
	app.Clear("id:variable-edit-expr")
	app.Type("id:variable-edit-expr", "14px")
	app.Press("id:variable-edit-save")
	app.WaitFor("id:variable-radius-light >> text:14px", 5*time.Second)

	// Append a mode to the existing brand axis.
	app.Press("id:variables-mode-add-toggle")
	app.WaitFor("id:variables-mode-form", time.Second)
	app.Type("id:variables-mode-axis-input", "brand")
	app.Type("id:variables-mode-names-input", "matcha")
	app.Press("id:variables-mode-save")
	app.WaitFor("id:variables-axis-brand >> text:matcha", 5*time.Second)

	// Delete a variable via inline confirmation.
	app.Press("id:variable-delete-radius")
	app.WaitFor("id:variable-delete-confirm-radius", time.Second)
	app.Press("id:variable-delete-confirm-radius")
	app.WaitForGone("id:variable-radius", 5*time.Second)
	finalYAML, _ := os.ReadFile(varPath)
	if strings.Contains(string(finalYAML), "radius:") {
		t.Fatalf("radius still present on disk:\n%s", finalYAML)
	}
}

func TestVariablesStudioLocalesWorkflow(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":          "design\ntext key=hi\n",
		"locales/en.yaml":      "hi: Hello\nbye: Bye\n",
		"locales/zh-Hans.yaml": "hi: 你好\n",
	})
	app, e := startEditor(t)
	openVariablesPage(t, app, e, dir)

	app.WaitFor("id:variables-studio-tabs", time.Second)
	app.Press("id:variables-studio-tabs >> text:Locales")
	app.WaitFor("id:locales >> id:locale-row-hi", 5*time.Second)
	app.Find("id:locale-missing-zh-Hans-bye")

	// Search filters rows by key or value.
	app.Type("id:locales-search", "bye")
	app.WaitForGone("id:locale-row-hi", time.Second)
	app.Find("id:locale-row-bye")
	app.Clear("id:locales-search")
	app.WaitFor("id:locale-row-hi", time.Second)

	// Missing-only toggle keeps only rows with missing translations.
	app.Press("id:locales-missing-only")
	app.WaitForGone("id:locale-row-hi", time.Second)
	app.Find("id:locale-row-bye")
	app.Press("id:locales-missing-only")
	app.WaitFor("id:locale-row-hi", time.Second)

	// Inline edit fills missing translation and keeps sorted YAML keys.
	app.Press("id:locale-cell-zh-Hans-bye")
	app.WaitFor("id:locale-edit-input", time.Second)
	app.Type("id:locale-edit-input", "再见")
	app.Press("id:locale-edit-save")
	app.WaitFor("id:locale-cell-zh-Hans-bye >> text:再见", 5*time.Second)
	app.WaitForGone("id:locale-missing-zh-Hans-bye", time.Second)
	zhDisk, _ := os.ReadFile(filepath.Join(dir, "locales", "zh-Hans.yaml"))
	if iBye, iHi := strings.Index(string(zhDisk), "bye:"), strings.Index(string(zhDisk), "hi:"); !(iBye >= 0 && iHi > iBye) {
		t.Fatalf("zh-Hans.yaml keys not sorted:\n%s", zhDisk)
	}

	// Add a new language catalog.
	app.Press("id:locales-add-lang-toggle")
	app.WaitFor("id:locales-add-lang-form", time.Second)
	app.Type("id:locale-add-lang-input", "ja")
	app.Press("id:locale-add-lang-save")
	app.WaitFor("id:locale-missing-ja-hi", 5*time.Second)
	if _, err := os.Stat(filepath.Join(dir, "locales", "ja.yaml")); err != nil {
		t.Fatalf("expected locales/ja.yaml to be created: %v", err)
	}

	// Add a key across all local catalogs.
	app.Press("id:locales-add-key-toggle")
	app.WaitFor("id:locales-add-key-form", time.Second)
	app.Type("id:locale-add-key-input", "welcome")
	app.Type("id:locale-add-value-input", "Welcome")
	app.Press("id:locale-add-key-save")
	app.WaitFor("id:locale-row-welcome", 5*time.Second)
	for _, lang := range []string{"en", "zh-Hans", "ja"} {
		raw, err := os.ReadFile(filepath.Join(dir, "locales", lang+".yaml"))
		if err != nil || !strings.Contains(string(raw), "welcome: Welcome") {
			t.Fatalf("%s missing welcome key:\n%s (err=%v)", lang, raw, err)
		}
	}

	// Delete the added key across local catalogs.
	app.Press("id:locale-delete-welcome")
	app.WaitFor("id:locale-delete-confirm-welcome", time.Second)
	app.Press("id:locale-delete-confirm-welcome")
	app.WaitForGone("id:locale-row-welcome", 5*time.Second)
	enDisk, _ := os.ReadFile(filepath.Join(dir, "locales", "en.yaml"))
	if strings.Contains(string(enDisk), "welcome:") {
		t.Fatalf("welcome still in en.yaml:\n%s", enDisk)
	}
}

func TestVariablesStudioInheritedFilesAndBrokenRecovery(t *testing.T) {
	parentVars := "variables:\n  brand: \"#d97706\"\n"
	parentEn := "hello: Hello\n"
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":        "design\ntext \"Parent\"\n",
		"variables.yaml":     parentVars,
		"locales/en.yaml":    parentEn,
		"mobile/home.scenra": "design\ntext \"Child\"\n",
	})
	mobile := filepath.Join(dir, "mobile")
	app, e := startEditor(t)
	openVariablesPage(t, app, e, mobile)

	// Inherited variables.yaml shows explicit notice and copies locally without changing parent.
	app.WaitFor("id:variables-inherited", 5*time.Second)
	app.Press("id:variables-copy-local")
	app.WaitUntil(5*time.Second, func() bool {
		_, err := os.Stat(filepath.Join(mobile, flowfile.VariablesFile))
		return err == nil
	})
	app.WaitForGone("id:variables-inherited", 5*time.Second)
	if got, _ := os.ReadFile(filepath.Join(dir, flowfile.VariablesFile)); string(got) != parentVars {
		t.Fatalf("parent variables.yaml changed: %s", got)
	}

	// Inherited locale catalog shows Inherited badge and copies locally without changing parent.
	app.Press("id:variables-studio-tabs >> text:Locales")
	app.WaitFor("id:locale-inherited-en", 5*time.Second)
	app.Press("id:locale-copy-en")
	app.WaitUntil(5*time.Second, func() bool {
		_, err := os.Stat(filepath.Join(mobile, "locales", "en.yaml"))
		return err == nil
	})
	app.WaitForGone("id:locale-inherited-en", 5*time.Second)
	if got, _ := os.ReadFile(filepath.Join(dir, "locales", "en.yaml")); string(got) != parentEn {
		t.Fatalf("parent locales/en.yaml changed: %s", got)
	}

	// Broken variables.yaml keeps existing problemPane recovery UX while Locales stays usable.
	brokenDir := folderOfFiles(t, map[string]string{
		"home.scenra":     "design\ntext \"Broken\"\n",
		"variables.yaml":  "colors: {}\n",
		"locales/en.yaml": "ok: OK\n",
	})
	openVariablesPage(t, app, e, brokenDir)
	app.WaitFor("id:variables-broken", 5*time.Second)
	app.Press("id:variables-studio-tabs >> text:Locales")
	app.WaitFor("id:locales >> id:locale-row-ok", 5*time.Second)
}
