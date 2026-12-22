package scenraview

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"go.yaml.in/yaml/v3"
)

// ToolLibraries is the MCP tool name for inspecting local design libraries.
const ToolLibraries = "get_libraries"

// LibraryFile is the optional local cross-project design library manifest
// placed at a project root.
const LibraryFile = ".scenra-lib.yaml"

// LibraryEntry references one local Scenra project whose definitions this
// project may borrow without overriding local files.
type LibraryEntry struct {
	Name    string   `yaml:"name" json:"name"`
	Path    string   `yaml:"path" json:"path"`
	Include []string `yaml:"include,omitempty" json:"include,omitempty"`
}

// LibraryManifest lists local design libraries referenced by a project.
type LibraryManifest struct {
	Libraries []LibraryEntry `yaml:"libraries" json:"libraries"`
}

var libValidIncludes = []string{"components", "variables", "motion", "locales", "assets"}

// ParseLibraryManifest strictly decodes and validates a .scenra-lib.yaml file.
// Empty Include means all supported kinds (components, variables, motion,
// locales, assets).
func ParseLibraryManifest(data []byte) (*LibraryManifest, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	m := &LibraryManifest{}
	if len(doc.Content) == 0 {
		return m, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("library manifest must be a YAML mapping")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(m); err != nil {
		return nil, err
	}
	seenNames := make(map[string]bool, len(m.Libraries))
	for i := range m.Libraries {
		entry := &m.Libraries[i]
		entry.Path = strings.TrimSpace(entry.Path)
		if entry.Path == "" {
			return nil, fmt.Errorf("library entry %d has an empty path", i)
		}
		entry.Name = strings.TrimSpace(entry.Name)
		if entry.Name == "" {
			derived := pathpkg.Base(pathpkg.Clean(filepath.ToSlash(entry.Path)))
			if derived == "" || derived == "." || derived == ".." || derived == "/" {
				return nil, fmt.Errorf("library entry %d (%q) requires a name", i, entry.Path)
			}
			entry.Name = derived
		}
		if seenNames[entry.Name] {
			return nil, fmt.Errorf("duplicate library name %q", entry.Name)
		}
		seenNames[entry.Name] = true

		if len(entry.Include) > 0 {
			norm := make([]string, 0, len(entry.Include))
			seenInc := make(map[string]bool, len(entry.Include))
			for _, raw := range entry.Include {
				kind := strings.ToLower(strings.TrimSpace(raw))
				if !slices.Contains(libValidIncludes, kind) {
					return nil, fmt.Errorf("library %q has invalid include kind %q; expected one of %s",
						entry.Name, raw, strings.Join(libValidIncludes, ", "))
				}
				if !seenInc[kind] {
					seenInc[kind] = true
					norm = append(norm, kind)
				}
			}
			entry.Include = norm
		}
	}
	return m, nil
}

type libIncludes struct {
	components bool
	variables  bool
	motion     bool
	locales    bool
	assets     bool
}

func libIncludeSet(kinds []string) libIncludes {
	if len(kinds) == 0 {
		return libIncludes{
			components: true,
			variables:  true,
			motion:     true,
			locales:    true,
			assets:     true,
		}
	}
	var inc libIncludes
	for _, k := range kinds {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "components":
			inc.components = true
		case "variables":
			inc.variables = true
		case "motion":
			inc.motion = true
		case "locales":
			inc.locales = true
		case "assets":
			inc.assets = true
		}
	}
	return inc
}

type libLocalIndex struct {
	components map[string]bool
	designs    map[string]bool
	assets     map[string]bool
	localeKeys map[string]map[string]bool
	variables  bool
	motion     bool
}

func libIndexLocal(t tree, root string) libLocalIndex {
	idx := libLocalIndex{
		components: map[string]bool{},
		designs:    map[string]bool{},
		assets:     map[string]bool{},
		localeKeys: map[string]map[string]bool{},
		variables:  t.fileExists(t.join(root, flowfile.VariablesFile)),
		motion:     t.fileExists(t.join(root, flowfile.MotionFile)),
	}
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
		rel, ok := t.rel(root, p)
		if !ok {
			return nil
		}
		if d.IsDir() {
			if nestable(rel) && t.hasProject(p) {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case flowfile.IsAsset(rel), flowfile.IsVideo(rel), flowfile.IsFont(rel), flowfile.IsModel(rel), flowfile.IsCutscene(rel):
			idx.assets[rel] = true
		case flowfile.IsLocale(rel):
			if _, valid := flowfile.LocaleLanguage(rel); !valid {
				return nil
			}
			data, rerr := t.readFile(p)
			if rerr != nil {
				return nil
			}
			msgs, perr := flowfile.ParseLocale(data)
			if perr != nil {
				return nil
			}
			keys := map[string]bool{}
			for k := range msgs {
				keys[k] = true
			}
			idx.localeKeys[rel] = keys
		case strings.HasSuffix(d.Name(), ".scenra"):
			if name, ok := flowfile.ComponentName(rel); ok {
				idx.components[name] = true
			} else if name, ok := designNameOf(rel); ok {
				idx.designs[name] = true
				if flowfile.ValidComponentName(name) {
					idx.components[name] = true
				}
			}
		}
		return nil
	})
	return idx
}

func (t tree) libResolveDir(root, rawPath string) (resolved string, key string, err error) {
	if t.files != nil {
		clean := filepath.ToSlash(rawPath)
		if strings.HasPrefix(clean, "/") {
			resolved = pathpkg.Clean(strings.TrimPrefix(clean, "/"))
		} else {
			resolved = pathpkg.Clean(pathpkg.Join(root, clean))
		}
		if resolved == ".." || strings.HasPrefix(resolved, "../") {
			return "", "", fmt.Errorf("library path %q escapes filesystem root", rawPath)
		}
		if !t.isDir(resolved) {
			return "", "", fmt.Errorf("library folder %q does not exist or is not a directory", rawPath)
		}
		return resolved, t.abs(resolved), nil
	}

	native := filepath.FromSlash(rawPath)
	candidate := native
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(root, native)
	}
	candidate = filepath.Clean(candidate)
	realDir, evalErr := filepath.EvalSymlinks(candidate)
	if evalErr != nil {
		return "", "", fmt.Errorf("library folder %q is unavailable: %w", rawPath, evalErr)
	}
	info, statErr := os.Stat(realDir)
	if statErr != nil {
		return "", "", fmt.Errorf("library folder %q cannot be inspected: %w", rawPath, statErr)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("library path %q is not a directory", rawPath)
	}
	return realDir, realDir, nil
}

func libIsMediaAsset(rel string) bool {
	return flowfile.IsAsset(rel) || flowfile.IsVideo(rel) || flowfile.IsFont(rel) ||
		flowfile.IsModel(rel) || flowfile.IsCutscene(rel)
}

func libRelFromRoot(t tree, root, libRoot, origRel string) string {
	full := t.joinRel(libRoot, origRel)
	if rel, ok := t.rel(root, full); ok && rel != "" {
		return rel
	}
	return full
}

func libLoadMotionAsset(t tree, libRoot string) (asset, bool, string) {
	motionPath := t.join(libRoot, flowfile.MotionFile)
	if !t.fileExists(motionPath) {
		return asset{}, false, ""
	}
	data, err := t.readFile(motionPath)
	if err != nil {
		return asset{}, false, fmt.Sprintf("could not read %s: %v", flowfile.MotionFile, err)
	}
	if _, err := flowfile.ParseMotion(data); err != nil {
		return asset{}, false, fmt.Sprintf("invalid %s: %v", flowfile.MotionFile, err)
	}
	st, _ := t.stat(motionPath)
	return asset{stamp: st, file: t.abs(motionPath), data: data}, true, ""
}

type libEntryReport struct {
	Name       string   `json:"name"`
	Path       string   `json:"path"`
	Resolved   string   `json:"resolved,omitempty"`
	Include    []string `json:"include,omitempty"`
	Loaded     bool     `json:"loaded"`
	Components int      `json:"components"`
	Designs    int      `json:"designs"`
	Assets     int      `json:"assets"`
	Locales    int      `json:"locales"`
	HasVars    bool     `json:"hasVariables"`
	HasMotion  bool     `json:"hasMotion"`
	Error      string   `json:"error,omitempty"`
}

type libListResponse struct {
	ProjectRoot  string           `json:"projectRoot"`
	ManifestPath string           `json:"manifestPath"`
	Exists       bool             `json:"exists"`
	Libraries    []libEntryReport `json:"libraries"`
	Warnings     []string         `json:"warnings,omitempty"`
}

func (t tree) libLoadWithReports(root string) (components, assets, designs, []libEntryReport, []string, bool) {
	parts := components{}
	pics := assets{}
	docs := designs{}

	manifestPath := t.join(root, LibraryFile)
	data, err := t.readFile(manifestPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return parts, pics, docs, nil, nil, false
		}
		return parts, pics, docs, nil, []string{fmt.Sprintf("could not read %s: %v", LibraryFile, err)}, true
	}
	manifest, err := ParseLibraryManifest(data)
	if err != nil {
		return parts, pics, docs, nil, []string{fmt.Sprintf("invalid %s: %v", LibraryFile, err)}, true
	}
	if len(manifest.Libraries) == 0 {
		return parts, pics, docs, nil, nil, true
	}

	rootKey := t.abs(root)
	if t.files == nil {
		rootKey = realPath(root)
	}
	local := libIndexLocal(t, root)
	seenDirs := map[string]bool{rootKey: true}
	var reports []libEntryReport
	var warnings []string

	for _, entry := range manifest.Libraries {
		rep := libEntryReport{
			Name:    entry.Name,
			Path:    entry.Path,
			Include: entry.Include,
		}
		if len(rep.Include) == 0 {
			rep.Include = slices.Clone(libValidIncludes)
		}
		libRoot, dirKey, rerr := t.libResolveDir(root, entry.Path)
		if rerr != nil {
			msg := fmt.Sprintf("library %q: %v", entry.Name, rerr)
			rep.Error = rerr.Error()
			warnings = append(warnings, msg)
			reports = append(reports, rep)
			continue
		}
		rep.Resolved = libRoot
		if seenDirs[dirKey] {
			msg := fmt.Sprintf("library %q (%s) skipped: duplicates project root or an earlier library", entry.Name, entry.Path)
			rep.Error = msg
			warnings = append(warnings, msg)
			reports = append(reports, rep)
			continue
		}
		seenDirs[dirKey] = true

		// Scan library directory with skipLibs set so transitive
		// .scenra-lib.yaml manifests stay ignored.
		sub := t
		sub.skipLibs = true
		libEntries, libParts, libPics, libScanned, libDocs, _ := sub.scan(libRoot, nil)
		inc := libIncludeSet(entry.Include)
		rep.Loaded = true

		if inc.components {
			for _, en := range libEntries {
				name, ok := flowfile.ComponentName(en.path)
				if !ok || local.components[name] {
					continue
				}
				if _, exists := parts[name]; exists {
					continue
				}
				if sc, ok := libScanned[t.joinRel(libRoot, en.path)]; ok && sc.err != "" {
					warnings = append(warnings, fmt.Sprintf("library %q: invalid %s: %s", entry.Name, en.path, sc.err))
				}
			}
			for name, part := range libParts {
				if local.components[name] {
					continue
				}
				if _, exists := parts[name]; exists {
					continue
				}
				part.Path = libRelFromRoot(t, root, libRoot, part.Path)
				parts[name] = part
				rep.Components++
			}
			for name, doc := range libDocs {
				if local.designs[name] {
					continue
				}
				if _, exists := docs[name]; exists {
					continue
				}
				docs[name] = doc
				rep.Designs++
			}
		}

		if inc.variables && !local.variables {
			if v, ok := libPics[flowfile.VariablesFile]; ok {
				if v.err != "" {
					warnings = append(warnings, fmt.Sprintf("library %q: invalid %s: %s", entry.Name, flowfile.VariablesFile, v.err))
				} else if _, exists := pics[flowfile.VariablesFile]; !exists && v.vars != nil {
					pics[flowfile.VariablesFile] = v
					rep.HasVars = true
				}
			}
		}

		if inc.motion && !local.motion {
			if _, exists := pics[flowfile.MotionFile]; !exists {
				if m, ok, merr := libLoadMotionAsset(t, libRoot); merr != "" {
					warnings = append(warnings, fmt.Sprintf("library %q: %s", entry.Name, merr))
				} else if ok {
					pics[flowfile.MotionFile] = m
					rep.HasMotion = true
				}
			}
		}

		if inc.locales {
			for _, rel := range slices.Sorted(maps.Keys(libPics)) {
				a := libPics[rel]
				if !flowfile.IsLocale(rel) {
					continue
				}
				if a.err != "" {
					warnings = append(warnings, fmt.Sprintf("library %q: invalid %s: %s", entry.Name, rel, a.err))
					continue
				}
				if _, valid := flowfile.LocaleLanguage(rel); !valid || len(a.msgs) == 0 {
					continue
				}
				localKeys := local.localeKeys[rel]
				filtered := make(flowfile.Messages, len(a.msgs))
				for k, v := range a.msgs {
					if localKeys[k] {
						continue
					}
					filtered[k] = v
				}
				if len(filtered) == 0 {
					continue
				}
				if cur, exists := pics[rel]; exists {
					merged := maps.Clone(cur.msgs)
					if merged == nil {
						merged = flowfile.Messages{}
					}
					added := false
					for k, v := range filtered {
						if _, taken := merged[k]; !taken {
							merged[k] = v
							added = true
						}
					}
					if added {
						cur.msgs = merged
						cur.lent = append(slices.Clone(cur.lent), a.stamp)
						pics[rel] = cur
						rep.Locales++
					}
				} else {
					a.msgs = filtered
					pics[rel] = a
					rep.Locales++
				}
			}
		}

		if inc.assets {
			for rel, a := range libPics {
				if !libIsMediaAsset(rel) || local.assets[rel] {
					continue
				}
				if _, exists := pics[rel]; exists {
					continue
				}
				pics[rel] = a
				rep.Assets++
			}
		}

		reports = append(reports, rep)
	}

	return parts, pics, docs, reports, warnings, true
}

// loadLibraries reads .scenra-lib.yaml from root when present and returns
// merged library components, assets (including variables, motion and locales),
// and designs without overriding root's own local definitions.
func (t tree) loadLibraries(root string) (parts components, pics assets, docs designs, warnings []string) {
	parts, pics, docs, _, warnings, _ = t.libLoadWithReports(root)
	return parts, pics, docs, warnings
}

// librariesJSON returns structured JSON describing the project's local design
// libraries manifest and live resolution status. It runs on the UI goroutine.
func (e *Editor) librariesJSON() (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	t := e.treeFor(dir)
	root := t.projectRoot(dir, e.project.GetUntracked())
	_, _, _, reports, warnings, exists := t.libLoadWithReports(root)
	if reports == nil {
		reports = []libEntryReport{}
	}
	return marshalJSON(libListResponse{
		ProjectRoot:  root,
		ManifestPath: t.join(root, LibraryFile),
		Exists:       exists,
		Libraries:    reports,
		Warnings:     warnings,
	})
}
