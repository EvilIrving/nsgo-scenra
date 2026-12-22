package scenraview

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// selection is which element of a file's designs is selected, by its
// key, how pressing one selects it or plays its tap, and where each
// element was laid out.
type selection struct {
	selected func() string
	choose   func(key string)
	// tap plays a tap of the design at index screen, pressed in what the
	// outlet at the key outlet shows, "" for the design's own elements.
	tap func(t flowfile.Tap, screen int, outlet string)
	// enter, when set, opens what the element at key draws from, as a
	// use its component's file, on a double press, and says it did.
	enter func(key string) bool
	// report, when set, hears where each element was laid out, and
	// unseen says nothing drawn is seen, so tests find none of it and
	// images lay out as plain boxes without decoding pixels.
	report func(key string, f frame)
	unseen bool
	// still decodes only the first frame of animated GIFs (for static
	// thumbnails such as Home covers), and maxPixels caps ImageIO's
	// decoded raster size when positive.
	still     bool
	maxPixels int
	// bare, when set, says whether a component draws without the dashed
	// line marking its bounds.
	bare func() bool
	// wireframe draws designs as outlines without fills, shadows, glass
	// or images, with hairline strokes scaled by zoom when set.
	wireframe bool
	// live says the drawing is the editor's canvas, where videos play; every other drawing is still and shows their posters, as a native player is not captured offscreen.
	live bool
	// models draws the 3D models, placeholders without it. follow says they follow their files though nothing plays, as on the components page, wait that they are drawn before anything shows, as in a thumbnail, and modelDeadline bounds how long those synchronous draws may wait before falling back to a placeholder.
	models        Models
	follow, wait  bool
	modelDeadline time.Time
	// drafts shows a model's draft, when its Models draw one, while its full picture builds, as a preview does; elsewhere, such as on a cover, a model waits for its full picture.
	drafts bool
	// camera, when set, is where the model el at key is seen from now, and turning the key of the one the user is turning, "" for none.
	camera  func(key string, el flowfile.Element) flowfile.Camera
	turning func() string
	// loads, when set, counts the images drawn that have not loaded yet, which a capture waits for.
	loads  *imageLoads
	isView bool
	zoom   func() float64
	// frames are the elements' frames in their parents', by key, which
	// laidOut counts the changes of, and origins where each design is in
	// the plane. A key is the index of the element's design, a slash and
	// its path, and in a component the key of the use drawing it, a colon
	// and its path in the component.
	frames    map[string]frame
	origins   []core.Point
	laidOut   *core.Signal[int]
	onLaidOut func()
	play      *player
	// screen is the index of the design drawn.
	screen int
	// parts are the components a use draws, and fills what the outlets
	// show, by their keys, nil where they show their own elements.
	parts components
	fills func(key string) ([]flowfile.Element, bool)
	// hosted are the outlets designs filling them lay out at, by the
	// designs' index.
	hosted map[int]hosting
	// assets are the pictures of the folder an image's src may name, and
	// the catalogs a text's key may name a message of.
	assets assets
	scope
	// holder is the key of the element whose view the elements drawn are
	// in, "" at the top of a design.
	holder string
	// tapping is the tap of the element an element is in, which pressing
	// it plays, and tappingIn the outlet showing that element.
	tapping   *flowfile.Tap
	tappingIn string
	// stand is the use the element drawn is drawn in place of, nil for
	// any other.
	stand *standIn
	// modes are the modes of the project's variables the element drawn
	// shows, as the design and the elements around it set them.
	modes []string
	// locale overrides the language texts show in; nil follows the app.
	locale func() string
	// appearance overrides the appearance designs show in; AppearanceSystem follows the app.
	appearance core.Appearance
	// canvasEdit, when set, connects live canvas direct manipulation (such as
	// double-click inline text editing on owned text elements) without
	// affecting still renders or other callers.
	canvasEdit *canvasEditHooks
	// inFlexWrapRow marks direct items of a flex-row flex-wrap container so
	// they default to FlexShrink 1, matching CSS and letting long text wrap
	// instead of overflowing horizontally.
	inFlexWrapRow bool
	// interactive enables live primitive controls, scroll areas, tooltips,
	// sorting, overlays, and tap transitions during preview mode.
	interactive bool
	// previewState stores ephemeral interaction state while interactive is true.
	previewState PrimitiveState
	// artboardW is the active screen or component width in points for resolving
	// responsive breakpoint classes.
	artboardW float64
	// overlayByTrigger maps a triggering element's id/name/key/path to overlays
	// naming it with trigger=; overlayByName maps an overlay's id/name/key to itself.
	overlayByTrigger map[string][]overlayTarget
	// textLines collects core.Text.OnTextLayout callbacks during layout probing
	// so vector export can reuse real CoreText line breaks.
	textLines     *textLineStore
	overlayByName map[string][]overlayTarget
}

type overlayTarget struct {
	key         string
	defaultOpen bool
}

func collectOverlayTargets(els []flowfile.Element, sc scope, parent []int, parts components) (byTrigger, byName map[string][]overlayTarget) {
	var walkEls func(els []flowfile.Element, sc scope, parent []int)
	walkEls = func(els []flowfile.Element, sc scope, parent []int) {
		for i, el := range els {
			path := append(slices.Clone(parent), i)
			key := sc.prefix + flowfile.FormatPath(path)
			if el.Kind == "overlay" {
				target := overlayTarget{key: key, defaultOpen: el.Attr("open") == "true"}
				if trig := strings.TrimSpace(el.Attr("trigger")); trig != "" {
					if byTrigger == nil {
						byTrigger = map[string][]overlayTarget{}
					}
					byTrigger[trig] = append(byTrigger[trig], target)
				}
				for _, alias := range []string{strings.TrimSpace(el.Attr("id")), strings.TrimSpace(el.Attr("name")), key} {
					if alias == "" {
						continue
					}
					if byName == nil {
						byName = map[string][]overlayTarget{}
					}
					byName[alias] = append(byName[alias], target)
				}
			}
			if kids, in, under, ok := sc.inside(el, path, parts); ok {
				walkEls(kids, in, under)
			}
		}
	}
	walkEls(els, sc, parent)
	return byTrigger, byName
}

func (sel selection) toggleTriggeredOverlays(el flowfile.Element, key, pathStr string) bool {
	if !sel.interactive || sel.previewState == nil {
		return false
	}
	seen := map[string]bool{}
	toggled := false
	toggle := func(t overlayTarget) {
		if seen[t.key] {
			return
		}
		seen[t.key] = true
		open := sel.previewState.OverlayOpen(t.key, t.defaultOpen)
		sel.previewState.SetOverlayOpen(t.key, !open)
		toggled = true
	}
	for _, ref := range []string{strings.TrimSpace(el.Attr("id")), strings.TrimSpace(el.Attr("name")), key, pathStr} {
		if ref == "" {
			continue
		}
		for _, t := range sel.overlayByTrigger[ref] {
			toggle(t)
		}
	}
	if trig := strings.TrimSpace(el.Attr("trigger")); trig != "" {
		for _, t := range sel.overlayByName[trig] {
			toggle(t)
		}
	}
	return toggled
}

// lang returns the language sel's texts show in: sel.locale when set, else the app's.
func (sel selection) lang(cx *core.Scope) string {
	if sel.locale != nil {
		return sel.locale()
	}
	return i18n.Language(cx)
}

// standIn is a use whose component's element at its top draws in its
// place: the element lays out where the use is, recording the use's
// frame, and hides, is selected and is found by tests as the use.
type standIn struct {
	at       func(core.Bounds)
	hide     func() core.Style
	selected func() bool
	testID   string
}

// frame is where an element was laid out in the view of its holder, by
// its key, which is not its parent's when a slot draws it.
type frame struct {
	core.Bounds
	holder string
}

// scope is where elements are drawn: prefix starts their keys. Inside a
// component, owner is the key of the design's use, which its elements
// select, using the components drawn around them, which they cannot use
// again, and slots the fills of the use drawing it. Inside a design an
// outlet shows, owner is the outlet's key, and outlet too. fill is what
// the outlets show by their keys.
type scope struct {
	prefix string
	owner  string
	using  []string
	slots  *slots
	outlet string
	fill   func(key string) ([]flowfile.Element, bool)
	tone   wireTone
}

// top is the scope of the elements at the top of the design at index i.
func (sel selection) top(i int) scope { return scope{prefix: screenPrefix(i), fill: sel.fills} }

// slots are the fills of the use at path in outer, which the slots of
// its component draw in outer, where the fills are written.
type slots struct {
	path  []int
	fills []flowfile.Element
	outer scope
}

// inside returns what el, at path in sc, draws inside it: the elements,
// the scope they are in and the path they are under there; ok is false
// for a use of a missing component or of one it is in. A use draws its
// component, a slot what the use's fill of it holds, or else its own,
// and an outlet the design it shows, or else its own.
func (sc scope) inside(el flowfile.Element, path []int, parts components) (els []flowfile.Element, in scope, under []int, ok bool) {
	switch el.Kind {
	case "use":
		part, ok := parts[el.Text]
		if !ok || slices.Contains(sc.using, el.Text) {
			return nil, sc, nil, false
		}
		key := sc.prefix + flowfile.FormatPath(path)
		owner := sc.owner
		if owner == "" {
			owner = key
		}
		tone := wireView
		if isComponentPart(part) {
			tone = wireComponent
		}
		return flowfile.Instance(el, part), scope{prefix: key + ":", owner: owner, using: append(slices.Clone(sc.using), el.Text),
			slots: &slots{path: path, fills: el.Children, outer: sc}, tone: tone}, nil, true
	case "slot":
		if sc.slots != nil {
			if i := slices.IndexFunc(sc.slots.fills, func(f flowfile.Element) bool { return f.Text == el.Text }); i >= 0 {
				return sc.slots.fills[i].Children, sc.slots.outer, append(slices.Clone(sc.slots.path), i), true
			}
		}
	case "box":
		if el.Attr("outlet") != "" && sc.fill != nil {
			key := sc.prefix + flowfile.FormatPath(path)
			if els, ok := sc.fill(key); ok {
				owner := sc.owner
				if owner == "" {
					owner = key
				}
				return els, scope{prefix: key + outletSep, owner: owner, outlet: key, fill: sc.fill, tone: wireView}, nil, true
			}
		}
	}
	return el.Children, sc, path, true
}

// elementKey is the key of the element at path of the design at index
// screen, and splitKey its parts.
func elementKey(screen int, path string) string { return screenPrefix(screen) + path }

func splitKey(key string) (screen int, path string, ok bool) {
	head, path, ok := strings.Cut(key, "/")
	n, err := strconv.Atoi(head)
	if !ok || err != nil || n < 0 || path == "" {
		return 0, "", false
	}
	return n, path, true
}

// screenPrefix starts the keys of the design at index screen.
func screenPrefix(screen int) string { return strconv.Itoa(screen) + "/" }

// bounds is the frame of the element at key in the plane of the designs.
func (sel selection) bounds(key string) (core.Bounds, bool) {
	screen, _, ok := splitKey(key)
	if !ok || screen >= len(sel.origins) {
		return core.Bounds{}, false
	}
	f, ok := sel.frames[key]
	if !ok {
		return core.Bounds{}, false
	}
	b := f.Bounds
	b.Origin.X += sel.origins[screen].X
	b.Origin.Y += sel.origins[screen].Y
	for f.holder != "" {
		if f, ok = sel.frames[f.holder]; !ok {
			return core.Bounds{}, false
		}
		b.Origin.X += f.Origin.X
		b.Origin.Y += f.Origin.Y
	}
	return b, true
}

// hit is an element under the pointer, by its key, and the outlet
// showing it.
type hit struct {
	key, outlet string
	el          flowfile.Element
}

// hits are the elements of els, under parent in sc, at p, from the
// outermost to the innermost, in the design's coordinates with their
// holder at origin: the one drawn last where several overlap, and into
// what uses and slots draw. Children are looked in where they reach
// outside their parent, as positioned ones can, and hidden panels are
// passed over.
func (sel selection) hits(els []flowfile.Element, sc scope, parent []int, origin, p core.Point) []hit {
	for i := len(els) - 1; i >= 0; i-- {
		path := append(slices.Clone(parent), i)
		key := sc.prefix + flowfile.FormatPath(path)
		f, ok := sel.frames[key]
		if !ok || !sel.play.showing(groupKey(sc.prefix, parent), els[i]) {
			continue
		}
		at := core.Point{X: origin.X + f.Origin.X, Y: origin.Y + f.Origin.Y}
		var inner []hit
		if kids, in, under, ok := sc.inside(els[i], path, sel.parts); ok {
			inner = sel.hits(kids, in, under, at, p)
		}
		if inner != nil {
			return append([]hit{{key, sc.outlet, els[i]}}, inner...)
		}
		if p.X >= at.X && p.Y >= at.Y && p.X < at.X+f.Size.Width && p.Y < at.Y+f.Size.Height {
			return []hit{{key, sc.outlet, els[i]}}
		}
	}
	return nil
}

// taps are the keys of the elements of els, under parent in sc, with a
// tap that show, in what uses and slots draw too, as hits finds them.
func (sel selection) taps(els []flowfile.Element, sc scope, parent []int) []string {
	var out []string
	for i, el := range els {
		path := append(slices.Clone(parent), i)
		if !sel.play.showing(groupKey(sc.prefix, parent), el) {
			continue
		}
		if _, ok := el.Tap(); ok {
			out = append(out, sc.prefix+flowfile.FormatPath(path))
		}
		if kids, in, under, ok := sc.inside(el, path, sel.parts); ok {
			out = append(out, sel.taps(kids, in, under)...)
		}
	}
	return out
}

// target is what pressing the elements hit selects, the innermost
// element of the design, and the innermost tap among them, if any, with
// the outlet showing it.
func target(hits []hit) (path string, tap *flowfile.Tap, outlet string) {
	for _, h := range hits {
		if !strings.ContainsAny(h.key, ":"+outletSep) {
			path = h.key
		}
		if t, ok := h.el.Tap(); ok {
			tap, outlet = &t, h.outlet
		}
	}
	return path, tap, outlet
}

// groupKey is the key of the element the elements at parent are in, by
// which its panels take turns: the use drawing them at a component's
// top, the design's prefix at its top, and the outlet showing them at
// the top of a design an outlet shows.
func groupKey(prefix string, parent []int) string {
	if len(parent) == 0 {
		return strings.TrimSuffix(strings.TrimSuffix(prefix, ":"), outletSep)
	}
	return prefix + flowfile.FormatPath(parent)
}

// player plays the designs of a file: which of their panels show, and
// which taps lead to what shows.
type player struct {
	// tabs is the panel shown among the panels of each element, by its
	// key, while the user has shown another than the first; panels the
	// panels' names there, in order, as the designs were last drawn.
	tabs   *core.Signal[map[string]string]
	panels map[string][]string
	// file is the name of the file shown, which taps opening its designs
	// name, and ids its designs' IDs, as last drawn.
	file func() string
	ids  []string
	// shown are the designs the outlets show, and designs the folder's,
	// the file shown as the editor has it.
	shown   *core.Signal[fills]
	designs func() designs
}

func newPlayer(cx *core.Scope, file func() string) *player {
	return &player{tabs: core.NewSignalFunc(cx, map[string]string(nil), maps.Equal[map[string]string]), file: file,
		shown: core.NewSignalFunc(cx, fills(nil), sameFills), designs: func() designs { return nil }}
}

// fill is what the outlet at key shows, which a caller reading it
// follows.
func (pl *player) fill(key string) ([]flowfile.Element, bool) {
	return fillOf(pl.shown.Get(), pl.designs(), key)
}

// open shows the design t opens in an outlet of the design at index
// screen, or of a design it shows, when it fills one, which says it did;
// opening the design itself shows its outlets' own elements again.
func (pl *player) open(t flowfile.Tap, screen int) bool {
	ds := pl.designs()
	name, id := t.Opens()
	if name == "" {
		name = pl.file()
	}
	f, ok := ds[name]
	i, found := f.Screen(id)
	if !ok || !found || screen >= len(pl.ids) {
		return false
	}
	here := place{pl.file(), screen}
	if (place{name, i}) == here {
		if len(pl.shownIn(screen)) == 0 {
			return false
		}
		shown := maps.Clone(pl.shown.GetUntracked())
		shown.drop(screenPrefix(screen))
		pl.shown.Set(shown)
		return true
	}
	hops, _ := ds.hosts(place{name, i})
	m := slices.IndexFunc(hops, func(h hop) bool { return h.place == here })
	if m < 0 {
		return false
	}
	pl.shown.Set(pl.shown.GetUntracked().show(route(hops, m, screenPrefix(screen), place{name, i})))
	return true
}

// close shows what the outlet at key showed before, or its own elements,
// and says it did; it does nothing for "".
func (pl *player) close(key string) bool {
	shown := maps.Clone(pl.shown.GetUntracked())
	if key == "" || len(shown[key]) == 0 {
		return false
	}
	shown.drop(key + outletSep)
	if shown[key] = shown[key][:len(shown[key])-1]; len(shown[key]) == 0 {
		delete(shown, key)
	}
	pl.shown.Set(shown)
	return true
}

// closing is the outlet whose design closing t, a close naming a design,
// takes away, pressed in what the outlet at the key outlet shows of the
// design at index screen, or nothing: "" when the design at index screen
// closes, as do the designs it fills, which are not drawn, and false
// when t names none of those the design tapped shows in.
func (pl *player) closing(t flowfile.Tap, screen int, outlet string) (string, bool) {
	if t.Target == flowfile.Window {
		return "", true
	}
	name, id := t.Opens()
	if name == "" {
		name = pl.file()
	}
	ds := pl.designs()
	f, ok := ds[name]
	i, found := f.Screen(id)
	if !ok || !found {
		return "", false
	}
	want := place{name, i}
	// The outlets showing what was tapped, from the innermost out.
	shown := pl.shown.GetUntracked()
	for key := outlet; key != ""; {
		if p, ok := shown.top(key); ok && p == want {
			return key, true
		}
		at := strings.LastIndex(key, outletSep)
		if at < 0 {
			break
		}
		key = key[:at]
	}
	here := place{pl.file(), screen}
	if want == here {
		return "", true
	}
	hops, _ := ds.hosts(here)
	return "", slices.ContainsFunc(hops, func(h hop) bool { return h.place == want })
}

// forget drops what the outlets of the design at index screen show, as
// it closes.
func (pl *player) forget(screen int) {
	shown := maps.Clone(pl.shown.GetUntracked())
	shown.drop(screenPrefix(screen))
	pl.shown.Set(shown)
}

// shownIn are the designs the outlets of the design at index screen
// show.
func (pl *player) shownIn(screen int) []place {
	var out []place
	for key, stack := range pl.shown.Get() {
		if strings.HasPrefix(key, screenPrefix(screen)) && len(stack) > 0 {
			out = append(out, stack[len(stack)-1])
		}
	}
	return out
}

// scan finds the panels of the designs, of the components they use and
// of the designs their outlets show, from top.
func (pl *player) scan(screens []flowfile.Screen, parts components, top func(i int) scope) {
	pl.panels = map[string][]string{}
	pl.ids = nil
	var walk func(els []flowfile.Element, sc scope, parent []int)
	walk = func(els []flowfile.Element, sc scope, parent []int) {
		for i, el := range els {
			path := append(slices.Clone(parent), i)
			if name := el.Attr("panel"); name != "" {
				g := groupKey(sc.prefix, parent)
				if !slices.Contains(pl.panels[g], name) {
					pl.panels[g] = append(pl.panels[g], name)
				}
			}
			if kids, in, under, ok := sc.inside(el, path, parts); ok {
				walk(kids, in, under)
			}
		}
	}
	for i, s := range screens {
		pl.ids = append(pl.ids, s.ID)
		walk(s.UI, top(i), nil)
	}
}

// showing says el, in the element at the key group, shows: it is no
// panel, or the panel shown there, the first unless a tap showed another.
func (pl *player) showing(group string, el flowfile.Element) bool {
	name := el.Attr("panel")
	if pl == nil || name == "" {
		return true
	}
	names := pl.panels[group]
	shown := pl.tabs.Get()[group]
	if !slices.Contains(names, shown) && len(names) > 0 {
		shown = names[0]
	}
	return shown == name
}

// leadsTo says tap, in the design at index screen, leads to what shows:
// it opens a design an outlet of it shows, or else that design, or
// shows a tab that shows there.
func (pl *player) leadsTo(t flowfile.Tap, screen int) bool {
	switch t.Action {
	case flowfile.TapOpen:
		file, id := t.Opens()
		if file == "" {
			file = pl.file()
		}
		if shown := pl.shownIn(screen); len(shown) > 0 {
			return slices.ContainsFunc(shown, func(p place) bool {
				f := pl.designs()[p.name]
				return p.name == file && p.index < len(f.Screens) && (id == f.Screens[p.index].ID || id == "" && p.index == 0)
			})
		}
		if file != pl.file() || screen >= len(pl.ids) {
			return false
		}
		return id == pl.ids[screen] || id == "" && screen == 0
	case flowfile.TapTab:
		for g, names := range pl.panels {
			if strings.HasPrefix(g, screenPrefix(screen)) && slices.Contains(names, t.Target) &&
				pl.showing(g, flowfile.Element{Attrs: map[string]string{"panel": t.Target}}) {
				return true
			}
		}
	}
	return false
}

// showTab shows the panels named name in the design at index screen in
// place of their siblings.
func (pl *player) showTab(name string, screen int) {
	tabs := maps.Clone(pl.tabs.GetUntracked())
	if tabs == nil {
		tabs = map[string]string{}
	}
	for g, names := range pl.panels {
		if strings.HasPrefix(g, screenPrefix(screen)) && slices.Contains(names, name) {
			tabs[g] = name
		}
	}
	pl.tabs.Set(tabs)
}

// screenView draws the design of f at index i at its size: its elements
// stack in its frame, which clips what overflows. A component is drawn
// bare rather than as a card, on its backdrop when it sets one, a dashed
// line marking its bounds unless sel is bare, and is as large as it needs where it sets no
// size. It shows the modes of the project's variables its line sets.
func screenView(cx *core.Scope, f flowfile.File, i int, sel selection) core.Node {
	vars := sel.assets.variables()
	sel.modes = vars.WithModes(vars.Defaults(), f.Screens[i].Mode)
	return modal(cx, func(cx *core.Scope) core.Node {
		return screenFrame(cx, f, i, sel)
	}, vars, sel.modes, f.Screens[i].Mode, sel.appearance)
}

// screenFrame is screenView's drawing, in the modes sel shows.
func screenFrame(cx *core.Scope, f flowfile.File, i int, sel selection) core.Node {
	colors := ui.ColorsOf(cx)
	w, h := sizeOf(f, i, sel.hosted)
	sel.artboardW = float64(w)
	sel.screen, sel.scope = i, sel.top(i)
	if sel.interactive && sel.previewState != nil {
		sel.overlayByTrigger, sel.overlayByName = collectOverlayTargets(f.Screens[i].UI, sel.top(i), nil, sel.parts)
	}
	if f.Kind == flowfile.Component {
		sel.tone = wireComponent
	} else if _, hosted := f.HostOf(i); hosted || sel.isView {
		sel.tone = wireView
	}
	sel.inFlexWrapRow = isFlexWrapRow(resolveBreakpoints(sel.classes(f.Screens[i].Class), sel.artboardW))
	kids := elements(cx, f.Screens[i].UI, nil, sel)
	if f.Kind == flowfile.Component {
		st := core.Style{FlexShrink: core.Shrink(0), AlignSelf: core.AlignStart, FontSize: 15}
		if w != 0 {
			st.Width = core.Pt(core.Points(w))
		}
		if h != 0 {
			st.Height, st.Overflow = core.Pt(core.Points(h)), core.Hidden
		}
		outline := core.View{TestID: "component-outline", PointerEvents: core.PointerEventsNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(-1), Top: core.Pt(-1), Right: core.Pt(-1), Bottom: core.Pt(-1),
				BorderStyle: core.BorderDashed},
			StyleFunc: func() core.Style {
				if sel.bare != nil && sel.bare() {
					return core.Style{}
				}
				borderColor := colors.Muted()
				if sel.wireframe {
					borderColor = componentColor.Faded(0.85)
				}
				return core.Style{BorderWidth: 1, BorderColor: borderColor}
			}}
		// The backdrop's layers draw from the bottom, each over the one
		// holding it.
		layers := f.Screens[i].Layers()
		for j := range layers {
			layers[j] = sel.classes(layers[j])
		}
		bottom, layerID, componentID := "", "backdrop-layer", "component-"+strconv.Itoa(i)
		if sel.unseen {
			layerID, componentID, outline.TestID = "", "", ""
		}
		if len(layers) > 0 {
			bottom = layers[0]
			for j := len(layers) - 1; j > 0; j-- {
				kids = []core.Node{core.View{Class: layers[j], Style: core.Style{FlexGrow: 1}, StyleFunc: sel.wireBackdropStyle(cx), TestID: layerID, Children: kids}}
			}
		}
		return core.View{Class: bottom, Style: st, TestID: componentID,
			StyleFunc: mergeStyleFunc(func() core.Style { return core.Style{Color: colors.Text()} }, sel.wireBackdropStyle(cx)),
			Children:  append(kids, outline)}
	}
	var height core.Length
	if h != 0 {
		height = core.Pt(core.Points(h))
	}
	// The frame's look is classes, so the design's own win over them.
	frame := "border border-border bg-background text-foreground rounded-[44px]"
	switch f.Screens[i].Device {
	case "tablet":
		frame = "border border-border bg-background text-foreground rounded-[28px]"
	case "desktop":
		frame = "border border-border bg-background text-foreground rounded-[12px]"
	}
	// A design filling an outlet is framed as its outlet is in its host,
	// so the device's outline does not draw a second one around it.
	if host, ok := sel.hosted[i]; ok {
		frame = strings.TrimSpace("bg-background text-foreground " + host.look)
	}
	if class := sel.classes(f.Screens[i].Class); class != "" {
		frame += " " + class
	}
	vars := sel.assets.variables()
	var base *core.Theme
	if vars != nil {
		base = themeOf(vars, sel.modes)
	}
	dark := (cx != nil && cx.Dark()) || slices.Contains(sel.modes, "dark") || (sel.appearance == core.AppearanceDark && !slices.Contains(sel.modes, "light"))
	frame = resolveBreakpoints(frame, sel.artboardW)
	frameShadows, frame := glowExtractShadows(frame, vars, sel.modes, dark, base)
	frameExt, frame := extractExtendedStyle(frame, vars, sel.modes, dark, base)
	if sel.wireframe {
		frameShadows = nil
	}
	frameStyle := core.Style{Width: core.Pt(core.Points(w)), Height: height, FlexShrink: core.Shrink(0),
		BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden, FontSize: 15, Shadows: frameShadows}
	if shouldUseContinuousCurve(frameStyle) || frameExt.Squircle {
		frameStyle.BorderCurve = core.BorderCurveContinuous
	}
	applyStrokeAlign(&frameStyle, frameExt.StrokeAlign)
	if !sel.wireframe && frameExt.Noise > 0 {
		kids = append(kids, noiseOverlay(frameExt.Noise))
	}
	frameID := "frame-" + strconv.Itoa(i)
	if sel.unseen {
		frameID = ""
	}
	return core.View{Class: frame, TestID: frameID, Style: frameStyle,
		StyleFunc: sel.wireFrameStyle(cx),
		Children:  kids}
}

func elements(cx *core.Scope, els []flowfile.Element, parent []int, sel selection) []core.Node {
	out := make([]core.Node, len(els))
	for i, el := range els {
		out[i] = element(cx, el, append(slices.Clone(parent), i), sel)
	}
	return out
}

// element draws the element at path, shaped by its classes, recording
// where it is laid out. The design's pointer layer selects it under the
// pointer or plays its tap; its own press is for the keyboard and
// assistive technology. A panel shows while its tab does, and a box
// whose tap leads to what shows is selected. An image shows the picture
// of the assets folder or the URL its src names, and a model the 3D object of its file where the host draws them; one without a src, one
// of a picture the folder lacks, an SVG NSGo cannot read, or a use of a component that is
// missing or in which it is, draws a placeholder. A use draws its
// component with what it changes, in the use's place when it has one
// element at its top, and the elements of a component select the use; a slot draws what the use's fill of it holds, which
// selects itself, or else its own, and in the component's own file an
// empty slot shows where it is. An element, or the component a use
// draws, shows the modes its mode= names, and all it holds with it.
func element(cx *core.Scope, el flowfile.Element, path []int, sel selection) core.Node {
	words := el.Attr("mode")
	// calendar uses mode= for selection behavior (single|range|month), not variable modes.
	if el.Kind == "calendar" {
		words = ""
	}
	if part, ok := sel.parts[el.Text]; ok && el.Kind == "use" {
		words = flowfile.UseMode(el, part)
	}
	if words == "" {
		return elementBody(cx, el, path, sel)
	}
	vars := sel.assets.variables()
	sel.modes = vars.WithModes(sel.modes, words)
	return modal(cx, func(cx *core.Scope) core.Node {
		return elementBody(cx, el, path, sel)
	}, vars, sel.modes, words, core.AppearanceSystem)
}

// elementBody is element's drawing, in the modes sel shows.
func elementBody(cx *core.Scope, el flowfile.Element, path []int, sel selection) core.Node {
	class := resolveBreakpoints(sel.classes(el.Attr("class")), sel.artboardW)
	origClass := class
	dark := (cx != nil && cx.Dark()) || slices.Contains(sel.modes, "dark") || (sel.appearance == core.AppearanceDark && !slices.Contains(sel.modes, "light"))
	vars := sel.assets.variables()
	var base *core.Theme
	if vars != nil {
		base = themeOf(vars, sel.modes)
	}
	shadows, class := glowExtractShadows(class, vars, sel.modes, dark, base)
	ext, class := extractExtendedStyle(class, vars, sel.modes, dark, base)
	if sel.wireframe {
		shadows = nil
	}
	applyExt := func(s *core.Style) {
		if shouldUseContinuousCurve(*s) || ext.Squircle {
			s.BorderCurve = core.BorderCurveContinuous
		}
		applyStrokeAlign(s, ext.StrokeAlign)
	}
	var itemStyle core.Style
	if sel.inFlexWrapRow && !hasFlexShrinkLock(class) {
		itemStyle.FlexShrink = core.Shrink(1)
	}
	applyExt(&itemStyle)
	pathStr := flowfile.FormatPath(path)
	key := sel.prefix + pathStr
	stand := sel.stand
	sel.stand = nil
	layout := func(b core.Bounds) {
		if stand != nil {
			stand.at(b)
			b.Origin = core.Point{}
		}
		next := frame{b, sel.holder}
		prev, existed := sel.frames[key]
		sel.frames[key] = next
		if sel.report != nil {
			sel.report(key, next)
		}
		if !existed || prev != next {
			if sel.onLaidOut != nil {
				sel.onLaidOut()
			} else if sel.laidOut != nil {
				sel.laidOut.Update(func(n int) int { return n + 1 })
			}
		}
	}
	id, testID := key, "element-"+key
	if sel.unseen {
		testID = ""
	}
	if sel.owner != "" {
		id = sel.owner
	}
	var selected func() bool
	if t, ok := el.Tap(); ok {
		sel.tapping, sel.tappingIn = &t, sel.outlet
		selected = func() bool { return sel.play.leadsTo(t, sel.screen) }
	}
	if stand != nil {
		testID = stand.testID
		if selected == nil {
			selected = stand.selected
		}
	}
	press := func(ev core.PressEvent) {
		if ev.Clicks >= 2 && (sel.tapping == nil || ev.Modifiers.Alt) {
			if sel.live && sel.owner == "" && sel.outlet == "" && el.Kind == "text" &&
				sel.canvasEdit != nil && sel.canvasEdit.editText != nil && sel.canvasEdit.editText(key) {
				return
			}
			if sel.enter != nil && sel.enter(id) {
				return
			}
		}
		if sel.interactive && !ev.Modifiers.Alt && sel.toggleTriggeredOverlays(el, key, pathStr) {
			if sel.tapping != nil {
				sel.tap(*sel.tapping, sel.screen, sel.tappingIn)
			}
			return
		}
		if sel.tapping != nil && !ev.Modifiers.Alt {
			sel.tap(*sel.tapping, sel.screen, sel.tappingIn)
			return
		}
		sel.choose(id)
	}
	var hide func() core.Style
	if stand != nil {
		hide = stand.hide
	}
	if el.Attr("panel") != "" {
		group := groupKey(sel.prefix, path[:len(path)-1])
		outer := hide
		hide = func() core.Style {
			if !sel.play.showing(group, el) {
				return core.Style{Display: core.DisplayNone}
			}
			if outer != nil {
				return outer()
			}
			return core.Style{}
		}
	}
	glass := glassStyle(el.Attr("glass"))
	var mask core.Style
	if sel.wireframe {
		glass = core.Style{}
	} else if el.Kind == "box" || el.Kind == "image" {
		mask.Mask = maskGradient(el)
	}
	placeholder := func(icon func() *core.SVG) core.Node {
		phStyle := mask
		phStyle.Shadows = shadows
		if itemStyle.FlexShrink.IsSet() {
			phStyle.FlexShrink = itemStyle.FlexShrink
		}
		return core.View{Class: "h-40 items-center justify-center overflow-hidden bg-muted " + class, Style: phStyle, Label: el.Text,
			OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireBoxStyle(cx)),
			Children: []core.Node{core.Icon{SVG: icon(), Class: "size-8 text-muted-foreground"}}}
	}
	// picture draws the picture src names, as an image does, or a placeholder when the folder lacks it.
	picture := func(src string) core.Node {
		source := core.Src(src)
		var imgW, imgH int
		_, hasSlice := el.ImageSlice()
		_, hasRepeat := el.ImageRepeat()
		if p, ok := flowfile.AssetPath(src); ok {
			pic, ok := sel.assets[p]
			if !ok {
				return placeholder(lucide.ImageOff)
			}
			if !hasSlice && !hasRepeat && flowfile.IsSVGAsset(p) {
				data := pic.bytes()
				if len(data) == 0 {
					return placeholder(lucide.ImageOff)
				}
				doc, err := core.ParseSVG([]byte(svgResolveVars(string(data), vars, sel.modes, dark, base)))
				if err != nil {
					return placeholder(lucide.ImageOff)
				}
				svgStyle := mask
				svgStyle.Shadows = shadows
				if itemStyle.FlexShrink.IsSet() {
					svgStyle.FlexShrink = itemStyle.FlexShrink
				}
				return core.SVGView{SVG: doc, Class: "h-40 overflow-hidden " + class, Style: svgStyle, Label: el.Text,
					OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireSVGStyle(cx))}
			}
			if sel.still {
				if frame := pic.stillFrame(); frame != nil {
					source = core.ImageSource{Pixels: frame}
					imgW, imgH = frame.Rect.Dx(), frame.Rect.Dy()
				}
			}
			if source.Pixels == nil {
				data := pic.bytes()
				if len(data) == 0 {
					return placeholder(lucide.ImageOff)
				}
				if !hasSlice && !hasRepeat && looksLikeSVGBytes(data) {
					doc, err := core.ParseSVG([]byte(svgResolveVars(string(data), vars, sel.modes, dark, base)))
					if err != nil {
						return placeholder(lucide.ImageOff)
					}
					svgStyle := mask
					svgStyle.Shadows = shadows
					if itemStyle.FlexShrink.IsSet() {
						svgStyle.FlexShrink = itemStyle.FlexShrink
					}
					return core.SVGView{SVG: doc, Class: "h-40 overflow-hidden " + class, Style: svgStyle, Label: el.Text,
						OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireSVGStyle(cx))}
				}
				source = core.ImageSource{Data: data}
				imgW, imgH = imageSize(pic)
			}
		} else if !hasSlice && !hasRepeat && strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:image/svg+xml") {
			doc, ok := parseSVGSourceFor(src, sel.assets, sel.modes, dark)
			if !ok {
				return placeholder(lucide.ImageOff)
			}
			svgStyle := mask
			svgStyle.Shadows = shadows
			if itemStyle.FlexShrink.IsSet() {
				svgStyle.FlexShrink = itemStyle.FlexShrink
			}
			return core.SVGView{SVG: doc, Class: "h-40 overflow-hidden " + class, Style: svgStyle, Label: el.Text,
				OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireSVGStyle(cx))}
		}
		if sl, ok := el.ImageSlice(); ok && imgW > 0 && imgH > 0 {
			scale := el.ImageSliceScale()
			cStyle := mask
			cStyle.Shadows = shadows
			if itemStyle.FlexShrink.IsSet() {
				cStyle.FlexShrink = itemStyle.FlexShrink
			}
			return core.Canvas{
				Class:     "h-40 overflow-hidden " + class,
				Style:     cStyle,
				Label:     el.Text,
				OnPress:   press,
				OnLayout:  layout,
				TestID:    testID,
				StyleFunc: hide,
				Draw: func(d *core.Drawing, size core.Size) {
					applyImageSampling(d, el)
					drawNineSlice(d, source, imgW, imgH, sl, scale, size)
				},
			}
		}
		if rep, ok := el.ImageRepeat(); ok && imgW > 0 && imgH > 0 {
			scale := el.ImageTileScale()
			cStyle := mask
			cStyle.Shadows = shadows
			if itemStyle.FlexShrink.IsSet() {
				cStyle.FlexShrink = itemStyle.FlexShrink
			}
			return core.Canvas{
				Class:     "h-40 overflow-hidden " + class,
				Style:     cStyle,
				Label:     el.Text,
				OnPress:   press,
				OnLayout:  layout,
				TestID:    testID,
				StyleFunc: hide,
				Draw: func(d *core.Drawing, size core.Size) {
					applyImageSampling(d, el)
					drawTiledImage(d, source, imgW, imgH, rep, scale, size)
				},
			}
		}
		imgStyle := mask
		imgStyle.Shadows = shadows
		if itemStyle.FlexShrink.IsSet() {
			imgStyle.FlexShrink = itemStyle.FlexShrink
		}
		return core.Image{Source: source, ResizeMode: core.Cover, Sampling: imageSampling(el), MaxPixels: sel.maxPixels, Style: imgStyle, Class: "h-40 overflow-hidden " + class, Label: el.Text,
			OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: hide, OnLoadEnd: sel.loads.add()}
	}
	// children draws what the element draws inside it, unless it cannot.
	children := func() ([]core.Node, bool) {
		els, in, under, ok := sel.inside(el, path, sel.parts)
		inner := sel
		inner.scope, inner.holder = in, key
		inner.inFlexWrapRow = isFlexWrapRow(class)
		return elements(cx, els, under, inner), ok
	}
	var textLayout func([]core.TextLine)
	if sel.textLines != nil {
		textLayout = func(lines []core.TextLine) { sel.textLines.record(key, lines) }
	}
	switch el.Kind {
	case "box":
		kids, _ := children()
		boxSel := sel
		if el.Attr("outlet") != "" {
			boxSel.tone = wireView
		}
		boxStyle := glass
		boxStyle.Mask = mask.Mask
		boxStyle.Shadows = shadows
		if itemStyle.FlexShrink.IsSet() {
			boxStyle.FlexShrink = itemStyle.FlexShrink
		}
		applyExt(&boxStyle)
		if !sel.wireframe && ext.Noise > 0 {
			class = strings.TrimSpace(class + " overflow-hidden")
			kids = append(kids, noiseOverlay(ext.Noise))
		}
		return core.View{Class: class, Style: boxStyle, OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, boxSel.wireBoxStyle(cx)), Selected: selected,
			Children: kids}
	case "slot":
		kids, _ := children()
		if len(kids) == 0 && sel.slots == nil {
			// The component's own file shows where its empty slots are.
			kids = []core.Node{core.Icon{SVG: lucide.SquareDashed(), Class: "size-5 text-muted-foreground"}}
			class = "min-h-10 items-center justify-center rounded-lg border border-dashed border-border " + class
		}
		slotStyle := glass
		slotStyle.Shadows = shadows
		if itemStyle.FlexShrink.IsSet() {
			slotStyle.FlexShrink = itemStyle.FlexShrink
		}
		return core.View{Class: class, Style: slotStyle, Label: el.Text, OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireBoxStyle(cx)), Selected: selected,
			Children: kids}
	case "text":
		if i18nKey := el.Attr("key"); i18nKey != "" {
			return core.Text{ContentFunc: func() string { return sel.assets.say(sel.lang(cx), i18nKey, el.Text) }, Class: class, Style: itemStyle,
				OnPress: press, OnLayout: layout, OnTextLayout: textLayout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireTextStyle(cx))}
		}
		return core.Text{Content: el.Text, Class: class, Style: itemStyle, OnPress: press, OnLayout: layout, OnTextLayout: textLayout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireTextStyle(cx))}
	case "rich":
		elSpans := el.Spans()
		spans := make([]core.Span, 0, len(elSpans))
		for _, sp := range elSpans {
			span := core.Span{Class: sel.classes(sp.Attr("class"))}
			if k := sp.Attr("key"); k != "" {
				fb := sp.Text
				span.ContentFunc = func() string { return sel.assets.say(sel.lang(cx), k, fb) }
			} else {
				span.Content = sp.Text
			}
			if t, ok := sp.Tap(); ok {
				tapVal := t
				span.OnPress = func(ev core.PressEvent) {
					if !ev.Modifiers.Alt {
						sel.tap(tapVal, sel.screen, sel.outlet)
						return
					}
					sel.choose(id)
				}
			}
			spans = append(spans, span)
		}
		return core.Text{Spans: spans, Class: class, Style: itemStyle, OnPress: press, OnLayout: layout, OnTextLayout: textLayout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireTextStyle(cx))}
	case "icon":
		iconSVG, ok := resolveIconSVG(el.Text, origClass, customSVGAssets(sel.assets), vars, sel.modes, dark, base)
		if !ok {
			iconSVG = lucide.Circle()
		}
		return core.Icon{SVG: iconSVG, Class: class, Style: itemStyle, OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireTextStyle(cx))}
	case "image":
		if sel.wireframe {
			return sel.wireImage(cx, class, el.Text, testID, press, layout, hide)
		}
		if sel.unseen {
			return core.View{Class: "h-40 overflow-hidden " + class, Label: el.Text, OnLayout: layout, StyleFunc: hide}
		}
		src := el.Attr("src")
		if src == "" {
			return placeholder(lucide.Image)
		}
		return picture(src)
	case "video":
		if sel.wireframe {
			return sel.wireImage(cx, class, el.Text, testID, press, layout, hide)
		}
		src := el.Attr("src")
		if src == "" {
			return placeholder(lucide.Video)
		}
		p, ok := flowfile.AssetPath(src)
		clip, there := sel.assets[p]
		there = there && ok && flowfile.IsVideo(p)
		if sel.live && !there {
			return placeholder(lucide.VideoOff)
		}
		// The player opens the clip from its file rather than its bytes, so only a live canvas showing a project on the local disk plays it.
		if sel.live && clip.file != "" {
			return core.Video{Source: clip.file, Muted: true, Repeat: true, ResizeMode: core.Cover, Class: "h-40 overflow-hidden " + class, Label: el.Text,
				OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: hide}
		}
		if poster := el.Attr("poster"); poster != "" {
			return picture(poster)
		}
		if !there {
			return placeholder(lucide.VideoOff)
		}
		return placeholder(lucide.Video)
	case "model":
		if sel.wireframe {
			return sel.wireImage(cx, class, el.Text, testID, press, layout, hide)
		}
		if sel.unseen {
			return core.View{Class: "h-40 overflow-hidden " + class, Label: el.Text, OnLayout: layout, StyleFunc: hide}
		}
		src := el.Attr("src")
		p, ok := flowfile.AssetPath(src)
		pic, there := sel.assets[p]
		switch {
		case src == "" || sel.models == nil:
			return placeholder(lucide.Box)
		case !(ok && there && flowfile.IsModel(p)):
			return placeholder(lucide.PackageX)
		}
		return core.View{Class: "h-40 overflow-hidden " + class, Role: core.RoleImage, Label: el.Text, OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: hide,
			Children: modelDrawing(cx, el, key, pic, sel)}
	case "svg":
		doc, err := core.ParseSVG([]byte(svgResolveVars(el.Text, vars, sel.modes, dark, base)))
		if err != nil {
			return placeholder(lucide.ImageOff)
		}
		svgStyle := itemStyle
		svgStyle.Shadows = shadows
		return core.SVGView{SVG: doc, Class: class, Style: svgStyle, OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, sel.wireSVGStyle(cx))}
	case "use":
		els, in, under, ok := sel.inside(el, path, sel.parts)
		if !ok {
			return placeholder(lucide.Component)
		}
		inner := sel
		inner.scope, inner.holder = in, key
		if !flowfile.Rooted(els) {
			useClass := resolveBreakpoints(sel.classes(flowfile.UseClass(el, sel.parts[el.Text])), sel.artboardW)
			useShadows, useClass := glowExtractShadows(useClass, vars, sel.modes, dark, base)
			useExt, useClass := extractExtendedStyle(useClass, vars, sel.modes, dark, base)
			useGlass := glassStyle(flowfile.UseGlass(el, sel.parts[el.Text]))
			if sel.wireframe {
				useGlass = core.Style{}
				useShadows = nil
			}
			useGlass.Shadows = useShadows
			if sel.inFlexWrapRow && !hasFlexShrinkLock(useClass) {
				useGlass.FlexShrink = core.Shrink(1)
			}
			if shouldUseContinuousCurve(useGlass) || useExt.Squircle {
				useGlass.BorderCurve = core.BorderCurveContinuous
			}
			applyStrokeAlign(&useGlass, useExt.StrokeAlign)
			inner.inFlexWrapRow = isFlexWrapRow(useClass)
			useKids := elements(cx, els, under, inner)
			if !sel.wireframe && useExt.Noise > 0 {
				useClass = strings.TrimSpace(useClass + " overflow-hidden")
				useKids = append(useKids, noiseOverlay(useExt.Noise))
			}
			return core.View{Class: useClass, Style: useGlass, Label: el.Text, OnPress: press, OnLayout: layout, TestID: testID, StyleFunc: mergeStyleFunc(hide, inner.wireBoxStyle(cx)), Selected: selected,
				Children: useKids}
		}
		// The component's element at its top, which took the use's
		// classes, draws in the use's place.
		inner.stand = &standIn{testID: testID, hide: hide, selected: selected, at: func(b core.Bounds) {
			if stand != nil {
				stand.at(b)
				b.Origin = core.Point{}
			}
			sel.frames[key] = frame{b, sel.holder}
			if sel.report != nil {
				sel.report(key, frame{b, sel.holder})
			}
		}}
		return element(cx, els[0], append(slices.Clone(under), 0), inner)
	case "scroll", "chart", "table", "calendar", "map", "overlay",
		"switch", "slider", "input", "select", "checkbox", "radio", "segmented", "progress", "avatar":
		pStyle := glass
		pStyle.Mask = mask.Mask
		pStyle.Shadows = shadows
		if itemStyle.FlexShrink.IsSet() {
			pStyle.FlexShrink = itemStyle.FlexShrink
		}
		applyExt(&pStyle)
		var pal ui.Palette
		if cx != nil {
			pal = ui.ColorsOf(cx).Now()
		}
		env := primitiveEnv{
			CX:          cx,
			Key:         key,
			Vars:        vars,
			Modes:       sel.modes,
			Dark:        dark,
			Lang:        sel.lang(cx),
			Palette:     pal,
			Interactive: sel.interactive,
			Wireframe:   sel.wireframe,
			ArtboardW:   sel.artboardW,
			ReadAsset: func(relPath string) ([]byte, bool) {
				p, ok := flowfile.AssetPath(relPath)
				if !ok {
					return nil, false
				}
				a, exists := sel.assets[p]
				if !exists {
					return nil, false
				}
				data := a.bytes()
				return data, len(data) > 0
			},
			Say: func(k, fallback string) string {
				return sel.assets.say(sel.lang(cx), k, fallback)
			},
			State:    sel.previewState,
			OnLayout: layout,
			TestID:   testID,
			Hide:     hide,
		}
		renderKids := func(_ flowfile.Element) []core.Node {
			kids, _ := children()
			if !sel.wireframe && ext.Noise > 0 {
				kids = append(kids, noiseOverlay(ext.Noise))
			}
			return kids
		}
		if node, ok := renderPrimitive(el, class, pStyle, env, renderKids); ok {
			return node
		}
	}
	return core.Group{}
}

// glassStyle turns a glass= attribute into NSGo's Liquid Glass style.
func glassStyle(v string) core.Style {
	g, err := flowfile.ParseGlass(v)
	if err != nil {
		return core.Style{}
	}
	var s core.Style
	switch g.Style {
	case flowfile.GlassRegular:
		s.GlassEffect = core.GlassRegular
	case flowfile.GlassClear:
		s.GlassEffect = core.GlassClear
	}
	s.GlassInteractive = g.Interactive
	return s
}

// maskGradient turns a box or image element's mask= attribute into a
// hard-stop NSGo Gradient for Style.Mask, or nil when unset or none.
func maskGradient(el flowfile.Element) *core.Gradient {
	m, ok := el.Mask()
	if !ok {
		return nil
	}
	opaque := core.RGB(0xffffff)
	transparent := core.Transparent
	p := float32(m.Percent)

	switch m.Kind {
	case flowfile.MaskBottom, flowfile.MaskTop, flowfile.MaskLeft, flowfile.MaskRight:
		var angle float32
		switch m.Kind {
		case flowfile.MaskBottom:
			angle = 0
		case flowfile.MaskTop:
			angle = 180
		case flowfile.MaskLeft:
			angle = 90
		case flowfile.MaskRight:
			angle = 270
		}
		return &core.Gradient{
			Kind:  core.GradientLinear,
			Angle: angle,
			Stops: hardMaskStops(p, false, opaque, transparent),
			Space: core.ColorSpaceSRGB,
		}
	case flowfile.MaskSweepCW, flowfile.MaskSweepCCW:
		return &core.Gradient{
			Kind:  core.GradientConic,
			Angle: float32(m.From),
			Stops: hardMaskStops(p, m.Kind == flowfile.MaskSweepCCW, opaque, transparent),
			Space: core.ColorSpaceSRGB,
		}
	}
	return nil
}

// hardMaskStops returns hard-edge gradient stops that reveal p% of the
// gradient line or turn, starting from 0% when reverse is false and
// ending at 100% when reverse is true.
func hardMaskStops(p float32, reverse bool, opaque, transparent core.Color) []core.ColorStop {
	switch {
	case p <= 0:
		return []core.ColorStop{
			{Color: transparent, At: core.Pct(0)},
			{Color: transparent, At: core.Pct(100)},
		}
	case p >= 100:
		return []core.ColorStop{
			{Color: opaque, At: core.Pct(0)},
			{Color: opaque, At: core.Pct(100)},
		}
	case reverse:
		cut := 100 - p
		return []core.ColorStop{
			{Color: transparent, At: core.Pct(0)},
			{Color: transparent, At: core.Pct(cut)},
			{Color: opaque, At: core.Pct(cut)},
			{Color: opaque, At: core.Pct(100)},
		}
	default:
		return []core.ColorStop{
			{Color: opaque, At: core.Pct(0)},
			{Color: opaque, At: core.Pct(p)},
			{Color: transparent, At: core.Pct(p)},
			{Color: transparent, At: core.Pct(100)},
		}
	}
}

// imageSampling turns an image element's rendering= attribute into NSGo's
// ImageSampling filter.
func imageSampling(el flowfile.Element) core.ImageSampling {
	if el.ImageRendering() == flowfile.ImageRenderingPixelated {
		return core.ImageSamplingNearest
	}
	return core.ImageSamplingSmooth
}

// applyImageSampling configures a Canvas Drawing's image smoothing to
// match an image element's rendering= attribute.
func applyImageSampling(d *core.Drawing, el flowfile.Element) *core.Drawing {
	return d.SetImageSmoothing(imageSampling(el) != core.ImageSamplingNearest)
}

// componentProblems are what is wrong with the components the design s
// uses: those missing from the folder, those used inside themselves,
// directly or through others, the fills of slots they do not have and
// what uses change in them that is not there. self is the name of the
// component s is, "" for a design, whose slots and variants are checked
// too.
func componentProblems(s flowfile.Screen, self string, parts components) []string {
	els := s.UI
	var out []string
	// loop is the chain of uses from name back to a component of using,
	// nil when there is none.
	var loop func(name string, using []string) []string
	loop = func(name string, using []string) []string {
		using = append(slices.Clone(using), name)
		if slices.Index(using, name) < len(using)-1 {
			return using[slices.Index(using, name):]
		}
		for _, n := range flowfile.Uses(parts[name].UI) {
			if chain := loop(n, using); chain != nil {
				return chain
			}
		}
		return nil
	}
	var using []string
	if self != "" {
		using = []string{self}
		out = append(out, flowfile.SlotProblems(els)...)
	}
	for _, name := range flowfile.Uses(els) {
		if _, ok := parts[name]; !ok {
			out = append(out, fmt.Sprintf("use %q: there is no %s, nor a design of that name", name, flowfile.ComponentPath(name)))
		} else if chain := loop(name, using); chain != nil {
			out = append(out, fmt.Sprintf("use %q: components use each other in a loop, %s; take a use out of it", name, strings.Join(chain, " uses ")))
		}
	}
	find := parts.find
	if self != "" {
		find = func(name string) (flowfile.Part, bool) {
			if name == self {
				return flowfile.Part{UI: els, Variants: s.Variants}, true
			}
			return parts.find(name)
		}
	}
	walk(els, func(el flowfile.Element) {
		if el.Kind == "use" {
			out = append(out, flowfile.FillProblems(el, find)...)
			out = append(out, flowfile.OverrideProblems(el, find)...)
		}
	})
	if self != "" {
		out = append(out, flowfile.VariantProblems(s, self, find)...)
	}
	return out
}

// unknownClasses are the classes of a design's frame and elements, of a
// component's backdrop and of what its variants add that draw nothing,
// those naming the project's variables vars drawing.
func unknownClasses(s flowfile.Screen, vars *flowfile.Variables) []string {
	var out []string
	add := func(class string) {
		for _, c := range core.UnknownClasses(class) {
			if !slices.Contains(out, c) && !knownByVariables(c, vars) && !glowKnownClass(c, vars) && !extStyleKnownClass(c) && !breakpointKnownClass(c) {
				out = append(out, c)
			}
		}
	}
	add(s.Class)
	for _, layer := range s.Layers() {
		add(layer)
	}
	var walk func(els []flowfile.Element)
	walk = func(els []flowfile.Element) {
		for _, el := range els {
			add(el.Attr("class"))
			walk(el.Children)
		}
	}
	walk(s.UI)
	for _, v := range s.Variants {
		for key, value := range v.Attrs {
			if key == "class" || strings.HasSuffix(key, ".class") {
				add(value)
			}
		}
	}
	return out
}

func isFlexWrapRow(class string) bool {
	return hasClass(class, "flex-row", "flex-row-reverse") && hasClass(class, "flex-wrap", "flex-wrap-reverse")
}

func hasFlexShrinkLock(class string) bool {
	return hasClass(class, "shrink", "shrink-", "flex-none", "flex-initial", "flex-auto", "flex-1", "w-", "size-", "whitespace-nowrap", "text-nowrap", "absolute", "fixed")
}

func looksLikeSVGBytes(data []byte) bool {
	head := data[:min(len(data), 1024)]
	return strings.Contains(strings.ToLower(string(head)), "<svg")
}
