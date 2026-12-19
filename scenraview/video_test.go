package scenraview

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// placeholderIcon is the icon a placeholder node shows, nil when n is none.
func placeholderIcon(n core.Node) *core.SVG {
	v, ok := n.(core.View)
	if !ok || len(v.Children) != 1 {
		return nil
	}
	icon, ok := v.Children[0].(core.Icon)
	if !ok {
		return nil
	}
	return icon.SVG
}

func TestVideosPlayOnTheCanvasAndShowTheirPostersStill(t *testing.T) {
	poster := encodeTestPNG(t, 4, 4)
	pics := assets{
		"assets/turn.mp4": {file: "/project/assets/turn.mp4"},
		"assets/turn.png": {data: poster, width: 4, height: 4},
	}
	video := func(attrs map[string]string) flowfile.Element {
		attrs["class"] = "w-64 object-contain"
		return flowfile.Element{Kind: "video", Text: "Cup turning", Attrs: attrs}
	}
	live := selection{assets: pics, live: true}
	still := selection{assets: pics}

	n := elementBody(nil, video(map[string]string{"src": "assets/turn.mp4", "poster": "assets/turn.png"}), []int{0}, live)
	v, ok := n.(core.Video)
	if !ok {
		t.Fatalf("the canvas drew %T, want core.Video", n)
	}
	if v.Source != "/project/assets/turn.mp4" || !v.Muted || !v.Repeat || v.Controls || v.Paused || v.ResizeMode != core.Cover {
		t.Fatalf("the canvas plays %+v", v)
	}
	if v.Label != "Cup turning" || v.TestID != "element-0" || !strings.HasSuffix(v.Class, "w-64 object-contain") {
		t.Fatalf("the video is %q %q %q", v.Label, v.TestID, v.Class)
	}

	// A still drawing shows the poster as an image would.
	n = elementBody(nil, video(map[string]string{"src": "assets/turn.mp4", "poster": "assets/turn.png"}), []int{0}, still)
	img, ok := n.(core.Image)
	if !ok {
		t.Fatalf("a still drew %T, want core.Image", n)
	}
	if len(img.Source.Data) != len(poster) {
		t.Fatalf("the still shows %#v", img.Source)
	}

	for name, c := range map[string]struct {
		attrs map[string]string
		sel   selection
		icon  func() *core.SVG
	}{
		"no src":                     {map[string]string{}, live, lucide.Video},
		"no src, still":              {map[string]string{}, still, lucide.Video},
		"a missing clip":             {map[string]string{"src": "assets/gone.mp4", "poster": "assets/turn.png"}, live, lucide.VideoOff},
		"a picture":                  {map[string]string{"src": "assets/turn.png"}, live, lucide.VideoOff},
		"no poster, still":           {map[string]string{"src": "assets/turn.mp4"}, still, lucide.Video},
		"a missing clip, still":      {map[string]string{"src": "assets/gone.mp4"}, still, lucide.VideoOff},
		"a missing poster, still":    {map[string]string{"src": "assets/turn.mp4", "poster": "assets/gone.png"}, still, lucide.ImageOff},
		"a clip of files a host has": {map[string]string{"src": "assets/far.mp4"}, selection{assets: assets{"assets/far.mp4": {}}, live: true}, lucide.Video},
	} {
		if got := placeholderIcon(elementBody(nil, video(c.attrs), []int{0}, c.sel)); !reflect.DeepEqual(got, c.icon()) {
			t.Errorf("%s: drew a placeholder of %v", name, got)
		}
	}

	// Wireframes draw a video as they draw an image.
	wire := live
	wire.wireframe = true
	if n := elementBody(nil, video(map[string]string{"src": "assets/turn.mp4"}), []int{0}, wire); reflect.TypeOf(n) != reflect.TypeFor[core.Canvas]() {
		t.Fatalf("a wireframe drew %T", n)
	}
}

func TestTheEditorPlaysAProjectsVideosAndStillsShowPosters(t *testing.T) {
	source := "design\nvideo \"Cup turning\" src=assets/turn.mp4 poster=assets/turn.png class=\"w-64\"\n"
	dir := folderOfFiles(t, map[string]string{
		"assets/turn.mp4": "not decoded in tests",
		"assets/turn.png": string(encodeTestPNG(t, 4, 4)),
		"home.scenra":     source,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "home.scenra"))
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:element-0/0").Kind == nsgotest.KindVideo })
	v := app.Find("id:element-0/0").Video
	if !filepath.IsAbs(v.Source) || !strings.HasSuffix(filepath.ToSlash(v.Source), "/assets/turn.mp4") || !v.Muted || !v.Repeat || v.Controls {
		t.Fatalf("the canvas plays %+v", v)
	}

	still := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Still{Source: source, Project: dir, TestID: "still"}
	})
	still.WaitUntil(5*time.Second, func() bool { return still.Find("id:still >> id:element-0/0").Kind == nsgotest.KindImage })
}

func TestCheckReportsClipsVideosCannotPlay(t *testing.T) {
	dir := folderOfFiles(t, map[string]string{
		"assets/turn.mp4":        "clip",
		"assets/turn.png":        "picture",
		"fine.scenra":            "design\nvideo \"Cup\" src=assets/turn.mp4 poster=assets/turn.png\nuse card clip.src=assets/turn.mp4\n",
		"missing.scenra":         "design\nvideo \"Cup\" src=assets/gone.mov poster=assets/gone.png\n",
		"picture.scenra":         "design\nvideo \"Cup\" src=assets/turn.png\n",
		"remote.scenra":          "design\nvideo \"Cup\" src=https://example.com/cup.mp4\n",
		"outside.scenra":         "design\nvideo \"Cup\" src=clips/cup.mp4\n",
		"override.scenra":        "design\nuse card clip.src=assets/gone.m4v\n",
		"components/card.scenra": "component\nvideo \"Clip\" name=clip\n",
	})
	got, err := Check(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`missing.scenra: video src "assets/gone.mov": there is no assets/gone.mov`,
		`missing.scenra: src "assets/gone.png": there is no assets/gone.png`,
		`picture.scenra: video src "assets/turn.png": put the clip in assets/, as a file ending in .mp4, .mov, .m4v, and name it there`,
		`remote.scenra: video src "https://example.com/cup.mp4": put the clip in assets/`,
		`outside.scenra: video src "clips/cup.mp4": put the clip in assets/`,
		`override.scenra: video src "assets/gone.m4v": there is no assets/gone.m4v`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "fine.scenra") {
		t.Errorf("a video playing a clip of the project has problems:\n%s", got)
	}
}
