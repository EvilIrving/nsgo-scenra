package flowfile

import (
	"slices"
	"strings"
	"testing"
)

func TestRichAndSpanSpecsAndPlainTextBackwardsCompat(t *testing.T) {
	richSpec, ok := Spec("rich")
	if !ok || !richSpec.Holds {
		t.Fatalf("Spec(rich) = %+v, ok=%v; want Holds=true", richSpec, ok)
	}
	spanSpec, ok := Spec("span")
	if !ok || spanSpec.Holds || !slices.Equal(spanSpec.Attrs, []string{"key"}) {
		t.Fatalf("Spec(span) = %+v, ok=%v; want Holds=false, Attrs=[key]", spanSpec, ok)
	}

	plain := "design\ntext \"Hello\" key=\"greet\" class=\"text-base\" tap=\"open #next\" note=\"Greeting\"\n"
	f, err := Parse(plain)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Format(); got != plain {
		t.Fatalf("plain text Format() = %q, want %q", got, plain)
	}
	el := f.Screens[0].UI[0]
	if el.Spans() != nil || el.RichText(nil) != "" {
		t.Fatalf("plain text returned spans=%v richText=%q", el.Spans(), el.RichText(nil))
	}
}

func TestRichSpansParseFormatRoundTripAndHelpers(t *testing.T) {
	src := `design
rich name=feedback class="text-base leading-relaxed text-foreground" note="Recast paragraph"
  span "I "
  span "went" key=recastVerb class="font-semibold text-emerald-600 underline" tap="open #tip" note="Corrected verb"
  span " to the store yesterday."
  span key=recastSuffix class="text-muted-foreground"
end
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"design",
		`rich name="feedback" class="text-base leading-relaxed text-foreground" note="Recast paragraph"`,
		`  span "I "`,
		`  span "went" key="recastVerb" class="font-semibold text-emerald-600 underline" tap="open #tip" note="Corrected verb"`,
		`  span " to the store yesterday."`,
		`  span key="recastSuffix" class="text-muted-foreground"`,
		"end",
		"",
	}, "\n")
	if got := f.Format(); got != want {
		t.Fatalf("Format() =\n%s\nwant:\n%s", got, want)
	}

	rich := f.Screens[0].UI[0]
	spans := rich.Spans()
	if len(spans) != 4 {
		t.Fatalf("Spans() len = %d, want 4", len(spans))
	}
	if got := rich.RichText(nil); got != "I went to the store yesterday." {
		t.Fatalf("RichText(nil) = %q", got)
	}
	say := func(key, fallback string) string {
		switch key {
		case "recastVerb":
			return "walked"
		case "recastSuffix":
			return " (past)"
		default:
			return fallback
		}
	}
	if got := rich.RichText(say); got != "I walked to the store yesterday. (past)" {
		t.Fatalf("RichText(say) = %q", got)
	}

	// Non-span entries are skipped by Spans and RichText even if constructed directly.
	mixed := Element{
		Kind: "rich",
		Children: []Element{
			{Kind: "span", Text: "a"},
			{Kind: "text", Text: "ignored"},
			{Kind: "span", Text: "b"},
		},
	}
	if got := mixed.Spans(); len(got) != 2 {
		t.Fatalf("mixed.Spans() len = %d, want 2", len(got))
	}
	if got := mixed.RichText(nil); got != "ab" {
		t.Fatalf("mixed.RichText(nil) = %q, want ab", got)
	}

	// Empty rich block round-trips cleanly.
	empty, err := Parse("design\nrich\nend\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := empty.Format(); got != "design\nrich\nend\n" {
		t.Fatalf("empty rich Format() = %q", got)
	}
}

func TestRichSpansCloneEditNotesAndKeys(t *testing.T) {
	src := `design
rich class="text-sm" note="Outer note"
  span "Hello " key=helloRun class="text-foreground"
  span "world" key=worldRun class="underline" note="Inner note"
end
text "Done" key=doneBtn
use card label.key=cardLabel
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}

	// Clone independence.
	cloned := f.Clone()
	cloned.Screens[0].UI[0].Children[1].Text = "Scenra"
	cloned.Screens[0].UI[0].Children[1].Attrs["class"] = "font-bold"
	if orig := f.Screens[0].UI[0].Children[1]; orig.Text != "world" || orig.Attr("class") != "underline" {
		t.Fatalf("Clone shared span state: orig=%+v", orig)
	}

	// Notes and Keys.
	wantNotes := []Note{
		{0, "0", "Outer note"},
		{0, "0.1", "Inner note"},
	}
	if got := f.Notes(); !slices.Equal(got, wantNotes) {
		t.Fatalf("Notes() = %+v, want %+v", got, wantNotes)
	}
	wantKeys := []string{"helloRun", "worldRun", "doneBtn", "cardLabel"}
	if got := Keys(f.Screens[0].UI); !slices.Equal(got, wantKeys) {
		t.Fatalf("Keys() = %v, want %v", got, wantKeys)
	}

	// ElementAt, SetAttr, SetNote, ReplaceElement.
	el, ok := ElementAt(f.Screens[0].UI, "0.1")
	if !ok || el.Kind != "span" || el.Text != "world" {
		t.Fatalf("ElementAt(0.1) = %+v, ok=%v", el, ok)
	}
	updated, err := SetAttr(f.Screens[0].UI, "0.1", "class", "font-bold")
	if err != nil {
		t.Fatal(err)
	}
	updated, err = SetNote(updated, "0.1", "Updated tip")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := ElementAt(updated, "0.1"); got.Attr("class") != "font-bold" || got.Attr("note") != "Updated tip" {
		t.Fatalf("updated span = %+v", got)
	}
	if orig, _ := ElementAt(f.Screens[0].UI, "0.1"); orig.Attr("class") != "underline" || orig.Attr("note") != "Inner note" {
		t.Fatalf("SetAttr/SetNote mutated input: %+v", orig)
	}
	replaced, err := ReplaceElement(updated, "0.0", []Element{{Kind: "span", Text: "Hi "}})
	if err != nil {
		t.Fatal(err)
	}
	if got := replaced[0].RichText(nil); got != "Hi world" {
		t.Fatalf("replaced RichText = %q, want %q", got, "Hi world")
	}

	// Standard Children traversal reaches span classes (as unknownClasses does).
	var classes []string
	var walk func(els []Element)
	walk = func(els []Element) {
		for _, el := range els {
			if c := el.Attr("class"); c != "" {
				classes = append(classes, c)
			}
			walk(el.Children)
		}
	}
	walk(f.Screens[0].UI)
	if !slices.Equal(classes, []string{"text-sm", "text-foreground", "underline"}) {
		t.Fatalf("walked classes = %v", classes)
	}
}

func TestRichSpansValidation(t *testing.T) {
	invalid := map[string]string{
		"design\nspan \"hi\"\n":                                                      "span is only allowed inside a rich block",
		"design\nbox\n  span \"hi\"\nend\n":                                          "span is only allowed inside a rich block",
		"component\nslot body\n  span \"hi\"\nend\n":                                 "span is only allowed inside a rich block",
		"design\nuse card\n  fill body\n    span \"hi\"\n  end\nend\n":               "span is only allowed inside a rich block",
		"design\nuse card\nspan \"hi\"\n":                                            "span is only allowed inside a rich block",
		"design\nuse card\n  fill body\n    text \"a\"\n  end\n  span \"b\"\nend\n":  "a use holds only fill lines; end the use before span",
		"design\nuse card\n  fill body\n    text \"a\"\n  end\n  rich\n  end\nend\n": "a use holds only fill lines; end the use before rich",
		"design\nrich\n  text \"hi\"\nend\n":                                         "a rich block holds only span lines; end rich before text",
		"design\nrich\n  box\n  end\nend\n":                                          "a rich block holds only span lines; end rich before box",
		"design\nrich\n  icon star\nend\n":                                           "a rich block holds only span lines; end rich before icon",
		"design\nrich\n  image \"a\"\nend\n":                                         "a rich block holds only span lines; end rich before image",
		"design\nrich\n  rich\n  end\nend\n":                                         "a rich block holds only span lines; end rich before rich",
		"design\nrich\n  fill body\n  end\nend\n":                                    "a rich block holds only span lines; end rich before fill",
		"component\nrich\n  slot body\n  end\nend\n":                                 "a rich block holds only span lines; end rich before slot",
		"component\nrich\n  variant alt\nend\n":                                      "outside its boxes",
		"design\nrich\n  span \"hi\"\n":                                              "rich has no end",
		"design\nrich \"oops\"\nend\n":                                               "rich takes no text of its own",
		"design\nrich\n  span \"hi\" key=1bad\nend\n":                                "is not a message key",
		"design\nrich\n  span \"hi\" tap=bogus\nend\n":                               "tap",
	}
	for src, want := range invalid {
		if _, err := Parse(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) err = %v, want substring %q", src, err, want)
		}
	}

	valid := []string{
		"design\nbox\n  rich class=\"text-sm\"\n    span \"a\"\n  end\nend\n",
		"component\nslot body\n  rich\n    span \"a\"\n  end\nend\n",
		"design\nuse card\n  fill body\n    rich\n      span \"a\"\n    end\n  end\nend\n",
	}
	for _, src := range valid {
		if _, err := Parse(src); err != nil {
			t.Errorf("Parse(%q) unexpected err: %v", src, err)
		}
	}
}
