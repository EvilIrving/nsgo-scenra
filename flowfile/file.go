package flowfile

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Devices a design may be drawn on; an empty device is a phone.
var Devices = []string{"phone", "tablet", "desktop"}

// MinSize, MinComponentSize and MaxSize bound a design's or component's
// width and height in points.
const (
	MinSize          = 100
	MinComponentSize = 16
	MaxSize          = 4000
)

func minScreenSize(kind Kind) int {
	if kind == Component {
		return MinComponentSize
	}
	return MinSize
}

func parseScreenSize(kind Kind, attr, value string) (int, string) {
	minSize := minScreenSize(kind)
	n, err := strconv.Atoi(value)
	if err != nil || n < minSize || n > MaxSize {
		return 0, fmt.Sprintf("%s=%q is not a size; use whole points from %d to %d", attr, value, minSize, MaxSize)
	}
	return n, ""
}

var neutralTailwindHues = map[string]bool{
	"slate": true, "gray": true, "zinc": true, "neutral": true, "stone": true,
	"mauve": true, "olive": true, "mist": true, "taupe": true,
}

// LookupTailwindColor resolves a Tailwind v4 palette name (such as "blue-500",
// "white", "black" or "transparent") from the generated palette table.
func LookupTailwindColor(name string) (Color, bool) {
	return namedColor(name)
}

// IsNeutralTailwindHue reports whether hue is one of Tailwind's neutral gray families.
func IsNeutralTailwindHue(hue string) bool {
	return neutralTailwindHues[hue]
}

// DeviceSize is the size in points a design of device is drawn at
// unless its file sets width or height.
func DeviceSize(device string) (w, h int) {
	switch device {
	case "tablet":
		return 820, 1080
	case "desktop":
		return 1200, 760
	}
	return 390, 800
}

// Kind is what a file holds.
type Kind string

const (
	Design    Kind = "design"
	Component Kind = "component"
	Chart     Kind = "flow"
)

// DefaultGap, MaxGap bound the space in points the editor leaves between
// a file's designs or flows, which its first line may set with gap=.
const (
	DefaultGap = 80
	MaxGap     = 2000
)

// File is a Scenra file's content: designs of screens, a component
// designs use, or flow charts. A file holds
// one kind, as many designs or flows as it likes but one component, and
// the editor lays them out side by side, Gap apart unless it is 0.
type File struct {
	Kind    Kind
	Gap     int
	Screens []Screen
	Flows   []Flow
}

// Screen is one design of a file, or its component: the ID taps and the
// editor name it by, needed once a file holds several, the name the
// editor shows it by, or Key, set by key=, the message of the project's
// catalogs naming it in the language shown, its Device and UI. Width and Height, when set,
// replace the device's.
//
// A design's In, set by in=, names the outlet of another design it fills,
// whose size it takes unless it sets its own. Its Class, set by class=,
// is the classes of its frame, over the theme's background, outline and
// the device's corners, so a screen of another look needs no box drawing
// a second frame inside it.
//
// A component is as large as its elements unless it sets a size, so a
// button draws as a button; its width and height size only its own
// drawing, not its uses, which their classes size. Fill, set by
// width=fill, says it fills the width where it is used, which its file
// shows at Preview points, or else its device's width. Backdrop is the
// classes of what it is drawn on, such as the sidebar a row sits in, in
// layers from the bottom apart by >, and Variants the states drawn
// beside it.
//
// Mode, set by mode=, is the modes of the project's variables the design
// or component shows, each in place of its axis's default.
type Screen struct {
	ID, Name, Key string
	Device        string
	Width, Height int
	In            string
	Class         string
	Fill          bool
	Preview       int
	Backdrop      string
	Mode          string
	UI            []Element
	Variants      []Variant
}

// Layers are the classes of the component's backdrop, from the bottom:
// those apart by >, or else the theme's background under the one given,
// so a translucent one shows as it will in light and dark mode.
func (s Screen) Layers() []string {
	var out []string
	for _, layer := range strings.Split(s.Backdrop, ">") {
		if layer = strings.TrimSpace(layer); layer != "" {
			out = append(out, layer)
		}
	}
	if len(out) == 1 && !strings.Contains(s.Backdrop, ">") {
		out = append([]string{"bg-background"}, out...)
	}
	return out
}

// Variant is a state of a component its file draws beside it, such as a
// switch's on and off or a button's kinds, which uses pick by its ID:
// Attrs are a use's class, what it changes by names, the variants it
// starts from and the states it sets.
type Variant struct {
	ID    string
	Attrs map[string]string
}

// Use is the use of the component name drawing v.
func (v Variant) Use(name string) Element { return Element{Kind: "use", Text: name, Attrs: v.Attrs} }

// Title is the name the first design or flow gives itself, which the
// editor calls the file by instead of its file name, "" when none.
func (f File) Title() string {
	switch {
	case f.Kind == Chart && len(f.Flows) > 0:
		return f.Flows[0].Name
	case f.Kind != Chart && len(f.Screens) > 0:
		return f.Screens[0].Name
	}
	return ""
}

// TitleKey is the key of the message the first design or flow names
// itself by in the project's catalogs, in place of its name, "" when
// none.
func (f File) TitleKey() string {
	switch {
	case f.Kind == Chart && len(f.Flows) > 0:
		return f.Flows[0].Key
	case f.Kind != Chart && len(f.Screens) > 0:
		return f.Screens[0].Key
	}
	return ""
}

// Spacing is the space in points between the file's designs or flows.
func (f File) Spacing() int {
	if f.Gap == 0 {
		return DefaultGap
	}
	return f.Gap
}

// Size is the size in points the design at i is drawn at: its device's,
// or the width and height it sets. A component's width and height are 0
// unless set, as it is as large as it needs, and its width its device's
// when it fills.
func (f File) Size(i int) (w, h int) {
	s := f.Screens[i]
	w, h = DeviceSize(s.Device)
	if f.Kind == Component {
		h = 0
		switch {
		case !s.Fill:
			w = 0
		case s.Preview != 0:
			w = s.Preview
		}
	}
	if s.Width != 0 {
		w = s.Width
	}
	if s.Height != 0 {
		h = s.Height
	}
	return w, h
}

// Screen returns the index of the design with id, the first for "", and
// false when there is none.
func (f File) Screen(id string) (int, bool) {
	if id == "" {
		return 0, len(f.Screens) > 0
	}
	i := slices.IndexFunc(f.Screens, func(s Screen) bool { return s.ID == id })
	return i, i >= 0
}

// Several says the file holds more than one design or flow.
func (f File) Several() bool { return len(f.Screens) > 1 || len(f.Flows) > 1 }

// Element is a piece of a design: a box holding others, a
// text, a rich paragraph of inline spans, an icon, an image, a video, a 3D model or an SVG drawing, its look given by Tailwind
// CSS classes.
type Element struct {
	Kind string
	// Text is a text's or span's content, an icon's name, an image's, a video's or a model's description or an SVG's document.
	Text     string
	Attrs    map[string]string
	Children []Element
}

// Attr returns the element's attribute key, "" when unset.
func (el Element) Attr(key string) string { return el.Attrs[key] }

// ElementSpec says what an element kind is and takes.
type ElementSpec struct {
	Kind string
	// Holds says the element holds the lines up to its end.
	Holds bool
	// Attrs are the attributes it takes besides class.
	Attrs []string
	// Doc tells a reader, the model included, what the element is.
	Doc string
}

// Elements are the kinds of element an interface is made of: a few
// primitives that classes shape into anything, rather than ready-made
// controls whose look cannot change.
var Elements = []ElementSpec{
	{Kind: "box", Holds: true, Attrs: []string{"glass", "mask", "outlet", "sticky"}, Doc: "a rectangle laying out what it holds, a column unless its class has flex-row: with classes, any bar, panel, card, button, field, pill, circle or line; glass= draws Liquid Glass (regular, clear or none, with optional interactive); mask= clips it by linear progress (bottom/top/left/right <0-100>%) or radial clock sweep (sweep-cw/sweep-ccw <0-100>%|<0-360>deg [from <0-360>deg], or none); outlet= names it a place designs of other files fill, what it holds showing until one does; sticky= (true or false) pins it inside a scroll container"},
	{Kind: "text", Attrs: []string{"key"}, Doc: "its text, which wraps; size, weight and color it with classes; key= names its message in the catalogs of the locales folder, which shows in the editor's language in place of the text"},
	{Kind: "rich", Holds: true, Doc: "a paragraph holding inline span lines, which wrap together with the block's text classes"},
	{Kind: "span", Attrs: []string{"key"}, Doc: "inside a rich block, an inline run of text styled with classes; key= names its message in the catalogs of the locales folder, which shows in the editor's language in place of the text"},
	{Kind: "icon", Doc: "the Lucide icon its text names, as high as its font size: size it with size-* and color it with text-*"},
	{Kind: "image", Attrs: []string{"src", "rendering", "slice", "slice-scale", "repeat", "tile-scale", "mask"}, Doc: "a picture its text describes: the one src names, a file of the assets folder such as assets/latte.jpg or a URL, or a placeholder; rendering=pixelated scales it with nearest-neighbor sampling for pixel art; slice= sets 1, 2 or 4 pixel insets for 9-slice scaling, scaled by optional slice-scale= (default 1); repeat= tiles it across its bounds (both, x or y), scaled by optional tile-scale= (default 1); mask= clips it by linear progress (bottom/top/left/right <0-100>%) or radial clock sweep (sweep-cw/sweep-ccw <0-100>%|<0-360>deg [from <0-360>deg], or none); size and fit it with classes (such as object-cover, object-contain, object-fill, object-none, object-scale-down and object-*)"},
	{Kind: "video", Attrs: []string{"src", "poster"}, Doc: "a clip its text describes, such as a 3D model's turntable: the one src names, a file of the assets folder ending in .mp4, .mov or .m4v such as assets/turntable.mp4, which the editor plays muted and repeating, or a placeholder; poster= names the picture still drawings show in its place, as an image's src does; size and fit it with classes as an image (such as object-cover, object-contain and object-*)"},
	{Kind: "model", Attrs: []string{"src", "camera", "scene-camera", "spin", "lighting", "shading", "sky", "grid", "floor", "isolate", "hide", "params", "seed", "anim", "anim-time"}, Doc: "a 3D object its text describes, drawn over what is behind it: the one src names, a file of the assets folder ending in .cad.yaml, .sculpt.yaml, .assembly.yaml, .scene.yaml, .glb, .gltf, .obj or .stl such as assets/models/mug/mug.assembly.yaml, or a placeholder; camera= sets where it is seen from, the degrees around it and above it (default 35 20, 0 0 the front); scene-camera= selects a named camera inside a scene; spin= turns it in the editor, in degrees a second; lighting= (auto, studio, scene), shading= (lit, clay, wireframe, normal), sky=true, grid=true and floor=true control lookdev; isolate= and hide= filter scene object IDs; params= and seed= override CAD/sculpt/assembly parameters; anim= plays a .cutscene.yaml file from assets/ (posed at anim-time= seconds in stills); size it with classes"},
	{Kind: "svg", Doc: "any drawing, such as a chart, a logo or an illustration: its text is an SVG document, quoted with single quotes inside, sized by its class or else its viewBox"},
	{Kind: "use", Doc: "the component its text names, a file of the components folder, or else the design, at the top or in the views folder, its classes added to the component's element when it has one at its top, which win over its own, or else drawn as a box with its classes holding them; fill lines right after it, up to its end, fill the component's slots"},
	{Kind: "slot", Holds: true, Attrs: []string{"glass"}, Doc: "in a component, a box holding what a use's fill of the name its text gives holds, the default slot without one, or else what the slot holds"},
	{Kind: "fill", Holds: true, Doc: "inside a use, what the slot of its component the text names draws, the default slot without one"},
	{Kind: "scroll", Holds: true, Attrs: []string{"axis", "snap", "scrollbar", "sticky"}, Doc: "a scrolling container laying out what it holds: axis= (y, x or both), snap= (none, page, start or center), scrollbar= (auto, always or hidden) and sticky= (true or false)"},
	{Kind: "chart", Attrs: []string{"type", "src", "data", "x", "y", "series", "legend", "grid", "axes", "tooltip", "smooth", "inner", "colors"}, Doc: "a data chart: type= (line, area, bar, stacked, grouped, hbar, pie, donut, scatter, heatmap, radar, sankey, treemap or sparkline), src= (data file under assets/), data= (inline CSV or JSON), x=, y=, series=, legend= (true, false, top, bottom, left, right or none), grid=, axes=, tooltip=, smooth= (true or false), inner= (0 to 1 or 0% to 100%) and colors="},
	{Kind: "table", Attrs: []string{"columns", "rows", "src", "striped", "sortable", "selectable", "pinLeft", "pinRight"}, Doc: "a data table: columns=, rows= (inline CSV or JSON), src= (data file under assets/), striped=, sortable= (true or false), selectable= (none, row, multi or cell), pinLeft= and pinRight= (column counts)"},
	{Kind: "calendar", Attrs: []string{"selected", "months", "weekStart"}, Doc: "a date picker or month calendar: mode= (single, range or month), selected= (YYYY-MM-DD, YYYY-MM or range), months= (1 to 12) and weekStart= (mon or sun)"},
	{Kind: "map", Attrs: []string{"center", "zoom", "pins", "route", "theme"}, Doc: "a map view: center= (lat,lng), zoom= (0 to 22), pins=, route= and theme= (light, dark or muted)"},
	{Kind: "overlay", Holds: true, Attrs: []string{"kind", "open", "side", "trigger"}, Doc: "a floating layer holding what it presents: kind= (sheet, dialog, popover, drawer or toast), open= (true or false), side= (bottom, left, right, top or center) and trigger= (element name or ID)"},
	{Kind: "switch", Attrs: []string{"key", "label", "checked", "disabled", "variant"}, Doc: "a toggle switch control: key=, label=, checked= (true or false), disabled= (true or false) and variant="},
	{Kind: "slider", Attrs: []string{"key", "value", "label", "min", "max", "step", "disabled", "variant"}, Doc: "a range slider control: key=, value=, label=, min=, max=, step=, disabled= (true or false) and variant="},
	{Kind: "input", Attrs: []string{"key", "value", "label", "placeholder", "disabled", "variant", "multiline"}, Doc: "a text input control: key=, value=, label=, placeholder=, disabled= (true or false), variant= and multiline= (true or false)"},
	{Kind: "select", Attrs: []string{"key", "value", "label", "placeholder", "options", "disabled", "variant"}, Doc: "a dropdown select control: key=, value=, label=, placeholder=, options=, disabled= (true or false) and variant="},
	{Kind: "checkbox", Attrs: []string{"key", "label", "checked", "disabled", "variant"}, Doc: "a checkbox control: key=, label=, checked= (true or false), disabled= (true or false) and variant="},
	{Kind: "radio", Attrs: []string{"key", "value", "label", "options", "disabled", "variant"}, Doc: "a radio group control: key=, value=, label=, options=, disabled= (true or false) and variant="},
	{Kind: "segmented", Attrs: []string{"key", "value", "label", "options", "disabled", "variant"}, Doc: "a segmented control: key=, value=, label=, options=, disabled= (true or false) and variant="},
	{Kind: "progress", Attrs: []string{"key", "value", "label", "min", "max", "ring", "variant"}, Doc: "a progress bar or ring: key=, value=, label=, min=, max=, ring= (true or false) and variant="},
	{Kind: "avatar", Attrs: []string{"key", "src", "label", "variant"}, Doc: "a user avatar: key=, src= (picture path or URL), label= (name or initials) and variant="},
}

// fillAttrs are the only attributes a fill takes: it is drawn as what it
// holds, in its slot.
var fillAttrs = []string{"note"}

// commonAttrs are the attributes every element takes: the name a use of
// the component it is in changes it by, the classes that shape it, what
// pressing it does and the tab panel it is, and a note, which says what
// the design cannot show and stays. mode= shows the modes of the
// project's variables it names in all the element holds.
var commonAttrs = []string{"name", "class", "mode", "tap", "panel", "note"}

// attrOrder is the order Format writes attributes in.
// What a use changes in its component goes before the note.
var attrOrder = []string{
	"name", "key", "variant", "state", "src",
	"camera", "scene-camera", "spin", "lighting", "shading", "sky", "grid", "floor", "isolate", "hide", "params", "seed", "anim", "anim-time",
	"poster", "rendering", "slice", "slice-scale", "repeat", "tile-scale",
	"type", "kind", "label", "placeholder", "value", "options", "min", "max", "step", "checked", "disabled", "multiline", "ring",
	"axis", "snap", "scrollbar", "sticky",
	"open", "side", "trigger",
	"data", "x", "y", "series", "legend", "axes", "tooltip", "smooth", "inner", "colors",
	"columns", "rows", "striped", "sortable", "selectable", "pinLeft", "pinRight",
	"selected", "months", "weekStart",
	"center", "zoom", "pins", "route", "theme",
	"class", "glass", "mask", "mode", "tap", "panel", "outlet", "note",
}

// Spec returns the spec of the element kind.
func Spec(kind string) (ElementSpec, bool) {
	i := slices.IndexFunc(Elements, func(s ElementSpec) bool { return s.Kind == kind })
	if i < 0 {
		return ElementSpec{}, false
	}
	return Elements[i], true
}

func kinds() string {
	names := make([]string, len(Elements))
	for i, s := range Elements {
		names[i] = s.Kind
	}
	return strings.Join(names, ", ")
}

// uiReader reads element lines, holding the containers still open.
// design is set for a design's lines, which take no slots.
type uiReader struct {
	out    []Element
	open   []Element
	design bool
}

// level is the elements read so far where the next line goes.
func (r *uiReader) level() *[]Element {
	if n := len(r.open); n > 0 {
		return &r.open[n-1].Children
	}
	return &r.out
}

func (r *uiReader) add(el Element) {
	if n := len(r.open); n > 0 {
		r.open[n-1].Children = append(r.open[n-1].Children, el)
	} else {
		r.out = append(r.out, el)
	}
}

// line reads an element or an end, and returns what is wrong with it.
func (r *uiReader) line(toks []token) string {
	head := toks[0]
	if !head.quoted && head.text == "end" {
		if len(r.open) == 0 {
			return "end closes no box"
		}
		el := r.open[len(r.open)-1]
		r.open = r.open[:len(r.open)-1]
		r.add(el)
		return ""
	}
	spec, ok := Spec(head.text)
	if head.quoted || !ok {
		return fmt.Sprintf("unknown element %q; use one of %s", head.text, kinds())
	}
	inUse := len(r.open) > 0 && r.open[len(r.open)-1].Kind == "use"
	inRich := len(r.open) > 0 && r.open[len(r.open)-1].Kind == "rich"
	switch {
	case spec.Kind == "slot" && r.design:
		return "a design has no slots; put slots in a component, which uses fill"
	case spec.Kind != "span" && inRich:
		return fmt.Sprintf("a rich block holds only span lines; end rich before %s", spec.Kind)
	case spec.Kind != "fill" && inUse:
		return fmt.Sprintf("a use holds only fill lines; end the use before %s", spec.Kind)
	case spec.Kind == "span" && !inRich:
		return "span is only allowed inside a rich block"
	case spec.Kind == "fill" && !inUse:
		// A fill opens the use it follows.
		level := r.level()
		n := len(*level)
		if n == 0 || (*level)[n-1].Kind != "use" || len((*level)[n-1].Children) > 0 {
			return "fill fills a slot of the component a use draws; put it right after the use, which then takes an end"
		}
		use := (*level)[n-1]
		*level = (*level)[:n-1]
		r.open = append(r.open, use)
	}
	el := Element{Kind: spec.Kind}
	for _, t := range toks[1:] {
		key, value, isAttr := t.attr()
		switch {
		case !isAttr && el.Text == "":
			el.Text = t.text
		case !isAttr:
			return fmt.Sprintf("unexpected %q; quote text with spaces, and write attributes as key=value", t.text)
		case spec.Kind == "fill" && !slices.Contains(fillAttrs, key):
			return fmt.Sprintf("fill takes no attribute %q; use %s, and shape what it holds", key, strings.Join(fillAttrs, ", "))
		case spec.Kind == "use" && slices.Contains(useAttrs, key):
			if msg := checkUseAttr(key, value); msg != "" {
				return msg
			}
			el.setAttr(key, "", value)
		case spec.Kind == "use" && !slices.Contains(commonAttrs, key):
			o, msg := parseOverride(key, value)
			if msg != "" {
				return msg
			}
			el.setAttr(key, "", o.Value)
		case !slices.Contains(commonAttrs, key) && !slices.Contains(spec.Attrs, key):
			return fmt.Sprintf("%s takes no attribute %q; use %s", spec.Kind, key, strings.Join(slices.Concat(spec.Attrs, commonAttrs), ", "))
		default:
			if el.Attrs == nil {
				el.Attrs = map[string]string{}
			}
			el.Attrs[key] = value
		}
	}
	if msg := checkElement(el); msg != "" {
		return msg
	}
	if el.Kind == "icon" {
		el.Text = normalizeIconAttr(el.Text)
	}
	if mask, ok := el.Attrs["mask"]; ok {
		if m, err := ParseMask(mask); err == nil {
			el.Attrs["mask"] = m.String()
		}
	}
	if el.Kind == "model" {
		for _, attr := range modelAttrs {
			if value, ok := el.Attrs[attr]; ok {
				el.Attrs[attr] = canonicalModelAttr(attr, value)
			}
		}
	}
	if el.Kind == "fill" && slices.ContainsFunc(r.open[len(r.open)-1].Children, func(f Element) bool { return f.Text == el.Text }) {
		return fmt.Sprintf("the use fills %s twice; put what it holds in one fill", slotName(el.Text))
	}
	if spec.Holds {
		r.open = append(r.open, el)
	} else {
		r.add(el)
	}
	return ""
}

// checkElement says what is wrong with an element's text, its name, its
// tap or its panel.
func checkElement(el Element) string {
	if name, ok := el.Attrs["name"]; ok && !ValidName(name) {
		return fmt.Sprintf("name %q is not a name of letters, digits, _ or -, nor one of the words elements take: %s", name, strings.Join(ReservedNames(), ", "))
	}
	if outlet, ok := el.Attrs["outlet"]; ok && !ValidName(outlet) {
		return fmt.Sprintf("outlet %q is not a name of letters, digits, _ or -", outlet)
	}
	if glass, ok := el.Attrs["glass"]; ok {
		if _, err := ParseGlass(glass); err != nil {
			return err.Error()
		}
	}
	if mask, ok := el.Attrs["mask"]; ok {
		if _, err := ParseMask(mask); err != nil {
			return err.Error()
		}
	}
	if rendering, ok := el.Attrs["rendering"]; ok {
		if _, err := ParseImageRendering(rendering); err != nil {
			return err.Error()
		}
	}
	if slice, ok := el.Attrs["slice"]; ok {
		if _, err := ParseImageSlice(slice); err != nil {
			return err.Error()
		}
	}
	if scale, ok := el.Attrs["slice-scale"]; ok {
		if _, err := ParseImageSliceScale(scale); err != nil {
			return err.Error()
		}
	}
	if repeat, ok := el.Attrs["repeat"]; ok {
		if _, err := ParseImageRepeat(repeat); err != nil {
			return err.Error()
		}
	}
	if scale, ok := el.Attrs["tile-scale"]; ok {
		if _, err := ParseImageTileScale(scale); err != nil {
			return err.Error()
		}
	}
	if el.Kind == "model" {
		for _, attr := range modelAttrs {
			if value, ok := el.Attrs[attr]; ok {
				if msg := checkModelAttr(attr, value); msg != "" {
					return msg
				}
			}
		}
	}
	if tap, ok := el.Attrs["tap"]; ok {
		if _, err := ParseTap(tap); err != nil {
			return err.Error()
		}
	}
	if key, ok := el.Attrs["key"]; ok && !ValidKey(key) {
		return keyHelp(key)
	}
	if panel, ok := el.Attrs["panel"]; ok && !ValidID(panel) {
		return fmt.Sprintf("panel %q is not a name of letters, digits, _, - or .", panel)
	}
	if el.Kind != "calendar" {
		if mode, ok := el.Attrs["mode"]; ok {
			if msg := checkMode(mode); msg != "" {
				return msg
			}
		}
	}
	if msg := checkPrimitiveElement(el); msg != "" {
		return msg
	}
	switch el.Kind {
	case "icon":
		if !IsValidIconAttr(el.Text) {
			pack, name := NormalizeIconName(el.Text)
			hint := el.Text
			if pack == "lucide" && name != "" {
				hint = name
			}
			msg := fmt.Sprintf("unknown icon %q; use a Lucide icon's name or a pack icon such as custom:name, sf:name or mat:name", el.Text)
			if similar := similarIcons(hint, 12); len(similar) > 0 {
				msg += " such as " + strings.Join(similar, ", ")
			}
			return msg + ", or draw it with svg"
		}
	case "svg":
		if err := checkSVG(el.Text); err != nil {
			return "svg " + err.Error()
		}
	case "use":
		if !ValidComponentName(el.Text) {
			return fmt.Sprintf("%q names no component; use the path of a file under %s/ without .scenra, such as tab-bar or buttons/primary", el.Text, ComponentsDir)
		}
	case "rich":
		if el.Text != "" {
			return "rich takes no text of its own; put text in span lines inside it"
		}
	case "slot", "fill":
		if el.Text != "" && (!ValidID(el.Text) || strings.Contains(el.Text, ".")) {
			return fmt.Sprintf("%s %q is not a name of letters, digits, _ or -", el.Kind, el.Text)
		}
	}
	return ""
}

// checkMode says what is wrong with the words of a mode=, which name
// modes of the project's variables.
func checkMode(words string) string {
	if len(strings.Fields(words)) == 0 {
		return "mode= names the modes it shows, such as mode=dark or mode=\"tea compact\""
	}
	for _, w := range strings.Fields(words) {
		if !ValidName(w) {
			return fmt.Sprintf("mode %q is not a name of letters, digits, _ or -", w)
		}
	}
	return ""
}

// checkSVG says why doc is not an SVG document.
func checkSVG(doc string) error {
	dec := xml.NewDecoder(strings.NewReader(doc))
	root := ""
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if start, ok := tok.(xml.StartElement); ok && root == "" {
			root = start.Name.Local
		}
	}
	if root != "svg" {
		return errors.New("needs a document such as <svg viewBox='0 0 24 24'>…</svg>")
	}
	return nil
}

// done returns the elements read, or what is still open.
func (r *uiReader) done() ([]Element, string) {
	if n := len(r.open); n > 0 {
		return nil, fmt.Sprintf("%s has no end", r.open[n-1].Kind)
	}
	return r.out, ""
}

// ParseUI reads the lines of a design: elements, without its first line.
func ParseUI(src string) ([]Element, error) {
	var r uiReader
	if err := eachLine(src, r.line); err != nil {
		return nil, err
	}
	els, msg := r.done()
	if msg != "" {
		return nil, &Error{strings.Count(src, "\n") + 1, msg}
	}
	return els, nil
}

// Parse reads a Scenra file, whose first line says whether it holds
// designs, a component or flows: each design or flow starts with its
// line, as the first does.
func Parse(src string) (File, error) {
	var f File
	var ui uiReader
	lines := 0
	// closeScreen takes the elements of the design read so far.
	closeScreen := func() string {
		if f.Kind == Chart || len(f.Screens) == 0 {
			return ""
		}
		els, msg := ui.done()
		f.Screens[len(f.Screens)-1].UI = els
		ui = uiReader{design: f.Kind == Design}
		return msg
	}
	err := eachLine(src, func(toks []token) string {
		lines++
		head := toks[0]
		word := ""
		if !head.quoted {
			word = head.text
		}
		switch {
		case lines == 1:
			msg := f.header(toks, true)
			ui.design = f.Kind == Design
			return msg
		case word == string(f.Kind) && f.Kind == Component:
			return "a component file holds one component; put another in a file of its own"
		case word == string(f.Kind):
			if msg := closeScreen(); msg != "" {
				return msg
			}
			return f.header(toks, false)
		case word == "variant" && f.Kind == Component:
			if len(ui.open) > 0 {
				return "a variant is a line of the component's file, outside its boxes"
			}
			return f.Screens[0].variant(toks)
		case word == "variant":
			return "only a component has variants; draw a design's states as designs of its file"
		case word == string(Design) || word == string(Component) || word == string(Chart):
			return fmt.Sprintf("a file holds designs, a component or flows, never two kinds; put the %s in a file of its own", word)
		case f.Kind == Chart:
			return f.Flows[len(f.Flows)-1].line(toks)
		case word == "node" || len(toks) > 2 && !toks[1].quoted && (toks[1].text == "->" || toks[1].text == "..>"):
			return fmt.Sprintf("a %s holds no flow; draw a flow in a file of its own", f.Kind)
		default:
			return ui.line(toks)
		}
	})
	if err != nil {
		return File{}, err
	}
	if lines == 0 {
		return File{}, &Error{1, headerHelp}
	}
	if msg := closeScreen(); msg != "" {
		return File{}, &Error{lines, msg}
	}
	for i := range f.Flows {
		f.Flows[i].fillLabels()
	}
	if err := f.checkIDs(); err != nil {
		return File{}, &Error{1, err.Error()}
	}
	return f, nil
}

// variant reads a variant of the component s, and returns what is wrong
// with it.
func (s *Screen) variant(toks []token) string {
	if len(toks) < 2 || toks[1].quoted || toks[1].eq >= 0 || !ValidID(toks[1].text) {
		return "variant needs an ID of letters, digits, _, - or ., such as variant secondary"
	}
	v := Variant{ID: toks[1].text, Attrs: map[string]string{}}
	if slices.ContainsFunc(s.Variants, func(o Variant) bool { return o.ID == v.ID }) {
		return fmt.Sprintf("two variants have the ID %q; give each its own", v.ID)
	}
	for _, t := range toks[2:] {
		key, value, ok := t.attr()
		switch {
		case !ok:
			return fmt.Sprintf("unexpected %q; a variant changes the component as a use does, such as label.class=\"…\", variant= or state=", t.text)
		case key == "class":
		case key == "mode":
			if msg := checkMode(value); msg != "" {
				return msg
			}
		case slices.Contains(useAttrs, key):
			if msg := checkUseAttr(key, value); msg != "" {
				return msg
			}
		case slices.Contains(commonAttrs, key):
			return fmt.Sprintf("a variant takes no %s; give it class, mode=, variant=, state= and what a use changes by names", key)
		default:
			o, msg := parseOverride(key, value)
			if msg != "" {
				return msg
			}
			value = o.Value
		}
		v.Attrs[key] = value
	}
	s.Variants = append(s.Variants, v)
	return ""
}

// checkIDs says what is wrong with the IDs of the file's designs or
// flows: each needs one once there are several, unique in the file.
func (f File) checkIDs() error {
	var ids []string
	for _, s := range f.Screens {
		ids = append(ids, s.ID)
	}
	for _, d := range f.Flows {
		ids = append(ids, d.ID)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		switch {
		case id == "" && len(ids) > 1:
			return fmt.Errorf("a file of several %ss gives each an ID, such as %s sign-up", f.Kind, f.Kind)
		case id != "" && seen[id]:
			return fmt.Errorf("two %ss have the ID %q; give each its own", f.Kind, id)
		}
		seen[id] = true
	}
	return nil
}

const headerHelp = "a file starts with design, component or flow, the one it holds"

// header reads the line starting a design, a component or a flow: its
// ID, name, and device and size, or direction. The file's first line may
// set the file's gap too.
func (f *File) header(toks []token, first bool) string {
	head := toks[0]
	if head.quoted || !slices.Contains([]Kind{Design, Component, Chart}, Kind(head.text)) {
		return headerHelp
	}
	f.Kind = Kind(head.text)
	var s Screen
	var d Flow
	id, name, msg := &s.ID, &s.Name, &s.Key
	if f.Kind == Chart {
		id, name, msg = &d.ID, &d.Name, &d.Key
	}
	for i, t := range toks[1:] {
		key, value, isAttr := t.attr()
		switch {
		case !isAttr && i == 0 && !t.quoted && f.Kind != Component:
			if !ValidID(t.text) {
				return fmt.Sprintf("%q is not an ID of letters, digits, _, - or .", t.text)
			}
			*id = t.text
		case !isAttr:
			return fmt.Sprintf("unexpected %q; write attributes as key=value", t.text)
		case key == "name":
			*name = strings.TrimSpace(value)
		case key == "key":
			if !ValidKey(value) {
				return keyHelp(value)
			}
			*msg = value
		case key == "gap" && !first:
			return "gap is the file's; set it on the first line"
		case key == "gap":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > MaxGap {
				return fmt.Sprintf("gap=%q is not a gap; use whole points from 1 to %d", value, MaxGap)
			}
			f.Gap = n
		case f.Kind != Chart && key == "device":
			if !slices.Contains(Devices, value) {
				return fmt.Sprintf("unknown device %q; use one of %s", value, strings.Join(Devices, ", "))
			}
			s.Device = value
		case f.Kind == Component && key == "width" && value == "fill":
			s.Fill = true
		case f.Kind == Component && key == "preview":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > MaxSize {
				return fmt.Sprintf("preview=%q is not a width; use whole points from 1 to %d", value, MaxSize)
			}
			s.Preview = n
		case f.Kind == Design && key == "in":
			if _, err := ParseHost(value); err != nil {
				return err.Error()
			}
			s.In = value
		case f.Kind == Design && key == "class":
			s.Class = strings.TrimSpace(value)
		case f.Kind != Chart && key == "mode":
			if msg := checkMode(value); msg != "" {
				return msg
			}
			s.Mode = strings.Join(strings.Fields(value), " ")
		case f.Kind == Component && key == "backdrop":
			s.Backdrop = strings.TrimSpace(value)
		case f.Kind != Chart && (key == "width" || key == "height"):
			n, msg := parseScreenSize(f.Kind, key, value)
			if msg != "" {
				return msg
			}
			if key == "width" {
				s.Width = n
			} else {
				s.Height = n
			}
		case f.Kind == Chart && key == "direction":
			switch dir := Direction(value); dir {
			case Down, Right:
				d.Direction = dir
			default:
				return fmt.Sprintf("unknown direction %q; use down or right", value)
			}
		case f.Kind == Component:
			return fmt.Sprintf("unknown attribute %q; a component takes name, key, device, width, preview, height, backdrop and mode", key)
		case f.Kind != Chart:
			return fmt.Sprintf("unknown attribute %q; a %s takes name, key, device, width, height, in, class and mode", key, f.Kind)
		default:
			return fmt.Sprintf("unknown attribute %q; a flow takes name, key and direction", key)
		}
	}
	if s.Preview != 0 && !s.Fill {
		return "preview= sets the width a width=fill component shows at; add width=fill, or set width="
	}
	if f.Kind == Chart {
		f.Flows = append(f.Flows, d)
	} else {
		f.Screens = append(f.Screens, s)
	}
	return ""
}

// Clone returns a copy of f that shares nothing with it.
func (f File) Clone() File {
	f.Screens = slices.Clone(f.Screens)
	for i := range f.Screens {
		f.Screens[i].UI = cloneElements(f.Screens[i].UI)
		f.Screens[i].Variants = slices.Clone(f.Screens[i].Variants)
		for j, v := range f.Screens[i].Variants {
			f.Screens[i].Variants[j].Attrs = maps.Clone(v.Attrs)
		}
	}
	f.Flows = slices.Clone(f.Flows)
	for i := range f.Flows {
		f.Flows[i] = f.Flows[i].Clone()
	}
	return f
}

func cloneElements(els []Element) []Element {
	els = slices.Clone(els)
	for i := range els {
		els[i].Attrs = maps.Clone(els[i].Attrs)
		els[i].Children = cloneElements(els[i].Children)
	}
	return els
}

// Format writes f as a Scenra file, its designs or flows a blank line
// apart. A file without any writes the line of an empty one.
func (f File) Format() string {
	var b strings.Builder
	kind := f.Kind
	if kind == "" {
		kind = Design
	}
	gap := func(i int) {
		if i == 0 && f.Gap > 0 {
			fmt.Fprintf(&b, " gap=%d", f.Gap)
		}
	}
	if kind == Chart {
		flows := f.Flows
		if len(flows) == 0 {
			flows = []Flow{{}}
		}
		for i, d := range flows {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(string(Chart))
			writeID(&b, d.ID, d.Name, d.Key)
			gap(i)
			if d.Direction != "" && d.Direction != Down {
				fmt.Fprintf(&b, " direction=%s", d.Direction)
			}
			b.WriteByte('\n')
			d.body(&b)
		}
		return b.String()
	}
	screens := f.Screens
	if len(screens) == 0 {
		screens = []Screen{{}}
	}
	for i, s := range screens {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(string(kind))
		writeID(&b, s.ID, s.Name, s.Key)
		gap(i)
		if s.Device != "" && s.Device != "phone" {
			fmt.Fprintf(&b, " device=%s", s.Device)
		}
		if s.Fill {
			b.WriteString(" width=fill")
			if s.Preview != 0 {
				fmt.Fprintf(&b, " preview=%d", s.Preview)
			}
		} else if s.Width != 0 {
			fmt.Fprintf(&b, " width=%d", s.Width)
		}
		if s.Height != 0 {
			fmt.Fprintf(&b, " height=%d", s.Height)
		}
		if s.In != "" {
			fmt.Fprintf(&b, " in=%s", quote(s.In))
		}
		if s.Class != "" {
			fmt.Fprintf(&b, " class=%s", quote(s.Class))
		}
		if s.Backdrop != "" {
			fmt.Fprintf(&b, " backdrop=%s", quote(s.Backdrop))
		}
		if s.Mode != "" {
			fmt.Fprintf(&b, " mode=%s", quote(s.Mode))
		}
		b.WriteByte('\n')
		formatUI(&b, s.UI, "")
		for _, v := range s.Variants {
			b.WriteString("variant " + v.ID)
			for _, key := range []string{"variant", "state", "class", "glass", "mode"} {
				if value, ok := v.Attrs[key]; ok {
					fmt.Fprintf(&b, " %s=%s", key, quote(value))
				}
			}
			for _, key := range overrideKeys(v.Attrs) {
				fmt.Fprintf(&b, " %s=%s", key, quote(v.Attrs[key]))
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// writeID writes the ID, name and key of a design's or flow's line.
func writeID(b *strings.Builder, id, name, key string) {
	if id != "" {
		b.WriteString(" " + id)
	}
	if name != "" {
		fmt.Fprintf(b, " name=%s", quote(name))
	}
	if key != "" {
		b.WriteString(" key=" + key)
	}
}

// FormatUI writes elements as the lines of a design.
func FormatUI(els []Element) string {
	var b strings.Builder
	formatUI(&b, els, "")
	return b.String()
}

func formatUI(b *strings.Builder, els []Element, indent string) {
	for _, el := range els {
		b.WriteString(indent + el.Kind)
		if el.Text != "" {
			b.WriteString(" " + quote(el.Text))
		}
		var overrides []string
		if el.Kind == "use" {
			overrides = overrideKeys(el.Attrs)
		}
		for _, key := range attrOrder {
			if key == "note" {
				for _, o := range overrides {
					fmt.Fprintf(b, " %s=%s", o, quote(el.Attrs[o]))
				}
			}
			if value, ok := el.Attrs[key]; ok && !slices.Contains(overrides, key) {
				fmt.Fprintf(b, " %s=%s", key, quote(value))
			}
		}
		b.WriteByte('\n')
		if spec, _ := Spec(el.Kind); spec.Holds || len(el.Children) > 0 {
			formatUI(b, el.Children, indent+"  ")
			b.WriteString(indent + "end\n")
		}
	}
}
