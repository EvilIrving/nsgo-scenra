package scenraview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestExportDialogHelpers(t *testing.T) {
	if n, ok := exportDlgParseMaxBytes(""); !ok || n != 0 {
		t.Fatalf("empty max bytes = (%d, %v), want (0, true)", n, ok)
	}
	if n, ok := exportDlgParseMaxBytes("491520"); !ok || n != 491520 {
		t.Fatalf("491520 = (%d, %v)", n, ok)
	}
	if _, ok := exportDlgParseMaxBytes("-5"); ok {
		t.Fatal("negative max bytes should fail")
	}

	pngMsg := "Rendered home (100×200 points, 200×400 pixels) to /tmp/my folder/home.png. Read this PNG file to inspect it."
	if got := exportDlgParseOutputPath(pngMsg); got != "/tmp/my folder/home.png" {
		t.Fatalf("parse png path = %q", got)
	}
	jpgMsg := "Rendered home (100×200 points, 200×400 pixels) to /tmp/home.jpg. Read this JPEG file to inspect it."
	if got := exportDlgParseOutputPath(jpgMsg); got != "/tmp/home.jpg" {
		t.Fatalf("parse jpg path = %q", got)
	}
	svgMsg := "Exported icon (120 bytes) to /tmp/icon.svg."
	if got := exportDlgParseOutputPath(svgMsg); got != "/tmp/icon.svg" {
		t.Fatalf("parse svg path = %q", got)
	}

	f, err := flowfile.Parse("design first name=\"First\"\ntext \"One\"\n\ndesign second name=\"Second\"\ntext \"Two\"\n")
	if err != nil {
		t.Fatal(err)
	}
	items := exportDlgBatchItems("screens/onboarding.scenra", f)
	if len(items) != 2 || items[0].stem != "onboarding-first" || items[1].stem != "onboarding-second" {
		t.Fatalf("unexpected batch items: %+v", items)
	}
	chart, err := flowfile.Parse("flow main\nnode a \"Start\"\n\nflow alt\nnode b \"End\"\n")
	if err != nil {
		t.Fatal(err)
	}
	flowItems := exportDlgBatchItems("flows/signup.scenra", chart)
	if len(flowItems) != 2 || flowItems[0].stem != "signup-main" || flowItems[1].stem != "signup-alt" {
		t.Fatalf("unexpected flow batch items: %+v", flowItems)
	}
}

func TestExportDialogSingleAndBatchExports(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless captureFn test")
	}
	dir := folderOfFiles(t, map[string]string{
		"locales/en.yaml":      "title: Hello\n",
		"locales/zh-Hans.yaml": "title: 你好\n",
		"screens.scenra": `design first name="First" device=phone width=120 height=120
box class="w-[120px] h-[120px] bg-white dark:bg-zinc-900 p-2"
  text "Hello" key=title
end

design second name="Second" device=phone width=120 height=120
box class="w-[120px] h-[120px] bg-white dark:bg-zinc-900 p-2"
  text "Second"
end
`,
	})
	outDir := t.TempDir()

	var e *Editor
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{})
		open = core.NewSignal(cx, true)
		return core.View{
			Style:    core.Style{Width: core.Pt(1024), Height: core.Pt(768)},
			Children: []core.Node{Window{Editor: e}, exportDialog(cx, e, open)},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS}), nsgotest.Size(1024, 768))

	synthetic := testTransparentPNG(t, 120, 120)
	e.captureFn = func(_ *core.Scope, _ *core.Ref, _ core.Size, done func([]byte, error)) {
		done(synthetic, nil)
	}
	openPath(t, app, e, filepath.Join(dir, "screens.scenra"))
	app.WaitFor("id:export-dialog", 5*time.Second)

	// Switch to JPEG, Dark theme, @1x scale, and output into outDir.
	app.Press("id:export-format-jpeg")
	app.Press("id:export-theme-dark")
	app.Press("id:export-scale-1")
	app.Type("id:export-output", outDir)
	app.Press("id:export-confirm")
	app.WaitFor("id:export-result", 5*time.Second)

	expectedJPG := filepath.Join(outDir, "screens-first.jpg")
	if info, err := os.Stat(expectedJPG); err != nil || info.Size() == 0 {
		t.Fatalf("expected single JPEG at %s, err=%v", expectedJPG, err)
	}

	// Switch to PNG and export all screens in file into outDir.
	app.Press("id:export-format-png")
	app.Press("id:export-all")
	app.WaitUntil(5*time.Second, func() bool {
		for _, name := range []string{"screens-first.png", "screens-second.png"} {
			info, err := os.Stat(filepath.Join(outDir, name))
			if err != nil || info.Size() == 0 {
				return false
			}
		}
		return app.Exists("id:export-result")
	})

	// Invalid max bytes reports a clear error inside the dialog.
	app.Type("id:export-max-bytes", "bad")
	app.Press("id:export-confirm")
	app.WaitFor("id:export-error >> text:Max Bytes", 5*time.Second)
}
