package flowfile

import (
	"math"
	"strings"
	"testing"
)

func TestParseFormatValidateBoard(t *testing.T) {
	src := `version: 1
sections:
  - name: Auth
    x: 0
    y: 0
    w: 960
    h: 960
    color: "#3b82f6"
items:
  - path: sign-in.scenra
    x: 48
    y: 64
    w: 390
    h: 844
    section: Auth
  - path: sign-up.scenra
    x: 518
    y: 64
    w: 390
    h: 844
    section: Auth
    locked: true
`
	b, err := ParseBoard([]byte(src))
	if err != nil {
		t.Fatalf("ParseBoard failed: %v", err)
	}
	if len(b.Sections) != 1 || len(b.Items) != 2 || !b.Items[1].Locked {
		t.Fatalf("unexpected board: %+v", b)
	}

	formatted, err := b.Format()
	if err != nil {
		t.Fatalf("Format failed: %v", err)
	}
	again, err := ParseBoard(formatted)
	if err != nil {
		t.Fatalf("re-parse Format output failed: %v\n%s", err, formatted)
	}
	if len(again.Items) != 2 || again.Items[0].Path != "sign-in.scenra" || again.Sections[0].Color != "#3b82f6" {
		t.Fatalf("round-trip mismatch: %+v", again)
	}

	empty, err := ParseBoard([]byte(""))
	if err != nil || empty == nil {
		t.Fatalf("empty ParseBoard = (%v, %v)", empty, err)
	}

	// Items may carry a section label when Sections is omitted.
	loose, err := ParseBoard([]byte("items:\n  - path: home.scenra\n    x: 0\n    y: 0\n    section: Main\n"))
	if err != nil || loose.Items[0].Section != "Main" {
		t.Fatalf("loose board failed: %+v %v", loose, err)
	}
}

func TestParseBoardRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"unknown top field", "bogus: 1\n", "field bogus not found"},
		{"unknown item field", "items:\n  - path: a.scenra\n    x: 0\n    y: 0\n    extra: 1\n", "field extra not found"},
		{"non-mapping root", "- a\n- b\n", "YAML mapping"},
		{"negative version", "version: -1\n", "version"},
		{"empty section name", "sections:\n  - name: \"\"\n    x: 0\n    y: 0\n    w: 100\n    h: 100\n", "name must not be empty"},
		{"duplicate section", "sections:\n  - name: A\n    x: 0\n    y: 0\n    w: 10\n    h: 10\n  - name: A\n    x: 20\n    y: 0\n    w: 10\n    h: 10\n", "duplicate section"},
		{"invalid section color", "sections:\n  - name: A\n    x: 0\n    y: 0\n    w: 10\n    h: 10\n    color: \"#zz\"\n", "invalid color"},
		{"empty item path", "items:\n  - path: \"\"\n    x: 0\n    y: 0\n", "path must not be empty"},
		{"duplicate item path", "items:\n  - path: a.scenra\n    x: 0\n    y: 0\n  - path: ./a.scenra\n    x: 10\n    y: 0\n", "duplicate item path"},
		{"negative width", "items:\n  - path: a.scenra\n    x: 0\n    y: 0\n    w: -5\n", "must not be negative"},
		{"unknown section ref", "sections:\n  - name: Auth\n    x: 0\n    y: 0\n    w: 100\n    h: 100\nitems:\n  - path: a.scenra\n    x: 0\n    y: 0\n    section: Missing\n", "unknown section"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseBoard([]byte(tc.src))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}

	nanBoard := &Board{Items: []BoardItem{{Path: "a.scenra", X: math.NaN(), Y: 0}}}
	if err := nanBoard.Validate(); err == nil || !strings.Contains(err.Error(), "finite") {
		t.Errorf("expected finite error for NaN X, got %v", err)
	}
}

func rectsOverlap(ax, ay, aw, ah, bx, by, bw, bh float64) bool {
	return ax < bx+bw && ax+aw > bx && ay < by+bh && ay+ah > by
}

func TestAutoLayoutBoardNoOverlap(t *testing.T) {
	items := []BoardItem{
		{Path: "sign-in.scenra", Section: "Auth"},
		{Path: "sign-up.scenra", Section: "Auth"},
		{Path: "reset.scenra", Section: "Auth"},
		{Path: "components/button.scenra", Section: "Components"},
		{Path: "components/card.scenra", Section: "Components", W: 400, H: 260},
		{Path: "flows/onboarding.scenra", Section: "Flows"},
		{Path: "scratch.scenra"},
	}
	b := AutoLayoutBoard(items, 2, 60, 80)
	if err := b.Validate(); err != nil {
		t.Fatalf("AutoLayoutBoard produced invalid board: %v", err)
	}
	if len(b.Sections) != 3 {
		t.Fatalf("expected 3 sections, got %+v", b.Sections)
	}
	if len(b.Items) != len(items) {
		t.Fatalf("expected %d items, got %d", len(items), len(b.Items))
	}

	for i := 0; i < len(b.Items); i++ {
		for j := i + 1; j < len(b.Items); j++ {
			a, c := b.Items[i], b.Items[j]
			if rectsOverlap(a.X, a.Y, a.W, a.H, c.X, c.Y, c.W, c.H) {
				t.Errorf("items overlap: %+v and %+v", a, c)
			}
		}
	}
	for i := 0; i < len(b.Sections); i++ {
		for j := i + 1; j < len(b.Sections); j++ {
			a, c := b.Sections[i], b.Sections[j]
			if rectsOverlap(a.X, a.Y, a.W, a.H, c.X, c.Y, c.W, c.H) {
				t.Errorf("sections overlap: %+v and %+v", a, c)
			}
		}
	}

	// Verify every sectioned item sits strictly inside its section frame.
	secByName := map[string]BoardSection{}
	for _, s := range b.Sections {
		secByName[s.Name] = s
	}
	for _, item := range b.Items {
		if item.Section == "" {
			continue
		}
		sec := secByName[item.Section]
		if item.X < sec.X || item.Y < sec.Y || item.X+item.W > sec.X+sec.W || item.Y+item.H > sec.Y+sec.H {
			t.Errorf("item %+v escapes section %+v", item, sec)
		}
	}

	// Unsectioned layout with default cols/gaps leaves Sections empty and avoids overlap.
	plain := AutoLayoutBoard([]BoardItem{
		{Path: "a.scenra"},
		{Path: "b.scenra"},
		{Path: "c.scenra"},
		{Path: "d.scenra"},
		{Path: "e.scenra"},
	}, 0, 0, 0)
	if len(plain.Sections) != 0 {
		t.Errorf("expected no sections for unsectioned layout, got %+v", plain.Sections)
	}
	for i := 0; i < len(plain.Items); i++ {
		for j := i + 1; j < len(plain.Items); j++ {
			a, c := plain.Items[i], plain.Items[j]
			if rectsOverlap(a.X, a.Y, a.W, a.H, c.X, c.Y, c.W, c.H) {
				t.Errorf("plain items overlap: %+v and %+v", a, c)
			}
		}
	}
}

func TestBoardMutations(t *testing.T) {
	var nilBoard *Board
	nilBoard.UpsertItem(BoardItem{Path: "a.scenra"})
	nilBoard.MoveItem("a.scenra", 10, 20)
	nilBoard.RemoveItem("a.scenra")
	if err := nilBoard.Validate(); err != nil {
		t.Fatalf("(*Board)(nil).Validate failed: %v", err)
	}

	b := &Board{Version: 1}
	b.UpsertItem(BoardItem{Path: "./a.scenra", X: 10, Y: 20, W: 100, H: 200})
	b.UpsertItem(BoardItem{Path: "b.scenra", X: 200, Y: 20, W: 100, H: 200})
	if len(b.Items) != 2 || b.Items[0].Path != "a.scenra" {
		t.Fatalf("unexpected items after upsert: %+v", b.Items)
	}

	// Replace in place preserves order.
	b.UpsertItem(BoardItem{Path: "a.scenra", X: 15, Y: 25, W: 120, H: 240, Hidden: true})
	if len(b.Items) != 2 || b.Items[0].X != 15 || !b.Items[0].Hidden || b.Items[1].Path != "b.scenra" {
		t.Fatalf("unexpected items after replace upsert: %+v", b.Items)
	}

	b.MoveItem("./b.scenra", 300, 400)
	if b.Items[1].X != 300 || b.Items[1].Y != 400 {
		t.Fatalf("MoveItem failed: %+v", b.Items[1])
	}
	b.MoveItem("missing.scenra", 1, 2)
	if len(b.Items) != 2 {
		t.Fatalf("MoveItem should not insert missing items: %+v", b.Items)
	}

	b.RemoveItem("./a.scenra")
	if len(b.Items) != 1 || b.Items[0].Path != "b.scenra" {
		t.Fatalf("RemoveItem failed: %+v", b.Items)
	}
}
