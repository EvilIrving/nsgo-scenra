package flowfile

import "testing"

func TestNormalizeIconName(t *testing.T) {
	cases := []struct {
		raw      string
		wantPack string
		wantName string
	}{
		{"assets/icons/heart.svg", "", "heart"},
		{"./assets/icons/heart.svg", "", "heart"},
		{"assets/icons/sf/star-fill.svg", "sf", "star-fill"},
		{"assets\\icons\\mat\\Search.SVG", "mat", "search"},
		{"assets/icons/sf/ui/arrow.svg", "sf", "ui/arrow"},
		{"sf:star-fill", "sf", "star-fill"},
		{"sf/star-fill", "sf", "star-fill"},
		{"custom:heart", "custom", "heart"},
		{"lucide:flame", "lucide", "flame"},
		{"flame", "", "flame"},
		{"", "", ""},
		{":", "", ""},
		{"assets/icons/.svg", "", ""},
	}
	for _, tc := range cases {
		pack, name := NormalizeIconName(tc.raw)
		if pack != tc.wantPack || name != tc.wantName {
			t.Errorf("NormalizeIconName(%q) = (%q, %q), want (%q, %q)", tc.raw, pack, name, tc.wantPack, tc.wantName)
		}
	}
}

func TestScanIconPathsAndRegistry(t *testing.T) {
	paths := []string{
		"assets/icons/heart.svg",
		"assets/icons/brand-logo.svg",
		"assets/icons/sf/star-fill.svg",
		"assets/icons/sf/bolt.svg",
		"assets/icons/mat/home.svg",
		"assets/icons/readme.md",
		"assets/photo.svg",
		"assets/icons/../../escape.svg",
	}
	reg := ScanIconPaths(paths)

	all := reg.List("")
	if len(all) != 5 {
		t.Fatalf("expected 5 registered SVG icons, got %d: %+v", len(all), all)
	}
	// Sorted by (Pack, Name): custom -> mat -> sf.
	if all[0].Pack != "custom" || all[0].Name != "brand-logo" ||
		all[1].Pack != "custom" || all[1].Name != "heart" ||
		all[2].Pack != "mat" || all[2].Name != "home" ||
		all[3].Pack != "sf" || all[3].Name != "bolt" ||
		all[4].Pack != "sf" || all[4].Name != "star-fill" {
		t.Fatalf("unexpected List(\"\") order: %+v", all)
	}

	sf := reg.List("sf")
	if len(sf) != 2 || sf[0].Name != "bolt" || sf[1].Name != "star-fill" {
		t.Fatalf("unexpected List(\"sf\"): %+v", sf)
	}

	for _, key := range []string{"heart", "custom:heart", "assets/icons/heart.svg"} {
		e, ok := reg.Lookup(key)
		if !ok || e.Pack != "custom" || e.Name != "heart" || e.RelPath != "assets/icons/heart.svg" {
			t.Errorf("Lookup(%q) = (%+v, %v)", key, e, ok)
		}
	}
	for _, key := range []string{"sf:star-fill", "sf/star-fill", "assets/icons/sf/star-fill.svg"} {
		e, ok := reg.Lookup(key)
		if !ok || e.Pack != "sf" || e.Name != "star-fill" || e.RelPath != "assets/icons/sf/star-fill.svg" {
			t.Errorf("Lookup(%q) = (%+v, %v)", key, e, ok)
		}
	}
	// Packed icons must not match bare lookup.
	if _, ok := reg.Lookup("star-fill"); ok {
		t.Error("expected bare lookup not to match packed icon sf:star-fill")
	}
	// lucide: always bypasses custom registry.
	reg.Register("lucide:heart", "assets/icons/ignored.svg")
	if _, ok := reg.Lookup("lucide:heart"); ok {
		t.Error("expected lucide:heart to bypass custom registry")
	}

	var nilReg *IconRegistry
	if _, ok := nilReg.Lookup("heart"); ok || nilReg.List("") != nil {
		t.Error("expected nil IconRegistry to return false/nil")
	}
}

func TestLookupWithFallbackAndIsKnownIcon(t *testing.T) {
	reg := ScanIconPaths([]string{
		"assets/icons/heart.svg",
		"assets/icons/brand-mark.svg",
		"assets/icons/sf/star-fill.svg",
	})

	// Bare custom icon takes precedence over built-in Lucide heart.
	e, luc, ok := LookupWithFallback("heart", reg)
	if !ok || luc != "" || e.RelPath != "assets/icons/heart.svg" {
		t.Errorf("bare heart = (%+v, %q, %v), want custom entry", e, luc, ok)
	}

	// Explicit lucide: bypasses custom heart and resolves to Lucide.
	e, luc, ok = LookupWithFallback("lucide:heart", reg)
	if !ok || luc != "heart" || e.RelPath != "" {
		t.Errorf("lucide:heart = (%+v, %q, %v), want lucide heart", e, luc, ok)
	}

	// Explicit lucide: with non-existent icon must not fall back to custom brand-mark.
	if IsKnownIcon("lucide:brand-mark", reg) {
		t.Error("expected lucide:brand-mark to be unknown")
	}

	// Bare flame falls back to Lucide (and alias "home" -> "house").
	_, luc, ok = LookupWithFallback("flame", reg)
	if !ok || luc != "flame" {
		t.Errorf("bare flame = (%q, %v), want lucide flame", luc, ok)
	}
	_, luc, ok = LookupWithFallback("home", reg)
	if !ok || luc != "house" {
		t.Errorf("bare home = (%q, %v), want lucide alias house", luc, ok)
	}

	// Explicit custom: or sf: never fall back to Lucide.
	if IsKnownIcon("custom:flame", reg) {
		t.Error("expected custom:flame not to fall back to Lucide")
	}
	if IsKnownIcon("sf:flame", reg) {
		t.Error("expected sf:flame not to fall back to Lucide")
	}
	if IsKnownIcon("assets/icons/flame.svg", reg) {
		t.Error("expected missing asset path assets/icons/flame.svg not to fall back to Lucide")
	}

	// Known checks with and without registry.
	if !IsKnownIcon("sf:star-fill", reg) || !IsKnownIcon("sf/star-fill", reg) {
		t.Error("expected sf:star-fill and sf/star-fill to be known")
	}
	if !IsKnownIcon("brand-mark", reg) || !IsKnownIcon("custom:brand-mark", reg) {
		t.Error("expected custom brand-mark to be known")
	}
	if IsKnownIcon("brand-mark", nil) || IsKnownIcon("sf:star-fill", nil) {
		t.Error("expected custom/pack icons to be unknown with nil registry")
	}
	if !IsKnownIcon("flame", nil) {
		t.Error("expected Lucide flame to be known with nil registry")
	}
}
