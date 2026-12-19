package scenraview

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// usedModel is a 3D model source file referenced by one or more Scenra files of a project, with an optional cutscene animation attached to it.
type usedModel struct {
	rel     string
	abs     string
	animRel string
	animAbs string
}

// usedModels returns the unique existing local-disk 3D model files (and any model+cutscene pairs) referenced by files matching keep, in the order first written.
func usedModels(files []fileView, pics assets, keep func(fileView) bool) []usedModel {
	var out []usedModel
	seen := map[string]bool{}
	add := func(src, anim string) {
		p, ok := flowfile.AssetPath(src)
		if !ok || !flowfile.IsModel(p) {
			return
		}
		a, there := pics[p]
		if !there || a.file == "" || a.files != nil {
			return
		}
		var animRel, animAbs string
		if anim != "" {
			if ap, aok := flowfile.AssetPath(anim); aok && flowfile.IsCutscene(ap) {
				if aa, athere := pics[ap]; athere && aa.file != "" && aa.files == nil {
					animRel, animAbs = ap, aa.file
				}
			}
		}
		key := a.file + "\x00" + animAbs
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, usedModel{rel: p, abs: a.file, animRel: animRel, animAbs: animAbs})
	}
	var walkEls func(els []flowfile.Element)
	walkEls = func(els []flowfile.Element) {
		for _, el := range els {
			if el.Kind == "model" {
				add(el.Attr("src"), el.Attr("anim"))
			}
			walkEls(el.Children)
		}
	}
	for _, f := range files {
		if !keep(f) {
			continue
		}
		for _, s := range f.file.Screens {
			walkEls(s.UI)
			for _, src := range flowfile.Models(s.UI) {
				add(src, "")
			}
		}
	}
	return out
}

// checkUsedModels runs ModelChecker (and ModelAnimChecker for cutscenes) on each model in used and formats any reported problems into a problems section, or "" when there are none or models does not implement ModelChecker.
func checkUsedModels(ctx context.Context, root string, models Models, used []usedModel) string {
	checker, ok := models.(ModelChecker)
	if !ok || len(used) == 0 {
		return ""
	}
	animChecker, hasAnimChecker := models.(ModelAnimChecker)
	var lines []string
	for _, u := range used {
		if ctx.Err() != nil {
			break
		}
		var probs []ModelProblem
		var err error
		if u.animAbs != "" && hasAnimChecker {
			probs, err = animChecker.CheckModelAnim(ctx, u.abs, u.animAbs)
		} else {
			probs, err = checker.CheckModel(ctx, u.abs)
		}
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			probs = []ModelProblem{{Severity: "error", File: u.abs, Message: err.Error()}}
		}
		for _, l := range formatModelProblems(root, u.rel, probs) {
			if !slices.Contains(lines, l) {
				lines = append(lines, l)
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Problems in the 3D models designs use:\n")
	for _, l := range lines {
		b.WriteString("- " + l + "\n")
	}
	return b.String()
}

// formatModelProblems formats probs into single-line bullets with relative file paths, line numbers, severity, message and fix.
func formatModelProblems(root, fallbackRel string, probs []ModelProblem) []string {
	var out []string
	for _, p := range probs {
		if p.Severity == "info" {
			continue
		}
		file := fallbackRel
		if p.File != "" {
			file = relModelPath(root, p.File)
		}
		loc := file
		if p.Line > 0 {
			loc = fmt.Sprintf("%s:%d", file, p.Line)
		}
		sev := p.Severity
		if sev == "" {
			sev = "error"
		}
		line := fmt.Sprintf("%s: %s: %s", loc, sev, p.Message)
		if p.Fix != "" {
			line += " (fix: " + p.Fix + ")"
		}
		out = append(out, line)
	}
	return out
}

// relModelPath expresses file relative to root with slashes when it lies inside root, or else as slashed path.
func relModelPath(root, file string) string {
	if root == "" {
		return filepath.ToSlash(file)
	}
	rRoot := realPath(root)
	rFile := realPath(file)
	if rel, err := filepath.Rel(rRoot, rFile); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	if rel, err := filepath.Rel(root, file); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(file)
}

// modelRequest is a validated get_model call ready to resolve against an editor.
type modelRequest struct {
	path     string
	animPath string
	opts     ModelRenderOptions
}

type rawModelArgs struct {
	Path        string             `json:"path"`
	Views       []string           `json:"views"`
	Azimuth     *float64           `json:"azimuth"`
	Elevation   *float64           `json:"elevation"`
	SceneCamera string             `json:"scene_camera"`
	Size        *int               `json:"size"`
	Shading     string             `json:"shading"`
	Lighting    string             `json:"lighting"`
	Sky         bool               `json:"sky"`
	Grid        bool               `json:"grid"`
	Floor       bool               `json:"floor"`
	Isolate     []string           `json:"isolate"`
	Hide        []string           `json:"hide"`
	Params      map[string]float64 `json:"params"`
	Seed        *int64             `json:"seed"`
	Anim        string             `json:"anim"`
	AnimTime    *float64           `json:"anim_time"`
}

func parseModelRequest(a rawModelArgs) (modelRequest, string) {
	if a.Path == "" {
		return modelRequest{}, "error: " + ToolModel + " takes the path of a 3D model file in assets/"
	}
	sceneCam := strings.TrimSpace(a.SceneCamera)
	if len(a.Views) > 0 && (a.Azimuth != nil || a.Elevation != nil) {
		return modelRequest{}, "error: pass either views or azimuth/elevation, not both"
	}
	if sceneCam != "" && (len(a.Views) > 0 || a.Azimuth != nil || a.Elevation != nil) {
		return modelRequest{}, "error: pass scene_camera without views or azimuth/elevation"
	}
	var list []ModelView
	switch {
	case sceneCam != "":
		// SceneCamera renders a single view from that named camera.
	case len(a.Views) > 0:
		for _, v := range a.Views {
			v = strings.ToLower(strings.TrimSpace(v))
			if !slices.Contains(AllModelViews, v) {
				return modelRequest{}, fmt.Sprintf("error: unknown view %q; use %s", v, strings.Join(AllModelViews, ", "))
			}
			list = append(list, ModelView{Name: v})
		}
	case a.Azimuth != nil || a.Elevation != nil:
		az := flowfile.DefaultCamera.Azimuth
		el := 0.0
		if a.Azimuth != nil {
			if math.IsNaN(*a.Azimuth) || math.IsInf(*a.Azimuth, 0) || math.Abs(*a.Azimuth) > 360 {
				return modelRequest{}, "error: azimuth must be between -360 and 360 degrees"
			}
			az = *a.Azimuth
		}
		if a.Elevation != nil {
			if math.IsNaN(*a.Elevation) || math.IsInf(*a.Elevation, 0) || math.Abs(*a.Elevation) > flowfile.MaxElevation {
				return modelRequest{}, fmt.Sprintf("error: elevation must be between -%d and %d degrees", flowfile.MaxElevation, flowfile.MaxElevation)
			}
			el = *a.Elevation
		}
		list = []ModelView{{Camera: flowfile.Camera{Azimuth: az, Elevation: el}}}
	default:
		for _, v := range StandardModelViews {
			list = append(list, ModelView{Name: v})
		}
	}
	sz := 0
	if a.Size != nil {
		if *a.Size < 128 || *a.Size > 1024 {
			return modelRequest{}, "error: size must be between 128 and 1024 pixels"
		}
		sz = *a.Size
	}
	shading := strings.ToLower(strings.TrimSpace(a.Shading))
	if shading != "" && !slices.Contains(AllModelRenderShadings, shading) {
		return modelRequest{}, fmt.Sprintf("error: unknown shading %q; use %s", a.Shading, strings.Join(AllModelRenderShadings, ", "))
	}
	if shading == "lit" {
		shading = ""
	}
	lighting := strings.ToLower(strings.TrimSpace(a.Lighting))
	if lighting != "" && !slices.Contains(flowfile.ModelLightings, lighting) {
		return modelRequest{}, fmt.Sprintf("error: unknown lighting %q; use %s", a.Lighting, strings.Join(flowfile.ModelLightings, ", "))
	}
	if lighting == "auto" {
		lighting = ""
	}
	for k, v := range a.Params {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return modelRequest{}, fmt.Sprintf("error: param %q must be a finite number", k)
		}
	}
	var animTime float64
	if a.AnimTime != nil {
		if math.IsNaN(*a.AnimTime) || math.IsInf(*a.AnimTime, 0) || *a.AnimTime < 0 {
			return modelRequest{}, "error: anim_time must be a non-negative number of seconds"
		}
		animTime = *a.AnimTime
	}
	return modelRequest{
		path:     a.Path,
		animPath: strings.TrimSpace(a.Anim),
		opts: ModelRenderOptions{
			Views:       list,
			Size:        sz,
			Shading:     shading,
			Lighting:    lighting,
			SceneCamera: sceneCam,
			Sky:         a.Sky,
			Grid:        a.Grid,
			Floor:       a.Floor,
			Isolate:     a.Isolate,
			Hide:        a.Hide,
			Params:      a.Params,
			Seed:        a.Seed,
			AnimTime:    animTime,
		},
	}, ""
}

// resolveAssetLocal resolves a file under assets/ (model or cutscene) in the editor's open project on the UI goroutine.
func (e *Editor) resolveAssetLocal(path string, check func(string) bool, kindName string, exts []string) (root, rel, abs, errMsg string) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "", "", "", "No folder is open in Scenra."
	}
	rel, ok := e.inProject(path)
	if !ok {
		return "", "", "", rel
	}
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if !check(rel) {
		return "", "", "", fmt.Sprintf("%s is not a supported %s in %s/; use a file ending in %s.", rel, kindName, flowfile.AssetsDir, strings.Join(exts, ", "))
	}
	root = projectRoot(dir, e.project.GetUntracked())
	local := filepath.FromSlash(rel)
	if filepath.IsLocal(local) {
		cand := filepath.Join(root, local)
		if within(realPath(root), realPath(cand)) {
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return root, rel, cand, ""
			}
		}
	}
	if a, there := e.assets.GetUntracked()[rel]; there && a.file != "" && a.files == nil {
		if info, err := os.Stat(a.file); err == nil && !info.IsDir() {
			return root, rel, a.file, ""
		}
	}
	return "", "", "", fmt.Sprintf("There is no %s in %s.", rel, root)
}

// resolveModelFile resolves a model path (and optional cutscene anim path) in the editor's open project on the UI goroutine, returning the project root, relative path, local-disk absolute paths, and the host's ModelRenderer.
func (e *Editor) resolveModelFile(path, animPath string) (root, rel, abs, animAbs string, renderer ModelRenderer, errMsg string) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "", "", "", "", nil, "No folder is open in Scenra."
	}
	renderer, ok := e.opts.Models.(ModelRenderer)
	if !ok {
		return "", "", "", "", nil, "3D model rendering is not available in this host."
	}
	root, rel, abs, errMsg = e.resolveAssetLocal(path, flowfile.IsModel, "3D model", flowfile.ModelExts)
	if errMsg != "" {
		return "", "", "", "", nil, errMsg
	}
	if animPath != "" {
		_, _, animAbs, errMsg = e.resolveAssetLocal(animPath, flowfile.IsCutscene, "cutscene", flowfile.CutsceneExts)
		if errMsg != "" {
			return "", "", "", "", nil, errMsg
		}
	}
	return root, rel, abs, animAbs, renderer, ""
}

// renderModelToText runs renderer.RenderModel off the UI goroutine, writes the PNG to a temp file, and formats the tool reply with summary metrics and diagnostics.
func renderModelToText(ctx context.Context, renderer ModelRenderer, root, rel, abs string, opts ModelRenderOptions) (string, bool) {
	res, err := renderer.RenderModel(ctx, abs, opts)
	if err != nil {
		return "error: " + err.Error(), true
	}
	if res.Pending {
		return fmt.Sprintf("Model %s is still building at full quality in the background. Call %s again in a few seconds to get the rendered PNG.", rel, ToolModel), false
	}
	if res.Image == nil {
		lines := formatModelProblems(root, rel, res.Diagnostics)
		if len(lines) == 0 {
			return fmt.Sprintf("Could not build %s.", rel), true
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Could not render %s because it has problems:\n", rel)
		for _, l := range lines {
			b.WriteString("- " + l + "\n")
		}
		return b.String(), true
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, res.Image); err != nil {
		return fmt.Sprintf("Could not encode PNG: %v", err), true
	}
	stem := strings.TrimSuffix(filepath.Base(rel), ".yaml")
	filePath, err := writeTempPNG(stem, buf.Bytes())
	if err != nil {
		return fmt.Sprintf("Could not write PNG file: %v", err), true
	}
	var viewNames []string
	if opts.SceneCamera != "" {
		viewNames = append(viewNames, "scene camera "+opts.SceneCamera)
	} else {
		for _, v := range opts.Views {
			if v.Name != "" {
				viewNames = append(viewNames, v.Name)
			} else {
				viewNames = append(viewNames, "camera "+v.Camera.String())
			}
		}
	}
	dims := fmt.Sprintf("%d×%d pixels", res.Image.Bounds().Dx(), res.Image.Bounds().Dy())
	var b strings.Builder
	fmt.Fprintf(&b, "Rendered %s (%s, %s)"+renderedTo+"%s"+renderedEnd, rel, strings.Join(viewNames, ", "), dims, filePath)
	if s := formatModelSummary(res.Summary); s != "" {
		b.WriteString("\n\n")
		b.WriteString(s)
	}
	if warns := formatModelProblems(root, rel, res.Diagnostics); len(warns) > 0 {
		b.WriteString("\n\nWarnings:\n")
		for _, w := range warns {
			b.WriteString("- " + w + "\n")
		}
	}
	return b.String(), false
}

func formatModelSummary(s *ModelSummary) string {
	if s == nil {
		return ""
	}
	var parts []string
	if s.Kind != "" {
		parts = append(parts, "kind: "+s.Kind)
	}
	if s.Triangles > 0 || s.Objects > 0 {
		parts = append(parts, fmt.Sprintf("triangles: %d", s.Triangles))
		parts = append(parts, fmt.Sprintf("objects: %d", s.Objects))
		if s.Materials > 0 {
			parts = append(parts, fmt.Sprintf("materials: %d", s.Materials))
		}
	}
	if s.HasBounds {
		dx := s.BoundsMax[0] - s.BoundsMin[0]
		dy := s.BoundsMax[1] - s.BoundsMin[1]
		dz := s.BoundsMax[2] - s.BoundsMin[2]
		parts = append(parts, fmt.Sprintf("size: %.3f×%.3f×%.3f m (min [%.3f, %.3f, %.3f], max [%.3f, %.3f, %.3f])",
			dx, dy, dz, s.BoundsMin[0], s.BoundsMin[1], s.BoundsMin[2], s.BoundsMax[0], s.BoundsMax[1], s.BoundsMax[2]))
	}
	if len(s.Cameras) > 0 {
		parts = append(parts, "cameras: "+strings.Join(s.Cameras, ", "))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Summary: " + strings.Join(parts, "; ") + "."
}
