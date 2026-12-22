package scenraview

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestMutateReadPatchAssetMoveDelete(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra":      "design\nbox\n  text \"One\"\nend\n",
		"flows/pay.scenra": "flow pay\nnode a \"Start\"\nnode b \"End\"\na -> b\n",
		"notes.txt":        "plain note\n",
	})
	outside := t.TempDir()
	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Folder: dir})
		return core.View{}
	})
	home := filepath.Join(dir, "home.scenra")
	openPath(t, app, e, home)

	// 1. readProjectFile reads live open doc, marks unsaved edits, reads disk files, rejects traversal/symlinks/large/binary.
	var text string
	var failed bool
	app.Post(func() { text, failed = e.readProjectFile("home.scenra") })
	app.Settle()
	if failed || !strings.Contains(text, `"One"`) {
		t.Fatalf("readProjectFile(home.scenra) = (%q, %v)", text, failed)
	}
	app.Post(func() {
		f, _ := flowfile.Parse("design\nbox\n  text \"Dirty\"\nend\n")
		e.shown().change(f, "")
		text, failed = e.readProjectFile("home.scenra")
	})
	app.Settle()
	if failed || !strings.Contains(text, "unsaved") || !strings.Contains(text, `"Dirty"`) {
		t.Fatalf("readProjectFile dirty = (%q, %v)", text, failed)
	}
	app.Post(func() {
		if err := e.store(e.shown()); err != nil {
			t.Fatal(err)
		}
		text, failed = e.readProjectFile("notes.txt")
	})
	app.Settle()
	if failed || text != "plain note\n" {
		t.Fatalf("readProjectFile(notes.txt) = (%q, %v)", text, failed)
	}
	bigPath := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(bigPath, make([]byte, maxReadFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, "bin.dat")
	if err := os.WriteFile(binPath, []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	app.Post(func() { text, failed = e.readProjectFile("big.txt") })
	app.Settle()
	if !failed || !strings.Contains(text, "read limit") {
		t.Fatalf("readProjectFile(big.txt) = (%q, %v)", text, failed)
	}
	app.Post(func() { text, failed = e.readProjectFile("bin.dat") })
	app.Settle()
	if !failed || !strings.Contains(text, "binary") {
		t.Fatalf("readProjectFile(bin.dat) = (%q, %v)", text, failed)
	}
	app.Post(func() { text, failed = e.readProjectFile("../secret.txt") })
	app.Settle()
	if !failed {
		t.Fatalf("expected traversal rejection, got %q", text)
	}
	if controlSymlink(t, outside, filepath.Join(dir, "escape")) {
		if err := os.WriteFile(filepath.Join(outside, "ext.txt"), []byte("nope"), 0o644); err != nil {
			t.Fatal(err)
		}
		app.Post(func() { text, failed = e.readProjectFile("escape/ext.txt") })
		app.Settle()
		if !failed || !strings.Contains(text, "link") {
			t.Fatalf("expected symlink escape rejection, got (%q, %v)", text, failed)
		}
	}

	// 2. patchDesignAsked updates open design atomically and respects dirty guard unless forced.
	var abs, said string
	var err error
	app.Post(func() {
		abs, said, err = e.patchDesignAsked("home.scenra", "", []flowfile.DesignPatchOp{
			{Op: "set_text", Path: "0.0", Value: "Patched"},
		}, false)
	})
	app.Settle()
	if err != nil || abs != home || !strings.Contains(said, "patched") {
		t.Fatalf("patchDesignAsked = (%q, %q, %v)", abs, said, err)
	}
	disk, _ := os.ReadFile(home)
	if !strings.Contains(string(disk), `"Patched"`) {
		t.Fatalf("patched disk content = %q", string(disk))
	}
	app.Post(func() {
		f, _ := flowfile.Parse("design\nbox\n  text \"Local\"\nend\n")
		e.shown().change(f, "")
		_, _, err = e.patchDesignAsked("home.scenra", "", []flowfile.DesignPatchOp{
			{Op: "set_text", Path: "0.0", Value: "Blocked"},
		}, false)
	})
	app.Settle()
	if err == nil || !strings.Contains(err.Error(), "has changes the user has not saved") {
		t.Fatalf("dirty patchDesignAsked = %v", err)
	}
	app.Post(func() {
		_, _, err = e.patchDesignAsked("home.scenra", "", []flowfile.DesignPatchOp{
			{Op: "set_text", Path: "0.0", Value: "Forced"},
		}, true)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("forced patchDesignAsked failed: %v", err)
	}
	disk, _ = os.ReadFile(home)
	if !strings.Contains(string(disk), `"Forced"`) {
		t.Fatalf("forced patched disk content = %q", string(disk))
	}

	// 3. patchFlowAsked patches a flow chart on disk cleanly.
	app.Post(func() {
		_, said, err = e.patchFlowAsked("flows/pay.scenra", "pay", []flowfile.FlowPatchOp{
			{Op: "add_node", ID: "c", Label: "Receipt"},
			{Op: "add_edge", From: "b", To: "c"},
		}, false)
	})
	app.Settle()
	if err != nil || !strings.Contains(said, "patched") {
		t.Fatalf("patchFlowAsked = (%q, %v)", said, err)
	}
	flowDisk, _ := os.ReadFile(filepath.Join(dir, "flows", "pay.scenra"))
	if !strings.Contains(string(flowDisk), "Receipt") || !strings.Contains(string(flowDisk), "b -> c") {
		t.Fatalf("patched flow = %q", string(flowDisk))
	}

	// 4. writeAssetAsked validates config/locale files, decodes base64 assets, blocks .scenra in assets/ and disallowed paths.
	app.Post(func() {
		_, _, err = e.writeAssetAsked("variables.yaml", []byte("modes:\n  brand: [coffee, tea]\nvariables:\n  ink: \"#111111\"\n"), false)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("writeAssetAsked(variables.yaml) = %v", err)
	}
	app.Post(func() {
		_, _, err = e.writeAssetAsked("motion.yaml", []byte("version: 1\nsprings:\n  snap:\n    stiffness: 200\n    ratio: 1\n"), false)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("writeAssetAsked(motion.yaml) = %v", err)
	}
	app.Post(func() {
		_, _, err = e.writeAssetAsked(".scenra-map.yaml", []byte("components:\n  btn:\n    swiftui:\n      symbol: PrimaryButton\n"), false)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("writeAssetAsked(.scenra-map.yaml) = %v", err)
	}
	libPath := filepath.Join(dir, LibraryFile)
	badLibYAML := "libraries:\n  - name: bad\n    path: ./bad\n    bogus: true\n"
	app.Post(func() {
		_, _, err = e.writeAssetAsked(LibraryFile, []byte(badLibYAML), false)
	})
	app.Settle()
	if err == nil {
		t.Fatalf("writeAssetAsked(%s) with invalid manifest succeeded, want error", LibraryFile)
	}
	if _, statErr := os.Stat(libPath); !os.IsNotExist(statErr) {
		t.Fatalf("invalid %s should not be written to disk, stat err = %v", LibraryFile, statErr)
	}
	validLibYAML := "libraries:\n  - name: kit\n    path: ../kit\n    include: [components, variables]\n"
	app.Post(func() {
		_, _, err = e.writeAssetAsked(LibraryFile, []byte(validLibYAML), false)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("writeAssetAsked(%s) = %v", LibraryFile, err)
	}
	gotLib, readErr := os.ReadFile(libPath)
	if readErr != nil || string(gotLib) != validLibYAML {
		t.Fatalf("written %s = (%q, %v), want %q", LibraryFile, string(gotLib), readErr, validLibYAML)
	}
	app.Post(func() {
		_, _, err = e.writeAssetAsked("locales/en.yaml", []byte("title: Home\n"), false)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("writeAssetAsked(locales/en.yaml) = %v", err)
	}
	rawAsset := []byte{1, 2, 3, 4}
	b64Asset := base64.StdEncoding.EncodeToString(rawAsset)
	app.Post(func() {
		_, _, err = e.writeAssetAsked("assets/data/sample.bin", []byte(b64Asset), true)
	})
	app.Settle()
	if err != nil {
		t.Fatalf("writeAssetAsked(assets/data/sample.bin) = %v", err)
	}
	gotAsset, _ := os.ReadFile(filepath.Join(dir, "assets", "data", "sample.bin"))
	if string(gotAsset) != string(rawAsset) {
		t.Fatalf("asset bytes = %v, want %v", gotAsset, rawAsset)
	}
	if runtime.GOOS != "windows" {
		if info, statErr := os.Stat(filepath.Join(dir, "assets", "data", "sample.bin")); statErr != nil || info.Mode().Perm() != 0o644 {
			t.Fatalf("asset mode = %v err=%v, want 0644", info.Mode().Perm(), statErr)
		}
	}
	for _, bad := range []struct {
		path string
		data string
	}{
		{"main.scenra", "design\n"},
		{"assets/evil.scenra", "design\n"},
		{"locales/sub/en.yaml", "a: b\n"},
		{"motion.yaml", "springs:\n  bad:\n    stiffness: -1\n"},
		{"variables.yaml", "not_a_key: true\n"},
		{"locales/en.yaml", "123bad: nope\n"},
		{".scenra-map.yaml", "unknown_field: 1\n"},
		{LibraryFile, badLibYAML},
		{"../outside.yaml", "a: b\n"},
	} {
		app.Post(func() { _, _, err = e.writeAssetAsked(bad.path, []byte(bad.data), false) })
		app.Settle()
		if err == nil {
			t.Fatalf("writeAssetAsked(%q, %q) succeeded, want error", bad.path, bad.data)
		}
		if bad.path == "main.scenra" && !strings.Contains(err.Error(), LibraryFile) {
			t.Fatalf("disallowed path error %q does not mention %s", err.Error(), LibraryFile)
		}
	}
	if gotLib, readErr = os.ReadFile(libPath); readErr != nil || string(gotLib) != validLibYAML {
		t.Fatalf("invalid %s overwrote existing manifest: (%q, %v)", LibraryFile, string(gotLib), readErr)
	}

	// 5. moveFileAsked moves open .scenra file and refuses overwriting existing destination unless forced.
	app.Post(func() { said, err = e.moveFileAsked("notes.txt", "notes-renamed.txt", false) })
	app.Settle()
	if err != nil || !strings.Contains(said, "moved") {
		t.Fatalf("moveFileAsked(notes.txt) = (%q, %v)", said, err)
	}
	app.Post(func() { said, err = e.moveFileAsked("notes-renamed.txt", "big.txt", false) })
	app.Settle()
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("overwrite without force = (%q, %v)", said, err)
	}
	app.Post(func() { said, err = e.moveFileAsked("home.scenra", "views/home.scenra", false) })
	app.Settle()
	if err != nil {
		t.Fatalf("moveFileAsked(open home.scenra) = %v", err)
	}
	movedHome := filepath.Join(dir, "views", "home.scenra")
	var shownPath string
	app.Post(func() { shownPath = e.shown().path })
	app.Settle()
	if shownPath != movedHome {
		t.Fatalf("shown path after move = %q, want %q", shownPath, movedHome)
	}

	// 6. deleteFileAsked rejects directories, deletes shown file cleanly, and resets active document.
	app.Post(func() { said, err = e.deleteFileAsked("views", false) })
	app.Settle()
	if err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("delete dir = (%q, %v)", said, err)
	}
	app.Post(func() { said, err = e.deleteFileAsked("views/home.scenra", false) })
	app.Settle()
	if err != nil || !strings.Contains(said, "deleted") {
		t.Fatalf("delete open file = (%q, %v)", said, err)
	}
	if _, statErr := os.Stat(movedHome); !os.IsNotExist(statErr) {
		t.Fatalf("deleted file still exists: %v", statErr)
	}
	var activeNil bool
	app.Post(func() {
		activeNil = e.active.GetUntracked() == nil
		shownPath = e.shown().path
	})
	app.Settle()
	if !activeNil {
		t.Fatalf("expected active doc cleared after deleting shown file, got %v", shownPath)
	}
}

func TestMutateWaitsForAgent(t *testing.T) {
	app, e, d := startAssistant(t)
	dir := folderOfFiles(t, map[string]string{"home.scenra": "design\ntext \"One\"\n"})
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	waitComposer(app)
	hold := make(chan struct{})
	d.script(reply{hold: hold, text: "Done."})
	send(app, "Wait")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })

	var err error
	app.Post(func() {
		_, _, err = e.patchDesignAsked("home.scenra", "", []flowfile.DesignPatchOp{
			{Op: "set_text", Path: "0", Value: "Two"},
		}, false)
	})
	app.Settle()
	if err == nil || !strings.Contains(err.Error(), "an agent is at work") {
		t.Fatalf("patch while agent works = %v", err)
	}
	app.Post(func() { _, err = e.moveFileAsked("home.scenra", "moved.scenra", false) })
	app.Settle()
	if err == nil || !strings.Contains(err.Error(), "an agent is at work") {
		t.Fatalf("move while agent works = %v", err)
	}
	app.Post(func() { _, err = e.deleteFileAsked("home.scenra", false) })
	app.Settle()
	if err == nil || !strings.Contains(err.Error(), "an agent is at work") {
		t.Fatalf("delete while agent works = %v", err)
	}
	close(hold)
	app.WaitFor("text:Done.", 5*time.Second)
}
