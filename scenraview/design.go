package scenraview

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base/camera"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

// componentColor outlines a use of a component, telling it from the
// design's own elements.
var componentColor = core.RGB(0x9810fa)

// designFitMargin keeps a fitted design from the pane's edges.
const designFitMargin = 32

// captionRoom is the room above each design of a file of several that
// its caption takes at full size, and captionSize the caption's font
// size on screen, the same at any zoom.
const (
	captionRoom = 36
	captionSize = 13
)

// screenLayout is where each design of f is in the plane, packed
// f.Spacing() apart under their captions, and the size of the whole, 0
// for a file of one, which is as large as it lays out; designs filling
// outlets are as large as hosted says.
func screenLayout(f flowfile.File, hosted map[int]hosting) ([]core.Point, core.Size) {
	if !f.Several() {
		return []core.Point{{}}, core.Size{}
	}
	sizes := make([]core.Size, len(f.Screens))
	for i := range f.Screens {
		w, h := sizeOf(f, i, hosted)
		sizes[i] = core.Size{Width: core.Points(w), Height: core.Points(h)}
	}
	return packDesigns(sizes, f.Spacing())
}

// packDesigns is where designs of sizes are in the plane, packed spacing
// apart under their captions, and the size of the whole.
func packDesigns(sizes []core.Size, spacing int) ([]core.Point, core.Size) {
	boxes := make([]core.Size, len(sizes))
	for i, s := range sizes {
		boxes[i] = core.Size{Width: s.Width, Height: s.Height + captionRoom}
	}
	at, total := pack(boxes, core.Points(spacing))
	for i := range at {
		at[i].Y += captionRoom
	}
	return at, total
}

// screenBounds is the frame of the design of f at index i in the plane,
// laid out at origin; a component of no width or height is as large as
// it laid out, in measured, and a design filling an outlet as hosted
// says.
func screenBounds(f flowfile.File, i int, origin core.Point, measured map[int]core.Size, hosted map[int]hosting) core.Bounds {
	w, h := sizeOf(f, i, hosted)
	size := core.Size{Width: core.Points(w), Height: core.Points(h)}
	if w == 0 {
		size.Width = measured[i].Width
	}
	if h == 0 {
		size.Height = measured[i].Height
	}
	return core.Bounds{Origin: origin, Size: size}
}

// caption names a design of a file of several over its top left corner,
// its size on screen the same at any zoom unless it would then take more
// than room, the room above at in the plane, and cover what is above.
func caption(cx *core.Scope, text string, at core.Point, width int, room core.Points, zoom func() float64) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{Content: text, MaxLines: 1, PointerEvents: core.PointerEventsNone,
		StyleFunc: func() core.Style {
			k := captionScale(zoom(), room)
			return core.Style{Position: core.Absolute, Left: core.Pt(at.X), Top: core.Pt(at.Y - core.Points(captionGap*k) - captionHeight),
				Width: core.Pt(core.Points(float64(width) / k)), Height: core.Pt(captionHeight), FontSize: captionSize, LineHeight: captionHeight,
				FontWeight: ui.Medium, Color: colors.Muted(), Transform: core.Transform{Scale: float32(k)},
				TransformOrigin: core.ObjectPosition{X: core.PositionAxis{Offset: core.Pt(0)}, Y: core.PositionAxis{Offset: core.Pct(100)}}}
		}}
}

// captionGap is the room between a caption and its design on screen, and
// captionHeight the caption's height there.
const (
	captionGap    = 6
	captionHeight = captionSize * 1.6
)

// captionScale is how much a caption grows in the plane at zoom: as much
// as keeps its size on screen, but no more than fits it and its gap in
// room.
func captionScale(zoom float64, room core.Points) float64 {
	return min(1/zoom, float64(room)/(captionGap+captionHeight))
}

// lookDeps lists the components, image assets and designs a file's rendering
// actually depends on, so unrelated asset churn (such as Kiln writing turntable
// frames under assets/models/) does not remount the design canvas.
type lookDeps struct {
	parts      map[string]struct{}
	assets     map[string]struct{}
	designs    map[string]struct{}
	allDesigns bool
}

// collectLookDeps walks f, the components it uses transitively, its outlet
// hosts and any designs currently shown in its outlets to collect the exact
// components, image, video and model assets, posters included, and designs whose changes affect rendering.
func collectLookDeps(name string, f flowfile.File, parts components, ds designs, shown fills) lookDeps {
	deps := lookDeps{
		parts:   map[string]struct{}{},
		assets:  map[string]struct{}{},
		designs: map[string]struct{}{},
	}
	walkedParts := map[string]bool{}
	var walkEls func(els []flowfile.Element)
	addAttrs := func(attrs map[string]string) {
		for k, v := range attrs {
			if k == "src" || k == "poster" || k == "anim" || strings.HasSuffix(k, ".src") || strings.HasSuffix(k, ".poster") || strings.HasSuffix(k, ".anim") {
				if p, ok := flowfile.AssetPath(v); ok {
					deps.assets[p] = struct{}{}
				}
			}
		}
	}
	addPart := func(pName string) {
		deps.parts[pName] = struct{}{}
		if walkedParts[pName] {
			return
		}
		walkedParts[pName] = true
		if part, ok := parts[pName]; ok {
			walkEls(part.UI)
			for _, v := range part.Variants {
				addAttrs(v.Attrs)
			}
		}
	}
	walkEls = func(els []flowfile.Element) {
		for _, el := range els {
			addAttrs(el.Attrs)
			switch el.Kind {
			case "use":
				addPart(el.Text)
			case "box":
				if el.Attr("outlet") != "" {
					deps.allDesigns = true
				}
			}
			walkEls(el.Children)
		}
	}
	walkFile := func(file flowfile.File) {
		for _, s := range file.Screens {
			walkEls(s.UI)
			for _, v := range s.Variants {
				addAttrs(v.Attrs)
			}
		}
	}
	walkFile(f)
	withSelf := ds.with(name, f)
	for i := range f.Screens {
		if _, in := f.HostOf(i); !in {
			continue
		}
		hops, msg := withSelf.hosts(place{name, i})
		if msg != "" {
			// Host chain is currently broken; track all designs so adding a
			// missing host redraws.
			deps.allDesigns = true
			continue
		}
		for _, h := range hops {
			deps.designs[h.name] = struct{}{}
			if hf, ok := withSelf[h.name]; ok && h.index < len(hf.Screens) {
				walkEls(hf.Screens[h.index].UI)
			}
		}
	}
	for _, stack := range shown {
		if len(stack) == 0 {
			continue
		}
		top := stack[len(stack)-1]
		deps.designs[top.name] = struct{}{}
		if sf, ok := withSelf[top.name]; ok && top.index < len(sf.Screens) {
			walkEls(sf.Screens[top.index].UI)
		}
	}
	return deps
}

// collectPartsAssets returns the image, video and model asset paths, posters included, referenced by any component
// in parts (including variants).
func collectPartsAssets(parts components) map[string]struct{} {
	out := map[string]struct{}{}
	addAttrs := func(attrs map[string]string) {
		for k, v := range attrs {
			if k == "src" || k == "poster" || k == "anim" || strings.HasSuffix(k, ".src") || strings.HasSuffix(k, ".poster") || strings.HasSuffix(k, ".anim") {
				if p, ok := flowfile.AssetPath(v); ok {
					out[p] = struct{}{}
				}
			}
		}
	}
	var walkEls func(els []flowfile.Element)
	walkEls = func(els []flowfile.Element) {
		for _, el := range els {
			addAttrs(el.Attrs)
			walkEls(el.Children)
		}
	}
	for _, part := range parts {
		walkEls(part.UI)
		for _, v := range part.Variants {
			addAttrs(v.Attrs)
		}
	}
	return out
}

func samePart(x, y flowfile.Part) bool {
	return x.Path == y.Path && flowfile.FormatUI(x.UI) == flowfile.FormatUI(y.UI) && slices.EqualFunc(x.Variants, y.Variants, func(v, w flowfile.Variant) bool {
		return v.ID == w.ID && maps.Equal(v.Attrs, w.Attrs)
	})
}

func sameComponentsFor(a, b components, names map[string]struct{}) bool {
	for name := range names {
		x, okA := a[name]
		y, okB := b[name]
		if okA != okB || (okA && !samePart(x, y)) {
			return false
		}
	}
	return true
}

func sameAsset(x, y asset) bool {
	return x.stamp == y.stamp && slices.Equal(x.lent, y.lent)
}

// sameAssetsFor reports whether a and b agree on all assets but images and 3D
// models (locales, variables, fonts) and on every one of those in used, ignoring
// unrelated files.
func sameAssetsFor(a, b assets, used map[string]struct{}) bool {
	for p := range used {
		x, okA := a[p]
		y, okB := b[p]
		if okA != okB || (okA && !sameAsset(x, y)) {
			return false
		}
	}
	for k, x := range a {
		if flowfile.IsAsset(k) || flowfile.IsModel(k) || flowfile.IsCutscene(k) {
			continue
		}
		if y, ok := b[k]; !ok || !sameAsset(x, y) {
			return false
		}
	}
	for k := range b {
		if flowfile.IsAsset(k) || flowfile.IsModel(k) || flowfile.IsCutscene(k) {
			continue
		}
		if _, ok := a[k]; !ok {
			return false
		}
	}
	return true
}

func sameDesignsFor(a, b designs, names map[string]struct{}, all bool) bool {
	if all {
		return sameDesigns(a, b)
	}
	for name := range names {
		x, okA := a[name]
		y, okB := b[name]
		if okA != okB || (okA && x.Format() != y.Format()) {
			return false
		}
	}
	return true
}

// lookOf is what a design is drawn from: its text, and the components,
// pictures and the designs it may use or fill.
type lookOf struct {
	text    string
	name    string
	doc     flowfile.File
	parts   components
	assets  assets
	designs designs
	deps    lookDeps
}

func sameLook(a, b lookOf) bool {
	if a.text != b.text || a.name != b.name {
		return false
	}
	return sameComponentsFor(a.parts, b.parts, a.deps.parts) &&
		sameAssetsFor(a.assets, b.assets, a.deps.assets) &&
		sameDesignsFor(a.designs, b.designs, a.deps.designs, a.deps.allDesigns)
}

// designPane is the designs of the file shown on the canvas, packed under
// their captions when there are several, with its zoom
// tools, played as the app would be. A layer over the designs takes the
// pointer and finds the element under it itself, so what a press means is
// decided in one place: an outline marks the element the pointer is over, pressing an
// element with a tap plays it, as do those it holds, and pressing another
// selects it, as secondary clicking or Alt-pressing does one with a tap,
// and pressing around it clears the selection. What can be tapped glows a
// moment as a design shows or is read again, and again from the toolbar,
// and with it the tags of the elements with notes.
func designPane(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	c := &camera.State{}
	// measured are the sizes the designs laid out at, by index, and pane
	// the pane's.
	measured := map[int]core.Size{}
	pane := core.NewSignal(cx, core.Size{})
	// toolbar is how far the tools reach into the pane from its top, and content the size of the designs drawn, which fitting keeps clear of the tools and the composer.
	toolbar, content := core.NewSignal(cx, core.Points(0)), core.NewSignal(cx, core.Size{})
	pc := &paneCamera{state: c, size: pane.GetUntracked, content: content.GetUntracked,
		room: func() (core.Points, core.Points) { return toolbar.GetUntracked(), e.covered.GetUntracked() }}
	pc.mount(cx, &e.designCanvas)
	cx.Effect(func() {
		pane.Get()
		content.Get()
		toolbar.Get()
		e.covered.Get()
		cx.Post(pc.refit)
	})
	play := newPlayer(cx, func() string { return e.designName(e.cur().path) })
	// A design is drawn again only when it, a component, picture, locale,
	// variable or host design it actually depends on changes.
	look := core.NewMemoFunc(cx, func() lookOf {
		d := e.cur()
		f := d.doc.Get()
		name := e.designName(d.path)
		parts, pics, ds := e.parts.Get(), e.assets.Get(), e.designs.Get()
		deps := collectLookDeps(name, f, parts, ds, play.shown.Get())
		// A model turned keeps its drawing, which follows its camera, where each is drawn once from this file; an outlet or a variant beside it draws from it again.
		text := f.Format()
		if !deps.allDesigns && (f.Kind != flowfile.Component || len(f.Screens) > 0 && len(f.Screens[0].Variants) == 0 && len(modesBeside(f, 0, pics)) == 0) {
			text = drawnText(f)
		}
		return lookOf{text: text, name: name, doc: f, parts: parts, assets: pics, designs: ds, deps: deps}
	}, sameLook)
	// The outlets play the folder's designs, the one shown as it is here.
	play.designs = func() designs {
		lk := look.Get()
		return lk.designs.with(lk.name, lk.doc)
	}
	// hosted are the outlets the designs filling them lay out at, by the
	// designs' index.
	hosted := core.NewSignalFunc(cx, map[int]hosting(nil), maps.Equal[map[int]hosting])
	hovered := core.NewSignal(cx, "")
	// tappable says the pointer is over an element pressing which plays a
	// tap.
	tappable := core.NewSignal(cx, false)
	// Another file shows its tabs at their first.
	shown := core.NewMemo(cx, e.cur)
	cx.Effect(func() {
		shown.Get()
		core.Untracked(cx, func() bool {
			play.tabs.Set(nil)
			play.shown.Set(nil)
			hosted.Set(nil)
			return true
		})
	})
	// It shows fitted, or the design a tap opened in it.
	cx.Effect(func() {
		shown.Get()
		e.focus.Get()
		cx.Post(func() {
			f := e.shown().doc.GetUntracked()
			id := e.focus.GetUntracked().id
			i, ok := f.Screen(id)
			if id == "" || !ok || !f.Several() {
				pc.fit()
				return
			}
			origins, _ := screenLayout(f, hosted.GetUntracked())
			b := screenBounds(f, i, origins[i], measured, hosted.GetUntracked())
			b.Origin.Y -= captionRoom
			b.Size.Height += captionRoom
			pc.fitBounds(b)
		})
	})
	// glow is the opacity of the layer marking the elements with a tap.
	glow := core.NewAnimatedValue(cx, 0)
	var glowing *core.AnimationRun
	flash := func() {
		if glowing != nil {
			glowing.Stop()
		}
		glow.Set(0)
		glowing = cx.StartAnimation(core.Sequence(
			core.Timing(glow, 1, core.TimingConfig{Duration: 150 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}),
			core.Delay(900*time.Millisecond),
			core.Timing(glow, 0, core.TimingConfig{Duration: 450 * time.Millisecond, Easing: core.BezierEasing(core.EaseIn)}),
		), nil)
	}
	cx.Effect(func() {
		shown.Get()
		e.reloads.Get()
		cx.Post(flash)
	})
	// turn is the model the user is turning.
	turn := core.NewSignal(cx, turning{})
	editState := newCanvasEditState(cx, e)
	canvasBindShortcuts(cx, e, nil)
	sel := selection{
		live:       true,
		models:     e.opts.Models,
		canvasEdit: canvasHooksFor(e, editState),
		turning:    func() string { return turn.Get().key },
		camera: func(key string, el flowfile.Element) flowfile.Camera {
			if t := turn.Get(); t.key == key {
				return t.camera
			}
			if now, ok := elementOf(e.cur().doc.Get(), key); ok && now.Kind == el.Kind {
				return now.Camera()
			}
			return el.Camera()
		},
		bare:     e.OutlinesHidden,
		selected: func() string { return e.cur().element.Get() },
		choose: func(path string) {
			e.shown().element.Set(path)
		},
		tap: func(t flowfile.Tap, screen int, outlet string) {
			switch t.Action {
			case flowfile.TapOpen:
				if e.PreviewMode() && e.previewState != nil {
					name, id := t.Opens()
					target := name
					if id != "" {
						target += "#" + id
					}
					e.previewState.Push(target, "push")
				}
				if !play.open(t, screen) {
					e.tapOpen(t, screen)
				}
			case flowfile.TapClose:
				if e.PreviewMode() && e.previewState != nil {
					e.previewState.Pop()
				}
				if t.Target == "" {
					if !play.close(outlet) {
						e.tapClose()
					}
					break
				}
				// A design it shows in closes: an outlet's goes back, and
				// the one drawn returns to what opened it, its outlets
				// showing their own elements when it opens again.
				key, ok := play.closing(t, screen, outlet)
				switch {
				case !ok:
				case key != "":
					play.close(key)
				case len(e.trail) > 0:
					play.forget(screen)
					e.tapClose()
				}
			case flowfile.TapTab:
				play.showTab(t.Target, screen)
			}
		},
		frames:  map[string]frame{},
		laidOut: core.NewSignal(cx, 0),
		play:    play,
	}
	laidOutPending := false
	sel.onLaidOut = func() {
		if laidOutPending {
			return
		}
		laidOutPending = true
		cx.Post(func() {
			laidOutPending = false
			sel.laidOut.Update(func(n int) int { return n + 1 })
		})
	}
	// usedAt is the component the element at key of the file shown uses,
	// and whether it is a use of one.
	usedAt := func(key string) (flowfile.Part, bool) {
		el, ok := elementOf(e.cur().doc.Get(), key)
		if !ok || el.Kind != "use" {
			return flowfile.Part{}, false
		}
		return look.Get().parts.find(el.Text)
	}
	// A use opens its component's file.
	sel.enter = func(key string) bool {
		part, ok := usedAt(key)
		if !ok || part.Path == "" {
			return false
		}
		e.open(e.tree().joinRel(e.root.GetUntracked(), part.Path))
		return true
	}
	// mark outlines the element at path, its line width points on screen
	// at any zoom, in the component color for a use of a component.
	mark := func(path func() string, width float64, testID string) core.Node {
		return core.View{TestID: testID, PointerEvents: core.PointerEventsNone,
			StyleFunc: func() core.Style {
				sel.laidOut.Get()
				b, ok := sel.bounds(path())
				if !ok {
					return core.Style{Display: core.DisplayNone}
				}
				w := core.Points(width / c.Zoom())
				color := colors.Accent()
				if _, ok := usedAt(path()); ok {
					color = componentColor
				}
				return core.Style{Position: core.Absolute, Left: core.Pt(b.Origin.X - w), Top: core.Pt(b.Origin.Y - w),
					Width: core.Pt(b.Size.Width + 2*w), Height: core.Pt(b.Size.Height + 2*w), BorderWidth: w, BorderColor: color}
			}}
	}
	selected := mark(sel.selected, 2, "design-selected")
	hover := mark(func() string {
		if p := hovered.Get(); p != sel.selected() {
			return p
		}
		return ""
	}, 1, "design-hovered")
	// allTaps are the keys of the elements of f's designs with a tap.
	allTaps := func(sel selection, f flowfile.File) []string {
		var out []string
		for i, s := range f.Screens {
			out = append(out, sel.taps(s.UI, sel.top(i), nil)...)
		}
		return out
	}
	// taps mark the elements with a tap that show while glow is up.
	taps := func(s flowfile.File) core.Node {
		return core.View{TestID: "design-taps", PointerEvents: core.PointerEventsNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
				Animated: &core.AnimatedStyle{Opacity: glow}},
			Children: []core.Node{core.Dynamic(func(*core.Scope) core.Node {
				var out core.Group
				for _, key := range allTaps(sel, s) {
					out = append(out, core.View{TestID: "design-tap-" + key, StyleFunc: func() core.Style {
						sel.laidOut.Get()
						b, ok := sel.bounds(key)
						if !ok {
							return core.Style{Display: core.DisplayNone}
						}
						w := core.Points(1.5 / c.Zoom())
						return core.Style{Position: core.Absolute, Left: core.Pt(b.Origin.X), Top: core.Pt(b.Origin.Y),
							Width: core.Pt(b.Size.Width), Height: core.Pt(b.Size.Height), BorderWidth: w,
							CornerRadius: core.Points(4 / c.Zoom()), Background: colors.Accent().Faded(.18), BorderColor: colors.Accent()}
					}})
				}
				return out
			})}}
	}
	// hasTaps says an element of the designs has a tap, in any panel.
	hasTaps := func() bool {
		return len(allTaps(selection{parts: look.Get().parts, fills: play.fill}, e.cur().doc.Get())) > 0
	}
	// targetAt is the element of the designs at a point of them, the tap
	// pressing there plays and the index of its design.
	targetAt := func(at core.Point) (string, *flowfile.Tap, int, string) {
		s := e.cur().doc.Get()
		for i := range s.Screens {
			if i >= len(sel.origins) {
				break
			}
			b := screenBounds(s, i, sel.origins[i], measured, hosted.Get())
			if at.X >= b.Origin.X && at.Y >= b.Origin.Y && at.X < b.Origin.X+b.Size.Width && at.Y < b.Origin.Y+b.Size.Height {
				path, tap, outlet := target(sel.hits(s.Screens[i].UI, sel.top(i), nil, sel.origins[i], at))
				return path, tap, i, outlet
			}
		}
		return "", nil, 0, ""
	}
	// A changed design is laid out afresh, the pointer over nothing until
	// it moves.
	cx.Effect(func() {
		look.Get()
		hovered.Set("")
		tappable.Set(false)
	})
	picture := core.Dynamic(func(cx *core.Scope) core.Node {
		previewing := e.PreviewMode()
		sel.parts, sel.assets = look.Get().parts, look.Get().assets
		sel.wireframe, sel.zoom = e.Wireframe(), c.Zoom
		sel.interactive = previewing
		if previewing {
			sel.previewState = e.previewState
		} else {
			sel.previewState = nil
		}
		shownLocale := e.shownLocale(cx)
		sel.locale = func() string { return e.shownLocale(cx) }
		sel.appearance = e.DesignTheme()
		sel.isView = isViewFile(e.rel(core.Untracked(cx, e.cur).path))
		// What the outlets show draws again as it changes, and the
		// designs filling outlets as their outlets lay out.
		shown, ds := play.shown.Get(), play.designs()
		sel.hosted = hosted.Get()
		sel.fills = func(key string) ([]flowfile.Element, bool) { return fillOf(shown, ds, key) }
		s := core.Untracked(cx, func() flowfile.File { return e.cur().doc.Get() })
		clear(sel.frames)
		play.scan(s.Screens, sel.parts, sel.top)
		if !slices.ContainsFunc(s.Screens, func(s flowfile.Screen) bool { return len(s.UI) > 0 }) {
			return core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 10}, Children: []core.Node{
				ui.Icon(lucide.PanelsTopLeft, 28, colors.Muted),
				core.Text{Content: tr.DesignEmpty(), Style: core.Style{FontSize: 13, LineHeight: 19, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(320)},
					StyleFunc: ui.Colored(colors.Muted)}}}
		}
		origins, total := screenLayout(s, sel.hosted)
		sel.origins = origins
		clear(measured)
		// framed records the size a design laid out at.
		framed := func(i int, view core.Node) core.Node {
			return core.View{OnLayout: func(b core.Bounds) { measured[i] = b.Size }, Children: []core.Node{view}}
		}
		var style core.Style
		// The designs, with their marks, stay unseen until the outlets
		// they fill lay out, rather than showing a moment at their
		// devices' sizes.
		file := e.designName(core.Untracked(cx, e.cur).path)
		for i := range s.Screens {
			if _, ok := sel.hosted[i]; ok {
				continue
			}
			if _, in := s.HostOf(i); in {
				if hops, msg := ds.hosts(place{file, i}); msg == "" && len(hops) > 0 {
					style.Opacity = core.Alpha(0)
				}
			}
		}
		var screens []core.Node
		if !s.Several() {
			// A component's variants show beside it.
			still := stillSelection(cx, s.Screens, sel.parts, sel.assets)
			still.bare = sel.bare
			still.wireframe = sel.wireframe
			still.zoom = sel.zoom
			still.live, still.models = sel.live, sel.models
			still.locale = sel.locale
			still.appearance = sel.appearance
			screens = []core.Node{withVariants(cx, s, 0, framed(0, screenView(cx, s, 0, sel)), still)}
		} else {
			style.Width, style.Height = core.Pt(total.Width), core.Pt(total.Height)
			for i, screen := range s.Screens {
				w, _ := sizeOf(s, i, sel.hosted)
				name := sel.assets.named(shownLocale, screen.Key, screen.Name)
				if name == "" {
					name = screen.ID
				}
				screens = append(screens, caption(cx, name, origins[i], w, captionRoom+core.Points(s.Spacing()), c.Zoom),
					core.View{TestID: "screen-" + screen.ID, Style: core.Style{Position: core.Absolute, Left: core.Pt(origins[i].X), Top: core.Pt(origins[i].Y)},
						Children: []core.Node{framed(i, screenView(cx, s, i, sel))}})
			}
		}
		// During live preview, pointer events reach rendered controls, scrolls,
		// overlays, charts, and tables directly; otherwise the camera's pointer
		// layer takes events for edit-mode selection.
		pe := core.PointerEventsNone
		if previewing {
			pe = core.PointerEventsAuto
			_ = SpringFromMotion(readProjectMotion(e), "reveal")
		}
		gridOverlay := canvasLayoutGridOverlay(cx, e, s, origins, measured, sel.hosted)
		extra := append([]core.Node{taps(s), gridOverlay}, notePins(cx, s, sel, c.Zoom, glow)...)
		if !previewing {
			extra = append(extra, hover, selected)
			for _, mk := range e.multiSelected.Get() {
				if mk != "" && mk != sel.selected() {
					extra = append(extra, mark(func() string { return mk }, 1.5, "design-multi-selected"))
				}
			}
		}
		return core.View{TestID: "design", Style: style, PointerEvents: pe,
			Children: append(screens, extra...)}
	})
	tool := func(icon func() *core.SVG, label string, press func(), testID string) core.Node {
		return ui.IconButton{Icon: icon, Label: label, OnPress: press, TestID: testID}
	}
	// A design a tap opened goes back to the one that opened it.
	tools := []core.Node{core.Show{When: e.CanGoBack, Then: func(*core.Scope) core.Node {
		return tool(lucide.ArrowLeft, tr.Back(), e.Back, "design-back")
	}}}
	tools = append(tools, zoomTools(cx, e, pc, "design-", nil)...)
	tools = append(tools,
		ui.IconButton{Icon: lucide.Frame, Label: tr.Wireframe(), Tooltip: keyed(cx, tr.Wireframe(), e.opts.Keys.Wireframe), Selected: e.Wireframe, OnPress: e.ToggleWireframe, TestID: "design-wireframe"},
		designLocaleTool(cx, e, "design"),
		designThemeTool(cx, e, "design"),
		designExportTool(cx, e),
		canvasSoloToolbar(cx, e, &sel),
		core.Show{When: func() bool { return hasTaps() || len(e.cur().doc.Get().Notes()) > 0 }, Then: func(*core.Scope) core.Node {
			return tool(lucide.MousePointerClick, tr.ShowTaps(), flash, "design-show-taps")
		}},
		canvasQuickCreateToolbar(cx, e),
	)
	bar := canvasToolbar(cx, toolbar, tools...)
	// The camera hands the pointer on at points of the designs: a press
	// plays a tap, unless Alt is held, or selects, a double press on a use
	// opens its component's file, and empty space leaves a double press
	// to zoom.
	press := func(at core.Point, ev core.PressEvent) bool {
		if e.PreviewMode() {
			return false
		}
		path, tap, screen, outlet := targetAt(at)
		if ev.Clicks >= 2 && editState.handleDoublePress(e, path, tap != nil, ev.Modifiers.Alt) {
			return true
		}
		if ev.Clicks >= 2 && (tap == nil || ev.Modifiers.Alt) && sel.enter(path) {
			return true
		}
		if tap != nil && !ev.Modifiers.Alt {
			sel.tap(*tap, screen, outlet)
			return true
		}
		if ev.Modifiers.Shift && path != "" {
			canvasToggleMultiSelect(e, path)
			return true
		}
		e.multiSelected.Set(nil)
		sel.choose(path)
		return path != ""
	}
	pointAt := func(at core.Point, over bool) {
		if e.PreviewMode() {
			return
		}
		path, tap := "", (*flowfile.Tap)(nil)
		if over {
			path, tap, _, _ = targetAt(at)
		}
		cx.Batch(func() {
			hovered.Set(path)
			tappable.Set(tap != nil)
		})
	}
	sized := core.View{OnLayout: func(b core.Bounds) { content.Set(b.Size) }, Children: []core.Node{picture}}
	modelBounds := func(key string) (core.Bounds, bool) {
		sel.laidOut.Get()
		return sel.bounds(key)
	}
	turner := modelTurner(cx, e, turn, func(src string) bool {
		p, ok := flowfile.AssetPath(src)
		_, there := look.Get().assets[p]
		return ok && there && flowfile.IsModel(p)
	}, modelBounds)
	editOverlay := core.Show{
		When: func() bool { return !e.PreviewMode() },
		Then: func(cx *core.Scope) core.Node {
			return canvasEditOverlay(cx, e, editState, hovered.Get, nil, modelBounds, c.Zoom)
		},
	}
	canvas := camera.View{TestID: "design-camera", State: c, Content: core.View{Children: []core.Node{sized, turner, editOverlay}}, OnPress: press, OnHover: pointAt, FitMargin: designFitMargin, MinZoom: minZoom, MaxZoom: maxZoom, Style: overflowing,
		Cursor: func() core.Cursor {
			if tappable.Get() {
				return core.CursorPointer
			}
			return core.CursorAuto
		},
		Children: []core.Node{bar}}
	return core.View{Style: ui.FillRest, NoFocus: true,
		OnLayout: func(b core.Bounds) { pane.Set(b.Size) }, Children: []core.Node{backdrop(e, colors.Inset), hostsOf(cx, e, look, hosted), withMenu(canvas, elementMenu(e, hovered.GetUntracked, tappable.GetUntracked, sel.choose))}}
}

// withMenu has a pane's canvas hear secondary clicks with menu, unless
// it is nil. The camera passes them on unmoved, so menu reads what the
// pointer is over from the hovering the camera hands on, which leaves
// what is over the camera's tools.
func withMenu(canvas core.Node, menu func(core.ContextMenuEvent)) core.Node {
	if menu == nil {
		return canvas
	}
	return core.View{Style: ui.FillRest, OnContextMenu: menu, Children: []core.Node{canvas}}
}

// elementMenu handles secondary clicks on the design canvas: it selects
// a tappable element (whose primary click plays its tap) and tells the
// editor's host of a click on any element when OnElementMenu is set.
func elementMenu(e *Editor, hovered func() string, tappable func() bool, choose func(string)) func(core.ContextMenuEvent) {
	return func(ev core.ContextMenuEvent) {
		path := hovered()
		if path != "" && tappable() {
			choose(path)
		}
		if e.opts.OnElementMenu != nil {
			if screen, p, ok := splitKey(path); ok {
				e.opts.OnElementMenu(ElementMenuEvent{Design: screen, Path: p, At: ev.PagePosition, Modifiers: ev.Modifiers})
			}
		}
	}
}

// unseen holds views laid out but neither seen, pressed nor heard by
// assistive technology.
func unseen(testID string, kids []core.Node) core.Node {
	return core.View{TestID: testID, PointerEvents: core.PointerEventsNone, AccessibilityElementsHidden: func() bool { return true },
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Opacity: core.Alpha(0)}, Children: kids}
}

// hostsOf lays out, unseen, the designs holding those of the file shown
// that fill outlets, and keeps how each outlet lays out in hosted, which
// the designs filling them take.
func hostsOf(cx *core.Scope, e *Editor, look *core.Memo[lookOf], hosted *core.Signal[map[int]hosting]) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		lk := look.Get()
		d := core.Untracked(cx, e.cur)
		name, f := e.designName(d.path), d.doc.GetUntracked()
		ds := lk.designs.with(name, f)
		return unseen("design-hosts", outletHosts(cx, ds, name, f, lk.parts, lk.assets, hosted))
	})
}

// outletHosts are the views of the designs holding those of f, named
// name, that fill outlets, found in ds, each showing the design in its
// outlet, to lay out unseen, keeping how the outlet of each design, by
// its index, lays out in hosted. A host whose outlet does not lay out, as
// one in a box hidden, leaves its design the size of its device.
func outletHosts(cx *core.Scope, ds designs, name string, f flowfile.File, parts components, pics assets, hosted *core.Signal[map[int]hosting]) []core.Node {
	var pending map[int]hosting
	record := func(i int, h hosting) {
		if pending == nil {
			pending = map[int]hosting{}
			cx.Post(func() {
				out := maps.Clone(hosted.GetUntracked())
				if out == nil {
					out = map[int]hosting{}
				}
				for i, h := range pending {
					if _, ok := out[i]; !ok || h.size != (core.Size{}) {
						out[i] = h
					}
				}
				pending = nil
				hosted.Set(out)
			})
		}
		if _, ok := pending[i]; !ok || h.size != (core.Size{}) {
			pending[i] = h
		}
	}
	var nodes []core.Node
	for i := range f.Screens {
		if _, ok := f.HostOf(i); !ok {
			continue
		}
		hops, msg := ds.hosts(place{name, i})
		if msg != "" || len(hops) == 0 {
			continue
		}
		one, shown, key := composed(ds, hops, place{name, i})
		still := stillSelection(cx, one.Screens, parts, pics)
		still.fills = func(k string) ([]flowfile.Element, bool) { return fillOf(shown, ds, k) }
		still.unseen = true
		device := one.Screens[0].Device
		var look string
		if out, ok := flowfile.ElementAt(ds[hops[0].name].Screens[hops[0].index].UI, flowfile.FormatPath(hops[0].outlet)); ok {
			look = outletLook(out.Attr("class"))
		}
		still.report = func(k string, fr frame) {
			if k == key {
				record(i, hosting{fr.Size, device, look})
			}
		}
		nodes = append(nodes, core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0)},
			OnLayout: func(core.Bounds) { record(i, hosting{device: device, look: look}) },
			Children: []core.Node{screenView(cx, one, 0, still)}})
	}
	return nodes
}
