package scenraview

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// fakeModels draws models without a 3D engine: a view telling where it is seen from on the canvas, and a plain picture still.
type fakeModels struct {
	mu      sync.Mutex
	mounted int
	asked   []string
	// broken are the files that do not build.
	broken map[string]bool
	// problems are returned by CheckModel, keyed by base filename.
	problems map[string][]ModelProblem
	// renderResult overrides RenderModel when non-nil.
	renderResult func(path string, opts ModelRenderOptions) (ModelRenderResult, error)
}

func (m *fakeModels) View(cx *core.Scope, model Model, look ModelLook) core.Node {
	m.mu.Lock()
	m.mounted++
	m.mu.Unlock()
	cx.Post(func() { look.OnShown(!m.broken[filepath.Base(model.File)]) })
	return core.Group{
		core.Text{TestID: "model-camera", ContentFunc: func() string { return look.Camera().String() }},
		core.Text{TestID: "model-zoom", ContentFunc: func() string { return fmt.Sprintf("%.2f", look.Zoom()) }},
		core.Show{When: func() bool { return look.Spin() > 0 }, Then: func(*core.Scope) core.Node { return core.Text{Content: "spins", TestID: "model-spins"} }},
		core.Show{When: look.Turning, Then: func(*core.Scope) core.Node { return core.Text{Content: "turning", TestID: "model-turning"} }},
	}
}

func (m *fakeModels) Render(_ context.Context, model Model, width, height int) (*image.RGBA, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, filepath.Base(model.File)+" "+model.Camera.String())
	if m.broken[filepath.Base(model.File)] {
		return nil, errors.New("does not build")
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	return img, nil
}

func (m *fakeModels) mounts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mounted
}

// startModels starts the Window drawing models with models, and opens the file name of the folder dir.
func startModels(t *testing.T, models Models, dir, name string) (*nsgotest.App, *Editor) {
	t.Helper()
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Models: models})
		return Window{Editor: e}
	})
	openPath(t, app, e, filepath.Join(dir, name))
	app.WaitFor("id:design", 5*time.Second)
	return app, e
}

const modelDesign = "design width=400 height=400\nbox class=\"p-5\"\n  model \"A mug\" src=assets/mug.cad.yaml camera=\"35 15\" class=\"h-64\"\nend\n"

func TestModelsArePlaceholdersWithoutAHostDrawingThem(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": modelDesign, "assets/mug.cad.yaml": "parts: []\n"})
	app, e := startModels(t, nil, dir, "home.scenra")
	app.WaitFor("id:element-0/0.0", 5*time.Second)
	if v := app.Find("id:element-0/0.0"); v.Props.Label != "A mug" || app.Exists("id:element-0/0.0 >> id:model-camera") {
		t.Fatalf("a model without a host to draw it is %q", v.Props.Label)
	}
	app.Post(func() { e.shown().element.Set("0/0.0") })
	app.Settle()
	if app.Exists("id:design-turn") {
		t.Fatal("a model nothing draws can be turned")
	}
}

// Scenra's own 3D engine stays in the app, so others embedding the editor link none.
func TestTheEditorLinksNo3DEngine(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Skipf("go list: %v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.Contains(dep, "kiln") || strings.HasPrefix(dep, "github.com/nsgo-dev/nsgo-game/") {
			t.Errorf("scenraview links %s", dep)
		}
	}
}

func TestTurningASelectedModelSavesItsCameraAsOneUndo(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": modelDesign, "assets/mug.cad.yaml": "parts: []\n"})
	models := &fakeModels{}
	app, e := startModels(t, models, dir, "home.scenra")
	app.WaitFor("id:model-camera", 5*time.Second)
	camera := func() string { return app.Find("id:model-camera").Text }
	if camera() != "35 15" || app.Exists("id:design-turn") {
		t.Fatalf("the model shows from %s, and an unselected one can be turned: %v", camera(), app.Exists("id:design-turn"))
	}
	app.Post(func() { e.shown().element.Set("0/0.0") })
	app.WaitFor("id:design-turn", time.Second)
	mounts := models.mounts()
	fitted := app.Find("id:model-zoom").Text
	app.Post(e.ZoomIn)
	app.Settle()
	if zoomed := app.Find("id:model-zoom").Text; zoomed == fitted || models.mounts() != mounts {
		t.Fatalf("zooming in shows the model at %s, as before", zoomed)
	}
	app.Pan("id:design-turn", core.Point{}, core.Point{X: -50, Y: 10}, core.Point{X: -100, Y: 20})
	app.Settle()
	var saved string
	var undos int
	read := func() {
		app.Post(func() {
			el, _ := elementOf(e.shown().doc.GetUntracked(), "0/0.0")
			saved, undos = el.Attr("camera"), len(e.shown().undos.GetUntracked())
		})
		app.Settle()
	}
	read()
	if saved != "80 24" || undos != 1 || camera() != "80 24" || app.Exists("id:model-turning") {
		t.Fatalf("turning saved camera=%q with %d undos and shows %s", saved, undos, camera())
	}
	app.Post(e.Undo)
	read()
	if saved != "35 15" || camera() != "35 15" {
		t.Fatalf("undo left camera=%q, showing %s", saved, camera())
	}
	app.Post(e.Redo)
	read()
	if saved != "80 24" || camera() != "80 24" {
		t.Fatalf("redo left camera=%q, showing %s", saved, camera())
	}
	if models.mounts() != mounts {
		t.Fatalf("turning drew the design again, mounting its model %d times more", models.mounts()-mounts)
	}
	app.Post(func() { e.Save() })
	app.Settle()
	if data, _ := os.ReadFile(filepath.Join(dir, "home.scenra")); !strings.Contains(string(data), `camera="80 24"`) {
		t.Fatalf("the file holds:\n%s", data)
	}
}

func TestModelsCannotBeTurnedWhileTheAgentWorks(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": modelDesign, "assets/mug.cad.yaml": "parts: []\n"})
	app, e, d := startAssistant(t)
	app.Post(func() { e.opts.Models = &fakeModels{} })
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:model-camera", 5*time.Second)
	app.Post(func() { e.shown().element.Set("0/0.0") })
	app.WaitFor("id:design-turn", time.Second)
	hold := make(chan struct{})
	d.script(reply{text: "Done.", hold: hold})
	send(app, "Draw a mug")
	app.WaitUntil(5*time.Second, func() bool { return !app.Exists("id:design-turn") })
	app.Post(func() { e.setCamera(e.shown(), "0/0.0", flowfile.Camera{}) })
	app.Settle()
	if got := app.Find("id:model-camera").Text; got != "35 15" {
		t.Errorf("the model turned to %s while the agent works", got)
	}
	close(hold)
	app.WaitFor("id:design-turn", 5*time.Second)
}

func TestAModelSpinsOnTheCanvasUntilItIsSelected(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": strings.Replace(modelDesign, "camera=", "spin=30 camera=", 1), "assets/mug.cad.yaml": "parts: []\n"})
	app, e := startModels(t, &fakeModels{}, dir, "home.scenra")
	app.WaitFor("id:model-spins", 5*time.Second)
	app.Post(func() { e.shown().element.Set("0/0.0") })
	app.Settle()
	if app.Exists("id:model-spins") {
		t.Fatal("a model selected to turn still spins")
	}
	for label, want := range map[string]string{"prop-camera": "35° 15°", "prop-spin": "30°/s", "prop-src": "assets/mug.cad.yaml"} {
		if got := app.Find("id:" + label + " >> text:" + want).Text; got != want {
			t.Errorf("the inspector's %s shows %q, want %q", label, got, want)
		}
	}
}

func TestStillDrawingsRenderModelsAtRest(t *testing.T) {
	source := "design\nbox\n  model \"A mug\" src=assets/mug.cad.yaml camera=\"35 15\" spin=30 class=\"h-64\"\n  model \"Broken\" src=assets/bad.cad.yaml\n  use part mug.src=assets/cup.glb\nend\n"
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":            source,
		"components/part.scenra": "component\nmodel \"A part\" src=assets/mug.cad.yaml name=mug camera=\"0 0\"\n",
		"assets/mug.cad.yaml":    "parts: []\n",
		"assets/bad.cad.yaml":    "parts: []\n",
		"assets/cup.glb":         "glTF",
	})
	drawings := map[string]func(m Models) core.Node{
		"Still":   func(m Models) core.Node { return Still{Source: source, Project: dir, Models: m} },
		"Files":   func(m Models) core.Node { return Still{Source: source, Files: os.DirFS(dir), Models: m} },
		"Preview": func(m Models) core.Node { return Preview{Path: filepath.Join(dir, "home.scenra"), Models: m} },
		"Thumbnail": func(m Models) core.Node {
			return Thumbnail{Path: filepath.Join(dir, "home.scenra"), Size: core.Size{Width: 256, Height: 256}, Models: m}
		},
		"Cover": func(m Models) core.Node {
			return Cover{Folder: dir, Style: core.Style{Width: core.Pt(600), Height: core.Pt(900)}, Models: m}
		},
	}
	for name, draw := range drawings {
		t.Run(name, func(t *testing.T) {
			models := &fakeModels{broken: map[string]bool{"bad.cad.yaml": true}}
			app := nsgotest.Start(t, func(*core.Scope) core.Node { return draw(models) })
			var image func(v *nsgotest.View) bool
			image = func(v *nsgotest.View) bool {
				return v.Kind == nsgotest.KindImage || slices.ContainsFunc(v.Children, image)
			}
			images := func(key string) bool { return slices.ContainsFunc(app.Query("id:element-"+key), image) }
			app.WaitUntil(5*time.Second, func() bool { return images("0/0.0") && images("0/0.2") })
			if images("0/0.1") || models.mounts() != 0 {
				t.Fatalf("a broken model drew a picture, or %d were mounted live", models.mounts())
			}
			models.mu.Lock()
			asked := strings.Join(models.asked, "; ")
			models.mu.Unlock()
			for _, want := range []string{"mug.cad.yaml 35 15", "bad.cad.yaml 35 20", "cup.glb 0 0"} {
				if !strings.Contains(asked, want) {
					t.Errorf("no %q rendered: %s", want, asked)
				}
			}
		})
	}
}

// What an agent writes of a model's sources draws no design again, as what draws the model follows them.
func TestSourcesChangingDrawNoDesignAgain(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{"home.scenra": modelDesign, "assets/mug.cad.yaml": "parts: []\n"})
	models := &fakeModels{}
	app, e := startModels(t, models, dir, "home.scenra")
	app.WaitFor("id:model-camera", 5*time.Second)
	app.Settle()
	mounts := models.mounts()
	for name, text := range map[string]string{"mug.cad.yaml": "parts: [changed]\n", "new.cad.yaml": "parts: []\n"} {
		if err := os.WriteFile(filepath.Join(dir, "assets", name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var there bool
	app.WaitUntil(5*time.Second, func() bool {
		app.Post(func() { _, there = e.assets.GetUntracked()["assets/new.cad.yaml"] })
		app.Settle()
		return there
	})
	if models.mounts() != mounts {
		t.Fatalf("the models mounted %d times more", models.mounts()-mounts)
	}
}

func TestCheckReportsModelsThatCannotDraw(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"assets/mug.cad.yaml":       "parts: []\n",
		"assets/mug.yaml":           "parts: []\n",
		"assets/walk.cutscene.yaml": "version: 2\n",
		"fine.scenra":               "design\nmodel \"Mug\" src=assets/mug.cad.yaml anim=assets/walk.cutscene.yaml\nmodel \"Later\"\n",
		"missing.scenra":            "design\nmodel \"Mug\" src=assets/gone.glb anim=assets/missing.cutscene.yaml\n",
		"kind.scenra":               "design\nmodel \"Mug\" src=assets/mug.yaml anim=assets/mug.yaml\n",
		"remote.scenra":             "design\nmodel \"Mug\" src=https://example.com/mug.glb\n",
	})
	got, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`missing.scenra: model src "assets/gone.glb": there is no assets/gone.glb`,
		`missing.scenra: model anim "assets/missing.cutscene.yaml": there is no assets/missing.cutscene.yaml`,
		`kind.scenra: model src "assets/mug.yaml": put the model in assets/, as a file ending in .cad.yaml, .sculpt.yaml, .assembly.yaml, .scene.yaml, .glb, .gltf, .obj, .stl, and name it there`,
		`kind.scenra: model anim "assets/mug.yaml": put the cutscene in assets/, as a file ending in .cutscene.yaml, and name it there`,
		`remote.scenra: model src "https://example.com/mug.glb": put the model in assets/`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "fine.scenra") {
		t.Errorf("a model drawing a file of the project has problems:\n%s", got)
	}
}

func TestPicturesOfModelsStayWithinTheirLimit(t *testing.T) {
	for _, c := range []struct {
		size  core.Size
		limit int
		want  image.Point
	}{
		{core.Size{Width: 200, Height: 100}, 0, image.Point{X: 400, Y: 200}},
		{core.Size{Width: 4000, Height: 1000}, 0, image.Point{X: modelPixels, Y: modelPixels / 4}},
		{core.Size{Width: 300, Height: 600}, 512, image.Point{X: 256, Y: 512}},
		{core.Size{Width: 300}, 0, image.Point{X: 600}},
	} {
		if got := pixelsOf(c.size, 2, c.limit); got != c.want {
			t.Errorf("%v within %d is %v, want %v", c.size, c.limit, got, c.want)
		}
	}
}

func (m *fakeModels) CheckModel(_ context.Context, path string) ([]ModelProblem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.problems[filepath.Base(path)]), nil
}

func (m *fakeModels) RenderModel(_ context.Context, path string, opts ModelRenderOptions) (ModelRenderResult, error) {
	if m.renderResult != nil {
		return m.renderResult(path, opts)
	}
	w := opts.Size
	if w <= 0 {
		w = 256
	}
	img := image.NewRGBA(image.Rect(0, 0, w, w))
	img.SetRGBA(0, 0, color.RGBA{40, 120, 200, 255})
	return ModelRenderResult{Image: img}, nil
}

func TestCheckWithReportsModelSourceProblems(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"assets/mug.cad.yaml":  "version: 1\nparts: []\n",
		"assets/good.cad.yaml": "version: 1\nparts: []\n",
		"mug.scenra":           "design\nmodel \"Mug\" src=assets/mug.cad.yaml\n",
		"good.scenra":          "design\nmodel \"Good\" src=assets/good.cad.yaml\n",
	})
	// Without Models, existing files with supported extensions report no problems.
	without, found, err := Checked(dir)
	if err != nil || found || !strings.Contains(without, "No problems found.") {
		t.Fatalf("Checked without models = found:%v err:%v\n%s", found, err, without)
	}

	// With a ModelChecker, model source problems appear with file, line and fix.
	fm := &fakeModels{problems: map[string][]ModelProblem{
		"mug.cad.yaml": {{
			Severity: "error",
			File:     filepath.Join(dir, "assets", "mug.cad.yaml"),
			Line:     2,
			Message:  "parts must not be empty",
			Fix:      "add at least one part",
		}},
	}}
	with, found, err := CheckedWith(dir, CheckOptions{Models: fm})
	if err != nil || !found {
		t.Fatalf("CheckedWith models = found:%v err:%v\n%s", found, err, with)
	}
	want := "assets/mug.cad.yaml:2: error: parts must not be empty (fix: add at least one part)"
	if !strings.Contains(with, want) {
		t.Fatalf("missing %q in:\n%s", want, with)
	}
	// Checking a clean single file does not report another file's broken model.
	clean, found, err := CheckedWith(filepath.Join(dir, "good.scenra"), CheckOptions{Models: fm})
	if err != nil || found || strings.Contains(clean, "mug.cad.yaml") {
		t.Fatalf("clean single file check = found:%v err:%v\n%s", found, err, clean)
	}
}

func TestServerGetViewAndGetModel(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":         modelDesign,
		"assets/mug.cad.yaml": "version: 1\nparts: []\n",
	})
	var gotOpts ModelRenderOptions
	fm := &fakeModels{
		problems: map[string][]ModelProblem{
			"mug.cad.yaml": {{
				Severity: "error",
				File:     filepath.Join(dir, "assets", "mug.cad.yaml"),
				Line:     2,
				Message:  "unknown key",
				Fix:      "see references/cad.md in the scenra-3d skill for the valid keys",
			}},
		},
	}
	fm.renderResult = func(_ string, opts ModelRenderOptions) (ModelRenderResult, error) {
		gotOpts = opts
		img := image.NewRGBA(image.Rect(0, 0, 128, 128))
		return ModelRenderResult{
			Image: img,
			Summary: &ModelSummary{
				Kind:      "cad",
				Triangles: 120,
				Objects:   2,
				Materials: 1,
				BoundsMin: [3]float64{-0.5, 0, -0.5},
				BoundsMax: [3]float64{0.5, 0.3, 0.5},
				HasBounds: true,
			},
		}, nil
	}

	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })

	app, e := startModels(t, fm, dir, "home.scenra")
	app.Post(func() { srv.Attach(e) })
	app.Settle()

	call := func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		type result struct {
			text   string
			failed bool
			err    error
		}
		r := await(app, func() result {
			text, failed, err := mcp.CallTool(context.Background(), srv.Agent(), tool, args)
			return result{text, failed, err}
		})
		if r.err != nil {
			t.Fatalf("%s call error: %v", tool, r.err)
		}
		return r.text, r.failed
	}

	// get_view includes model problems with file, line and fix.
	viewText, failed := call(ToolView, map[string]any{"tab": e.ID()})
	if failed {
		t.Fatalf("get_view failed: %s", viewText)
	}
	if !strings.Contains(viewText, "assets/mug.cad.yaml:2: error: unknown key (fix: see references/cad.md") {
		t.Fatalf("get_view omitted model problem:\n%s", viewText)
	}

	// get_model default 6-view sheet.
	modelText, failed := call(ToolModel, map[string]any{
		"tab":  e.ID(),
		"path": "assets/mug.cad.yaml",
	})
	if failed {
		t.Fatalf("get_model default failed: %s", modelText)
	}
	pngPath := RenderedPNG(modelText)
	if pngPath == "" {
		t.Fatalf("get_model did not report a PNG path: %s", modelText)
	}
	if _, err := os.Stat(pngPath); err != nil {
		t.Fatalf("rendered PNG missing at %s: %v", pngPath, err)
	}
	os.Remove(pngPath)
	if len(gotOpts.Views) != len(StandardModelViews) {
		t.Fatalf("default views = %v", gotOpts.Views)
	}
	if !strings.Contains(modelText, "triangles: 120") || !strings.Contains(modelText, "size: 1.000×0.300×1.000 m") {
		t.Fatalf("get_model did not include summary:\n%s", modelText)
	}

	// get_model custom angle with shading, lighting and params.
	angleText, failed := call(ToolModel, map[string]any{
		"tab":       e.ID(),
		"path":      "assets/mug.cad.yaml",
		"azimuth":   90,
		"elevation": 15,
		"size":      320,
		"shading":   "wireframe",
		"lighting":  "studio",
		"grid":      true,
		"params":    map[string]any{"width": 1.5},
	})
	if failed {
		t.Fatalf("get_model angle failed: %s", angleText)
	}
	os.Remove(RenderedPNG(angleText))
	if len(gotOpts.Views) != 1 || gotOpts.Views[0].Camera != (flowfile.Camera{Azimuth: 90, Elevation: 15}) || gotOpts.Size != 320 || gotOpts.Shading != "wireframe" || gotOpts.Lighting != "studio" || !gotOpts.Grid || gotOpts.Params["width"] != 1.5 {
		t.Fatalf("custom angle got opts=%+v", gotOpts)
	}

	// get_model pending build returns non-error retry message.
	fm.renderResult = func(string, ModelRenderOptions) (ModelRenderResult, error) {
		return ModelRenderResult{Pending: true}, nil
	}
	pendingText, failed := call(ToolModel, map[string]any{
		"tab":  e.ID(),
		"path": "assets/mug.cad.yaml",
	})
	if failed || !strings.Contains(pendingText, "still building") {
		t.Fatalf("pending build = failed:%v text:%q", failed, pendingText)
	}

	// Combining views and azimuth is rejected.
	_, failed = call(ToolModel, map[string]any{
		"tab":     e.ID(),
		"path":    "assets/mug.cad.yaml",
		"views":   []string{"front"},
		"azimuth": 45,
	})
	if !failed {
		t.Fatalf("conflicting args did not fail")
	}
}

type slowDraftModels struct {
	fakeModels
	draft func(ctx context.Context, model Model, width, height int) (*image.RGBA, error)
	full  func(ctx context.Context, model Model, width, height int) (*image.RGBA, error)
}

func (m *slowDraftModels) HasDraft(Model) bool { return m.draft != nil }

func (m *slowDraftModels) RenderDraft(ctx context.Context, model Model, width, height int) (*image.RGBA, error) {
	if m.draft != nil {
		return m.draft(ctx, model, width, height)
	}
	return nil, nil
}

func (m *slowDraftModels) Render(ctx context.Context, model Model, width, height int) (*image.RGBA, error) {
	if m.full != nil {
		return m.full(ctx, model, width, height)
	}
	return m.fakeModels.Render(ctx, model, width, height)
}

func solidRGBA(width, height int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.SetRGBA(0, 0, c)
	return img
}

func TestPreviewShowsDraftWhileFullModelBuilds(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":            "design width=400 height=400\nbox class=\"p-5\"\n  text \"Mug\"\n  model \"A mug\" src=assets/mug.sculpt.yaml class=\"h-64\"\nend\n",
		"assets/mug.sculpt.yaml": "version: 1\n",
	})
	releaseFull := make(chan struct{})
	defer close(releaseFull)
	draftShown := make(chan struct{}, 1)
	fullDone := make(chan struct{}, 1)
	models := &slowDraftModels{
		draft: func(_ context.Context, _ Model, w, h int) (*image.RGBA, error) {
			select {
			case draftShown <- struct{}{}:
			default:
			}
			return solidRGBA(w, h, color.RGBA{0, 200, 0, 255}), nil
		},
		full: func(ctx context.Context, _ Model, w, h int) (*image.RGBA, error) {
			select {
			case <-releaseFull:
				select {
				case fullDone <- struct{}{}:
				default:
				}
				return solidRGBA(w, h, color.RGBA{0, 0, 255, 255}), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Preview{Path: filepath.Join(dir, "home.scenra"), Models: models, TestID: "preview"}
	})
	app.WaitFor("text:Mug", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool {
		return slices.ContainsFunc(app.Query("id:preview-still >> role:image"), func(v *nsgotest.View) bool {
			return v.Kind == nsgotest.KindImage
		})
	})
	select {
	case <-draftShown:
	default:
		t.Fatal("preview did not render a draft while the full build waited")
	}
	select {
	case <-fullDone:
		t.Fatal("full build finished before being released")
	default:
	}
}

// Only a preview draws drafts: a still elsewhere, such as a cover, waits for the full picture, and a preview whose draft fails still draws the full one.
func TestDraftsShowOnlyInPreviewsAndDoNotStopTheFullPicture(t *testing.T) {
	source := "design width=400 height=400\nbox class=\"p-5\"\n  text \"Mug\"\n  model \"A mug\" src=assets/mug.sculpt.yaml class=\"h-64\"\nend\n"
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":            source,
		"assets/mug.sculpt.yaml": "version: 1\n",
	})
	var mu sync.Mutex
	var drafts, fulls int
	models := &slowDraftModels{
		draft: func(context.Context, Model, int, int) (*image.RGBA, error) {
			mu.Lock()
			drafts++
			mu.Unlock()
			return nil, errors.New("draft failed")
		},
		full: func(_ context.Context, _ Model, w, h int) (*image.RGBA, error) {
			mu.Lock()
			fulls++
			mu.Unlock()
			return solidRGBA(w, h, color.RGBA{0, 0, 255, 255}), nil
		},
	}
	drawn := func(app *nsgotest.App, still string) {
		app.WaitFor("text:Mug", 5*time.Second)
		app.WaitUntil(5*time.Second, func() bool {
			return slices.ContainsFunc(app.Query("id:"+still+" >> role:image"), func(v *nsgotest.View) bool { return v.Kind == nsgotest.KindImage })
		})
	}
	drawn(nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Still{Source: source, Project: dir, Models: models, TestID: "still"}
	}), "still")
	mu.Lock()
	if drafts != 0 || fulls == 0 {
		t.Errorf("a still drew %d drafts and %d full pictures, want none and some", drafts, fulls)
	}
	mu.Unlock()
	drawn(nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Preview{Path: filepath.Join(dir, "home.scenra"), Models: models, TestID: "preview"}
	}), "preview-still")
	mu.Lock()
	defer mu.Unlock()
	if drafts == 0 {
		t.Error("the preview drew no draft")
	}
}

func TestThumbnailUsesFullWhenFastFallsBackToDraftAndPlaceholderOnTimeout(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":             "design width=400 height=400\nbox class=\"p-5\"\n  text \"Slow\"\n  model \"A sculpt\" src=assets/slow.sculpt.yaml class=\"h-64\"\nend\n",
		"assets/slow.sculpt.yaml": "version: 1\n",
	})
	oldBudget := thumbnailModelBudget
	thumbnailModelBudget = 200 * time.Millisecond
	t.Cleanup(func() { thumbnailModelBudget = oldBudget })

	// 1. When full Render finishes within its time slice (e.g., fast model or cache hit), Thumbnail uses full quality without calling RenderDraft.
	var draftCalls int
	fastFull := &slowDraftModels{
		draft: func(_ context.Context, _ Model, w, h int) (*image.RGBA, error) {
			draftCalls++
			return solidRGBA(w, h, color.RGBA{0, 255, 0, 255}), nil
		},
		full: func(_ context.Context, _ Model, w, h int) (*image.RGBA, error) {
			return solidRGBA(w, h, color.RGBA{0, 0, 255, 255}), nil
		},
	}
	app1 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Thumbnail{Path: filepath.Join(dir, "home.scenra"), Size: core.Size{Width: 256, Height: 256}, Models: fastFull, TestID: "thumb-full"}
	}, nsgotest.Size(256, 256))
	app1.WaitFor("text:Slow", 5*time.Second)
	if draftCalls != 0 {
		t.Fatalf("thumbnail called RenderDraft %d times when full Render succeeded quickly", draftCalls)
	}
	if !slices.ContainsFunc(app1.Query("id:thumbnail-still >> role:image"), func(v *nsgotest.View) bool {
		return v.Kind == nsgotest.KindImage
	}) {
		t.Fatalf("thumbnail did not show full model image")
	}

	// 2. When full Render exceeds its half-budget slice, Thumbnail falls back to RenderDraft within the remaining budget.
	var fallbackDraftCalls int
	slowFullFastDraft := &slowDraftModels{
		full: func(ctx context.Context, _ Model, w, h int) (*image.RGBA, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		draft: func(_ context.Context, _ Model, w, h int) (*image.RGBA, error) {
			fallbackDraftCalls++
			return solidRGBA(w, h, color.RGBA{0, 255, 0, 255}), nil
		},
	}
	app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Thumbnail{Path: filepath.Join(dir, "home.scenra"), Size: core.Size{Width: 256, Height: 256}, Models: slowFullFastDraft, TestID: "thumb-draft"}
	}, nsgotest.Size(256, 256))
	app2.WaitFor("text:Slow", 5*time.Second)
	if fallbackDraftCalls != 1 {
		t.Fatalf("thumbnail fallback RenderDraft calls = %d, want 1", fallbackDraftCalls)
	}
	if !slices.ContainsFunc(app2.Query("id:thumbnail-still >> role:image"), func(v *nsgotest.View) bool {
		return v.Kind == nsgotest.KindImage
	}) {
		t.Fatalf("thumbnail did not show fallback draft image")
	}

	// 3. When both full and draft exceed the thumbnail budget, Thumbnail cancels cleanly and leaves the design visible with a placeholder instead of hanging.
	allSlow := &slowDraftModels{
		full: func(ctx context.Context, _ Model, w, h int) (*image.RGBA, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		draft: func(ctx context.Context, _ Model, w, h int) (*image.RGBA, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	start := time.Now()
	app3 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Thumbnail{Path: filepath.Join(dir, "home.scenra"), Size: core.Size{Width: 256, Height: 256}, Models: allSlow, TestID: "thumb-slow"}
	}, nsgotest.Size(256, 256))
	app3.WaitFor("text:Slow", 5*time.Second)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("slow model held up thumbnail for %v", elapsed)
	}
	if slices.ContainsFunc(app3.Query("id:thumbnail-still >> role:image"), func(v *nsgotest.View) bool {
		return v.Kind == nsgotest.KindImage
	}) {
		t.Fatalf("timed-out model unexpectedly rendered an image")
	}
}

// TestThumbnailGivesAModelWithoutDraftTheWholeBudget checks a model with no draft stage is not cut off at half the thumbnail's budget, since it has no draft to fall back to.
func TestThumbnailGivesAModelWithoutDraftTheWholeBudget(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":     "design width=400 height=400\nbox class=\"p-5\"\n  text \"Part\"\n  model \"A part\" src=assets/part.glb class=\"h-64\"\nend\n",
		"assets/part.glb": "glTF",
	})
	oldBudget := thumbnailModelBudget
	thumbnailModelBudget = time.Second
	t.Cleanup(func() { thumbnailModelBudget = oldBudget })

	noDraft := &slowDraftModels{
		full: func(ctx context.Context, _ Model, w, h int) (*image.RGBA, error) {
			select {
			case <-time.After(650 * time.Millisecond):
				return solidRGBA(w, h, color.RGBA{0, 0, 255, 255}), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Thumbnail{Path: filepath.Join(dir, "home.scenra"), Size: core.Size{Width: 256, Height: 256}, Models: noDraft, TestID: "thumb-nodraft"}
	}, nsgotest.Size(256, 256))
	app.WaitFor("text:Part", 5*time.Second)
	if !slices.ContainsFunc(app.Query("id:thumbnail-still >> role:image"), func(v *nsgotest.View) bool {
		return v.Kind == nsgotest.KindImage
	}) {
		t.Fatalf("a model without a draft lost the second half of the thumbnail budget")
	}
}
