package scenraview

import (
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// tree is where a scan reads a project's files: the local disk, or
// files, whose paths have slashes, as a host gives Still the files of a
// project kept elsewhere.
type tree struct {
	files fs.FS
	// bound, when set, is the opened folder a design project's asset
	// inheritance may not escape.
	bound string
	// found, when set, hears of the Scenra file that shows a folder
	// holds a project, so ProjectFiles keeps what tells a scan where the
	// projects are.
	found func(p string)
	// skipLibs skips loading .scenra-lib.yaml manifests so library scans
	// stay non-transitive.
	skipLibs bool
}

// disk is the local disk.
var disk tree

func (t tree) join(elem ...string) string {
	if t.files == nil {
		return filepath.Join(elem...)
	}
	return pathpkg.Join(elem...)
}

func (t tree) joinRel(base, rel string) string {
	if t.files == nil {
		return filepath.Join(base, filepath.FromSlash(rel))
	}
	return pathpkg.Join(base, rel)
}

func (t tree) dir(p string) string {
	if t.files == nil {
		return filepath.Dir(p)
	}
	return pathpkg.Dir(p)
}

func (t tree) base(p string) string {
	if t.files == nil {
		return filepath.Base(p)
	}
	return pathpkg.Base(p)
}

// within says p lies inside t.bound, or anywhere when t.bound is empty.
func (t tree) within(p string) bool {
	if t.bound == "" {
		return true
	}
	rel, ok := t.rel(t.abs(t.bound), t.abs(p))
	return ok && rel != ".." && !strings.HasPrefix(rel, "../")
}

// abs is p made absolute on the disk, and cleaned in files, whose paths
// start at their top.
func (t tree) abs(p string) string {
	if t.files == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	return pathpkg.Clean(filepath.ToSlash(p))
}

// rel is p relative to base, with slashes.
func (t tree) rel(base, p string) (string, bool) {
	if t.files == nil {
		rel, err := filepath.Rel(base, p)
		return filepath.ToSlash(rel), err == nil
	}
	split := func(p string) []string {
		if p = pathpkg.Clean(p); p == "." {
			return nil
		}
		return strings.Split(p, "/")
	}
	from, to := split(base), split(p)
	for len(from) > 0 && len(to) > 0 && from[0] == to[0] {
		from, to = from[1:], to[1:]
	}
	if len(from) > 0 && from[0] == ".." {
		return "", false
	}
	var out []string
	for range from {
		out = append(out, "..")
	}
	out = append(out, to...)
	if len(out) == 0 {
		return ".", true
	}
	return pathpkg.Join(out...), true
}

func (t tree) statInfo(p string) (fs.FileInfo, error) {
	if t.files == nil {
		return os.Stat(p)
	}
	return fs.Stat(t.files, p)
}

func (t tree) stat(p string) (stamp, bool) {
	info, err := t.statInfo(p)
	if err != nil {
		return stamp{}, false
	}
	return stamp{info.Size(), info.ModTime()}, true
}

func (t tree) exists(p string) bool {
	_, ok := t.stat(p)
	return ok
}

func (t tree) isDir(p string) bool {
	info, err := t.statInfo(p)
	return err == nil && info.IsDir()
}

func (t tree) fileExists(p string) bool {
	info, err := t.statInfo(p)
	return err == nil && !info.IsDir()
}

func (t tree) projectOfFile(p string) string {
	dir := t.dir(p)
	if slices.Contains([]string{flowsDir, viewsDir, flowfile.ComponentsDir}, t.base(dir)) {
		return t.dir(dir)
	}
	return dir
}

func (t tree) readDir(p string) ([]fs.DirEntry, error) {
	if t.files == nil {
		return os.ReadDir(p)
	}
	return fs.ReadDir(t.files, p)
}

func (t tree) readFile(p string) ([]byte, error) {
	if t.files == nil {
		return os.ReadFile(p)
	}
	return fs.ReadFile(t.files, p)
}

func (t tree) readFlow(p string) (flowfile.File, error) {
	data, err := t.readFile(p)
	if err != nil {
		return flowfile.File{}, err
	}
	return flowfile.Parse(string(data))
}

func (t tree) walk(root string, fn fs.WalkDirFunc) {
	if t.files == nil {
		filepath.WalkDir(root, fn)
		return
	}
	fs.WalkDir(t.files, root, fn)
}

// ProjectFiles reads the files Still needs to draw the Scenra file at
// path, with slashes, in the folder root, as a host drawing it on
// another machine gives them to Still.Files: those of its project and of
// the projects it is nested in within root that a scan of the project
// reads, and those telling where the projects are. They are keyed by
// their paths in root with slashes; the Still's Project is ProjectOf
// the file's path.
func ProjectFiles(root, path string) (map[string][]byte, error) {
	path = pathpkg.Clean(filepath.ToSlash(path))
	if !fs.ValidPath(path) {
		return nil, &fs.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
		return nil, err
	}
	// A file that does not read draws as one missing would, so it is
	// left out.
	out := map[string][]byte{}
	keep := func(p string, data []byte, err error) {
		if err == nil {
			out[p] = data
		}
	}
	files := readsOf{os.DirFS(root), keep}
	t := tree{files: files, found: func(p string) {
		if _, ok := out[p]; !ok {
			data, err := fs.ReadFile(files.FS, p)
			keep(p, data, err)
		}
	}}
	t.scan(filepath.ToSlash(ProjectOf(path)), nil)
	return out, nil
}

// readsOf is files telling read of each file read whole.
type readsOf struct {
	fs.FS
	read func(p string, data []byte, err error)
}

func (r readsOf) ReadFile(p string) ([]byte, error) {
	data, err := fs.ReadFile(r.FS, p)
	r.read(p, data, err)
	return data, err
}
