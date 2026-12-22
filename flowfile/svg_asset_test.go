package flowfile

import (
	"slices"
	"testing"
)

func TestSVGAssetsAreRecognizedAsImages(t *testing.T) {
	if !slices.Contains(AssetExts, ".svg") {
		t.Fatalf("AssetExts %v missing .svg", AssetExts)
	}
	for p, want := range map[string]struct{ asset, svg bool }{
		"assets/logo.svg":         {true, true},
		"assets/icons/mark.SVG":   {true, true},
		"assets/icons/mark.Svg":   {true, true},
		"./assets/logo.svg":       {true, true},
		"assets/logo.png":         {true, false},
		"assets/logo.svg.png":     {true, false},
		"assets/logo.mp4":         {false, false},
		"assets/logo.glb":         {false, false},
		"assets/fonts/serif.ttf":  {false, false},
		"svg/logo.svg":            {false, false},
		"a/assets/logo.svg":       {false, false},
		"assets/../logo.svg":      {false, false},
		"assets/models/mug.svg":   {true, true},
		"assets/icons/empty.webm": {false, false},
	} {
		if got := IsAsset(p); got != want.asset {
			t.Errorf("IsAsset(%q) = %v, want %v", p, got, want.asset)
		}
		if got := IsSVGAsset(p); got != want.svg {
			t.Errorf("IsSVGAsset(%q) = %v, want %v", p, got, want.svg)
		}
		if IsSVGAsset(p) && (IsVideo(p) || IsModel(p) || IsFont(p)) {
			t.Errorf("%q was misclassified as video, model, or font", p)
		}
	}
}

func TestImagesIncludeSVGAssetsWithoutVideoOrModelMisclassification(t *testing.T) {
	src := `design
image "Logo" src=assets/logo.svg class="size-8"
video "Turn" src=assets/turn.mp4 poster=assets/poster.svg
box
  use card icon.src=assets/icon.SVG logo.src=assets/logo.svg clip.src=assets/c.mov mesh.src=assets/m.glb
end
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	els := f.Screens[0].UI
	if got, want := Images(els), []string{"assets/logo.svg", "assets/poster.svg", "assets/icon.SVG"}; !slices.Equal(got, want) {
		t.Errorf("Images = %v, want %v", got, want)
	}
	if got, want := Videos(els), []string{"assets/turn.mp4", "assets/c.mov"}; !slices.Equal(got, want) {
		t.Errorf("Videos = %v, want %v", got, want)
	}
	if got, want := Models(els), []string{"assets/m.glb"}; !slices.Equal(got, want) {
		t.Errorf("Models = %v, want %v", got, want)
	}
	if got := f.Format(); got != "design\nimage \"Logo\" src=\"assets/logo.svg\" class=\"size-8\"\nvideo \"Turn\" src=\"assets/turn.mp4\" poster=\"assets/poster.svg\"\nbox\n  use \"card\" clip.src=\"assets/c.mov\" icon.src=\"assets/icon.SVG\" logo.src=\"assets/logo.svg\" mesh.src=\"assets/m.glb\"\nend\n" {
		t.Errorf("Format() =\n%s", got)
	}
}
