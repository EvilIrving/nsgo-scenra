package scenraview

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// checkout is a repository holding a project in app, whose mobile folder
// is a project nested in it, beside files no scan of them reads.
func checkout(t *testing.T) string {
	return folderOfFiles(t, map[string]string{
		"README.md":                    "readme",
		"other/y.scenra":               "design\ntext \"Other\"\n",
		"app/home.scenra":              "design\nuse button\n",
		"app/flows/start.scenra":       "flow\n",
		"app/components/button.scenra": "component\ntext key=go\n",
		"app/locales/en.yaml":          "go: Go\nhi: Hello\n",
		"app/assets/logo.png":          "logo",
		"app/notes.txt":                "notes",
		"app/node_modules/x.scenra":    "design\n",
		"app/mobile/x.scenra":          "design\nuse button\ntext key=hi\ntext key=own\nimage src=\"assets/logo.png\"\n",
		"app/mobile/locales/en.yaml":   "own: Own\n",
		"app/mobile/tablet/t.scenra":   "design\n",
	})
}

func TestProjectFilesReadWhatAStillOfTheFileReads(t *testing.T) {
	root := checkout(t)
	files, err := ProjectFiles(root, "app/mobile/x.scenra")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"app/assets/logo.png", "app/components/button.scenra", "app/home.scenra", "app/locales/en.yaml",
		"app/mobile/locales/en.yaml", "app/mobile/tablet/t.scenra", "app/mobile/x.scenra",
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	given := fstest.MapFS{}
	for p, data := range files {
		given[p] = &fstest.MapFile{Data: data}
	}
	_, parts, pics, _, docs, nested := tree{files: given}.scan("app/mobile", nil)
	_, diskParts, diskPics, _, diskDocs, diskNested := scan(filepath.Join(root, "app", "mobile"), nil)
	if !maps.EqualFunc(parts, diskParts, func(a, b flowfile.Part) bool { return a.Path == b.Path && len(a.UI) == len(b.UI) }) {
		t.Errorf("parts %v, from the folder %v", parts, diskParts)
	}
	if !maps.EqualFunc(pics, diskPics, func(a, b asset) bool {
		return string(a.bytes()) == string(b.bytes()) && maps.Equal(a.msgs, b.msgs) && a.err == b.err && len(a.lent) == len(b.lent)
	}) {
		t.Errorf("pics %v, from the folder %v", pics, diskPics)
	}
	if !slices.Equal(slices.Sorted(maps.Keys(docs)), slices.Sorted(maps.Keys(diskDocs))) || !slices.Equal(nested, diskNested) {
		t.Errorf("designs %v and nested %v, from the folder %v and %v", docs, nested, diskDocs, diskNested)
	}
	if _, err := ProjectFiles(root, "../x.scenra"); err == nil {
		t.Error("a path outside root reads")
	}
}

func TestStillDrawsAProjectFromGivenFiles(t *testing.T) {
	root := checkout(t)
	files, err := ProjectFiles(root, "app/mobile/x.scenra")
	if err != nil {
		t.Fatal(err)
	}
	given := fstest.MapFS{}
	for p, data := range files {
		given[p] = &fstest.MapFile{Data: data}
	}
	source := string(files["app/mobile/x.scenra"])
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		// The project is no folder of the disk, so only the files draw it.
		return core.View{Children: []core.Node{
			Still{Source: source, Project: "app/mobile", Files: given, TestID: "given"},
			Still{Source: source, Project: filepath.Join(root, "app", "mobile"), TestID: "disk"},
		}}
	})
	for _, id := range []string{"given", "disk"} {
		for _, text := range []string{"Go", "Hello", "Own"} {
			app.WaitFor("id:"+id+" >> text:"+text, 5*time.Second)
		}
	}
	if g, d := app.Find("id:given").Frame.Size, app.Find("id:disk").Frame.Size; g != d {
		t.Fatalf("drawn from files at %v, from the folder at %v", g, d)
	}
}
