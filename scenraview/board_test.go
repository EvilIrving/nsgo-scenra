package scenraview

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func almostEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestBoardCameraInverseAndZoomAt(t *testing.T) {
	cases := []BoardCamera{
		{X: 0, Y: 0, Zoom: 1},
		{X: 120, Y: -85, Zoom: 2.5},
		{X: -400, Y: 260, Zoom: 0.25},
		{X: 15, Y: 30, Zoom: 0}, // zero zoom falls back to 1
	}
	for i, cam := range cases {
		wx, wy := cam.ScreenToWorld(342.5, 198.25)
		sx, sy := cam.WorldToScreen(wx, wy)
		if !almostEq(sx, 342.5, 1e-6) || !almostEq(sy, 198.25, 1e-6) {
			t.Fatalf("case %d: round-trip screen=(%g,%g) want (342.5,198.25)", i, sx, sy)
		}
	}

	// ZoomAt must keep the world point under cursor fixed.
	cam := BoardCamera{X: 40, Y: -20, Zoom: 1.2}
	cursorX, cursorY := 512.0, 320.0
	wxBefore, wyBefore := cam.ScreenToWorld(cursorX, cursorY)
	cam.ZoomAt(cursorX, cursorY, 1.75)
	wxAfter, wyAfter := cam.ScreenToWorld(cursorX, cursorY)
	if !almostEq(wxBefore, wxAfter, 1e-9) || !almostEq(wyBefore, wyAfter, 1e-9) {
		t.Fatalf("ZoomAt shifted world point under cursor: before=(%g,%g) after=(%g,%g)", wxBefore, wyBefore, wxAfter, wyAfter)
	}

	// Clamping to [0.08, 6.0].
	cam.ZoomAt(0, 0, 1000)
	if cam.Zoom != boardMaxZoom {
		t.Fatalf("max zoom = %g, want %g", cam.Zoom, boardMaxZoom)
	}
	cam.ZoomAt(0, 0, 1e-6)
	if cam.Zoom != boardMinZoom {
		t.Fatalf("min zoom = %g, want %g", cam.Zoom, boardMinZoom)
	}
}

func TestBoardCameraFitRectAndVisibleWorldRect(t *testing.T) {
	var cam BoardCamera
	cam.FitRect(1000, 500, 1200, 800, 100)
	// Available = 1000 x 600, so zoom = min(1000/1000, 600/500) = 1.0.
	if !almostEq(cam.Zoom, 1.0, 1e-9) {
		t.Fatalf("FitRect zoom = %g, want 1", cam.Zoom)
	}
	sx0, sy0 := cam.WorldToScreen(0, 0)
	sx1, sy1 := cam.WorldToScreen(1000, 500)
	if !almostEq(sx0, 100, 1e-9) || !almostEq(sx1, 1100, 1e-9) {
		t.Fatalf("FitRect x span = (%g,%g), want (100,1100)", sx0, sx1)
	}
	if !almostEq(sy0, 150, 1e-9) || !almostEq(sy1, 650, 1e-9) {
		t.Fatalf("FitRect y span = (%g,%g), want (150,650)", sy0, sy1)
	}

	vr := cam.VisibleWorldRect(1200, 800)
	if !almostEq(vr.X, -100, 1e-9) || !almostEq(vr.Y, -150, 1e-9) ||
		!almostEq(vr.W, 1200, 1e-9) || !almostEq(vr.H, 800, 1e-9) {
		t.Fatalf("VisibleWorldRect = %+v", vr)
	}
}

func TestVisibleBoardItemsCulling(t *testing.T) {
	b := &flowfile.Board{
		Version: 1,
		Items: []flowfile.BoardItem{
			{Path: "home.scenra", X: 0, Y: 0, W: 390, H: 844},
			{Path: "edge.scenra", X: 1050, Y: 0, W: 390, H: 844},
			{Path: "far.scenra", X: 4000, Y: 0, W: 390, H: 844},
			{Path: "hidden.scenra", X: 10, Y: 10, W: 100, H: 100, Hidden: true},
		},
	}
	view := BoardRect{X: 0, Y: 0, W: 1000, H: 800}

	gotNoPad := visibleBoardItems(b, view, 0)
	if len(gotNoPad) != 1 || gotNoPad[0].Path != "home.scenra" {
		t.Fatalf("visible without pad = %+v, want only home.scenra", gotNoPad)
	}

	gotPad := visibleBoardItems(b, view, 100)
	if len(gotPad) != 2 || gotPad[0].Path != "home.scenra" || gotPad[1].Path != "edge.scenra" {
		t.Fatalf("visible with pad=100 = %+v, want home.scenra and edge.scenra", gotPad)
	}
}

func TestLoadOrInitBoardMergesWithoutShiftingAndSaveAtomic(t *testing.T) {
	root := t.TempDir()
	initial := []flowfile.BoardItem{
		{Path: "screens/a.scenra", W: 390, H: 844, Section: "Main"},
		{Path: "screens/b.scenra", W: 390, H: 844, Section: "Main"},
	}

	// Missing file initializes non-overlapping layout.
	b := loadOrInitBoard(root, initial)
	if len(b.Items) != 2 {
		t.Fatalf("init item count = %d, want 2", len(b.Items))
	}
	if b.Items[0].X+b.Items[0].W > b.Items[1].X {
		t.Fatalf("initial layout overlaps: %+v vs %+v", b.Items[0], b.Items[1])
	}

	// Simulate user moving screens/a.scenra and locking screens/b.scenra, then save.
	b.MoveItem("screens/a.scenra", 777, 333)
	b.Items[1].Locked = true
	if err := saveBoard(root, b); err != nil {
		t.Fatalf("saveBoard: %v", err)
	}

	// Confirm no temp files remain.
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != flowfile.BoardFile {
		t.Fatalf("unexpected files after saveBoard: %+v", entries)
	}

	// Re-read and merge a newly added file.
	merged := loadOrInitBoard(root, []flowfile.BoardItem{
		{Path: "screens/a.scenra", W: 390, H: 844, Section: "Main"},
		{Path: "screens/b.scenra", W: 390, H: 844, Section: "Main"},
		{Path: "screens/c.scenra", W: 390, H: 844, Section: "Extra"},
	})
	if len(merged.Items) != 3 {
		t.Fatalf("merged item count = %d, want 3", len(merged.Items))
	}
	if merged.Items[0].X != 777 || merged.Items[0].Y != 333 {
		t.Fatalf("existing moved item shifted: got (%g,%g) want (777,333)", merged.Items[0].X, merged.Items[0].Y)
	}
	if !merged.Items[1].Locked {
		t.Fatalf("existing locked flag was lost after reload")
	}
	// Newly added item must not overlap existing items and merged board must validate cleanly.
	if err := merged.Validate(); err != nil {
		t.Fatalf("merged Validate failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, flowfile.BoardFile))
	if err != nil {
		t.Fatalf("read saved board: %v", err)
	}
	if _, err := flowfile.ParseBoard(raw); err != nil {
		t.Fatalf("saved YAML failed ParseBoard: %v", err)
	}
}
