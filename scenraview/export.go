package scenraview

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image/png"
	"math"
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
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	exportCaptureRetries = 3
	exportCaptureDelay   = 60 * time.Millisecond
	// exportImageWait is how long a capture waits for its images to load before it captures without those left.
	exportImageWait   = 5 * time.Second
	exportFlowPadding = core.Points(24)
)

// CanExportPNG reports whether the open document can be exported to a PNG image.
func (e *Editor) CanExportPNG() bool {
	if e.empty() || e.page.Get() != "" || e.cur().unread() {
		return false
	}
	f := e.cur().doc.Get()
	if f.Kind == flowfile.Chart {
		return hasFlowNodes(f)
	}
	return slices.ContainsFunc(f.Screens, func(s flowfile.Screen) bool { return len(s.UI) > 0 })
}

// ExportPNG renders the open design, component, or flow chart to PNG and
// opens the system save dialog.
func (e *Editor) ExportPNG() {
	e.exportCurrent(false)
}

// ExportSelectedPNG renders the selected element when one is selected, or
// otherwise the open design, component, or flow chart, to PNG and opens
// the system save dialog.
func (e *Editor) ExportSelectedPNG() {
	e.exportCurrent(true)
}

// ExportLayerPNG renders a specific layer of the open document (a screen
// key "screen:<i>", an element key "<screen>/<path>", or a flow key
// "flow:<i>") to PNG and opens the system save dialog.
func (e *Editor) ExportLayerPNG(key string) {
	if !e.CanExportPNG() {
		return
	}
	d := e.shown()
	f := d.doc.GetUntracked()
	if f.Kind == flowfile.Chart {
		flowIdx := -1
		if i, ok := parseFlowLayer(key); ok && i < len(f.Flows) {
			flowIdx = i
		} else if i, _, ok := splitNode(key); ok && i < len(f.Flows) {
			flowIdx = i
		}
		name := exportFileStem(d.path, f, flowIdx, "")
		e.renderFlowPNG(f, flowIdx, func(data []byte, _ core.Size, err error) {
			e.saveExportPNG(name, data, err)
		})
		return
	}
	screenIdx := 0
	elementPath := ""
	if i, ok := parseScreenLayer(key); ok && i < len(f.Screens) {
		screenIdx = i
	} else if s, p, ok := splitKey(key); ok && s < len(f.Screens) {
		screenIdx = s
		elementPath = p
	}
	target, ok := e.currentTarget(d, screenIdx)
	if !ok {
		e.showExportError(errors.New("no design or component to export"))
		return
	}
	name := exportFileStem(d.path, f, screenIdx, elementPath)
	e.renderTargetPNG(target, elementPath, func(data []byte, _ core.Size, err error) {
		e.saveExportPNG(name, data, err)
	})
}

func (e *Editor) exportCurrent(preferSelection bool) {
	if !e.CanExportPNG() {
		return
	}
	d := e.shown()
	f := d.doc.GetUntracked()
	if f.Kind == flowfile.Chart {
		flowIdx := -1
		if preferSelection {
			if i, _, ok := splitNode(d.selected.GetUntracked()); ok && i < len(f.Flows) {
				flowIdx = i
			}
		}
		name := exportFileStem(d.path, f, flowIdx, "")
		e.renderFlowPNG(f, flowIdx, func(data []byte, _ core.Size, err error) {
			e.saveExportPNG(name, data, err)
		})
		return
	}
	screenIdx := 0
	elementPath := ""
	if sel := d.element.GetUntracked(); sel != "" {
		if s, p, ok := splitKey(sel); ok && s < len(f.Screens) {
			screenIdx = s
			if preferSelection {
				elementPath = p
			}
		}
	}
	target, ok := e.currentTarget(d, screenIdx)
	if !ok {
		e.showExportError(errors.New("no design or component to export"))
		return
	}
	name := exportFileStem(d.path, f, screenIdx, elementPath)
	e.renderTargetPNG(target, elementPath, func(data []byte, _ core.Size, err error) {
		e.saveExportPNG(name, data, err)
	})
}

func (e *Editor) currentTarget(d *document, screenIdx int) (layoutTarget, bool) {
	f := d.doc.GetUntracked()
	rel := d.path
	if root := e.root.GetUntracked(); root != "" {
		if r, ok := e.tree().rel(root, d.path); ok {
			rel = r
		}
	}
	targets := targetsOf(rel, f, e.allDesigns())
	if len(targets) == 0 {
		return layoutTarget{}, false
	}
	if f.Kind == flowfile.Component {
		for _, t := range targets {
			if t.variant == "" {
				return t, true
			}
		}
		return targets[0], true
	}
	if screenIdx >= 0 && screenIdx < len(targets) {
		return targets[screenIdx], true
	}
	return targets[0], true
}

func (e *Editor) saveExportPNG(stem string, data []byte, err error) {
	if err != nil {
		e.showExportError(err)
		return
	}
	name := sanitizeExportName(stem) + ".png"
	e.cx.SaveFile(core.SaveOptions{Name: name, MIME: "image/png", Data: data}, func(saved bool, path string, err error) {
		if err != nil {
			e.showExportError(err)
			return
		}
		if !saved {
			return
		}
		shown := name
		if path != "" {
			shown = filepath.Base(path)
		}
		e.toasts.Show(ui.ToastContent{Type: ui.ToastSuccess, Title: locales.For(e.cx).Exported(shown)})
	})
}

func (e *Editor) showExportError(err error) {
	e.toasts.Show(ui.ToastContent{Type: ui.ToastError, Title: locales.For(e.cx).ExportFailed(err.Error())})
}

// imageOf renders a design, component, variant, or specific element layer
// of path to a PNG file and reports its path and dimensions to done.
func (e *Editor) imageOf(path, id, variant, element string, done func(text string, failed bool)) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		done("No folder is open in Scenra.", true)
		return
	}
	_, files, _, _ := e.readFolder(dir)
	i := slices.IndexFunc(files, func(f fileView) bool { return f.path == path || f.path == path+".scenra" })
	if i < 0 {
		done(fmt.Sprintf("There is no Scenra file %s in the open folder.", path), true)
		return
	}
	f := files[i]
	if f.file.Kind == "" || f.file.Kind == flowfile.Chart {
		done(fmt.Sprintf("%s holds no design or component to render.", f.path), true)
		return
	}
	var targets []layoutTarget
	for _, t := range targetsOf(f.path, f.file, e.allDesigns()) {
		switch {
		case t.component != "" && t.variant != variant:
		case t.component == "" && id != "" && !strings.HasSuffix(t.name, "#"+id) && !(id == f.file.Screens[0].ID && !f.file.Several()):
		default:
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		done(fmt.Sprintf("%s has no design %q or variant %q.", f.path, id, variant), true)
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
	e.renderTargetPNG(target, element, func(data []byte, size core.Size, err error) {
		if err != nil {
			done(err.Error(), true)
			return
		}
		stem := target.name
		if element != "" {
			stem += "-" + element
		}
		filePath, err := writeTempPNG(stem, data)
		if err != nil {
			done(fmt.Sprintf("Could not write PNG file: %v", err), true)
			return
		}
		desc := target.name
		if element != "" {
			desc += " element " + element
		}
		dims := fmt.Sprintf("%s×%s points", pt(size.Width), pt(size.Height))
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			dims += fmt.Sprintf(", %d×%d pixels", cfg.Width, cfg.Height)
		}
		done(fmt.Sprintf("Rendered %s (%s)"+renderedTo+"%s"+renderedEnd, desc, dims, filePath), false)
	})
}

// What get_image tells around the path of the PNG it rendered.
const (
	renderedTo  = " to "
	renderedEnd = ". Read this PNG file to inspect it."
)

// RenderedPNG is the path of the PNG that get_image's answer text tells it rendered, "" when it tells of none.
func RenderedPNG(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	rest, ok := strings.CutSuffix(line, renderedEnd)
	if !ok {
		return ""
	}
	_, path, ok := strings.Cut(rest, ")"+renderedTo)
	if !ok {
		return ""
	}
	return path
}

func writeTempPNG(stem string, data []byte) (string, error) {
	dir := filepath.Join(os.TempDir(), "scenra-images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, sanitizeExportName(stem)+"-*.png")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// renderTargetPNG lays out target, finds the bounds of element (or the
// whole target when element is empty), and captures it to PNG.
func (e *Editor) renderTargetPNG(target layoutTarget, element string, done func(data []byte, size core.Size, err error)) {
	e.layOut([]layoutTarget{target}, func(out []laidOut) {
		if len(out) == 0 {
			done(nil, core.Size{}, errors.New("Scenra could not lay the file out, as no workspace shows it."))
			return
		}
		l := out[0]
		rect := core.Bounds{Size: l.size}
		if element != "" {
			idx := slices.IndexFunc(l.els, func(p placed) bool { return p.path == element })
			if idx < 0 {
				done(nil, core.Size{}, fmt.Errorf("%s has no element %s; get_layout without element lists the paths there are.", target.path, element))
				return
			}
			rect = l.els[idx].bounds
		}
		if rect.Size.Width <= 0 || rect.Size.Height <= 0 {
			what := target.name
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
		parts, pics, ds := e.parts.GetUntracked(), e.assets.GetUntracked(), e.allDesigns()
		e.captureUnseen(winSize, func(wcx *core.Scope, ref *core.Ref, onReady func(), loads *imageLoads) core.Node {
			still := stillSelection(wcx, target.file.Screens, parts, pics)
			still.loads, still.models = loads, e.opts.Models
			still.origins = []core.Point{{}}
			still.bare = func() bool { return true }
			still.wireframe = e.Wireframe()
			still.locale = e.DesignLocale
			still.appearance = e.DesignTheme()
			shown := target.fills
			still.fills = func(k string) ([]flowfile.Element, bool) { return fillOf(shown, ds, k) }
			if target.component != "" {
				still.using = []string{target.component}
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
						Children: []core.Node{screenView(wcx, target.file, 0, still)},
					},
				},
			}
		}, func(data []byte, err error) {
			done(data, rect.Size, err)
		})
	})
}

// renderFlowPNG renders one flow (flowIndex >= 0) or all flows (flowIndex < 0)
// of a flow chart file to PNG.
func (e *Editor) renderFlowPNG(f flowfile.File, flowIndex int, done func(data []byte, size core.Size, err error)) {
	if flowIndex >= 0 && flowIndex < len(f.Flows) {
		f = f.Clone()
		f.Flows = []flowfile.Flow{f.Flows[flowIndex]}
	}
	if !hasFlowNodes(f) {
		done(nil, core.Size{}, errors.New("flow chart has no nodes to export"))
		return
	}
	var total core.Size
	if flowIndex >= 0 && flowIndex < len(e.charts) {
		total = e.charts[flowIndex].Size()
	} else {
		_, total = flowLayout(f, func(i int) core.Size {
			if i < len(e.charts) {
				return e.charts[i].Size()
			}
			return core.Size{}
		})
	}
	if total.Width <= 0 || total.Height <= 0 {
		total = core.Size{Width: 800, Height: 600}
	}
	winSize := core.Size{
		Width:  core.Points(math.Ceil(float64(total.Width + 2*exportFlowPadding))),
		Height: core.Points(math.Ceil(float64(total.Height + 2*exportFlowPadding))),
	}
	pics := e.assets.GetUntracked()
	e.captureUnseen(winSize, func(wcx *core.Scope, ref *core.Ref, onReady func(), _ *imageLoads) core.Node {
		colors := ui.ColorsOf(wcx)
		var charts []*uiflow.State
		chart := func(i int) *uiflow.State {
			for len(charts) <= i {
				charts = append(charts, &uiflow.State{})
			}
			return charts[i]
		}
		board, _ := flowBoard(wcx, func() flowfile.File { return f }, func() assets { return pics }, chart, func() float64 { return 1 }, nil, "export-flows")
		return core.View{
			Ref:       ref,
			TestID:    "export-target",
			OnLayout:  func(core.Bounds) { onReady() },
			Style:     core.Style{Width: core.Pt(winSize.Width), Height: core.Pt(winSize.Height), Padding: core.All(exportFlowPadding), AlignItems: core.AlignStart, Overflow: core.Hidden},
			StyleFunc: ui.Filled(colors.Background),
			Children:  []core.Node{board},
		}
	}, func(data []byte, err error) {
		done(data, winSize, err)
	})
}

func (e *Editor) enqueueCapture(run func(release func())) {
	if e.capturing {
		e.captures = append(e.captures, run)
		return
	}
	e.capturing = true
	run(e.finishCapture)
}

func (e *Editor) finishCapture() {
	if len(e.captures) > 0 {
		next := e.captures[0]
		e.captures = e.captures[1:]
		next(e.finishCapture)
		return
	}
	e.capturing = false
}

// captureStrip is how far a capture's panel reaches into a display beside what it draws.
const captureStrip = core.Points(1)

// captureFrame is where a capture of size draws unseen: just outside one of the displays, the sharpest it can, and outside all of them. The frame is wider than size by a strip that stays empty and alone reaches into the display, as the system composites glass and blurs only in a window that some display shows. at is where in the frame the drawing goes.
func captureFrame(displays []core.DisplayInfo, size core.Size) (frame desktop.WindowFrame, at core.Point) {
	displays = slices.Clone(displays)
	slices.SortStableFunc(displays, func(a, b core.DisplayInfo) int { return cmp.Compare(b.Scale, a.Scale) })
	overlaps := func(o core.Point) bool {
		return slices.ContainsFunc(displays, func(d core.DisplayInfo) bool {
			f := d.Frame
			return o.X < f.Origin.X+f.Size.Width && f.Origin.X < o.X+size.Width && o.Y < f.Origin.Y+f.Size.Height && f.Origin.Y < o.Y+size.Height
		})
	}
	for _, d := range displays {
		f := d.Frame
		if o := (core.Point{X: f.Origin.X - size.Width, Y: f.Origin.Y}); !overlaps(o) {
			return desktop.WindowFrame{Move: true, X: o.X, Y: o.Y, Width: size.Width + captureStrip, Height: size.Height}, core.Point{}
		}
		if o := (core.Point{X: f.Origin.X + f.Size.Width, Y: f.Origin.Y}); !overlaps(o) {
			return desktop.WindowFrame{Move: true, X: o.X - captureStrip, Y: o.Y, Width: size.Width + captureStrip, Height: size.Height}, core.Point{X: captureStrip}
		}
	}
	return desktop.WindowFrame{Move: true, X: -20000, Y: -20000, Width: size.Width + captureStrip, Height: size.Height}, core.Point{}
}

// captureUnseen mounts build in a temporary panel the user neither sees nor loses the focus to, captures targetRef to PNG once it is laid out and the images counted in loads have loaded, closes the panel, and invokes done. Wayland places no windows, so there the panel shows for as long as the capture takes.
func (e *Editor) captureUnseen(size core.Size, build func(wcx *core.Scope, ref *core.Ref, onReady func(), loads *imageLoads) core.Node, done func([]byte, error)) {
	e.enqueueCapture(func(release func()) {
		var win *core.Window
		finished := false
		finish := func(data []byte, err error) {
			if finished {
				return
			}
			finished = true
			if win != nil {
				win.Close()
			}
			release()
			done(data, err)
		}

		var targetRef core.Ref
		loads := &imageLoads{}
		started := false
		frame, at := captureFrame(desktop.Monitors(e.cx), size)
		win = desktop.OpenPanel(e.cx, desktop.PanelOptions{
			Frame:         frame,
			Transparent:   true,
			NoActivate:    true,
			NoAnimation:   true,
			PointerEvents: desktop.WindowPointerNone,
		}, func(wcx *core.Scope) core.Node {
			var attempt func(int)
			attempt = func(n int) {
				if finished || wcx.Disposed() {
					return
				}
				capture := func(cb func([]byte, error)) {
					if e.captureFn != nil {
						e.captureFn(wcx, &targetRef, size, cb)
						return
					}
					wcx.Capture(&targetRef, cb)
				}
				capture(func(data []byte, err error) {
					if err != nil && desktop.IsAvailable(wcx) && n < exportCaptureRetries {
						time.AfterFunc(exportCaptureDelay, func() {
							wcx.Post(func() { attempt(n + 1) })
						})
						return
					}
					finish(data, err)
				})
			}
			trigger := func() {
				if started || finished {
					return
				}
				started = true
				limit := exportImageWait
				if loads.models {
					limit = modelWait
				}
				loads.wait(wcx, limit, func() {
					if desktop.IsAvailable(wcx) {
						// Give the native window compositor one brief tick to paint its first frame.
						time.AfterFunc(exportCaptureDelay, func() {
							wcx.Post(func() { attempt(0) })
						})
						return
					}
					wcx.Post(func() { attempt(0) })
				})
			}
			// Fallback in case OnLayout does not fire before the next post.
			wcx.Post(func() { wcx.Post(trigger) })
			return core.View{
				Style:    core.Style{Position: core.Absolute, Left: core.Pt(at.X), Top: core.Pt(at.Y)},
				Children: []core.Node{build(wcx, &targetRef, trigger, loads)},
			}
		})
		if win == nil {
			finish(nil, core.Unavailable("capture window is unavailable on this platform"))
			return
		}
		win.Show()
	})
}

func exportFileStem(docPath string, f flowfile.File, index int, element string) string {
	base := strings.TrimSuffix(pathpkg.Base(filepath.ToSlash(docPath)), ".scenra")
	if base == "" {
		base = "scenra"
	}
	if f.Kind == flowfile.Chart {
		if index >= 0 && index < len(f.Flows) && f.Flows[index].ID != "" && len(f.Flows) > 1 {
			base += "-" + f.Flows[index].ID
		}
		return base
	}
	if index >= 0 && index < len(f.Screens) && f.Screens[index].ID != "" && f.Several() {
		base += "-" + f.Screens[index].ID
	}
	if element != "" {
		base += "-" + element
	}
	return base
}

func sanitizeExportName(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "export"
	}
	return out
}

// imageLoads counts the images of a capture that have not loaded yet, so that it does not capture an image before its pixels arrive. Its methods run on the UI goroutine.
type imageLoads struct {
	pending int
	// models says some are pictures of 3D models, which take longer.
	models bool
	then   func()
}

// add counts one image more and returns its OnLoadEnd, which counts it as loaded, once, after it loads or fails; nil on a nil imageLoads, as drawings other than captures have.
func (l *imageLoads) add() func() {
	if l == nil {
		return nil
	}
	l.pending++
	ended := false
	return func() {
		if ended {
			return
		}
		ended = true
		l.pending--
		if l.pending == 0 {
			l.release()
		}
	}
}

// addModel is add for the picture of a 3D model, which counts as loaded once it is rendered.
func (l *imageLoads) addModel() func() {
	if l != nil {
		l.models = true
	}
	return l.add()
}

// wait runs then once no image counted is loading, or after limit, so that an image whose load never ends does not hold the capture.
func (l *imageLoads) wait(cx *core.Scope, limit time.Duration, then func()) {
	if l.pending == 0 {
		then()
		return
	}
	l.then = then
	time.AfterFunc(limit, func() { cx.Post(l.release) })
}

// release runs the function waiting, if any, once.
func (l *imageLoads) release() {
	if then := l.then; then != nil {
		l.then = nil
		then()
	}
}
