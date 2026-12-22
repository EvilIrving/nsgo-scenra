package scenraview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// Tool names for structured read/handoff and asset export MCP tools.
const (
	ToolMetadata      = "get_metadata"
	ToolDesignContext = "get_design_context"
	ToolVariables     = "get_variables"
	ToolLocales       = "get_locales"
	ToolMotion        = "get_motion_context"
	ToolFlow          = "get_flow"
	ToolAssets        = "export_assets"
)

// DesignContextOptions configures what designContextOf returns for a file.
type DesignContextOptions struct {
	Path, Design, Variant, Element, Mode, Theme, Lang string
	// Depth caps element nesting under Element or the root; negative means unlimited.
	Depth int
	// ResolveTokens resolves var(--token) references in returned inline SVGs
	// using the target mode and light/dark appearance.
	ResolveTokens bool
}

type metadataResponse struct {
	Folder         string              `json:"folder"`
	ProjectRoot    string              `json:"projectRoot"`
	NestedProjects []string            `json:"nestedProjects"`
	ShownFile      string              `json:"shownFile"`
	ShownUnsaved   bool                `json:"shownUnsaved"`
	Working        bool                `json:"working"`
	Selection      *metadataSelection  `json:"selection,omitempty"`
	Screens        []metadataFile      `json:"screens"`
	Views          []metadataFile      `json:"views"`
	Flows          []metadataFlowFile  `json:"flows"`
	Components     []metadataComponent `json:"components"`
	Assets         metadataAssets      `json:"assets"`
	Locales        []metadataLocale    `json:"locales"`
	HasVariables   bool                `json:"hasVariables"`
	VariablesError string              `json:"variablesError,omitempty"`
	HasMotion      bool                `json:"hasMotion"`
	HasCodeMap     bool                `json:"hasCodeMap"`
}

type metadataSelection struct {
	Kind   string `json:"kind"`
	Screen int    `json:"screen,omitempty"`
	Flow   int    `json:"flow,omitempty"`
	Path   string `json:"path,omitempty"`
	ID     string `json:"id,omitempty"`
}

type metadataFile struct {
	Path    string   `json:"path"`
	Name    string   `json:"name,omitempty"`
	Title   string   `json:"title"`
	Key     string   `json:"key,omitempty"`
	Device  string   `json:"device,omitempty"`
	Width   int      `json:"width,omitempty"`
	Height  int      `json:"height,omitempty"`
	In      string   `json:"in,omitempty"`
	Mode    string   `json:"mode,omitempty"`
	IDs     []string `json:"ids"`
	Broken  string   `json:"broken,omitempty"`
	Unsaved bool     `json:"unsaved,omitempty"`
}

type metadataFlowFile struct {
	Path      string   `json:"path"`
	Name      string   `json:"name,omitempty"`
	Title     string   `json:"title"`
	Key       string   `json:"key,omitempty"`
	IDs       []string `json:"ids"`
	NodeCount int      `json:"nodeCount"`
	EdgeCount int      `json:"edgeCount"`
	Broken    string   `json:"broken,omitempty"`
	Unsaved   bool     `json:"unsaved,omitempty"`
}

type metadataComponent struct {
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	Variants  []string `json:"variants"`
	Slots     []string `json:"slots"`
	Overrides []string `json:"overrides"`
}

type metadataAssets struct {
	Images    []metadataAsset `json:"images"`
	Videos    []metadataAsset `json:"videos"`
	Fonts     []metadataAsset `json:"fonts"`
	Models    []metadataAsset `json:"models"`
	Cutscenes []metadataAsset `json:"cutscenes"`
}

type metadataAsset struct {
	Path    string `json:"path"`
	AbsPath string `json:"absPath,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

type metadataLocale struct {
	Language string `json:"language"`
	Path     string `json:"path"`
	Keys     int    `json:"keys"`
}

type designContextResponse struct {
	ProjectRoot     string                   `json:"projectRoot"`
	Path            string                   `json:"path"`
	Kind            string                   `json:"kind"`
	Unsaved         bool                     `json:"unsaved"`
	CanonicalSource string                   `json:"canonicalSource"`
	Targets         []designContextTarget    `json:"targets"`
	Problems        []string                 `json:"problems"`
	CodeMap         *designContextFileMap    `json:"codeMap,omitempty"`
	LaidOut         bool                     `json:"laidOut"`
	TargetCount     int                      `json:"targetCount"`
	Notes           []designContextNote      `json:"notes"`
	Locales         map[string]contextLocale `json:"locales"`
}

type designContextTarget struct {
	Name       string                      `json:"name"`
	Design     string                      `json:"design,omitempty"`
	Variant    string                      `json:"variant,omitempty"`
	Device     string                      `json:"device,omitempty"`
	Size       contextSize                 `json:"size"`
	FrameClass string                      `json:"frameClass,omitempty"`
	In         string                      `json:"in,omitempty"`
	Mode       string                      `json:"mode,omitempty"`
	Theme      string                      `json:"theme"`
	Lang       string                      `json:"lang,omitempty"`
	Elements   []designContextElement      `json:"elements"`
	Variables  []designContextVariable     `json:"variables"`
	Locales    map[string]contextLocale    `json:"locales"`
	Assets     []designContextAsset        `json:"assets"`
	SVGs       []designContextSVG          `json:"svgs"`
	Notes      []designContextNote         `json:"notes"`
	Problems   []string                    `json:"problems"`
	CodeMap    *designContextTargetCodeMap `json:"codeMap,omitempty"`
}

type contextSize struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type contextBounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type designContextElement struct {
	Path           string            `json:"path"`
	Parent         string            `json:"parent,omitempty"`
	Depth          int               `json:"depth"`
	Kind           string            `json:"kind"`
	Text           string            `json:"text,omitempty"`
	Key            string            `json:"key,omitempty"`
	LocalizedText  string            `json:"localizedText,omitempty"`
	Attrs          map[string]string `json:"attrs,omitempty"`
	Class          string            `json:"class,omitempty"`
	ResolvedClass  string            `json:"resolvedClass,omitempty"`
	Tap            *contextTap       `json:"tap,omitempty"`
	Note           string            `json:"note,omitempty"`
	Bounds         *contextBounds    `json:"bounds,omitempty"`
	HiddenChildren int               `json:"hiddenChildren,omitempty"`
	Component      *contextComponent `json:"component,omitempty"`
	Spans          []contextSpan     `json:"spans,omitempty"`
}

type contextSpan struct {
	Text          string      `json:"text,omitempty"`
	Key           string      `json:"key,omitempty"`
	LocalizedText string      `json:"localizedText,omitempty"`
	Class         string      `json:"class,omitempty"`
	ResolvedClass string      `json:"resolvedClass,omitempty"`
	Tap           *contextTap `json:"tap,omitempty"`
	Note          string      `json:"note,omitempty"`
}

type contextTap struct {
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Raw    string `json:"raw"`
}

type contextComponent struct {
	Name    string                        `json:"name"`
	Path    string                        `json:"path"`
	Variant string                        `json:"variant,omitempty"`
	State   string                        `json:"state,omitempty"`
	Slots   []string                      `json:"slots"`
	Fills   []string                      `json:"fills"`
	CodeMap map[string]flowfile.SymbolMap `json:"codeMap,omitempty"`
}

type designContextVariable struct {
	Name    string            `json:"name"`
	Group   string            `json:"group,omitempty"`
	Kind    string            `json:"kind,omitempty"`
	Value   string            `json:"value,omitempty"`
	Source  string            `json:"source,omitempty"`
	Problem string            `json:"problem,omitempty"`
	CodeMap map[string]string `json:"codeMap,omitempty"`
}

type contextLocale struct {
	Value    string            `json:"value,omitempty"`
	Catalogs map[string]string `json:"catalogs"`
}

type designContextAsset struct {
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	AbsPath string `json:"absPath,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

type designContextSVG struct {
	Element string `json:"element"`
	SVG     string `json:"svg"`
}

type designContextNote struct {
	Screen int    `json:"screen"`
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Text   string `json:"text"`
}

type designContextFileMap struct {
	Screens    map[string]map[string]flowfile.SymbolMap `json:"screens,omitempty"`
	Components map[string]map[string]flowfile.SymbolMap `json:"components,omitempty"`
	Variables  map[string]map[string]string             `json:"variables,omitempty"`
}

type designContextTargetCodeMap struct {
	Screens    map[string]map[string]flowfile.SymbolMap `json:"screens,omitempty"`
	Components map[string]map[string]flowfile.SymbolMap `json:"components,omitempty"`
	Variables  map[string]map[string]string             `json:"variables,omitempty"`
}

type variablesResponse struct {
	Exists      bool              `json:"exists"`
	Axes        []flowfile.Axis   `json:"axes"`
	Defaults    []string          `json:"defaults"`
	ActiveModes []string          `json:"activeModes"`
	Theme       string            `json:"theme,omitempty"`
	Variables   []variableSummary `json:"variables"`
}

type variableSummary struct {
	Name         string `json:"name"`
	Group        string `json:"group,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Light        string `json:"light,omitempty"`
	Dark         string `json:"dark,omitempty"`
	LightSource  string `json:"lightSource,omitempty"`
	DarkSource   string `json:"darkSource,omitempty"`
	ProblemLight string `json:"problemLight,omitempty"`
	ProblemDark  string `json:"problemDark,omitempty"`
}

type localesResponse struct {
	Languages []string                     `json:"languages"`
	Lang      string                       `json:"lang,omitempty"`
	Prefix    string                       `json:"prefix,omitempty"`
	Catalogs  map[string]map[string]string `json:"catalogs"`
	Counts    map[string]int               `json:"counts"`
	Problems  []string                     `json:"problems"`
}

type motionResponse struct {
	Exists  bool             `json:"exists"`
	Path    string           `json:"path,omitempty"`
	Motion  *flowfile.Motion `json:"motion,omitempty"`
	Presets *flowfile.Motion `json:"presets,omitempty"`
	Targets map[string]any   `json:"targets"`
}

type flowResponse struct {
	Path  string      `json:"path"`
	Flows []flowEntry `json:"flows"`
}

type flowEntry struct {
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Key       string          `json:"key,omitempty"`
	Direction string          `json:"direction"`
	Nodes     []flowfile.Node `json:"nodes"`
	Edges     []flowfile.Edge `json:"edges"`
}

type exportAssetsResponse struct {
	DestDir  string          `json:"destDir"`
	Exported []exportedAsset `json:"exported"`
	Count    int             `json:"count"`
}

type exportedAsset struct {
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

type targetMeta struct {
	screenIdx int
	screen    flowfile.Screen
}

func marshalJSON(v any) (string, bool) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "error: " + err.Error(), true
	}
	return string(data), false
}

func roundPt(v core.Points) float64 {
	return math.Round(float64(v)*10) / 10
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func normalizeProjectRel(p string) string {
	p = filepath.ToSlash(strings.TrimSpace(p))
	if p == "" {
		return ""
	}
	return pathpkg.Clean(p)
}

func findFileView(files []fileView, rawPath string) (fileView, bool) {
	want := normalizeProjectRel(rawPath)
	i := slices.IndexFunc(files, func(f fileView) bool {
		return f.path == want || f.path == want+".scenra"
	})
	if i < 0 {
		return fileView{}, false
	}
	return files[i], true
}

func (t tree) findProjectFile(root, name string) (string, bool) {
	for up := root; up != ""; up = t.parentProject(up) {
		p := t.join(up, name)
		if !t.fileExists(p) {
			continue
		}
		if t.files == nil && !within(realPath(up), realPath(p)) {
			continue
		}
		return p, true
	}
	return "", false
}

func (t tree) readCodeMap(root string) (*flowfile.CodeMap, string) {
	p, ok := t.findProjectFile(root, flowfile.CodeMapFile)
	if !ok {
		return nil, ""
	}
	data, err := t.readFile(p)
	if err != nil {
		return nil, flowfile.CodeMapFile + ": " + err.Error()
	}
	cm, err := flowfile.ParseCodeMap(data)
	if err != nil {
		return nil, flowfile.CodeMapFile + ": " + err.Error()
	}
	return cm, ""
}

func (t tree) assetDiskPath(root, rel string, a asset) string {
	if t.files != nil {
		return ""
	}
	if a.file != "" {
		return t.abs(a.file)
	}
	if a.blob != nil && a.blob.path != "" {
		return t.abs(a.blob.path)
	}
	top := t.abs(root)
	for up := root; up != ""; up = t.parentProject(up) {
		top = up
		p := t.joinRel(up, rel)
		if t.fileExists(p) {
			return t.abs(p)
		}
	}
	if design, repo, ok := t.designRoot(top); ok {
		if design != top {
			if p := t.joinRel(design, rel); t.fileExists(p) {
				return t.abs(p)
			}
		}
		if p := t.joinRel(repo, rel); t.fileExists(p) {
			return t.abs(p)
		}
	}
	return ""
}

func assetKindOf(rel string) string {
	switch {
	case flowfile.IsAsset(rel):
		return "image"
	case flowfile.IsVideo(rel):
		return "video"
	case flowfile.IsFont(rel):
		return "font"
	case flowfile.IsModel(rel):
		return "model"
	case flowfile.IsCutscene(rel):
		return "cutscene"
	case flowfile.IsData(rel):
		return "data"
	default:
		return ""
	}
}

func collectComponentOverrides(els []flowfile.Element) []string {
	out := []string{}
	walk(els, func(el flowfile.Element) {
		if name := el.Attr("name"); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	})
	return out
}

// metadataJSON returns a structured summary of the open folder and project.
// It runs on the UI goroutine.
func (e *Editor) metadataJSON() (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	root, files, parts, pics := e.readFolder(dir)
	t := e.treeFor(dir)
	nested := nonNilStrings(e.nested.GetUntracked())

	resp := metadataResponse{
		Folder:         dir,
		ProjectRoot:    root,
		NestedProjects: nested,
		Working:        e.agentAtWork(),
		Screens:        []metadataFile{},
		Views:          []metadataFile{},
		Flows:          []metadataFlowFile{},
		Components:     []metadataComponent{},
		Assets: metadataAssets{
			Images:    []metadataAsset{},
			Videos:    []metadataAsset{},
			Fonts:     []metadataAsset{},
			Models:    []metadataAsset{},
			Cutscenes: []metadataAsset{},
		},
		Locales: []metadataLocale{},
	}

	sortedFiles := slices.Clone(files)
	slices.SortFunc(sortedFiles, func(a, b fileView) int {
		return strings.Compare(a.path, b.path)
	})
	for _, fv := range sortedFiles {
		if fv.shown != nil {
			resp.ShownFile = fv.path
			resp.ShownUnsaved = fv.unsaved
			if fv.file.Kind == flowfile.Chart {
				if flowIdx, id, ok := splitNode(fv.shown.node); ok && flowIdx < len(fv.file.Flows) {
					resp.Selection = &metadataSelection{Kind: "node", Flow: flowIdx, ID: id}
				}
			} else if fv.shown.element != "" {
				if scrIdx, elPath, ok := splitKey(fv.shown.element); ok && scrIdx < len(fv.file.Screens) {
					resp.Selection = &metadataSelection{Kind: "element", Screen: scrIdx, Path: elPath}
				}
			}
		}
		switch fv.file.Kind {
		case flowfile.Chart:
			ids := []string{}
			nodeCount, edgeCount := 0, 0
			for _, fl := range fv.file.Flows {
				if fl.ID != "" {
					ids = append(ids, fl.ID)
				}
				nodeCount += len(fl.Nodes)
				edgeCount += len(fl.Edges)
			}
			resp.Flows = append(resp.Flows, metadataFlowFile{
				Path:      fv.path,
				Name:      fv.file.Title(),
				Title:     nameOf(fv.path),
				Key:       fv.file.TitleKey(),
				IDs:       ids,
				NodeCount: nodeCount,
				EdgeCount: edgeCount,
				Broken:    fv.broken,
				Unsaved:   fv.unsaved,
			})
		case flowfile.Design:
			mf := metadataFile{
				Path:    fv.path,
				Name:    fv.file.Title(),
				Title:   nameOf(fv.path),
				Key:     fv.file.TitleKey(),
				IDs:     []string{},
				Broken:  fv.broken,
				Unsaved: fv.unsaved,
			}
			if len(fv.file.Screens) > 0 {
				s := fv.file.Screens[0]
				mf.Device = s.Device
				mf.Width = s.Width
				mf.Height = s.Height
				mf.In = s.In
				mf.Mode = s.Mode
			}
			for _, s := range fv.file.Screens {
				if s.ID != "" {
					mf.IDs = append(mf.IDs, s.ID)
				}
			}
			if isViewFile(fv.path) {
				resp.Views = append(resp.Views, mf)
			} else {
				resp.Screens = append(resp.Screens, mf)
			}
		}
	}

	for _, name := range slices.Sorted(maps.Keys(parts)) {
		p := parts[name]
		if !isComponentFile(strings.TrimLeft(p.Path, "./")) {
			continue
		}
		variants := make([]string, 0, len(p.Variants))
		for _, v := range p.Variants {
			variants = append(variants, v.ID)
		}
		slots := nonNilStrings(flowfile.Slots(p.UI))
		resp.Components = append(resp.Components, metadataComponent{
			Name:      name,
			Path:      p.Path,
			Variants:  variants,
			Slots:     slots,
			Overrides: collectComponentOverrides(p.UI),
		})
	}

	for _, rel := range slices.Sorted(maps.Keys(pics)) {
		a := pics[rel]
		switch assetKindOf(rel) {
		case "image":
			if !a.present() {
				continue
			}
			w, h := a.dimensions()
			resp.Assets.Images = append(resp.Assets.Images, metadataAsset{
				Path:    rel,
				AbsPath: t.assetDiskPath(root, rel, a),
				Width:   w,
				Height:  h,
			})
		case "video":
			resp.Assets.Videos = append(resp.Assets.Videos, metadataAsset{
				Path:    rel,
				AbsPath: t.assetDiskPath(root, rel, a),
			})
		case "font":
			resp.Assets.Fonts = append(resp.Assets.Fonts, metadataAsset{
				Path:    rel,
				AbsPath: t.assetDiskPath(root, rel, a),
			})
		case "model":
			resp.Assets.Models = append(resp.Assets.Models, metadataAsset{
				Path:    rel,
				AbsPath: t.assetDiskPath(root, rel, a),
			})
		case "cutscene":
			resp.Assets.Cutscenes = append(resp.Assets.Cutscenes, metadataAsset{
				Path:    rel,
				AbsPath: t.assetDiskPath(root, rel, a),
			})
		}
	}

	for _, lang := range pics.languages() {
		resp.Locales = append(resp.Locales, metadataLocale{
			Language: lang,
			Path:     localePath(lang),
			Keys:     len(pics.messages(lang)),
		})
	}

	if v, ok := pics[flowfile.VariablesFile]; ok {
		resp.HasVariables = true
		resp.VariablesError = v.err
	}
	_, resp.HasMotion = t.findProjectFile(root, flowfile.MotionFile)
	_, resp.HasCodeMap = t.findProjectFile(root, flowfile.CodeMapFile)
	return marshalJSON(resp)
}

// designContextOf lays out the requested design or component targets and
// returns structured handoff JSON via done. It runs on the UI goroutine.
func (e *Editor) designContextOf(opts DesignContextOptions, done func(text string, failed bool)) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		done("error: no folder is open in Scenra", true)
		return
	}
	if opts.Theme != "" && opts.Theme != "light" && opts.Theme != "dark" {
		done("error: theme must be light or dark", true)
		return
	}
	root, files, parts, pics := e.readFolder(dir)
	fv, ok := findFileView(files, opts.Path)
	if !ok {
		done(fmt.Sprintf("error: there is no Scenra file %s in the open folder", opts.Path), true)
		return
	}
	if fv.file.Kind == "" {
		done(fmt.Sprintf("error: %s does not parse: %s", fv.path, fv.broken), true)
		return
	}
	if fv.file.Kind == flowfile.Chart {
		done(fmt.Sprintf("error: %s is a flow chart; use %s instead", fv.path, ToolFlow), true)
		return
	}

	t := e.treeFor(dir)
	codeMap, codeMapErr := t.readCodeMap(root)
	ds := e.allDesigns()
	allTargets := targetsOf(fv.path, fv.file, ds)
	targets, metas := filterTargetsWithMeta(fv.file, allTargets, opts.Design, opts.Variant)
	if len(targets) == 0 {
		done(fmt.Sprintf("error: %s has no design %q or variant %q", fv.path, opts.Design, opts.Variant), true)
		return
	}

	lang := opts.Lang
	if lang == "" {
		lang = e.DesignLocale()
	}
	if lang == "" {
		if langs := pics.languages(); len(langs) > 0 {
			lang = langs[0]
		}
	}

	staticProbText := problems(files, parts, pics, ds, func(f fileView) bool { return f.path == fv.path })
	staticProbs := splitProblemLines(staticProbText)
	if codeMapErr != "" {
		staticProbs = append(staticProbs, codeMapErr)
	}

	componentWidths := componentWidthsOf(files, nil)
	vars := pics.variables()
	defaultApp := e.DesignTheme()

	e.layOut(targets, func(out []laidOut) {
		laid := out != nil
		if out == nil {
			out = staticLaidOutTargets(targets, metas, parts)
		}
		widths := componentWidthsOf(files, out)
		for k, w := range componentWidths {
			if _, exists := widths[k]; !exists {
				widths[k] = w
			}
		}

		resp := designContextResponse{
			ProjectRoot:     root,
			Path:            fv.path,
			Kind:            string(fv.file.Kind),
			Unsaved:         fv.unsaved,
			CanonicalSource: fv.file.Format(),
			Targets:         []designContextTarget{},
			Problems:        append([]string{}, staticProbs...),
			LaidOut:         laid,
			Notes:           collectFileNotes(fv.file, -1),
			Locales:         map[string]contextLocale{},
		}

		fileMap := &designContextFileMap{}
		hasFileMap := false
		if codeMap != nil {
			fileMap.Screens = map[string]map[string]flowfile.SymbolMap{}
			fileMap.Components = map[string]map[string]flowfile.SymbolMap{}
			fileMap.Variables = map[string]map[string]string{}
			if sm := codeMap.ForScreen(nameOf(fv.path)); len(sm) > 0 {
				fileMap.Screens[nameOf(fv.path)] = sm
				hasFileMap = true
			}
			for _, s := range fv.file.Screens {
				if s.ID != "" {
					key := nameOf(fv.path) + "#" + s.ID
					if sm := codeMap.ForScreen(key); len(sm) > 0 {
						fileMap.Screens[key] = sm
						hasFileMap = true
					}
				}
			}
			if fv.file.Kind == flowfile.Component {
				if self, ok := flowfile.ComponentName(fv.path); ok {
					if cm := codeMap.ForComponent(self); len(cm) > 0 {
						fileMap.Components[self] = cm
						hasFileMap = true
					}
				}
			}
		}

		matchedAnyElement := false
		for idx, l := range out {
			meta := metas[idx]
			scr := meta.screen
			activeModes, themeName := resolveTargetModeAndTheme(vars, scr.Mode, opts.Mode, opts.Theme, defaultApp)
			theme := core.DefaultTheme()
			if vars != nil {
				theme = themeOf(vars, activeModes)
			}

			els, elemMatched := buildContextElements(l, laid, vars, activeModes, parts, pics, lang, codeMap, opts.Element, opts.Depth)
			if opts.Element != "" && !elemMatched {
				continue
			}
			matchedAnyElement = true

			frameClass := buildFrameClass(fv.file.Kind, scr, theme.Tokens)
			classSamples := collectTargetClasses(scr, l.els, frameClass)
			varRefs := referencedVariables(classSamples, vars)
			varEntries := resolveContextVariables(varRefs, vars, activeModes, themeName, codeMap)
			locRefs := collectTargetLocaleKeys(scr, l.els)
			locEntries := resolveContextLocales(locRefs, pics, lang)
			for k, v := range locEntries {
				resp.Locales[k] = v
			}

			assetEntries := collectTargetAssets(t, root, l.els, parts, pics)
			var svgEntries []designContextSVG
			if opts.ResolveTokens {
				darkMode := slices.Contains(activeModes, "dark") || (themeName == "dark" && !slices.Contains(activeModes, "light"))
				var baseTheme *core.Theme
				if vars != nil {
					baseTheme = themeOf(vars, activeModes)
				}
				svgEntries = collectTargetSVGsResolved(l.els, func(raw string) string {
					return svgResolveVars(raw, vars, activeModes, darkMode, baseTheme)
				})
			} else {
				svgEntries = collectTargetSVGs(l.els)
			}
			noteEntries := collectFileNotes(fv.file, meta.screenIdx)

			var targetProbs []string
			if laid {
				targetProbs = layoutProblems(l, widths)
				resp.Problems = append(resp.Problems, targetProbs...)
			}
			if targetProbs == nil {
				targetProbs = []string{}
			}

			var tMap *designContextTargetCodeMap
			if codeMap != nil {
				tm := &designContextTargetCodeMap{
					Screens:    map[string]map[string]flowfile.SymbolMap{},
					Components: map[string]map[string]flowfile.SymbolMap{},
					Variables:  map[string]map[string]string{},
				}
				hasTMap := false
				if sm := codeMap.ForScreen(nameOf(fv.path)); len(sm) > 0 {
					tm.Screens[nameOf(fv.path)] = sm
					hasTMap = true
				}
				if scr.ID != "" {
					key := nameOf(fv.path) + "#" + scr.ID
					if sm := codeMap.ForScreen(key); len(sm) > 0 {
						tm.Screens[key] = sm
						hasTMap = true
					}
				}
				if l.component != "" {
					if cm := codeMap.ForComponent(l.component); len(cm) > 0 {
						tm.Components[l.component] = cm
						fileMap.Components[l.component] = cm
						hasTMap, hasFileMap = true, true
					}
				}
				for _, p := range l.els {
					if p.el.Kind == "use" {
						if cm := codeMap.ForComponent(p.el.Text); len(cm) > 0 {
							tm.Components[p.el.Text] = cm
							fileMap.Components[p.el.Text] = cm
							hasTMap, hasFileMap = true, true
						}
					}
				}
				for _, vName := range varRefs {
					if vm := codeMap.ForVariable(vName); len(vm) > 0 {
						tm.Variables[vName] = vm
						fileMap.Variables[vName] = vm
						hasTMap, hasFileMap = true, true
					}
				}
				if hasTMap {
					tMap = tm
				}
			}

			device := scr.Device
			if fv.file.Kind == flowfile.Design && device == "" {
				device = "phone"
			}
			resp.Targets = append(resp.Targets, designContextTarget{
				Name:       l.name,
				Design:     scr.ID,
				Variant:    l.variant,
				Device:     device,
				Size:       contextSize{Width: roundPt(l.size.Width), Height: roundPt(l.size.Height)},
				FrameClass: frameClass,
				In:         scr.In,
				Mode:       strings.Join(activeModes, " "),
				Theme:      themeName,
				Lang:       lang,
				Elements:   els,
				Variables:  varEntries,
				Locales:    locEntries,
				Assets:     assetEntries,
				SVGs:       svgEntries,
				Notes:      noteEntries,
				Problems:   targetProbs,
				CodeMap:    tMap,
			})
		}

		if opts.Element != "" && !matchedAnyElement {
			done(fmt.Sprintf("error: %s has no element %s", fv.path, opts.Element), true)
			return
		}
		if hasFileMap {
			resp.CodeMap = fileMap
		}
		resp.TargetCount = len(resp.Targets)
		text, failed := marshalJSON(resp)
		done(text, failed)
	})
}

func filterTargetsWithMeta(f flowfile.File, all []layoutTarget, designID, variant string) ([]layoutTarget, []targetMeta) {
	var targets []layoutTarget
	var metas []targetMeta
	for i, t := range all {
		meta := targetMeta{}
		if f.Kind == flowfile.Component {
			if t.variant != variant {
				continue
			}
			if len(f.Screens) > 0 {
				meta.screen = f.Screens[0]
			}
		} else {
			if designID != "" && !strings.HasSuffix(t.name, "#"+designID) && !(designID == f.Screens[0].ID && !f.Several()) {
				continue
			}
			if i < len(f.Screens) {
				meta.screenIdx = i
				meta.screen = f.Screens[i]
			}
		}
		targets = append(targets, t)
		metas = append(metas, meta)
	}
	return targets, metas
}

func staticLaidOutTargets(targets []layoutTarget, metas []targetMeta, parts components) []laidOut {
	out := make([]laidOut, len(targets))
	for i, t := range targets {
		lo := laidOut{layoutTarget: t}
		var ui []flowfile.Element
		if t.under != screenPrefix(0) && i < len(metas) {
			ui = metas[i].screen.UI
			w, h := metas[i].screen.Width, metas[i].screen.Height
			if w == 0 || h == 0 {
				dw, dh := flowfile.DeviceSize(metas[i].screen.Device)
				if w == 0 {
					w = dw
				}
				if h == 0 {
					h = dh
				}
			}
			lo.size = core.Size{Width: core.Points(w), Height: core.Points(h)}
		} else if len(t.file.Screens) > 0 {
			ui = t.file.Screens[0].UI
			w, h := t.file.Size(0)
			lo.size = core.Size{Width: core.Points(w), Height: core.Points(h)}
		}
		var walkEls func(els []flowfile.Element, prefix string, parentPath []int, holder, depth int, using []string)
		walkEls = func(els []flowfile.Element, prefix string, parentPath []int, holder, depth int, using []string) {
			for idx, el := range els {
				p := append(slices.Clone(parentPath), idx)
				rel := prefix + flowfile.FormatPath(p)
				lo.els = append(lo.els, placed{key: rel, path: rel, el: el, parent: holder, depth: depth})
				cur := len(lo.els) - 1
				if el.Kind == "use" {
					if part, ok := parts[el.Text]; ok && !slices.Contains(using, el.Text) {
						inst := flowfile.Instance(el, part)
						walkEls(inst, rel+":", nil, cur, depth+1, append(slices.Clone(using), el.Text))
					}
				}
				if len(el.Children) > 0 && el.Kind != "use" {
					walkEls(el.Children, prefix, p, cur, depth+1, using)
				}
			}
		}
		var initUsing []string
		if t.component != "" {
			initUsing = []string{t.component}
		}
		walkEls(ui, "", nil, -1, 0, initUsing)
		out[i] = lo
	}
	return out
}

func componentWidthsOf(files []fileView, out []laidOut) map[string]core.Points {
	widths := map[string]core.Points{}
	for _, f := range files {
		if f.file.Kind != flowfile.Component || len(f.file.Screens) == 0 {
			continue
		}
		if name, ok := flowfile.ComponentName(f.path); ok {
			if w, _ := f.file.Size(0); w != 0 {
				widths[name] = core.Points(w)
			}
		}
	}
	for _, l := range out {
		if w, _ := l.file.Size(0); l.component != "" && l.variant == "" && w != 0 {
			widths[l.component] = core.Points(w)
		}
	}
	return widths
}

func resolveTargetModeAndTheme(vars *flowfile.Variables, screenMode, optMode, optTheme string, defaultApp core.Appearance) ([]string, string) {
	combined := strings.TrimSpace(screenMode + " " + optMode)
	active := vars.WithModes(vars.Defaults(), combined)
	themeName := "light"
	if defaultApp == core.AppearanceDark {
		themeName = "dark"
	}
	for _, w := range strings.Fields(combined) {
		switch w {
		case "light", "dark":
			themeName = w
		}
	}
	if optTheme == "light" || optTheme == "dark" {
		themeName = optTheme
	}
	active = slices.DeleteFunc(active, func(m string) bool { return m == "light" || m == "dark" })
	return active, themeName
}

func buildFrameClass(kind flowfile.Kind, s flowfile.Screen, tokens map[string]string) string {
	var frame string
	if kind == flowfile.Component {
		layers := s.Layers()
		for i := range layers {
			layers[i] = withTokens(layers[i], tokens)
		}
		return strings.Join(layers, " > ")
	}
	frame = "border border-border bg-background text-foreground rounded-[44px]"
	switch s.Device {
	case "tablet":
		frame = "border border-border bg-background text-foreground rounded-[28px]"
	case "desktop":
		frame = "border border-border bg-background text-foreground rounded-[12px]"
	}
	if class := withTokens(s.Class, tokens); class != "" {
		frame += " " + class
	}
	return frame
}

func buildContextElements(l laidOut, laid bool, vars *flowfile.Variables, baseModes []string, parts components, pics assets, lang string, codeMap *flowfile.CodeMap, elementFilter string, depthLimit int) ([]designContextElement, bool) {
	rootIdx := -1
	if elementFilter != "" {
		rootIdx = slices.IndexFunc(l.els, func(p placed) bool { return p.path == elementFilter })
		if rootIdx < 0 {
			return nil, false
		}
	}
	level := func(i int) int {
		if rootIdx < 0 {
			return l.els[i].depth
		}
		n := 0
		for ; i != rootIdx; i = l.els[i].parent {
			if i < 0 {
				return -1
			}
			n++
		}
		return n
	}
	more := map[int]int{}
	for i := range l.els {
		n := level(i)
		if n < 0 || depthLimit < 0 || n <= depthLimit {
			continue
		}
		at := i
		for level(at) > depthLimit {
			at = l.els[at].parent
		}
		more[at]++
	}
	tokensByIdx := make([]map[string]string, len(l.els))
	modesByIdx := make([][]string, len(l.els))
	for i, p := range l.els {
		parentModes := baseModes
		if p.parent >= 0 && p.parent < len(modesByIdx) && modesByIdx[p.parent] != nil {
			parentModes = modesByIdx[p.parent]
		}
		m := parentModes
		if mw := p.el.Attr("mode"); mw != "" {
			m = vars.WithModes(parentModes, mw)
		}
		modesByIdx[i] = m
		if vars != nil {
			tokensByIdx[i] = themeOf(vars, m).Tokens
		}
	}
	baseDepth := 0
	if rootIdx >= 0 {
		baseDepth = l.els[rootIdx].depth
	}
	out := []designContextElement{}
	for i, p := range l.els {
		n := level(i)
		if n < 0 || depthLimit >= 0 && n > depthLimit {
			continue
		}
		parentPath := ""
		if p.parent >= 0 && p.parent < len(l.els) {
			parentPath = l.els[p.parent].path
		}
		class := p.el.Attr("class")
		resolved := class
		if vars != nil && strings.Contains(class, "(--") {
			resolved = withTokens(class, tokensByIdx[i])
		}
		ce := designContextElement{
			Path:           p.path,
			Parent:         parentPath,
			Depth:          p.depth - baseDepth,
			Kind:           p.el.Kind,
			Text:           p.el.Text,
			Key:            p.el.Attr("key"),
			Class:          class,
			ResolvedClass:  resolved,
			Note:           p.el.Attr("note"),
			HiddenChildren: more[i],
		}
		if len(p.el.Attrs) > 0 {
			ce.Attrs = maps.Clone(p.el.Attrs)
		}
		if ce.Key != "" {
			ce.LocalizedText = pics.say(lang, ce.Key, p.el.Text)
		}
		if p.el.Kind == "rich" {
			ce.Text = p.el.RichText(nil)
			elSpans := p.el.Spans()
			if len(elSpans) > 0 {
				hasKey := false
				spans := make([]contextSpan, 0, len(elSpans))
				for _, sp := range elSpans {
					sc := sp.Attr("class")
					sres := sc
					if vars != nil && strings.Contains(sc, "(--") {
						sres = withTokens(sc, tokensByIdx[i])
					}
					cs := contextSpan{
						Text:          sp.Text,
						Key:           sp.Attr("key"),
						Class:         sc,
						ResolvedClass: sres,
						Note:          sp.Attr("note"),
					}
					if cs.Key != "" {
						hasKey = true
						cs.LocalizedText = pics.say(lang, cs.Key, sp.Text)
					}
					if t, ok := sp.Tap(); ok {
						cs.Tap = &contextTap{Action: t.Action, Target: t.Target, Raw: t.String()}
					}
					spans = append(spans, cs)
				}
				ce.Spans = spans
				if hasKey {
					ce.LocalizedText = p.el.RichText(func(k, fb string) string { return pics.say(lang, k, fb) })
				}
			}
		}
		if tap, ok := p.el.Tap(); ok {
			ce.Tap = &contextTap{Action: tap.Action, Target: tap.Target, Raw: tap.String()}
		}
		if laid {
			ce.Bounds = &contextBounds{
				X:      roundPt(p.bounds.Origin.X),
				Y:      roundPt(p.bounds.Origin.Y),
				Width:  roundPt(p.bounds.Size.Width),
				Height: roundPt(p.bounds.Size.Height),
			}
		}
		if p.el.Kind == "use" {
			slotNames := []string{}
			if part, ok := parts[p.el.Text]; ok {
				slotNames = nonNilStrings(flowfile.Slots(part.UI))
			}
			fillNames := []string{}
			for _, kid := range p.el.Children {
				if kid.Kind == "fill" {
					fillNames = append(fillNames, kid.Text)
				}
			}
			ce.Component = &contextComponent{
				Name:    p.el.Text,
				Path:    flowfile.PartPath(p.el.Text, parts.find),
				Variant: p.el.Attr("variant"),
				State:   p.el.Attr("state"),
				Slots:   slotNames,
				Fills:   fillNames,
				CodeMap: codeMap.ForComponent(p.el.Text),
			}
		}
		out = append(out, ce)
	}
	return out, true
}

func collectTargetClasses(scr flowfile.Screen, els []placed, frameClass string) []string {
	out := []string{frameClass, scr.Class}
	out = append(out, scr.Layers()...)
	for _, p := range els {
		if c := p.el.Attr("class"); c != "" {
			out = append(out, c)
		}
	}
	for _, v := range scr.Variants {
		for k, val := range v.Attrs {
			if k == "class" || strings.HasSuffix(k, ".class") {
				out = append(out, val)
			}
		}
	}
	return out
}

var varColorPrefixes = []string{
	"border-t-", "border-b-", "border-l-", "border-r-", "border-x-", "border-y-",
	"ring-offset-", "placeholder-", "decoration-", "outline-", "divide-",
	"stroke-", "shadow-", "accent-", "border-", "caret-", "fill-", "from-",
	"ring-", "text-", "via-", "bg-", "to-",
}

func referencedVariables(classes []string, vars *flowfile.Variables) []string {
	if vars == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		if name != "" && vars.Has(name) && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, list := range classes {
		for _, raw := range strings.Fields(list) {
			for s := raw; ; {
				at := strings.Index(s, "(--")
				if at < 0 {
					break
				}
				end := strings.IndexByte(s[at:], ')')
				if end < 0 {
					break
				}
				add(s[at+3 : at+end])
				s = s[at+end+1:]
			}
			utility := stripClassVariants(raw)
			base, _, _ := strings.Cut(utility, "/")
			for _, prefix := range varColorPrefixes {
				if rest, ok := strings.CutPrefix(base, prefix); ok {
					add(rest)
					break
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func stripClassVariants(class string) string {
	_, u := splitClassVariantTokens(class)
	return strings.Trim(u, "!")
}

func valueKindLabel(k flowfile.ValueKind) string {
	switch k {
	case flowfile.ColorValue:
		return "color"
	case flowfile.LengthValue:
		return "length"
	case flowfile.NumberValue:
		return "number"
	default:
		return "string"
	}
}

func resolveContextVariables(names []string, vars *flowfile.Variables, activeModes []string, themeName string, codeMap *flowfile.CodeMap) []designContextVariable {
	out := []designContextVariable{}
	if vars == nil || len(names) == 0 {
		return out
	}
	fullModes := append(slices.Clone(activeModes), themeName)
	res := vars.Resolve(fullModes, themeColors(core.DefaultTheme(), themeName == "dark"))
	for _, name := range names {
		entry := designContextVariable{
			Name:    name,
			Group:   vars.Group(name),
			CodeMap: codeMap.ForVariable(name),
		}
		if v, ok := res.Values[name]; ok {
			entry.Kind = valueKindLabel(v.Kind)
			entry.Value = v.String()
		}
		if src, ok := vars.Source(name, fullModes); ok {
			entry.Source = src
		}
		if prob, ok := res.Problems[name]; ok {
			entry.Problem = prob
		}
		out = append(out, entry)
	}
	return out
}

func collectTargetLocaleKeys(scr flowfile.Screen, els []placed) []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range screenKeys(scr) {
		add(k)
	}
	for _, p := range els {
		if !flowfile.IsControlKind(p.el.Kind) {
			add(p.el.Attr("key"))
		}
		if p.el.Kind == "use" {
			for _, o := range p.el.Overrides() {
				if o.Attr == "key" {
					add(o.Value)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func resolveContextLocales(keys []string, pics assets, lang string) map[string]contextLocale {
	out := map[string]contextLocale{}
	langs := pics.languages()
	for _, key := range keys {
		cats := map[string]string{}
		for _, l := range langs {
			if msg, ok := pics.messages(l)[key]; ok {
				cats[l] = msg
			}
		}
		val := ""
		if len(cats) > 0 || lang != "" {
			if resolved := pics.say(lang, key, ""); resolved != key {
				val = resolved
			}
		}
		out[key] = contextLocale{Value: val, Catalogs: cats}
	}
	return out
}

func collectTargetAssets(t tree, root string, els []placed, parts components, pics assets) []designContextAsset {
	out := []designContextAsset{}
	raw := make([]flowfile.Element, len(els))
	for i, p := range els {
		raw[i] = p.el
	}
	seen := map[string]bool{}
	add := func(src string) {
		p, ok := flowfile.AssetPath(src)
		if !ok || seen[p] {
			return
		}
		kind := assetKindOf(p)
		if kind == "" {
			return
		}
		a, exists := pics[p]
		if !exists {
			return
		}
		seen[p] = true
		entry := designContextAsset{
			Kind:    kind,
			Path:    p,
			AbsPath: t.assetDiskPath(root, p, a),
		}
		if kind == "image" && a.present() {
			entry.Width, entry.Height = a.dimensions()
		}
		out = append(out, entry)
	}
	for _, s := range flowfile.Images(raw) {
		add(s)
	}
	for _, s := range flowfile.Videos(raw) {
		add(s)
	}
	for _, s := range flowfile.Models(raw) {
		add(s)
	}
	for _, s := range flowfile.ModelAnims(raw) {
		add(s)
	}
	for _, s := range flowfile.DataFiles(raw) {
		add(s)
	}
	// Include fonts referenced via project assets/fonts/.
	for _, rel := range slices.Sorted(maps.Keys(pics)) {
		if flowfile.IsFont(rel) && !seen[rel] {
			seen[rel] = true
			out = append(out, designContextAsset{
				Kind:    "font",
				Path:    rel,
				AbsPath: t.assetDiskPath(root, rel, pics[rel]),
			})
		}
	}
	return out
}

func collectTargetSVGs(els []placed) []designContextSVG {
	return collectTargetSVGsResolved(els, nil)
}

func collectTargetSVGsResolved(els []placed, resolve func(string) string) []designContextSVG {
	out := []designContextSVG{}
	for _, p := range els {
		if p.el.Kind == "svg" {
			text := p.el.Text
			if resolve != nil {
				text = resolve(text)
			}
			out = append(out, designContextSVG{Element: p.path, SVG: text})
		}
	}
	return out
}

func collectFileNotes(f flowfile.File, screenFilter int) []designContextNote {
	out := []designContextNote{}
	for _, n := range f.Notes() {
		if screenFilter >= 0 && n.Screen != screenFilter {
			continue
		}
		out = append(out, designContextNote{Screen: n.Screen, Path: n.Path, Text: n.Text})
	}
	for _, n := range f.UseNotes() {
		if screenFilter >= 0 && n.Screen != screenFilter {
			continue
		}
		out = append(out, designContextNote{Screen: n.Screen, Path: n.Path, Name: n.Name, Text: n.Text})
	}
	return out
}

func splitProblemLines(text string) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "- ")
		out = append(out, line)
	}
	return out
}

// variablesJSON resolves variables.yaml across the requested modes (plus
// defaults) for light and dark, or filtered to theme when "light" or "dark".
// It runs on the UI goroutine.
func (e *Editor) variablesJSON(modes, theme string) (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	if theme != "" && theme != "light" && theme != "dark" {
		return "error: theme must be light or dark", true
	}
	_, _, _, pics := e.readFolder(dir)
	a, ok := pics[flowfile.VariablesFile]
	if !ok {
		return marshalJSON(variablesResponse{
			Exists:      false,
			Axes:        []flowfile.Axis{},
			Defaults:    []string{},
			ActiveModes: []string{},
			Theme:       theme,
			Variables:   []variableSummary{},
		})
	}
	if a.err != "" {
		return "error: " + flowfile.VariablesFile + ": " + a.err, true
	}
	vars := a.vars
	axes := vars.Axes
	if axes == nil {
		axes = []flowfile.Axis{}
	}
	defaults := nonNilStrings(vars.Defaults())
	active := vars.WithModes(vars.Defaults(), modes)
	active = slices.DeleteFunc(active, func(m string) bool { return m == "light" || m == "dark" })
	if active == nil {
		active = []string{}
	}
	base := core.DefaultTheme()
	wantLight := theme == "" || theme == "light"
	wantDark := theme == "" || theme == "dark"
	var lightRes, darkRes flowfile.Resolved
	var lightModes, darkModes []string
	if wantLight {
		lightModes = append(slices.Clone(active), "light")
		lightRes = vars.Resolve(lightModes, themeColors(base, false))
	}
	if wantDark {
		darkModes = append(slices.Clone(active), "dark")
		darkRes = vars.Resolve(darkModes, themeColors(base, true))
	}
	out := make([]variableSummary, 0, len(vars.Names))
	for _, name := range vars.Names {
		s := variableSummary{Name: name, Group: vars.Group(name)}
		if wantLight {
			if v, ok := lightRes.Values[name]; ok {
				s.Kind = valueKindLabel(v.Kind)
				s.Light = v.String()
			}
			if src, ok := vars.Source(name, lightModes); ok {
				s.LightSource = src
			}
			s.ProblemLight = lightRes.Problems[name]
		}
		if wantDark {
			if v, ok := darkRes.Values[name]; ok {
				if s.Kind == "" {
					s.Kind = valueKindLabel(v.Kind)
				}
				s.Dark = v.String()
			}
			if src, ok := vars.Source(name, darkModes); ok {
				s.DarkSource = src
			}
			s.ProblemDark = darkRes.Problems[name]
		}
		out = append(out, s)
	}
	return marshalJSON(variablesResponse{
		Exists:      true,
		Axes:        axes,
		Defaults:    defaults,
		ActiveModes: active,
		Theme:       theme,
		Variables:   out,
	})
}

// localesJSON returns merged locale catalogs, optionally filtered by language
// and key prefix. It runs on the UI goroutine.
func (e *Editor) localesJSON(lang, prefix string) (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	_, _, _, pics := e.readFolder(dir)
	langs := nonNilStrings(pics.languages())
	if lang != "" && !slices.Contains(langs, lang) {
		return fmt.Sprintf("error: no locale catalog for %q", lang), true
	}
	selected := langs
	if lang != "" {
		selected = []string{lang}
	}
	catalogs := map[string]map[string]string{}
	counts := map[string]int{}
	for _, l := range selected {
		msgs := pics.messages(l)
		filtered := map[string]string{}
		for k, v := range msgs {
			if prefix == "" || strings.HasPrefix(k, prefix) {
				filtered[k] = v
			}
		}
		catalogs[l] = filtered
		counts[l] = len(filtered)
	}
	return marshalJSON(localesResponse{
		Languages: langs,
		Lang:      lang,
		Prefix:    prefix,
		Catalogs:  catalogs,
		Counts:    counts,
		Problems:  nonNilStrings(localeProblems(pics)),
	})
}

func filterMotionTargets(targets map[string]any, target string) map[string]any {
	if target == "" {
		return targets
	}
	return map[string]any{target: targets[target]}
}

// motionJSON returns the project's motion.yaml and target exports, or the
// default GestureGuide presets when motion.yaml is absent. It runs on the UI
// goroutine.
func (e *Editor) motionJSON(target string) (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	switch target {
	case "", "nsgo", "swiftui", "compose", "css":
	default:
		return "error: target must be nsgo, swiftui, compose or css", true
	}
	t := e.treeFor(dir)
	root := t.projectRoot(dir, e.project.GetUntracked())
	absPath, ok := t.findProjectFile(root, flowfile.MotionFile)
	if !ok {
		presets := flowfile.DefaultMotionPresets()
		return marshalJSON(motionResponse{
			Exists:  false,
			Presets: presets,
			Targets: filterMotionTargets(presets.ExportTargets(), target),
		})
	}
	rel := e.relTo(root, absPath)
	data, err := t.readFile(absPath)
	if err != nil {
		return fmt.Sprintf("error: %s: %s", rel, err.Error()), true
	}
	m, err := flowfile.ParseMotion(data)
	if err != nil {
		return fmt.Sprintf("error: %s: %s", rel, err.Error()), true
	}
	return marshalJSON(motionResponse{
		Exists:  true,
		Path:    rel,
		Motion:  m,
		Targets: filterMotionTargets(m.ExportTargets(), target),
	})
}

// flowJSON returns structured JSON for a flow chart Scenra file, optionally
// filtered to one flow ID. It runs on the UI goroutine.
func (e *Editor) flowJSON(path, id string) (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	_, files, _, _ := e.readFolder(dir)
	fv, ok := findFileView(files, path)
	if !ok {
		return fmt.Sprintf("error: there is no Scenra file %s in the open folder", path), true
	}
	if fv.file.Kind == "" {
		return fmt.Sprintf("error: %s does not parse: %s", fv.path, fv.broken), true
	}
	if fv.file.Kind != flowfile.Chart {
		return fmt.Sprintf("error: %s is not a flow chart", fv.path), true
	}
	flows := []flowEntry{}
	for _, fl := range fv.file.Flows {
		if id != "" && fl.ID != id {
			continue
		}
		dirName := string(fl.Direction)
		if dirName == "" {
			dirName = string(flowfile.Down)
		}
		nodes := fl.Nodes
		if nodes == nil {
			nodes = []flowfile.Node{}
		}
		edges := fl.Edges
		if edges == nil {
			edges = []flowfile.Edge{}
		}
		flows = append(flows, flowEntry{
			ID:        fl.ID,
			Name:      fl.Name,
			Key:       fl.Key,
			Direction: dirName,
			Nodes:     nodes,
			Edges:     edges,
		})
	}
	if id != "" && len(flows) == 0 {
		return fmt.Sprintf("error: %s has no flow %q", fv.path, id), true
	}
	return marshalJSON(flowResponse{Path: fv.path, Flows: flows})
}

func normalizeAssetKinds(kinds []string) (map[string]bool, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	out := map[string]bool{}
	for _, raw := range kinds {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "image", "images":
			out["image"] = true
		case "font", "fonts":
			out["font"] = true
		case "video", "videos":
			out["video"] = true
		case "model", "models":
			out["model"] = true
		case "cutscene", "cutscenes":
			out["cutscene"] = true
		case "svg", "svgs":
			out["svg"] = true
		case "data":
			out["data"] = true
		default:
			return nil, fmt.Errorf("unknown asset kind %q", raw)
		}
	}
	return out, nil
}

func collectReferencedAssetPaths(f flowfile.File, parts components) map[string]bool {
	out := map[string]bool{}
	seenParts := map[string]bool{}
	var walkEls func(els []flowfile.Element)
	add := func(src string) {
		if p, ok := flowfile.AssetPath(src); ok {
			out[p] = true
		}
	}
	addAttrs := func(attrs map[string]string) {
		for k, v := range attrs {
			if k == "src" || k == "poster" || k == "anim" ||
				strings.HasSuffix(k, ".src") || strings.HasSuffix(k, ".poster") || strings.HasSuffix(k, ".anim") {
				add(v)
			}
		}
	}
	walkEls = func(els []flowfile.Element) {
		for _, el := range els {
			addAttrs(el.Attrs)
			if el.Kind == "use" && !seenParts[el.Text] {
				seenParts[el.Text] = true
				if part, ok := parts[el.Text]; ok {
					walkEls(part.UI)
					for _, v := range part.Variants {
						addAttrs(v.Attrs)
					}
				}
			}
			walkEls(el.Children)
		}
	}
	for _, s := range f.Screens {
		walkEls(s.UI)
		for _, v := range s.Variants {
			addAttrs(v.Attrs)
		}
	}
	return out
}

func safeDestPath(destReal, rel string) (string, error) {
	local := filepath.FromSlash(rel)
	if filepath.IsAbs(rel) || !filepath.IsLocal(local) {
		return "", fmt.Errorf("asset path %q escapes destination", rel)
	}
	cur := destReal
	for _, seg := range strings.Split(filepath.Clean(local), string(filepath.Separator)) {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("destination path %q passes through a symlink", rel)
		}
	}
	if !within(destReal, realPath(cur)) {
		return "", fmt.Errorf("asset path %q escapes destination", rel)
	}
	return cur, nil
}

func writeAtomicBytes(dest string, data []byte) (string, int64, error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".scenra-export-*")
	if err != nil {
		return "", 0, err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", 0, err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", 0, err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		cleanup()
		return "", 0, err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), int64(len(data)), nil
}

func copyAtomicFile(srcPath, dest string) (string, int64, error) {
	in, err := os.Open(srcPath)
	if err != nil {
		return "", 0, err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".scenra-export-*")
	if err != nil {
		return "", 0, err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), in)
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", 0, err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		cleanup()
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// exportAssetsJSON copies matching project assets (and optional inline SVGs)
// into destDir with atomic writes and returns a SHA-256 manifest. It runs on
// the UI goroutine.
func (e *Editor) exportAssetsJSON(destDir string, kinds, files []string, includeSVG bool) (string, bool) {
	return e.exportAssetsWithOptions(destDir, kinds, files, includeSVG, false, "")
}

func (e *Editor) exportAssetsWithOptions(destDir string, kinds, files []string, includeSVG, resolveTokens bool, themeMode string) (string, bool) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "error: no folder is open in Scenra", true
	}
	if strings.TrimSpace(destDir) == "" {
		return "error: destDir is required", true
	}
	kindSet, err := normalizeAssetKinds(kinds)
	if err != nil {
		return "error: " + err.Error(), true
	}
	root, allFiles, parts, pics := e.readFolder(dir)
	t := e.treeFor(dir)

	destAbs := destDir
	if !filepath.IsAbs(destAbs) {
		rootReal := realPath(root)
		destAbs, err = safeDestPath(rootReal, filepath.ToSlash(destDir))
		if err != nil {
			return "error: " + err.Error(), true
		}
	}
	destAbs = filepath.Clean(destAbs)
	if info, err := os.Lstat(destAbs); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "error: destDir must not be a symlink", true
		}
		if !info.IsDir() {
			return "error: destDir is not a directory", true
		}
	} else if !os.IsNotExist(err) {
		return "error: " + err.Error(), true
	}
	if err := os.MkdirAll(destAbs, 0o755); err != nil {
		return "error: " + err.Error(), true
	}
	destReal := realPath(destAbs)

	var targetFiles []fileView
	var refAssets map[string]bool
	if len(files) > 0 {
		refAssets = map[string]bool{}
		for _, want := range files {
			fv, ok := findFileView(allFiles, want)
			if !ok {
				return fmt.Sprintf("error: there is no Scenra file %s in the open folder", want), true
			}
			targetFiles = append(targetFiles, fv)
			for p := range collectReferencedAssetPaths(fv.file, parts) {
				refAssets[p] = true
			}
		}
	} else {
		targetFiles = slices.Clone(allFiles)
		slices.SortFunc(targetFiles, func(a, b fileView) int {
			return strings.Compare(a.path, b.path)
		})
	}

	exported := []exportedAsset{}
	for _, rel := range slices.Sorted(maps.Keys(pics)) {
		kind := assetKindOf(rel)
		if kind == "" {
			continue
		}
		if kindSet != nil && !kindSet[kind] {
			continue
		}
		if refAssets != nil && !refAssets[rel] {
			if !(kind == "font" && kindSet != nil && kindSet["font"]) {
				continue
			}
		}
		a := pics[rel]
		if kind == "image" && !a.present() {
			continue
		}
		outAbs, err := safeDestPath(destReal, rel)
		if err != nil {
			return "error: " + err.Error(), true
		}
		var sum string
		var size int64
		if resolveTokens && flowfile.IsSVGAsset(rel) {
			var raw []byte
			if srcPath := t.assetDiskPath(root, rel, a); srcPath != "" {
				raw, err = os.ReadFile(srcPath)
			} else if len(a.data) > 0 || a.blob != nil {
				raw = a.bytes()
			} else if t.files != nil {
				raw, err = t.readFile(t.joinRel(root, rel))
			}
			if err == nil {
				vars := pics.variables()
				modes := vars.Defaults()
				if themeMode != "" {
					modes = vars.WithModes(modes, themeMode)
				}
				dark := slices.Contains(modes, "dark") || (e.DesignTheme() == core.AppearanceDark && !slices.Contains(modes, "light"))
				var baseTheme *core.Theme
				if vars != nil {
					baseTheme = themeOf(vars, modes)
				}
				resolved := []byte(svgResolveVars(string(raw), vars, modes, dark, baseTheme))
				sum, size, err = writeAtomicBytes(outAbs, resolved)
			}
		} else if srcPath := t.assetDiskPath(root, rel, a); srcPath != "" {
			sum, size, err = copyAtomicFile(srcPath, outAbs)
		} else {
			var data []byte
			if len(a.data) > 0 || a.blob != nil {
				data = a.bytes()
			} else if a.files != nil && a.file != "" {
				data, err = fs.ReadFile(a.files, a.file)
			} else if t.files != nil {
				data, err = t.readFile(t.joinRel(root, rel))
			}
			if err == nil {
				sum, size, err = writeAtomicBytes(outAbs, data)
			}
		}
		if err != nil {
			return fmt.Sprintf("error: export %s: %s", rel, err.Error()), true
		}
		entry := exportedAsset{
			Kind:    kind,
			Source:  rel,
			Path:    outAbs,
			RelPath: rel,
			SHA256:  sum,
			Bytes:   size,
		}
		if kind == "image" {
			entry.Width, entry.Height = a.dimensions()
		}
		exported = append(exported, entry)
	}

	if includeSVG {
		for _, fv := range targetFiles {
			if fv.file.Kind == "" || fv.file.Kind == flowfile.Chart {
				continue
			}
			for si, s := range fv.file.Screens {
				stem := exportFileStem(fv.path, fv.file, si, "")
				var walkSVG func(els []flowfile.Element, parent []int) (string, bool)
				walkSVG = func(els []flowfile.Element, parent []int) (string, bool) {
					for i, el := range els {
						p := append(slices.Clone(parent), i)
						elPath := flowfile.FormatPath(p)
						if el.Kind == "svg" {
							relOut := pathpkg.Join("svg", sanitizeExportName(stem+"-"+elPath)+".svg")
							outAbs, err := safeDestPath(destReal, relOut)
							if err != nil {
								return "error: " + err.Error(), true
							}
							svgText := el.Text
							if resolveTokens {
								vars := pics.variables()
								modes := vars.WithModes(vars.Defaults(), s.Mode)
								if themeMode != "" {
									modes = vars.WithModes(modes, themeMode)
								}
								dark := slices.Contains(modes, "dark") || (e.DesignTheme() == core.AppearanceDark && !slices.Contains(modes, "light"))
								var baseTheme *core.Theme
								if vars != nil {
									baseTheme = themeOf(vars, modes)
								}
								svgText = svgResolveVars(svgText, vars, modes, dark, baseTheme)
							}
							sum, size, err := writeAtomicBytes(outAbs, []byte(svgText))
							if err != nil {
								return fmt.Sprintf("error: export svg %s:%s: %s", fv.path, elPath, err.Error()), true
							}
							exported = append(exported, exportedAsset{
								Kind:    "svg",
								Source:  fv.path + ":" + elPath,
								Path:    outAbs,
								RelPath: relOut,
								SHA256:  sum,
								Bytes:   size,
							})
						}
						if msg, failed := walkSVG(el.Children, p); failed {
							return msg, true
						}
					}
					return "", false
				}
				if msg, failed := walkSVG(s.UI, nil); failed {
					return msg, true
				}
			}
		}
	}

	return marshalJSON(exportAssetsResponse{
		DestDir:  destReal,
		Exported: exported,
		Count:    len(exported),
	})
}
