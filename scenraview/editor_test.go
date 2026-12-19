package scenraview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestBackReturnsToTheDesignWhoseTapOpenedTheOneShown(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":   "design\nbox tap=\"open detail\"\n  text \"Open detail\"\nend\n",
		"detail.scenra": "design\ntext \"Detail\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Open detail", 5*time.Second)
	if app.Exists("id:design-back") {
		t.Fatal("Back shows for a design the user opened")
	}
	app.Press("design >> text:Open detail")
	app.WaitFor("design >> text:Detail", time.Second)
	app.Press("id:design-back")
	app.WaitFor("design >> text:Open detail", time.Second)
	if got := shownName(app); got != "home" {
		t.Fatalf("Back showed %q", got)
	}
	app.WaitForGone("id:design-back", time.Second)
}

func TestTheCanvasToolsShowTheZoomAndStopAtItsBounds(t *testing.T) {
	// The desktop's idiom shows tooltips as the pointer rests.
	app, e := startEditor(t, nsgotest.Idiom(core.IdiomDesktop))
	app.Post(func() { e.opts.Keys = Keys{ZoomOut: "mod+-"} })
	openPath(t, app, e, writeFlow(t, "home.scenra", "design width=2000 height=2000\ntext \"Big\"\n"))
	app.WaitFor("design >> text:Big", time.Second)
	zoom := func() float64 { return e.designCanvas.state.Zoom() }
	if zoom() >= 1 {
		t.Fatalf("the big design fits at %v", zoom())
	}
	app.Press("id:design-zoom-level")
	app.Settle()
	if zoom() != 1 || app.Find("id:design-zoom-level >> text:100%") == nil {
		t.Fatalf("the zoom shown shows the design at %v", zoom())
	}
	for range 20 {
		if !app.Enabled("id:design-zoom-in") {
			break
		}
		app.Press("id:design-zoom-in")
		app.Settle()
	}
	if zoom() != maxZoom || app.Enabled("id:design-zoom-in") || !app.Enabled("id:design-zoom-out") {
		t.Fatalf("zooming in stops at %v", zoom())
	}
	app.Find("id:design-zoom-level >> text:400%")
	// The tools name the keys the host binds to them.
	tip := ""
	app.Post(func() { tip = keyed(e.cx, "Zoom Out", "mod+-")() })
	app.Settle()
	if !strings.HasPrefix(tip, "Zoom Out  ") || len(tip) <= len("Zoom Out  ") {
		t.Fatalf("the tooltip is %q", tip)
	}
	app.Hover("id:design-zoom-out")
	app.Advance(600 * time.Millisecond)
	app.Find("text:" + tip)
}

func TestFittingKeepsTheDesignClearOfTheToolsAndTheComposer(t *testing.T) {
	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "home.scenra", "design height=1600\ntext \"Tall\"\n"))
	app.WaitFor("design >> text:Tall", time.Second)
	waitComposer(app)
	app.Settle()
	app.Post(e.Fit)
	app.Settle()
	c := e.designCanvas
	_, y, zoom := c.state.Camera()
	pane := app.Find("id:design-camera-pointer").Bounds()
	top := pane.Origin.Y + core.Points(y)
	bottom := top + c.content().Height*core.Points(zoom)
	tools := app.Find("id:design-zoom-out").Bounds()
	composer := app.Find("id:assistant").Bounds()
	if top < tools.Origin.Y+tools.Size.Height || bottom > composer.Origin.Y {
		t.Fatalf("the design fits from %v to %v, under the tools ending at %v or the composer starting at %v", top, bottom, tools.Origin.Y+tools.Size.Height, composer.Origin.Y)
	}
}

func TestAFileMovedAwayWhileShownIsToldOf(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\ntext \"Home\"\n",
		"menu.scenra": "design\ntext \"Menu\"\n",
		"cart.scenra": "design\ntext \"Cart\"\n",
	})
	app, e := startEditor(t)
	home := filepath.Join(dir, "home.scenra")
	openPath(t, app, e, home)
	app.WaitFor("design >> text:Home", 5*time.Second)
	// A file without changes closes.
	if err := os.Rename(home, filepath.Join(dir, "start.scenra")); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("text:home was moved or deleted", 2*time.Second)
	if !core.Untracked(e.cx, e.Empty) {
		t.Fatal("the file moved away still shows")
	}
	// A file with changes stays, which leaving drops instead of writing back.
	menu := filepath.Join(dir, "menu.scenra")
	app.Post(func() { e.open(menu) })
	app.WaitFor("design >> text:Menu", time.Second)
	app.Post(func() {
		f, _ := flowfile.Parse("design\ntext \"Menu edited\"\n")
		e.shown().change(f, "")
	})
	app.WaitFor("design >> text:Menu edited", time.Second)
	if err := os.Remove(menu); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("text:menu was moved or deleted. Restore it to keep your changes.", 2*time.Second)
	if got := shownName(app); got != "menu" {
		t.Fatalf("the file with changes gave way to %q", got)
	}
	app.Post(func() { e.open(filepath.Join(dir, "cart.scenra")) })
	app.WaitFor("design >> text:Cart", time.Second)
	if _, err := os.Stat(menu); !os.IsNotExist(err) {
		t.Fatal("leaving the file wrote it back")
	}
	// Saving one writes it back.
	cart := filepath.Join(dir, "cart.scenra")
	app.Post(func() {
		f, _ := flowfile.Parse("design\ntext \"Cart edited\"\n")
		e.shown().change(f, "")
	})
	app.WaitFor("design >> text:Cart edited", time.Second)
	if err := os.Remove(cart); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("text:cart was moved or deleted. Restore it to keep your changes.", 2*time.Second)
	app.Post(e.Save)
	app.Settle()
	if data, err := os.ReadFile(cart); err != nil || !strings.Contains(string(data), "Cart edited") {
		t.Fatalf("saving did not restore the file: %q, %v", data, err)
	}
}

func TestAFolderWithoutFilesStartsWithTheAssistant(t *testing.T) {
	app, e := startEditor(t)
	openPath(t, app, e, t.TempDir())
	app.WaitFor("id:ask-assistant-start", 5*time.Second)
	// Nothing to inspect leaves the inspector out.
	if app.Exists("id:inspector") {
		t.Fatal("the inspector shows with no file")
	}
	app.Press("id:ask-assistant-start")
	app.WaitUntil(time.Second, func() bool { return chatOpen(app) })
}

func TestTheDesignViewChoicesAreKept(t *testing.T) {
	app, e := startEditor(t)
	app.Post(func() {
		e.ToggleWireframe()
		e.SetDesignTheme(core.AppearanceDark)
		e.SetDesignLocale("zh-Hans")
	})
	app.Settle()
	kept := map[string]string{}
	for _, key := range []string{"editor.wireframe", "editor.designTheme", "editor.designLocale"} {
		kept[key], _ = app.Storage().GetItem(key)
	}
	again, e2 := startEditor(t, nsgotest.Storage(kept))
	again.Settle()
	if !e2.Wireframe() || e2.DesignTheme() != core.AppearanceDark || e2.DesignLocale() != "zh-Hans" {
		t.Fatalf("the choices kept %v came back as %v, %v, %q", kept, e2.Wireframe(), e2.DesignTheme(), e2.DesignLocale())
	}
	// Following the app again keeps nothing.
	again.Post(func() {
		e2.ToggleWireframe()
		e2.SetDesignTheme(core.AppearanceSystem)
		e2.SetDesignLocale("")
	})
	again.Settle()
	for key := range kept {
		if v, ok := again.Storage().GetItem(key); ok && v != "" {
			t.Fatalf("%s keeps %q", key, v)
		}
	}
}

func TestTheSidebarsFilesRevealAndCopyTheirPaths(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"flows/pay.scenra": "flow\nnode a \"Pay\"\n", "home.scenra": "design\ntext \"Home\"\n"})
	app, e := startEditor(t)
	openPath(t, app, e, dir)
	app.WaitFor("id:files >> label:home", 5*time.Second)
	app.RightClick("id:files >> label:home")
	app.Press("id:file-copy-path")
	if app.Clipboard != "home.scenra" {
		t.Fatalf("the clipboard holds %q", app.Clipboard)
	}
	app.RightClick("id:files >> label:home")
	app.Press("id:file-reveal")
	app.Settle()
	if !slices.Contains(app.RevealedFiles, filepath.Join(dir, "home.scenra")) {
		t.Fatalf("revealed %v", app.RevealedFiles)
	}
}

func TestABrokenVariablesFileOffersAFix(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"variables.yaml": "colors: [\n",
		"home.scenra":    "design\ntext \"Home\"\n",
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:Home", 5*time.Second)
	app.Post(e.ShowVariables)
	app.WaitFor("id:variables-broken >> id:fix-file", 5*time.Second)
	if !strings.Contains(app.Find("id:variables-broken >> id:file-problem").Text, "variables.yaml") {
		t.Fatal("the problem does not name the file")
	}
}

func TestTheFitFollowsTheWindowsSize(t *testing.T) {
	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "home.scenra", "design height=1600\ntext \"Tall\"\n"))
	app.WaitFor("design >> text:Tall", time.Second)
	waitComposer(app)
	app.Settle()
	app.Post(e.Fit)
	app.Settle()
	_, _, before := e.designCanvas.state.Camera()
	app.Resize(1280, 1100)
	app.Settle()
	_, _, after := e.designCanvas.state.Camera()
	if after <= before {
		t.Fatalf("the design keeps the zoom %v as the window grows, fitted at %v", after, before)
	}
}

func TestAPageStaysAsTheFileBeneathItGoes(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": "design\ntext \"Home\"\n"})
	app, e := startEditor(t)
	home := filepath.Join(dir, "home.scenra")
	openPath(t, app, e, home)
	app.WaitFor("design >> text:Home", 5*time.Second)
	app.Post(e.ShowComponents)
	app.Settle()
	if err := os.Remove(home); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("text:home was moved or deleted", 2*time.Second)
	if !core.Untracked(e.cx, e.Empty) || !core.Untracked(e.cx, e.Showcase) {
		t.Fatal("the components page gave way as the file beneath it went")
	}
}
