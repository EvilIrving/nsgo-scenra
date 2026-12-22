package flowfile

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestAttrOrderCoversAllElementAttrs(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range attrOrder {
		if seen[a] {
			t.Errorf("attrOrder repeats %q", a)
		}
		seen[a] = true
	}
	for _, spec := range Elements {
		for _, a := range spec.Attrs {
			if !seen[a] {
				t.Errorf("element %q attribute %q is missing from attrOrder", spec.Kind, a)
			}
		}
	}
}

func TestPrimitivesRoundTrip(t *testing.T) {
	src := `design name="Client Kit" device=desktop
scroll axis="both" snap="start" scrollbar="hidden" sticky="true" class="flex-1"
  chart type="line" src="assets/metrics.csv" data="month,rev\nJan,10\nFeb,24" x="month" y="rev" series="team" legend="top" grid="true" axes="true" tooltip="true" smooth="true" inner="0.6" colors="#2563eb,#10b981" class="h-64"
  table columns="Name,Role" rows="Alice,Admin;Bob,User" src="assets/users.csv" striped="true" sortable="true" selectable="multi" pinLeft="1" pinRight="1" class="w-full"
  calendar selected="2026-12-01..2026-12-15" months="2" weekStart="mon" mode="range"
  map center="37.7749,-122.4194" zoom="13" pins="37.7749,-122.4194:HQ;37.78,-122.41:Cafe" route="37.7749,-122.4194;37.78,-122.41" theme="muted" class="h-72"
  switch key="darkMode" label="Dark mode" checked="true" disabled="false" variant="solid"
  slider key="volume" variant="primary" label="Volume" value="70" min="0" max="100" step="5" disabled="false"
  input key="email" variant="outline" label="Email" placeholder="you@example.com" value="a@b.com" disabled="false" multiline="true"
  select key="plan" variant="outline" label="Plan" placeholder="Pick one" value="Pro" options="Free,Pro,Team" disabled="false"
  checkbox key="agree" label="Agree" checked="false" disabled="false" variant="default"
  radio key="size" variant="card" label="Size" value="M" options="S|M|L" disabled="false"
  segmented key="range" variant="pill" label="Range" value="7d" options="1d,7d,30d" disabled="false"
  progress key="quota" variant="accent" label="Quota" value="65" min="0" max="100" ring="true"
  avatar key="owner" variant="circle" src="assets/alice.png" label="Alice Wu"
  overlay kind="sheet" open="true" side="bottom" trigger="openSheetBtn" class="p-4"
    text "Sheet body"
  end
end
`
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	formatted := f.Format()
	again, err := Parse(formatted)
	if err != nil {
		t.Fatalf("re-Parse failed: %v\n%s", err, formatted)
	}
	if again.Format() != formatted {
		t.Fatalf("Format not idempotent:\n%s\n---\n%s", formatted, again.Format())
	}
	if !IsContainerKind("scroll") || !IsContainerKind("overlay") || IsContainerKind("chart") || IsContainerKind("switch") {
		t.Fatal("IsContainerKind returned unexpected values")
	}
	for _, k := range []string{"switch", "slider", "input", "select", "checkbox", "radio", "segmented", "progress", "avatar"} {
		if !IsControlKind(k) {
			t.Errorf("IsControlKind(%q) = false", k)
		}
	}
	if IsControlKind("box") || IsControlKind("chart") || IsControlKind("scroll") {
		t.Error("non-control reported as control")
	}
	// Element names using common new primitive attrs like "label" stay valid.
	if _, err := ParseUI("text \"Hi\" name=label\n"); err != nil {
		t.Errorf("name=label rejected: %v", err)
	}
	// src and key remain reserved.
	if _, err := ParseUI("text \"Hi\" name=src\n"); err == nil {
		t.Error("name=src should stay reserved")
	}
	if _, err := ParseUI("text \"Hi\" name=key\n"); err == nil {
		t.Error("name=key should stay reserved")
	}
}

func TestPrimitivesValidationErrors(t *testing.T) {
	for src, want := range map[string]string{
		"scroll axis=diag\nend":        "unknown axis",
		"scroll snap=loose\nend":       "unknown snap",
		"scroll scrollbar=thin\nend":   "unknown scrollbar",
		"scroll sticky=yes\nend":       "not a boolean",
		"chart type=violin":            "unknown chart type",
		"chart legend=middle":          "unknown legend",
		"chart inner=1.5":              "inner=",
		"chart grid=yes":               "not a boolean",
		`chart data="{bad}"`:           "chart data:",
		"table selectable=column":      "unknown selectable",
		"table pinLeft=-1":             "non-negative integer",
		"table striped=maybe":          "not a boolean",
		`table columns="[bad"`:         "table columns:",
		"calendar mode=dark":           "unknown calendar mode",
		"calendar months=13":           "from 1 to 12",
		"calendar weekStart=tue":       "unknown weekStart",
		"calendar selected=2026-99-01": "not a valid date",
		"map center=99,0":              "latitude",
		"map center=10,200":            "longitude",
		"map zoom=30":                  "0 to 22",
		"map theme=neon":               "unknown map theme",
		`map pins="95,0:Bad"`:          "latitude",
		`map route="[[10]]"`:           "point 0",
		"overlay kind=modal\nend":      "unknown overlay kind",
		"overlay side=middle\nend":     "unknown overlay side",
		"overlay open=1\nend":          "not a boolean",
		`overlay trigger="bad name"`:   "trigger",
		"switch checked=yes":           "not a boolean",
		"switch value=1":               "switch takes no attribute",
		"slider min=10 max=5":          "must be less than max",
		"slider step=0":                "positive number",
		"slider value=abc":             "not a number",
		"input multiline=yes":          "not a boolean",
		"progress min=10 max=5":        "must not exceed max",
		"progress ring=yes":            "not a boolean",
		`avatar src="assets/clip.mp4"`: "is a video",
		`avatar src="assets/cup.glb"`:  "is a 3D model",
		`switch key="1bad"`:            "not a message key",
		`segmented variant="a b"`:      "not an ID",
		"scroll\n  text \"x\"":         "scroll has no end",
		"overlay\n  text \"x\"":        "overlay has no end",
		"chart\n  text \"x\"\nend":     "end closes no box",
	} {
		if _, err := ParseUI(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got err=%v, want substring %q", src, err, want)
		}
	}
	if _, err := Parse("design\nbox\n  calendar mode=year\nend\n"); err == nil || !strings.Contains(err.Error(), "unknown calendar mode") {
		t.Errorf("calendar mode inside design: %v", err)
	}
}

func TestParseOptions(t *testing.T) {
	if got := ParseOptions("Day, Week, Month"); !slices.Equal(got, []string{"Day", "Week", "Month"}) {
		t.Fatalf("comma options = %v", got)
	}
	if got := ParseOptions("A, B|C, D"); !slices.Equal(got, []string{"A, B", "C, D"}) {
		t.Fatalf("pipe options = %v", got)
	}
	if got := ParseOptions(`["One, Two", "Three"]`); !slices.Equal(got, []string{"One, Two", "Three"}) {
		t.Fatalf("json options = %v", got)
	}
	if got := ParseOptions("   "); got != nil {
		t.Fatalf("blank options = %v", got)
	}
}

func TestParseChartData(t *testing.T) {
	// Pivoted CSV with series=
	el := Element{
		Kind: "chart",
		Attrs: map[string]string{
			"type":   "line",
			"data":   "month,region,sales\nJan,US,10\nJan,EU,7\nFeb,US,15\nFeb,EU,9",
			"x":      "month",
			"y":      "sales",
			"series": "region",
			"smooth": "true",
			"inner":  "60%",
			"colors": "#2563eb,#10b981",
		},
	}
	spec, err := ParseChartData(el)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(spec.Labels, []string{"Jan", "Feb"}) {
		t.Fatalf("Labels = %v", spec.Labels)
	}
	if len(spec.Data) != 2 || spec.Data[0].Name != "US" || !slices.Equal(spec.Data[0].Values, []float64{10, 15}) {
		t.Fatalf("Data[0] = %+v", spec.Data)
	}
	if spec.Smooth == nil || !*spec.Smooth {
		t.Fatalf("Smooth = %v", spec.Smooth)
	}
	if spec.Inner == nil || math.Abs(*spec.Inner-0.6) > 1e-9 {
		t.Fatalf("Inner = %v", spec.Inner)
	}
	if !slices.Equal(spec.Colors, []string{"#2563eb", "#10b981"}) {
		t.Fatalf("Colors = %v", spec.Colors)
	}

	// JSON object rows preserving key order
	jsonEl := Element{
		Kind: "chart",
		Attrs: map[string]string{
			"type": "bar",
			"data": `[{"day":"Mon","web":4,"ios":2},{"day":"Tue","web":6,"ios":5}]`,
		},
	}
	jSpec, err := ParseChartData(jsonEl)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(jSpec.Columns, []string{"day", "web", "ios"}) || !slices.Equal(jSpec.Labels, []string{"Mon", "Tue"}) {
		t.Fatalf("JSON spec = %+v", jSpec)
	}
	if len(jSpec.Data) != 2 || jSpec.Data[1].Name != "ios" || !slices.Equal(jSpec.Data[1].Values, []float64{2, 5}) {
		t.Fatalf("JSON Data = %+v", jSpec.Data)
	}

	// Sparkline numeric array
	spark, err := ParseChartData(Element{Kind: "chart", Attrs: map[string]string{"type": "sparkline", "data": "[10, 14, 12, 18]"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(spark.Data) != 1 || !slices.Equal(spark.Data[0].Values, []float64{10, 14, 12, 18}) {
		t.Fatalf("sparkline = %+v", spark)
	}
}

func TestParseTableData(t *testing.T) {
	el := Element{
		Kind: "table",
		Attrs: map[string]string{
			"columns":    `[{"key":"name","label":"Name","align":"left"},{"key":"role","label":"Role","width":"120px"}]`,
			"rows":       `[{"name":"Alice","role":"Admin"},{"name":"Bob","role":"User"}]`,
			"striped":    "true",
			"sortable":   "true",
			"selectable": "row",
			"pinLeft":    "1",
		},
	}
	spec, err := ParseTableData(el)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Columns) != 2 || spec.Columns[0].Align != "left" || spec.Columns[1].Width != "120px" {
		t.Fatalf("Columns = %+v", spec.Columns)
	}
	if len(spec.Rows) != 2 || !slices.Equal(spec.Rows[0], []string{"Alice", "Admin"}) || !slices.Equal(spec.Rows[1], []string{"Bob", "User"}) {
		t.Fatalf("Rows = %+v", spec.Rows)
	}
	if !spec.Striped || !spec.Sortable || spec.Selectable != "row" || spec.PinLeft != 1 {
		t.Fatalf("flags = %+v", spec)
	}

	// CSV with header inference
	csvSpec, err := ParseTableData(Element{Kind: "table", Attrs: map[string]string{"rows": "Name,Score;Ada,99;Lin,88"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(csvSpec.Columns) != 2 || csvSpec.Columns[0].Label != "Name" || len(csvSpec.Rows) != 2 || csvSpec.Rows[0][1] != "99" {
		t.Fatalf("csvSpec = %+v", csvSpec)
	}
}

func TestParseMapSpec(t *testing.T) {
	el := Element{
		Kind: "map",
		Attrs: map[string]string{
			"center": "37.7749,-122.4194",
			"zoom":   "12.5",
			"pins":   "37.7749,-122.4194:HQ;37.78,-122.41:Cafe",
			"route":  `[[37.7749,-122.4194],[37.78,-122.41]]`,
			"theme":  "dark",
		},
	}
	spec, err := ParseMapSpec(el)
	if err != nil {
		t.Fatal(err)
	}
	if !spec.HasCenter || !spec.HasZoom || spec.Zoom != 12.5 || spec.Theme != "dark" {
		t.Fatalf("spec = %+v", spec)
	}
	if len(spec.Pins) != 2 || spec.Pins[0].Label != "HQ" || spec.Pins[1].Label != "Cafe" {
		t.Fatalf("Pins = %+v", spec.Pins)
	}
	if len(spec.Route) != 2 || spec.Route[1].Lng != -122.41 {
		t.Fatalf("Route = %+v", spec.Route)
	}
}

func TestNestedComponentAndTapPaths(t *testing.T) {
	for path, want := range map[string]string{
		"components/button.scenra":          "button",
		"components/buttons/primary.scenra": "buttons/primary",
		"components/a/b/c.scenra":           "a/b/c",
		"components/../secret.scenra":       "",
		"components/buttons/../btn.scenra":  "",
		"components/.hidden/btn.scenra":     "",
		"components/buttons/.btn.scenra":    "",
		"components//btn.scenra":            "",
		"/components/btn.scenra":            "",
		`components\buttons\btn.scenra`:     "",
		"buttons/primary.scenra":            "",
		"components/buttons/primary.txt":    "",
	} {
		if got, ok := ComponentName(path); got != want || ok != (want != "") {
			t.Errorf("ComponentName(%q) = (%q, %v), want (%q, %v)", path, got, ok, want, want != "")
		}
	}
	if got := ComponentPath("buttons/primary"); got != "components/buttons/primary.scenra" {
		t.Fatalf("ComponentPath = %q", got)
	}
	if _, err := Parse("component\nuse buttons/primary\n"); err != nil {
		t.Fatalf("nested use failed: %v", err)
	}
	for _, bad := range []string{"../secret", "buttons/../primary", "/buttons/primary", "buttons//primary", ".hidden/btn", "buttons/.btn", "buttons/"} {
		if ValidComponentName(bad) {
			t.Errorf("ValidComponentName(%q) = true, want false", bad)
		}
	}

	for _, okName := range []string{"home", "Sign in", "auth/login", "screens/auth/login", "flows/onboarding/signup"} {
		if !ValidDesignName(okName) {
			t.Errorf("ValidDesignName(%q) = false, want true", okName)
		}
		if _, err := ParseTap("open " + okName); err != nil {
			t.Errorf("ParseTap(open %q): %v", okName, err)
		}
	}
	for _, badName := range []string{"../x", "auth/../login", "/auth/login", "auth//login", ".hidden/login", "auth/.login", "auth/", "auth/login.scenra", `auth\login`, "auth/ /login"} {
		if ValidDesignName(badName) {
			t.Errorf("ValidDesignName(%q) = true, want false", badName)
		}
	}
}

func TestNonColorModeOverrides(t *testing.T) {
	src := `
modes:
  density: [comfortable, compact]
variables:
  radius:
    light: 12px
    dark: 8px
  border-width:
    light: 1px
    dark: 1.5px
  surface-opacity:
    light: 0.9
    dark: 0.75
  card-shadow:
    light: 0 2px 8px #00000014
    dark: 0 4px 16px #00000073
  spacing:
    comfortable: 16px
    compact: 10px
`
	v, err := ParseVariables([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if p := v.Problems(nil); len(p) > 0 {
		t.Fatalf("unexpected Problems: %v", p)
	}
	light := v.Resolve([]string{"light", "comfortable"}, nil)
	dark := v.Resolve([]string{"dark", "compact"}, nil)
	if light.Values["radius"].String() != "12px" || dark.Values["radius"].String() != "8px" {
		t.Fatalf("radius light=%s dark=%s", light.Values["radius"], dark.Values["radius"])
	}
	if light.Values["surface-opacity"].String() != "0.9" || dark.Values["surface-opacity"].String() != "0.75" {
		t.Fatalf("opacity light=%s dark=%s", light.Values["surface-opacity"], dark.Values["surface-opacity"])
	}
	if light.Values["card-shadow"].String() == dark.Values["card-shadow"].String() {
		t.Fatalf("card-shadow did not override in dark mode")
	}
	if light.Values["spacing"].String() != "16px" || dark.Values["spacing"].String() != "10px" {
		t.Fatalf("spacing light=%s dark=%s", light.Values["spacing"], dark.Values["spacing"])
	}

	// Kind mismatches across light/dark remain rejected.
	bad, err := ParseVariables([]byte("variables:\n  radius:\n    light: 12px\n    dark: \"#111111\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p := strings.Join(bad.Problems(nil), "\n"); !strings.Contains(p, "keep a variable one kind") {
		t.Fatalf("expected kind mismatch problem, got %q", p)
	}
}

func TestPrimitiveOverridesAndPatch(t *testing.T) {
	comp, err := ParseUI(`box name="card"
  calendar name="cal" mode="single"
  segmented name="seg" variant="solid" options="Day,Week"
  switch name="toggle" checked="false"
  chart name="rev" type="bar" grid="true" data="m,v;Jan,10"
  avatar name="pic" src="assets/a.png"
end
`)
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]Part{"card": {UI: comp}}
	find := func(name string) (Part, bool) { p, ok := parts[name]; return p, ok }
	use, err := ParseUI(`use card cal.mode="range" seg.variant="pill" toggle.checked="true" rev.grid="false" pic.src="assets/b.png"`)
	if err != nil {
		t.Fatal(err)
	}
	if p := OverrideProblems(use[0], find); len(p) > 0 {
		t.Fatalf("OverrideProblems: %v", p)
	}
	inst := Instance(use[0], parts["card"])
	if got := inst[0].Children[0].Attr("mode"); got != "range" {
		t.Fatalf("cal.mode = %q, want range", got)
	}
	if got := inst[0].Children[1].Attr("variant"); got != "pill" {
		t.Fatalf("seg.variant = %q, want pill", got)
	}
	if got := inst[0].Children[2].Attr("checked"); got != "true" {
		t.Fatalf("toggle.checked = %q, want true", got)
	}
	if got := inst[0].Children[3].Attr("grid"); got != "false" {
		t.Fatalf("rev.grid = %q, want false", got)
	}
	if got := inst[0].Children[4].Attr("src"); got != "assets/b.png" {
		t.Fatalf("pic.src = %q, want assets/b.png", got)
	}

	// Invalid primitive overrides are caught.
	badUse, err := ParseUI(`use card cal.mode="dark" toggle.value="1" pic.src="assets/clip.mp4" rev.data="{bad}" card="nope"`)
	if err != nil {
		t.Fatalf("ParseUI badUse: %v", err)
	}
	probs := strings.Join(OverrideProblems(badUse[0], find), "\n")
	for _, want := range []string{"unknown calendar mode", "takes no value", ", a video", "chart data:", "which has none"} {
		if !strings.Contains(probs, want) {
			t.Errorf("OverrideProblems missing %q in:\n%s", want, probs)
		}
	}

	// Patch insert_child into scroll and overlay works.
	base, err := Parse("design\nscroll axis=y\nend\noverlay kind=dialog\nend\n")
	if err != nil {
		t.Fatal(err)
	}
	patched, err := ApplyDesignPatch(base, "", []DesignPatchOp{
		{Op: "insert_child", Path: "0", Content: `switch key="notify" label="Notify" checked="true"`},
		{Op: "insert_child", Path: "1", Content: `text "Confirm"`},
	})
	if err != nil {
		t.Fatalf("ApplyDesignPatch: %v", err)
	}
	if len(patched.Screens[0].UI[0].Children) != 1 || len(patched.Screens[0].UI[1].Children) != 1 {
		t.Fatalf("patched UI = %+v", patched.Screens[0].UI)
	}
}

func TestCustomIconPacksAcceptedAndValidated(t *testing.T) {
	f, err := Parse(`design
icon custom:ig-heart
icon sf:star-fill
icon mat:home
icon lucide:home
`)
	if err != nil {
		t.Fatalf("Parse valid pack icons failed: %v", err)
	}
	wantTexts := []string{"custom:ig-heart", "sf:star-fill", "mat:home", "lucide:house"}
	for i, want := range wantTexts {
		if got := f.Screens[0].UI[i].Text; got != want {
			t.Errorf("icon[%d].Text = %q, want %q", i, got, want)
		}
	}
	for _, bad := range []string{
		"design\nicon lucide:nonexistent\n",
		"design\nicon custom:../bad\n",
		"design\nicon custom:a/b\n",
		"design\nicon custom:\n",
	} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", bad)
		}
	}

	comp, err := ParseUI(`icon heart name=ic`)
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]Part{"card": {UI: comp}}
	find := func(name string) (Part, bool) { p, ok := parts[name]; return p, ok }
	useOK, err := ParseUI(`use card ic="sf:star-fill"`)
	if err != nil {
		t.Fatal(err)
	}
	if p := OverrideProblems(useOK[0], find); len(p) > 0 {
		t.Fatalf("OverrideProblems valid pack icon: %v", p)
	}
	if got := Instance(useOK[0], parts["card"])[0].Text; got != "sf:star-fill" {
		t.Fatalf("Instance icon text = %q, want sf:star-fill", got)
	}
	useBad, err := ParseUI(`use card ic="custom:../bad"`)
	if err != nil {
		t.Fatal(err)
	}
	if p := OverrideProblems(useBad[0], find); len(p) == 0 {
		t.Fatal("OverrideProblems accepted custom:../bad")
	}

	patched, err := ApplyDesignPatch(f, "", []DesignPatchOp{
		{Op: "set_text", Path: "0", Value: "custom:brand-mark"},
	})
	if err != nil {
		t.Fatalf("set_text pack icon failed: %v", err)
	}
	if got := patched.Screens[0].UI[0].Text; got != "custom:brand-mark" {
		t.Fatalf("patched icon text = %q, want custom:brand-mark", got)
	}
	if _, err := ApplyDesignPatch(f, "", []DesignPatchOp{
		{Op: "set_text", Path: "0", Value: "lucide:nonexistent"},
	}); err == nil {
		t.Fatal("set_text accepted lucide:nonexistent")
	}
}

func TestCalendarModesSkipVariableModeValidation(t *testing.T) {
	f, err := Parse("design\ncalendar mode=\"range\"\ncalendar mode=\"single\"\ncalendar mode=\"month\"\n")
	if err != nil {
		t.Fatalf("Parse calendar modes failed: %v", err)
	}
	for i, want := range []string{"range", "single", "month"} {
		if got := f.Screens[0].UI[i].Attr("mode"); got != want {
			t.Errorf("calendar[%d].mode = %q, want %q", i, got, want)
		}
	}
}

func TestSmallComponentSizeBounds(t *testing.T) {
	comp, err := Parse("component width=72 height=88\nbox class=\"size-full\"\nend\n")
	if err != nil {
		t.Fatalf("Parse small component failed: %v", err)
	}
	if w, h := comp.Size(0); w != 72 || h != 88 {
		t.Fatalf("component Size = %dx%d, want 72x88", w, h)
	}
	patched, err := ApplyDesignPatch(comp, "", []DesignPatchOp{
		{Op: "set_screen_attr", Attr: "width", Value: "24"},
		{Op: "set_screen_attr", Attr: "height", Value: "24"},
	})
	if err != nil {
		t.Fatalf("ApplyDesignPatch small component size failed: %v", err)
	}
	if w, h := patched.Size(0); w != 24 || h != 24 {
		t.Fatalf("patched component Size = %dx%d, want 24x24", w, h)
	}
	if _, err := Parse("component width=15 height=15\n"); err == nil {
		t.Fatal("component smaller than MinComponentSize should fail")
	}
	if _, err := Parse("design width=72 height=88\n"); err == nil {
		t.Fatal("design smaller than MinSize should still fail")
	}
}

func TestStickyBoxInsideScrollAndKeysSkipControls(t *testing.T) {
	src := "design\nscroll axis=\"y\"\n  box sticky=\"true\" class=\"bg-background\"\n    text \"Header\"\n  end\n  box class=\"sticky top-0\"\n    text \"Row\"\n  end\nend\n"
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse sticky box failed: %v", err)
	}
	formatted := f.Format()
	again, err := Parse(formatted)
	if err != nil {
		t.Fatalf("re-Parse sticky box failed: %v\n%s", err, formatted)
	}
	if again.Format() != formatted {
		t.Fatalf("sticky box Format not idempotent:\n%s\n---\n%s", formatted, again.Format())
	}
	if got := again.Screens[0].UI[0].Children[0].Attr("sticky"); got != "true" {
		t.Fatalf("sticky attr lost on round-trip: %q", got)
	}
	if _, err := Parse("design\nscroll\n  box sticky=\"yes\"\n  end\nend\n"); err == nil || !strings.Contains(err.Error(), "not a boolean") {
		t.Fatalf("invalid box sticky err = %v, want not a boolean", err)
	}

	els, err := ParseUI("text \"Title\" key=screenTitle\nrich\n  span \"Note\" key=noteSpan\nend\nswitch key=darkMode label=\"Dark\"\ninput key=email label=\"Email\"\navatar key=owner label=\"Ada\"\nuse card title.key=cardTitle\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"screenTitle", "noteSpan", "cardTitle"}
	if got := Keys(els); !slices.Equal(got, want) {
		t.Fatalf("Keys() = %v, want %v", got, want)
	}
}
