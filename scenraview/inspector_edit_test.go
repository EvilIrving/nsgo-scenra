package scenraview

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo/core"
)

func TestReplaceTailwindClassAndStepScale(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		match func(string) bool
		next  string
		want  string
	}{
		{"flex-col to flex-row", "flex-1 flex-col gap-2", isFlexDirClass, "flex-row", "flex-1 flex-row gap-2"},
		{"dedupe conflicting dir", "flex-col md:flex-col p-2 flex-row", isFlexDirClass, "flex-row", "flex-row md:flex-col p-2"},
		{"p-2 to p-4", "flex-col p-2 px-6", isPaddingAllClass, "p-4", "flex-col p-4 px-6"},
		{"clear padding preserves prefixed", "hover:p-8 p-2 !p-1", isPaddingAllClass, "", "hover:p-8 !p-1"},
		{"gap excludes gap-x", "gap-x-4 gap-2", isGapAllClass, "gap-6", "gap-x-4 gap-6"},
		{"rounded excludes side corners", "rounded-t-lg rounded-md border", isRoundedAllClass, "rounded-2xl", "rounded-t-lg rounded-2xl border"},
		{"text color preserves size and align", "text-lg text-center text-zinc-900", isTextColorClass, "text-muted-foreground", "text-lg text-center text-muted-foreground"},
		{"bg color preserves gradient and prefix", "bg-blue-600 selected:bg-blue-50 bg-linear-to-r", isBgColorClass, "bg-card", "bg-card selected:bg-blue-50 bg-linear-to-r"},
		{"border color preserves width and side", "border border-2 border-t border-zinc-200", isBorderColorClass, "border-border", "border border-2 border-t border-border"},
		{"append missing token", "flex-1", isOpacityClass, "opacity-75", "flex-1 opacity-75"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := replaceTailwindClass(tc.in, tc.match, tc.next); got != tc.want {
				t.Fatalf("replaceTailwindClass(%q, %q) = %q, want %q", tc.in, tc.next, got, tc.want)
			}
		})
	}

	if got := stepTailwindScale("p-2", isPaddingAllClass, paddingScale, 1); got != "p-3" {
		t.Fatalf("step p-2 +1 = %q, want p-3", got)
	}
	if got := stepTailwindScale("p-0", isPaddingAllClass, paddingScale, -1); got != "" {
		t.Fatalf("step p-0 -1 = %q, want empty", got)
	}
	if got := stepTailwindScale("gap-2", isGapAllClass, gapScale, 1); got != "gap-3" {
		t.Fatalf("step gap-2 +1 = %q, want gap-3", got)
	}
	if got := stepTailwindScale("", isWidthClass, widthScale, 1); got != "w-auto" {
		t.Fatalf("step empty width +1 = %q, want w-auto", got)
	}
}

func TestInspectorEditElementTextClassAndNoteWithUndo(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"variables.yaml": `variables:
  brand: "#2563eb"
`,
		"home.scenra": `design home name="Home" device=phone
box name=root class="flex-col p-2 gap-2"
  text "Hello" class="text-base text-foreground"
  box name=card class="p-2 bg-background"
    icon star class="size-4"
  end
end
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:layers >> label:Hello", time.Second)

	// Select the text element and edit its text live, class on Apply, and add a note.
	app.Press("id:layers >> label:Hello")
	app.WaitFor("id:properties >> id:prop-text-input", time.Second)

	app.Clear("id:prop-text-input")
	app.Type("id:prop-text-input", "Updated title")
	app.Submit("id:prop-text-input")
	app.Settle()

	if !core.Untracked(e.cx, e.Edited) {
		t.Fatal("document should be marked dirty after editing text")
	}
	el, ok := elementOf(core.Untracked(e.cx, e.File), "0/0.0")
	if !ok || el.Text != "Updated title" {
		t.Fatalf("element text = %q (ok=%v), want Updated title", el.Text, ok)
	}

	// Edit class input and apply explicitly.
	app.Clear("id:prop-class-input")
	app.Type("id:prop-class-input", "text-2xl font-bold text-primary")
	app.Press("id:prop-class-apply")
	app.Settle()
	el, _ = elementOf(core.Untracked(e.cx, e.File), "0/0.0")
	if el.Attr("class") != "text-2xl font-bold text-primary" {
		t.Fatalf("element class = %q, want text-2xl font-bold text-primary", el.Attr("class"))
	}

	// Add and edit a note on an element that originally had none.
	app.Press("id:prop-note-add")
	app.WaitFor("id:prop-note-edit", time.Second)
	app.Type("id:prop-note-edit", "Hero copy")
	app.Settle()
	el, _ = elementOf(core.Untracked(e.cx, e.File), "0/0.0")
	if el.Attr("note") != "Hero copy" {
		t.Fatalf("element note = %q, want Hero copy", el.Attr("note"))
	}

	// Undo reverts note, class, and the grouped text edit cleanly.
	app.Post(e.Undo)
	app.Settle()
	el, _ = elementOf(core.Untracked(e.cx, e.File), "0/0.0")
	if el.Attr("note") != "" {
		t.Fatalf("after undo note = %q, want empty", el.Attr("note"))
	}

	app.Post(e.Undo)
	app.Settle()
	el, _ = elementOf(core.Untracked(e.cx, e.File), "0/0.0")
	if el.Attr("class") != "text-base text-foreground" {
		t.Fatalf("after undo class = %q, want text-base text-foreground", el.Attr("class"))
	}

	app.Post(e.Undo)
	app.Settle()
	el, _ = elementOf(core.Untracked(e.cx, e.File), "0/0.0")
	if el.Text != "Hello" {
		t.Fatalf("after undo text = %q, want Hello", el.Text)
	}

	// Switch to root box and exercise quick Tailwind controls and theme/variable swatches.
	app.Press("id:layers >> label:root")
	app.WaitFor("id:prop-dir-row", time.Second)
	app.Press("id:prop-dir-row")
	app.Press("id:prop-step-p-inc")
	app.Press("id:prop-role-bg-card")
	app.Press("id:prop-role-border-border")
	app.Settle()
	rootEl, _ := elementOf(core.Untracked(e.cx, e.File), "0/0")
	gotCls := rootEl.Attr("class")
	if !strings.Contains(gotCls, "flex-row") || strings.Contains(gotCls, "flex-col") {
		t.Fatalf("quick dir toggle left class %q", gotCls)
	}
	if cls := strings.Fields(gotCls); !slices.Contains(cls, "p-3") || slices.Contains(cls, "p-2") {
		t.Fatalf("padding stepper left class %q", gotCls)
	}
	if !strings.Contains(gotCls, "bg-card") || !strings.Contains(gotCls, "border-border") {
		t.Fatalf("theme role buttons left class %q", gotCls)
	}
	// Project variable color chip replaces bg-card cleanly.
	app.Press("id:prop-var-brand")
	app.Settle()
	rootEl, _ = elementOf(core.Untracked(e.cx, e.File), "0/0")
	if got := rootEl.Attr("class"); !strings.Contains(got, "bg-brand") || strings.Contains(got, "bg-card") {
		t.Fatalf("variable swatch left class %q", got)
	}
	// Formatted file parses back cleanly.
	if _, err := flowfile.Parse(core.Untracked(e.cx, e.File).Format()); err != nil {
		t.Fatalf("formatted file failed to parse: %v", err)
	}
}

func TestInspectorElementStructureActions(t *testing.T) {
	src := `design home name="Home" device=phone
box name=root class="flex-col p-2"
  text "First"
  text "Second"
  box name=empty class="h-8"
  end
end
`
	f, err := flowfile.Parse(src)
	if err != nil {
		t.Fatal(err)
	}

	// Duplicate creates a deep clone right after the element.
	dupFile, dupKey, ok := duplicateElement(f, "0/0.0")
	if !ok || dupKey != "0/0.1" {
		t.Fatalf("duplicateElement = (%q, %v), want (0/0.1, true)", dupKey, ok)
	}
	if got, _ := elementOf(dupFile, "0/0.1"); got.Text != "First" {
		t.Fatalf("duplicated text = %q, want First", got.Text)
	}

	// Move down swaps First and Second.
	movedFile, movedKey, ok := moveElement(f, "0/0.0", 1)
	if !ok || movedKey != "0/0.1" {
		t.Fatalf("moveElement down = (%q, %v), want (0/0.1, true)", movedKey, ok)
	}
	if first, _ := elementOf(movedFile, "0/0.0"); first.Text != "Second" {
		t.Fatalf("after move down index 0 = %q, want Second", first.Text)
	}
	if _, _, ok := moveElement(f, "0/0.0", -1); ok {
		t.Fatal("moving first sibling up should fail")
	}

	// Add child works on box and slot, rejected on text.
	addedFile, childKey, ok := addChildElement(f, "0/0.2", "text")
	if !ok || childKey != "0/0.2.0" {
		t.Fatalf("addChildElement = (%q, %v), want (0/0.2.0, true)", childKey, ok)
	}
	if got, ok := elementOf(addedFile, childKey); !ok || got.Kind != "text" {
		t.Fatalf("added child = %+v (ok=%v), want text", got, ok)
	}
	if _, _, ok := addChildElement(f, "0/0.0", "text"); ok {
		t.Fatal("addChildElement on text should fail")
	}

	// Wrap places element in a new box; Unwrap replaces box with its children.
	wrappedFile, wrapKey, ok := wrapElement(f, "0/0.0")
	if !ok || wrapKey != "0/0.0" {
		t.Fatalf("wrapElement = (%q, %v), want (0/0.0, true)", wrapKey, ok)
	}
	if w, _ := elementOf(wrappedFile, "0/0.0"); w.Kind != "box" || len(w.Children) != 1 || w.Children[0].Text != "First" {
		t.Fatalf("wrapped element = %+v", w)
	}
	unwrappedFile, unwrapKey, ok := unwrapElement(wrappedFile, "0/0.0")
	if !ok || unwrapKey != "0/0.0" {
		t.Fatalf("unwrapElement = (%q, %v), want (0/0.0, true)", unwrapKey, ok)
	}
	if u, _ := elementOf(unwrappedFile, "0/0.0"); u.Kind != "text" || u.Text != "First" {
		t.Fatalf("unwrapped element = %+v", u)
	}
	if _, _, ok := unwrapElement(f, "0/0.2"); ok {
		t.Fatal("unwrapElement on empty box should fail")
	}

	// Delete removes the element cleanly.
	delFile, ok := deleteElement(f, "0/0.1")
	if !ok {
		t.Fatal("deleteElement failed")
	}
	root, _ := elementOf(delFile, "0/0")
	if len(root.Children) != 2 || root.Children[1].Attr("name") != "empty" {
		t.Fatalf("children after delete = %+v", root.Children)
	}

	// Verify UI Delete clears selection safely even though another sibling shifts into the old path.
	dir := folderOfFiles(t, map[string]string{"home.scenra": src})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:layers >> label:First", time.Second)
	app.Press("id:layers >> label:First")
	app.WaitFor("id:prop-action-delete", time.Second)
	app.Press("id:prop-action-delete")
	app.Settle()
	if got := e.cur().element.GetUntracked(); got != "" {
		t.Fatalf("selection after delete = %q, want empty", got)
	}
	app.Post(e.Undo)
	app.Settle()
	if first, ok := elementOf(core.Untracked(e.cx, e.File), "0/0.0"); !ok || first.Text != "First" {
		t.Fatalf("undo delete restored %+v (ok=%v), want First", first, ok)
	}
}

func TestInspectorEditScreenAndFlowProperties(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"screen.scenra": `design main name="Main" device=phone
box class="flex-1"
end
`,
		"flows/checkout.scenra": `flow checkout name="Checkout" direction=down
node start "Start" kind=start
node pay "Pay" kind=task status=todo
start -> pay
`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "screen.scenra"))
	app.WaitFor("id:properties >> id:prop-device-select", time.Second)

	// Change device from phone (0) to tablet (1) and override width.
	app.Press("id:prop-device-select")
	app.WaitFor("id:prop-device-select-1", time.Second)
	app.Press("id:prop-device-select-1")
	app.Settle()

	app.Type("id:prop-width-input", "900")
	app.Submit("id:prop-width-input")
	app.Settle()

	f := core.Untracked(e.cx, e.File)
	if f.Screens[0].Device != "tablet" || f.Screens[0].Width != 900 {
		t.Fatalf("screen = %+v, want device=tablet width=900", f.Screens[0])
	}
	app.Find("id:properties >> id:prop-size >> text:900 × 1080")

	app.Post(e.Undo)
	app.Settle()
	if got := core.Untracked(e.cx, e.File).Screens[0].Width; got != 0 {
		t.Fatalf("after undo width = %d, want 0", got)
	}

	// Open flow chart, add a node, edit its label/kind/status, then delete it.
	openPath(t, app, e, filepath.Join(dir, "flows/checkout.scenra"))
	app.WaitFor("id:prop-flow-add-node", time.Second)
	app.Press("id:prop-flow-add-node")
	app.WaitFor("id:prop-label-input", time.Second)
	addedKey := e.cur().selected.GetUntracked()
	if addedKey == "" {
		t.Fatal("adding a node should select it")
	}

	app.Clear("id:prop-label-input")
	app.Type("id:prop-label-input", "Confirm receipt")
	app.Submit("id:prop-label-input")
	// Kind options: task(0), start(1), end(2), decision(3), data(4), note(5)
	app.Press("id:prop-kind-select")
	app.WaitFor("id:prop-kind-select-3", time.Second)
	app.Press("id:prop-kind-select-3")
	// Status options: none(0), todo(1), doing(2), done(3)
	app.Press("id:prop-status-select")
	app.WaitFor("id:prop-status-select-3", time.Second)
	app.Press("id:prop-status-select-3")
	app.Settle()

	n, ok := nodeOf(core.Untracked(e.cx, e.File), addedKey)
	if !ok || n.Label != "Confirm receipt" || n.Kind != "decision" || n.Status != "done" {
		t.Fatalf("edited node = %+v (ok=%v)", n, ok)
	}

	app.Press("id:prop-node-delete")
	app.Settle()
	if _, ok := nodeOf(core.Untracked(e.cx, e.File), addedKey); ok {
		t.Fatal("deleted node should be removed from flow")
	}
	if got := e.cur().selected.GetUntracked(); got != "" {
		t.Fatalf("selected node after delete = %q, want empty", got)
	}
	app.Post(e.Undo)
	app.Settle()
	if _, ok := nodeOf(core.Untracked(e.cx, e.File), addedKey); !ok {
		t.Fatal("undo should restore deleted node")
	}
}

func TestInspectorBlocksEditsWhenLocked(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"home.scenra": `design home name="Home" device=phone
box name=root class="flex-col p-2"
  text "Locked text"
end
`,
	})
	app, e, d := startAssistant(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("id:layers >> label:Locked text", time.Second)
	app.Press("id:layers >> label:Locked text")
	app.WaitFor("id:prop-text-input", time.Second)

	waitComposer(app)
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	d.script(reply{hold: hold, text: "Working"})
	send(app, "Review this screen")
	app.WaitUntil(5*time.Second, func() bool { return core.Untracked(e.cx, e.Working) && e.locked() })
	app.Settle()

	if app.Enabled("id:prop-text-input") {
		t.Fatal("prop-text-input should be disabled while agent is working")
	}
	if app.Enabled("id:prop-action-delete") {
		t.Fatal("prop-action-delete should be disabled while agent is working")
	}
	changed := false
	app.Post(func() {
		changed = commitDoc(e, e.shown(), "", func(f flowfile.File) (flowfile.File, bool) {
			return elementSetText(f, "0/0.0", "Should not apply")
		})
	})
	app.Settle()
	if changed {
		t.Fatal("commitDoc should return false while locked")
	}
	if el, _ := elementOf(core.Untracked(e.cx, e.File), "0/0.0"); el.Text != "Locked text" {
		t.Fatalf("element text changed while locked: %q", el.Text)
	}
}
