package flowfile

import "testing"

func TestParseCodeMapAndLookups(t *testing.T) {
	src := `
components:
  primary-button:
    nsgo:
      symbol: Button
      file: ui/button.go
      import: github.com/example/ui
      props:
        label: Text
      variants:
        danger: ButtonDanger
      notes: "Use primary variant by default"
    swiftui:
      symbol: PrimaryButton
      file: Views/PrimaryButton.swift
variables:
  brand:
    nsgo: theme.Brand
    swiftui: Color.brand
    compose: AppTheme.colors.brand
    web: "var(--brand)"
screens:
  sign-in:
    swiftui:
      symbol: SignInView
      file: Screens/SignInView.swift
`
	cm, err := ParseCodeMap([]byte(src))
	if err != nil {
		t.Fatalf("ParseCodeMap failed: %v", err)
	}

	comp := cm.ForComponent("primary-button")
	if comp["nsgo"].Symbol != "Button" || comp["nsgo"].Props["label"] != "Text" || comp["nsgo"].Variants["danger"] != "ButtonDanger" {
		t.Fatalf("unexpected component mapping: %+v", comp)
	}
	if comp["swiftui"].Symbol != "PrimaryButton" {
		t.Fatalf("unexpected swiftui component mapping: %+v", comp["swiftui"])
	}

	// Mutating returned maps must not mutate the underlying CodeMap.
	comp["nsgo"].Props["label"] = "Mutated"
	delete(comp, "swiftui")
	again := cm.ForComponent("primary-button")
	if again["nsgo"].Props["label"] != "Text" || again["swiftui"].Symbol != "PrimaryButton" {
		t.Fatalf("lookup returned aliased map: %+v", again)
	}

	vars := cm.ForVariable("brand")
	if vars["web"] != "var(--brand)" || vars["compose"] != "AppTheme.colors.brand" {
		t.Fatalf("unexpected variable mapping: %+v", vars)
	}
	vars["web"] = "mutated"
	if cm.ForVariable("brand")["web"] != "var(--brand)" {
		t.Fatalf("variable lookup returned aliased map")
	}

	scr := cm.ForScreen("sign-in")
	if scr["swiftui"].File != "Screens/SignInView.swift" {
		t.Fatalf("unexpected screen mapping: %+v", scr)
	}

	if cm.ForComponent("missing") != nil || cm.ForVariable("missing") != nil || cm.ForScreen("missing") != nil {
		t.Fatalf("expected nil for missing entries")
	}

	// Empty YAML yields empty CodeMap.
	empty, err := ParseCodeMap([]byte(""))
	if err != nil || empty == nil {
		t.Fatalf("empty ParseCodeMap = (%v, %v)", empty, err)
	}
}

func TestCodeMapInvalidAndNil(t *testing.T) {
	if _, err := ParseCodeMap([]byte("unknownSection:\n  foo: bar\n")); err == nil {
		t.Fatal("expected error for unknown top-level field")
	}
	if _, err := ParseCodeMap([]byte("components:\n  btn:\n    nsgo:\n      bogusField: 123\n")); err == nil {
		t.Fatal("expected error for unknown SymbolMap field")
	}
	if _, err := ParseCodeMap([]byte("- not\n- a\n- map\n")); err == nil {
		t.Fatal("expected error for non-mapping root")
	}

	var nilMap *CodeMap
	if nilMap.ForComponent("a") != nil {
		t.Fatal("expected nil from (*CodeMap)(nil).ForComponent")
	}
	if nilMap.ForVariable("a") != nil {
		t.Fatal("expected nil from (*CodeMap)(nil).ForVariable")
	}
	if nilMap.ForScreen("a") != nil {
		t.Fatal("expected nil from (*CodeMap)(nil).ForScreen")
	}
}
