package scenraview

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckTellsTheProblemsWithoutAnEditor(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":            "design\nbox\n  text \"Go\" tap=\"open nowhere\" class=\"text-glow\"\n  use card\n  image src=\"assets/logo.png\"\nend\n",
		"settings.scenra":        "design\nbox\n  text \"Back\" tap=\"open gone\"\nend\n",
		"flows/broken.scenra":    "flow\nnode a \"A\nnode b\n",
		"views/old/stray.scenra": "design\ntext \"Stray\"\n",
		"components/tab.scenra":  "component\ntext \"Tab\" note=\"Make it larger\"\n",
	})
	all, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`home.scenra: tap "open nowhere": there is no design nowhere`,
		`settings.scenra: tap "open gone"`,
		"flows/broken.scenra: line ",
		"- views/old/stray.scenra\n",
		`home.scenra: use "card": there is no components/card.scenra`,
		`home.scenra: src "assets/logo.png": there is no assets/logo.png`,
		"home.scenra: text-glow",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in:\n%s", want, all)
		}
	}
	// What the user sees in an editor is not told.
	if strings.Contains(all, "Make it larger") || strings.Contains(all, "The user") {
		t.Errorf("the check tells of the editor:\n%s", all)
	}
	// A file tells only its own problems, its project's files counting.
	one, err := Check(filepath.Join(dir, "settings.scenra"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(one, `settings.scenra: tap "open gone"`) || strings.Contains(one, "home.scenra") || strings.Contains(one, "broken") {
		t.Errorf("the file's check:\n%s", one)
	}
	clean, err := Check(filepath.Join(dir, "components", "tab.scenra"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(clean, "components/tab.scenra of the project in "+dir) || !strings.HasSuffix(clean, "No problems found.\n") {
		t.Errorf("the component's check:\n%s", clean)
	}
	// A folder without a project of its own checks its design folder's.
	repo := folderOfFiles(t, map[string]string{"design/home.scenra": "design\ntext \"Home\"\n"})
	if got, err := Check(repo); err != nil || !strings.Contains(got, "project is in "+filepath.Join(repo, "design")) || !strings.HasSuffix(got, "No problems found.\n") {
		t.Errorf("the repository's check: %v\n%s", err, got)
	}
	if _, err := Check(filepath.Join(dir, "missing.scenra")); err == nil {
		t.Error("a missing file checked")
	}
}

func TestCheckValidatesProjectConfigYAML(t *testing.T) {
	validDir := folderOfFiles(t, map[string]string{
		"home.scenra":      "design\ntext \"Home\"\n",
		"motion.yaml":      "version: 1\nsprings:\n  snap:\n    stiffness: 200\n    ratio: 1\n",
		".scenra-map.yaml": "components:\n  btn:\n    swiftui:\n      symbol: PrimaryButton\n",
		".scenra-lib.yaml": "libraries:\n  - name: core\n    path: ../core\n    include: [components, variables]\n",
	})
	got, found, err := Checked(validDir)
	if err != nil {
		t.Fatal(err)
	}
	if found || !strings.HasSuffix(got, "No problems found.\n") {
		t.Fatalf("expected valid project config to pass, found=%v:\n%s", found, got)
	}

	cases := []struct {
		name      string
		file      string
		content   string
		wantError string
	}{
		{
			name:      "broken motion.yaml",
			file:      "motion.yaml",
			content:   "version: 1\nsprings:\n  snap:\n    stiffness: -1\n",
			wantError: "stiffness must be positive",
		},
		{
			name:      "broken .scenra-map.yaml",
			file:      ".scenra-map.yaml",
			content:   "unknown_field: 1\n",
			wantError: "unknown_field",
		},
		{
			name:      "broken .scenra-lib.yaml",
			file:      ".scenra-lib.yaml",
			content:   "libraries:\n  - name: core\n    path: ../core\n    include: [bogus]\n",
			wantError: "invalid include kind",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := folderOfFiles(t, map[string]string{
				"home.scenra": "design\ntext \"Home\"\n",
				tc.file:       tc.content,
			})
			report, found, err := Checked(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !found {
				t.Fatalf("expected problems=true for %s:\n%s", tc.file, report)
			}
			if !strings.Contains(report, tc.file) || !strings.Contains(report, tc.wantError) {
				t.Fatalf("expected %q and %q in report:\n%s", tc.file, tc.wantError, report)
			}
		})
	}

	// Broken config YAML is still caught when a folder has no .scenra files yet.
	emptyWithBadMotion := folderOfFiles(t, map[string]string{
		"motion.yaml": "version: 1\nsprings:\n  snap:\n    stiffness: -1\n",
	})
	report, found, err := Checked(emptyWithBadMotion)
	if err != nil {
		t.Fatal(err)
	}
	if !found || !strings.Contains(report, "motion.yaml") || !strings.Contains(report, "stiffness must be positive") {
		t.Fatalf("expected empty folder with broken motion.yaml to fail, found=%v:\n%s", found, report)
	}
}
