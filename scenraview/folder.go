package scenraview

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"image"
	"io/fs"
	"maps"
	"math"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// flowsDir is the folder of a project's flows, at its top and without
// folders of its own; each is a workflow of its own, named for what it
// does rather than for a screen.
const flowsDir = "flows"

// viewsDir is the folder of a project's views, the designs that only
// fill other designs' outlets, such as a settings window's pages, at its
// top and without folders of its own. Keeping them apart leaves the
// designs at the top to the windows and screens the app opens, where
// the views play.
const viewsDir = "views"

// isFlowFile says the file at path, relative to the open folder with
// slashes, is a file of the flows folder, which the sidebar keeps at its
// top.
func isFlowFile(path string) bool { return isFileOf(path, flowsDir) }

// isViewFile says the file at path, relative to the open folder with
// slashes, is a file of the views folder.
func isViewFile(path string) bool { return isFileOf(path, viewsDir) }

// isFileOf says the file at path is a Scenra file directly in the
// folder dir at the top of the open folder.
func isFileOf(path, dir string) bool {
	rest, ok := strings.CutPrefix(pathpkg.Clean(path), dir+"/")
	name, scenra := strings.CutSuffix(rest, ".scenra")
	return ok && scenra && name != "" && !strings.Contains(name, "/")
}

// designNameOf is the name taps and in= give the file of designs at
// path, relative to the open folder with slashes: its file name without
// .scenra, whether at the top or in the views folder, so moving a design
// between them breaks nothing.
func designNameOf(path string) (string, bool) {
	if strings.Contains(path, "/") && !isViewFile(path) {
		return "", false
	}
	return keyName(path), true
}

// nameOf is the name of the file at path in messages and the player:
// a design's name, or else its path without .scenra.
func nameOf(path string) string {
	if name, ok := designNameOf(path); ok {
		return name
	}
	return strings.TrimSuffix(path, ".scenra")
}

// viewPath is the path of the view named name, relative to the open
// folder, with slashes.
func viewPath(name string) string { return viewsDir + "/" + name + ".scenra" }

// scanLimit is how many files and folders a scan of the open folder looks
// at, so a folder as large as a home folder stays quick to read.
const scanLimit = 20000

// entry is a Scenra file found in the open folder: its path relative to
// the folder, with slashes, what it holds, no kind when it does not
// parse, the name it gives itself, the key of the message naming it in
// its place and the line of its first design,
// with a component's variants, read again with the file.
type entry struct {
	path string
	kind flowfile.Kind
	name string
	key  string
	head *flowfile.Screen
}

// screen is the line of the file's first design, without its elements.
func (en entry) screen() flowfile.Screen {
	if en.head == nil {
		return flowfile.Screen{}
	}
	return *en.head
}

// scanned is what a scan read of a file, kept while the file stays the
// same: a component's elements too, a picture's bytes or lazy loader, or a
// catalog's messages or why they do not read.
type scanned struct {
	stamp  stamp
	entry  entry
	part   flowfile.Part
	file   *flowfile.File
	data   []byte
	blob   *assetBlob
	hash   [32]byte
	width  int
	height int
	msgs   flowfile.Messages
	vars   *flowfile.Variables
	err    string
}

// assetBlob lazily reads an image file's bytes from disk on first use and
// caches its pixel dimensions and static first frame. Sharing one *assetBlob
// across scans while the file's stamp is unchanged keeps the same byte slice
// pointer so NSGo keeps its decoded image.
type assetBlob struct {
	path string

	once   sync.Once
	data   []byte
	width  int
	height int

	stillOnce sync.Once
	still     *image.RGBA
}

func (b *assetBlob) load() {
	b.once.Do(func() {
		b.data, _ = os.ReadFile(b.path)
		if strings.EqualFold(filepath.Ext(b.path), ".svg") {
			b.width, b.height = decodeSVGSize(b.data)
		} else {
			b.width, b.height = decodeImageSize(b.data)
		}
	})
}

func (b *assetBlob) bytes() []byte {
	b.load()
	return b.data
}

func (b *assetBlob) dimensions() (int, int) {
	b.load()
	return b.width, b.height
}

func (b *assetBlob) stillFrame() *image.RGBA {
	b.stillOnce.Do(func() {
		b.still = decodeGIFStillFrame(b.bytes())
	})
	return b.still
}

// components are what the open folder's designs use, by name: its
// components, and its designs, which any design may draw as one, as
// their first design draws, unless a component has their name.
type components map[string]flowfile.Part

func sameComponents(a, b components) bool {
	return maps.EqualFunc(a, b, func(x, y flowfile.Part) bool {
		return x.Path == y.Path && flowfile.FormatUI(x.UI) == flowfile.FormatUI(y.UI) && slices.EqualFunc(x.Variants, y.Variants, func(v, w flowfile.Variant) bool {
			return v.ID == w.ID && maps.Equal(v.Attrs, w.Attrs)
		})
	})
}

// find finds a component of parts by its name.
func (parts components) find(name string) (flowfile.Part, bool) {
	p, ok := parts[name]
	return p, ok
}

// assets are the files of the open folder designs draw from, by their
// path in the folder with slashes: the pictures of its assets folder and
// the catalogs of its locales folder, and its variables.
type assets map[string]asset

// asset is a picture's bytes, a catalog's messages or the variables, or
// why they do not read, and the version of its file they are, with those
// of the catalogs of the projects it is nested in lending it messages,
// which tells them apart without comparing them. The bytes stay the same
// slice while the file does, so NSGo keeps the picture it decoded.
// A video's file is where it is on the local disk, which the player opens, "" for one of files a host gives; a model's is its path there or, for one of those, in files.
type asset struct {
	stamp  stamp
	lent   []stamp
	file   string
	files  fs.FS
	data   []byte
	blob   *assetBlob
	hash   [32]byte
	width  int
	height int
	msgs   flowfile.Messages
	vars   *flowfile.Variables
	err    string
}

// present reports whether the image asset exists and is within assetLimit,
// without forcing a disk read for lazy blobs.
func (a asset) present() bool {
	return a.blob != nil || len(a.data) > 0
}

// bytes returns the asset's raw bytes, reading from disk on first use for lazy
// image assets.
func (a asset) bytes() []byte {
	if a.blob != nil {
		return a.blob.bytes()
	}
	return a.data
}

// dimensions returns the cached pixel dimensions of the image asset.
func (a asset) dimensions() (int, int) {
	if a.blob != nil {
		return a.blob.dimensions()
	}
	if a.width > 0 && a.height > 0 {
		return a.width, a.height
	}
	return decodeImageSize(a.data)
}

// decodeSVGSize parses the intrinsic dimensions from an SVG root element's
// width, height and viewBox attributes. Returns (0, 0) when missing or invalid.
func decodeSVGSize(data []byte) (int, int) {
	if len(data) == 0 || !bytes.Contains(bytes.ToLower(data), []byte("<svg")) {
		return 0, 0
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0, 0
		}
		start, ok := tok.(xml.StartElement)
		if !ok || !strings.EqualFold(start.Name.Local, "svg") {
			continue
		}
		var widthAttr, heightAttr, viewBoxAttr string
		for _, attr := range start.Attr {
			switch strings.ToLower(attr.Name.Local) {
			case "width":
				widthAttr = attr.Value
			case "height":
				heightAttr = attr.Value
			case "viewbox":
				viewBoxAttr = attr.Value
			}
		}
		w, hasW := parseSVGLength(widthAttr)
		h, hasH := parseSVGLength(heightAttr)
		vbW, vbH, hasVB := parseSVGViewBoxSize(viewBoxAttr)
		switch {
		case hasW && hasH:
			return roundSVGDim(w), roundSVGDim(h)
		case hasW && hasVB:
			return roundSVGDim(w), roundSVGDim(w * vbH / vbW)
		case hasH && hasVB:
			return roundSVGDim(h * vbW / vbH), roundSVGDim(h)
		case hasVB:
			return roundSVGDim(vbW), roundSVGDim(vbH)
		default:
			return 0, 0
		}
	}
}

func parseSVGLength(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasSuffix(lower, "px"), strings.HasSuffix(lower, "pt"):
		s = strings.TrimSpace(s[:len(s)-2])
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func parseSVGViewBoxSize(raw string) (float64, float64, bool) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	if len(parts) != 4 {
		return 0, 0, false
	}
	w, err1 := strconv.ParseFloat(parts[2], 64)
	h, err2 := strconv.ParseFloat(parts[3], 64)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 || math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) {
		return 0, 0, false
	}
	return w, h, true
}

func roundSVGDim(v float64) int {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	n := int(math.Round(v))
	if n < 1 {
		return 1
	}
	return n
}

// stillFrame returns the decoded first frame of a GIF asset for static
// thumbnails, or nil when the asset is not a decodable GIF.
func (a asset) stillFrame() *image.RGBA {
	if a.blob != nil {
		return a.blob.stillFrame()
	}
	return decodeGIFStillFrame(a.data)
}

func sameAssets(a, b assets) bool {
	return maps.EqualFunc(a, b, func(x, y asset) bool { return x.stamp == y.stamp && slices.Equal(x.lent, y.lent) })
}

// inherit adds the file at rel of a project the project of a is nested
// in, unless it has its own, when a catalog lends the messages it lacks.
// Files that do not read, or catalogs of no language, stay their
// project's problems.
func (a assets) inherit(rel string, from asset) {
	if _, lang := flowfile.LocaleLanguage(rel); from.err != "" || flowfile.IsLocale(rel) && !lang {
		return
	}
	own, ok := a[rel]
	switch {
	case !ok:
		a[rel] = from
	case flowfile.IsLocale(rel) && own.err == "":
		msgs := maps.Clone(from.msgs)
		maps.Copy(msgs, own.msgs)
		own.msgs, own.lent = msgs, append(slices.Clone(own.lent), from.stamp)
		a[rel] = own
	}
}

// assetLimit is the size of the largest picture a scan reads, so a stray
// video in the assets folder does not fill the memory.
const assetLimit = 20 << 20

// designDir is the folder of a project kept beside other work, such as
// an app's code, which the editor opens when the folder has no project of
// its own.
const designDir = "design"

// projectDir is the folder holding the project of the folder dir: dir,
// unless no Scenra file is where a project keeps them there and it has a
// design folder, as a repository keeps its designs beside its code. The
// assistant still works in dir.
func projectDir(dir string) string { return disk.projectDir(dir) }

func (t tree) projectDir(dir string) string {
	if t.hasProject(dir) {
		return dir
	}
	design := t.join(dir, designDir)
	if t.isDir(design) {
		return design
	}
	return dir
}

// projectRoot is the folder of the project at sub, relative to the
// project of the folder dir with slashes, that one for "" or when sub no
// longer holds a project.
func projectRoot(dir, sub string) string { return disk.projectRoot(dir, sub) }

func (t tree) projectRoot(dir, sub string) string {
	root := t.projectDir(dir)
	if sub == "" {
		return root
	}
	if p := t.joinRel(root, sub); t.hasProject(p) {
		return p
	}
	return root
}

// iconRegistry builds a flowfile.IconRegistry for all SVG files under assets/
// in pics so custom icons resolve consistently across flat and nested paths.
func iconRegistry(pics assets) *flowfile.IconRegistry {
	var paths []string
	for rel := range pics {
		if flowfile.IsSVGAsset(rel) {
			paths = append(paths, rel)
		}
	}
	return flowfile.ScanIconPaths(paths)
}

// hasProject says the folder dir has a Scenra file at its top or in its
// flows, views or components folder (including nested subfolders of components).
func hasProject(dir string) bool { return disk.hasProject(dir) }

func (t tree) hasProject(dir string) bool {
	for _, sub := range []string{"", flowsDir, viewsDir} {
		entries, _ := t.readDir(t.join(dir, sub))
		for _, en := range entries {
			if !en.IsDir() && strings.HasSuffix(en.Name(), ".scenra") && !skipped(en.Name()) {
				if t.found != nil {
					t.found(t.join(dir, sub, en.Name()))
				}
				return true
			}
		}
	}
	compDir := t.join(dir, flowfile.ComponentsDir)
	found := false
	seen := 0
	t.walk(compDir, func(p string, d fs.DirEntry, err error) error {
		if seen++; seen > scanLimit {
			return fs.SkipAll
		}
		if p == compDir {
			return nil
		}
		if err != nil || skipped(d.Name()) {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".scenra") {
			if t.found != nil {
				t.found(p)
			}
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// skipped says a scan leaves out the folder or file named name: hidden
// ones and installed packages.
func skipped(name string) bool { return strings.HasPrefix(name, ".") || name == "node_modules" }

// ownFolders are the folders at a project's top holding what is its own,
// which never hold a project nested in it.
var ownFolders = []string{flowsDir, viewsDir, flowfile.ComponentsDir, flowfile.AssetsDir, flowfile.LocalesDir}

// nestable says the folder at rel, relative to a project with slashes,
// would be a project nested in it if it held one: a folder in none of
// the project's own and none a scan leaves out.
func nestable(rel string) bool {
	names := strings.Split(rel, "/")
	return !slices.Contains(ownFolders, names[0]) && !slices.ContainsFunc(names, skipped)
}

// nestedIn is the folder, relative to the project at root with slashes,
// of the project nested in it holding the file at rel, or "" when the
// file is root's own. A scan of root leaves that folder out, as a
// project of its own.
func nestedIn(root, rel string) string {
	return disk.nestedIn(root, rel)
}

func (t tree) nestedIn(root, rel string) string {
	dirs := strings.Split(rel, "/")
	if len(dirs) < 2 || !nestable(rel) {
		return ""
	}
	for i := range len(dirs) - 1 {
		if dir := strings.Join(dirs[:i+1], "/"); t.hasProject(t.join(root, dir)) {
			return dir
		}
	}
	return ""
}

// parentProject is the folder of the project the project at dir is
// nested in: the nearest folder above dir holding a project, unless dir
// is not nestable in it; "" for none.
func parentProject(dir string) string { return disk.parentProject(dir) }

func (t tree) parentProject(dir string) string {
	dir = t.abs(dir)
	if t.dir(dir) == dir {
		return ""
	}
	for up := t.dir(dir); ; up = t.dir(up) {
		if t.hasProject(up) {
			if rel, ok := t.rel(up, dir); ok && nestable(rel) {
				return up
			}
			return ""
		}
		if t.dir(up) == up {
			return ""
		}
	}
}

// projectsIn is the folders of the projects nested in the project at
// root, and of those nested in them, relative to root with slashes, each
// before those nested in it, so the editor can switch between them.
func projectsIn(root string) []string { return disk.projectsIn(root) }

func (t tree) projectsIn(root string) []string {
	var out []string
	seen := 0
	var in func(dir, prefix string)
	in = func(dir, prefix string) {
		var found []string
		t.walk(dir, func(p string, d fs.DirEntry, err error) error {
			if seen++; seen > scanLimit {
				return fs.SkipAll
			}
			if p == dir || err != nil || !d.IsDir() {
				return nil
			}
			rel, _ := t.rel(dir, p)
			if !nestable(rel) {
				return fs.SkipDir
			}
			if t.hasProject(p) {
				found = append(found, rel)
				return fs.SkipDir
			}
			return nil
		})
		for _, rel := range found {
			out = append(out, prefix+rel)
			in(t.join(dir, rel), prefix+rel+"/")
		}
	}
	in(root, "")
	return out
}

// projectHolding is the folder, relative to the project at root with
// slashes, of the project holding the file at path: "" for root's own,
// or that of a project nested in it, however deep; false when path is
// outside root.
func projectHolding(root, path string) (string, bool) { return disk.projectHolding(root, path) }

func (t tree) projectHolding(root, path string) (string, bool) {
	rel, ok := t.rel(root, path)
	if !ok || rel == "" || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	var out string
	for {
		sub := t.nestedIn(root, rel)
		if sub == "" {
			return out, true
		}
		if out != "" {
			out += "/"
		}
		out += sub
		root = t.joinRel(root, sub)
		rel = strings.TrimPrefix(rel, sub+"/")
	}
}

// scanner reads the files a scan finds, reading again only those that
// changed since the scan whose files were cache, and keeps what it read
// in next for the following scan.
type scanner struct {
	tree
	cache, next map[string]scanned
}

// read is what the scan reads of the file at p, which parse reads when
// the cache has no version of it.
func (s scanner) read(p string, parse func(c *scanned)) scanned {
	st, _ := s.stat(p)
	c, ok := s.cache[p]
	if !ok || c.stamp != st {
		c = scanned{stamp: st}
		parse(&c)
	}
	s.next[p] = c
	return c
}

// asset reads the file at p, at rel in its project, when it is one
// designs draw from, and says whether the project has it: a picture or
// font of its assets folder, too large for none, a video or 3D model of it, a catalog of its
// locales folder or its variables.
func (s scanner) asset(p, rel string) (asset, bool) {
	switch {
	case flowfile.IsVideo(rel):
		// A video plays from its file, so the scan reads none of it and only notices it change.
		c := s.read(p, func(*scanned) {})
		a := asset{stamp: c.stamp}
		if s.files == nil {
			a.file = s.abs(p)
		}
		return a, true
	case flowfile.IsModel(rel), flowfile.IsCutscene(rel):
		// What draws a model follows its file and those it is built from, so the scan only tells it is there, and one that changed draws no design again.
		s.read(p, func(*scanned) {})
		return asset{file: s.abs(p), files: s.files}, true
	case flowfile.IsAsset(rel):
		c := s.read(p, func(c *scanned) {
			if c.stamp.size > 0 && c.stamp.size <= assetLimit {
				if s.files == nil {
					c.blob = &assetBlob{path: p}
				} else {
					c.data, _ = s.readFile(p)
					if flowfile.IsSVGAsset(rel) {
						c.width, c.height = decodeSVGSize(c.data)
					} else {
						c.width, c.height = decodeImageSize(c.data)
					}
				}
			}
		})
		a := asset{stamp: c.stamp, data: c.data, blob: c.blob, width: c.width, height: c.height}
		return a, a.present()
	case flowfile.IsData(rel):
		c := s.read(p, func(c *scanned) {
			if c.stamp.size > 0 && c.stamp.size <= assetLimit {
				c.data, _ = s.readFile(p)
			}
		})
		return asset{stamp: c.stamp, data: c.data}, len(c.data) > 0
	case flowfile.IsFont(rel):
		c := s.read(p, func(c *scanned) {
			if c.stamp.size > 0 && c.stamp.size <= assetLimit {
				c.data, _ = s.readFile(p)
				if len(c.data) > 0 {
					c.hash = sha256.Sum256(c.data)
				}
			}
		})
		return asset{stamp: c.stamp, data: c.data, hash: c.hash}, len(c.data) > 0
	case flowfile.IsLocale(rel):
		c := s.read(p, func(c *scanned) {
			if data, err := s.readFile(p); err != nil {
				c.err = err.Error()
			} else if c.msgs, err = flowfile.ParseLocale(data); err != nil {
				c.err = err.Error()
			}
		})
		return asset{stamp: c.stamp, msgs: c.msgs, err: c.err}, true
	case rel == flowfile.VariablesFile:
		c := s.read(p, func(c *scanned) {
			if data, err := s.readFile(p); err != nil {
				c.err = err.Error()
			} else if c.vars, err = flowfile.ParseVariables(data); err != nil {
				c.err = err.Error()
			}
		})
		return asset{stamp: c.stamp, vars: c.vars, err: c.err}, true
	}
	return asset{}, false
}

// scenra reads the Scenra file at p: what it holds and the line of its
// first design, its parsed file and any read or parse error, and a
// component's elements.
func (s scanner) scenra(p string) scanned {
	return s.read(p, func(c *scanned) {
		data, err := s.readFile(p)
		if err != nil {
			c.err = err.Error()
			return
		}
		f, err := flowfile.Parse(string(data))
		if err != nil {
			c.err = err.Error()
			return
		}
		c.entry.kind, c.entry.name, c.entry.key = f.Kind, f.Title(), f.TitleKey()
		if len(f.Screens) > 0 {
			head := f.Screens[0]
			head.UI = nil
			c.entry.head = &head
		}
		c.file = &f
		if f.Kind == flowfile.Component && len(f.Screens) > 0 {
			c.part = flowfile.Part{UI: f.Screens[0].UI, Variants: f.Screens[0].Variants}
		}
	})
}

// scan finds the Scenra files under root, those outside the project's
// layout too, which the server tells of, and the pictures of its assets
// folder, catalogs of its locales folder and its variables, reading
// again only those that changed since the scan whose files were cache,
// and returns the Scenra files, the components and designs uses draw,
// the pictures, the cache of this one, the files of designs and the
// folders of the projects nested in root's, which it leaves out. What
// root's project lacks of these it draws from the projects it is nested
// in.
func scan(root string, cache map[string]scanned) ([]entry, components, assets, map[string]scanned, designs, []string) {
	return disk.scan(root, cache)
}

func (t tree) scan(root string, cache map[string]scanned) ([]entry, components, assets, map[string]scanned, designs, []string) {
	var out []entry
	var nested []string
	parts := components{}
	docs := designs{}
	docPaths := map[string]string{}
	pics := assets{}
	s := scanner{t, cache, map[string]scanned{}}
	seen := 0
	t.walk(root, func(p string, d fs.DirEntry, err error) error {
		if seen++; seen > scanLimit {
			return fs.SkipAll
		}
		if p == root {
			return err
		}
		if err != nil || skipped(d.Name()) {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, _ := t.rel(root, p)
		if d.IsDir() {
			if nestable(rel) && t.hasProject(p) {
				nested = append(nested, rel)
				return fs.SkipDir
			}
			return nil
		}
		if a, ok := s.asset(p, rel); ok {
			pics[rel] = a
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".scenra") {
			return nil
		}
		c := s.scenra(p)
		c.entry.path = rel
		out = append(out, c.entry)
		if name, ok := flowfile.ComponentName(rel); ok && c.entry.kind == flowfile.Component {
			c.part.Path = rel
			parts[name] = c.part
		}
		// A design at the top wins over a view of its name, which the
		// server tells of.
		if name, ok := designNameOf(rel); ok && c.file != nil && c.file.Kind == flowfile.Design {
			if _, taken := docs[name]; !taken || !strings.Contains(rel, "/") {
				docs[name] = *c.file
				docPaths[name] = rel
			}
		}
		return nil
	})
	s.inherit(root, parts, pics, docs, docPaths)
	if !t.skipLibs {
		libParts, libPics, libDocs, _ := t.loadLibraries(root)
		for name, part := range libParts {
			if _, taken := parts[name]; !taken {
				parts[name] = part
			}
		}
		for rel, a := range libPics {
			pics.inherit(rel, a)
		}
		for name, doc := range libDocs {
			if _, taken := docs[name]; !taken {
				docs[name] = doc
			}
		}
	}
	for name, f := range docs {
		if _, taken := parts[name]; !taken && len(f.Screens) > 0 && flowfile.ValidComponentName(name) {
			parts[name] = flowfile.Part{Path: docPaths[name], UI: f.Screens[0].UI}
		}
	}
	// The views a project shares fill the outlets of the screens of the
	// projects nested in it, which their in= names.
	for _, rel := range nested {
		entries, _ := t.readDir(t.join(root, rel))
		for _, en := range entries {
			name, ok := strings.CutSuffix(en.Name(), ".scenra")
			if _, taken := docs[name]; en.IsDir() || !ok || taken || skipped(en.Name()) {
				continue
			}
			if c := s.scenra(t.join(root, rel, en.Name())); c.file != nil && c.file.Kind == flowfile.Design {
				docs[name] = *c.file
			}
		}
	}
	return out, parts, pics, s.next, docs, nested
}

// inherit gives the project at root the components, views, pictures,
// messages and variables it lacks of its own from the projects it is
// nested in, the nearest first, so a project of a folder, such as a
// phone app's beside the desktop's, keeps only its screens and shares
// the rest. Its components and views keep their paths relative to root
// in parts and paths, which docs, the files of designs, are drawn from.
func (s scanner) inherit(root string, parts components, pics assets, docs designs, paths map[string]string) {
	top := s.abs(root)
	for up := s.parentProject(root); up != ""; up = s.parentProject(up) {
		top = up
		entries, _ := s.readDir(s.join(up, viewsDir))
		for _, en := range entries {
			name, ok := strings.CutSuffix(en.Name(), ".scenra")
			if _, taken := docs[name]; en.IsDir() || !ok || taken || skipped(en.Name()) {
				continue
			}
			p := s.join(up, viewsDir, en.Name())
			if c := s.scenra(p); c.file != nil && c.file.Kind == flowfile.Design {
				docs[name] = *c.file
				paths[name], _ = s.rel(root, p)
			}
		}
		for _, sub := range []string{flowfile.ComponentsDir, flowfile.AssetsDir, flowfile.LocalesDir} {
			s.walk(s.join(up, sub), func(p string, d fs.DirEntry, err error) error {
				if err != nil || skipped(d.Name()) {
					if d != nil && d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if d.IsDir() {
					return nil
				}
				rel, _ := s.rel(up, p)
				if a, ok := s.asset(p, rel); ok {
					pics.inherit(rel, a)
					return nil
				}
				name, ok := flowfile.ComponentName(rel)
				if _, taken := parts[name]; !ok || taken {
					return nil
				}
				if c := s.scenra(p); c.entry.kind == flowfile.Component {
					c.part.Path, _ = s.rel(root, p)
					parts[name] = c.part
				}
				return nil
			})
		}
		if p := s.join(up, flowfile.VariablesFile); s.exists(p) {
			if a, ok := s.asset(p, flowfile.VariablesFile); ok {
				pics.inherit(flowfile.VariablesFile, a)
			}
		}
	}
	if design, repo, ok := s.designRoot(top); ok {
		if design != top {
			s.inheritAssets(design, pics)
		}
		s.inheritAssets(repo, pics)
	}
}

// designRoot is the design folder holding the outermost project top and
// the repository folder above it, when top is that design folder or a
// platform folder directly inside it and the repository folder holds no
// project of its own and lies within t.bound.
func (t tree) designRoot(top string) (design, repo string, ok bool) {
	top = t.abs(top)
	var d string
	switch {
	case t.base(top) == designDir:
		d = top
	case t.base(t.dir(top)) == designDir && nestable(t.base(top)):
		d = t.dir(top)
	default:
		return "", "", false
	}
	repo = t.dir(d)
	if repo == d || !t.within(repo) || t.hasProject(repo) {
		return "", "", false
	}
	return d, repo, true
}

// inheritAssets adds the pictures, videos and 3D models of dir's assets folder to pics,
// leaving any picture pics already holds alone, so a project's own
// assets take precedence.
func (s scanner) inheritAssets(dir string, pics assets) {
	seen := 0
	s.walk(s.join(dir, flowfile.AssetsDir), func(p string, d fs.DirEntry, err error) error {
		if seen++; seen > scanLimit {
			return fs.SkipAll
		}
		if err != nil || skipped(d.Name()) {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, ok := s.rel(dir, p)
		if !ok || (!flowfile.IsAsset(rel) && !flowfile.IsVideo(rel) && !flowfile.IsData(rel) && !flowfile.IsModel(rel) && !flowfile.IsCutscene(rel) && !flowfile.IsFont(rel)) {
			return nil
		}
		if _, taken := pics[rel]; taken {
			return nil
		}
		if a, ok := s.asset(p, rel); ok {
			pics.inherit(rel, a)
		}
		return nil
	})
}

// seedVariables synchronously reads variables.yaml from root (or the nearest
// ancestor project, matching scanner.inherit) so frame 0 mounts with project
// theme tokens instead of logging unknown classes under DefaultTheme.
func seedVariables(t tree, root string) assets {
	for dir := t.abs(root); dir != ""; dir = t.parentProject(dir) {
		p := t.join(dir, flowfile.VariablesFile)
		if !t.fileExists(p) {
			continue
		}
		data, err := t.readFile(p)
		if err != nil {
			return assets{flowfile.VariablesFile: asset{err: err.Error()}}
		}
		vars, err := flowfile.ParseVariables(data)
		if err != nil {
			return assets{flowfile.VariablesFile: asset{err: err.Error()}}
		}
		return assets{flowfile.VariablesFile: asset{vars: vars}}
	}
	return nil
}

// scanNow has the scan read the open folder now.
func (e *Editor) scanNow() {
	select {
	case e.rescan <- struct{}{}:
	default:
	}
}

// scannedFiles takes the files a scan of root, the project of the folder
// dir, found and what Git says changed in them, and opens those the
// agent made in its turn: a component only when it made nothing else, so
// the screen using it shows.
func (e *Editor) scannedFiles(dir, sub, root string, files []entry, nested []string, tabs []sideTab, parts components, docs designs, pics assets, diffs changes, first bool) {
	if e.folder.GetUntracked() != dir || e.project.GetUntracked() != sub {
		return
	}
	if tabs != nil {
		e.takeTabs(tabs)
		if e.project.GetUntracked() != sub {
			return
		}
	}
	// A project the folder only now has, or no longer has, opens no
	// files.
	first = first || root != e.root.GetUntracked()
	before := e.files.GetUntracked()
	registerFonts(e.cx, pics)
	e.cx.Batch(func() {
		e.root.Set(root)
		e.files.Set(files)
		e.nested.Set(nested)
		e.parts.Set(parts)
		e.designs.Set(docs)
		e.assets.Set(pics)
		e.changes.Set(diffs)
		e.scanned.Set(true)
	})
	e.mu.Lock()
	e.scans++
	e.mu.Unlock()
	if first || !e.a.busy() {
		return
	}
	var made []entry
	for _, f := range files {
		if !slices.ContainsFunc(before, func(b entry) bool { return b.path == f.path }) && f.kind != "" && inLayout(f.path) {
			made = append(made, f)
		}
	}
	if slices.ContainsFunc(made, func(f entry) bool { return f.kind != flowfile.Component }) {
		made = slices.DeleteFunc(made, func(f entry) bool { return f.kind == flowfile.Component })
	}
	for _, f := range made {
		e.open(e.treeFor(dir).joinRel(root, f.path))
	}
}

// inLayout says the Scenra file at path, relative to the open folder with
// slashes, is where a project keeps its files: a design at the folder's
// top, a view in its views folder, a flow in its flows folder or a
// component in its components folder. The editor shows only those, and
// the server tells agents to move the others.
func inLayout(path string) bool {
	return !strings.Contains(path, "/") || isFlowFile(path) || isViewFile(path) || isComponentFile(path)
}

// groupOf splits a file's name into the group before its slash, which
// the sidebar and the showcase list it under, and the name after it.
// Groups do not nest, so a name of several slashes, like one of none, is
// in no group.
func groupOf(name string) (group, rest string) {
	group, rest, ok := strings.Cut(name, "/")
	group, rest = strings.TrimSpace(group), strings.TrimSpace(rest)
	if !ok || group == "" || rest == "" || strings.Contains(rest, "/") {
		return "", name
	}
	return group, rest
}

// nestedGroups says name puts its file in a group of a group, which no
// list shows.
func nestedGroups(name string) bool { return strings.Count(name, "/") > 1 }

// keyName is the name of the file at path without its folder and
// extension.
func keyName(path string) string {
	return strings.TrimSuffix(pathpkg.Base(path), ".scenra")
}

// title is the name a file shows by: the one it gives itself, or its
// file name's.
func (en entry) title() string {
	if en.name != "" {
		return en.name
	}
	return keyName(en.path)
}

// fileGroup is a group of the sidebar: its name, "" for the files in
// none, and its files.
type fileGroup struct {
	name  string
	files []entry
}

// groupFiles groups the designs of files, those in no group first and
// then the groups by name, each holding its files by the names they
// show.
func groupFiles(files []entry) []fileGroup {
	groups := map[string][]entry{}
	for _, f := range files {
		g, _ := groupOf(f.title())
		groups[g] = append(groups[g], f)
	}
	names := slices.SortedFunc(maps.Keys(groups), byName)
	out := make([]fileGroup, 0, len(names))
	for _, g := range names {
		list := groups[g]
		slices.SortFunc(list, func(a, b entry) int {
			_, na := groupOf(a.title())
			_, nb := groupOf(b.title())
			if c := byName(na, nb); c != 0 {
				return c
			}
			return strings.Compare(a.path, b.path)
		})
		out = append(out, fileGroup{g, list})
	}
	return out
}

// flowEntries are the files of the flows folder among files, by the
// names they show, whole, as flows are in no group.
func flowEntries(files []entry) []entry { return entriesOf(files, isFlowFile) }

// viewEntries are the files of the views folder among files, by the
// names they show, whole, as the views are one group.
func viewEntries(files []entry) []entry { return entriesOf(files, isViewFile) }

// entriesOf are the files among files that of says are its, by the
// names they show.
func entriesOf(files []entry, of func(string) bool) []entry {
	var out []entry
	for _, f := range files {
		if of(f.path) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b entry) int {
		if c := byName(a.title(), b.title()); c != 0 {
			return c
		}
		return strings.Compare(a.path, b.path)
	})
	return out
}

// byName orders names regardless of case, and then by case.
func byName(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
