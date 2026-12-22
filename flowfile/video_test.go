package flowfile

import (
	"slices"
	"strings"
	"testing"
)

func TestVideosParseAndFormatWithTheirPosters(t *testing.T) {
	src := "design\nvideo \"The cup turning\" class=\"h-40 object-contain\" poster=assets/cup.png src=assets/cup.mp4\n"
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	el := f.Screens[0].UI[0]
	if el.Kind != "video" || el.Text != "The cup turning" || el.Attr("src") != "assets/cup.mp4" || el.Attr("poster") != "assets/cup.png" {
		t.Fatalf("video read as %+v", el)
	}
	want := "video \"The cup turning\" src=\"assets/cup.mp4\" poster=\"assets/cup.png\" class=\"h-40 object-contain\"\n"
	if got := FormatUI(f.Screens[0].UI); got != want {
		t.Fatalf("formatted %q, want %q", got, want)
	}
	for line, want := range map[string]string{
		"design\nvideo \"Clip\" rendering=pixelated\n": `video takes no attribute "rendering"`,
		"design\nimage \"Pic\" poster=assets/a.png\n":  `image takes no attribute "poster"`,
		"design\nvideo \"Clip\" name=poster\n":         `name "poster" is not a name`,
	} {
		if _, err := Parse(line); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", line, err, want)
		}
	}
}

func TestVideosAreClipsOfTheAssetsFolder(t *testing.T) {
	for p, want := range map[string]bool{
		"assets/turntable.mp4":   true,
		"assets/models/cup.MOV":  true,
		"assets/cup.m4v":         true,
		"assets/cup.webm":        false,
		"assets/cup.png":         false,
		"videos/cup.mp4":         false,
		"assets/../cup.mp4":      false,
		"design/assets/cup.mp4":  false,
		"assets/cup.mp4.partial": false,
	} {
		if IsVideo(p) != want {
			t.Errorf("IsVideo(%q) is %v", p, !want)
		}
		if IsVideo(p) && IsAsset(p) {
			t.Errorf("%q is both a picture and a video", p)
		}
	}
	els, err := ParseUI("video \"a\" src=assets/a.mp4 poster=assets/a.png\nimage \"b\" src=assets/b.png\nbox\n  use card clip.src=assets/c.mov pic.src=assets/d.png clip.poster=assets/e.jpg\nend\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := Images(els); !slices.Equal(got, []string{"assets/a.png", "assets/b.png", "assets/e.jpg", "assets/d.png"}) {
		t.Errorf("images %v", got)
	}
	if got := Videos(els); !slices.Equal(got, []string{"assets/a.mp4", "assets/c.mov"}) {
		t.Errorf("videos %v", got)
	}
}

func TestUsesChangeTheClipsAndPostersOfVideos(t *testing.T) {
	part := Part{UI: []Element{
		{Kind: "video", Text: "Clip", Attrs: map[string]string{"name": "clip", "src": "assets/a.mp4"}},
		{Kind: "image", Text: "Pic", Attrs: map[string]string{"name": "pic"}},
		{Kind: "text", Text: "Hi", Attrs: map[string]string{"name": "label"}},
	}}
	parts := func(name string) (Part, bool) { return part, name == "card" }
	use := func(attrs map[string]string) Element { return Element{Kind: "use", Text: "card", Attrs: attrs} }
	drawn := Instance(use(map[string]string{"clip.src": "assets/b.mov", "clip.poster": "assets/b.png"}), part)
	if drawn[0].Attr("src") != "assets/b.mov" || drawn[0].Attr("poster") != "assets/b.png" {
		t.Fatalf("the use drew %+v", drawn[0])
	}
	for key, want := range map[string]string{
		"clip.src":     "",
		"clip.poster":  "",
		"pic.poster":   "sets the poster of pic, a image, which only videos take",
		"label.src":    "sets the src of label, a text, which only images, videos, models, avatars, charts and tables take",
		"label.poster": "sets the poster of label, a text, which only videos take",
	} {
		value := "assets/b.png"
		if key == "clip.src" {
			value = "assets/b.mp4"
		}
		got := strings.Join(OverrideProblems(use(map[string]string{key: value}), parts), "; ")
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
	if got := strings.Join(OverrideProblems(use(map[string]string{"pic.src": "assets/b.mp4"}), parts), "; "); !strings.Contains(got, "sets the src of pic, an image, to assets/b.mp4, a video") {
		t.Errorf("a clip given an image: %q", got)
	}
	if got := strings.Join(OverrideProblems(use(map[string]string{"clip.src": "assets/b.png"}), parts), "; "); !strings.Contains(got, "sets the src of clip, a video, to assets/b.png, which is no file ending in .mp4, .mov, .m4v") {
		t.Errorf("a picture given a video: %q", got)
	}
}
