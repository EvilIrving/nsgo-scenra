package flowfile

import (
	"maps"
	"path"
	"slices"
	"strings"
)

// AssetsDir is the folder of a project's pictures, at its top, which an
// image's src names by their path in the project, such as
// assets/latte.jpg, so a design shows the project's own pictures.
const AssetsDir = "assets"

// AssetExts are the extensions of the pictures an image may show from
// the assets folder.
var AssetExts = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg"}

// VideoExts are the extensions of the clips a video may play from the assets folder: the MPEG-4 and QuickTime files the players NSGo drives on macOS, Windows and Linux all open, unlike WebM, which AVFoundation does not.
var VideoExts = []string{".mp4", ".mov", ".m4v"}

// DataExts are the extensions of the data files a chart or table may read from the assets folder.
var DataExts = []string{".csv", ".tsv", ".json"}

// FontsDir is the folder of a project's custom font files, under
// AssetsDir, which the editor and Still register for designs to use.
const FontsDir = AssetsDir + "/fonts"

// FontExts are the extensions of the font files a project may carry in
// FontsDir.
var FontExts = []string{".ttf", ".otf"}

// AssetPath is the path in the project, with slashes, of the picture an
// image's src names, when it names a file rather than a URL. Any path
// may name one, so the editor can say what is wrong with it.
func AssetPath(src string) (string, bool) {
	if src == "" || strings.Contains(src, "://") || strings.HasPrefix(src, "data:") {
		return "", false
	}
	return path.Clean(strings.TrimPrefix(src, "./")), true
}

// IsAsset reports whether the file at p, relative to the project's
// folder with slashes, is a picture of the assets folder.
func IsAsset(p string) bool {
	p = path.Clean(p)
	return strings.HasPrefix(p, AssetsDir+"/") && slices.Contains(AssetExts, strings.ToLower(path.Ext(p)))
}

// IsSVGAsset reports whether the file at p, relative to the project's
// folder with slashes, is an SVG picture of the assets folder.
func IsSVGAsset(p string) bool {
	p = path.Clean(p)
	return strings.HasPrefix(p, AssetsDir+"/") && strings.ToLower(path.Ext(p)) == ".svg"
}

// IsVideo reports whether the file at p, relative to the project's folder with slashes, is a clip of the assets folder.
func IsVideo(p string) bool {
	p = path.Clean(p)
	return strings.HasPrefix(p, AssetsDir+"/") && slices.Contains(VideoExts, strings.ToLower(path.Ext(p)))
}

// namesVideo reports whether src ends in a video's extension, which tells the clip a use gives a video from the picture it gives an image.
func namesVideo(src string) bool {
	return slices.Contains(VideoExts, strings.ToLower(path.Ext(src)))
}

// IsData reports whether the file at p, relative to the project's folder with slashes, is a data file of the assets folder.
func IsData(p string) bool {
	p = path.Clean(p)
	return strings.HasPrefix(p, AssetsDir+"/") && slices.Contains(DataExts, strings.ToLower(path.Ext(p)))
}

// namesData reports whether src ends in a data file's extension, which tells the data source a use gives a chart or table from the picture it gives an image or avatar.
func namesData(src string) bool {
	return slices.Contains(DataExts, strings.ToLower(path.Ext(src)))
}

// IsFont reports whether the file at p, relative to the project's
// folder with slashes, is a font file of the assets/fonts folder.
func IsFont(p string) bool {
	p = path.Clean(p)
	return strings.HasPrefix(p, FontsDir+"/") && slices.Contains(FontExts, strings.ToLower(path.Ext(p)))
}

// Images are the srcs of els' images and avatars and the posters of their videos, and of those uses change, each once, in the order they are first written. A use's src ending as a video's, a model's or a data file's does is one, which Videos, Models or DataFiles lists.
func Images(els []Element) []string {
	return sources(els, func(el Element) []string {
		switch el.Kind {
		case "image", "avatar":
			return []string{el.Attr("src")}
		case "video":
			return []string{el.Attr("poster")}
		}
		return nil
	}, func(attr, value string) bool {
		return attr == "poster" || attr == "src" && !namesVideo(value) && !namesModel(value) && !namesData(value)
	})
}

// DataFiles are the srcs of els' charts and tables under assets/, and of those uses change, each once, in the order they are first written.
func DataFiles(els []Element) []string {
	return sources(els, func(el Element) []string {
		switch el.Kind {
		case "chart", "table":
			if p, ok := AssetPath(el.Attr("src")); ok && strings.HasPrefix(p, AssetsDir+"/") {
				return []string{p}
			}
		}
		return nil
	}, func(attr, value string) bool {
		if attr != "src" || !namesData(value) {
			return false
		}
		p, ok := AssetPath(value)
		return ok && strings.HasPrefix(p, AssetsDir+"/")
	})
}

// Videos are the srcs of els' videos, and of those uses change, each once, in the order they are first written.
func Videos(els []Element) []string {
	return sources(els, func(el Element) []string {
		if el.Kind == "video" {
			return []string{el.Attr("src")}
		}
		return nil
	}, func(attr, value string) bool { return attr == "src" && namesVideo(value) })
}

// sources are what of walks els and uses' changes that changed says are sources, each once, in the order they are first written.
func sources(els []Element, of func(Element) []string, changed func(attr, value string) bool) []string {
	var out []string
	add := func(src string) {
		if src != "" && !slices.Contains(out, src) {
			out = append(out, src)
		}
	}
	var walk func(els []Element)
	walk = func(els []Element) {
		for _, el := range els {
			for _, src := range of(el) {
				add(src)
			}
			if el.Kind == "use" {
				for _, k := range slices.Sorted(maps.Keys(el.Attrs)) {
					if _, attr, ok := strings.Cut(k, "."); ok && changed(attr, el.Attrs[k]) {
						add(el.Attrs[k])
					}
				}
			}
			walk(el.Children)
		}
	}
	walk(els)
	return out
}
