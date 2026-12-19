package scenraview

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// nestedProjects is a project whose mobile folder is a project of its
// own, drawing the components, messages and pictures it lacks from it.
func nestedProjects(t *testing.T) string {
	return folderOfFiles(t, map[string]string{
		"home.scenra":              "design\nuse button\n",
		"components/button.scenra": "component\ntext key=go\n",
		"locales/en.yaml":          "go: Go\nhi: Hello\n",
		"assets/logo.png":          "logo",
		"mobile/x.scenra":          "design\nuse button\ntext key=hi\ntext key=own\nimage src=\"assets/logo.png\"\n",
		"mobile/locales/en.yaml":   "own: Own\n",
	})
}

func TestNestedProjectsDrawWhatTheyLackFromTheirParent(t *testing.T) {
	dir := nestedProjects(t)
	files, parts, pics, _, _, nested := scan(dir, nil)
	if !slices.Equal(nested, []string{"mobile"}) || slices.ContainsFunc(files, func(en entry) bool { return strings.HasPrefix(en.path, "mobile/") }) {
		t.Fatalf("files %v, nested %v", files, nested)
	}
	if _, ok := pics["locales/en.yaml"]; !ok {
		t.Fatalf("pics %v", pics)
	}
	mobile := filepath.Join(dir, "mobile")
	_, parts, pics, _, _, _ = scan(mobile, nil)
	if parts["button"].Path != "../components/button.scenra" {
		t.Fatalf("parts %v", parts)
	}
	if msgs := pics.messages("en"); msgs["own"] != "Own" || msgs["hi"] != "Hello" {
		t.Fatalf("messages %v", msgs)
	}
	if string(pics["assets/logo.png"].bytes()) != "logo" {
		t.Fatalf("pics %v", pics)
	}
	for _, path := range []string{dir, mobile, filepath.Join(mobile, "x.scenra")} {
		got, err := Check(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, "No problems found.") {
			t.Errorf("%s:\n%s", path, got)
		}
	}
	if got, _ := Check(dir); !strings.Contains(got, "Projects nested in it") || !strings.Contains(got, ": mobile.") {
		t.Errorf("the parent does not tell of the nested project:\n%s", got)
	}
	if got, _ := Check(mobile); !strings.Contains(got, "nested in the project in "+dir) {
		t.Errorf("the nested project does not tell of its parent:\n%s", got)
	}
}

func TestTheProjectsOwnFoldersHoldNoProject(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":                "design\ntext \"Home\"\n",
		"components/nested/x.scenra": "component\ntext \"Stray\"\n",
	})
	if got, _ := Check(dir); !strings.Contains(got, "- components/nested/x.scenra\n") || strings.Contains(got, "Projects nested") {
		t.Errorf("a stray component is not told:\n%s", got)
	}
}

func TestTheSidebarSwitchesToANestedProject(t *testing.T) {
	dir := nestedProjects(t)
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Go", 5*time.Second)
	app.WaitFor("id:tab-screens-mobile", time.Second)
	// Both platforms are phones, so the tabs go by their folders.
	app.Find("id:sidebar-tabs >> label:mobile")
	if e.inside(filepath.Join(dir, "mobile", "x.scenra")) {
		t.Fatal("a file of the nested project is in its parent's")
	}
	if !e.Contains(filepath.Join(dir, "mobile", "x.scenra")) {
		t.Fatal("the editor does not hold the nested project's file")
	}
	app.Press("id:tab-screens-mobile")
	app.WaitUntil(5*time.Second, func() bool { return e.root.GetUntracked() == filepath.Join(dir, "mobile") })
	// The assistant still works in the folder opened.
	if e.folder.GetUntracked() != dir || e.project.GetUntracked() != "mobile" {
		t.Fatalf("folder %s, project %q", e.folder.GetUntracked(), e.project.GetUntracked())
	}
	app.WaitFor("id:files >> label:x", 5*time.Second)
	if app.Exists("id:files >> label:home") {
		t.Fatal("the sidebar still lists the parent's files")
	}
	app.Press("id:files >> label:x")
	// The parent's component draws, saying the nested project's messages
	// and the parent's.
	app.WaitFor("design >> text:Go", 5*time.Second)
	app.Find("design >> text:Hello")
	app.Find("design >> text:Own")
	// Switching back shows the file the folder's own project showed.
	app.Press("id:tab-screens")
	app.WaitUntil(5*time.Second, func() bool { return e.root.GetUntracked() == dir })
	app.WaitUntil(5*time.Second, func() bool { return e.shown().path == filepath.Join(dir, "home.scenra") })
	// Opening a file of the nested project switches to it.
	if err := e.OpenPath(filepath.Join(dir, "mobile", "x.scenra")); err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(5*time.Second, func() bool {
		return e.project.GetUntracked() == "mobile" && e.shown().path == filepath.Join(dir, "mobile", "x.scenra")
	})
}

func TestProjectsListsNestedProjectsDeep(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":                "design\n",
		"mobile/x.scenra":            "design\n",
		"mobile/watch/w.scenra":      "design\n",
		"mobile/components/c.scenra": "component\ntext \"C\"\n",
		"components/nested/x.scenra": "component\ntext \"Stray\"\n",
		"node_modules/pkg/y.scenra":  "design\n",
	})
	if got := projectsIn(dir); !slices.Equal(got, []string{"mobile", "mobile/watch"}) {
		t.Fatalf("projects %v", got)
	}
	if sub, ok := projectHolding(dir, filepath.Join(dir, "mobile", "watch", "w.scenra")); !ok || sub != "mobile/watch" {
		t.Fatalf("holding %q %v", sub, ok)
	}
}

// platforms is a folder whose own project only shares its components and
// views with the screens of its desktop and mobile projects.
func platforms(t *testing.T) string {
	return folderOfFiles(t, map[string]string{
		"components/button.scenra": "component\ntext \"Go\"\n",
		"views/settings.scenra":    "design in=\"main#content\"\ntext \"Settings page\"\n",
		"desktop/main.scenra":      "design device=desktop\nbox class=\"flex-col\"\n  box outlet=content\n    text \"Welcome\"\n  end\n  box tap=\"open settings\"\n    use button\n  end\nend\n",
		"mobile/home.scenra":       "design\nuse button\n",
	})
}

func TestNestedProjectsShareTheViewsOfTheirParent(t *testing.T) {
	dir := platforms(t)
	_, _, _, _, docs, nested := scan(dir, nil)
	if _, ok := docs["main"]; !ok || !slices.Equal(nested, []string{"desktop", "mobile"}) {
		t.Fatalf("the parent does not see the screens its views fill: %v %v", slices.Collect(maps.Keys(docs)), nested)
	}
	_, parts, _, _, docs, _ := scan(filepath.Join(dir, "desktop"), nil)
	if _, ok := docs["settings"]; !ok || parts["settings"].Path != "../views/settings.scenra" {
		t.Fatalf("desktop does not share the views: %v", parts)
	}
	for _, path := range []string{dir, filepath.Join(dir, "desktop"), filepath.Join(dir, "views", "settings.scenra")} {
		if got, _ := Check(path); !strings.Contains(got, "No problems found.") {
			t.Errorf("%s:\n%s", path, got)
		}
	}
}

func TestANestedProjectIsToldToMoveWhatItShares(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"components/button.scenra":     "component\ntext \"Go\"\n",
		"mobile/home.scenra":           "design\nuse bar\n",
		"mobile/components/bar.scenra": "component\ntext \"Bar\"\n",
	})
	if got, _ := Check(filepath.Join(dir, "mobile")); !strings.Contains(got, "keeps only its screens at its top: move its components into those at the top of "+dir) {
		t.Errorf("the nested project is not told to move its components:\n%s", got)
	}
}

func TestAFolderThatOnlySharesOpensOnItsScreens(t *testing.T) {
	dir := platforms(t)
	app, e := startEditor(t)
	if err := e.OpenPath(dir); err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(5*time.Second, func() bool { return e.project.GetUntracked() == "desktop" })
	// The platforms go by their devices, and the shared kinds by theirs.
	tr := locales.For(e.cx)
	for _, label := range []string{tr.DesktopScreens(), tr.PhoneScreens(), tr.Views(), tr.Components()} {
		app.WaitFor("id:sidebar-tabs >> label:"+label, 5*time.Second)
	}
	app.WaitFor("id:files >> label:main", 5*time.Second)
	app.Press("id:files >> label:main")
	app.WaitFor("design >> text:Welcome", 5*time.Second)
	// A shared view fills the screen's outlet.
	app.Press("design >> text:Go")
	app.WaitFor("design >> text:Settings page", 5*time.Second)
	// The components list as files, and the views too.
	app.Press("id:tab-components")
	app.WaitFor("id:files >> label:button", 5*time.Second)
	app.Press("id:tab-views")
	app.WaitFor("id:files >> label:settings", 5*time.Second)
	if app.Exists("id:files >> label:button") {
		t.Fatal("the views tab lists the components")
	}
	// Choosing the view draws it in its host, a screen of desktop.
	app.Press("id:files >> label:settings")
	app.WaitFor("design >> text:Settings page", 5*time.Second)
	// Going back to desktop shows the screen it showed.
	app.Press("id:tab-screens-desktop")
	app.WaitUntil(5*time.Second, func() bool { return e.shown().path == filepath.Join(dir, "desktop", "main.scenra") })
}
