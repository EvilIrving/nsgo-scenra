package flowfile

import (
	"path"
	"slices"
	"strings"
)

// IconsDir is the folder holding project-local SVG icons, optionally grouped
// under pack subdirectories such as assets/icons/sf/star-fill.svg.
const IconsDir = AssetsDir + "/icons"

// IconEntry describes one registered custom SVG icon.
type IconEntry struct {
	Name    string
	Pack    string
	RelPath string
}

// IconRegistry indexes custom SVG icons discovered under IconsDir or registered
// manually across packs (such as custom, sf, or mat).
type IconRegistry struct {
	entries map[string]IconEntry
}

// NewIconRegistry returns an empty icon registry.
func NewIconRegistry() *IconRegistry {
	return &IconRegistry{entries: map[string]IconEntry{}}
}

// Register adds or updates an icon entry. Entries without an explicit pack are
// stored under the "custom" pack so bare lookups match them directly. The
// "lucide" pack is reserved for built-in Lucide bypasses and is ignored.
func (r *IconRegistry) Register(name, relPath string) {
	if r == nil {
		return
	}
	if r.entries == nil {
		r.entries = map[string]IconEntry{}
	}
	cleanPath := cleanIconPath(relPath)
	pack, iconName := NormalizeIconName(name)
	if iconName == "" && cleanPath != "" {
		pack, iconName = NormalizeIconName(cleanPath)
	}
	if iconName == "" || pack == "lucide" {
		return
	}
	if pack == "" {
		pack = "custom"
	}
	r.entries[pack+":"+iconName] = IconEntry{
		Name:    iconName,
		Pack:    pack,
		RelPath: cleanPath,
	}
}

// Lookup resolves a custom icon name, pack-qualified name (sf:star-fill or
// sf/star-fill), or project path (assets/icons/sf/star-fill.svg). Explicit
// lucide: names always bypass the custom registry and return false. Bare names
// only match entries in the "custom" pack so packed icons never hijack built-in
// Lucide names.
func (r *IconRegistry) Lookup(name string) (IconEntry, bool) {
	if r == nil || len(r.entries) == 0 {
		return IconEntry{}, false
	}
	pack, iconName := NormalizeIconName(name)
	if iconName == "" || pack == "lucide" {
		return IconEntry{}, false
	}
	if pack == "" {
		pack = "custom"
	}
	entry, ok := r.entries[pack+":"+iconName]
	return entry, ok
}

// List returns registered entries sorted deterministically. Passing an empty
// pack returns entries from all packs sorted by (Pack, Name); otherwise only
// entries belonging to pack are returned sorted by Name.
func (r *IconRegistry) List(pack string) []IconEntry {
	if r == nil || len(r.entries) == 0 {
		return nil
	}
	wantPack := strings.ToLower(strings.TrimSpace(pack))
	var out []IconEntry
	for _, entry := range r.entries {
		if wantPack != "" && entry.Pack != wantPack {
			continue
		}
		out = append(out, entry)
	}
	slices.SortFunc(out, func(a, b IconEntry) int {
		if a.Pack != b.Pack {
			return strings.Compare(a.Pack, b.Pack)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// ScanIconPaths builds an IconRegistry from project-relative paths, keeping
// only .svg files located under IconsDir ("assets/icons/").
func ScanIconPaths(relPaths []string) *IconRegistry {
	reg := NewIconRegistry()
	sorted := slices.Clone(relPaths)
	slices.Sort(sorted)
	prefix := IconsDir + "/"
	for _, raw := range sorted {
		clean := cleanIconPath(raw)
		if !strings.HasPrefix(clean, prefix) {
			continue
		}
		if strings.ToLower(path.Ext(clean)) != ".svg" {
			continue
		}
		reg.Register(clean, clean)
	}
	return reg
}

// NormalizeIconName parses an icon identifier or project-relative SVG path into
// lowercase (pack, name). Examples:
//
//	"assets/icons/heart.svg"        -> ("", "heart")
//	"assets/icons/sf/star-fill.svg" -> ("sf", "star-fill")
//	"sf:star-fill"                  -> ("sf", "star-fill")
//	"sf/star-fill"                  -> ("sf", "star-fill")
//	"custom:heart"                  -> ("custom", "heart")
//	"lucide:flame"                  -> ("lucide", "flame")
//	"heart"                         -> ("", "heart")
func NormalizeIconName(raw string) (pack, name string) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if s == "" {
		return "", ""
	}
	s = strings.TrimPrefix(s, "./")

	if strings.Contains(s, ":") {
		p, rest, _ := strings.Cut(s, ":")
		pack = strings.ToLower(strings.TrimSpace(p))
		name = strings.ToLower(strings.TrimSpace(rest))
		if strings.HasSuffix(name, ".svg") {
			name = name[:len(name)-4]
		}
		name = strings.Trim(name, "/")
		if name == "" {
			return "", ""
		}
		return pack, name
	}

	cleaned := path.Clean(s)
	if cleaned == "." || cleaned == "/" {
		return "", ""
	}
	if strings.HasPrefix(strings.ToLower(cleaned), IconsDir+"/") {
		cleaned = cleaned[len(IconsDir)+1:]
	}
	if strings.HasSuffix(strings.ToLower(cleaned), ".svg") {
		cleaned = cleaned[:len(cleaned)-4]
	}
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "" {
		return "", ""
	}
	if p, rest, ok := strings.Cut(cleaned, "/"); ok {
		if p == "" || rest == "" {
			return "", ""
		}
		return strings.ToLower(p), strings.ToLower(rest)
	}
	return "", strings.ToLower(cleaned)
}

// LookupWithFallback resolves name across reg and built-in Lucide icons with
// the following precedence:
//  1. Explicit "lucide:" prefix bypasses reg and resolves strictly against Lucide.
//  2. Explicit non-lucide pack prefix (e.g. "sf:", "sf/", "custom:") or file path
//     under assets/icons/ (or ending in .svg) resolves strictly against reg.
//  3. Bare names check reg's "custom" pack first so project icons override
//     built-in Lucide icons, then fall back to IconName (Lucide + aliases).
func LookupWithFallback(name string, reg *IconRegistry) (entry IconEntry, lucideName string, ok bool) {
	pack, iconName := NormalizeIconName(name)
	if iconName == "" {
		return IconEntry{}, "", false
	}
	if pack == "lucide" {
		canonical, found := IconName(iconName)
		if !found {
			return IconEntry{}, "", false
		}
		return IconEntry{}, canonical, true
	}
	if pack != "" || isIconFilePath(name) {
		entry, found := reg.Lookup(name)
		return entry, "", found
	}
	if entry, found := reg.Lookup(iconName); found {
		return entry, "", true
	}
	if canonical, found := IconName(iconName); found {
		return IconEntry{}, canonical, true
	}
	return IconEntry{}, "", false
}

// IsKnownIcon reports whether name resolves either to a custom icon in reg or
// to a built-in Lucide icon under LookupWithFallback precedence.
func IsKnownIcon(name string, reg *IconRegistry) bool {
	_, _, ok := LookupWithFallback(name, reg)
	return ok
}

// NormalizeIconStem lowercases an icon stem and converts underscores and dots
// into hyphens so custom SVG filenames and pack names resolve consistently.
func NormalizeIconStem(stem string) string {
	s := strings.ToLower(strings.TrimSpace(stem))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, ".", "-")
	return s
}

// LucideCandidates returns candidate Lucide icon names for name in lookup order
// (original, lowercase, and kebab-normalized stem).
func LucideCandidates(name string) []string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return nil
	}
	out := []string{name}
	if lower != name {
		out = append(out, lower)
	}
	kebab := NormalizeIconStem(name)
	if kebab != lower && kebab != name {
		out = append(out, kebab)
	}
	return out
}

func isIconFilePath(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	s = strings.TrimPrefix(s, "./")
	return strings.HasPrefix(s, IconsDir+"/") || strings.HasSuffix(s, ".svg")
}

func cleanIconPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" {
		return ""
	}
	return path.Clean(strings.TrimPrefix(p, "./"))
}
