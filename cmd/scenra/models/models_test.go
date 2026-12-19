package models

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

// slab is a CAD source of a box as wide as width, and stand an assembly of it.
func slab(width string) string {
	return "version: 1\nname: slab\nunits: m\nparts:\n  - name: slab\n    primitive: box\n    size: [" + width + ", 0.3, 1.0]\n"
}

const stand = "version: 1\nname: stand\nparts:\n  - id: base\n    cad: slab.cad.yaml\n"

func writeModel(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// drawn counts the pixels of img the model covers.
func drawn(img *image.RGBA) int {
	n := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			n++
		}
	}
	return n
}

func TestRenderDrawsASourceOverNothing(t *testing.T) {
	dir := t.TempDir()
	cache := t.TempDir()
	file := writeModel(t, dir, "slab.cad.yaml", slab("1.0"))
	k := New(cache)
	m := scenraview.Model{File: file, Camera: flowfile.DefaultCamera}
	img, err := k.Render(t.Context(), m, 120, 80)
	if err != nil {
		t.Fatal(err)
	}
	if img.Rect.Dx() != 120 || img.Rect.Dy() != 80 {
		t.Fatalf("drew %v", img.Rect)
	}
	if n := drawn(img); n == 0 || n == 120*80 || img.RGBAAt(0, 0).A != 0 {
		t.Fatalf("the model covers %d of %d pixels", n, 120*80)
	}
	if built, _ := os.ReadDir(filepath.Join(cache, "models")); len(built) == 0 {
		t.Error("nothing built was kept in the cache folder")
	}
	m.Camera = flowfile.Camera{Azimuth: 90}
	if side, err := k.Render(t.Context(), m, 120, 80); err != nil || drawn(side) == drawn(img) {
		t.Errorf("the model looks the same from its side: %v", err)
	}
	m.File, m.Files = "slab.cad.yaml", os.DirFS(dir)
	if given, err := k.Render(t.Context(), m, 120, 80); err != nil || drawn(given) == 0 {
		t.Errorf("a source of files a host gives: %v", err)
	}
	writeModel(t, dir, "slab.cad.yaml", "version: 1\nparts: nonsense\n")
	if _, err := k.Render(t.Context(), scenraview.Model{File: file}, 120, 80); err == nil {
		t.Error("a source that does not build drew")
	}
}

// A design draws again as a part of the assembly it shows changes, and keeps the model that built while the part does not, also when the design itself is drawn afresh.
func TestViewsFollowThePartsOfTheirModels(t *testing.T) {
	dir := t.TempDir()
	writeModel(t, dir, "slab.cad.yaml", slab("1.0"))
	m := scenraview.Model{File: writeModel(t, dir, "stand.assembly.yaml", stand), Camera: flowfile.DefaultCamera}
	k := New(t.TempDir())
	var heard []bool
	var again *core.Signal[int]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		again = core.NewSignal(cx, 0)
		return core.View{Style: core.Style{Width: core.Pt(120), Height: core.Pt(80)}, Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			again.Get()
			return k.View(cx, m, scenraview.ModelLook{
				Camera:  func() flowfile.Camera { return m.Camera },
				Spin:    func() float64 { return 0 },
				Turning: func() bool { return false },
				Zoom:    func() float64 { return 1 },
				OnShown: func(shown bool) { heard = append(heard, shown) },
			})
		})}}
	})
	picture := func() int {
		img, _ := k.kept.of(m, m.Camera)
		if img == nil {
			return 0
		}
		return drawn(img)
	}
	wait := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen", what)
			}
			time.Sleep(20 * time.Millisecond)
			app.Settle()
		}
	}
	wait("keeping the first picture", func() bool { return picture() > 0 })
	wide := picture()
	writeModel(t, dir, "slab.cad.yaml", slab("0.2"))
	wait("drawing the changed part", func() bool { return picture() != wide })
	narrow := picture()

	var said int
	app.Post(func() { said = len(heard) })
	app.Settle()
	writeModel(t, dir, "slab.cad.yaml", "version: 1\nparts: nonsense\n")
	time.Sleep(3 * watchEvery)
	app.Post(func() { again.Set(1) })
	wait("drawing afresh", func() bool { return len(heard) > said })
	time.Sleep(3 * watchEvery)
	app.Settle()
	if picture() != narrow || !heard[len(heard)-1] {
		t.Fatalf("a part that does not build left %d pixels for %d, and the design heard %v", picture(), narrow, heard)
	}
	if !slices.ContainsFunc(app.Query("role:image"), func(v *nsgotest.View) bool { return v.Kind == nsgotest.KindImage }) {
		t.Fatalf("the last model that built does not show:\n%s", app.Dump())
	}
	writeModel(t, dir, "slab.cad.yaml", slab("2.5"))
	wait("drawing the part fixed", func() bool { return picture() != narrow })
}

func TestWatchesHearOfFilesMadeAndOfThoseWrittenWhileBuilding(t *testing.T) {
	dir := t.TempDir()
	file := writeModel(t, dir, "stand.assembly.yaml", stand)
	w := &watch{seen: map[string]stamp{file: stampOf(file)}, started: time.Now().Add(-time.Second)}
	part := filepath.Join(dir, "slab.cad.yaml")
	w.built([]string{file, part})
	if w.look() {
		t.Fatal("a watch heard of files that stayed the same")
	}
	writeModel(t, dir, "slab.cad.yaml", slab("1.0"))
	if !w.look() || w.look() {
		t.Fatal("a watch did not hear once of a file made")
	}
	w = &watch{seen: map[string]stamp{}, started: time.Now().Add(-time.Second)}
	w.built([]string{part})
	if !w.look() || w.look() {
		t.Fatal("a watch did not hear once of a file written since its build began")
	}
}

func TestPicturesKeepTheLatestOfEachCamera(t *testing.T) {
	p := newPictures()
	img := func(n int) *image.RGBA { return image.NewRGBA(image.Rect(0, 0, n, 1)) }
	mug := func(azimuth float64) scenraview.Model {
		return scenraview.Model{File: "mug.glb", Camera: flowfile.Camera{Azimuth: azimuth}}
	}
	if got, _ := p.of(mug(0), mug(0).Camera); got != nil {
		t.Fatal("a picture of nothing")
	}
	front, side := img(1), img(2)
	p.keep(mug(0), img(3))
	p.keep(mug(0), front)
	p.keep(mug(90), side)
	p.keep(scenraview.Model{File: "cup.glb"}, img(4))
	if got, at := p.of(mug(0), mug(0).Camera); got != front || at != mug(0).Camera {
		t.Fatalf("the front is %v from %v", got, at)
	}
	if got, at := p.of(mug(0), flowfile.Camera{Azimuth: 45}); got != side || at != mug(90).Camera {
		t.Fatalf("elsewhere shows %v from %v, want the latest", got, at)
	}
	if len(p.all) != 3 {
		t.Fatalf("kept %d pictures", len(p.all))
	}
	big := image.NewRGBA(image.Rect(0, 0, keptSide, keptSide))
	for i := range keptBytes/len(big.Pix) + 1 {
		p.keep(scenraview.Model{File: strings.Repeat("x", i+1)}, big)
	}
	if got, _ := p.of(mug(0), mug(0).Camera); got != nil || p.size > keptBytes {
		t.Fatalf("pictures take %d bytes, of %d", p.size, keptBytes)
	}
}

func TestCheckModelReportsErrorsSanitizesCLIAndCachesByDeps(t *testing.T) {
	dir := t.TempDir()
	cadPath := writeModel(t, dir, "slab.cad.yaml", slab("1.0"))
	asmPath := writeModel(t, dir, "stand.assembly.yaml", stand)
	k := New(t.TempDir())

	probs, err := k.CheckModel(t.Context(), asmPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) != 0 {
		t.Fatalf("valid assembly has problems: %+v", probs)
	}

	// Break the CAD part with an unknown key on a part (line 7) so Kiln emits its spec fix, and verify the fix points at references/cad.md rather than kiln spec.
	writeModel(t, dir, "slab.cad.yaml", "version: 1\nname: slab\nunits: m\nparts:\n  - name: slab\n    primitive: box\n    bogusPartKey: 123\n    size: [1, 0.3, 1]\n")
	probs, err = k.CheckModel(t.Context(), asmPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) == 0 {
		t.Fatal("broken CAD dependency reported no problems")
	}
	foundLine, foundFix := false, false
	for _, p := range probs {
		if strings.Contains(p.Message, "kiln ") || strings.Contains(p.Fix, "kiln ") {
			t.Errorf("diagnostic leaked kiln CLI: %+v", p)
		}
		if p.Line == 7 && filepath.Base(p.File) == "slab.cad.yaml" {
			foundLine = true
		}
		if strings.Contains(p.Fix, "references/cad.md") || strings.Contains(p.Fix, "allowed keys") {
			foundFix = true
		}
	}
	if !foundLine || !foundFix {
		t.Fatalf("unexpected diagnostics (foundLine=%v foundFix=%v): %+v", foundLine, foundFix, probs)
	}

	// Calling again without file changes hits the cache.
	if _, ok := k.checks.lookup(asmPath); !ok {
		t.Fatal("assembly check was not cached")
	}

	// Fixing the dependency invalidates the cache on the next check.
	writeModel(t, dir, "slab.cad.yaml", slab("0.8"))
	probs, err = k.CheckModel(t.Context(), cadPath)
	if err != nil || len(probs) != 0 {
		t.Fatalf("fixed CAD still has problems (%v): %+v", err, probs)
	}
	probs, err = k.CheckModel(t.Context(), asmPath)
	if err != nil || len(probs) != 0 {
		t.Fatalf("fixed assembly still has problems (%v): %+v", err, probs)
	}
}

func TestSanitizeDiagnosticRemovesCLICommands(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"kiln spec cad lists the keys", "see references/cad.md in the scenra-3d skill for the valid keys"},
		{"shift the asset by +0.5 m along Y (or run kiln mesh -ground)", "shift the asset by +0.5 m along Y"},
		{"generate UVs with kiln mesh -unwrap-uv or author UVs on the source model", "author UVs on the source model"},
		{"more than the 100000 kiln sculpt extracts", "more than the 100000 the sculpt builder extracts"},
	}
	for _, c := range cases {
		_, got := SanitizeDiagnostic("", c.in)
		if got != c.want {
			t.Errorf("SanitizeDiagnostic(%q) = %q, want %q", c.in, got, c.want)
		}
		if strings.Contains(got, "kiln ") {
			t.Errorf("SanitizeDiagnostic(%q) still contains kiln CLI: %q", c.in, got)
		}
	}
}

func TestRenderModelDrawsSheetSingleAngleAndPendingBuilds(t *testing.T) {
	dir := t.TempDir()
	cadPath := writeModel(t, dir, "slab.cad.yaml", slab("1.0"))
	k := New(t.TempDir())

	// Default 6-view turnaround sheet (3x2 grid of 256px tiles) with summary metrics.
	k.renderWait = 3 * time.Minute
	sheet, err := k.RenderModel(t.Context(), cadPath, scenraview.ModelRenderOptions{Size: 256})
	if err != nil || sheet.Pending || sheet.Image == nil {
		t.Fatalf("default sheet render failed: pending=%v img=%v err=%v diags=%+v", sheet.Pending, sheet.Image != nil, err, sheet.Diagnostics)
	}
	if b := sheet.Image.Bounds(); b.Dx() != 3*256+4*sheetGap || b.Dy() != 2*256+3*sheetGap {
		t.Fatalf("sheet size = %v", b)
	}
	if sheet.Summary == nil || sheet.Summary.Kind != "cad" || sheet.Summary.Triangles == 0 || !sheet.Summary.HasBounds {
		t.Fatalf("unexpected summary: %+v", sheet.Summary)
	}

	// Single custom orbit angle with wireframe shading and grid.
	single, err := k.RenderModel(t.Context(), cadPath, scenraview.ModelRenderOptions{
		Views:   []scenraview.ModelView{{Camera: flowfile.Camera{Azimuth: 45, Elevation: 25}}},
		Size:    200,
		Shading: "wireframe",
		Grid:    true,
	})
	if err != nil || single.Pending || single.Image == nil {
		t.Fatalf("single angle render failed: %v %+v", err, single.Diagnostics)
	}
	if b := single.Image.Bounds(); b.Dx() != 200 || b.Dy() != 200 {
		t.Fatalf("single angle size = %v", b)
	}

	// Slow full build returns Pending=true without cancelling the background build; follow-up call gets the finished PNG.
	gate := make(chan struct{})
	var builds atomic.Int32
	slow := New(t.TempDir())
	slow.renderWait = 40 * time.Millisecond
	slow.buildFull = func(ctx context.Context, p string, opts kiln.BuildOptions) (*kiln.BuildResult, error) {
		builds.Add(1)
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return kiln.Build(ctx, p, opts)
	}
	first, err := slow.RenderModel(t.Context(), cadPath, scenraview.ModelRenderOptions{Views: []scenraview.ModelView{{Name: "front"}}, Size: 160})
	if err != nil || !first.Pending || first.Image != nil {
		t.Fatalf("slow build first call: pending=%v img=%v err=%v", first.Pending, first.Image != nil, err)
	}
	close(gate)
	slow.renderWait = 10 * time.Second
	second, err := slow.RenderModel(t.Context(), cadPath, scenraview.ModelRenderOptions{Views: []scenraview.ModelView{{Name: "front"}}, Size: 160})
	if err != nil || second.Pending || second.Image == nil {
		t.Fatalf("slow build retry failed: pending=%v img=%v err=%v", second.Pending, second.Image != nil, err)
	}
	if builds.Load() != 1 {
		t.Fatalf("expected 1 shared build across pending + retry, got %d", builds.Load())
	}

	// Unparsable source returns structured diagnostics with line number.
	badPath := writeModel(t, dir, "bad.cad.yaml", "version: 1\nparts:\n  - primitive: [unclosed\n")
	badRes, err := k.RenderModel(t.Context(), badPath, scenraview.ModelRenderOptions{Size: 160})
	if err != nil || badRes.Image != nil || len(badRes.Diagnostics) == 0 {
		t.Fatalf("bad source render = err:%v img:%v diags:%+v", err, badRes.Image != nil, badRes.Diagnostics)
	}
}

func TestPendingModelPreviewKeepsTheRenderForARetry(t *testing.T) {
	var previews modelPreviews
	key := modelPreviewKey{build: &buildJob{}, options: "iso"}
	blocked, release := context.WithCancel(t.Context())
	defer release()
	want := image.NewRGBA(image.Rect(0, 0, 144, 144))
	draw := func(ctx context.Context) (scenraview.ModelRenderResult, error, map[string]stamp) {
		select {
		case <-blocked.Done():
			return scenraview.ModelRenderResult{Image: want}, nil, nil
		case <-ctx.Done():
			return scenraview.ModelRenderResult{}, ctx.Err(), nil
		}
	}
	deadline := make(chan time.Time)
	close(deadline)
	pending, err := previews.await(t.Context(), deadline, key, draw)
	if err != nil || !pending.Pending {
		t.Fatalf("busy renderer = pending:%v err:%v", pending.Pending, err)
	}
	release()
	unexpected := func(context.Context) (scenraview.ModelRenderResult, error, map[string]stamp) {
		return scenraview.ModelRenderResult{}, errors.New("retry started another render"), nil
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	finished, err := previews.await(t.Context(), timer.C, key, unexpected)
	if err != nil || finished.Pending || finished.Image != want {
		t.Fatalf("render retry = pending:%v err:%v", finished.Pending, err)
	}
}

func TestUnparsableSourceReportedWithLineWhileCanvasKeepsLastGoodModel(t *testing.T) {
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cadPath := writeModel(t, assetsDir, "mug.cad.yaml", slab("1.0"))
	designPath := writeModel(t, dir, "home.scenra", "design width=400 height=400\nbox class=\"p-5\"\n  model \"Mug\" src=assets/mug.cad.yaml class=\"h-64\"\nend\n")
	k := New(t.TempDir())
	var e *scenraview.Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = scenraview.New(cx, scenraview.Options{Models: k})
		return scenraview.Window{Editor: e}
	})
	app.Post(func() { _ = e.OpenPath(designPath) })
	app.Settle()

	m := scenraview.Model{File: cadPath, Camera: flowfile.DefaultCamera}
	deadline := time.Now().Add(20 * time.Second)
	for {
		if img, _ := k.kept.of(m, m.Camera); img != nil && drawn(img) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("initial good model picture was not kept")
		}
		time.Sleep(25 * time.Millisecond)
		app.Settle()
	}
	beforeImg, _ := k.kept.of(m, m.Camera)
	beforePixels := drawn(beforeImg)

	// Overwrite with unparsable YAML and verify its file and line are reported.
	writeModel(t, assetsDir, "mug.cad.yaml", "version: 1\nname: mug\n\tparts: []\n")
	time.Sleep(3 * watchEvery)
	app.Settle()

	// CheckWith reports the parse error with its line number.
	report, found, err := scenraview.CheckedWith(dir, scenraview.CheckOptions{Models: k})
	if err != nil || !found {
		t.Fatalf("CheckedWith failed: found=%v err=%v\n%s", found, err, report)
	}
	if !strings.Contains(report, "assets/mug.cad.yaml:2: error:") {
		t.Fatalf("expected parse error with line number in:\n%s", report)
	}
	// The canvas still keeps the last good model picture.
	afterImg, _ := k.kept.of(m, m.Camera)
	if afterImg == nil || drawn(afterImg) != beforePixels {
		t.Fatalf("last good model picture was lost after parse error")
	}
}

func TestRenderSupportsLookdevParamsSceneCameraAndCutscene(t *testing.T) {
	dir := t.TempDir()
	k := New(t.TempDir())

	// Parametric CAD with params override and lookdev shading/grid/floor.
	paramCAD := writeModel(t, dir, "block.cad.yaml", `version: 1
name: block
units: m
params:
  w: 0.4
parts:
  - name: block
    primitive: box
    size: [w, 0.4, 0.4]
`)
	baseImg, err := k.Render(t.Context(), scenraview.Model{
		File:     paramCAD,
		Camera:   flowfile.Camera{Azimuth: 0, Elevation: 0},
		Lighting: "studio",
		Shading:  "clay",
		Floor:    true,
	}, 120, 120)
	if err != nil || drawn(baseImg) == 0 {
		t.Fatalf("clay render failed: err=%v pixels=%d", err, drawn(baseImg))
	}
	wideImg, err := k.Render(t.Context(), scenraview.Model{
		File:    paramCAD,
		Camera:  flowfile.Camera{Azimuth: 0, Elevation: 0},
		Shading: "wireframe",
		Grid:    true,
		Params:  map[string]float64{"w": 2.0},
	}, 120, 120)
	if err != nil || drawn(wideImg) == 0 {
		t.Fatalf("wireframe+params render failed: err=%v pixels=%d", err, drawn(wideImg))
	}

	// Scene with a named camera and a cutscene animation.
	scenePath := writeModel(t, dir, "stage.scene.yaml", `version: 4
name: stage
layers:
  - name: main
    objects:
      - id: hero_cam
        camera:
          projection: perspective
          fov: 45
          current: true
        x: 0
        y: 0.5
        posZ: 5
      - id: sun
        light:
          kind: directional
          intensity: 2
        rotX: -0.7
        rotY: 0.5
      - id: box1
        mesh: box
        x: 0
        y: 0.5
        posZ: 0
`)
	writeModel(t, dir, "move.animation.yaml", `type: animation
version: 1
name: Move
length: 1
loop: true
tracks:
  - target: box1
    property: x
    keys:
      - {time: 0, value: -0.6}
      - {time: 1, value: 0.6}
`)
	cutPath := writeModel(t, dir, "walk.cutscene.yaml", `version: 2
kind: timeline
scene: stage.scene.yaml
length: 1s
tracks:
  - id: move
    kind: animation
    target: box1
    clips:
      - {start: 0s, duration: 1s, animation: move.animation.yaml}
`)

	// CheckModelAnim validates scene + cutscene cleanly.
	probs, err := k.CheckModelAnim(t.Context(), scenePath, cutPath)
	if err != nil {
		t.Fatalf("CheckModelAnim error: %v", err)
	}
	for _, p := range probs {
		if p.Severity == "" || p.Severity == "error" {
			t.Fatalf("CheckModelAnim reported unexpected error: %+v", p)
		}
	}

	// Render with scene-camera and cutscene posed at t=0 and t=0.5.
	frame0, err := k.Render(t.Context(), scenraview.Model{
		File:        scenePath,
		SceneCamera: "hero_cam",
		Anim:        cutPath,
		AnimTime:    0,
	}, 120, 120)
	if err != nil || drawn(frame0) == 0 {
		t.Fatalf("scene+anim t=0 render failed: err=%v pixels=%d", err, drawn(frame0))
	}
	frameMid, err := k.Render(t.Context(), scenraview.Model{
		File:        scenePath,
		SceneCamera: "hero_cam",
		Anim:        cutPath,
		AnimTime:    0.5,
	}, 120, 120)
	if err != nil || drawn(frameMid) == 0 {
		t.Fatalf("scene+anim t=0.5 render failed: err=%v pixels=%d", err, drawn(frameMid))
	}
	if slices.Equal(frame0.Pix, frameMid.Pix) {
		t.Fatal("cutscene frames at t=0 and t=0.5 rendered identically")
	}

	// RenderModel with scene_camera, anim and summary cameras.
	res, err := k.RenderModel(t.Context(), scenePath, scenraview.ModelRenderOptions{
		SceneCamera: "hero_cam",
		Anim:        cutPath,
		AnimTime:    0.5,
		Size:        160,
	})
	if err != nil || res.Image == nil || res.Summary == nil {
		t.Fatalf("RenderModel scene+anim failed: err=%v img=%v sum=%v diags=%+v", err, res.Image != nil, res.Summary, res.Diagnostics)
	}
	if !slices.Contains(res.Summary.Cameras, "hero_cam") {
		t.Fatalf("Summary.Cameras = %v, want hero_cam", res.Summary.Cameras)
	}
}

func TestRenderDraftSkipsCADAndDrawsAssembly(t *testing.T) {
	dir := t.TempDir()
	cad := writeModel(t, dir, "slab.cad.yaml", slab("1.0"))
	asm := writeModel(t, dir, "stand.assembly.yaml", stand)
	k := New(t.TempDir())

	// CAD has no separate draft stage, so RenderDraft returns (nil, nil).
	img, err := k.RenderDraft(t.Context(), scenraview.Model{File: cad, Camera: flowfile.DefaultCamera}, 120, 80)
	if err != nil || img != nil {
		t.Fatalf("CAD RenderDraft = (%v, %v), want (nil, nil)", img != nil, err)
	}

	// Assemblies render a draft picture directly.
	img, err = k.RenderDraft(t.Context(), scenraview.Model{File: asm, Camera: flowfile.DefaultCamera}, 120, 80)
	if err != nil || img == nil || drawn(img) == 0 {
		t.Fatalf("assembly RenderDraft = (%v, %v)", img != nil, err)
	}

	// Respects already-cancelled context immediately.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := k.RenderDraft(ctx, scenraview.Model{File: asm, Camera: flowfile.DefaultCamera}, 120, 80); err == nil {
		t.Fatal("RenderDraft ignored cancelled context")
	}
}
