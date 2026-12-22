package flowfile

import "testing"

func mustParse(t *testing.T, src string) File {
	t.Helper()
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v\nsource:\n%s", err, src)
	}
	return f
}

func intPtr(n int) *int    { return &n }
func boolPtr(b bool) *bool { return &b }

func TestApplyDesignPatchOps(t *testing.T) {
	src := `design home name="Home"
box class="flex-1 p-4"
  text "Hello" class="text-lg"
  text "Subtitle"
end
`
	orig := mustParse(t, src)
	origFormatted := orig.Format()

	ops := []DesignPatchOp{
		{Op: "set_screen_attr", Attr: "device", Value: "tablet"},
		{Op: "set_screen_attr", Key: "width", Value: "900"},
		{Op: "set_screen_attr", Attr: "height", Value: "700"},
		{Op: "set_screen_attr", Attr: "name", Value: "Home v2"},
		{Op: "set_screen_attr", Attr: "key", Value: "homeTitle"},
		{Op: "set_screen_attr", Attr: "class", Value: "bg-zinc-50"},
		{Op: "set_screen_attr", Attr: "in", Value: "shell#main"},
		{Op: "set_screen_attr", Attr: "mode", Value: "dark"},
		{Op: "set_attr", Path: "0.0", Attr: "class", Value: "text-2xl font-bold"},
		{Op: "set_text", Path: "0.0", Value: "Welcome"},
		{Op: "set_note", Path: "0.1", Value: "Keep short"},
		{Op: "delete_attr", Path: "0.1", Attr: "note"},
		{Op: "insert_child", Path: "0", Index: intPtr(1), Content: "icon mail class=\"size-4\""},
		{Op: "insert_child", Path: "", Content: "box class=\"p-2\"\n  text \"Footer\"\nend"},
		{Op: "insert_before", Path: "0.0", Content: "text \"Eyebrow\""},
		{Op: "insert_after", Path: "0.0", Content: "text \"After eyebrow\""},
		{Op: "replace_element", Path: "0.1", Content: "text \"Replaced\""},
		{Op: "delete_element", Path: "0.3"},
	}

	got, err := ApplyDesignPatch(orig, "", ops)
	if err != nil {
		t.Fatalf("ApplyDesignPatch failed: %v", err)
	}
	if orig.Format() != origFormatted {
		t.Fatalf("original File was mutated:\ngot:\n%s\nwant:\n%s", orig.Format(), origFormatted)
	}

	s := got.Screens[0]
	if s.Device != "tablet" || s.Width != 900 || s.Height != 700 || s.Name != "Home v2" || s.Key != "homeTitle" || s.Class != "bg-zinc-50" || s.In != "shell#main" || s.Mode != "dark" {
		t.Fatalf("unexpected screen attrs: %+v", s)
	}
	if len(s.UI) != 2 || s.UI[1].Kind != "box" || s.UI[1].Children[0].Text != "Footer" {
		t.Fatalf("unexpected root UI: %+v", s.UI)
	}
	children := s.UI[0].Children
	if len(children) != 4 {
		t.Fatalf("expected 4 children in box 0, got %d: %+v", len(children), children)
	}
	if children[0].Text != "Eyebrow" || children[1].Text != "Replaced" || children[2].Text != "Welcome" || children[3].Text != "Subtitle" {
		t.Fatalf("unexpected box 0 children: %+v", children)
	}
	if children[2].Attr("class") != "text-2xl font-bold" {
		t.Fatalf("expected updated class on Welcome, got %q", children[2].Attr("class"))
	}
	if children[3].Attr("note") != "" {
		t.Fatalf("expected deleted note on Subtitle, got %q", children[3].Attr("note"))
	}
}

func TestApplyDesignPatchComponentAndUseFill(t *testing.T) {
	comp := mustParse(t, "component width=fill\nbox class=\"p-2\"\n  slot header\n    text \"Default\"\n  end\nend\n")
	patched, err := ApplyDesignPatch(comp, "", []DesignPatchOp{
		{Op: "set_screen_attr", Attr: "preview", Value: "360"},
		{Op: "set_screen_attr", Attr: "backdrop", Value: "bg-muted > bg-black/5"},
	})
	if err != nil {
		t.Fatalf("component patch failed: %v", err)
	}
	if patched.Screens[0].Preview != 360 || patched.Screens[0].Backdrop != "bg-muted > bg-black/5" {
		t.Fatalf("unexpected component attrs: %+v", patched.Screens[0])
	}

	// Inserting fill into a use element works cleanly.
	design := mustParse(t, "design\nuse card\n")
	withFill, err := ApplyDesignPatch(design, "", []DesignPatchOp{
		{Op: "insert_child", Path: "0", Content: "fill header\n  text \"Title\"\nend"},
	})
	if err != nil {
		t.Fatalf("insert_child fill failed: %v", err)
	}
	if len(withFill.Screens[0].UI[0].Children) != 1 || withFill.Screens[0].UI[0].Children[0].Kind != "fill" {
		t.Fatalf("unexpected use children: %+v", withFill.Screens[0].UI[0].Children)
	}
}

func TestApplyDesignPatchRollbackAndErrors(t *testing.T) {
	multi := mustParse(t, "design a name=\"A\"\ntext \"One\"\n\ndesign b name=\"B\"\ntext \"Two\"\n")
	multiOrig := multi.Format()

	// Ambiguous empty screenID rejected for multi-screen files.
	if _, err := ApplyDesignPatch(multi, "", []DesignPatchOp{{Op: "set_text", Path: "0", Value: "X"}}); err == nil {
		t.Fatal("expected error for empty screenID on multi-screen file")
	}
	// Explicit screenID selects the right screen.
	updated, err := ApplyDesignPatch(multi, "b", []DesignPatchOp{{Op: "set_text", Path: "0", Value: "Two!"}})
	if err != nil {
		t.Fatalf("explicit screenID failed: %v", err)
	}
	if updated.Screens[0].UI[0].Text != "One" || updated.Screens[1].UI[0].Text != "Two!" {
		t.Fatalf("unexpected multi-screen result: %+v", updated.Screens)
	}
	// Unknown screenID rejected.
	if _, err := ApplyDesignPatch(multi, "missing", nil); err == nil {
		t.Fatal("expected error for missing screenID")
	}

	// Atomic rollback: op 0 succeeds, op 1 fails -> original returned unchanged.
	rolled, err := ApplyDesignPatch(multi, "a", []DesignPatchOp{
		{Op: "set_text", Path: "0", Value: "Changed"},
		{Op: "set_attr", Path: "9.9", Attr: "class", Value: "bg-red-500"},
	})
	if err == nil {
		t.Fatal("expected error on invalid path")
	}
	if rolled.Format() != multiOrig || multi.Format() != multiOrig {
		t.Fatalf("expected atomic rollback to leave file unchanged:\ngot:\n%s\nwant:\n%s", rolled.Format(), multiOrig)
	}

	// Chart file rejected.
	chart := mustParse(t, "flow f\nnode a \"A\"\n")
	if _, err := ApplyDesignPatch(chart, "", []DesignPatchOp{{Op: "set_text", Path: "0", Value: "x"}}); err == nil {
		t.Fatal("expected error applying design patch to flow file")
	}

	// Invalid ops rejected.
	single := mustParse(t, "design\ntext \"Hi\"\n")
	for _, tc := range []struct {
		name string
		op   DesignPatchOp
	}{
		{"unknown op", DesignPatchOp{Op: "nope"}},
		{"invalid attr", DesignPatchOp{Op: "set_attr", Path: "0", Attr: "src", Value: "a.png"}},
		{"invalid screen attr", DesignPatchOp{Op: "set_screen_attr", Attr: "bogus", Value: "1"}},
		{"component preview on design", DesignPatchOp{Op: "set_screen_attr", Attr: "preview", Value: "360"}},
		{"insert_child into text", DesignPatchOp{Op: "insert_child", Path: "0", Content: "text \"x\""}},
		{"index out of range", DesignPatchOp{Op: "insert_child", Path: "", Index: intPtr(5), Content: "text \"x\""}},
		{"empty content", DesignPatchOp{Op: "replace_element", Path: "0", Content: ""}},
		{"bad content syntax", DesignPatchOp{Op: "insert_before", Path: "0", Content: "box\n  text \"unclosed\""}},
		{"missing path delete", DesignPatchOp{Op: "delete_element", Path: "3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ApplyDesignPatch(single, "", []DesignPatchOp{tc.op}); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestApplyFlowPatchOpsAndRollback(t *testing.T) {
	src := `flow login name="Login"
node start "Start" kind=start
node check "Check"
start -> check
`
	orig := mustParse(t, src)
	origFormatted := orig.Format()

	ops := []FlowPatchOp{
		{Op: "set_direction", Direction: "right"},
		{Op: "add_node", ID: "home", Label: "Home", Kind: "end", Status: "todo"},
		{Op: "update_node", ID: "check", Label: "Verify", Rename: "verify", Status: "doing", Note: "5 tries"},
		{Op: "add_edge", From: "verify", To: "home", Label: "ok", Dashed: boolPtr(true)},
		{Op: "add_node", ID: "tmp", Label: "Temp"},
		{Op: "add_edge", From: "verify", To: "tmp"},
		{Op: "remove_edge", From: "verify", To: "tmp"},
		{Op: "remove_node", ID: "tmp"},
	}

	got, err := ApplyFlowPatch(orig, "", ops)
	if err != nil {
		t.Fatalf("ApplyFlowPatch failed: %v", err)
	}
	if orig.Format() != origFormatted {
		t.Fatalf("original flow mutated:\ngot:\n%s\nwant:\n%s", orig.Format(), origFormatted)
	}

	fl := got.Flows[0]
	if fl.Direction != Right {
		t.Fatalf("Direction = %q, want right", fl.Direction)
	}
	if _, ok := fl.Node("tmp"); ok {
		t.Fatal("expected tmp node removed")
	}
	verify, ok := fl.Node("verify")
	if !ok || verify.Label != "Verify" || verify.Status != "doing" || verify.Note != "5 tries" {
		t.Fatalf("unexpected verify node: %+v (ok=%v)", verify, ok)
	}
	if len(fl.Edges) != 2 {
		t.Fatalf("expected 2 edges, got %+v", fl.Edges)
	}
	if fl.Edges[0].To != "verify" || !fl.Edges[1].Dashed || fl.Edges[1].Label != "ok" {
		t.Fatalf("unexpected edges: %+v", fl.Edges)
	}

	// Multi-flow selection and rollback.
	multi := mustParse(t, "flow a\nnode n1 \"N1\"\n\nflow b\nnode n2 \"N2\"\n")
	multiOrig := multi.Format()
	if _, err := ApplyFlowPatch(multi, "", []FlowPatchOp{{Op: "set_direction", Direction: "right"}}); err == nil {
		t.Fatal("expected error for empty flowID on multi-flow file")
	}
	if _, err := ApplyFlowPatch(multi, "missing", nil); err == nil {
		t.Fatal("expected error for missing flowID")
	}
	rolled, err := ApplyFlowPatch(multi, "b", []FlowPatchOp{
		{Op: "add_node", ID: "n3", Label: "N3"},
		{Op: "add_edge", From: "n2", To: "nonexistent"},
	})
	if err == nil {
		t.Fatal("expected error adding edge to nonexistent node")
	}
	if rolled.Format() != multiOrig || multi.Format() != multiOrig {
		t.Fatalf("expected atomic rollback on flow patch error:\ngot:\n%s\nwant:\n%s", rolled.Format(), multiOrig)
	}

	// Reject non-chart files and invalid direction / unknown op.
	design := mustParse(t, "design\ntext \"Hi\"\n")
	if _, err := ApplyFlowPatch(design, "", nil); err == nil {
		t.Fatal("expected error applying flow patch to design file")
	}
	if _, err := ApplyFlowPatch(orig, "", []FlowPatchOp{{Op: "set_direction", Direction: "up"}}); err == nil {
		t.Fatal("expected error for invalid direction")
	}
	if _, err := ApplyFlowPatch(orig, "", []FlowPatchOp{{Op: "bogus"}}); err == nil {
		t.Fatal("expected error for unknown flow op")
	}
}
