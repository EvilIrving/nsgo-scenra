package scenraview

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

// The storage keys of the folder and file the test app keeps open.
const (
	keyFolder = "editor.folder"
	keyFile   = "editor.file"
)

// folderOfFiles writes files, by their paths with slashes, in a new
// folder.
func folderOfFiles(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// writeFlow writes a Scenra file named name in a new folder.
func writeFlow(t *testing.T, name, text string) string {
	return filepath.Join(folderOfFiles(t, map[string]string{name: text}), name)
}

// openPath opens the folder or file at path in e.
func openPath(t *testing.T, app *nsgotest.App, e *Editor, path string) {
	t.Helper()
	var prevFolder, newFolder string
	var before int
	app.Post(func() {
		prevFolder = e.folder.GetUntracked()
		e.mu.Lock()
		before = e.scans
		e.mu.Unlock()
		if err := e.OpenPath(path); err != nil {
			t.Error(err)
		}
		newFolder = e.folder.GetUntracked()
	})
	app.Settle()
	if newFolder != "" && newFolder != prevFolder {
		app.WaitUntil(5*time.Second, func() bool {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.scans > before
		})
	}
	// What can be tapped glows a moment, which a step would otherwise
	// wait out with the clock.
	app.Advance(2 * time.Second)
}

// startEditor starts an app of the Window, whose assistant's agent is
// driver, and returns its editor.
func startEditor(t *testing.T, opts ...nsgotest.Option) (*nsgotest.App, *Editor) {
	app, e, _ := startAssistant(t, opts...)
	return app, e
}

// shownName is the name the header gives the file shown.
func shownName(app *nsgotest.App) string { return app.Find("id:header >> id:file-name").Text }

// openComponent opens the component named name of the folder dir, as
// making it or an agent's turn does.
func openComponent(t *testing.T, app *nsgotest.App, e *Editor, dir, name string) {
	t.Helper()
	app.Post(func() { e.open(filepath.Join(dir, "components", filepath.FromSlash(name)+".scenra")) })
	app.WaitFor("id:design", time.Second)
}

// fileNames are the names of the sidebar's files, in order.
func fileNames(app *nsgotest.App) []string {
	var names []string
	for _, v := range app.Query("id:files >> id:file") {
		names = append(names, v.Props.Label)
	}
	return names
}

func TestShowsTheFolderInGroups(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"plan.scenra":             "flow\nnode a \"Research\" note=\"Read the docs\"\na -> b\n",
		"home.scenra":             "design\ntext \"Welcome\"\n",
		"broken.scenra":           "box\n",
		"cart.scenra":             "design name=\"Shop/Shopping cart\"\ntext \"Cart\"\n",
		"flows/cart.scenra":       "flow name=\"Shop/Pay\"\nnode a \"Pay\"\n",
		"deep.scenra":             "design name=\"A/B/Deep\"\n",
		"screens/old.scenra":      "design\n",
		".hidden/secret.scenra":   "flow\n",
		"node_modules/pkg.scenra": "flow\n",
		"notes.txt":               "design\n",
		"empty/nothing-here.md":   "",
	})
	app, e := startEditor(t)
	app.Find("id:sidebar-open-folder")
	openPath(t, app, e, dir)
	app.WaitFor("id:files >> label:plan", time.Second)
	if got := app.Find("id:header >> id:folder-name").Text; got != filepath.Base(dir) {
		t.Fatalf("the header names the folder %q", got)
	}
	if got := fileNames(app); !slices.Equal(got, []string{"A/B/Deep", "broken", "home", "plan", "Shopping cart"}) {
		t.Fatalf("the sidebar lists %v", got)
	}
	// A name's group holds a design, while flows list in a tab of their
	// own, grouped by their names too.
	app.Find("id:group-Shop >> label:Shopping cart")
	app.Press("id:tab-flows")
	app.WaitFor("id:group-Shop >> label:Pay", time.Second)
	app.Press("id:tab-screens")
	app.WaitFor("id:files >> label:plan", time.Second)
	// Files in folders are not the project's: a folder holding Scenra
	// files is a project of its own, which the sidebar's tabs switch to.
	for _, name := range []string{"old", "secret", "pkg", "notes", "empty", "cart"} {
		if app.Exists("id:files >> label:" + name) {
			t.Errorf("the sidebar shows %s", name)
		}
	}
	app.Find("id:tab-screens-screens")
	// Choosing a file shows it in place of the one shown.
	app.Press("id:files >> label:plan")
	app.WaitFor("flow >> label:Research", time.Second)
	app.Find("flow >> text:Read the docs")
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome", time.Second)
	if got := shownName(app); got != "home" {
		t.Fatalf("the header names %q", got)
	}
	// A file that names itself shows by that name.
	app.Press("id:files >> label:Shopping cart")
	app.WaitFor("design >> text:Cart", time.Second)
	if got := shownName(app); got != "Shop/Shopping cart" {
		t.Fatalf("the header names %q", got)
	}
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome", time.Second)
	// A file another program makes shows in the sidebar.
	os.WriteFile(filepath.Join(dir, "later.scenra"), []byte("flow\n"), 0o644)
	app.WaitFor("id:files >> label:later", 5*time.Second)

	// The folder and the file shown open again at the next start.
	stored, _ := app.Storage().GetItem(keyFile)
	if stored != filepath.Join(dir, "home.scenra") {
		t.Fatalf("kept %q", stored)
	}
	again, _ := startEditor(t, nsgotest.Storage(map[string]string{keyFolder: dir, keyFile: stored}))
	again.Find("design >> text:Welcome")
	again.WaitFor("id:files >> label:plan", time.Second)
}

func TestOpeningAFileOpensItsFolder(t *testing.T) {
	one := folderOfFiles(t, map[string]string{"a.scenra": "flow\nnode a \"First\"\n"})
	other := writeFlow(t, "b.scenra", "flow\nnode b \"Second\"\n")
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(one, "a.scenra"))
	app.WaitFor("flow >> label:First", time.Second)
	if got := core.Untracked(e.cx, e.Folder); got != one {
		t.Fatalf("folder %q, want %q", got, one)
	}
	openPath(t, app, e, other)
	app.WaitFor("flow >> label:Second", time.Second)
	if got := shownName(app); got != "b" || core.Untracked(e.cx, e.Folder) != filepath.Dir(other) {
		t.Fatalf("%s shown in %s", got, core.Untracked(e.cx, e.Folder))
	}
	app.WaitFor("id:files >> label:b", time.Second)
	if app.Exists("id:files >> label:a") {
		t.Fatal("the tree still shows the other folder")
	}
}

func TestAFolderWithoutAProjectOpensItsDesignFolder(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"main.go":                      "package main\n",
		"design/home.scenra":           "design\ntext \"Welcome\"\n",
		"design/settings.scenra":       "design\ntext \"Settings\"\n",
		"design/flows/start.scenra":    "flow\nnode a \"Start\"\n",
		"design/components/tab.scenra": "component\ntext \"Tab\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)
	app.WaitFor("id:files >> label:home", time.Second)
	if got := fileNames(app); !slices.Equal(got, []string{"home", "settings"}) {
		t.Fatalf("the sidebar lists %v", got)
	}
	if got := core.Untracked(e.cx, e.Folder); got != dir {
		t.Fatalf("folder %q, want %q", got, dir)
	}
	if got := app.Find("id:header >> id:folder-name").Text; got != filepath.Base(dir) {
		t.Fatalf("the header names the folder %q", got)
	}
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome", time.Second)
	if got := e.rel(e.cur().path); got != "home.scenra" {
		t.Fatalf("shows %q", got)
	}
	// Agents hear where the files are.
	if got := core.Untracked(e.cx, e.viewOf); !strings.Contains(got, "in "+filepath.Join(dir, "design")) {
		t.Fatalf("the view tells %q", got)
	}

	// A folder with a project of its own keeps it.
	os.WriteFile(filepath.Join(dir, "top.scenra"), []byte("flow\n"), 0o644)
	app.WaitFor("id:files >> label:top", 5*time.Second)
	if app.Exists("id:files >> label:settings") {
		t.Fatal("the sidebar still lists the design folder")
	}
}

func TestDesignSelectsWhatThePointerIsOver(t *testing.T) {
	shop := writeFlow(t, "shop.scenra", "design\n"+
		"box class=\"flex-1 gap-4 p-6\"\n"+
		"  text \"Welcome\" class=\"text-2xl\"\n"+
		"  box class=\"flex-row gap-2 p-2\"\n"+
		"    icon mail class=\"size-5\"\n"+
		"    text \"Mail\"\n"+
		"  end\n"+
		"end\n")
	app, e := startEditor(t)
	openPath(t, app, e, shop)
	app.WaitFor("design >> text:Mail", time.Second)
	// The design fits the pane scaled down, which the layer over it
	// undoes: the pointer is where the camera drew each element.
	if zoom := e.designCanvas.state.Zoom(); zoom >= 1 {
		t.Fatalf("the design shows unscaled at %v", zoom)
	}
	at := func(path string) core.Point {
		v := app.Find("id:element-0/" + path)
		x, y := v.Frame.Size.Width/2, v.Frame.Size.Height/2
		for ; v.Props.TestID != "design"; v = v.Parent {
			x, y = x+v.Frame.Origin.X, y+v.Frame.Origin.Y
		}
		return e.designCanvas.state.ToView(core.Point{X: x, Y: y})
	}
	app.HoverAt("id:design-camera-pointer", at("0.1.0"))
	app.WaitFor("id:design-hovered", time.Second)
	app.PressAt("id:design-camera-pointer", at("0.1.0"))
	if got := e.cur().element.GetUntracked(); got != "0/0.1.0" {
		t.Fatalf("pressing the icon selected %q", got)
	}
	app.WaitFor("id:design-selected", time.Second)
	app.HoverAt("id:design-camera-pointer", at("0.0"))
	app.PressAt("id:design-camera-pointer", at("0.0"))
	if got := e.cur().element.GetUntracked(); got != "0/0.0" {
		t.Fatalf("pressing the title selected %q", got)
	}
	app.HoverOut()
	if app.Exists("id:design-hovered") {
		t.Fatal("the outline stayed after the pointer left")
	}
	app.PressAt("id:design-camera-pointer", core.Point{X: 4, Y: 4})
	if got := e.cur().element.GetUntracked(); got != "" {
		t.Fatalf("pressing around the design left %q selected", got)
	}
}

func TestHidingThePanelsLeavesTheWindowToTheWorkspace(t *testing.T) {
	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "home.scenra", "design\nview\n"))
	app.WaitFor("id:files >> label:home", time.Second)
	waitComposer(app)
	width := app.Find("id:header").Frame.Size.Width
	app.Post(e.TogglePanels)
	app.Settle()
	if app.Exists("id:files") || app.Exists("id:inspector") || app.Exists("id:composer") {
		t.Fatal("the hidden panels still show")
	}
	if got := app.Find("id:header").Frame.Size.Width; got != 1280 {
		t.Fatalf("the header is %v wide, from %v", got, width)
	}
}

func TestAFlowOpensFromTheFlowsGroupAlone(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"checkout.scenra":       "design\n",
		"flows/checkout.scenra": "flow\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "checkout.scenra"))
	// A flow named as a design is still a workflow of its own, opened
	// only from the Flows tab.
	app.Press("id:tab-flows")
	app.WaitFor("id:files >> label:checkout", time.Second)
	app.Press("id:files >> label:checkout")
	app.Settle()
	if got := e.rel(e.cur().path); got != "flows/checkout.scenra" {
		t.Fatalf("the Flows group opened %q", got)
	}

	// Saving writes the file the document came from.
	app.Post(func() {
		d := e.shown()
		f := d.doc.GetUntracked()
		f.Flows[0].Direction = flowfile.Right
		d.change(f, "")
	})
	app.Settle()
	app.Post(e.Save)
	app.Settle()
	if data, _ := os.ReadFile(filepath.Join(dir, "flows", "checkout.scenra")); string(data) != "flow direction=right\n" {
		t.Fatalf("the file was not saved:\n%s", data)
	}
}

func TestADesignShapesItsFrame(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design a\ntext \"Plain\"\n\ndesign b class=\"bg-[#ff0000] rounded-none border-0\"\ntext \"Red\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Red", 5*time.Second)
	plain, red := app.Find("id:frame-0").Style, app.Find("id:frame-1").Style
	if plain.BorderWidth != 1 || plain.CornerRadius != 44 || plain.Background == red.Background {
		t.Fatalf("the plain frame is %+v", plain)
	}
	if red.BorderWidth != 0 || red.CornerRadius != 0 || red.Background != core.RGB(0xff0000) {
		t.Fatalf("the red frame is %+v", red)
	}
}

func TestDesignsDrawLiquidGlass(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": `design
box class="rounded-full bg-white/60 backdrop-blur-lg" glass=regular
  text "Regular"
end
box class="rounded-full" glass="clear interactive"
  text "Clear"
end
use pill
use pill variant=flat
`,
		"components/pill.scenra": `component
box class="rounded-full px-4 py-2" glass=regular
  text "Pill"
end
variant flat glass=none
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Regular", 5*time.Second)

	reg := app.Find("id:element-0/0").Style
	if reg.Glass != core.GlassRegular || reg.GlassInteractive {
		t.Fatalf("regular box glass = %v interactive=%v, want GlassRegular/false", reg.Glass, reg.GlassInteractive)
	}
	if len(reg.Effects.BackdropFilters) == 0 {
		t.Fatalf("regular box lost backdrop-blur fallback: %+v", reg.Effects.BackdropFilters)
	}

	clr := app.Find("id:element-0/1").Style
	if clr.Glass != core.GlassClear || !clr.GlassInteractive {
		t.Fatalf("clear box glass = %v interactive=%v, want GlassClear/true", clr.Glass, clr.GlassInteractive)
	}

	pill := app.Find("id:element-0/2").Style
	if pill.Glass != core.GlassRegular {
		t.Fatalf("pill use glass = %v, want GlassRegular", pill.Glass)
	}

	flat := app.Find("id:element-0/3").Style
	if flat.Glass != core.GlassNone {
		t.Fatalf("flat pill use glass = %v, want GlassNone", flat.Glass)
	}
}

func TestDesignsDrawTheComponentsTheyUse(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":                "design\nbox class=\"flex-1\"\n  text \"Welcome\"\n  use tab-bar class=\"mt-auto\"\n  use gone\nend\n",
		"components/tab-bar.scenra":  "component width=fill\nbox class=\"flex-row\"\n  use nav-item\n  text \"Orders\"\nend\n",
		"components/nav-item.scenra": "component\ntext \"Home tab\"\n",
		"components/loop.scenra":     "component\nuse loop\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Home tab", 5*time.Second)
	app.Find("id:element-0/0.1 >> text:Orders")
	// A component's elements select the use drawing them.
	app.Press("design >> text:Orders")
	if got := e.cur().element.GetUntracked(); got != "0/0.1" {
		t.Fatalf("pressing inside the component selected %q", got)
	}
	// Editing a component redraws the designs using it.
	os.WriteFile(filepath.Join(dir, "components", "nav-item.scenra"), []byte("component\ntext \"Menu tab\"\n"), 0o644)
	app.WaitFor("design >> text:Menu tab", 5*time.Second)
	// A component opens on its own, at its device's width when it fills
	// the width, and else as large as it needs.
	openComponent(t, app, e, dir, "tab-bar")
	app.WaitFor("design >> text:Orders", time.Second)
	if w := app.Find("id:component-0").Frame.Size.Width; w != 390 {
		t.Fatalf("the component is %v wide", w)
	}
	if b := app.Find("id:component-0 >> id:component-outline").Style.BorderWidth; b != 1 {
		t.Fatalf("the outline is %v wide", b)
	}
	// The outline hides while the user hides them.
	app.Post(e.ToggleOutlines)
	app.Settle()
	if b := app.Find("id:component-0 >> id:component-outline").Style.BorderWidth; b != 0 {
		t.Fatalf("the hidden outline is %v wide", b)
	}
	app.Post(e.ToggleOutlines)
	openComponent(t, app, e, dir, "nav-item")
	app.WaitFor("design >> text:Menu tab", time.Second)
	if w, text := app.Find("id:component-0").Frame.Size.Width, app.Find("id:element-0/0").Frame.Size.Width; w != text {
		t.Fatalf("the component is %v wide around a text %v wide", w, text)
	}
	openComponent(t, app, e, dir, "loop")
	app.WaitFor("id:element-0/0", time.Second)
}

func TestDesignsDrawOtherDesignsAsComponents(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":             "design\nbox class=\"flex-1\"\n  use order-list title=\"Recent orders\"\n  use banner\n  use card\nend\n",
		"banner.scenra":           "design\ntext \"Top banner\"\n",
		"card.scenra":             "design\ntext \"Card design\"\n",
		"views/order-list.scenra": "design in=\"home#content\"\nbox class=\"gap-2\"\n  text \"Orders\" name=title\nend\n",
		"components/card.scenra":  "component\ntext \"Card component\"\n",
	})
	_, parts, _, _, _, _ := scan(dir, nil)
	if parts["order-list"].Path != "views/order-list.scenra" || parts["card"].Path != "components/card.scenra" {
		t.Fatalf("parts %v", parts)
	}
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	// Views and designs at the top draw where they are used, changed by
	// their names as components are, and a component wins over a design
	// of its name.
	app.WaitFor("design >> text:Recent orders", 5*time.Second)
	app.Find("design >> text:Top banner")
	app.Find("design >> text:Card component")
	if app.Exists("design >> text:Card design") {
		t.Fatal("a design drew in place of the component of its name")
	}
}

func TestImagesShowThePicturesOfTheAssetsFolder(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":            "design\nimage \"Latte\" src=\"assets/latte.png\"\nimage \"Gone\" src=\"assets/gone.png\"\nuse card pic.src=\"./assets/cups/mocha.png\"\n",
		"components/card.scenra": "component\nimage \"Cup\" name=pic\n",
		"assets/latte.png":       "latte",
		"assets/cups/mocha.png":  "mocha",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	picture := func(sel string) string { return string(app.Find(sel).Image.Source.Data) }
	app.WaitUntil(5*time.Second, func() bool { return picture("id:element-0/0") == "latte" })
	if got := picture("id:element-0/2"); got != "mocha" {
		t.Fatalf("the use shows %q", got)
	}
	if app.Find("id:element-0/1").Image.Source.Data != nil {
		t.Fatal("a missing picture shows")
	}
	// Changing a picture redraws the designs showing it.
	os.WriteFile(filepath.Join(dir, "assets", "latte.png"), []byte("latte art"), 0o644)
	app.WaitUntil(5*time.Second, func() bool { return picture("id:element-0/0") == "latte art" })
}

func TestAUseDrawsAsTheElementAtTheTopOfItsComponent(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\nbox class=\"flex-1 items-center\"\n  use composer class=\"w-full max-w-2xl\"\n  box class=\"h-10 w-full max-w-2xl\"\n  end\n" +
			"  use pair class=\"w-full\"\nend\n",
		"components/composer.scenra": "component\nbox class=\"h-10 w-20 flex-row\"\n  text \"Ask\"\nend\n",
		"components/pair.scenra":     "component\ntext \"One\"\ntext \"Two\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:element-0/0.0 >> text:Ask", 5*time.Second)
	// The use's classes go to the component's box, winning over its own,
	// so it lays out as the box written in its place.
	if use, box := app.Find("id:element-0/0.0").Frame, app.Find("id:element-0/0.1").Frame; use.Size != box.Size || use.Origin.X != box.Origin.X {
		t.Fatalf("the use lays out at %v, the box at %v", use, box)
	}
	// A component of several elements is held by a box of the use's
	// classes.
	if w := app.Find("id:element-0/0.2").Frame.Size.Width; w != app.Find("id:element-0/0.1").Frame.Size.Width {
		t.Fatalf("the box holding the pair is %v wide", w)
	}
	// Its elements still select the use, outlined where it is.
	app.Press("design >> text:Ask")
	if got := e.cur().element.GetUntracked(); got != "0/0.0" {
		t.Fatalf("pressing inside the component selected %q", got)
	}
	app.Settle()
	use, mark := app.Find("id:element-0/0.0").Frame, app.Find("id:design-selected").Frame
	if !outlines(e, mark, use) {
		t.Fatalf("the use is at %v, its outline at %v", use, mark)
	}
	// A use is outlined in the component color, the design's own
	// elements in the accent.
	if got := app.Find("id:design-selected").Style.BorderColor; got != componentColor {
		t.Fatalf("the use's outline is %v", got)
	}
	app.PressAt("id:design-camera-pointer", core.Point{X: 4, Y: 4})
	app.Post(func() { e.shown().element.Set("0/0.1") })
	app.Settle()
	if got := app.Find("id:design-selected").Style.BorderColor; got == componentColor {
		t.Fatal("the box is outlined as a use")
	}
	// Double-clicking the use opens its component's file.
	app.DoublePress("design >> text:Ask")
	app.Settle()
	if got := e.shown().path; got != filepath.Join(dir, "components", "composer.scenra") {
		t.Fatalf("double-clicking the use showed %s", got)
	}
	// So does double-clicking it where the camera draws it.
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:element-0/0.0 >> text:Ask", time.Second)
	v := app.Find("id:element-0/0.0")
	x, y := v.Frame.Size.Width/2, v.Frame.Size.Height/2
	for ; v.Props.TestID != "design"; v = v.Parent {
		x, y = x+v.Frame.Origin.X, y+v.Frame.Origin.Y
	}
	at := e.designCanvas.state.ToView(core.Point{X: x, Y: y})
	app.PressAt("id:design-camera-pointer", at)
	if got := e.shown().path; got != filepath.Join(dir, "home.scenra") {
		t.Fatalf("clicking the use once showed %s", got)
	}
	app.PressAt("id:design-camera-pointer", at)
	app.Settle()
	if got := e.shown().path; got != filepath.Join(dir, "components", "composer.scenra") {
		t.Fatalf("double-clicking the use on the canvas showed %s", got)
	}
}

func TestAUseChangesTheNamedElementsOfItsComponent(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"menu.scenra": "design\nbox class=\"flex-1\"\n" +
			"  use item title=Latte price=\"$4.20\" price.class=\"text-rose-600\" row.tap=\"open detail\"\n" +
			"  use item title=\"Cold brew\" badge/label=Hot nope=x\n" +
			"end\n",
		"detail.scenra":           "design\ntext \"Detail\" tap=close\n",
		"components/item.scenra":  "component\nbox name=row class=\"flex-row\"\n  text Title name=title\n  text \"$0\" name=price\n  use badge name=badge\nend\n",
		"components/badge.scenra": "component\ntext New name=label\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "menu.scenra"))
	app.WaitFor("id:element-0/0.0 >> text:Latte", 5*time.Second)
	app.Find("id:element-0/0.0 >> text:$4.20")
	app.Find("id:element-0/0.0 >> text:New")
	app.Find("id:element-0/0.1 >> text:Cold brew")
	app.Find("id:element-0/0.1 >> text:$0")
	app.Find("id:element-0/0.1 >> text:Hot")
	// A tap a use gives its component plays.
	app.Press("design >> text:Latte")
	app.WaitFor("design >> text:Detail", time.Second)
	app.Press("design >> text:Detail")
	app.WaitFor("design >> text:Cold brew", time.Second)
	// What a use changes that is not there, the agent hears of.
	view := ""
	app.Post(func() { view = e.viewOf() })
	app.Settle()
	if !strings.Contains(view, `menu.scenra: use "item": nope="x" names nothing: no element of components/item.scenra has name=nope`) {
		t.Fatalf("the view tells nothing of the override of no element:\n%s", view)
	}
}

func TestAUseFillsTheSlotsOfItsComponent(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\n" +
			"use card class=\"m-4\"\n  fill header\n    text \"Latte\"\n  end\n" +
			"  fill\n    use pill\n      fill\n        text \"Hot\"\n      end\n    end\n  end\n  fill footer\n  end\nend\n" +
			"use card\n",
		"components/card.scenra":  "component\nbox class=\"gap-2\"\n  slot header\n    text \"Untitled\"\n  end\n  use frame\n    fill\n      slot\n      end\n    end\n  end\nend\n",
		"components/frame.scenra": "component\nbox class=\"p-2\"\n  slot\n  end\nend\n",
		"components/pill.scenra":  "component\nslot class=\"rounded-full\"\nend\n",
		"components/c.scenra":     "component\nuse d\n",
		"components/d.scenra":     "component\nuse pill\n  fill\n    use c\n  end\nend\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:element-0/0 >> text:Latte", 5*time.Second)
	app.Find("id:element-0/0 >> text:Hot")
	app.Find("id:element-0/1 >> text:Untitled")
	// What a fill holds is the design's: it selects itself and is
	// outlined where its slot draws it.
	app.Press("design >> text:Hot")
	if got := e.cur().element.GetUntracked(); got != "0/0.1.0.0.0" {
		t.Fatalf("pressing what the fill holds selected %q", got)
	}
	app.Settle()
	text, mark := app.Find("id:element-0/0.1.0.0.0").Frame, app.Find("id:design-selected").Frame
	if !outlines(e, mark, text) {
		t.Fatalf("the text is at %v, its outline at %v", text, mark)
	}
	app.Press("design >> text:Untitled")
	if got := e.cur().element.GetUntracked(); got != "0/1" {
		t.Fatalf("pressing what the slot holds selected %q", got)
	}
	// Fills of no slot and loops through fills, the agent hears of.
	view := ""
	app.Post(func() { view = e.viewOf() })
	app.Settle()
	for _, want := range []string{
		`home.scenra: use "card": the fill of slot footer fills nothing, as components/card.scenra has no such slot; it has slot header, the default slot`,
		`components/c.scenra: use "d": components use each other in a loop, c uses d uses c`,
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the view tells nothing of %q:\n%s", want, view)
		}
	}
	// A component in a loop still opens, and its own file shows its slots.
	openComponent(t, app, e, dir, "c")
	app.WaitFor("id:element-0/0", time.Second)
	openComponent(t, app, e, dir, "card")
	app.WaitFor("id:element-0/0.0 >> text:Untitled", time.Second)
	app.Find("id:element-0/0.1:0.0")
}

func TestADesignIsDrawnAtTheSizeItSets(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"wide.scenra": "design width=1440 height=900\ntext \"Wide\"\n"})
	app, e := startEditor(t)
	openPath(t, app, e, dir)
	app.Press("id:files >> label:wide")
	app.WaitFor("design >> text:Wide", time.Second)
	if size := app.Find("id:design").Frame.Size; size.Width != 1440 || size.Height != 900 {
		t.Fatalf("the design is %v", size)
	}
	// An agent resizing the file redraws it at its new size.
	os.WriteFile(filepath.Join(dir, "wide.scenra"), []byte("design width=600 height=400\ntext \"Wide\"\n"), 0o644)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:design").Frame.Size.Width == 600 })
}

func TestTheSidebarListsEachKindInATab(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"sign-in.scenra": "design\n", "flows/sign-in.scenra": "flow name=\"Sign in\"\n", "flows/about.scenra": "flow\n",
		"about.scenra": "design\n", "components/card.scenra": "component name=\"Cards/Card\"\n", "views/general.scenra": "design name=\"Settings/General\" in=\"about#content\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)
	app.WaitFor("id:files >> label:sign-in", time.Second)
	if got := fileNames(app); !slices.Equal(got, []string{"about", "sign-in"}) {
		t.Fatalf("the screens tab lists %v", got)
	}
	var keys []string
	for _, v := range app.Query("id:sidebar-tabs >> role:tab") {
		keys = append(keys, v.Props.TestID)
	}
	if !slices.Equal(keys, []string{"tab-screens", "tab-flows", "tab-views", "tab-components"}) {
		t.Fatalf("the tabs are %v", keys)
	}
	// A view opens from its tab, under the group its name gives it.
	app.Press("id:tab-views")
	app.Press("id:group-Settings >> label:General")
	app.Settle()
	if got := e.rel(e.cur().path); got != "views/general.scenra" {
		t.Fatalf("the views tab opened %q", got)
	}
	// A component opens as a file of its own.
	app.Press("id:tab-components")
	app.Press("id:group-Cards >> label:Card")
	app.Settle()
	if got := e.rel(e.cur().path); got != "components/card.scenra" {
		t.Fatalf("the components tab opened %q", got)
	}
	app.Press("id:tab-flows")
	app.WaitFor("id:files >> label:Sign in", time.Second)
	// A screen opened shows its tab.
	if err := e.OpenPath(filepath.Join(dir, "about.scenra")); err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(time.Second, func() bool { return e.tab.GetUntracked() == screensTab("") })
}

func TestTheSidebarSpacesItsGroupsEvenly(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"pay.scenra": "design name=\"Shop/Pay\"\n", "settings.scenra": "design name=\"Me/Settings\"\n", "home.scenra": "design\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, dir)
	app.WaitFor("id:group-Shop", time.Second)
	top, me, shop := app.Find("id:files-top").Bounds(), app.Find("id:group-Me").Bounds(), app.Find("id:group-Shop").Bounds()
	after := func(a, b core.Bounds) core.Points { return b.Origin.Y - a.Origin.Y - a.Size.Height }
	if gap, between := after(top, me), after(me, shop); gap != between {
		t.Fatalf("the ungrouped designs sit %v above the groups, which sit %v apart", gap, between)
	}
}

func TestTheSidebarScrollsItsFiles(t *testing.T) {
	files := map[string]string{}
	for i := range 60 {
		files["screen-"+strconv.Itoa(10+i)+".scenra"] = "design\n"
	}
	app, e := startEditor(t)
	openPath(t, app, e, folderOfFiles(t, files))
	app.WaitFor("id:files >> label:screen-69", time.Second)
	app.Scroll("id:files", 400)
}

func TestShowingAnotherFileSavesTheOneShown(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"plan.scenra": "flow\nnode a \"Research\"\n", "home.scenra": "design\ntext \"Welcome\"\n"})
	other := writeFlow(t, "other.scenra", "flow\n")
	plan := filepath.Join(dir, "plan.scenra")
	app, e := startEditor(t, nsgotest.PendingAlerts())
	relabel := func(label string) {
		app.Post(func() {
			d := e.shown()
			f := d.doc.GetUntracked().Clone()
			f.Flows[0].Nodes[0].Label = label
			d.change(f, "")
		})
		app.Settle()
		app.Find("id:file-edited")
	}
	saved := func(label string) {
		t.Helper()
		if data, _ := os.ReadFile(plan); !strings.Contains(string(data), label) {
			t.Fatalf("the file was not saved:\n%s", data)
		}
		if len(app.Alerts()) != 0 {
			t.Fatalf("leaving the file asked: %+v", app.Alerts())
		}
	}

	// Choosing another file saves the one shown.
	openPath(t, app, e, plan)
	relabel("Edited plan")
	app.WaitFor("id:files >> label:home", time.Second)
	app.Press("id:files >> label:home")
	app.WaitFor("design >> text:Welcome", time.Second)
	saved("Edited plan")

	// So does opening another folder.
	app.Press("id:files >> label:plan")
	app.WaitFor("flow >> label:Edited plan", time.Second)
	relabel("Moved on")
	openPath(t, app, e, other)
	saved("Moved on")
	if got := shownName(app); got != "other" {
		t.Fatalf("the header names %q", got)
	}
}

func must(name string, ok bool) string {
	if !ok {
		return ""
	}
	return name
}

func TestEveryIconNameDraws(t *testing.T) {
	for _, name := range append(slices.Clone(flowfile.CommonIcons), "home", "edit", "alert-circle", "bar-chart-2") {
		if lucideIcons[must(flowfile.IconName(name))] == nil {
			t.Errorf("no icon %q", name)
		}
	}
	for name := range lucideIcons {
		if _, ok := flowfile.IconName(name); !ok {
			t.Errorf("Scenra files refuse icon %q", name)
		}
	}
}

func TestATabBarMarksTheScreenShown(t *testing.T) {
	item := func(name string) string {
		return "  box name=" + name + " class=\"group\"\n    text \"" + name + " tab\" class=\"text-zinc-400 group-selected:text-amber-600\"\n  end\n"
	}
	bar := "use tab-bar menu.tap=\"open menu\" orders.tap=\"open orders\"\n"
	dir := folderOfFiles(t, map[string]string{
		"menu.scenra":               "design\n" + bar,
		"orders.scenra":             "design\n" + bar,
		"components/tab-bar.scenra": "component\nbox class=\"flex-row\"\n" + item("menu") + item("orders") + "end\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "menu.scenra"))
	app.WaitFor("design >> text:orders tab", 5*time.Second)
	if menu, orders := app.Find("design >> text:menu tab").TextStyle.Color, app.Find("design >> text:orders tab").TextStyle.Color; menu == orders {
		t.Fatalf("the tab of the screen shown is %v as the others", menu)
	}
}

func TestTapsAUseGivesShowThePanelsOfItsDesign(t *testing.T) {
	item := func(name string) string {
		return "  box name=" + name + "\n    text \"" + name + " item\"\n  end\n"
	}
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\nbox class=\"flex-row\"\n" +
			"  use nav inbox.tap=\"tab inbox\" archive.tap=\"tab archive\"\n" +
			"  box panel=inbox\n    text \"No new mail\"\n  end\n" +
			"  box panel=archive\n    text \"Nothing archived\"\n  end\n" +
			"end\n",
		"components/nav.scenra": "component\nbox\n" + item("inbox") + item("archive") + "end\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:No new mail", 5*time.Second)
	selected := func(id string) bool { return app.Find("id:" + id).Props.Selected }
	if !selected("element-0/0.0:0.0") || selected("element-0/0.0:0.1") {
		t.Fatal("the item of the first panel is not the selected one")
	}
	app.Press("design >> text:archive item")
	app.WaitFor("design >> text:Nothing archived", time.Second)
	app.WaitForGone("design >> text:No new mail", time.Second)
	if !selected("element-0/0.0:0.1") || selected("element-0/0.0:0.0") {
		t.Fatal("the item of the panel shown is not the selected one")
	}
}

func TestExamplesDrawEveryClassAndDrawing(t *testing.T) {
	files, parts, _, _, _, _ := scan("../examples/coffee-shop", nil)
	for _, en := range files {
		f, _ := readFile(filepath.Join("../examples/coffee-shop", en.path))
		self, _ := flowfile.ComponentName(en.path)
		for _, s := range f.Screens {
			if p := componentProblems(s, self, parts); len(p) > 0 {
				t.Errorf("%s: %v", en.path, p)
			}
		}
	}
	top, _, _, _, _, nested := scan("../examples", nil)
	if len(top) == 0 || !slices.Equal(nested, []string{"coffee-shop"}) {
		t.Fatalf("examples %v, nested %v", top, nested)
	}
	var paths []string
	for _, en := range top {
		paths = append(paths, filepath.Join("../examples", en.path))
	}
	for _, en := range files {
		paths = append(paths, filepath.Join("../examples/coffee-shop", en.path))
	}
	for _, path := range paths {
		f, err := readFile(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for _, s := range f.Screens {
			if unknown := unknownClasses(s, nil); len(unknown) > 0 {
				t.Errorf("%s: classes that draw nothing: %v", path, unknown)
			}
		}
		var walk func(els []flowfile.Element)
		walk = func(els []flowfile.Element) {
			for _, el := range els {
				if el.Kind == "svg" {
					if _, err := core.ParseSVG([]byte(el.Text)); err != nil {
						t.Errorf("%s: %v", path, err)
					}
				}
				walk(el.Children)
			}
		}
		for _, s := range f.Screens {
			walk(s.UI)
		}
	}
}

func TestAnotherAppShowsOneFile(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": "design\ntext \"Welcome\"\n", "browse.scenra": "flow\nnode a \"Browse\"\n"})
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		if err := e.OpenPath(filepath.Join(dir, "home.scenra")); err != nil {
			t.Error(err)
		}
		return core.View{Style: ui.FillRest.Merge(core.Style{Direction: core.Row}), Children: []core.Node{Sidebar{e}, Workspace{e}}}
	}, nsgotest.Size(1000, 700))
	app.Find("design >> text:Welcome")
	app.WaitFor("id:files >> label:browse", time.Second)
	app.Press("id:files >> label:browse")
	app.WaitFor("flow >> label:Browse", time.Second)
	if app.Exists("id:header") || app.Exists("id:composer") {
		t.Fatal("the views shown brought the header or the assistant")
	}
	if _, ok := app.Storage().GetItem(keyFolder); ok {
		t.Fatal("an editor that remembers nothing kept its folder")
	}
}

func TestDesignsPlayTheirTaps(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\nbox class=\"flex-1\"\n" +
			"  box class=\"flex-row\"\n" +
			"    box tap=\"tab active\"\n      text \"Active tab\"\n    end\n" +
			"    box tap=\"tab past\"\n      text \"Past tab\"\n    end\n" +
			"  end\n" +
			"  box panel=active\n    text \"Brewing now\"\n  end\n" +
			"  box panel=past\n    text \"Yesterday\" tap=close\n  end\n" +
			"  box tap=\"open order-detail\"\n    text \"Open detail\"\n  end\n" +
			"  text \"Nowhere\" tap=\"open gone\"\n" +
			"  use tab-bar\n" +
			"end\n",
		"order-detail.scenra":       "design\nbox class=\"flex-1\"\n  text \"Back\" tap=close\n  use tab-bar\nend\n",
		"components/tab-bar.scenra": "component\nbox class=\"flex-row\"\n  box tap=\"open home\"\n    text \"Home item\"\n  end\nend\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Brewing now", 5*time.Second)
	// The first panel shows, and a tab shows its own in its place, and
	// the box whose tap shows what shows is selected.
	if app.Exists("design >> text:Yesterday") {
		t.Fatal("a second panel shows")
	}
	// What can be tapped is marked, in the components used too, and the
	// toolbar shows it again.
	marked := func(want ...string) {
		t.Helper()
		var got []string
		for _, v := range app.Find("id:design-taps").Children {
			got = append(got, strings.TrimPrefix(v.Props.TestID, "design-tap-"))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("marked %v, want %v", got, want)
		}
	}
	marked("0/0.0.0", "0/0.0.1", "0/0.3", "0/0.4", "0/0.5:0.0")
	app.Press("id:design-show-taps")
	selected := func(id string) bool { return app.Find("id:" + id).Props.Selected }
	if !selected("element-0/0.0.0") || selected("element-0/0.0.1") {
		t.Fatal("the first tab is not the selected one")
	}
	app.Press("design >> text:Past tab")
	app.WaitFor("design >> text:Yesterday", time.Second)
	app.WaitForGone("design >> text:Brewing now", time.Second)
	marked("0/0.0.0", "0/0.0.1", "0/0.2.0", "0/0.3", "0/0.4", "0/0.5:0.0")
	if !selected("element-0/0.0.1") || selected("element-0/0.0.0") {
		t.Fatal("the tab shown is not the selected one")
	}
	if got := e.cur().element.GetUntracked(); got != "" {
		t.Fatalf("playing a tap selected %q", got)
	}
	// A tap opens another design, whose close returns to the one that
	// opened it; the component's tap leading to the design shown is
	// selected.
	app.Press("design >> text:Open detail")
	app.WaitFor("design >> text:Back", time.Second)
	if got := shownName(app); got != "order-detail" {
		t.Fatalf("the tap opened %q", got)
	}
	app.Press("design >> text:Back")
	app.WaitFor("design >> text:Open detail", time.Second)
	if got := shownName(app); got != "home" {
		t.Fatalf("closing showed %q", got)
	}
	if !selected("element-0/0.5:0.0") {
		t.Fatal("the tab bar's item for the design shown is not selected")
	}
	// Coming back shows the first tab again, and a close with nothing to
	// return to stays.
	app.Find("design >> text:Brewing now")
	app.Press("design >> text:Nowhere")
	if got := shownName(app); got != "home" {
		t.Fatalf("a tap to no design showed %q", got)
	}
	// What leads nowhere, the agent hears of.
	view := ""
	app.Post(func() { view = e.viewOf() })
	app.Settle()
	if !strings.Contains(view, `home.scenra: tap "open gone": there is no design gone, at the top or in views/`) {
		t.Fatalf("the view tells nothing of the tap to no design:\n%s", view)
	}
}

func TestSecondaryClickSelectsTappableElements(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"components/nav.scenra": "component\nbox class=\"h-12\" tap=\"open menu\"\n  text \"Nav\"\nend\n",
		"shop.scenra": "design\nbox class=\"flex-1 gap-4 p-6\"\n  text \"Welcome\" class=\"text-2xl\"\n" +
			"  box class=\"h-12\" tap=\"open menu\"\n    text \"Menu\" note=\"Lists today's drinks\"\n  end\n" +
			"  use nav\nend\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "shop.scenra"))
	app.WaitFor("design >> text:Nav", time.Second)
	at := func(path string) core.Point {
		v := app.Find("id:element-0/" + path)
		x, y := v.Frame.Size.Width/2, v.Frame.Size.Height/2
		for ; v.Props.TestID != "design"; v = v.Parent {
			x, y = x+v.Frame.Origin.X, y+v.Frame.Origin.Y
		}
		return e.designCanvas.state.ToView(core.Point{X: x, Y: y})
	}
	// Resting on an element does not select it.
	app.HoverAt("id:design-camera-pointer", at("0.1.0"))
	app.Advance(time.Second)
	if got := e.cur().element.GetUntracked(); got != "" {
		t.Fatalf("resting selected %q", got)
	}
	// Right-clicking an element without a tap does not select it.
	app.HoverAt("id:design-camera-pointer", at("0.0"))
	app.RightClick("id:design-camera-pointer")
	if got := e.cur().element.GetUntracked(); got != "" {
		t.Fatalf("right-clicking a non-tappable element selected %q", got)
	}
	// Right-clicking an element with a tap selects it instead of playing
	// its tap, so its note shows in the inspector.
	app.HoverAt("id:design-camera-pointer", at("0.1.0"))
	app.RightClick("id:design-camera-pointer")
	if got := e.cur().element.GetUntracked(); got != "0/0.1.0" {
		t.Fatalf("right-clicking a tappable element selected %q", got)
	}
	app.WaitFor("id:properties >> id:prop-note >> text:Lists today's drinks", time.Second)
	app.Find("id:note-pin-0/0.1.0")
	view := ""
	app.Post(func() { view = e.viewOf() })
	app.Settle()
	if !strings.Contains(view, `shop.scenra, element 0.1.0: "Lists today's drinks"`) {
		t.Fatalf("the view tells nothing of the note:\n%s", view)
	}

	// Right-clicking a component use whose element has a tap selects the use.
	app.HoverAt("id:design-camera-pointer", at("0.2"))
	app.RightClick("id:design-camera-pointer")
	if got := e.cur().element.GetUntracked(); got != "0/0.2" {
		t.Fatalf("right-clicking a tappable use selected %q", got)
	}
}

func TestAFileHoldsSeveralDesigns(t *testing.T) {
	auth := writeFlow(t, "auth.scenra", "design sign-in name=\"Sign in\" gap=40\n"+
		"box class=\"flex-1 p-4\"\n  text \"Welcome\"\n  text \"Create one\" tap=\"open #sign-up\"\nend\n\n"+
		"design sign-up name=\"Sign up\"\n"+
		"box class=\"flex-1 p-4\"\n  text \"Join us\" note=\"Warmer\"\n  text \"Back\" tap=close\nend\n")
	app, e := startEditor(t)
	openPath(t, app, e, auth)
	app.WaitFor("design >> text:Join us", time.Second)
	if got := shownName(app); got != "Sign in" {
		t.Fatalf("the file is called %q", got)
	}
	// The designs lay out side by side the file's gap apart, under their
	// names.
	in, up := app.Find("id:screen-sign-in").Frame, app.Find("id:screen-sign-up").Frame
	if up.Origin.X != in.Origin.X+390+40 || up.Origin.Y != in.Origin.Y || in.Origin.Y != captionRoom {
		t.Fatalf("the designs are at %v and %v", in.Origin, up.Origin)
	}
	app.Find("id:design >> text:Sign up")
	// The harness hit-tests without the canvas's transform, so the second
	// design's pin counts as clipped: look for it in the tree.
	if !strings.Contains(app.Dump(), "id=note-pin-1/0.0") {
		t.Fatal("the second design's note has no pin")
	}
	// Pressing selects the element of its design.
	app.Press("design >> text:Join us")
	if got := e.cur().element.GetUntracked(); got != "1/0.0" {
		t.Fatalf("pressing selected %q", got)
	}
	// A tap opening a design of the file moves to it, and a close moves
	// back.
	app.Press("design >> text:Create one")
	app.Settle()
	if got := e.focus.GetUntracked().id; got != "sign-up" || shownName(app) != "Sign in" {
		t.Fatalf("the tap moved to %q", got)
	}
	app.Press("design >> text:Back")
	app.Settle()
	if got := e.focus.GetUntracked().id; got != "sign-in" || len(e.trail) != 0 {
		t.Fatalf("closing moved to %q, the trail %v", got, e.trail)
	}
}

func TestAFileHoldsSeveralFlows(t *testing.T) {
	pay := writeFlow(t, "flows/pay.scenra", "flow pay name=\"Pay\" gap=200\nnode card \"Charge card\"\ncard -> receipt\n\n"+
		"flow refund name=\"Refund\" direction=right\nnode ask \"Ask why\"\nask -> back\n")
	app, e := startEditor(t)
	openPath(t, app, e, pay)
	app.WaitFor("flow >> label:Ask why", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool {
		r0, r1 := routedFlowStateFor(e.chart(0)), routedFlowStateFor(e.chart(1))
		return r0 != nil && r0.Ready() && r1 != nil && r1.Ready()
	})
	if !strings.Contains(app.Dump(), `"Refund"`) {
		t.Fatal("the second flow has no caption")
	}
	// pos is where the node with key is in the plane of the flows.
	pos := func(key string) (float32, float32) {
		flow, id, _ := splitNode(key)
		rs := routedFlowStateFor(e.chart(flow))
		if rs == nil {
			t.Fatalf("%s has no routed flow state", key)
		}
		x, y, ok := rs.Position(id)
		if !ok {
			t.Fatalf("%s is not laid out", key)
		}
		o := app.FindMounted("id:flow-" + strconv.Itoa(flow)).Frame.Origin
		return x + float32(o.X), y + float32(o.Y)
	}
	// Each flow lays out apart, the way it points.
	cx, cy := pos("0/card")
	rx, ry := pos("0/receipt")
	ax, ay := pos("1/ask")
	bx, by := pos("1/back")
	if cx != rx || ry <= cy || ay != by || bx <= ax {
		t.Fatalf("the flows lay out as %v,%v %v,%v and %v,%v %v,%v", cx, cy, rx, ry, ax, ay, bx, by)
	}
	if ax < rx+200 && ay < ry+200 {
		t.Fatal("the flows are closer than the file's gap")
	}
	// Turning the selected node's flow leaves the other.
	app.Post(func() {
		e.shown().selected.Set("1/ask")
		e.ToggleDirection()
	})
	app.Settle()
	f := e.cur().doc.GetUntracked()
	if f.Flows[0].Direction != "" || f.Flows[1].Direction != flowfile.Down {
		t.Fatalf("turned %q and %q", f.Flows[0].Direction, f.Flows[1].Direction)
	}
}

func TestTheViewMenuZoomsTheCanvasShown(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":              "design width=2000 height=2000\ntext \"Big\"\n",
		"flows/pay.scenra":         "flow\nnode card \"Charge card\"\ncard -> receipt\n",
		"components/button.scenra": "component\ntext \"Button\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Big", time.Second)
	run := func(fn func()) float64 {
		app.Post(fn)
		app.Settle()
		return e.canvas().state.Zoom()
	}
	if e.canvas() != e.designCanvas {
		t.Fatal("the menu zooms another canvas than the design")
	}
	// The middle of the pane stays where it is at 100%.
	middle := func() core.Point {
		size := e.canvas().size()
		return e.canvas().state.ToContent(core.Point{X: size.Width / 2, Y: size.Height / 2})
	}
	before := middle()
	if got := run(e.ActualSize); got != 1 {
		t.Fatalf("the design shows at %v at its actual size", got)
	}
	if after := middle(); math.Abs(float64(after.X-before.X)) > 1 || math.Abs(float64(after.Y-before.Y)) > 1 {
		t.Fatalf("the middle moved from %v to %v", before, after)
	}
	if got := run(e.ZoomIn); got <= 1 {
		t.Fatalf("zooming in shows the design at %v", got)
	}
	if got := run(e.Fit); got >= 1 {
		t.Fatalf("fitting shows the design at %v", got)
	}
	app.Post(e.ShowComponents)
	app.WaitFor("id:showcase-camera", time.Second)
	if e.canvas() != e.showcaseCanvas {
		t.Fatal("the menu zooms another canvas than the components")
	}
	app.Post(func() { e.open(filepath.Join(dir, "flows", "pay.scenra")) })
	app.WaitFor("flow >> label:Charge card", 5*time.Second)
	if e.canvas() != e.flowCanvas {
		t.Fatal("the menu zooms another canvas than the flow chart")
	}
	if got := run(e.ZoomOut); got >= 1 {
		t.Fatalf("zooming out shows the flows at %v", got)
	}
}

func TestTheHostHearsSecondaryClicksOnElementsAndNodes(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":      "design\nbox class=\"flex-1 p-6\"\n  text \"Welcome\"\nend\n",
		"flows/pay.scenra": "flow\nnode card \"Charge card\"\n",
	})
	var e *Editor
	var elements []ElementMenuEvent
	var nodes []NodeMenuEvent
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{
			OnElementMenu: func(ev ElementMenuEvent) { elements = append(elements, ev) },
			OnNodeMenu:    func(ev NodeMenuEvent) { nodes = append(nodes, ev) },
		})
		if err := e.OpenPath(filepath.Join(dir, "home.scenra")); err != nil {
			t.Error(err)
		}
		return core.View{Style: ui.FillRest.Merge(core.Style{Direction: core.Row}), Children: []core.Node{Sidebar{e}, Workspace{e}}}
	}, nsgotest.Size(1000, 700))
	app.WaitFor("design >> text:Welcome", time.Second)
	// center is the middle of the pane, where the fitted design or flow is.
	center := func(id string) core.Point {
		s := app.Find(id).Frame.Size
		return core.Point{X: s.Width / 2, Y: s.Height / 2}
	}
	// Space around the designs and the tools over them are no element.
	app.HoverAt("id:design-camera-pointer", core.Point{X: 4, Y: 4})
	app.RightClick("id:design-camera-pointer")
	app.HoverAt("id:design-zoom-in", core.Point{X: 4, Y: 4})
	app.RightClick("id:design-zoom-in")
	if len(elements) != 0 {
		t.Fatalf("clicks off the elements were heard as %v", elements)
	}
	app.HoverAt("id:design-camera-pointer", center("id:design-camera-pointer"))
	app.RightClick("id:design-camera-pointer")
	if len(elements) != 1 || elements[0].Design != 0 || elements[0].Path != "0" {
		t.Fatalf("the click on the box was heard as %v", elements)
	}
	if got := e.cur().element.GetUntracked(); got != "" {
		t.Fatalf("the click selected %q", got)
	}

	app.WaitFor("id:tab-flows", time.Second)
	app.Press("id:tab-flows")
	app.Press("id:files >> label:pay")
	app.WaitFor("flow >> label:Charge card", time.Second)
	app.WaitUntil(5*time.Second, func() bool {
		rs := routedFlowStateFor(e.chart(0))
		return rs != nil && rs.Ready()
	})
	app.HoverAt("id:flow-pointer", core.Point{X: 4, Y: 4})
	app.RightClick("id:flow-pointer")
	if len(nodes) != 0 {
		t.Fatalf("a click off the nodes was heard as %v", nodes)
	}
	app.HoverAt("id:flow-pointer", center("id:flow-pointer"))
	app.RightClick("id:flow-pointer")
	if len(nodes) != 1 || nodes[0].Flow != 0 || nodes[0].Node != "card" {
		t.Fatalf("the click on the node was heard as %v", nodes)
	}
}

func TestEmptyWorkspaceMatchesDesignBackground(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\ntext \"Welcome\"\n",
	})
	var inset core.Color
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		inset = ui.ColorsOf(cx).Inset()
		e = New(cx, Options{})
		return Window{Editor: e}
	}, nsgotest.Size(1000, 700))

	// With no folder open, the workspace fills with the canvas inset color.
	if got := app.Find("id:workspace").Children[0].Style.Background; got != inset {
		t.Fatalf("no-folder workspace background = %v, want %v", got, inset)
	}

	// Opening a folder with no file selected keeps the same background.
	openPath(t, app, e, dir)
	app.WaitFor("id:files >> label:home", time.Second)
	if got := app.Find("id:workspace").Children[0].Style.Background; got != inset {
		t.Fatalf("no-file-open workspace background = %v, want %v", got, inset)
	}

	// Selecting a design file uses the same inset color.
	app.Press("id:files >> label:home")
	app.WaitFor("id:design", time.Second)
	if got := app.Find("id:workspace").Children[0].Style.Background; got != inset {
		t.Fatalf("design workspace background = %v, want %v", got, inset)
	}
}

func TestDesignToolbarTogglesWireframeMode(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": `design
box class="bg-[#ff0000] shadow-md rounded-xl p-4 border border-black" glass=regular
  text "Card" class="text-[#ffffff]"
end
image "Hero" src="assets/hero.png" class="w-40 h-24 rounded-lg"
use badge
use panel
box outlet=content class="flex-1"
  text "Default"
end
`,
		"components/badge.scenra": `component
box class="bg-blue-500 px-2 py-1 rounded"
  text "New"
end
`,
		"views/panel.scenra": `design in="home#content"
box class="bg-emerald-500 p-2"
  text "Subview"
end
`,
		"assets/hero.png": "hero",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Card", 5*time.Second)

	btn := app.Find("id:design-wireframe")
	if e.Wireframe() || btn.Props.Selected {
		t.Fatalf("wireframe started on: editor=%v selected=%v", e.Wireframe(), btn.Props.Selected)
	}
	boxBefore := app.Find("id:element-0/0")
	imgBefore := app.Find("id:element-0/1")
	if boxBefore.Style.Background != core.RGB(0xff0000) || boxBefore.Style.Glass != core.GlassRegular {
		t.Fatalf("normal box style = %+v", boxBefore.Style)
	}
	if string(imgBefore.Image.Source.Data) != "hero" {
		t.Fatalf("normal image data = %q, want hero", imgBefore.Image.Source.Data)
	}

	// Turning wireframe mode on from the toolbar strips fills, shadows,
	// glass and images, draws outlines, and preserves layout.
	app.Press("id:design-wireframe")
	app.Settle()

	if !e.Wireframe() || !app.Find("id:design-wireframe").Props.Selected {
		t.Fatalf("wireframe did not turn on: editor=%v selected=%v", e.Wireframe(), app.Find("id:design-wireframe").Props.Selected)
	}
	frame := app.Find("id:frame-0")
	if frame.Style.Background != core.Transparent || frame.Style.Outline.Width <= 0 {
		t.Fatalf("wireframe screen frame = bg:%v outline:%+v", frame.Style.Background, frame.Style.Outline)
	}
	boxWire := app.Find("id:element-0/0")
	if boxWire.Style.Background != core.Transparent || boxWire.Style.Glass != core.GlassNone || boxWire.Style.Effects != nil || boxWire.Style.Outline.Width <= 0 {
		t.Fatalf("wireframe box style = bg:%v glass:%v effects:%+v outline:%+v", boxWire.Style.Background, boxWire.Style.Glass, boxWire.Style.Effects, boxWire.Style.Outline)
	}
	if boxWire.Frame.Size != boxBefore.Frame.Size {
		t.Fatalf("wireframe shifted box size from %v to %v", boxBefore.Frame.Size, boxWire.Frame.Size)
	}
	textWire := app.Find("id:element-0/0.0")
	if textWire.TextStyle.Color == core.RGB(0xffffff) || textWire.Style.Outline.Width <= 0 {
		t.Fatalf("wireframe text style = color:%v outline:%+v", textWire.TextStyle.Color, textWire.Style.Outline)
	}
	imgWire := app.Find("id:element-0/1")
	if imgWire.Drawing == nil || len(imgWire.Ops) == 0 || imgWire.Style.Outline.Width <= 0 {
		t.Fatalf("wireframe image drawing=%v ops=%d outline=%+v", imgWire.Drawing != nil, len(imgWire.Ops), imgWire.Style.Outline)
	}
	if imgWire.Frame.Size != imgBefore.Frame.Size {
		t.Fatalf("wireframe shifted image size from %v to %v", imgBefore.Frame.Size, imgWire.Frame.Size)
	}

	// Components use purple wireframes, subviews and outlets use teal, and
	// regular screen boxes stay neutral.
	compWire := app.Find("id:element-0/2")
	viewWire := app.Find("id:element-0/3")
	outletWire := app.Find("id:element-0/4")
	if got, want := compWire.Style.Outline.Color, componentColor.Faded(0.75); got != want {
		t.Fatalf("component wireframe color = %v, want %v", got, want)
	}
	if got, want := viewWire.Style.Outline.Color, viewWireColor.Faded(0.75); got != want {
		t.Fatalf("subview wireframe color = %v, want %v", got, want)
	}
	if got, want := outletWire.Style.Outline.Color, viewWireColor.Faded(0.75); got != want {
		t.Fatalf("outlet wireframe color = %v, want %v", got, want)
	}
	if boxWire.Style.Outline.Color == compWire.Style.Outline.Color || boxWire.Style.Outline.Color == viewWire.Style.Outline.Color {
		t.Fatalf("regular box wireframe color %v collided with component/subview", boxWire.Style.Outline.Color)
	}

	// Pressing the button again restores normal rendering.
	app.Press("id:design-wireframe")
	app.Settle()

	if e.Wireframe() || app.Find("id:design-wireframe").Props.Selected {
		t.Fatalf("wireframe did not turn off: editor=%v selected=%v", e.Wireframe(), app.Find("id:design-wireframe").Props.Selected)
	}
	boxAfter := app.Find("id:element-0/0")
	if boxAfter.Style.Background != core.RGB(0xff0000) || boxAfter.Style.Glass != core.GlassRegular || boxAfter.Style.Outline.Width != 0 {
		t.Fatalf("restored box style = bg:%v glass:%v outline:%+v", boxAfter.Style.Background, boxAfter.Style.Glass, boxAfter.Style.Outline)
	}
	if got := string(app.Find("id:element-0/1").Image.Source.Data); got != "hero" {
		t.Fatalf("restored image data = %q, want hero", got)
	}
}

// outlines reports whether mark is the selection's outline of frame:
// two points on screen at any zoom around it, to the pixel.
func outlines(e *Editor, mark, frame core.Bounds) bool {
	line := 4 / float64(e.canvas().state.Zoom())
	near := func(a, b core.Points) bool { return math.Abs(float64(a-b)) <= 1 }
	return near(mark.Size.Width, frame.Size.Width+core.Points(line)) && near(mark.Size.Height, frame.Size.Height+core.Points(line))
}
