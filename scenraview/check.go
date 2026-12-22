package scenraview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// CheckOptions configure CheckWith and CheckedWith.
type CheckOptions struct {
	// Models, when set and implementing ModelChecker, also checks the 3D models the designs use for source problems.
	Models Models
}

// Check reports the problems of the Scenra files of the folder at path,
// or of the file at path, as the editor's Server does, without an editor
// or what the user sees there, for hosts whose agents edit the files
// elsewhere. A file's whole project counts, though only its own problems
// are told. It leaves out how the designs lay out, as NSGo lays out only
// in a window. It reads the files on the goroutine calling it.
func Check(path string) (string, error) {
	return CheckWith(path, CheckOptions{})
}

// CheckWith is Check configured with opts.
func CheckWith(path string, opts CheckOptions) (string, error) {
	text, _, err := CheckedWith(path, opts)
	return text, err
}

// Checked is Check, and whether it found problems, as a command line's exit code tells.
func Checked(path string) (string, bool, error) {
	return CheckedWith(path, CheckOptions{})
}

// CheckedWith is Checked configured with opts.
func CheckedWith(path string, opts CheckOptions) (string, bool, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", false, err
	}
	dir := path
	if !info.IsDir() {
		dir = ProjectOf(path)
	}
	root := projectDir(dir)
	found, parts, pics, _, docs, nested := scan(root, nil)
	var files []fileView
	for _, en := range found {
		files = append(files, fileViewOf(root, en))
	}
	keep := func(fileView) bool { return true }
	var b strings.Builder
	if info.IsDir() {
		if root == path {
			fmt.Fprintf(&b, "These are the problems of the Scenra files of %s; the paths below are relative to it.\n", path)
		} else {
			fmt.Fprintf(&b, "These are the problems of the Scenra files of %s, whose project is in %s, as it has none of its own; the paths below are relative to %[2]s.\n", path, root)
		}
		b.WriteString(nesting(root, nested))
		if len(files) == 0 {
			b.WriteString("It has no Scenra files.\n")
			cfg := projectConfigProblems(root)
			if cfg != "" {
				b.WriteString(cfg)
			}
			return b.String(), cfg != "", nil
		}
	} else {
		rel, err := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if err != nil || !slices.ContainsFunc(files, func(f fileView) bool { return f.path == rel }) {
			return "", false, fmt.Errorf("%s is no Scenra file of the project in %s", path, root)
		}
		keep = func(f fileView) bool { return f.path == rel }
		fmt.Fprintf(&b, "%s is %s of the project in %s; the paths below are relative to it.\n", path, rel, root)
	}
	p := problems(files, parts, pics, docs, keep)
	p += iconAssetProblems(files, pics, keep)
	p += projectConfigProblems(root)
	p += fontLoadProblems()
	p += checkUsedModels(context.Background(), root, opts.Models, usedModels(files, pics, keep))
	if p != "" {
		b.WriteString(p)
	} else {
		b.WriteString("No problems found.\n")
	}
	return b.String(), p != "", nil
}

// projectConfigProblems validates optional project-level YAML configuration
// files at root (motion.yaml, .scenra-map.yaml, .scenra-lib.yaml) when present.
func projectConfigProblems(root string) string {
	checks := []struct {
		name  string
		parse func([]byte) error
	}{
		{flowfile.MotionFile, func(b []byte) error { _, err := flowfile.ParseMotion(b); return err }},
		{flowfile.CodeMapFile, func(b []byte) error { _, err := flowfile.ParseCodeMap(b); return err }},
		{LibraryFile, func(b []byte) error { _, err := ParseLibraryManifest(b); return err }},
	}
	var lines []string
	for _, c := range checks {
		data, err := os.ReadFile(filepath.Join(root, c.name))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			lines = append(lines, c.name+": "+err.Error())
			continue
		}
		if err := c.parse(data); err != nil {
			lines = append(lines, c.name+": "+err.Error())
		}
	}
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Project configuration files that do not parse:\n")
	for _, l := range lines {
		b.WriteString("- " + l + "\n")
	}
	return b.String()
}

func fontLoadProblems() string {
	errs := fontLoadErrors()
	if len(errs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Font files that failed to register:\n")
	for _, fe := range errs {
		fmt.Fprintf(&b, "- %s: %s\n", fe.Path, fe.Err)
	}
	return b.String()
}

// iconAssetProblems validates custom:, sf:, mat:, and SVG-path icon references
// against the project's scanned icon registry (flowfile.ScanIconPaths) and
// Lucide fallback mappings.
func iconAssetProblems(files []fileView, pics assets, keep func(fileView) bool) string {
	reg := iconRegistry(pics)
	customSVGs := customSVGAssets(pics)
	var lines []string
	seen := map[string]bool{}
	add := func(msg string) {
		if !seen[msg] {
			seen[msg] = true
			lines = append(lines, msg)
		}
	}
	for _, f := range files {
		if !keep(f) {
			continue
		}
		for _, s := range f.file.Screens {
			walk(s.UI, func(el flowfile.Element) {
				if el.Kind != "icon" {
					return
				}
				rawName := strings.TrimSpace(el.Text)
				if rawName == "" {
					return
				}
				pack, name := flowfile.NormalizeIconName(rawName)
				if name == "" {
					return
				}
				hasCustom := func() bool {
					if _, ok := reg.Lookup(rawName); ok {
						return true
					}
					_, ok := lookupCustomIconSVG(rawName, pack, name, customSVGs)
					return ok
				}
				switch pack {
				case "custom":
					if !hasCustom() {
						add(fmt.Sprintf("%s: icon %q: missing custom SVG under %s/", f.path, rawName, flowfile.IconsDir))
					}
				case "sf", "mat":
					if hasCustom() {
						return
					}
					matchedLucide := false
					for _, cand := range flowfile.LucideCandidates(name) {
						if resolvedName, ok := flowfile.IconName(cand); ok {
							if _, exists := lucideIcons[resolvedName]; exists {
								matchedLucide = true
								break
							}
						}
					}
					if !matchedLucide {
						add(fmt.Sprintf("%s: icon %q: missing custom SVG under %s/%s/ (and no matching Lucide icon)", f.path, rawName, flowfile.IconsDir, pack))
					}
				default:
					lower := strings.ToLower(rawName)
					if strings.HasPrefix(lower, flowfile.IconsDir+"/") || strings.HasSuffix(lower, ".svg") {
						if !hasCustom() {
							add(fmt.Sprintf("%s: icon %q: missing custom SVG under %s/", f.path, rawName, flowfile.IconsDir))
						}
					}
				}
			})
		}
	}
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Icons with missing SVG assets:\n")
	for _, l := range lines {
		b.WriteString("- " + l + "\n")
	}
	return b.String()
}
