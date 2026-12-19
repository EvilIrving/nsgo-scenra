package scenraview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: 0x33, G: 0x88, B: 0xdd, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func extractRenderedPath(t *testing.T, text string) string {
	t.Helper()
	m := regexp.MustCompile(`to ([^\s]+\.png)\.`).FindStringSubmatch(text)
	if len(m) < 2 {
		t.Fatalf("no png path in %q", text)
	}
	return m[1]
}

func TestServerGetImage(t *testing.T) {
	srv, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })

	dir := folderOfFiles(t, map[string]string{
		"main.scenra": "design device=desktop\n" +
			"box class=\"p-4 gap-3\"\n" +
			"  text \"Hello\" class=\"text-lg font-bold\"\n" +
			"  box class=\"w-[120px] h-[40px] bg-blue-500 rounded\"\n" +
			"    text \"Action\"\n" +
			"  end\n" +
			"end\n",
		"multi.scenra": "design first\n" +
			"text \"One\"\n" +
			"design second\n" +
			"text \"Two\"\n",
		"components/btn.scenra": "component\n" +
			"box class=\"px-4 py-2 bg-blue-500\" name=root\n" +
			"  text \"Click\"\n" +
			"end\n" +
			"variant primary root.class=\"bg-green-500\"\n",
		"flows/checkout.scenra": "flow\n" +
			"node a \"Start\"\n" +
			"node b \"Done\"\n" +
			"a -> b\n",
	})

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		srv.Attach(e)
		return Window{Editor: e}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(1280, 800))
	wantPNG := testPNG(t, 240, 80)
	var capturedSizes []core.Size
	if nsgotest.Target() == "" {
		e.captureFn = func(_ *core.Scope, _ *core.Ref, sz core.Size, done func([]byte, error)) {
			capturedSizes = append(capturedSizes, sz)
			done(wantPNG, nil)
		}
	}
	openPath(t, app, e, dir)

	call := func(args map[string]any) (string, bool) {
		args["tab"] = e.ID()
		var out string
		var failed bool
		var callErr error
		done := make(chan struct{})
		go func() {
			out, failed, callErr = mcp.CallTool(context.Background(), srv.Agent(), ToolImage, args)
			close(done)
		}()
		app.WaitUntil(5*time.Second, func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		if callErr != nil {
			t.Fatal(callErr)
		}
		return out, failed
	}

	// Render a full design.
	out, failed := call(map[string]any{"path": "main.scenra"})
	if failed {
		t.Fatalf("get_image(main.scenra) failed: %s", out)
	}
	p := extractRenderedPath(t, out)
	t.Cleanup(func() { os.Remove(p) })
	if got := RenderedPNG(out); got != p {
		t.Fatalf("RenderedPNG(%q) = %q, want %q", out, got, p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read rendered png %s: %v", p, err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		t.Fatalf("invalid png at %s: cfg=%+v err=%v", p, cfg, err)
	}

	// Render a specific element layer (0.1 -> the 120x40 box).
	out, failed = call(map[string]any{"path": "main.scenra", "element": "0.1"})
	if failed {
		t.Fatalf("get_image(main.scenra, element=0.1) failed: %s", out)
	}
	if !strings.Contains(out, "element 0.1") {
		t.Fatalf("expected element 0.1 in %q", out)
	}
	p2 := extractRenderedPath(t, out)
	t.Cleanup(func() { os.Remove(p2) })
	data2, err := os.ReadFile(p2)
	if err != nil {
		t.Fatalf("read rendered element png %s: %v", p2, err)
	}
	if cfg2, err := png.DecodeConfig(bytes.NewReader(data2)); err != nil || cfg2.Width <= 0 || cfg2.Height <= 0 {
		t.Fatalf("invalid element png at %s: cfg=%+v err=%v", p2, cfg2, err)
	}

	// Render a component variant.
	paths := []string{"components/btn.scenra"}
	if native := filepath.FromSlash(paths[0]); native != paths[0] {
		paths = append(paths, native)
	}
	for _, path := range paths {
		out, failed = call(map[string]any{"path": path, "variant": "primary"})
		if failed {
			t.Fatalf("get_image(%q, variant=primary) failed: %s", path, out)
		}
		p := extractRenderedPath(t, out)
		t.Cleanup(func() { os.Remove(p) })
	}

	// Multi-design file without design ID returns a helpful error listing IDs.
	out, failed = call(map[string]any{"path": "multi.scenra"})
	if !failed || !strings.Contains(out, "first") || !strings.Contains(out, "second") {
		t.Fatalf("multi-design without design ID = (%q, %v), want error naming first and second", out, failed)
	}
	// Multi-design file with design ID succeeds.
	out, failed = call(map[string]any{"path": "multi.scenra", "design": "second"})
	if failed {
		t.Fatalf("multi-design with design=second failed: %s", out)
	}
	p4 := extractRenderedPath(t, out)
	t.Cleanup(func() { os.Remove(p4) })

	// Error cases.
	if out, failed := call(map[string]any{"path": "missing.scenra"}); !failed || !strings.Contains(out, "no Scenra file") {
		t.Fatalf("missing file = (%q, %v)", out, failed)
	}
	if out, failed := call(map[string]any{"path": "main.scenra", "element": "9.9"}); !failed || !strings.Contains(out, "no element 9.9") {
		t.Fatalf("missing element = (%q, %v)", out, failed)
	}
	if out, failed := call(map[string]any{"path": "flows/checkout.scenra"}); !failed || !strings.Contains(out, "no design or component") {
		t.Fatalf("flow file = (%q, %v)", out, failed)
	}
	if nsgotest.Target() == "" {
		if want := 3 + len(paths); len(capturedSizes) != want {
			t.Fatalf("headless captures = %v, want %d captures", capturedSizes, want)
		}
		// Element 0.1 is w-[120px] h-[40px], so its capture window must be 120x40.
		if capturedSizes[1].Width != 120 || capturedSizes[1].Height != 40 {
			t.Fatalf("element 0.1 capture size = %+v, want 120x40", capturedSizes[1])
		}
	}
}

func TestUserExportPNG(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless SaveFile test")
	}
	dir := folderOfFiles(t, map[string]string{
		"main.scenra": "design device=desktop\n" +
			"box class=\"p-4 gap-3\"\n" +
			"  text \"Hello\" class=\"text-lg\"\n" +
			"  box class=\"w-[120px] h-[40px] bg-blue-500\"\n" +
			"    text \"Button\"\n" +
			"  end\n" +
			"end\n",
		"flows/pay.scenra": "flow\n" +
			"node a \"Cart\"\n" +
			"node b \"Paid\"\n" +
			"a -> b\n",
	})
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		return Window{Editor: e}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(1280, 800))
	wantPNG := testPNG(t, 16, 16)
	e.captureFn = func(_ *core.Scope, _ *core.Ref, _ core.Size, done func([]byte, error)) {
		done(wantPNG, nil)
	}
	outDir := t.TempDir()
	app.SaveFile = func(r nsgotest.FileSave) string {
		dst := filepath.Join(outDir, r.Name)
		_ = os.WriteFile(dst, r.Data, 0o600)
		return dst
	}

	if core.Untracked(e.cx, e.CanExportPNG) {
		t.Fatal("CanExportPNG true before opening a folder")
	}

	openPath(t, app, e, filepath.Join(dir, "main.scenra"))
	app.WaitFor("id:design-export-png", 3*time.Second)

	if !core.Untracked(e.cx, e.CanExportPNG) {
		t.Fatal("CanExportPNG false with design open")
	}

	// 1. Export whole design via toolbar button.
	app.Press("id:design-export-png")
	app.WaitUntil(3*time.Second, func() bool { return len(app.Saves) == 1 })
	if app.Saves[0].Name != "main.png" || app.Saves[0].MIME != "image/png" || !bytes.Equal(app.Saves[0].Data, wantPNG) {
		t.Fatalf("design export save = %+v", app.Saves[0])
	}

	// 2. Export a specific layer via ExportLayerPNG.
	app.Post(func() { e.ExportLayerPNG("0/0.1") })
	app.WaitUntil(3*time.Second, func() bool { return len(app.Saves) == 2 })
	if app.Saves[1].Name != "main-0.1.png" || !bytes.Equal(app.Saves[1].Data, wantPNG) {
		t.Fatalf("layer export save = %+v", app.Saves[1])
	}

	// 3. Export selected element via ExportSelectedPNG.
	app.Post(func() {
		e.shown().element.Set("0/0.0")
		e.ExportSelectedPNG()
	})
	app.WaitUntil(3*time.Second, func() bool { return len(app.Saves) == 3 })
	if app.Saves[2].Name != "main-0.0.png" || !bytes.Equal(app.Saves[2].Data, wantPNG) {
		t.Fatalf("selected export save = %+v", app.Saves[2])
	}

	// 4. Open flow file and export flow chart to PNG.
	app.Press("id:tab-flows")
	app.Press("id:files >> label:pay")
	app.WaitFor("id:flow-export-png", 3*time.Second)
	app.Press("id:flow-export-png")
	app.WaitUntil(3*time.Second, func() bool { return len(app.Saves) == 4 })
	if app.Saves[3].Name != "pay.png" || app.Saves[3].MIME != "image/png" || !bytes.Equal(app.Saves[3].Data, wantPNG) {
		t.Fatalf("flow export save = %+v", app.Saves[3])
	}
}

// TestACaptureWaitsForItsImages holds a capture until every image counted has loaded or failed, each once, or until the wait's limit when one never ends.
func TestACaptureWaitsForItsImages(t *testing.T) {
	var cx *core.Scope
	app := nsgotest.Start(t, func(c *core.Scope) core.Node {
		cx = c
		return core.View{}
	})
	ran := 0
	count := func() { ran++ }

	var none imageLoads
	none.wait(cx, time.Hour, count)
	if ran != 1 {
		t.Fatalf("with no image loading, the capture ran %d times, want 1", ran)
	}

	var two imageLoads
	first, second := two.add(), two.add()
	two.wait(cx, time.Hour, count)
	first()
	first()
	if ran != 1 {
		t.Fatalf("with one of two images loaded, though told twice, the capture ran %d times, want still 1", ran)
	}
	second()
	if ran != 2 {
		t.Fatalf("with both images loaded, the capture ran %d times in all, want 2", ran)
	}

	var stuck imageLoads
	never := stuck.add()
	app.Post(func() { stuck.wait(cx, 10*time.Millisecond, count) })
	app.WaitUntil(5*time.Second, func() bool { return ran == 3 })
	late := false
	app.Post(func() { never(); late = true })
	app.WaitUntil(5*time.Second, func() bool { return late })
	if ran != 3 {
		t.Fatalf("an image loading after the limit ran the capture again: %d runs, want 3", ran)
	}

	var plain *imageLoads
	if plain.add() != nil {
		t.Fatal("a drawing that is no capture counts its images")
	}
}

// TestACaptureDrawsOutsideTheDisplays places a capture where no display shows it, with only its empty strip inside one, the sharpest that has room beside it.
func TestACaptureDrawsOutsideTheDisplays(t *testing.T) {
	display := func(x, y, w, h core.Points, scale float32) core.DisplayInfo {
		return core.DisplayInfo{Frame: core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: w, Height: h}}, Scale: scale}
	}
	size := core.Size{Width: 400, Height: 3000}
	for name, tc := range map[string]struct {
		displays []core.DisplayInfo
		x, y, at core.Points
	}{
		"one":                     {[]core.DisplayInfo{display(0, 0, 1440, 900, 2)}, -400, 0, 0},
		"one to the left":         {[]core.DisplayInfo{display(0, 0, 1440, 900, 2), display(-1920, 0, 1920, 1080, 1)}, 1439, 0, 1},
		"a sharper one beside":    {[]core.DisplayInfo{display(0, 0, 1920, 1080, 1), display(1920, 100, 1440, 900, 2)}, 3359, 100, 1},
		"a sharper one enclosed":  {[]core.DisplayInfo{display(0, 0, 1440, 900, 2), display(-1920, 0, 1920, 1080, 1), display(1440, 0, 1920, 1080, 1)}, -2320, 0, 0},
		"none the platform tells": {nil, -20000, -20000, 0},
	} {
		frame, at := captureFrame(tc.displays, size)
		if want := (core.WindowFrame{Move: true, X: tc.x, Y: tc.y, Width: 401, Height: 3000}); frame != want || at != (core.Point{X: tc.at}) {
			t.Errorf("%s: frame %+v drawing at %+v, want %+v at %v", name, frame, at, want, tc.at)
		}
	}
}
