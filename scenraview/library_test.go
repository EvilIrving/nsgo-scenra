package scenraview

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestParseLibraryManifestValidation(t *testing.T) {
	// Empty manifest is valid.
	m, err := ParseLibraryManifest([]byte(""))
	if err != nil || len(m.Libraries) != 0 {
		t.Fatalf("empty manifest = (%+v, %v), want empty nil err", m, err)
	}

	// Valid manifest with explicit and derived names plus normalized includes.
	valid := `libraries:
  - name: design-kit
    path: ../shared/design-kit
    include: [Components, variables, components, motion]
  - path: /abs/tokens
`
	m, err = ParseLibraryManifest([]byte(valid))
	if err != nil {
		t.Fatalf("valid manifest failed: %v", err)
	}
	if len(m.Libraries) != 2 {
		t.Fatalf("got %d libraries, want 2", len(m.Libraries))
	}
	if m.Libraries[0].Name != "design-kit" {
		t.Fatalf("entry 0 name = %q", m.Libraries[0].Name)
	}
	wantInc := []string{"components", "variables", "motion"}
	if strings.Join(m.Libraries[0].Include, ",") != strings.Join(wantInc, ",") {
		t.Fatalf("entry 0 include = %v, want %v", m.Libraries[0].Include, wantInc)
	}
	if m.Libraries[1].Name != "tokens" || len(m.Libraries[1].Include) != 0 {
		t.Fatalf("entry 1 = %+v, want derived name tokens and empty include", m.Libraries[1])
	}

	invalidCases := map[string]string{
		"unknown field":    "libraries:\n  - name: a\n    path: ./a\n    bogus: true\n",
		"non-mapping root": "- a\n- b\n",
		"empty path":       "libraries:\n  - name: a\n    path: \"  \"\n",
		"duplicate name":   "libraries:\n  - name: dup\n    path: ./a\n  - name: dup\n    path: ./b\n",
		"derived dup name": "libraries:\n  - path: ./shared\n  - path: ../shared\n",
		"bad include kind": "libraries:\n  - name: a\n    path: ./a\n    include: [fonts]\n",
	}
	for label, src := range invalidCases {
		if _, err := ParseLibraryManifest([]byte(src)); err == nil {
			t.Errorf("%s: expected error, got nil", label)
		}
	}
}

func TestLoadLibrariesPrecedenceIncludesAndWarnings(t *testing.T) {
	base := t.TempDir()
	pngData := testPNG(t, 8, 8)
	libA := filepath.Join(base, "lib-a")
	libB := filepath.Join(base, "lib-b")
	appDir := filepath.Join(base, "app")

	writeFiles := func(root string, files map[string]string) {
		t.Helper()
		for rel, content := range files {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	writeFiles(libA, map[string]string{
		"components/btn.scenra":   "component\ntext \"LibA Btn\"\n",
		"components/badge.scenra": "component\ntext \"LibA Badge\"\n",
		"views/shared.scenra":     "design name=\"Shared\"\ntext \"LibA View\"\n",
		"variables.yaml":          "variables:\n  brand: \"#112233\"\n",
		"motion.yaml":             "version: 1\nsprings:\n  snap:\n    stiffness: 320\n    ratio: 0.8\n",
		"locales/en.yaml":         "save: LibASave\nshared_key: FromLibA\n",
		"assets/logo.png":         string(pngData),
		"assets/local.png":        string(pngData),
	})
	writeFiles(libB, map[string]string{
		"components/badge.scenra": "component\ntext \"LibB Badge\"\n",
		"components/chip.scenra":  "component\ntext \"LibB Chip\"\n",
		"variables.yaml":          "variables:\n  brand: \"#abcdef\"\n",
		"locales/en.yaml":         "shared_key: FromLibB\nonly_b: FromLibBOnly\n",
		"assets/icon.png":         string(pngData),
	})
	writeFiles(appDir, map[string]string{
		"home.scenra":           "design name=\"Home\"\ntext \"App\"\n",
		"components/btn.scenra": "component\ntext \"Local Btn\"\n",
		"locales/en.yaml":       "save: LocalSave\n",
		"assets/local.png":      string(pngData),
		LibraryFile: `libraries:
  - name: lib-a
    path: ../lib-a
  - name: lib-b
    path: ` + libB + `
    include: [components, locales]
  - name: missing
    path: ../does-not-exist
  - name: self
    path: .
`,
	})

	parts, pics, docs, warnings := disk.loadLibraries(appDir)

	// Local component "btn" must never be shadowed by lib-a.
	if _, ok := parts["btn"]; ok {
		t.Fatalf("expected local component btn to be excluded from library parts, got %+v", parts["btn"])
	}
	// lib-a wins over lib-b for shared "badge".
	badge, ok := parts["badge"]
	if !ok || len(badge.UI) == 0 || badge.UI[0].Text != "LibA Badge" {
		t.Fatalf("expected badge from lib-a, got ok=%v part=%+v", ok, badge)
	}
	// lib-b contributes "chip".
	chip, ok := parts["chip"]
	if !ok || len(chip.UI) == 0 || chip.UI[0].Text != "LibB Chip" {
		t.Fatalf("expected chip from lib-b, got ok=%v part=%+v", ok, chip)
	}
	// lib-a contributes shared view design.
	if _, ok := docs["shared"]; !ok {
		t.Fatalf("expected design shared from lib-a, got keys %+v", docs)
	}
	// lib-a contributes variables.yaml and motion.yaml.
	if v, ok := pics[flowfile.VariablesFile]; !ok || v.vars == nil {
		t.Fatalf("expected %s from lib-a, got %+v", flowfile.VariablesFile, v)
	}
	if m, ok := pics[flowfile.MotionFile]; !ok || len(m.data) == 0 {
		t.Fatalf("expected %s from lib-a, got %+v", flowfile.MotionFile, m)
	}
	// lib-b's include excludes assets, so assets/icon.png must not appear; local.png must not shadow local.
	if _, ok := pics["assets/logo.png"]; !ok {
		t.Fatalf("expected assets/logo.png from lib-a")
	}
	if _, ok := pics["assets/local.png"]; ok {
		t.Fatalf("expected local assets/local.png not to be overridden by library")
	}
	if _, ok := pics["assets/icon.png"]; ok {
		t.Fatalf("expected lib-b assets/icon.png to be excluded by include filter")
	}
	// Locale merge excludes local "save", prefers lib-a for "shared_key", adds lib-b's "only_b".
	en := pics["locales/en.yaml"]
	if _, hasSave := en.msgs["save"]; hasSave {
		t.Fatalf("expected local locale key save to be excluded, got %+v", en.msgs)
	}
	if en.msgs["shared_key"] != "FromLibA" || en.msgs["only_b"] != "FromLibBOnly" {
		t.Fatalf("unexpected merged locale msgs: %+v", en.msgs)
	}
	// Expect warnings for missing folder and self-reference.
	if len(warnings) < 2 {
		t.Fatalf("expected at least 2 warnings (missing + self), got %v", warnings)
	}
}

func TestLoadLibrariesSymlinkLoopAndBrokenMotionWarning(t *testing.T) {
	base := t.TempDir()
	libDir := filepath.Join(base, "lib")
	appDir := filepath.Join(base, "app")
	if err := os.MkdirAll(filepath.Join(libDir, "components"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "components", "card.scenra"), []byte("component\ntext \"Card\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "motion.yaml"), []byte("not: [valid"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create a symlink alias pointing to the same libDir so duplicate detection runs.
	alias := filepath.Join(base, "lib-alias")
	if err := os.Symlink(libDir, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// Nested .scenra-lib.yaml inside libDir should not cause transitive recursion.
	if err := os.WriteFile(filepath.Join(libDir, LibraryFile), []byte("libraries:\n  - name: back\n    path: ../app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `libraries:
  - name: first
    path: ../lib
  - name: duplicate
    path: ../lib-alias
`
	if err := os.WriteFile(filepath.Join(appDir, LibraryFile), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	parts, pics, _, warnings := disk.loadLibraries(appDir)
	if _, ok := parts["card"]; !ok {
		t.Fatalf("expected card component from first library")
	}
	if _, ok := pics["motion.yaml"]; ok {
		t.Fatalf("expected invalid motion.yaml to be skipped")
	}
	var sawDup, sawMotion bool
	for _, w := range warnings {
		if strings.Contains(w, "duplicates") {
			sawDup = true
		}
		if strings.Contains(w, "invalid motion.yaml") {
			sawMotion = true
		}
	}
	if !sawDup || !sawMotion {
		t.Fatalf("expected duplicate and motion warnings, got %v", warnings)
	}
}

func TestLoadLibrariesFSAndLibrariesJSON(t *testing.T) {
	mem := fstest.MapFS{
		"shared/components/pill.scenra": &fstest.MapFile{Data: []byte("component\ntext \"Pill\"\n")},
		"app/home.scenra":               &fstest.MapFile{Data: []byte("design\ntext \"Home\"\n")},
		"app/" + LibraryFile:            &fstest.MapFile{Data: []byte("libraries:\n  - name: shared\n    path: ../shared\n")},
	}
	tfs := tree{files: mem}
	parts, _, _, warnings := tfs.loadLibraries("app")
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if _, ok := parts["pill"]; !ok {
		t.Fatalf("expected pill component from fs.FS library, got %+v", parts)
	}

	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\ntext \"Home\"\n",
		LibraryFile:   "libraries:\n  - name: broken\n    path: ./missing\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)
	r := runSyncUI(t, app, e.librariesJSON)
	if r.failed {
		t.Fatalf("librariesJSON failed: %s", r.text)
	}
	var resp libListResponse
	if err := json.Unmarshal([]byte(r.text), &resp); err != nil {
		t.Fatalf("invalid librariesJSON: %v\n%s", err, r.text)
	}
	if !resp.Exists || len(resp.Libraries) != 1 || resp.Libraries[0].Name != "broken" || resp.Libraries[0].Loaded {
		t.Fatalf("unexpected librariesJSON response: %+v", resp)
	}
	if len(resp.Warnings) == 0 {
		t.Fatalf("expected warning for missing library in %+v", resp)
	}
}

func TestLoadLibrariesBrokenItemsWarnAndSkip(t *testing.T) {
	base := t.TempDir()
	libDir := filepath.Join(base, "lib")
	appDir := filepath.Join(base, "app")
	writeFiles := func(root string, files map[string]string) {
		t.Helper()
		for rel, content := range files {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeFiles(libDir, map[string]string{
		"components/good.scenra": "component\ntext \"Good\"\n",
		"components/bad.scenra":  "component\ncomponent\n",
		"variables.yaml":         "not_a_section: true\n",
		"locales/en.yaml":        "not: [valid\n",
		"locales/fr.yaml":        "hello: Bonjour\n",
	})
	writeFiles(appDir, map[string]string{
		"home.scenra":     "design\ntext \"Home\"\n",
		"locales/en.yaml": "save: LocalSave\n",
		LibraryFile:       "libraries:\n  - name: lib\n    path: ../lib\n",
	})

	parts, pics, _, reports, warnings, exists := disk.libLoadWithReports(appDir)
	if !exists || len(reports) != 1 || !reports[0].Loaded {
		t.Fatalf("unexpected library reports: exists=%v reports=%+v warnings=%v", exists, reports, warnings)
	}
	if _, ok := parts["good"]; !ok {
		t.Fatalf("expected valid sibling component good to load, got %+v", parts)
	}
	if _, ok := parts["bad"]; ok {
		t.Fatalf("expected broken component bad to be skipped, got %+v", parts["bad"])
	}
	if _, ok := pics[flowfile.VariablesFile]; ok || reports[0].HasVars {
		t.Fatalf("expected invalid %s to be skipped, got asset=%+v report=%+v", flowfile.VariablesFile, pics[flowfile.VariablesFile], reports[0])
	}
	if _, ok := pics["locales/en.yaml"]; ok {
		t.Fatalf("expected invalid locales/en.yaml to be skipped, got %+v", pics["locales/en.yaml"])
	}
	if fr, ok := pics["locales/fr.yaml"]; !ok || fr.msgs["hello"] != "Bonjour" {
		t.Fatalf("expected valid sibling locales/fr.yaml to load, got ok=%v asset=%+v", ok, fr)
	}
	if reports[0].Components != 1 || reports[0].Locales != 1 {
		t.Fatalf("unexpected report counts: %+v", reports[0])
	}
	for _, want := range []string{
		"invalid components/bad.scenra",
		"invalid variables.yaml",
		"invalid locales/en.yaml",
	} {
		found := false
		for _, w := range warnings {
			if strings.Contains(w, `library "lib":`) && strings.Contains(w, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing warning containing %q in %v", want, warnings)
		}
	}
}

func TestLoadLibrariesLaterInvalidVariablesWarns(t *testing.T) {
	base := t.TempDir()
	libA := filepath.Join(base, "lib-a")
	libB := filepath.Join(base, "lib-b")
	appDir := filepath.Join(base, "app")
	writeFiles := func(root string, files map[string]string) {
		t.Helper()
		for rel, content := range files {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeFiles(libA, map[string]string{
		"variables.yaml": "variables:\n  brand: \"#112233\"\n",
	})
	writeFiles(libB, map[string]string{
		"variables.yaml": "not_a_section: true\n",
	})
	writeFiles(appDir, map[string]string{
		"home.scenra": "design\ntext \"Home\"\n",
		LibraryFile: `libraries:
  - name: lib-a
    path: ../lib-a
  - name: lib-b
    path: ../lib-b
`,
	})

	_, pics, _, reports, warnings, exists := disk.libLoadWithReports(appDir)
	if !exists || len(reports) != 2 || !reports[0].HasVars || reports[1].HasVars {
		t.Fatalf("unexpected reports: exists=%v reports=%+v warnings=%v", exists, reports, warnings)
	}
	v, ok := pics[flowfile.VariablesFile]
	if !ok || v.vars == nil || v.err != "" || !v.vars.Has("brand") {
		t.Fatalf("expected valid %s from lib-a to remain intact, got ok=%v asset=%+v", flowfile.VariablesFile, ok, v)
	}
	var sawWarn bool
	for _, w := range warnings {
		if strings.Contains(w, `library "lib-b":`) && strings.Contains(w, "invalid variables.yaml") {
			sawWarn = true
			break
		}
	}
	if !sawWarn {
		t.Fatalf("expected invalid variables.yaml warning for lib-b, got %v", warnings)
	}
}

func TestLoadLibrariesConcurrent(t *testing.T) {
	base := t.TempDir()
	libA := filepath.Join(base, "lib-a")
	libB := filepath.Join(base, "lib-b")
	appDir := filepath.Join(base, "app")
	writeFiles := func(root string, files map[string]string) {
		t.Helper()
		for rel, content := range files {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeFiles(libA, map[string]string{
		"components/alpha.scenra": "component\ntext \"Alpha\"\n",
	})
	writeFiles(libB, map[string]string{
		"components/beta.scenra": "component\ntext \"Beta\"\n",
	})
	writeFiles(appDir, map[string]string{
		"home.scenra": "design\ntext \"Home\"\n",
		LibraryFile: `libraries:
  - name: lib-a
    path: ../lib-a
  - name: lib-b
    path: ../lib-b
`,
	})

	const workers = 16
	const iters = 10
	start := make(chan struct{})
	errCh := make(chan string, workers*iters)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			for i := range iters {
				parts, _, _, warnings := disk.loadLibraries(appDir)
				if len(warnings) != 0 {
					errCh <- fmt.Sprintf("worker %d iter %d: unexpected warnings: %v", id, i, warnings)
					return
				}
				if _, ok := parts["alpha"]; !ok {
					errCh <- fmt.Sprintf("worker %d iter %d: missing alpha component", id, i)
					return
				}
				if _, ok := parts["beta"]; !ok {
					errCh <- fmt.Sprintf("worker %d iter %d: missing beta component", id, i)
					return
				}
			}
		}(w)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
}
