package scenraview

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestFontAssetDiscoveryAndInheritance(t *testing.T) {
	outer := folderOfFiles(t, map[string]string{
		"assets/fonts/outside.ttf":              "outside-font",
		"repo/assets/fonts/NotoSerifSC.otf":     "root-serif",
		"repo/assets/fonts/Display.TTF":         "root-display",
		"repo/assets/fonts/sub/Gothic.otf":      "root-gothic",
		"repo/assets/fonts/README.txt":          "not-a-font",
		"repo/assets/loose.ttf":                 "not-in-fonts-dir",
		"repo/design/hud.scenra":                "design\ntext \"Title\" class=\"font-serif\"\n",
		"repo/design/assets/fonts/Display.TTF":  "design-display",
		"repo/design/assets/fonts/empty.ttf":    "",
		"repo/design/mobile/hud.scenra":         "design\ntext \"Mobile\" class=\"font-serif\"\n",
		"repo/design/mobile/assets/fonts/m.ttf": "mobile-font",
	})
	repo := filepath.Join(outer, "repo")
	design := filepath.Join(repo, "design")
	mobile := filepath.Join(design, "mobile")

	_, _, pics, cache, _, _ := tree{bound: repo}.scan(design, nil)
	if got := string(pics["assets/fonts/NotoSerifSC.otf"].data); got != "root-serif" {
		t.Fatalf("inherited serif = %q, want %q", got, "root-serif")
	}
	if got := string(pics["assets/fonts/sub/Gothic.otf"].data); got != "root-gothic" {
		t.Fatalf("inherited nested gothic = %q, want %q", got, "root-gothic")
	}
	if got := string(pics["assets/fonts/Display.TTF"].data); got != "design-display" {
		t.Fatalf("overridden display = %q, want %q", got, "design-display")
	}
	for _, excluded := range []string{
		"assets/fonts/outside.ttf",
		"assets/fonts/README.txt",
		"assets/loose.ttf",
		"assets/fonts/empty.ttf",
	} {
		if _, ok := pics[excluded]; ok {
			t.Errorf("unexpected asset %q in scan", excluded)
		}
	}

	// Opening design/ directly with bound=design does not escape to repo/assets/fonts/.
	_, _, bounded, _, _, _ := tree{bound: design}.scan(design, nil)
	if _, ok := bounded["assets/fonts/NotoSerifSC.otf"]; ok {
		t.Fatal("bounded scan of design/ escaped into repo/assets/fonts/")
	}
	if got := string(bounded["assets/fonts/Display.TTF"].data); got != "design-display" {
		t.Fatalf("bounded local display = %q, want %q", got, "design-display")
	}

	// Nested platform inherits both parent design/assets/fonts/ and repo/assets/fonts/.
	_, _, mobilePics, _, _, _ := tree{bound: repo}.scan(mobile, nil)
	if got := string(mobilePics["assets/fonts/NotoSerifSC.otf"].data); got != "root-serif" {
		t.Fatalf("mobile inherited root serif = %q, want %q", got, "root-serif")
	}
	if got := string(mobilePics["assets/fonts/Display.TTF"].data); got != "design-display" {
		t.Fatalf("mobile inherited design display = %q, want %q", got, "design-display")
	}
	if got := string(mobilePics["assets/fonts/m.ttf"].data); got != "mobile-font" {
		t.Fatalf("mobile own font = %q, want %q", got, "mobile-font")
	}

	// Rescan picks up font modifications, additions and deletions.
	serifPath := filepath.Join(repo, "assets", "fonts", "NotoSerifSC.otf")
	if err := os.WriteFile(serifPath, []byte("root-serif-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	addedPath := filepath.Join(repo, "assets", "fonts", "Added.otf")
	if err := os.WriteFile(addedPath, []byte("added-font"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, pics2, cache, _, _ := tree{bound: repo}.scan(design, cache)
	if got := string(pics2["assets/fonts/NotoSerifSC.otf"].data); got != "root-serif-v2" {
		t.Fatalf("rescanned serif = %q, want %q", got, "root-serif-v2")
	}
	if got := string(pics2["assets/fonts/Added.otf"].data); got != "added-font" {
		t.Fatalf("rescanned added font = %q, want %q", got, "added-font")
	}
	if err := os.Remove(addedPath); err != nil {
		t.Fatal(err)
	}
	_, _, pics3, _, _, _ := tree{bound: repo}.scan(design, cache)
	if _, ok := pics3["assets/fonts/Added.otf"]; ok {
		t.Fatal("deleted font still present after rescan")
	}

	// ProjectFiles includes project and inherited fonts and omits shadowed root fonts.
	files, err := ProjectFiles(repo, "design/hud.scenra")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"assets/fonts/NotoSerifSC.otf",
		"assets/fonts/sub/Gothic.otf",
		"design/assets/fonts/Display.TTF",
		"design/hud.scenra",
		"design/mobile/hud.scenra",
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, want) {
		t.Fatalf("ProjectFiles(design/hud.scenra) = %v, want %v", got, want)
	}
	if _, ok := files["assets/fonts/Display.TTF"]; ok {
		t.Fatal("shadowed root font should be omitted from ProjectFiles")
	}
}

func TestFontRegistrationDeduplication(t *testing.T) {
	var registered []string
	reg := fontRegistry{
		register: func(_ *core.Scope, data []byte) error {
			registered = append(registered, string(data))
			return nil
		},
	}

	pics := assets{
		"assets/fonts/a.ttf":     {data: []byte("font-a")},
		"assets/fonts/b.otf":     {data: []byte("font-b")},
		"assets/fonts/copy.ttf":  {data: []byte("font-a")}, // identical content
		"assets/fonts/empty.ttf": {data: nil},
		"assets/icon.png":        {data: []byte("png-bytes")},
	}
	reg.registerAll(nil, pics)
	if !slices.Equal(registered, []string{"font-a", "font-b"}) {
		t.Fatalf("first registerAll = %v, want [font-a font-b]", registered)
	}

	// Calling again with the same assets registers nothing new.
	reg.registerAll(nil, pics)
	if len(registered) != 2 {
		t.Fatalf("second registerAll re-registered fonts: %v", registered)
	}

	// Updating a font file's content registers the new bytes once.
	pics["assets/fonts/a.ttf"] = asset{data: []byte("font-a-v2")}
	reg.registerAll(nil, pics)
	if !slices.Equal(registered, []string{"font-a", "font-b", "font-a-v2"}) {
		t.Fatalf("updated registerAll = %v, want [font-a font-b font-a-v2]", registered)
	}
}

func TestEditorAndStillRegisterProjectFontsWithDeduplication(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	orig := projectFonts.register
	projectFonts.mu.Lock()
	origSeen := projectFonts.seen
	projectFonts.seen = nil
	projectFonts.register = func(_ *core.Scope, data []byte) error {
		mu.Lock()
		calls = append(calls, string(data))
		mu.Unlock()
		return nil
	}
	projectFonts.mu.Unlock()
	t.Cleanup(func() {
		projectFonts.mu.Lock()
		projectFonts.seen = origSeen
		projectFonts.register = orig
		projectFonts.mu.Unlock()
	})
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(calls)
	}

	repo := folderOfFiles(t, map[string]string{
		"assets/fonts/NotoSerifSC.otf": "root-serif-bytes",
		"design/assets/fonts/Mono.ttf": "local-mono-bytes",
		"design/hud.scenra":            "design\ntext \"HUD\" class=\"font-serif\"\n",
	})

	// Editor scans and registers both inherited and local fonts once.
	app, e := startEditor(t)
	if err := e.OpenPath(repo); err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(5*time.Second, func() bool {
		return len(snapshot()) == 2
	})
	if got := snapshot(); !slices.Equal(got, []string{"local-mono-bytes", "root-serif-bytes"}) {
		t.Fatalf("editor registered %v, want [local-mono-bytes root-serif-bytes]", got)
	}

	// A rescan with unchanged fonts does not re-register them.
	e.readFolder(repo)
	if got := snapshot(); len(got) != 2 {
		t.Fatalf("editor rescan re-registered fonts: %v", got)
	}

	// Still drawing the same project does not re-register already-seen fonts,
	// and registers any new font from Files.
	files, err := ProjectFiles(repo, "design/hud.scenra")
	if err != nil {
		t.Fatal(err)
	}
	given := fstest.MapFS{}
	for p, data := range files {
		given[p] = &fstest.MapFile{Data: data}
	}
	given["design/assets/fonts/Extra.otf"] = &fstest.MapFile{Data: []byte("still-extra-bytes")}
	source := string(files["design/hud.scenra"])
	stillApp := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Still{Source: source, Project: "design", Files: given, TestID: "still"}
	})
	stillApp.WaitFor("id:still >> text:HUD", 5*time.Second)
	stillApp.WaitUntil(5*time.Second, func() bool {
		return len(snapshot()) == 3
	})
	if got := snapshot(); !slices.Equal(got, []string{"local-mono-bytes", "root-serif-bytes", "still-extra-bytes"}) {
		t.Fatalf("Still registered %v, want [local-mono-bytes root-serif-bytes still-extra-bytes]", got)
	}
}

func TestVariablesFontResolutionAndUnknownClasses(t *testing.T) {
	const varsYAML = `variables:
  font-sans: Inter
  font-serif: Noto Serif SC
  font-mono: JetBrains Mono
  font-display: Cinzel Decorative
`
	const screenSrc = `design
text "Sans" class="font-sans"
text "Serif" class="font-serif"
text "Mono" class="font-mono"
text "Display" class="font-(--font-display)"
text "SerifToken" class="font-(--font-serif)"
`
	dir := folderOfFiles(t, map[string]string{
		"variables.yaml": varsYAML,
		"home.scenra":    screenSrc,
	})

	// Check and unknownClasses do not flag font-serif, font-sans, font-mono, or font-(--name).
	got, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "No problems found.") {
		t.Fatalf("Check flagged font classes:\n%s", got)
	}
	vars, err := flowfile.ParseVariables([]byte(varsYAML))
	if err != nil {
		t.Fatal(err)
	}
	f, err := flowfile.Parse(screenSrc)
	if err != nil {
		t.Fatal(err)
	}
	if unknown := unknownClasses(f.Screens[0], vars); len(unknown) > 0 {
		t.Fatalf("unknownClasses = %v, want none", unknown)
	}

	// themeOf configures Sans, Mono, Tokens and Tailwind font families.
	theme := themeOf(vars, nil)
	if theme.Sans != "Inter" || theme.Mono != "JetBrains Mono" {
		t.Fatalf("theme Sans=%q Mono=%q", theme.Sans, theme.Mono)
	}
	if theme.Tokens["font-serif"] != "Noto Serif SC" || theme.Tokens["font-display"] != "Cinzel Decorative" {
		t.Fatalf("theme Tokens = %v", theme.Tokens)
	}
	if theme.Tailwind == nil {
		t.Fatal("theme.Tailwind is nil, want fontFamily extension")
	}

	// Rendered texts resolve font-sans, font-serif, font-mono, and font-(--name)
	// to the configured font families.
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitFor("design >> text:SerifToken", 5*time.Second)

	wantFonts := map[string]string{
		"element-0/0": "Inter",
		"element-0/1": "Noto Serif SC",
		"element-0/2": "JetBrains Mono",
		"element-0/3": "Cinzel Decorative",
		"element-0/4": "Noto Serif SC",
	}
	for id, want := range wantFonts {
		if got := app.Find("id:" + id).TextStyle.Font.Family; got != want {
			t.Errorf("%s FontFamily = %q, want %q", id, got, want)
		}
	}
}

func TestFontLoadErrorsRecordedAndCleared(t *testing.T) {
	var reg fontRegistry
	var failErr error
	reg.register = func(_ *core.Scope, data []byte) error {
		if string(data) == "bad-font" {
			return failErr
		}
		return nil
	}
	failErr = os.ErrInvalid
	bad := assets{
		"assets/fonts/Broken.ttf": {data: []byte("bad-font")},
		"assets/fonts/Good.ttf":   {data: []byte("good-font")},
	}
	reg.registerAll(nil, bad)
	errs := reg.loadErrors()
	if len(errs) != 1 || errs[0].Path != "assets/fonts/Broken.ttf" || errs[0].Err == "" {
		t.Fatalf("loadErrors() = %+v, want single Broken.ttf error", errs)
	}
	// Rescanning unchanged bytes keeps the recorded error deterministically.
	reg.registerAll(nil, bad)
	if again := reg.loadErrors(); len(again) != 1 || again[0].Path != "assets/fonts/Broken.ttf" {
		t.Fatalf("second loadErrors() = %+v, want Broken.ttf preserved", again)
	}
	// Replacing the broken file with valid font bytes clears the path error.
	fixed := assets{
		"assets/fonts/Broken.ttf": {data: []byte("good-font-v2")},
	}
	reg.registerAll(nil, fixed)
	if cleared := reg.loadErrors(); len(cleared) != 0 {
		t.Fatalf("loadErrors() after valid replacement = %+v, want empty", cleared)
	}
}
