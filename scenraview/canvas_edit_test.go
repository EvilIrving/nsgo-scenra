package scenraview

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func canvasRect(x, y, w, h core.Points) core.Bounds {
	return core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: w, Height: h}}
}

func canvasParseFile(t *testing.T, src string) flowfile.File {
	t.Helper()
	f, err := flowfile.Parse(src)
	if err != nil {
		t.Fatalf("parse failed: %v\n%s", err, src)
	}
	return f
}

func TestCanvasMeasureGuides(t *testing.T) {
	t.Run("horizontal sibling gap left to right and reversed", func(t *testing.T) {
		a := canvasRect(20, 40, 80, 60)
		b := canvasRect(124, 50, 80, 40)
		g1 := canvasMeasureGuides(a, b)
		if len(g1) != 1 || !g1[0].horizontal || g1[0].distance != 24 || g1[0].x1 != 100 || g1[0].x2 != 124 || g1[0].y1 != 70 {
			t.Fatalf("unexpected guides a->b: %+v", g1)
		}
		g2 := canvasMeasureGuides(b, a)
		if len(g2) != 1 || !g2[0].horizontal || g2[0].distance != 24 || g2[0].x1 != 100 || g2[0].x2 != 124 || g2[0].y1 != 70 {
			t.Fatalf("unexpected guides b->a: %+v", g2)
		}
	})

	t.Run("vertical sibling gap", func(t *testing.T) {
		top := canvasRect(10, 20, 100, 40)
		bot := canvasRect(30, 76, 60, 40)
		guides := canvasMeasureGuides(top, bot)
		if len(guides) != 1 || guides[0].horizontal || guides[0].distance != 16 || guides[0].y1 != 60 || guides[0].y2 != 76 || guides[0].x1 != 60 {
			t.Fatalf("unexpected vertical guides: %+v", guides)
		}
	})

	t.Run("diagonally separated siblings", func(t *testing.T) {
		a := canvasRect(0, 0, 50, 50)
		b := canvasRect(70, 90, 40, 40)
		guides := canvasMeasureGuides(a, b)
		if len(guides) != 2 {
			t.Fatalf("expected 2 guides, got %+v", guides)
		}
		if !guides[0].horizontal || guides[0].distance != 20 || guides[1].horizontal || guides[1].distance != 40 {
			t.Fatalf("unexpected diagonal guides: %+v", guides)
		}
	})

	t.Run("touching siblings emit no guide", func(t *testing.T) {
		a := canvasRect(0, 0, 50, 50)
		b := canvasRect(50, 0, 50, 50)
		if guides := canvasMeasureGuides(a, b); len(guides) != 0 {
			t.Fatalf("expected no guides for touching siblings, got %+v", guides)
		}
	})

	t.Run("nested parent and child in both directions", func(t *testing.T) {
		outer := canvasRect(10, 20, 200, 100)
		inner := canvasRect(26, 32, 160, 68)
		want := []int{16, 24, 12, 20}
		for name, pair := range map[string][2]core.Bounds{
			"hover parent": {inner, outer},
			"hover child":  {outer, inner},
		} {
			guides := canvasMeasureGuides(pair[0], pair[1])
			if len(guides) != len(want) {
				t.Fatalf("%s: expected %d guides, got %+v", name, len(want), guides)
			}
			for i, w := range want {
				if guides[i].distance != w {
					t.Fatalf("%s: guide[%d] = %+v, want distance %d", name, i, guides[i], w)
				}
			}
		}
	})

	t.Run("partial overlap emits edge offsets", func(t *testing.T) {
		a := canvasRect(0, 0, 100, 100)
		b := canvasRect(40, 20, 80, 90)
		guides := canvasMeasureGuides(a, b)
		if len(guides) != 4 {
			t.Fatalf("expected 4 edge offsets, got %+v", guides)
		}
		want := []int{40, 20, 20, 10}
		for i, w := range want {
			if guides[i].distance != w {
				t.Fatalf("offset[%d] = %+v, want %d", i, guides[i], w)
			}
		}
	})
}

func TestCanvasSetClassDimAndSize(t *testing.T) {
	cases := []struct {
		name  string
		class string
		axis  rune
		px    int
		want  string
	}{
		{"replace bare width in place", "w-40 h-20 bg-card", 'w', 180, "w-[180px] h-20 bg-card"},
		{"replace w-full", "p-4 w-full", 'w', 320, "p-4 w-[320px]"},
		{"preserve variants and min/max", "sm:w-20 min-w-10 max-w-80 hover:w-60 w-24", 'w', 120, "sm:w-20 min-w-10 max-w-80 hover:w-60 w-[120px]"},
		{"split size shorthand on width", "size-12 rounded-md", 'w', 100, "h-12 w-[100px] rounded-md"},
		{"split size shorthand on height", "size-12 rounded-md", 'h', 40, "w-12 h-[40px] rounded-md"},
		{"dedupe bare width tokens", "w-10 p-2 w-20", 'w', 96, "w-[96px] p-2"},
		{"clamp min", "w-40", 'w', 2, "w-[8px]"},
		{"clamp max", "h-40", 'h', 9999, "h-[4000px]"},
		{"append when absent", "rounded-lg", 'h', 64, "rounded-lg h-[64px]"},
		{"no-op keeps exact class", "w-[120px] h-[80px]", 'w', 120, "w-[120px] h-[80px]"},
	}
	for _, tc := range cases {
		if got := canvasSetClassDim(tc.class, tc.axis, tc.px); got != tc.want {
			t.Errorf("%s: canvasSetClassDim(%q, %q, %d) = %q, want %q", tc.name, tc.class, tc.axis, tc.px, got, tc.want)
		}
	}

	f := canvasParseFile(t, "design\nbox class=\"w-40 h-20\"\n  use \"Card\"\n  box outlet=\"main\"\n    text \"Fallback\"\n  end\nend\n")
	w, h := 220, 96
	next, changed, err := canvasSetElementSize(f, "0/0", &w, &h)
	if err != nil || !changed {
		t.Fatalf("resize owned box = (%v, %v)", changed, err)
	}
	el, _ := elementOf(next, "0/0")
	if got := el.Attr("class"); got != "w-[220px] h-[96px]" {
		t.Fatalf("resized class = %q", got)
	}
	if _, changed, err := canvasSetElementSize(next, "0/0", &w, &h); err != nil || changed {
		t.Fatalf("unchanged resize = (%v, %v), want (false, nil)", changed, err)
	}
	for _, badKey := range []string{"0/0.0:0", "0/0.1" + outletSep + "0", "0/0.1"} {
		if _, _, err := canvasSetElementSize(f, badKey, &w, nil); err == nil {
			t.Fatalf("expected resize refusal for %q", badKey)
		}
	}

	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "resize.scenra", "design\nbox class=\"w-40 h-20\"\nend\n"))
	app.WaitFor("id:design-camera-pointer", time.Second)
	app.Post(func() {
		d := e.shown()
		cur := d.doc.GetUntracked()
		w1, w2 := 160, 240
		n1, ch1, _ := canvasSetElementSize(cur, "0/0", &w1, nil)
		if ch1 {
			d.change(n1, canvasResizeGroup)
		}
		n2, ch2, _ := canvasSetElementSize(d.doc.GetUntracked(), "0/0", &w2, nil)
		if ch2 {
			d.change(n2, canvasResizeGroup)
		}
		canvasClearGroup(d, canvasResizeGroup)
		if el, _ := elementOf(d.doc.GetUntracked(), "0/0"); el.Attr("class") != "w-[240px] h-20" {
			t.Fatalf("after drag class = %q", el.Attr("class"))
		}
		e.Undo()
		if el, _ := elementOf(d.doc.GetUntracked(), "0/0"); el.Attr("class") != "w-40 h-20" {
			t.Fatalf("after single undo class = %q, want w-40 h-20", el.Attr("class"))
		}
	})
	app.Settle()
}

func TestCanvasObjectPositionAndFocal(t *testing.T) {
	parseCases := []struct {
		class  string
		wantX  int
		wantY  int
		wantOK bool
	}{
		{"", 50, 50, false},
		{"object-cover", 50, 50, false},
		{"object-center", 50, 50, true},
		{"object-top", 50, 0, true},
		{"object-bottom", 50, 100, true},
		{"object-left", 0, 50, true},
		{"object-right", 100, 50, true},
		{"object-top-left", 0, 0, true},
		{"object-bottom-right", 100, 100, true},
		{"object-[25%_75%]", 25, 75, true},
		{"object-[30%]", 30, 50, true},
		{"object-[left_20%]", 0, 20, true},
		{"sm:object-top object-contain", 50, 50, false},
		{"object-top object-[15%_85%]", 15, 85, true},
	}
	for _, tc := range parseCases {
		x, y, ok := canvasParseObjectPos(tc.class)
		if x != tc.wantX || y != tc.wantY || ok != tc.wantOK {
			t.Errorf("canvasParseObjectPos(%q) = (%d, %d, %v), want (%d, %d, %v)", tc.class, x, y, ok, tc.wantX, tc.wantY, tc.wantOK)
		}
	}

	setCases := []struct {
		class string
		x, y  int
		want  string
	}{
		{"rounded-xl", 30, 70, "rounded-xl object-cover object-[30%_70%]"},
		{"object-contain object-top", 20, 80, "object-contain object-[20%_80%]"},
		{"object-cover object-[50%_50%]", 50, 50, "object-cover object-[50%_50%]"},
		{"object-cover object-left object-top", 10, 20, "object-cover object-[10%_20%]"},
		{"sm:object-top object-center", 40, 60, "sm:object-top object-[40%_60%] object-cover"},
		{"object-cover", -15, 140, "object-cover object-[0%_100%]"},
	}
	for _, tc := range setCases {
		if got := canvasSetObjectPos(tc.class, tc.x, tc.y); got != tc.want {
			t.Errorf("canvasSetObjectPos(%q, %d, %d) = %q, want %q", tc.class, tc.x, tc.y, got, tc.want)
		}
	}

	if x, y := canvasFocalAfterDrag(50, 50, 50, 25, 200, 100); x != 25 || y != 25 {
		t.Fatalf("drag right/down = (%d, %d), want (25, 25)", x, y)
	}
	if x, y := canvasFocalAfterDrag(50, 50, -500, -500, 200, 100); x != 100 || y != 100 {
		t.Fatalf("drag clamp high = (%d, %d), want (100, 100)", x, y)
	}
	if x, y := canvasFocalAfterDrag(50, 50, 500, 500, 200, 100); x != 0 || y != 0 {
		t.Fatalf("drag clamp low = (%d, %d), want (0, 0)", x, y)
	}
	if x, y := canvasFocalAfterDrag(35, 65, 100, 100, 0, 0); x != 35 || y != 65 {
		t.Fatalf("zero frame size = (%d, %d), want (35, 65)", x, y)
	}

	f := canvasParseFile(t, "design\nbox\n  image \"Hero\" src=\"assets/hero.png\" class=\"rounded-xl\"\n  image \"Empty\"\n  text \"Label\"\nend\n")
	next, changed, err := canvasSetImageFocal(f, "0/0.0", 20, 80)
	if err != nil || !changed {
		t.Fatalf("set focal = (%v, %v)", changed, err)
	}
	el, _ := elementOf(next, "0/0.0")
	if got := el.Attr("class"); got != "rounded-xl object-cover object-[20%_80%]" {
		t.Fatalf("focal class = %q", got)
	}
	for _, badKey := range []string{"0/0.1", "0/0.2", "0/0.0:0", "0/0.0" + outletSep + "0"} {
		if _, _, err := canvasSetImageFocal(f, badKey, 10, 10); err == nil {
			t.Fatalf("expected focal refusal for %q", badKey)
		}
	}
}

func TestCanvasQuickCreate(t *testing.T) {
	t.Run("insert into selected box vs root container vs root UI", func(t *testing.T) {
		withRootBox := canvasParseFile(t, "design\nbox class=\"flex-1\"\n  box class=\"p-2\"\n  end\n  text \"Title\"\nend\n")
		// Selected box inserts into that box.
		n1, k1, err := canvasInsertElement(withRootBox, "0/0.0", canvasQuickElement(canvasQuickText))
		if err != nil || k1 != "0/0.0.0" {
			t.Fatalf("insert into selected box = (%q, %v)", k1, err)
		}
		if el, ok := elementOf(n1, k1); !ok || el.Kind != "text" {
			t.Fatalf("inserted element = (%+v, %v)", el, ok)
		}
		// Non-box selected falls back to root container "0".
		n2, k2, err := canvasInsertElement(withRootBox, "0/0.1", canvasQuickElement(canvasQuickIcon))
		if err != nil || k2 != "0/0.2" {
			t.Fatalf("insert with text selected = (%q, %v)", k2, err)
		}
		if el, ok := elementOf(n2, k2); !ok || el.Kind != "icon" {
			t.Fatalf("inserted icon = (%+v, %v)", el, ok)
		}
		// Screen without leading non-outlet box appends directly to root UI.
		noBox := canvasParseFile(t, "design\ntext \"Solo\"\n")
		n3, k3, err := canvasInsertElement(noBox, "0/0", canvasQuickElement(canvasQuickBox))
		if err != nil || k3 != "0/1" {
			t.Fatalf("insert into root UI = (%q, %v)", k3, err)
		}
		if el, ok := elementOf(n3, k3); !ok || el.Kind != "box" {
			t.Fatalf("inserted box = (%+v, %v)", el, ok)
		}
		// Outlet box is skipped for root fallback.
		outletRoot := canvasParseFile(t, "design\nbox outlet=\"main\"\nend\n")
		_, k4, err := canvasInsertElement(outletRoot, "0/0", canvasQuickElement(canvasQuickImage))
		if err != nil || k4 != "0/1" {
			t.Fatalf("insert with outlet root = (%q, %v)", k4, err)
		}
	})

	t.Run("quick-create selects new element and supports undo/redo", func(t *testing.T) {
		app, e := startEditor(t)
		openPath(t, app, e, writeFlow(t, "quick.scenra", "design\nbox\nend\n"))
		app.WaitFor("id:design-camera-pointer", time.Second)
		app.Post(func() {
			for _, kind := range []canvasQuickKind{canvasQuickBox, canvasQuickText, canvasQuickIcon, canvasQuickImage} {
				e.shown().element.Set("0/0")
				key, ok := canvasQuickCreate(e, kind)
				if !ok || key == "" {
					t.Fatalf("quick create kind %d failed", kind)
				}
				if got := e.shown().element.GetUntracked(); got != key {
					t.Fatalf("selected = %q, want %q", got, key)
				}
			}
			box, _ := elementOf(e.shown().doc.GetUntracked(), "0/0")
			if len(box.Children) != 4 {
				t.Fatalf("expected 4 children, got %d", len(box.Children))
			}
			e.Undo()
			box, _ = elementOf(e.shown().doc.GetUntracked(), "0/0")
			if len(box.Children) != 3 {
				t.Fatalf("after undo expected 3 children, got %d", len(box.Children))
			}
			e.Redo()
			box, _ = elementOf(e.shown().doc.GetUntracked(), "0/0")
			if len(box.Children) != 4 {
				t.Fatalf("after redo expected 4 children, got %d", len(box.Children))
			}
		})
		app.Settle()
	})
}

func TestCanvasDuplicateAndDelete(t *testing.T) {
	f := canvasParseFile(t, "design\nbox\n  box class=\"p-2\"\n    text \"Nested\"\n  end\n  text \"Second\"\n  use \"Btn\"\n  box outlet=\"main\"\n    text \"Out\"\n  end\nend\n")
	dup, newKey, err := canvasDuplicateElement(f, "0/0.0")
	if err != nil || newKey != "0/0.1" {
		t.Fatalf("duplicate = (%q, %v)", newKey, err)
	}
	orig, _ := elementOf(dup, "0/0.0")
	cloned, _ := elementOf(dup, "0/0.1")
	cloned.Attrs["class"] = "p-4"
	if orig.Attr("class") != "p-2" {
		t.Fatalf("duplicate aliased Attrs map: orig=%q", orig.Attr("class"))
	}
	cloned.Children[0].Text = "Changed"
	if orig.Children[0].Text != "Nested" {
		t.Fatalf("duplicate aliased Children slice: orig=%q", orig.Children[0].Text)
	}
	for _, badKey := range []string{"0/0.2:0", "0/0.3" + outletSep + "0", "0/0.3"} {
		if _, _, err := canvasDuplicateElement(f, badKey); err == nil {
			t.Fatalf("expected duplicate refusal for %q", badKey)
		}
		if _, _, err := canvasDeleteElement(f, badKey); err == nil {
			t.Fatalf("expected delete refusal for %q", badKey)
		}
	}

	// Delete second sibling -> selects previous sibling.
	_, nextKey, err := canvasDeleteElement(f, "0/0.1")
	if err != nil || nextKey != "0/0.0" {
		t.Fatalf("delete second sibling nextKey = (%q, %v), want 0/0.0", nextKey, err)
	}
	// Delete first sibling -> selects next sibling shifted into index 0.
	_, nextKey, err = canvasDeleteElement(f, "0/0.0")
	if err != nil || nextKey != "0/0.0" {
		t.Fatalf("delete first sibling nextKey = (%q, %v), want 0/0.0", nextKey, err)
	}
	// Delete only child of nested box -> selects parent box.
	_, nextKey, err = canvasDeleteElement(f, "0/0.0.0")
	if err != nil || nextKey != "0/0.0" {
		t.Fatalf("delete only child nextKey = (%q, %v), want 0/0.0", nextKey, err)
	}
	// Delete only root element -> clears selection.
	solo := canvasParseFile(t, "design\ntext \"Only\"\n")
	afterSolo, nextKey, err := canvasDeleteElement(solo, "0/0")
	if err != nil || nextKey != "" || len(afterSolo.Screens[0].UI) != 0 {
		t.Fatalf("delete only root = (%q, %v, len=%d)", nextKey, err, len(afterSolo.Screens[0].UI))
	}

	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "dupdel.scenra", "design\nbox\n  text \"One\"\nend\n"))
	app.WaitFor("id:design-camera-pointer", time.Second)
	app.Post(func() {
		e.shown().element.Set("0/0.0")
		if !canvasDuplicateSelected(e) || e.shown().element.GetUntracked() != "0/0.1" {
			t.Fatalf("duplicate selected failed: sel=%q", e.shown().element.GetUntracked())
		}
		if !canvasDeleteSelected(e) || e.shown().element.GetUntracked() != "0/0.0" {
			t.Fatalf("delete selected failed: sel=%q", e.shown().element.GetUntracked())
		}
		e.Undo()
		box, _ := elementOf(e.shown().doc.GetUntracked(), "0/0")
		if len(box.Children) != 2 {
			t.Fatalf("undo delete expected 2 children, got %d", len(box.Children))
		}
	})
	app.Settle()
}

func TestCanvasInlineTextEdit(t *testing.T) {
	app, e := startEditor(t)
	openPath(t, app, e, writeFlow(t, "inline.scenra", "design\nbox\n  text \"Hello\"\n  text \"Link\" tap=\"open other\"\n  image \"Pic\" src=\"assets/a.png\"\nend\n"))
	app.WaitFor("id:design-camera-pointer", time.Second)
	app.Post(func() {
		st := newCanvasEditState(e.cx, e)
		// Tap text ignores double-press without Alt, accepts with Alt.
		if st.handleDoublePress(e, "0/0.1", true, false) {
			t.Fatal("tap text should not start inline edit without Alt")
		}
		if !st.handleDoublePress(e, "0/0.1", true, true) {
			t.Fatal("Alt double-press should edit tap text")
		}
		st.cancelTextEdit()

		// Non-text and foreign keys are rejected.
		for _, bad := range []string{"0/0", "0/0.2", "0/0.0:0", "0/0.0" + outletSep + "0"} {
			if st.startTextEdit(e, bad) {
				t.Fatalf("expected inline edit refusal for %q", bad)
			}
		}

		// Cancel prevents commit even if called afterward (simulating blur after Escape).
		if !st.startTextEdit(e, "0/0.0") {
			t.Fatal("failed to start inline edit on text")
		}
		st.textDraft.Set("Discarded")
		st.cancelTextEdit()
		if st.commitTextEdit(e) {
			t.Fatal("commit after cancel should do nothing")
		}
		if el, _ := elementOf(e.shown().doc.GetUntracked(), "0/0.0"); el.Text != "Hello" {
			t.Fatalf("text mutated after cancel: %q", el.Text)
		}

		// Unchanged commit pushes no undo entry.
		undosBefore := len(e.shown().undos.GetUntracked())
		if !st.startTextEdit(e, "0/0.0") || st.commitTextEdit(e) {
			t.Fatal("unchanged commit should be a no-op")
		}
		if len(e.shown().undos.GetUntracked()) != undosBefore {
			t.Fatal("unchanged commit pushed undo entry")
		}

		// Changed commit updates file and undoes cleanly; also exits crop mode.
		if !st.toggleCrop(e, "0/0.2") || !st.isCropping() {
			t.Fatal("expected crop mode active on image")
		}
		if !st.startTextEdit(e, "0/0.0") {
			t.Fatal("failed to start inline edit")
		}
		if st.isCropping() {
			t.Fatal("starting text edit should exit crop mode")
		}
		st.textDraft.Set("Updated")
		if !st.commitTextEdit(e) {
			t.Fatal("expected commit to succeed")
		}
		if el, _ := elementOf(e.shown().doc.GetUntracked(), "0/0.0"); el.Text != "Updated" {
			t.Fatalf("text after commit = %q, want Updated", el.Text)
		}
		e.Undo()
		if el, _ := elementOf(e.shown().doc.GetUntracked(), "0/0.0"); el.Text != "Hello" {
			t.Fatalf("text after undo = %q, want Hello", el.Text)
		}
	})
	app.Settle()
}

func TestCanvasLockedGating(t *testing.T) {
	app, e, d := startAssistant(t)
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": "design\nbox\n  text \"One\"\n  image \"Hero\" src=\"assets/hero.png\"\nend\n",
	})
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	waitComposer(app)
	hold := make(chan struct{})
	d.script(reply{hold: hold, text: "Done."})
	send(app, "Hold lock")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) })

	app.Post(func() {
		doc := e.shown()
		doc.element.Set("0/0.0")
		st := newCanvasEditState(e.cx, e)
		if _, ok := canvasQuickCreate(e, canvasQuickBox); ok {
			t.Fatal("quick create should fail while locked")
		}
		if canvasDuplicateSelected(e) {
			t.Fatal("duplicate should fail while locked")
		}
		if canvasDeleteSelected(e) {
			t.Fatal("delete should fail while locked")
		}
		if st.startTextEdit(e, "0/0.0") {
			t.Fatal("inline text edit should fail while locked")
		}
		if canvasCommitText(e, "0/0.0", "Blocked") {
			t.Fatal("text commit should fail while locked")
		}
		if st.toggleCrop(e, "0/0.1") {
			t.Fatal("crop toggle should fail while locked")
		}
		if el, _ := elementOf(doc.doc.GetUntracked(), "0/0.0"); el.Text != "One" || !strings.Contains(doc.doc.GetUntracked().Format(), "text \"One\"") {
			t.Fatalf("locked document mutated: %+v", el)
		}
	})
	app.Settle()
	close(hold)
	app.WaitUntil(5*time.Second, func() bool { return !core.Untracked(e.cx, e.Working) })
}
