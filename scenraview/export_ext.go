package scenraview

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
	uiflow "github.com/nsgo-dev/nsgo/ui/flow"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

const (
	defaultJPEGQuality = 92
	renderedJPEGEnd    = ". Read this JPEG file to inspect it."
)

var jpegQualitySteps = []int{90, 82, 74, 66, 58, 50}

// ImageOptions configures extended image and SVG export via exportImage.
type ImageOptions struct {
	Path      string
	Design    string
	Variant   string
	Element   string
	Theme     string
	Lang      string
	Mode      string
	Format    string
	Output    string
	Scale     float64
	Wireframe *bool
	MaxBytes  int
	Quality   int
}

func normalizeImageFormat(format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "png":
		return "png", nil
	case "jpg", "jpeg":
		return "jpeg", nil
	case "svg":
		return "svg", nil
	case "pdf":
		return "pdf", nil
	default:
		return "", fmt.Errorf("unsupported image format %q; use png, jpeg, svg or pdf", format)
	}
}

func validateImageOptions(opts ImageOptions) (format string, appearance core.Appearance, quality int, err error) {
	format, err = normalizeImageFormat(opts.Format)
	if err != nil {
		return "", core.AppearanceSystem, 0, err
	}
	if math.IsNaN(opts.Scale) || math.IsInf(opts.Scale, 0) || opts.Scale < 0 {
		return "", core.AppearanceSystem, 0, fmt.Errorf("scale %g must be a non-negative finite number", opts.Scale)
	}
	appearance = core.AppearanceSystem
	if opts.Theme != "" {
		var ok bool
		appearance, ok = themeNamed(opts.Theme)
		if !ok {
			return "", core.AppearanceSystem, 0, fmt.Errorf("theme takes light, dark or %s, not %s", ThemeApp, opts.Theme)
		}
	}
	if opts.Mode != "" {
		for _, w := range strings.Fields(opts.Mode) {
			if !flowfile.ValidName(w) {
				return "", core.AppearanceSystem, 0, fmt.Errorf("mode %q is not a name of letters, digits, _ or -", w)
			}
		}
	}
	if opts.MaxBytes < 0 {
		return "", core.AppearanceSystem, 0, fmt.Errorf("max_bytes %d must not be negative", opts.MaxBytes)
	}
	quality = defaultJPEGQuality
	if opts.Quality != 0 {
		quality = max(1, min(100, opts.Quality))
	}
	return format, appearance, quality, nil
}

// exportImage renders a design, component, variant, element layer, or flow
// chart according to opts without mutating live editor view settings, and
// invokes done once on the UI goroutine.
func (e *Editor) exportImage(opts ImageOptions, done func(text string, failed bool)) {
	format, appearance, quality, err := validateImageOptions(opts)
	if err != nil {
		done(err.Error(), true)
		return
	}
	dir := e.folder.GetUntracked()
	if dir == "" {
		done("No folder is open in Scenra.", true)
		return
	}
	lookup, ok := e.inProject(opts.Path)
	if !ok {
		done(lookup, true)
		return
	}
	root, files, parts, pics := e.readFolder(dir)
	i := slices.IndexFunc(files, func(f fileView) bool { return f.path == lookup || f.path == lookup+".scenra" })
	if i < 0 {
		done(fmt.Sprintf("There is no Scenra file %s in the open folder.", opts.Path), true)
		return
	}
	f := files[i]
	if f.file.Kind == "" {
		done(fmt.Sprintf("%s holds no design or component to render.", f.path), true)
		return
	}
	if f.file.Kind == flowfile.Chart {
		e.exportFlowImage(root, f, opts, format, appearance, quality, done)
		return
	}
	var targets []layoutTarget
	ds := e.allDesigns()
	for _, t := range targetsOf(f.path, f.file, ds) {
		switch {
		case t.component != "" && t.variant != opts.Variant:
		case t.component == "" && opts.Design != "" && !strings.HasSuffix(t.name, "#"+opts.Design) && !(opts.Design == f.file.Screens[0].ID && !f.file.Several()):
		default:
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		done(fmt.Sprintf("%s has no design %q or variant %q.", f.path, opts.Design, opts.Variant), true)
		return
	}
	if len(targets) > 1 {
		ids := make([]string, 0, len(f.file.Screens))
		for _, s := range f.file.Screens {
			if s.ID != "" {
				ids = append(ids, s.ID)
			}
		}
		done(fmt.Sprintf("%s has several designs (%s); pass design to pick one.", f.path, strings.Join(ids, ", ")), true)
		return
	}
	target := targets[0]
	stem := target.name
	desc := target.name
	if opts.Element != "" && !isRawSVGString(opts.Element) {
		stem += "-" + opts.Element
		desc += " element " + opts.Element
	} else if opts.Element != "" {
		stem += "-svg"
		desc += " inline svg"
	}
	if format == "svg" {
		e.exportSVGElement(root, target, stem, desc, opts, appearance, parts, ds, pics, done)
		return
	}
	if format == "pdf" {
		e.exportPDFTarget(root, target, stem, desc, opts, appearance, parts, ds, pics, done)
		return
	}
	finish := func(data []byte, size core.Size, renderErr error) {
		e.finishImageExport(root, stem, desc, opts, format, quality, data, size, renderErr, done)
	}
	if opts.Theme == "" && opts.Lang == "" && opts.Mode == "" && opts.Wireframe == nil {
		e.renderTargetPNG(target, opts.Element, finish)
		return
	}
	e.renderTargetWithOpts(target, opts.Element, opts, appearance, finish)
}

func (e *Editor) exportFlowImage(root string, f fileView, opts ImageOptions, format string, appearance core.Appearance, quality int, done func(text string, failed bool)) {
	if opts.Element != "" {
		done(fmt.Sprintf("%s is a flow chart; element is only supported for designs and components.", f.path), true)
		return
	}
	flowIdx := -1
	if opts.Design != "" {
		flowIdx = slices.IndexFunc(f.file.Flows, func(fl flowfile.Flow) bool { return fl.ID == opts.Design })
		if flowIdx < 0 {
			done(fmt.Sprintf("%s has no flow %q.", f.path, opts.Design), true)
			return
		}
	}
	stem := exportFileStem(f.path, f.file, flowIdx, "")
	desc := f.path
	if flowIdx >= 0 && f.file.Flows[flowIdx].ID != "" {
		desc += "#" + f.file.Flows[flowIdx].ID
	}
	if format == "svg" || format == "pdf" {
		cloned := f.file.Clone()
		pics := e.assets.GetUntracked()
		if opts.Lang != "" && opts.Lang != LangApp {
			for i := range cloned.Flows {
				if name := pics.named(opts.Lang, cloned.Flows[i].Key, cloned.Flows[i].Name); name != "" {
					cloned.Flows[i].Name = name
					cloned.Flows[i].Key = ""
				}
			}
		}
		effAppearance := e.DesignTheme()
		if opts.Theme != "" {
			effAppearance = appearance
		}
		dark := resolveExportDark(effAppearance, strings.Fields(opts.Mode))
		pal := exportUIPalette(dark)
		var out []byte
		ext := "." + format
		if format == "svg" {
			out = []byte(routedFlowGraphsToSVG(cloned, flowIdx, dark, pal))
		} else {
			var err error
			out, err = routedFlowGraphsToPDF(cloned, flowIdx, dark, pal)
			if err != nil {
				done(fmt.Sprintf("Could not render PDF: %v", err), true)
				return
			}
		}
		if opts.MaxBytes > 0 && len(out) > opts.MaxBytes {
			done(fmt.Sprintf("%s is %d bytes, exceeding max_bytes %d.", desc, len(out), opts.MaxBytes), true)
			return
		}
		filePath, err := e.writeExportBytes(root, opts.Output, stem, ext, out)
		if err != nil {
			done(fmt.Sprintf("Could not write %s file: %v", strings.ToUpper(format), err), true)
			return
		}
		done(fmt.Sprintf("Exported %s (%d bytes)"+renderedTo+"%s.", desc, len(out), filePath), false)
		return
	}
	finish := func(data []byte, size core.Size, renderErr error) {
		e.finishImageExport(root, stem, desc, opts, format, quality, data, size, renderErr, done)
	}
	shown := e.shown()
	sameShown := shown.path != "" && e.rel(shown.path) == f.path && shown.doc.GetUntracked().Kind == flowfile.Chart
	if sameShown && opts.Theme == "" && opts.Lang == "" {
		e.renderFlowPNG(f.file, flowIdx, finish)
		return
	}
	e.renderFlowWithOpts(f.file, flowIdx, sameShown, opts.Lang, appearance, finish)
}

func (e *Editor) renderTargetWithOpts(target layoutTarget, element string, opts ImageOptions, appearance core.Appearance, done func(data []byte, size core.Size, err error)) {
	renderTarget := target
	if opts.Mode != "" || opts.Theme == "light" || opts.Theme == "dark" {
		cloned := target.file.Clone()
		mode := cloned.Screens[0].Mode
		if opts.Mode != "" {
			mode = strings.TrimSpace(mode + " " + opts.Mode)
		}
		if (opts.Theme == "light" || opts.Theme == "dark") && !containsThemeMode(opts.Mode) {
			mode = strings.TrimSpace(mode + " " + opts.Theme)
		}
		cloned.Screens[0].Mode = mode
		renderTarget.file = cloned
	}
	e.layOut([]layoutTarget{renderTarget}, func(out []laidOut) {
		if len(out) == 0 {
			done(nil, core.Size{}, errors.New("Scenra could not lay the file out, as no workspace shows it."))
			return
		}
		l := out[0]
		rect := core.Bounds{Size: l.size}
		if element != "" {
			idx := slices.IndexFunc(l.els, func(p placed) bool { return p.path == element })
			if idx < 0 {
				done(nil, core.Size{}, fmt.Errorf("%s has no element %s; get_layout without element lists the paths there are.", renderTarget.path, element))
				return
			}
			rect = l.els[idx].bounds
		}
		if rect.Size.Width <= 0 || rect.Size.Height <= 0 {
			what := renderTarget.name
			if element != "" {
				what += " element " + element
			}
			done(nil, core.Size{}, fmt.Errorf("%s laid out with no size.", what))
			return
		}
		winSize := core.Size{
			Width:  core.Points(math.Max(1, math.Ceil(float64(rect.Size.Width)))),
			Height: core.Points(math.Max(1, math.Ceil(float64(rect.Size.Height)))),
		}
		wireframe := e.Wireframe()
		if opts.Wireframe != nil {
			wireframe = *opts.Wireframe
		}
		localeFn := e.DesignLocale
		switch opts.Lang {
		case "":
		case LangApp:
			localeFn = nil
		default:
			lang := opts.Lang
			localeFn = func() string { return lang }
		}
		theme := e.DesignTheme()
		if opts.Theme != "" {
			theme = appearance
		}
		parts, pics, ds := e.parts.GetUntracked(), e.assets.GetUntracked(), e.allDesigns()
		e.captureUnseen(winSize, func(wcx *core.Scope, ref *core.Ref, onReady func(), loads *imageLoads) core.Node {
			still := stillSelection(wcx, renderTarget.file.Screens, parts, pics)
			still.loads, still.models = loads, e.opts.Models
			still.origins = []core.Point{{}}
			still.bare = func() bool { return true }
			still.wireframe = wireframe
			still.locale = localeFn
			still.appearance = theme
			shown := renderTarget.fills
			still.fills = func(k string) ([]flowfile.Element, bool) { return fillOf(shown, ds, k) }
			if renderTarget.component != "" {
				still.using = []string{renderTarget.component}
			}
			return core.View{
				Ref:      ref,
				TestID:   "export-target",
				OnLayout: func(core.Bounds) { onReady() },
				Style:    core.Style{Width: core.Pt(winSize.Width), Height: core.Pt(winSize.Height), Overflow: core.Hidden},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Position:   core.Absolute,
							Left:       core.Pt(-rect.Origin.X),
							Top:        core.Pt(-rect.Origin.Y),
							AlignItems: core.AlignStart,
						},
						Children: []core.Node{screenView(wcx, renderTarget.file, 0, still)},
					},
				},
			}
		}, func(data []byte, err error) {
			done(data, rect.Size, err)
		})
	})
}

func (e *Editor) renderFlowWithOpts(f flowfile.File, flowIndex int, useOpenCharts bool, lang string, appearance core.Appearance, done func(data []byte, size core.Size, err error)) {
	pics := e.assets.GetUntracked()
	cloned := f.Clone()
	if flowIndex >= 0 && flowIndex < len(cloned.Flows) {
		cloned.Flows = []flowfile.Flow{cloned.Flows[flowIndex]}
	}
	if !hasFlowNodes(cloned) {
		done(nil, core.Size{}, errors.New("flow chart has no nodes to export"))
		return
	}
	if lang != "" && lang != LangApp {
		for i := range cloned.Flows {
			if name := pics.named(lang, cloned.Flows[i].Key, cloned.Flows[i].Name); name != "" {
				cloned.Flows[i].Name = name
				cloned.Flows[i].Key = ""
			}
		}
	}
	render := func(total core.Size, premeasured []*uiflow.State) {
		if total.Width <= 0 || total.Height <= 0 {
			total = core.Size{Width: 800, Height: 600}
		}
		winSize := core.Size{
			Width:  core.Points(math.Ceil(float64(total.Width + 2*exportFlowPadding))),
			Height: core.Points(math.Ceil(float64(total.Height + 2*exportFlowPadding))),
		}
		e.captureUnseen(winSize, func(wcx *core.Scope, ref *core.Ref, onReady func(), _ *imageLoads) core.Node {
			build := func(scx *core.Scope) core.Node {
				colors := ui.ColorsOf(scx)
				var charts []*uiflow.State
				if len(premeasured) > 0 {
					charts = premeasured
				}
				chart := func(i int) *uiflow.State {
					for len(charts) <= i {
						charts = append(charts, &uiflow.State{})
					}
					return charts[i]
				}
				board, _ := flowBoard(scx, func() flowfile.File { return cloned }, func() assets { return pics }, chart, func() float64 { return 1 }, nil, "export-flows")
				return core.View{
					Ref:       ref,
					TestID:    "export-target",
					OnLayout:  func(core.Bounds) { onReady() },
					Style:     core.Style{Width: core.Pt(winSize.Width), Height: core.Pt(winSize.Height), Padding: core.All(exportFlowPadding), AlignItems: core.AlignStart, Overflow: core.Hidden},
					StyleFunc: ui.Filled(colors.Background),
					Children:  []core.Node{board},
				}
			}
			if appearance == core.AppearanceSystem {
				return build(wcx)
			}
			return core.Func(func(scx *core.Scope) core.Node {
				scx.SetSubtreeAppearance(appearance)
				return build(scx)
			})
		}, func(data []byte, err error) {
			done(data, winSize, err)
		})
	}
	if useOpenCharts && flowBoundsCached(cloned, flowIndex, e.charts) {
		var total core.Size
		if flowIndex >= 0 && flowIndex < len(e.charts) {
			if rs := routedFlowStateFor(e.chart(flowIndex)); rs != nil {
				total = rs.Size()
			}
		}
		if total.Width <= 0 || total.Height <= 0 {
			total = flowBoardRoutedSize(cloned, flowIndex)
		}
		render(total, nil)
		return
	}
	total := flowBoardRoutedSize(cloned, flowIndex)
	if total.Width > 0 && total.Height > 0 {
		render(total, nil)
		return
	}
	e.measureFlowBounds(cloned, pics, appearance, render)
}

func flowBoundsCached(f flowfile.File, flowIndex int, charts []*uiflow.State) bool {
	if len(f.Flows) == 0 {
		return false
	}
	if flowIndex >= 0 {
		if flowIndex >= len(charts) {
			return false
		}
		if rs := routedFlowStateFor(charts[flowIndex]); rs != nil {
			s := rs.Size()
			return s.Width > 0 && s.Height > 0
		}
		return false
	}
	for i, fl := range f.Flows {
		if len(fl.Nodes) == 0 {
			continue
		}
		if i >= len(charts) {
			return false
		}
		rs := routedFlowStateFor(charts[i])
		if rs == nil {
			return false
		}
		s := rs.Size()
		if s.Width <= 0 || s.Height <= 0 {
			return false
		}
	}
	return true
}

const (
	flowProbeMaxWidth    = core.Points(2400)
	flowProbeMaxHeight   = core.Points(1800)
	flowProbeDesktopMax  = 60
	flowProbeDesktopStep = 16 * time.Millisecond
)

// measureFlowBounds lays f out in an offscreen panel until every diagram with
// nodes finishes measuring its cards, returning the tight bounding box and the
// populated uiflow.State slice (with cached card sizes) for the capture pass.
func (e *Editor) measureFlowBounds(f flowfile.File, pics assets, appearance core.Appearance, done func(core.Size, []*uiflow.State)) {
	e.enqueueCapture(func(release func()) {
		var win *core.Window
		var charts []*uiflow.State
		finished := false
		finish := func(total core.Size) {
			if finished {
				return
			}
			finished = true
			if win != nil {
				win.Close()
			}
			release()
			done(total, charts)
		}
		chart := func(i int) *uiflow.State {
			for len(charts) <= i {
				charts = append(charts, &uiflow.State{})
			}
			return charts[i]
		}
		probeSize := core.Size{Width: flowProbeMaxWidth, Height: flowProbeMaxHeight}
		frame, at := captureFrame(desktop.Monitors(e.cx), probeSize)
		win = desktop.OpenPanel(e.cx, desktop.PanelOptions{
			Frame:         frame,
			Transparent:   true,
			NoActivate:    true,
			NoAnimation:   true,
			PointerEvents: desktop.WindowPointerNone,
		}, func(wcx *core.Scope) core.Node {
			var poll func(int)
			poll = func(tries int) {
				if finished || wcx.Disposed() {
					return
				}
				allReady := len(f.Flows) > 0
				for i, fl := range f.Flows {
					if len(fl.Nodes) == 0 {
						continue
					}
					if i >= len(charts) || !charts[i].Ready() {
						allReady = false
						break
					}
				}
				limit := probeTries
				if desktop.IsAvailable(wcx) {
					limit = flowProbeDesktopMax
				}
				if allReady || tries >= limit {
					_, total := flowLayout(f, func(i int) core.Size {
						if i < len(charts) {
							return core.Untracked(wcx, charts[i].Size)
						}
						return core.Size{}
					})
					finish(total)
					return
				}
				if desktop.IsAvailable(wcx) && tries >= 2 {
					time.AfterFunc(flowProbeDesktopStep, func() {
						if !finished && !wcx.Disposed() {
							wcx.Post(func() { poll(tries + 1) })
						}
					})
					return
				}
				wcx.Post(func() { poll(tries + 1) })
			}
			build := func(scx *core.Scope) core.Node {
				board, _ := flowBoard(scx, func() flowfile.File { return f }, func() assets { return pics }, chart, func() float64 { return 1 }, nil, "export-flow-probe")
				return core.View{
					Style:    core.Style{Position: core.Absolute, Left: core.Pt(at.X), Top: core.Pt(at.Y), AlignItems: core.AlignStart},
					Children: []core.Node{board},
				}
			}
			wcx.Post(func() { poll(0) })
			if appearance == core.AppearanceSystem {
				return build(wcx)
			}
			return core.Func(func(scx *core.Scope) core.Node {
				scx.SetSubtreeAppearance(appearance)
				return build(scx)
			})
		})
		if win == nil {
			finish(core.Size{})
			return
		}
		win.Show()
	})
}

func (e *Editor) exportSVGElement(root string, target layoutTarget, stem, desc string, opts ImageOptions, appearance core.Appearance, parts components, ds designs, pics assets, done func(text string, failed bool)) {
	vars := pics.variables()
	modes := vars.Defaults()
	if len(target.file.Screens) > 0 {
		modes = vars.WithModes(modes, target.file.Screens[0].Mode)
	}
	if opts.Mode != "" {
		modes = vars.WithModes(modes, opts.Mode)
	}
	dark := slices.Contains(modes, "dark") || (appearance == core.AppearanceDark && !slices.Contains(modes, "light"))
	var base *core.Theme
	if vars != nil {
		base = themeOf(vars, modes)
	}
	resolve := func(raw []byte) []byte {
		return []byte(svgResolveVars(string(raw), vars, modes, dark, base))
	}
	var raw []byte
	switch {
	case isRawSVGString(opts.Element):
		trimmed := resolve([]byte(strings.TrimSpace(opts.Element)))
		if _, err := core.ParseSVG(trimmed); err != nil {
			done(fmt.Sprintf("Invalid inline SVG: %v", err), true)
			return
		}
		raw = trimmed
	case opts.Element == "":
		if len(target.file.Screens) > 0 && len(target.file.Screens[0].UI) == 1 && target.file.Screens[0].UI[0].Kind == "svg" {
			var err error
			raw, err = extractElementSVG(target.file.Screens[0].UI[0], pics, resolve)
			if err != nil {
				done(fmt.Sprintf("%s: %v", target.name, err), true)
				return
			}
			break
		}
		e.exportVectorTarget(root, target, stem, desc, "svg", opts, appearance, parts, pics, modes, dark, done)
		return
	default:
		el, ok := resolveTargetElement(target, opts.Element, parts, ds)
		if !ok {
			done(fmt.Sprintf("%s has no element %s; get_layout without element lists the paths there are.", target.path, opts.Element), true)
			return
		}
		if el.Kind == "svg" || el.Kind == "image" || el.Kind == "icon" {
			if extracted, err := extractElementSVG(el, pics, resolve); err == nil {
				raw = extracted
				break
			}
		}
		e.exportVectorTarget(root, target, stem, desc, "svg", opts, appearance, parts, pics, modes, dark, done)
		return
	}
	if opts.MaxBytes > 0 && len(raw) > opts.MaxBytes {
		done(fmt.Sprintf("%s is %d bytes, exceeding max_bytes %d.", desc, len(raw), opts.MaxBytes), true)
		return
	}
	filePath, err := e.writeExportBytes(root, opts.Output, stem, ".svg", raw)
	if err != nil {
		done(fmt.Sprintf("Could not write SVG file: %v", err), true)
		return
	}
	done(fmt.Sprintf("Exported %s (%d bytes)"+renderedTo+"%s.", desc, len(raw), filePath), false)
}

func (e *Editor) exportPDFTarget(root string, target layoutTarget, stem, desc string, opts ImageOptions, appearance core.Appearance, parts components, ds designs, pics assets, done func(text string, failed bool)) {
	vars := pics.variables()
	modes := vars.Defaults()
	if len(target.file.Screens) > 0 {
		modes = vars.WithModes(modes, target.file.Screens[0].Mode)
	}
	if opts.Mode != "" {
		modes = vars.WithModes(modes, opts.Mode)
	}
	dark := slices.Contains(modes, "dark") || (appearance == core.AppearanceDark && !slices.Contains(modes, "light"))
	e.exportVectorTarget(root, target, stem, desc, "pdf", opts, appearance, parts, pics, modes, dark, done)
}

func (e *Editor) exportVectorTarget(root string, target layoutTarget, stem, desc, format string, opts ImageOptions, appearance core.Appearance, parts components, pics assets, modes []string, dark bool, done func(text string, failed bool)) {
	vars := pics.variables()
	lang := opts.Lang
	if lang == "" {
		lang = e.DesignLocale()
	}
	e.layOut([]layoutTarget{target}, func(out []laidOut) {
		var l laidOut
		if len(out) > 0 {
			l = out[0]
		} else {
			var scr flowfile.Screen
			if len(target.file.Screens) > 0 {
				scr = target.file.Screens[0]
			}
			static := staticLaidOutTargets([]layoutTarget{target}, []targetMeta{{screen: scr}}, parts)
			if len(static) == 0 {
				done(fmt.Sprintf("Could not lay out %s for %s export.", desc, strings.ToUpper(format)), true)
				return
			}
			l = static[0]
		}
		var data []byte
		var err error
		if format == "svg" {
			data = []byte(drawingFromLaidOutToSVG(l, opts.Element, vars, modes, dark, pics, lang))
		} else {
			d, w, h, bg, _, _, _, _ := buildLaidOutDrawing(l, opts.Element, vars, modes, dark, pics, lang, false)
			data, err = DrawingToPDF(d, w, h, &bg)
			if err != nil {
				done(fmt.Sprintf("Could not render PDF: %v", err), true)
				return
			}
		}
		if opts.MaxBytes > 0 && len(data) > opts.MaxBytes {
			done(fmt.Sprintf("%s is %d bytes, exceeding max_bytes %d.", desc, len(data), opts.MaxBytes), true)
			return
		}
		filePath, err := e.writeExportBytes(root, opts.Output, stem, "."+format, data)
		if err != nil {
			done(fmt.Sprintf("Could not write %s file: %v", strings.ToUpper(format), err), true)
			return
		}
		done(fmt.Sprintf("Exported %s (%d bytes)"+renderedTo+"%s.", desc, len(data), filePath), false)
	})
}

func (e *Editor) finishImageExport(root, stem, desc string, opts ImageOptions, format string, quality int, data []byte, size core.Size, renderErr error, done func(text string, failed bool)) {
	if renderErr != nil {
		done(renderErr.Error(), true)
		return
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		done(fmt.Sprintf("Could not decode rendered PNG: %v", err), true)
		return
	}
	outW, outH := cfg.Width, cfg.Height
	var img image.Image
	needScale := false
	if opts.Scale > 0 && size.Width > 0 && size.Height > 0 {
		targetW := max(1, int(math.Round(float64(size.Width)*opts.Scale)))
		targetH := max(1, int(math.Round(float64(size.Height)*opts.Scale)))
		if cfg.Width != targetW || cfg.Height != targetH {
			outW, outH = targetW, targetH
			needScale = true
		}
	}
	if needScale || format == "jpeg" {
		img, err = png.Decode(bytes.NewReader(data))
		if err != nil {
			done(fmt.Sprintf("Could not decode rendered PNG: %v", err), true)
			return
		}
		if needScale {
			img = scaleCatmullRom(img, outW, outH)
		}
	}

	var out []byte
	ext := ".png"
	suffix := renderedEnd
	switch format {
	case "png":
		if needScale {
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				done(fmt.Sprintf("Could not encode PNG: %v", err), true)
				return
			}
			out = buf.Bytes()
		} else {
			out = data
		}
	case "jpeg":
		ext = ".jpg"
		suffix = renderedJPEGEnd
		bg := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
		if opts.Theme == "dark" {
			bg = color.RGBA{R: 0x09, G: 0x09, B: 0x0b, A: 0xff}
		}
		out, err = encodeJPEGWithBudget(img, bg, quality, opts.MaxBytes)
		if err != nil {
			done(fmt.Sprintf("Could not encode JPEG: %v", err), true)
			return
		}
	}
	if opts.MaxBytes > 0 && len(out) > opts.MaxBytes {
		done(fmt.Sprintf("%s is %d bytes, exceeding max_bytes %d.", desc, len(out), opts.MaxBytes), true)
		return
	}
	filePath, err := e.writeExportBytes(root, opts.Output, stem, ext, out)
	if err != nil {
		done(fmt.Sprintf("Could not write %s file: %v", strings.ToUpper(format), err), true)
		return
	}
	dims := fmt.Sprintf("%s×%s points, %d×%d pixels", pt(size.Width), pt(size.Height), outW, outH)
	done(fmt.Sprintf("Rendered %s (%s)"+renderedTo+"%s"+suffix, desc, dims, filePath), false)
}

func encodeJPEGWithBudget(src image.Image, bg color.RGBA, quality, maxBytes int) ([]byte, error) {
	b := src.Bounds()
	opaque := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(opaque, opaque.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), src, b.Min, draw.Over)

	encode := func(q int) ([]byte, error) {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, opaque, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	out, err := encode(quality)
	if err != nil || maxBytes <= 0 || len(out) <= maxBytes {
		return out, err
	}
	for _, step := range jpegQualitySteps {
		if step >= quality {
			continue
		}
		candidate, err := encode(step)
		if err != nil {
			return nil, err
		}
		out = candidate
		if len(out) <= maxBytes {
			return out, nil
		}
	}
	return out, nil
}

func (e *Editor) writeExportBytes(root, output, stem, ext string, data []byte) (string, error) {
	if output == "" {
		if ext == ".png" {
			return writeTempPNG(stem, data)
		}
		dir := filepath.Join(os.TempDir(), "scenra-images")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		f, err := os.CreateTemp(dir, sanitizeExportName(stem)+"-*"+ext)
		if err != nil {
			return "", err
		}
		p := f.Name()
		if _, err := f.Write(data); err != nil {
			f.Close()
			os.Remove(p)
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(p)
			return "", err
		}
		return p, nil
	}
	outPath, err := resolveOutputPath(root, output)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(outPath); err == nil && info.IsDir() {
		return "", fmt.Errorf("%s is a folder", output)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", err
	}
	if err := writeBytesAtomic(outPath, data, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

func resolveOutputPath(root, output string) (string, error) {
	if filepath.IsAbs(output) {
		return filepath.Clean(output), nil
	}
	local := filepath.FromSlash(output)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("%s is not a valid output path in %s", output, root)
	}
	abs := filepath.Join(root, local)
	if !within(realPath(root), realPath(abs)) {
		return "", fmt.Errorf("%s leads out of %s through a link", output, root)
	}
	return abs, nil
}

func containsThemeMode(words string) bool {
	for _, w := range strings.Fields(words) {
		if w == "light" || w == "dark" {
			return true
		}
	}
	return false
}

func isRawSVGString(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "<svg") || strings.HasPrefix(lower, "<?xml")
}

func resolveTargetElement(target layoutTarget, element string, parts components, ds designs) (flowfile.Element, bool) {
	if len(target.file.Screens) == 0 {
		return flowfile.Element{}, false
	}
	if !strings.ContainsAny(element, ":|") {
		if el, ok := flowfile.ElementAt(target.file.Screens[0].UI, element); ok {
			return el, true
		}
	}
	want := target.under + element
	shown := target.fills
	rootScope := scope{
		prefix: screenPrefix(0),
		fill:   func(k string) ([]flowfile.Element, bool) { return fillOf(shown, ds, k) },
	}
	if target.component != "" {
		rootScope.using = []string{target.component}
	}
	var walk func(els []flowfile.Element, sc scope, parent []int) (flowfile.Element, bool)
	walk = func(els []flowfile.Element, sc scope, parent []int) (flowfile.Element, bool) {
		for i, el := range els {
			p := append(slices.Clone(parent), i)
			if sc.prefix+flowfile.FormatPath(p) == want {
				return el, true
			}
			if kids, in, under, ok := sc.inside(el, p, parts); ok {
				if found, ok := walk(kids, in, under); ok {
					return found, true
				}
			}
		}
		return flowfile.Element{}, false
	}
	return walk(target.file.Screens[0].UI, rootScope, nil)
}

func extractElementSVG(el flowfile.Element, pics assets, resolve func([]byte) []byte) ([]byte, error) {
	if resolve == nil {
		resolve = func(b []byte) []byte { return b }
	}
	switch el.Kind {
	case "svg":
		raw := resolve([]byte(strings.TrimSpace(el.Text)))
		if _, err := core.ParseSVG(raw); err != nil {
			return nil, fmt.Errorf("invalid svg markup: %w", err)
		}
		return raw, nil
	case "image":
		raw, ok := svgBytesFromSource(el.Attr("src"), pics, resolve)
		if !ok {
			return nil, errors.New("image source is not an SVG")
		}
		return raw, nil
	default:
		return nil, fmt.Errorf("element is %s, not svg", el.Kind)
	}
}

func svgBytesFromSource(value string, pics assets, resolve func([]byte) []byte) ([]byte, bool) {
	if resolve == nil {
		resolve = func(b []byte) []byte { return b }
	}
	s := strings.TrimSpace(value)
	if s == "" {
		return nil, false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "<svg") || strings.HasPrefix(lower, "<?xml") {
		raw := resolve([]byte(s))
		if _, err := core.ParseSVG(raw); err != nil {
			return nil, false
		}
		return raw, true
	}
	if strings.HasPrefix(lower, "data:image/svg+xml") {
		header, payload, ok := strings.Cut(s, ",")
		if !ok {
			return nil, false
		}
		var raw []byte
		if strings.Contains(strings.ToLower(header), ";base64") {
			clean := strings.Map(func(r rune) rune {
				if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
					return -1
				}
				return r
			}, payload)
			var err error
			if raw, err = base64.StdEncoding.DecodeString(clean); err != nil {
				if raw, err = base64.RawStdEncoding.DecodeString(clean); err != nil {
					if raw, err = base64.URLEncoding.DecodeString(clean); err != nil {
						return nil, false
					}
				}
			}
		} else {
			if strings.Contains(payload, "%") {
				if unescaped, err := url.PathUnescape(payload); err == nil {
					payload = unescaped
				}
			}
			raw = []byte(payload)
		}
		raw = resolve(raw)
		if _, err := core.ParseSVG(raw); err != nil {
			return nil, false
		}
		return raw, true
	}
	if p, ok := flowfile.AssetPath(s); ok && strings.EqualFold(pathpkg.Ext(p), ".svg") {
		if pic, ok := pics[p]; ok {
			if data := pic.bytes(); len(data) > 0 {
				resolved := resolve(data)
				if _, err := core.ParseSVG(resolved); err == nil {
					return resolved, true
				}
			}
		}
	}
	return nil, false
}

// scaleCatmullRom resamples src to dstW×dstH using a separable Catmull-Rom
// cubic filter in premultiplied RGBA space to avoid alpha edge halos.
func scaleCatmullRom(src image.Image, dstW, dstH int) *image.NRGBA {
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}

	type tap struct {
		idx int
		w   float64
	}
	buildTaps := func(srcLen, dstLen int) [][]tap {
		ratio := float64(srcLen) / float64(dstLen)
		support := math.Max(1, ratio)
		radius := int(math.Ceil(2 * support))
		table := make([][]tap, dstLen)
		for i := range dstLen {
			center := (float64(i)+0.5)*ratio - 0.5
			lo := int(math.Floor(center)) - radius
			hi := int(math.Ceil(center)) + radius
			taps := make([]tap, 0, hi-lo+1)
			sum := 0.0
			for j := lo; j <= hi; j++ {
				w := catmullRom((float64(j) - center) / support)
				if w == 0 {
					continue
				}
				clamped := max(0, min(srcLen-1, j))
				taps = append(taps, tap{idx: clamped, w: w})
				sum += w
			}
			if sum != 0 {
				inv := 1 / sum
				for k := range taps {
					taps[k].w *= inv
				}
			}
			table[i] = taps
		}
		return table
	}

	xTaps := buildTaps(srcW, dstW)
	yTaps := buildTaps(srcH, dstH)

	// Horizontal pass into premultiplied float64 buffer (dstW * srcH * 4).
	mid := make([]float64, dstW*srcH*4)
	for y := range srcH {
		rowBase := y * dstW * 4
		for x, taps := range xTaps {
			var r, g, b, a float64
			for _, t := range taps {
				cr, cg, cb, ca := src.At(sb.Min.X+t.idx, sb.Min.Y+y).RGBA()
				r += (float64(cr) / 65535.0) * t.w
				g += (float64(cg) / 65535.0) * t.w
				b += (float64(cb) / 65535.0) * t.w
				a += (float64(ca) / 65535.0) * t.w
			}
			off := rowBase + x*4
			mid[off+0] = r
			mid[off+1] = g
			mid[off+2] = b
			mid[off+3] = a
		}
	}

	// Vertical pass and un-premultiply into dst.
	for y, taps := range yTaps {
		for x := range dstW {
			var r, g, b, a float64
			for _, t := range taps {
				off := (t.idx*dstW + x) * 4
				r += mid[off+0] * t.w
				g += mid[off+1] * t.w
				b += mid[off+2] * t.w
				a += mid[off+3] * t.w
			}
			a = clampUnit(a)
			var nr, ng, nb float64
			if a > 0 {
				nr = clampUnit(r / a)
				ng = clampUnit(g / a)
				nb = clampUnit(b / a)
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(nr * 255)),
				G: uint8(math.Round(ng * 255)),
				B: uint8(math.Round(nb * 255)),
				A: uint8(math.Round(a * 255)),
			})
		}
	}
	return dst
}

func catmullRom(x float64) float64 {
	if x < 0 {
		x = -x
	}
	if x < 1 {
		return (1.5*x-2.5)*x*x + 1
	}
	if x < 2 {
		return ((-0.5*x+2.5)*x-4)*x + 2
	}
	return 0
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
