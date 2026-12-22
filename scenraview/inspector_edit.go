package scenraview

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	propControlHeight core.Points = 26
	propChipHeight    core.Points = 22
	propSwatchSize    core.Points = 20
	propCheckerColor  core.Color  = 0xcdcdcdff
	propCheckerSize   core.Points = 6
	propColorMaxVars              = 16
)

var (
	paddingScale = []string{"", "p-0", "p-1", "p-2", "p-3", "p-4", "p-5", "p-6", "p-8", "p-10", "p-12", "p-16"}
	gapScale     = []string{"", "gap-0", "gap-1", "gap-2", "gap-3", "gap-4", "gap-5", "gap-6", "gap-8", "gap-10", "gap-12"}
	roundedScale = []string{"", "rounded-none", "rounded-sm", "rounded", "rounded-md", "rounded-lg", "rounded-xl", "rounded-2xl", "rounded-3xl", "rounded-full"}
	widthScale   = []string{"", "w-auto", "w-4", "w-6", "w-8", "w-10", "w-12", "w-16", "w-20", "w-24", "w-32", "w-40", "w-48", "w-64", "w-1/2", "w-full", "w-fit"}
	heightScale  = []string{"", "h-auto", "h-4", "h-6", "h-8", "h-9", "h-10", "h-11", "h-12", "h-16", "h-20", "h-24", "h-32", "h-40", "h-48", "h-64", "h-full", "h-fit"}
	opacityScale = []string{"", "opacity-0", "opacity-10", "opacity-25", "opacity-50", "opacity-75", "opacity-90", "opacity-100"}

	fontSizeOptions   = []string{"", "text-xs", "text-sm", "text-base", "text-lg", "text-xl", "text-2xl", "text-3xl", "text-4xl"}
	fontWeightOptions = []string{"", "font-normal", "font-medium", "font-semibold", "font-bold"}
	leadingOptions    = []string{"", "leading-none", "leading-tight", "leading-snug", "leading-normal", "leading-relaxed", "leading-loose"}
	trackingOptions   = []string{"", "tracking-tighter", "tracking-tight", "tracking-normal", "tracking-wide", "tracking-wider", "tracking-widest"}

	themeRoleClasses = []string{
		"bg-background",
		"bg-card",
		"bg-primary",
		"text-foreground",
		"text-muted-foreground",
		"border-border",
	}

	glassOptions = []string{
		"",
		flowfile.GlassRegular,
		flowfile.GlassRegular + " " + flowfile.GlassInteractive,
		flowfile.GlassClear,
		flowfile.GlassClear + " " + flowfile.GlassInteractive,
		flowfile.GlassNone,
	}
)

// propMode distinguishes what the properties panel is editing.
type propMode uint8

const (
	propNone propMode = iota
	propElement
	propScreen
	propFlow
	propNode
)

// propTarget identifies the current selection without tracking document text edits.
type propTarget struct {
	doc    *document
	mode   propMode
	index  int
	key    string
	elKind string
}

// editorDisabled returns a reactive check for whether inspector edits are blocked.
func editorDisabled(e *Editor) func() bool {
	return func() bool { return e.Working() || e.locked() }
}

// cloneElement returns a deep copy of el that shares no map or slice storage.
func cloneElement(el flowfile.Element) flowfile.Element {
	el.Attrs = maps.Clone(el.Attrs)
	if len(el.Children) > 0 {
		out := make([]flowfile.Element, len(el.Children))
		for i, c := range el.Children {
			out[i] = cloneElement(c)
		}
		el.Children = out
	} else {
		el.Children = nil
	}
	return el
}

// elementWith returns f with the element at key transformed by fn.
func elementWith(f flowfile.File, key string, fn func(flowfile.Element) flowfile.Element) (flowfile.File, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, false
	}
	el, ok := flowfile.ElementAt(f.Screens[screen].UI, path)
	if !ok {
		return f, false
	}
	next := f.Clone()
	uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, path, []flowfile.Element{fn(cloneElement(el))})
	if err != nil {
		return f, false
	}
	next.Screens[screen].UI = uiEls
	return next, true
}

// elementSetAttr returns f with attribute attr on the element at key set to val (or removed when "").
func elementSetAttr(f flowfile.File, key, attr, val string) (flowfile.File, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, false
	}
	next := f.Clone()
	uiEls, err := flowfile.SetAttr(next.Screens[screen].UI, path, attr, val)
	if err != nil {
		return f, false
	}
	next.Screens[screen].UI = uiEls
	return next, true
}

// elementSetText returns f with Text on the element at key set to val.
func elementSetText(f flowfile.File, key, val string) (flowfile.File, bool) {
	return elementWith(f, key, func(el flowfile.Element) flowfile.Element {
		el.Text = val
		return el
	})
}

// elementSetNote returns f with note on the element at key set to val (or removed when "").
func elementSetNote(f flowfile.File, key, val string) (flowfile.File, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, false
	}
	next := f.Clone()
	uiEls, err := flowfile.SetNote(next.Screens[screen].UI, path, val)
	if err != nil {
		return f, false
	}
	next.Screens[screen].UI = uiEls
	return next, true
}

// elementSetClass replaces conflicting Tailwind utilities in class using match and sets replacement.
func elementSetClass(f flowfile.File, key string, match func(string) bool, replacement string) (flowfile.File, bool) {
	el, ok := elementOf(f, key)
	if !ok {
		return f, false
	}
	nextClass := replaceTailwindClass(el.Attr("class"), match, replacement)
	if nextClass == el.Attr("class") {
		return f, false
	}
	return elementSetAttr(f, key, "class", nextClass)
}

// siblingSlice returns the sibling slice containing path inside uiEls and the item index.
func siblingSlice(uiEls []flowfile.Element, at []int) (parentPath string, siblings []flowfile.Element, idx int, ok bool) {
	if len(at) == 0 {
		return "", nil, 0, false
	}
	idx = at[len(at)-1]
	if len(at) == 1 {
		if idx < 0 || idx >= len(uiEls) {
			return "", nil, 0, false
		}
		return "", uiEls, idx, true
	}
	parentPath = flowfile.FormatPath(at[:len(at)-1])
	parent, exists := flowfile.ElementAt(uiEls, parentPath)
	if !exists || idx < 0 || idx >= len(parent.Children) {
		return "", nil, 0, false
	}
	return parentPath, parent.Children, idx, true
}

// canMoveElement reports whether the element at key can move by delta (-1 up, +1 down).
func canMoveElement(f flowfile.File, key string, delta int) bool {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) || delta == 0 {
		return false
	}
	at, err := flowfile.ParsePath(path)
	if err != nil {
		return false
	}
	_, siblings, idx, ok := siblingSlice(f.Screens[screen].UI, at)
	if !ok {
		return false
	}
	dst := idx + delta
	return dst >= 0 && dst < len(siblings)
}

// duplicateElement inserts a deep clone of the element at key right after it.
func duplicateElement(f flowfile.File, key string) (flowfile.File, string, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, "", false
	}
	at, err := flowfile.ParsePath(path)
	if err != nil {
		return f, "", false
	}
	el, ok := flowfile.ElementAt(f.Screens[screen].UI, path)
	if !ok || el.Kind == "fill" {
		return f, "", false
	}
	next := f.Clone()
	uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, path, []flowfile.Element{cloneElement(el), cloneElement(el)})
	if err != nil {
		return f, "", false
	}
	next.Screens[screen].UI = uiEls
	at[len(at)-1]++
	return next, elementKey(screen, flowfile.FormatPath(at)), true
}

// deleteElement removes the element at key from f.
func deleteElement(f flowfile.File, key string) (flowfile.File, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, false
	}
	next := f.Clone()
	uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, path, nil)
	if err != nil {
		return f, false
	}
	next.Screens[screen].UI = uiEls
	return next, true
}

// moveElement swaps the element at key with its sibling at offset delta (-1 or +1).
func moveElement(f flowfile.File, key string, delta int) (flowfile.File, string, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) || delta == 0 {
		return f, "", false
	}
	at, err := flowfile.ParsePath(path)
	if err != nil {
		return f, "", false
	}
	next := f.Clone()
	parentPath, siblings, idx, ok := siblingSlice(next.Screens[screen].UI, at)
	if !ok {
		return f, "", false
	}
	dst := idx + delta
	if dst < 0 || dst >= len(siblings) {
		return f, "", false
	}
	siblings = slices.Clone(siblings)
	siblings[idx], siblings[dst] = siblings[dst], siblings[idx]
	if parentPath == "" {
		next.Screens[screen].UI = siblings
	} else {
		parent, _ := flowfile.ElementAt(next.Screens[screen].UI, parentPath)
		parent.Children = siblings
		uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, parentPath, []flowfile.Element{parent})
		if err != nil {
			return f, "", false
		}
		next.Screens[screen].UI = uiEls
	}
	at[len(at)-1] = dst
	return next, elementKey(screen, flowfile.FormatPath(at)), true
}

// defaultChildElement builds a minimal valid element of kind for Add Child.
func defaultChildElement(kind string) (flowfile.Element, bool) {
	switch kind {
	case "box":
		return flowfile.Element{Kind: "box", Attrs: map[string]string{"class": "p-2"}}, true
	case "text":
		return flowfile.Element{Kind: "text", Text: "Text"}, true
	case "rich":
		return flowfile.Element{Kind: "rich", Children: []flowfile.Element{{Kind: "span", Text: "Text"}}}, true
	case "span":
		return flowfile.Element{Kind: "span", Text: "Span"}, true
	case "icon":
		return flowfile.Element{Kind: "icon", Text: "star", Attrs: map[string]string{"class": "size-4"}}, true
	case "image":
		return flowfile.Element{Kind: "image", Text: "Image", Attrs: map[string]string{"class": "h-24"}}, true
	default:
		return flowfile.Element{}, false
	}
}

// addChildElement appends a new child element of kind to the box or slot at key.
func addChildElement(f flowfile.File, key, kind string) (flowfile.File, string, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, "", false
	}
	at, err := flowfile.ParsePath(path)
	if err != nil {
		return f, "", false
	}
	el, ok := flowfile.ElementAt(f.Screens[screen].UI, path)
	if !ok || (el.Kind != "box" && el.Kind != "scroll" && el.Kind != "overlay" && el.Kind != "slot" && el.Kind != "rich") {
		return f, "", false
	}
	if el.Kind == "rich" && kind != "span" {
		return f, "", false
	}
	if el.Kind != "rich" && kind == "span" {
		return f, "", false
	}
	child, ok := defaultChildElement(kind)
	if !ok {
		return f, "", false
	}
	next := f.Clone()
	target := cloneElement(el)
	childIdx := len(target.Children)
	target.Children = append(target.Children, child)
	uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, path, []flowfile.Element{target})
	if err != nil {
		return f, "", false
	}
	next.Screens[screen].UI = uiEls
	return next, elementKey(screen, flowfile.FormatPath(append(at, childIdx))), true
}

// wrapElement wraps the element at key inside a new box container.
func wrapElement(f flowfile.File, key string) (flowfile.File, string, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, "", false
	}
	el, ok := flowfile.ElementAt(f.Screens[screen].UI, path)
	if !ok || el.Kind == "fill" {
		return f, "", false
	}
	next := f.Clone()
	wrapper := flowfile.Element{Kind: "box", Children: []flowfile.Element{cloneElement(el)}}
	uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, path, []flowfile.Element{wrapper})
	if err != nil {
		return f, "", false
	}
	next.Screens[screen].UI = uiEls
	return next, key, true
}

// unwrapElement replaces a box at key with its children when it holds at least one.
func unwrapElement(f flowfile.File, key string) (flowfile.File, string, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return f, "", false
	}
	el, ok := flowfile.ElementAt(f.Screens[screen].UI, path)
	if !ok || el.Kind != "box" || len(el.Children) == 0 {
		return f, "", false
	}
	next := f.Clone()
	kids := make([]flowfile.Element, len(el.Children))
	for i, c := range el.Children {
		kids[i] = cloneElement(c)
	}
	uiEls, err := flowfile.ReplaceElement(next.Screens[screen].UI, path, kids)
	if err != nil {
		return f, "", false
	}
	next.Screens[screen].UI = uiEls
	return next, key, true
}

// updateScreen returns f with screen idx transformed by fn.
func updateScreen(f flowfile.File, idx int, fn func(*flowfile.Screen)) (flowfile.File, bool) {
	if idx < 0 || idx >= len(f.Screens) {
		return f, false
	}
	next := f.Clone()
	fn(&next.Screens[idx])
	return next, true
}

// updateFlow returns f with flow idx transformed by fn.
func updateFlow(f flowfile.File, idx int, fn func(*flowfile.Flow) error) (flowfile.File, error) {
	if idx < 0 || idx >= len(f.Flows) {
		return f, fmt.Errorf("no flow %d", idx)
	}
	next := f.Clone()
	if err := fn(&next.Flows[idx]); err != nil {
		return f, err
	}
	return next, nil
}

// addFlowNode appends a new task node with a unique ID to flow idx.
func addFlowNode(f flowfile.File, flowIdx int, newStepLabel string) (flowfile.File, string, bool) {
	if flowIdx < 0 || flowIdx >= len(f.Flows) {
		return f, "", false
	}
	next := f.Clone()
	fl := &next.Flows[flowIdx]
	n := 1
	id := ""
	for {
		cand := "step-" + strconv.Itoa(n)
		if _, exists := fl.Node(cand); !exists {
			id = cand
			break
		}
		n++
	}
	if err := fl.AddNode(flowfile.Node{ID: id, Label: newStepLabel, Kind: "task"}); err != nil {
		return f, "", false
	}
	return next, nodeKey(flowIdx, id), true
}

// updateFlowNode applies patch to the node identified by key.
func updateFlowNode(f flowfile.File, key string, patch flowfile.NodePatch) (flowfile.File, bool) {
	flowIdx, id, ok := splitNode(key)
	if !ok || flowIdx >= len(f.Flows) {
		return f, false
	}
	next := f.Clone()
	if err := next.Flows[flowIdx].UpdateNode(id, patch); err != nil {
		return f, false
	}
	return next, true
}

// removeFlowNode deletes the node identified by key and its incident edges.
func removeFlowNode(f flowfile.File, key string) (flowfile.File, bool) {
	flowIdx, id, ok := splitNode(key)
	if !ok || flowIdx >= len(f.Flows) {
		return f, false
	}
	next := f.Clone()
	if err := next.Flows[flowIdx].RemoveNode(id); err != nil {
		return f, false
	}
	return next, true
}

// commitDoc applies fn to d's current file and records the change unless locked.
func commitDoc(e *Editor, d *document, group string, fn func(flowfile.File) (flowfile.File, bool)) bool {
	if e.locked() {
		return false
	}
	cur := d.doc.GetUntracked()
	next, ok := fn(cur)
	if !ok {
		return false
	}
	d.change(next, group)
	return true
}

// commitDocSelect applies fn, records the change, and selects the returned element or node key.
func commitDocSelect(e *Editor, d *document, isNode bool, fn func(flowfile.File) (flowfile.File, string, bool)) bool {
	if e.locked() {
		return false
	}
	cur := d.doc.GetUntracked()
	next, newKey, ok := fn(cur)
	if !ok {
		return false
	}
	e.cx.Batch(func() {
		d.change(next, "")
		if isNode {
			d.show(location{node: newKey})
		} else {
			d.show(location{element: newKey})
		}
	})
	return true
}

// commitDocClear applies fn, records the change, and clears element or node selection.
func commitDocClear(e *Editor, d *document, isNode bool, fn func(flowfile.File) (flowfile.File, bool)) bool {
	if e.locked() {
		return false
	}
	cur := d.doc.GetUntracked()
	next, ok := fn(cur)
	if !ok {
		return false
	}
	e.cx.Batch(func() {
		d.change(next, "")
		if isNode {
			d.selected.Set("")
		} else {
			d.element.Set("")
		}
	})
	return true
}

// splitClassPrefix splits a Tailwind token into its variant prefix (ending in ":") and base utility.
func splitClassPrefix(tok string) (prefix, utility string) {
	depth := 0
	last := -1
	for i := 0; i < len(tok); i++ {
		switch tok[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				last = i
			}
		}
	}
	if last < 0 {
		return "", tok
	}
	return tok[:last+1], tok[last+1:]
}

// replaceTailwindClass replaces unprefixed tokens matching group with next (removing them when next is ""),
// keeping unrelated tokens, variant-prefixed tokens, and important tokens intact without duplicates.
func replaceTailwindClass(classes string, group func(utility string) bool, next string) string {
	tokens := strings.Fields(classes)
	next = strings.TrimSpace(next)
	out := make([]string, 0, len(tokens)+1)
	replaced := false
	for _, tok := range tokens {
		prefix, util := splitClassPrefix(tok)
		if prefix == "" && !strings.HasPrefix(util, "!") && group(util) {
			if next != "" && !replaced {
				out = append(out, next)
				replaced = true
			}
			continue
		}
		out = append(out, tok)
	}
	if next != "" && !replaced {
		out = append(out, next)
	}
	return strings.Join(out, " ")
}

// activeTailwindClass returns the last unprefixed utility token matching group, or "".
func activeTailwindClass(classes string, group func(utility string) bool) string {
	found := ""
	for _, tok := range strings.Fields(classes) {
		prefix, util := splitClassPrefix(tok)
		if prefix == "" && !strings.HasPrefix(util, "!") && group(util) {
			found = util
		}
	}
	return found
}

// stepTailwindScale moves the active token in scale by delta (-1 or +1).
func stepTailwindScale(classes string, match func(string) bool, scale []string, delta int) string {
	if len(scale) == 0 {
		return classes
	}
	cur := activeTailwindClass(classes, match)
	idx := slices.Index(scale, cur)
	var next string
	if idx < 0 {
		if delta > 0 {
			next = scale[1]
		} else {
			next = ""
		}
	} else {
		dst := min(max(idx+delta, 0), len(scale)-1)
		next = scale[dst]
	}
	return replaceTailwindClass(classes, match, next)
}

func isFlexDirClass(u string) bool {
	switch u {
	case "flex-col", "flex-row", "flex-col-reverse", "flex-row-reverse":
		return true
	}
	return false
}

func isItemsClass(u string) bool {
	switch u {
	case "items-start", "items-center", "items-end", "items-stretch", "items-baseline":
		return true
	}
	return false
}

func isJustifyClass(u string) bool {
	switch u {
	case "justify-start", "justify-center", "justify-between", "justify-end", "justify-around", "justify-evenly":
		return true
	}
	return false
}

func isPaddingAllClass(u string) bool { return strings.HasPrefix(u, "p-") }

func isGapAllClass(u string) bool {
	return strings.HasPrefix(u, "gap-") && !strings.HasPrefix(u, "gap-x-") && !strings.HasPrefix(u, "gap-y-")
}

func isRoundedAllClass(u string) bool {
	if u == "rounded" {
		return true
	}
	if !strings.HasPrefix(u, "rounded-") {
		return false
	}
	rest := strings.TrimPrefix(u, "rounded-")
	for _, side := range []string{"t", "r", "b", "l", "s", "e", "tl", "tr", "br", "bl", "ss", "se", "es", "ee"} {
		if rest == side || strings.HasPrefix(rest, side+"-") {
			return false
		}
	}
	return true
}

func isWidthClass(u string) bool   { return strings.HasPrefix(u, "w-") }
func isHeightClass(u string) bool  { return strings.HasPrefix(u, "h-") }
func isOpacityClass(u string) bool { return strings.HasPrefix(u, "opacity-") }

func isFontSizeClass(u string) bool {
	switch u {
	case "text-xs", "text-sm", "text-base", "text-lg", "text-xl",
		"text-2xl", "text-3xl", "text-4xl", "text-5xl", "text-6xl",
		"text-7xl", "text-8xl", "text-9xl":
		return true
	}
	if inner, ok := strings.CutPrefix(u, "text-["); ok && strings.HasSuffix(inner, "]") {
		v := strings.TrimSuffix(inner, "]")
		return strings.HasSuffix(v, "px") || strings.HasSuffix(v, "rem") || strings.HasSuffix(v, "em") || strings.HasSuffix(v, "pt")
	}
	return false
}

func isFontWeightClass(u string) bool {
	switch u {
	case "font-thin", "font-extralight", "font-light", "font-normal",
		"font-medium", "font-semibold", "font-bold", "font-extrabold", "font-black":
		return true
	}
	return false
}

func isLeadingClass(u string) bool  { return strings.HasPrefix(u, "leading-") }
func isTrackingClass(u string) bool { return strings.HasPrefix(u, "tracking-") }

func isTextAlignClass(u string) bool {
	switch u {
	case "text-left", "text-center", "text-right", "text-justify", "text-start", "text-end":
		return true
	}
	return false
}

func isBgColorClass(u string) bool {
	if !strings.HasPrefix(u, "bg-") {
		return false
	}
	switch u {
	case "bg-cover", "bg-contain", "bg-auto", "bg-center", "bg-top", "bg-bottom",
		"bg-left", "bg-right", "bg-left-top", "bg-left-bottom", "bg-right-top", "bg-right-bottom",
		"bg-repeat", "bg-no-repeat", "bg-repeat-x", "bg-repeat-y", "bg-fixed", "bg-local", "bg-scroll", "bg-none":
		return false
	}
	for _, p := range []string{"bg-clip-", "bg-origin-", "bg-gradient-", "bg-linear-", "bg-radial-", "bg-conic-", "bg-blend-"} {
		if strings.HasPrefix(u, p) {
			return false
		}
	}
	return true
}

func isTextColorClass(u string) bool {
	if !strings.HasPrefix(u, "text-") || isFontSizeClass(u) || isTextAlignClass(u) {
		return false
	}
	switch u {
	case "text-wrap", "text-nowrap", "text-balance", "text-pretty", "text-ellipsis", "text-clip", "text-shadow":
		return false
	}
	return true
}

func isBorderColorClass(u string) bool {
	if !strings.HasPrefix(u, "border-") {
		return false
	}
	switch u {
	case "border-0", "border-2", "border-4", "border-8",
		"border-t", "border-r", "border-b", "border-l", "border-x", "border-y", "border-s", "border-e",
		"border-solid", "border-dashed", "border-dotted", "border-double", "border-hidden", "border-none",
		"border-collapse", "border-separate":
		return false
	}
	for _, p := range []string{"border-t-", "border-r-", "border-b-", "border-l-", "border-x-", "border-y-", "border-s-", "border-e-", "border-spacing-"} {
		if strings.HasPrefix(u, p) {
			return false
		}
	}
	if inner, ok := strings.CutPrefix(u, "border-["); ok && strings.HasSuffix(inner, "]") {
		v := strings.TrimSuffix(inner, "]")
		return !(strings.HasSuffix(v, "px") || strings.HasSuffix(v, "rem") || strings.HasSuffix(v, "em") || strings.HasSuffix(v, "pt"))
	}
	return true
}

// colorMatcherForRole returns the Tailwind conflict group predicate for a quick role class.
func colorMatcherForRole(roleClass string) func(string) bool {
	switch {
	case strings.HasPrefix(roleClass, "bg-"):
		return isBgColorClass
	case strings.HasPrefix(roleClass, "text-"):
		return isTextColorClass
	case strings.HasPrefix(roleClass, "border-"):
		return isBorderColorClass
	default:
		return func(string) bool { return false }
	}
}

// swatchClassOf converts a bg-*, text-*, or border-* color token to a bg-* class for swatch rendering.
func swatchClassOf(tok string) string {
	switch {
	case strings.HasPrefix(tok, "bg-"):
		return tok
	case strings.HasPrefix(tok, "text-"):
		return "bg-" + strings.TrimPrefix(tok, "text-")
	case strings.HasPrefix(tok, "border-"):
		return "bg-" + strings.TrimPrefix(tok, "border-")
	default:
		return ""
	}
}

// colorValueOf parses a swatch class token into an approximate core.Color for ColorPicker initialization.
func colorValueOf(tok string, vars *flowfile.Variables, modes []string) core.Color {
	name := tok
	for _, p := range []string{"bg-", "text-", "border-"} {
		if rest, ok := strings.CutPrefix(tok, p); ok {
			name = rest
			break
		}
	}
	name, _, _ = strings.Cut(name, "/")
	if inner, ok := strings.CutPrefix(name, "["); ok && strings.HasSuffix(inner, "]") {
		raw := strings.TrimSuffix(inner, "]")
		if c, err := core.ParseColor(raw); err == nil {
			return c
		}
	}
	switch name {
	case "white":
		return core.RGB(0xffffff)
	case "black":
		return core.RGB(0x000000)
	case "transparent":
		return core.RGBA(0x000000, 0)
	}
	var th *core.Theme
	if vars != nil {
		th = themeOf(vars, modes)
	} else {
		th = core.DefaultTheme()
	}
	if c, ok := th.Light.Color(name); ok {
		return c
	}
	return core.RGB(0x2563eb)
}

// projectColorVars returns color variable names from vars, putting non-shade tokens first and capping at limit.
func projectColorVars(vars *flowfile.Variables, modes []string, limit int) []string {
	if vars == nil || len(vars.Names) == 0 {
		return nil
	}
	resolved := vars.Resolve(append(slices.Clone(modes), "light"), themeColors(core.DefaultTheme(), false))
	var base, shades []string
	nameSet := make(map[string]bool, len(vars.Names))
	for _, name := range vars.Names {
		nameSet[name] = true
	}
	for _, name := range vars.Names {
		v, ok := resolved.Values[name]
		if !ok || v.Kind != flowfile.ColorValue {
			continue
		}
		if isShadeToken(name, nameSet) {
			shades = append(shades, name)
		} else {
			base = append(base, name)
		}
	}
	out := append(base, shades...)
	if limit > 0 && len(out) > limit {
		return out[:limit]
	}
	return out
}

func isShadeToken(name string, all map[string]bool) bool {
	for _, shade := range flowfile.TailwindShades {
		if root, ok := strings.CutSuffix(name, "-"+shade); ok && all[root] {
			return true
		}
	}
	return false
}

// validModeAttr validates a space-separated mode= attribute.
func validModeAttr(s string) bool {
	words := strings.Fields(s)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if !flowfile.ValidName(w) {
			return false
		}
	}
	return true
}

// validSizeText parses an optional integer size attribute within [minV, maxV].
func validSizeText(s string, minV, maxV int) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < minV || n > maxV {
		return 0, false
	}
	return n, true
}

// propInputOptions configures an editable inspector text field.
type propInputOptions struct {
	label       string
	placeholder string
	testID      string
	inputTestID string
	code        bool
	multiline   bool
	minHeight   core.Points
	maxHeight   core.Points
	liveGroup   string
	disabled    func() bool
	get         func() string
	validate    func(string) string
	commit      func(value string, group string) bool
	onBlur      func()
	applyButton bool
	leading     core.Node
	extra       core.Node
}

// propEditInput renders a labeled Sketch-style editable input that keeps focus while typing,
// syncs external changes (Undo/Redo, quick chips), and shows validation errors inline.
func propEditInput(cx *core.Scope, opt propInputOptions) core.Node {
	colors := ui.ColorsOf(cx)
	focused := core.NewSignal(cx, false)
	dirty := core.NewSignal(cx, false)
	initial := core.Untracked(cx, opt.get)
	draft := core.NewSignal(cx, initial)
	errMsg := core.NewSignal(cx, "")
	lastSeen := initial

	cx.Effect(func() {
		cur := opt.get()
		if cur != lastSeen {
			lastSeen = cur
			if !core.Untracked(cx, focused.Get) || !core.Untracked(cx, dirty.Get) {
				core.Untracked(cx, func() bool {
					draft.Set(cur)
					dirty.Set(false)
					errMsg.Set("")
					return true
				})
			}
		}
	})

	runCommit := func(val, group string) bool {
		if opt.validate != nil {
			if msg := opt.validate(val); msg != "" {
				errMsg.Set(msg)
				return false
			}
		}
		errMsg.Set("")
		if val == opt.get() {
			dirty.Set(false)
			return true
		}
		if opt.commit(val, group) {
			after := opt.get()
			lastSeen = after
			if after != val {
				draft.Set(after)
			}
			dirty.Set(false)
			return true
		}
		return false
	}

	inputStyle := core.Style{
		MinWidth:  core.Pt(0),
		FlexGrow:  1,
		FlexBasis: core.Pt(0),
		Padding:   core.Symmetric(0, 7),
		Height:    core.Pt(propControlHeight),
		FontSize:  12,
	}
	if opt.code {
		inputStyle.FontFamily = ui.TypeCode.FontFamily
		inputStyle.FontSize = 11
	}
	if opt.multiline {
		inputStyle.Height = core.Length{}
		inputStyle.Padding = core.Symmetric(5, 7)
		if opt.minHeight > 0 {
			inputStyle.MinHeight = core.Pt(opt.minHeight)
		} else {
			inputStyle.MinHeight = core.Pt(52)
		}
		if opt.maxHeight > 0 {
			inputStyle.MaxHeight = core.Pt(opt.maxHeight)
		}
	}

	in := ui.Input{
		TestID:      opt.inputTestID,
		Label:       opt.label,
		Placeholder: opt.placeholder,
		Multiline:   opt.multiline,
		Disabled:    opt.disabled,
		Value:       draft.Get,
		Style:       inputStyle,
		StyleFunc: func() core.Style {
			if errMsg.Get() != "" {
				return core.Style{BorderColor: colors.Danger()}
			}
			return core.Style{}
		},
		OnFocus: func() { focused.Set(true) },
		OnChange: func(v string) {
			draft.Set(v)
			dirty.Set(true)
			if opt.liveGroup != "" {
				if opt.validate == nil || opt.validate(v) == "" {
					errMsg.Set("")
					if opt.commit(v, opt.liveGroup) {
						lastSeen = opt.get()
						dirty.Set(false)
					}
				}
			} else if opt.validate != nil && errMsg.Get() != "" {
				errMsg.Set(opt.validate(v))
			}
		},
		OnSubmit: func(v string) {
			if opt.multiline {
				return
			}
			if opt.liveGroup != "" {
				runCommit(v, opt.liveGroup)
				if opt.onBlur != nil {
					opt.onBlur()
				}
				return
			}
			runCommit(v, "")
		},
		OnBlur: func() {
			focused.Set(false)
			group := ""
			if opt.liveGroup != "" {
				group = opt.liveGroup
			}
			if dirty.GetUntracked() {
				runCommit(draft.GetUntracked(), group)
			}
			if opt.onBlur != nil {
				opt.onBlur()
			}
			if !dirty.GetUntracked() && errMsg.GetUntracked() == "" {
				if after := core.Untracked(cx, opt.get); after != draft.GetUntracked() {
					lastSeen = after
					draft.Set(after)
				}
			}
		},
	}

	rowChildren := make([]core.Node, 0, 3)
	if opt.leading != nil {
		rowChildren = append(rowChildren, opt.leading)
	}
	rowChildren = append(rowChildren, in)
	if opt.applyButton {
		applyID := ""
		if opt.testID != "" {
			applyID = opt.testID + "-apply"
		}
		rowChildren = append(rowChildren, ui.Button{
			Text:    locales.For(cx).InspApply(),
			Variant: ui.ButtonSecondary,
			Size:    ui.SizeSmall,
			TestID:  applyID,
			Style:   core.Style{Height: core.Pt(propControlHeight), Padding: core.Symmetric(0, 8), FlexShrink: core.NoShrink},
			Disabled: func() bool {
				return (opt.disabled != nil && opt.disabled()) || draft.Get() == opt.get()
			},
			OnPress: func() {
				runCommit(draft.GetUntracked(), "")
			},
		})
	}

	children := []core.Node{
		core.Text{Content: opt.label, MaxLines: 1, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
	}
	if opt.extra != nil {
		children = append(children, opt.extra)
	}
	children = append(children, core.View{
		Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, MinWidth: core.Pt(0)},
		Children: rowChildren,
	})
	children = append(children, core.Show{
		When: func() bool { return errMsg.Get() != "" },
		Then: func(cx *core.Scope) core.Node {
			return core.Text{ContentFunc: errMsg.Get, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Danger)}
		},
	})
	return core.View{TestID: opt.testID, Style: core.Style{Gap: 3, MinWidth: core.Pt(0)}, Children: children}
}

// propSelectCell renders a labeled compact ui.Select for inspector enum fields.
func propSelectCell[T comparable](cx *core.Scope, label, testID string, options []ui.Option[T], value func() T, onChange func(T), disabled func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{TestID: testID, Style: core.Style{Gap: 3, MinWidth: core.Pt(0)}, Children: []core.Node{
		core.Text{Content: label, MaxLines: 1, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		ui.Select[T]{
			TestID:   testID + "-select",
			Label:    label,
			Options:  options,
			Value:    value,
			OnChange: onChange,
			Disabled: disabled,
			Style:    core.Style{Width: core.Pct(100), MinWidth: core.Pt(0), Height: core.Pt(propControlHeight), FontSize: 12},
		},
	}}
}

// propSectionLabel renders a muted section title inside the properties scroll view.
func propSectionLabel(cx *core.Scope, text string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{
		Content:   text,
		MaxLines:  1,
		Style:     ui.TypeCaption.Merge(core.Style{FontWeight: ui.Semibold}),
		StyleFunc: ui.Colored(colors.Muted),
	}
}

// propChip renders a compact toggleable Tailwind chip button.
func propChip(cx *core.Scope, label, testID string, icon func() *core.SVG, active func() bool, disabled func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	fg := func() core.Color {
		if active != nil && active() {
			return colors.Accent()
		}
		return colors.Text()
	}
	var kids []core.Node
	if icon != nil {
		kids = append(kids, ui.Icon(icon, 12, fg))
	}
	if label != "" {
		kids = append(kids, core.Text{
			Content:   label,
			MaxLines:  1,
			Style:     core.Style{FontSize: 11},
			StyleFunc: ui.Colored(fg),
		})
	}
	return base.Button{
		TestID:   testID,
		Label:    label,
		Selected: active,
		Disabled: disabled,
		OnPress:  func(core.PressEvent) { onPress() },
		Style: core.Style{
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Gap:            4,
			Height:         core.Pt(propChipHeight),
			Padding:        core.Symmetric(0, 6),
			CornerRadius:   ui.RadiusSmall,
			BorderWidth:    1,
			Disabled:       ui.Dimmed(),
		},
		StyleFunc: func() core.Style {
			bg, border := colors.Inset(), colors.Line()
			if active != nil && active() {
				bg = ui.Alpha(colors.Accent(), 0.14)
				border = ui.Alpha(colors.Accent(), 0.45)
			}
			return core.Style{
				Background:   bg,
				BorderColor:  border,
				Hover:        &core.Style{Background: ui.Mix(bg, colors.Text(), 0.08)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: kids,
	}
}

// propIconAction renders a compact square icon button with a tooltip.
func propIconAction(cx *core.Scope, label, testID string, icon func() *core.SVG, danger bool, disabled func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	tint := colors.Text
	if danger {
		tint = colors.Danger
	}
	btn := base.Button{
		TestID:   testID,
		Label:    label,
		Disabled: disabled,
		OnPress:  func(core.PressEvent) { onPress() },
		Style: core.Style{
			Width:          core.Pt(26),
			Height:         core.Pt(26),
			CornerRadius:   ui.RadiusSmall,
			BorderWidth:    1,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Disabled:       ui.Dimmed(),
		},
		StyleFunc: func() core.Style {
			bg := colors.Inset()
			if danger {
				bg = ui.Alpha(colors.Danger(), 0.08)
			}
			return core.Style{
				Background:   bg,
				BorderColor:  colors.Line(),
				Hover:        &core.Style{Background: ui.Mix(bg, colors.Text(), 0.08)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{ui.Icon(icon, 13, tint)},
	}
	return ui.Tooltip{Text: label, Placement: core.PlaceBottom, Trigger: btn}
}

// propClassStepper renders a compact [- value +] control for stepping a Tailwind utility scale.
func propClassStepper(cx *core.Scope, label, testID string, match func(string) bool, scale []string, getClass func() string, setClass func(string), disabled func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	stepBtn := func(icon func() *core.SVG, tip, id string, delta int) core.Node {
		return base.Button{
			TestID:   id,
			Label:    tip + " " + label,
			Disabled: disabled,
			OnPress: func(core.PressEvent) {
				next := stepTailwindScale(getClass(), match, scale, delta)
				setClass(next)
			},
			Style: core.Style{
				Width:          core.Pt(22),
				Height:         core.Pt(propControlHeight - 2),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				FlexShrink:     core.NoShrink,
				Disabled:       ui.Dimmed(),
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Hover:        &core.Style{Background: colors.Hover()},
					Active:       &core.Style{Background: colors.Pressed()},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.Icon(icon, 11, colors.Muted)},
		}
	}
	readout := func() string {
		if v := activeTailwindClass(getClass(), match); v != "" {
			return v
		}
		return "—"
	}
	return core.View{TestID: testID, Style: core.Style{Gap: 3, MinWidth: core.Pt(0)}, Children: []core.Node{
		core.Text{Content: label, MaxLines: 1, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		core.View{
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Height:       core.Pt(propControlHeight),
				CornerRadius: ui.RadiusControl,
				BorderWidth:  1,
				Overflow:     core.Hidden,
			},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors.Inset(), BorderColor: colors.Line()}
			},
			Children: []core.Node{
				stepBtn(lucide.Minus, locales.For(cx).InspDecrease(), testID+"-dec", -1),
				core.Text{
					ContentFunc: readout,
					MaxLines:    1,
					Style:       ui.TypeCode.Merge(core.Style{FontSize: 11, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), TextAlign: core.TextAlignCenter}),
					StyleFunc:   ui.Colored(colors.Text),
				},
				stepBtn(lucide.Plus, locales.For(cx).InspIncrease(), testID+"-inc", 1),
			},
		},
	}}
}

// colorSwatchBox draws a small preview square for a Tailwind color class token.
func colorSwatchBox(cx *core.Scope, cls string, vars *flowfile.Variables, size core.Points) core.Node {
	colors := ui.ColorsOf(cx)
	bgCls := swatchClassOf(cls)
	valid := bgCls != "" && (len(core.UnknownClasses(bgCls)) == 0 || knownByVariables(bgCls, vars))
	var fill core.Node
	if valid {
		fill = modal(cx, func(*core.Scope) core.Node {
			return core.View{Class: bgCls, Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0)}}
		}, vars, nil, "", core.AppearanceSystem)
	}
	kids := []core.Node{base.Checkerboard(propCheckerColor, propCheckerSize)}
	if fill != nil {
		kids = append(kids, fill)
	}
	return core.View{
		Style: core.Style{
			Width:        core.Pt(size),
			Height:       core.Pt(size),
			CornerRadius: ui.RadiusSmall,
			BorderWidth:  1,
			Overflow:     core.Hidden,
			FlexShrink:   core.NoShrink,
		},
		StyleFunc: func() core.Style { return core.Style{BorderColor: colors.Line()} },
		Children:  kids,
	}
}

// propColorRow renders a swatch popover (ui.ColorPicker + project color vars) alongside a direct class token input.
func propColorRow(cx *core.Scope, label, prefix, testID string, match func(string) bool, getClass func() string, setToken func(string), vars *flowfile.Variables, varNames []string, disabled func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	open := core.NewSignal(cx, false)
	swatchTrigger := core.Dynamic(func(cx *core.Scope) core.Node {
		tok := activeTailwindClass(getClass(), match)
		return colorSwatchBox(cx, tok, vars, propSwatchSize)
	})
	var varSwatches []core.Node
	for _, name := range varNames {
		tok := prefix + name
		n := name
		varSwatches = append(varSwatches, base.Button{
			TestID:   testID + "-var-" + n,
			Label:    tok,
			Disabled: disabled,
			OnPress: func(core.PressEvent) {
				setToken(tok)
				open.Set(false)
			},
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          4,
				Padding:      core.Symmetric(2, 6),
				CornerRadius: ui.RadiusSmall,
				BorderWidth:  1,
			},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors.Inset(), BorderColor: colors.Line(), Hover: &core.Style{Background: colors.Hover()}}
			},
			Children: []core.Node{
				colorSwatchBox(cx, tok, vars, 12),
				core.Text{Content: n, MaxLines: 1, Style: core.Style{FontSize: 11}, StyleFunc: ui.Colored(colors.Text)},
			},
		})
	}
	popChildren := []core.Node{
		ui.ColorPicker{
			Format:   base.ColorFormatHex,
			NoAlpha:  true,
			Disabled: disabled,
			Value: func() core.Color {
				return colorValueOf(activeTailwindClass(getClass(), match), vars, nil)
			},
			OnChangeEnd: func(_ core.Color, formatted string) {
				if formatted != "" {
					setToken(prefix + "[" + strings.ToLower(formatted) + "]")
				}
			},
		},
	}
	if len(varSwatches) > 0 {
		popChildren = append(popChildren,
			propSectionLabel(cx, locales.For(cx).Variables()),
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: varSwatches},
		)
	}
	pickerPopover := base.Popover{
		Open:         open.Get,
		OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
		Disabled:     disabled,
		Placement:    core.PlaceLeft,
		Offset:       6,
		Margin:       8,
		Label:        label,
		TestID:       testID + "-picker",
		Style: core.Style{
			Width:          core.Pt(propSwatchSize + 4),
			Height:         core.Pt(propControlHeight),
			CornerRadius:   ui.RadiusSmall,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			FlexShrink:     core.NoShrink,
			Disabled:       ui.Dimmed(),
		},
		Trigger:    swatchTrigger,
		PopupStyle: core.Style{Padding: core.All(12), Gap: 8, MaxWidth: core.Pt(288)},
		PopupStyleFunc: func() core.Style {
			return ui.FinOf(cx).Menu().Over(core.Style{CornerRadius: ui.RadiusCard, BorderWidth: 1})
		},
		Children: popChildren,
	}

	return propEditInput(cx, propInputOptions{
		label:       label,
		placeholder: prefix + "...",
		testID:      testID,
		inputTestID: testID + "-input",
		code:        true,
		disabled:    disabled,
		leading:     pickerPopover,
		get:         func() string { return activeTailwindClass(getClass(), match) },
		commit: func(val, _ string) bool {
			val = strings.TrimSpace(val)
			if val != "" && !strings.HasPrefix(val, prefix) {
				val = prefix + val
			}
			setToken(val)
			return true
		},
	})
}

// elementProperties renders the editable properties panel for a selected design or component element.
func elementProperties(cx *core.Scope, e *Editor, d *document, key string, elKind string, tr locales.Messages) core.Node {
	colors := ui.ColorsOf(cx)
	disabled := editorDisabled(e)
	noteOpen := core.NewSignal(cx, false)
	// Snapshot the element without tracking so edits never tear down focused inputs in propsBody's Dynamic scope.
	el0, _ := elementOf(d.doc.GetUntracked(), key)
	getEl := func() (flowfile.Element, bool) {
		return elementOf(d.doc.Get(), key)
	}
	getAttr := func(attr string) string {
		if el, ok := getEl(); ok {
			return el.Attr(attr)
		}
		return ""
	}
	getClass := func() string { return getAttr("class") }
	setAttr := func(attr, val, group string) bool {
		return commitDoc(e, d, group, func(f flowfile.File) (flowfile.File, bool) {
			return elementSetAttr(f, key, attr, val)
		})
	}
	setClassFull := func(val string) bool {
		return setAttr("class", strings.Join(strings.Fields(val), " "), "")
	}
	setClassGroup := func(match func(string) bool, replacement string) bool {
		return commitDoc(e, d, "", func(f flowfile.File) (flowfile.File, bool) {
			return elementSetClass(f, key, match, replacement)
		})
	}
	clearGroup := func(group string) func() {
		return func() {
			if d.group == group {
				d.group = ""
			}
		}
	}
	fieldGroup := func(name string) string { return "prop:" + key + ":" + name }
	isFill := elKind == "fill"

	// Header row: Kind and Path side-by-side to preserve compact 2-column identity layout.
	identity := []core.Node{
		propField(cx, tr.PropKind(), elKind, true, "prop-kind"),
		propCell(cx, tr.PropPath(), "prop-path", core.Text{
			ContentFunc: func() string { return keyLabel(d.doc.Get(), key) },
			Style:       ui.TypeCode.Merge(core.Style{MinWidth: core.Pt(0)}),
			StyleFunc:   ui.Colored(colors.Text),
		}),
	}

	// Structure actions row.
	actions := []core.Node{
		propIconAction(cx, tr.InspMoveUp(), "prop-action-move-up", lucide.ArrowUp, false,
			func() bool { return disabled() || !canMoveElement(d.doc.Get(), key, -1) },
			func() {
				commitDocSelect(e, d, false, func(f flowfile.File) (flowfile.File, string, bool) { return moveElement(f, key, -1) })
			}),
		propIconAction(cx, tr.InspMoveDown(), "prop-action-move-down", lucide.ArrowDown, false,
			func() bool { return disabled() || !canMoveElement(d.doc.Get(), key, 1) },
			func() {
				commitDocSelect(e, d, false, func(f flowfile.File) (flowfile.File, string, bool) { return moveElement(f, key, 1) })
			}),
	}
	if !isFill {
		actions = append(actions,
			propIconAction(cx, tr.InspDuplicate(), "prop-action-duplicate", lucide.Copy, false, disabled,
				func() {
					commitDocSelect(e, d, false, func(f flowfile.File) (flowfile.File, string, bool) { return duplicateElement(f, key) })
				}),
			propIconAction(cx, tr.InspWrapInBox(), "prop-action-wrap", lucide.Group, false, disabled,
				func() {
					commitDocSelect(e, d, false, func(f flowfile.File) (flowfile.File, string, bool) { return wrapElement(f, key) })
				}),
		)
	}
	if elKind == "box" {
		actions = append(actions, propIconAction(cx, tr.InspUnwrapBox(), "prop-action-unwrap", lucide.Ungroup, false,
			func() bool {
				el, ok := getEl()
				return disabled() || !ok || len(el.Children) == 0
			},
			func() {
				commitDocSelect(e, d, false, func(f flowfile.File) (flowfile.File, string, bool) { return unwrapElement(f, key) })
			}))
	}
	actions = append(actions,
		core.View{Style: core.Style{FlexGrow: 1}},
		propIconAction(cx, tr.Delete(), "prop-action-delete", lucide.Trash, true, disabled,
			func() {
				commitDocClear(e, d, false, func(f flowfile.File) (flowfile.File, bool) { return deleteElement(f, key) })
			}),
	)
	structureNodes := []core.Node{
		core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4}, Children: actions},
	}
	if elKind == "box" || elKind == "slot" {
		addBtns := []struct {
			kind  string
			label string
			icon  func() *core.SVG
		}{
			{"box", "Box", lucide.Square},
			{"text", "Text", lucide.Type},
			{"icon", "Icon", lucide.Shapes},
			{"image", "Image", lucide.Image},
		}
		chips := make([]core.Node, 0, len(addBtns))
		for _, item := range addBtns {
			k := item.kind
			chips = append(chips, propChip(cx, item.label, "prop-add-"+k, item.icon, nil, disabled, func() {
				commitDocSelect(e, d, false, func(f flowfile.File) (flowfile.File, string, bool) {
					return addChildElement(f, key, k)
				})
			}))
		}
		structureNodes = append(structureNodes, core.View{
			Style: core.Style{Gap: 4},
			Children: []core.Node{
				propSectionLabel(cx, tr.InspAddChild()),
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: chips},
			},
		})
	}

	seen := map[string]bool{
		"name": true, "key": true, "outlet": true, "panel": true, "glass": true,
		"mode": true, "mask": true, "variant": true, "state": true,
		"note": true, "src": true, "poster": true, "tap": true, "class": true,
		"camera": elKind == "model", "scene-camera": elKind == "model", "spin": elKind == "model",
		"lighting": elKind == "model", "shading": elKind == "model",
		"sky": elKind == "model", "grid": elKind == "model", "floor": elKind == "model",
		"isolate": elKind == "model", "hide": elKind == "model",
		"params": elKind == "model", "seed": elKind == "model",
		"anim": elKind == "model", "anim-time": elKind == "model",
	}

	// Identity attribute fields.
	var attrCells []core.Node
	if !isFill {
		attrCells = append(attrCells, propEditInput(cx, propInputOptions{
			label: tr.PropName(), testID: "prop-name", inputTestID: "prop-name-input", code: true, disabled: disabled,
			get: func() string { return getAttr("name") },
			validate: func(v string) string {
				if v != "" && !flowfile.ValidName(v) {
					return tr.InspInvalidName()
				}
				return ""
			},
			commit: func(v, g string) bool { return setAttr("name", strings.TrimSpace(v), g) },
		}))
		if elKind == "text" || elKind == "span" || el0.Attr("key") != "" {
			attrCells = append(attrCells, propEditInput(cx, propInputOptions{
				label: tr.PropKey(), testID: "prop-key", inputTestID: "prop-key-input", code: true, disabled: disabled,
				get: func() string { return getAttr("key") },
				validate: func(v string) string {
					if v != "" && !flowfile.ValidKey(v) {
						return tr.InspInvalidKey()
					}
					return ""
				},
				commit: func(v, g string) bool { return setAttr("key", strings.TrimSpace(v), g) },
			}))
		}
		if elKind == "box" || el0.Attr("outlet") != "" {
			attrCells = append(attrCells, propEditInput(cx, propInputOptions{
				label: tr.PropOutlet(), testID: "prop-outlet", inputTestID: "prop-outlet-input", code: true, disabled: disabled,
				get: func() string { return getAttr("outlet") },
				validate: func(v string) string {
					if v != "" && !flowfile.ValidName(v) {
						return tr.InspInvalidName()
					}
					return ""
				},
				commit: func(v, g string) bool { return setAttr("outlet", strings.TrimSpace(v), g) },
			}))
		}
		if elKind == "use" || el0.Attr("variant") != "" {
			attrCells = append(attrCells, propEditInput(cx, propInputOptions{
				label: tr.InspVariant(), testID: "prop-variant", inputTestID: "prop-variant-input", code: true, disabled: disabled,
				get:    func() string { return getAttr("variant") },
				commit: func(v, g string) bool { return setAttr("variant", strings.TrimSpace(v), g) },
			}))
		}
		if elKind == "use" || el0.Attr("state") != "" {
			attrCells = append(attrCells, propEditInput(cx, propInputOptions{
				label: tr.InspState(), testID: "prop-state", inputTestID: "prop-state-input", code: true, disabled: disabled,
				get: func() string { return getAttr("state") },
				validate: func(v string) string {
					if v != "" {
						if _, msg := flowfile.ParseStates(v); msg != "" {
							return tr.InspInvalidState()
						}
					}
					return ""
				},
				commit: func(v, g string) bool { return setAttr("state", strings.TrimSpace(v), g) },
			}))
		}
		if elKind == "box" || elKind == "slot" || elKind == "use" || el0.Attr("glass") != "" {
			opts := make([]ui.Option[string], 0, len(glassOptions))
			for _, g := range glassOptions {
				lbl := g
				if g == "" {
					lbl = tr.InspNone()
				}
				opts = append(opts, ui.Option[string]{Value: g, Label: lbl})
			}
			attrCells = append(attrCells, propSelectCell(cx, tr.PropGlass(), "prop-glass", opts,
				func() string { return getAttr("glass") },
				func(v string) { setAttr("glass", v, "") },
				disabled))
		}
		if elKind == "box" || elKind == "image" || el0.Attr("mask") != "" {
			attrCells = append(attrCells, propEditInput(cx, propInputOptions{
				label: tr.InspMask(), testID: "prop-mask", inputTestID: "prop-mask-input", code: true, disabled: disabled,
				get: func() string { return getAttr("mask") },
				validate: func(v string) string {
					if v != "" {
						if _, err := flowfile.ParseMask(v); err != nil {
							return tr.InspInvalidMask()
						}
					}
					return ""
				},
				commit: func(v, g string) bool {
					v = strings.TrimSpace(v)
					if v != "" {
						if m, err := flowfile.ParseMask(v); err == nil {
							v = m.String()
						}
					}
					return setAttr("mask", v, g)
				},
			}))
		}
		attrCells = append(attrCells, propEditInput(cx, propInputOptions{
			label: tr.PropMode(), testID: "prop-mode", inputTestID: "prop-mode-input", code: true, disabled: disabled,
			get: func() string { return getAttr("mode") },
			validate: func(v string) string {
				if v != "" && !validModeAttr(v) {
					return tr.InspInvalidMode()
				}
				return ""
			},
			commit: func(v, g string) bool { return setAttr("mode", strings.Join(strings.Fields(v), " "), g) },
		}))
		if el0.Attr("panel") != "" {
			attrCells = append(attrCells, propEditInput(cx, propInputOptions{
				label: tr.PropPanel(), testID: "prop-panel", inputTestID: "prop-panel-input", code: true, disabled: disabled,
				get: func() string { return getAttr("panel") },
				validate: func(v string) string {
					if v != "" && !flowfile.ValidID(v) {
						return tr.InspInvalidName()
					}
					return ""
				},
				commit: func(v, g string) bool { return setAttr("panel", strings.TrimSpace(v), g) },
			}))
		}
	}

	// Content section: Text, Src, Poster, Model info, Note.
	var content []core.Node
	if elKind != "box" && elKind != "rich" {
		label := tr.PropText()
		code := false
		multiline := false
		var leading core.Node
		var validate func(string) string
		liveGroup := fieldGroup("text")
		switch elKind {
		case "use":
			label, code, liveGroup = tr.PropComponent(), true, ""
			leading = core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{ui.Icon(lucide.Component, 14, ui.Fixed(componentColor))}}
			validate = func(v string) string {
				if !flowfile.ValidComponentName(strings.TrimSpace(v)) {
					return tr.InspInvalidComponent()
				}
				return ""
			}
		case "icon":
			label, code, liveGroup = tr.PropIcon(), true, ""
			leading = core.Dynamic(func(*core.Scope) core.Node {
				name := ""
				if el, ok := getEl(); ok {
					name = el.Text
				}
				return core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{ui.Icon(iconNamed(name), 14, colors.Text)}}
			})
			validate = func(v string) string {
				if _, ok := flowfile.IconName(strings.TrimSpace(v)); !ok {
					return tr.InspInvalidIcon()
				}
				return ""
			}
		case "slot", "fill":
			label, code = tr.PropSlot(), true
		case "svg":
			label, code, multiline, liveGroup = tr.PropText(), true, true, ""
			validate = func(v string) string {
				if _, ok := parseSVGSourceFor(v, e.assets.Get(), e.assets.Get().variables().Defaults(), e.DesignTheme() == core.AppearanceDark); !ok {
					return tr.InspInvalidSVG()
				}
				return ""
			}
		}
		var svgExtra core.Node
		if elKind == "svg" {
			svgExtra = core.Dynamic(func(cx *core.Scope) core.Node {
				el, ok := getEl()
				if !ok {
					return core.Group(nil)
				}
				if doc, ok := parseSVGSourceFor(el.Text, e.assets.Get(), e.assets.Get().variables().Defaults(), e.DesignTheme() == core.AppearanceDark); ok {
					return core.View{
						Style: core.Style{
							Padding: core.All(8), CornerRadius: ui.RadiusControl, BorderWidth: 1,
							AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
						},
						StyleFunc: func() core.Style { return core.Style{Background: colors.Inset(), BorderColor: colors.Line()} },
						Children: []core.Node{
							core.SVGView{SVG: doc, TestID: "prop-text-preview", Style: core.Style{Width: core.Pct(100), Height: core.Pt(svgPreviewHeight)}, StyleFunc: ui.Colored(colors.Text)},
						},
					}
				}
				return core.Group(nil)
			})
		}
		content = append(content, propEditInput(cx, propInputOptions{
			label:       label,
			testID:      "prop-text",
			inputTestID: "prop-text-input",
			code:        code,
			multiline:   multiline,
			minHeight:   68,
			maxHeight:   140,
			liveGroup:   liveGroup,
			disabled:    disabled,
			leading:     leading,
			extra:       svgExtra,
			validate:    validate,
			applyButton: elKind == "svg",
			onBlur:      clearGroup(liveGroup),
			get: func() string {
				if el, ok := getEl(); ok {
					return el.Text
				}
				return ""
			},
			commit: func(v, g string) bool {
				if elKind == "icon" {
					if canon, ok := flowfile.IconName(strings.TrimSpace(v)); ok {
						v = canon
					}
				}
				return commitDoc(e, d, g, func(f flowfile.File) (flowfile.File, bool) {
					return elementSetText(f, key, v)
				})
			},
		}))
	}

	if elKind == "image" || elKind == "video" || elKind == "model" || elKind == "avatar" || elKind == "chart" || elKind == "table" || el0.Attr("src") != "" {
		srcPreview := core.Dynamic(func(cx *core.Scope) core.Node {
			src := getAttr("src")
			if doc, ok := parseSVGSourceFor(src, e.assets.Get(), e.assets.Get().variables().Defaults(), e.DesignTheme() == core.AppearanceDark); ok {
				return core.View{
					Style: core.Style{
						Padding: core.All(8), CornerRadius: ui.RadiusControl, BorderWidth: 1,
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
					},
					StyleFunc: func() core.Style { return core.Style{Background: colors.Inset(), BorderColor: colors.Line()} },
					Children: []core.Node{
						core.SVGView{SVG: doc, TestID: "prop-src-preview", Style: core.Style{Width: core.Pct(100), Height: core.Pt(svgPreviewHeight)}, StyleFunc: ui.Colored(colors.Text)},
					},
				}
			}
			return core.Group(nil)
		})
		srcGroup := fieldGroup("src")
		content = append(content, propEditInput(cx, propInputOptions{
			label: tr.PropSrc(), testID: "prop-src", inputTestID: "prop-src-input", code: true,
			liveGroup: srcGroup, onBlur: clearGroup(srcGroup), disabled: disabled, extra: srcPreview,
			get:    func() string { return getAttr("src") },
			commit: func(v, g string) bool { return setAttr("src", strings.TrimSpace(v), g) },
		}))
	}
	if elKind == "video" || el0.Attr("poster") != "" {
		posterGroup := fieldGroup("poster")
		content = append(content, propEditInput(cx, propInputOptions{
			label: tr.InspPoster(), testID: "prop-poster", inputTestID: "prop-poster-input", code: true,
			liveGroup: posterGroup, onBlur: clearGroup(posterGroup), disabled: disabled,
			get:    func() string { return getAttr("poster") },
			commit: func(v, g string) bool { return setAttr("poster", strings.TrimSpace(v), g) },
		}))
	}

	if elKind == "model" {
		if el, ok := elementOf(d.doc.GetUntracked(), key); ok {
			camera := el.Camera()
			modelFields := []core.Node{
				propField(cx, tr.PropCamera(), degrees(camera.Azimuth)+" "+degrees(camera.Elevation), true, "prop-camera"),
				propField(cx, tr.PropSpin(), tr.DegreesPerSecond(degrees(el.Spin())), true, "prop-spin"),
			}
			for _, spec := range []struct {
				key   string
				label string
			}{
				{"scene-camera", tr.PropSceneCamera()},
				{"lighting", tr.PropLighting()},
				{"shading", tr.PropShading()},
				{"sky", tr.PropSky()},
				{"grid", tr.PropGrid()},
				{"floor", tr.PropFloor()},
				{"seed", tr.PropSeed()},
				{"anim-time", tr.PropAnimTime()},
			} {
				if v := el.Attr(spec.key); v != "" {
					modelFields = append(modelFields, propField(cx, spec.label, v, true, "prop-"+spec.key))
				}
			}
			content = append(content, propGrid(modelFields)...)
			for _, spec := range []struct {
				key   string
				label string
			}{
				{"anim", tr.PropAnim()},
				{"isolate", tr.PropIsolate()},
				{"hide", tr.PropHide()},
				{"params", tr.PropParams()},
			} {
				if v := el.Attr(spec.key); v != "" {
					content = append(content, propField(cx, spec.label, v, true, "prop-"+spec.key))
				}
			}
		}
	}

	content = append(content, primitivePropertyFields(cx, elKind, fieldGroup, getAttr, setAttr, disabled, tr)...)

	// Note stays hidden when empty unless the user clicks Add note, preserving clean inspector density.
	noteGroup := fieldGroup("note")
	content = append(content, core.Show{
		When: func() bool { return noteOpen.Get() || getAttr("note") != "" },
		Then: func(cx *core.Scope) core.Node {
			return propEditInput(cx, propInputOptions{
				label: tr.Note(), testID: "prop-note", inputTestID: "prop-note-edit",
				multiline: true, minHeight: 44, maxHeight: 110,
				liveGroup: noteGroup,
				onBlur: func() {
					clearGroup(noteGroup)()
					if getAttr("note") == "" {
						noteOpen.Set(false)
					}
				},
				disabled: disabled,
				get:      func() string { return getAttr("note") },
				commit: func(v, g string) bool {
					return commitDoc(e, d, g, func(f flowfile.File) (flowfile.File, bool) {
						return elementSetNote(f, key, v)
					})
				},
			})
		},
		Else: func(cx *core.Scope) core.Node {
			return ui.Button{
				Text:     tr.InspAddNote(),
				Icon:     lucide.StickyNote,
				Variant:  ui.ButtonGhost,
				Size:     ui.SizeSmall,
				TestID:   "prop-note-add",
				Disabled: disabled,
				Style:    core.Style{AlignSelf: core.AlignStart, Padding: core.Symmetric(0, 6)},
				OnPress:  func() { noteOpen.Set(true) },
			}
		},
	})

	var groups [][]core.Node
	groups = append(groups, append(propGrid(identity), structureNodes...))
	if len(attrCells) > 0 {
		groups = append(groups, propGrid(attrCells))
	}
	groups = append(groups, content)

	if !isFill {
		// Tap & Class editor.
		tapSummary := core.Dynamic(func(cx *core.Scope) core.Node {
			tap := getAttr("tap")
			if tap == "" {
				return core.Group(nil)
			}
			t, err := flowfile.ParseTap(tap)
			if err != nil {
				return core.Group(nil)
			}
			return core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
				Children: []core.Node{
					ui.Icon(lucide.MousePointerClick, 13, colors.Muted),
					core.Text{Content: tapLabel(tr, t), TestID: "prop-tap-text", Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Text)},
				},
			}
		})
		styleGroup := []core.Node{
			propEditInput(cx, propInputOptions{
				label: tr.PropTap(), testID: "prop-tap", inputTestID: "prop-tap-input", code: true,
				disabled: disabled, extra: tapSummary,
				get: func() string { return getAttr("tap") },
				validate: func(v string) string {
					if v != "" {
						if _, err := flowfile.ParseTap(v); err != nil {
							return tr.InspInvalidTap()
						}
					}
					return ""
				},
				commit: func(v, g string) bool { return setAttr("tap", strings.TrimSpace(v), g) },
			}),
			propEditInput(cx, propInputOptions{
				label: tr.PropClass(), testID: "prop-class", inputTestID: "prop-class-input", code: true,
				applyButton: true, disabled: disabled,
				get:    getClass,
				commit: func(v, _ string) bool { return setClassFull(v) },
			}),
		}

		// Quick Layout controls.
		dirChips := []core.Node{
			propChip(cx, tr.InspColumn(), "prop-dir-col", lucide.Rows2,
				func() bool {
					dir := activeTailwindClass(getClass(), isFlexDirClass)
					return dir == "" || dir == "flex-col"
				},
				disabled, func() { setClassGroup(isFlexDirClass, "flex-col") }),
			propChip(cx, tr.InspRow(), "prop-dir-row", lucide.Columns2,
				func() bool { return activeTailwindClass(getClass(), isFlexDirClass) == "flex-row" },
				disabled, func() { setClassGroup(isFlexDirClass, "flex-row") }),
		}
		var alignChips []core.Node
		for _, a := range []string{"start", "center", "end", "stretch"} {
			cls := "items-" + a
			alignChips = append(alignChips, propChip(cx, a, "prop-"+cls, nil,
				func() bool { return activeTailwindClass(getClass(), isItemsClass) == cls },
				disabled, func() {
					if activeTailwindClass(getClass(), isItemsClass) == cls {
						setClassGroup(isItemsClass, "")
					} else {
						setClassGroup(isItemsClass, cls)
					}
				}))
		}
		var justifyChips []core.Node
		for _, j := range []string{"start", "center", "between", "end"} {
			cls := "justify-" + j
			justifyChips = append(justifyChips, propChip(cx, j, "prop-"+cls, nil,
				func() bool { return activeTailwindClass(getClass(), isJustifyClass) == cls },
				disabled, func() {
					if activeTailwindClass(getClass(), isJustifyClass) == cls {
						setClassGroup(isJustifyClass, "")
					} else {
						setClassGroup(isJustifyClass, cls)
					}
				}))
		}
		layoutGroup := []core.Node{
			propSectionLabel(cx, tr.InspLayout()),
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: dirChips},
			core.View{Style: core.Style{Gap: 3}, Children: []core.Node{
				core.Text{Content: tr.InspAlign(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: alignChips},
			}},
			core.View{Style: core.Style{Gap: 3}, Children: []core.Node{
				core.Text{Content: tr.InspJustify(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: justifyChips},
			}},
		}

		// Quick Spacing & Size steppers.
		setClassVoid := func(v string) { setClassFull(v) }
		spacingSteppers := []core.Node{
			propClassStepper(cx, tr.InspPadding(), "prop-step-p", isPaddingAllClass, paddingScale, getClass, setClassVoid, disabled),
			propClassStepper(cx, tr.InspGap(), "prop-step-gap", isGapAllClass, gapScale, getClass, setClassVoid, disabled),
			propClassStepper(cx, tr.InspRadius(), "prop-step-rounded", isRoundedAllClass, roundedScale, getClass, setClassVoid, disabled),
			propClassStepper(cx, tr.InspOpacity(), "prop-step-opacity", isOpacityClass, opacityScale, getClass, setClassVoid, disabled),
			propClassStepper(cx, tr.InspWidth(), "prop-step-w", isWidthClass, widthScale, getClass, setClassVoid, disabled),
			propClassStepper(cx, tr.InspHeight(), "prop-step-h", isHeightClass, heightScale, getClass, setClassVoid, disabled),
		}
		spacingGroup := append([]core.Node{propSectionLabel(cx, tr.InspSpacing())}, propGrid(spacingSteppers)...)

		groups = append(groups, styleGroup, layoutGroup, spacingGroup)

		// Quick Typography controls.
		if elKind == "text" || elKind == "rich" || elKind == "span" || elKind == "icon" || elKind == "box" || elKind == "use" || elKind == "slot" {
			mkOpts := func(vals []string, prefix string) []ui.Option[string] {
				opts := make([]ui.Option[string], 0, len(vals))
				for _, v := range vals {
					lbl := strings.TrimPrefix(v, prefix)
					if v == "" {
						lbl = tr.InspNone()
					}
					opts = append(opts, ui.Option[string]{Value: v, Label: lbl})
				}
				return opts
			}
			var alignTextChips []core.Node
			for _, item := range []struct {
				cls  string
				icon func() *core.SVG
			}{
				{"text-left", lucide.TextAlignStart},
				{"text-center", lucide.TextAlignCenter},
				{"text-right", lucide.TextAlignEnd},
			} {
				cls := item.cls
				alignTextChips = append(alignTextChips, propChip(cx, "", "prop-"+cls, item.icon,
					func() bool { return activeTailwindClass(getClass(), isTextAlignClass) == cls },
					disabled, func() {
						if activeTailwindClass(getClass(), isTextAlignClass) == cls {
							setClassGroup(isTextAlignClass, "")
						} else {
							setClassGroup(isTextAlignClass, cls)
						}
					}))
			}
			typeGroup := append(
				[]core.Node{propSectionLabel(cx, tr.InspTypography())},
				propGrid([]core.Node{
					propSelectCell(cx, tr.InspFontSize(), "prop-font-size", mkOpts(fontSizeOptions, "text-"),
						func() string { return activeTailwindClass(getClass(), isFontSizeClass) },
						func(v string) { setClassGroup(isFontSizeClass, v) }, disabled),
					propSelectCell(cx, tr.InspFontWeight(), "prop-font-weight", mkOpts(fontWeightOptions, "font-"),
						func() string { return activeTailwindClass(getClass(), isFontWeightClass) },
						func(v string) { setClassGroup(isFontWeightClass, v) }, disabled),
					propSelectCell(cx, tr.InspLineHeight(), "prop-leading", mkOpts(leadingOptions, "leading-"),
						func() string { return activeTailwindClass(getClass(), isLeadingClass) },
						func(v string) { setClassGroup(isLeadingClass, v) }, disabled),
					propSelectCell(cx, tr.InspLetterSpacing(), "prop-tracking", mkOpts(trackingOptions, "tracking-"),
						func() string { return activeTailwindClass(getClass(), isTrackingClass) },
						func(v string) { setClassGroup(isTrackingClass, v) }, disabled),
				})...,
			)
			typeGroup = append(typeGroup, core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
				Children: []core.Node{
					core.Text{Content: tr.InspAlign(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
					core.View{Style: core.Style{Direction: core.Row, Gap: 4}, Children: alignTextChips},
				},
			})
			groups = append(groups, typeGroup)
		}

		// Quick Colors & Theme role tokens.
		vars := core.Untracked(cx, e.assets.Get).variables()
		varNames := projectColorVars(vars, nil, propColorMaxVars)
		roleChips := make([]core.Node, 0, len(themeRoleClasses))
		for _, roleCls := range themeRoleClasses {
			cls := roleCls
			matcher := colorMatcherForRole(cls)
			roleChips = append(roleChips, base.Button{
				TestID:   "prop-role-" + cls,
				Label:    cls,
				Selected: func() bool { return activeTailwindClass(getClass(), matcher) == cls },
				Disabled: disabled,
				OnPress:  func(core.PressEvent) { setClassGroup(matcher, cls) },
				Style: core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          4,
					Height:       core.Pt(propChipHeight),
					Padding:      core.Symmetric(0, 6),
					CornerRadius: ui.RadiusSmall,
					BorderWidth:  1,
					Disabled:     ui.Dimmed(),
				},
				StyleFunc: func() core.Style {
					bg, border := colors.Inset(), colors.Line()
					if activeTailwindClass(getClass(), matcher) == cls {
						bg = ui.Alpha(colors.Accent(), 0.14)
						border = ui.Alpha(colors.Accent(), 0.45)
					}
					return core.Style{Background: bg, BorderColor: border, Hover: &core.Style{Background: ui.Mix(bg, colors.Text(), 0.08)}, FocusVisible: ui.FocusRing(cx, -2)}
				},
				Children: []core.Node{
					colorSwatchBox(cx, cls, vars, 10),
					core.Text{Content: cls, MaxLines: 1, Style: ui.TypeCode.Merge(core.Style{FontSize: 10}), StyleFunc: ui.Colored(colors.Text)},
				},
			})
		}
		colorGroup := []core.Node{
			propSectionLabel(cx, tr.InspColors()),
			propColorRow(cx, tr.InspBackground(), "bg-", "prop-bg", isBgColorClass, getClass,
				func(tok string) { setClassGroup(isBgColorClass, tok) }, vars, varNames, disabled),
			propColorRow(cx, tr.InspTextColor(), "text-", "prop-text-color", isTextColorClass, getClass,
				func(tok string) { setClassGroup(isTextColorClass, tok) }, vars, varNames, disabled),
			core.View{Style: core.Style{Gap: 3}, Children: []core.Node{
				core.Text{Content: tr.InspThemeRoles(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: roleChips},
			}},
		}
		if len(varNames) > 0 {
			var varChips []core.Node
			for _, name := range varNames {
				cls := "bg-" + name
				varChips = append(varChips, base.Button{
					TestID:   "prop-var-" + name,
					Label:    cls,
					Disabled: disabled,
					OnPress:  func(core.PressEvent) { setClassGroup(isBgColorClass, cls) },
					Style: core.Style{
						Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4,
						Height: core.Pt(propChipHeight), Padding: core.Symmetric(0, 6),
						CornerRadius: ui.RadiusSmall, BorderWidth: 1, Disabled: ui.Dimmed(),
					},
					StyleFunc: func() core.Style {
						return core.Style{Background: colors.Inset(), BorderColor: colors.Line(), Hover: &core.Style{Background: colors.Hover()}, FocusVisible: ui.FocusRing(cx, -2)}
					},
					Children: []core.Node{
						colorSwatchBox(cx, cls, vars, 10),
						core.Text{Content: name, MaxLines: 1, Style: ui.TypeCode.Merge(core.Style{FontSize: 10}), StyleFunc: ui.Colored(colors.Text)},
					},
				})
			}
			colorGroup = append(colorGroup, core.View{Style: core.Style{Gap: 3}, Children: []core.Node{
				core.Text{Content: tr.Variables(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4}, Children: varChips},
			}})
		}
		groups = append(groups, colorGroup)
	}

	// Preserve read-only visibility of any extra custom attributes (such as use overrides or image slicing).
	if el, ok := elementOf(d.doc.GetUntracked(), key); ok {
		var extra []core.Node
		for _, k := range slices.Sorted(maps.Keys(el.Attrs)) {
			if seen[k] || el.Attrs[k] == "" {
				continue
			}
			v := el.Attrs[k]
			if doc, ok := parseSVGSourceFor(v, core.Untracked(cx, e.assets.Get), core.Untracked(cx, e.assets.Get).variables().Defaults(), e.DesignTheme() == core.AppearanceDark); ok {
				extra = append(extra, propSVGPreview(cx, k, doc, svgCaption(v), "prop-"+k))
			} else {
				extra = append(extra, propField(cx, k, v, true, "prop-"+k))
			}
		}
		if len(extra) > 0 {
			groups = append(groups, extra)
		}
	}

	return propGroups(cx, groups...)
}

// screenProperties renders editable properties for a selected screen or component root.
func screenProperties(cx *core.Scope, e *Editor, d *document, idx int, tr locales.Messages) core.Node {
	colors := ui.ColorsOf(cx)
	disabled := editorDisabled(e)
	getFile := func() flowfile.File { return d.doc.Get() }
	getScreen := func() (flowfile.Screen, flowfile.Kind, bool) {
		f := getFile()
		if idx < 0 || idx >= len(f.Screens) {
			return flowfile.Screen{}, f.Kind, false
		}
		return f.Screens[idx], f.Kind, true
	}
	edit := func(group string, fn func(*flowfile.Screen)) bool {
		return commitDoc(e, d, group, func(f flowfile.File) (flowfile.File, bool) {
			return updateScreen(f, idx, fn)
		})
	}
	clearGroup := func(group string) func() {
		return func() {
			if d.group == group {
				d.group = ""
			}
		}
	}
	getScreenUntracked := func() (flowfile.Screen, flowfile.Kind, bool) {
		f := d.doc.GetUntracked()
		if idx < 0 || idx >= len(f.Screens) {
			return flowfile.Screen{}, f.Kind, false
		}
		return f.Screens[idx], f.Kind, true
	}
	s0, kind, ok := getScreenUntracked()
	if !ok {
		return core.Group(nil)
	}
	isComponent := kind == flowfile.Component
	minDim := flowfile.MinSize
	if isComponent {
		minDim = flowfile.MinComponentSize
	}

	short := []core.Node{
		propField(cx, tr.PropKind(), string(kind), true, "prop-kind"),
	}
	if s0.ID != "" {
		short = append(short, propField(cx, tr.PropID(), s0.ID, true, "prop-id"))
	}
	deviceOpts := make([]ui.Option[string], 0, len(flowfile.Devices))
	for _, dev := range flowfile.Devices {
		deviceOpts = append(deviceOpts, ui.Option[string]{Value: dev, Label: deviceName(tr, dev)})
	}
	short = append(short, propSelectCell(cx, tr.PropDevice(), "prop-device", deviceOpts,
		func() string {
			s, _, ok := getScreen()
			if !ok || s.Device == "" {
				return "phone"
			}
			return s.Device
		},
		func(v string) {
			if v == "phone" {
				v = ""
			}
			edit("", func(s *flowfile.Screen) { s.Device = v })
		},
		disabled))
	short = append(short, propCell(cx, tr.PropSize(), "prop-size", core.Text{
		ContentFunc: func() string {
			f := getFile()
			if idx >= len(f.Screens) {
				return "—"
			}
			w, h := f.Size(idx)
			return fmt.Sprintf("%d × %d", w, h)
		},
		Style:     ui.TypeCode.Merge(core.Style{MinWidth: core.Pt(0)}),
		StyleFunc: ui.Colored(colors.Text),
	}))

	sizeFields := []core.Node{
		propEditInput(cx, propInputOptions{
			label: tr.InspWidth(), testID: "prop-width", inputTestID: "prop-width-input", code: true, disabled: disabled,
			get: func() string {
				s, _, ok := getScreen()
				if !ok || s.Width == 0 {
					return ""
				}
				return strconv.Itoa(s.Width)
			},
			validate: func(v string) string {
				if _, ok := validSizeText(v, minDim, flowfile.MaxSize); !ok {
					return tr.InspInvalidNumber()
				}
				return ""
			},
			commit: func(v, _ string) bool {
				n, ok := validSizeText(v, minDim, flowfile.MaxSize)
				if !ok {
					return false
				}
				return edit("", func(s *flowfile.Screen) {
					s.Width = n
					if isComponent && n > 0 {
						s.Fill = false
						s.Preview = 0
					}
				})
			},
		}),
		propEditInput(cx, propInputOptions{
			label: tr.InspHeight(), testID: "prop-height", inputTestID: "prop-height-input", code: true, disabled: disabled,
			get: func() string {
				s, _, ok := getScreen()
				if !ok || s.Height == 0 {
					return ""
				}
				return strconv.Itoa(s.Height)
			},
			validate: func(v string) string {
				if _, ok := validSizeText(v, minDim, flowfile.MaxSize); !ok {
					return tr.InspInvalidNumber()
				}
				return ""
			},
			commit: func(v, _ string) bool {
				n, ok := validSizeText(v, minDim, flowfile.MaxSize)
				if !ok {
					return false
				}
				return edit("", func(s *flowfile.Screen) { s.Height = n })
			},
		}),
	}

	nameGroup := fmt.Sprintf("screen:%d:name", idx)
	meta := []core.Node{
		propEditInput(cx, propInputOptions{
			label: tr.PropName(), testID: "prop-name", inputTestID: "prop-name-input",
			liveGroup: nameGroup, disabled: disabled,
			get: func() string {
				s, _, _ := getScreen()
				return s.Name
			},
			commit: func(v, g string) bool {
				return edit(g, func(s *flowfile.Screen) { s.Name = v })
			},
			onBlur: func() {
				clearGroup(nameGroup)()
				if s, _, ok := getScreenUntracked(); ok && strings.TrimSpace(s.Name) != s.Name {
					edit("", func(s *flowfile.Screen) { s.Name = strings.TrimSpace(s.Name) })
				}
			},
		}),
		propEditInput(cx, propInputOptions{
			label: tr.PropKey(), testID: "prop-key", inputTestID: "prop-key-input", code: true, disabled: disabled,
			get: func() string {
				s, _, _ := getScreen()
				return s.Key
			},
			validate: func(v string) string {
				if v != "" && !flowfile.ValidKey(v) {
					return tr.InspInvalidKey()
				}
				return ""
			},
			commit: func(v, _ string) bool {
				return edit("", func(s *flowfile.Screen) { s.Key = strings.TrimSpace(v) })
			},
		}),
		propEditInput(cx, propInputOptions{
			label: tr.PropMode(), testID: "prop-mode", inputTestID: "prop-mode-input", code: true, disabled: disabled,
			get: func() string {
				s, _, _ := getScreen()
				return s.Mode
			},
			validate: func(v string) string {
				if v != "" && !validModeAttr(v) {
					return tr.InspInvalidMode()
				}
				return ""
			},
			commit: func(v, _ string) bool {
				return edit("", func(s *flowfile.Screen) { s.Mode = strings.Join(strings.Fields(v), " ") })
			},
		}),
	}

	var long []core.Node
	if !isComponent {
		long = append(long,
			propEditInput(cx, propInputOptions{
				label: tr.PropIn(), testID: "prop-in", inputTestID: "prop-in-input", code: true, disabled: disabled,
				get: func() string {
					s, _, _ := getScreen()
					return s.In
				},
				validate: func(v string) string {
					if v != "" {
						if _, err := flowfile.ParseHost(v); err != nil {
							return tr.InspInvalidHost()
						}
					}
					return ""
				},
				commit: func(v, _ string) bool {
					return edit("", func(s *flowfile.Screen) { s.In = strings.TrimSpace(v) })
				},
			}),
			propEditInput(cx, propInputOptions{
				label: tr.PropClass(), testID: "prop-class", inputTestID: "prop-class-input", code: true,
				applyButton: true, disabled: disabled,
				get: func() string {
					s, _, _ := getScreen()
					return s.Class
				},
				commit: func(v, _ string) bool {
					return edit("", func(s *flowfile.Screen) { s.Class = strings.Join(strings.Fields(v), " ") })
				},
			}),
		)
	} else {
		backdropGroup := fmt.Sprintf("screen:%d:backdrop", idx)
		long = append(long,
			propEditInput(cx, propInputOptions{
				label: tr.InspPreview(), testID: "prop-preview", inputTestID: "prop-preview-input", code: true, disabled: disabled,
				get: func() string {
					s, _, ok := getScreen()
					if !ok || s.Preview == 0 {
						return ""
					}
					return strconv.Itoa(s.Preview)
				},
				validate: func(v string) string {
					if _, ok := validSizeText(v, 1, flowfile.MaxSize); !ok {
						return tr.InspInvalidNumber()
					}
					return ""
				},
				commit: func(v, _ string) bool {
					n, ok := validSizeText(v, 1, flowfile.MaxSize)
					if !ok {
						return false
					}
					return edit("", func(s *flowfile.Screen) {
						s.Preview = n
						if n > 0 {
							s.Fill = true
							s.Width = 0
						}
					})
				},
			}),
			propEditInput(cx, propInputOptions{
				label: tr.PropBackdrop(), testID: "prop-backdrop", inputTestID: "prop-backdrop-input", code: true,
				liveGroup: backdropGroup, onBlur: clearGroup(backdropGroup), disabled: disabled,
				get: func() string {
					s, _, _ := getScreen()
					return s.Backdrop
				},
				commit: func(v, g string) bool {
					return edit(g, func(s *flowfile.Screen) { s.Backdrop = strings.TrimSpace(v) })
				},
			}),
		)
	}
	if len(s0.Variants) > 0 {
		ids := make([]string, len(s0.Variants))
		for i, v := range s0.Variants {
			ids[i] = v.ID
		}
		long = append(long, propField(cx, tr.PropVariants(), strings.Join(ids, ", "), true, "prop-variants"))
	}
	return propGroups(cx, propGrid(short), propGrid(sizeFields), meta, long)
}

// flowProperties renders editable properties for a selected flow chart root.
func flowProperties(cx *core.Scope, e *Editor, d *document, idx int, tr locales.Messages) core.Node {
	disabled := editorDisabled(e)
	getFlow := func() (flowfile.Flow, bool) {
		f := d.doc.Get()
		if idx < 0 || idx >= len(f.Flows) {
			return flowfile.Flow{}, false
		}
		return f.Flows[idx], true
	}
	getFlowUntracked := func() (flowfile.Flow, bool) {
		f := d.doc.GetUntracked()
		if idx < 0 || idx >= len(f.Flows) {
			return flowfile.Flow{}, false
		}
		return f.Flows[idx], true
	}
	fl0, ok := getFlowUntracked()
	if !ok {
		return core.Group(nil)
	}
	edit := func(group string, fn func(*flowfile.Flow)) bool {
		return commitDoc(e, d, group, func(f flowfile.File) (flowfile.File, bool) {
			next, err := updateFlow(f, idx, func(fl *flowfile.Flow) error {
				fn(fl)
				return nil
			})
			return next, err == nil
		})
	}
	clearGroup := func(group string) func() {
		return func() {
			if d.group == group {
				d.group = ""
			}
		}
	}

	var short []core.Node
	if fl0.ID != "" {
		short = append(short, propField(cx, tr.PropID(), fl0.ID, true, "prop-id"))
	}
	dirOpts := []ui.Option[flowfile.Direction]{
		{Value: flowfile.Down, Label: tr.DirectionDown()},
		{Value: flowfile.Right, Label: tr.LeftToRight()},
	}
	short = append(short, propSelectCell(cx, tr.PropDirection(), "prop-direction", dirOpts,
		func() flowfile.Direction {
			fl, ok := getFlow()
			if !ok || fl.Direction == "" {
				return flowfile.Down
			}
			return fl.Direction
		},
		func(dir flowfile.Direction) {
			edit("", func(fl *flowfile.Flow) { fl.Direction = dir })
		},
		disabled))

	nameGroup := fmt.Sprintf("flow:%d:name", idx)
	fields := []core.Node{
		propEditInput(cx, propInputOptions{
			label: tr.PropName(), testID: "prop-name", inputTestID: "prop-name-input",
			liveGroup: nameGroup, disabled: disabled,
			get: func() string {
				fl, _ := getFlow()
				return fl.Name
			},
			commit: func(v, g string) bool {
				return edit(g, func(fl *flowfile.Flow) { fl.Name = v })
			},
			onBlur: func() {
				clearGroup(nameGroup)()
				if fl, ok := getFlowUntracked(); ok && strings.TrimSpace(fl.Name) != fl.Name {
					edit("", func(fl *flowfile.Flow) { fl.Name = strings.TrimSpace(fl.Name) })
				}
			},
		}),
		propEditInput(cx, propInputOptions{
			label: tr.PropKey(), testID: "prop-key", inputTestID: "prop-key-input", code: true, disabled: disabled,
			get: func() string {
				fl, _ := getFlow()
				return fl.Key
			},
			validate: func(v string) string {
				if v != "" && !flowfile.ValidKey(v) {
					return tr.InspInvalidKey()
				}
				return ""
			},
			commit: func(v, _ string) bool {
				return edit("", func(fl *flowfile.Flow) { fl.Key = strings.TrimSpace(v) })
			},
		}),
	}
	actions := []core.Node{
		ui.Button{
			Text:     tr.InspAddNode(),
			Icon:     lucide.Plus,
			Variant:  ui.ButtonSecondary,
			Size:     ui.SizeSmall,
			TestID:   "prop-flow-add-node",
			Disabled: disabled,
			Style:    core.Style{Width: core.Pct(100)},
			OnPress: func() {
				commitDocSelect(e, d, true, func(f flowfile.File) (flowfile.File, string, bool) {
					return addFlowNode(f, idx, tr.InspNewStep())
				})
			},
		},
	}
	return propGroups(cx, propGrid(short), fields, actions)
}

// nodeProperties renders editable properties for a selected flow chart node.
func nodeProperties(cx *core.Scope, e *Editor, d *document, key string, tr locales.Messages) core.Node {
	disabled := editorDisabled(e)
	noteOpen := core.NewSignal(cx, false)
	getNode := func() (flowfile.Node, bool) {
		return nodeOf(d.doc.Get(), key)
	}
	n0, ok := nodeOf(d.doc.GetUntracked(), key)
	if !ok {
		return core.Group(nil)
	}
	patchNode := func(group string, p flowfile.NodePatch) bool {
		return commitDoc(e, d, group, func(f flowfile.File) (flowfile.File, bool) {
			return updateFlowNode(f, key, p)
		})
	}
	clearGroup := func(group string) func() {
		return func() {
			if d.group == group {
				d.group = ""
			}
		}
	}

	kindOpts := make([]ui.Option[string], 0, len(flowfile.Kinds))
	for _, k := range flowfile.Kinds {
		kindOpts = append(kindOpts, ui.Option[string]{Value: k, Label: k})
	}
	statusOpts := make([]ui.Option[string], 0, len(flowfile.Statuses)+1)
	statusOpts = append(statusOpts, ui.Option[string]{Value: "", Label: tr.InspNone()})
	for _, s := range flowfile.Statuses {
		statusOpts = append(statusOpts, ui.Option[string]{Value: s, Label: statusLabel(s, tr)})
	}

	short := []core.Node{
		propField(cx, tr.PropID(), n0.ID, true, "prop-id"),
		propSelectCell(cx, tr.PropKind(), "prop-kind", kindOpts,
			func() string {
				n, ok := getNode()
				if !ok || n.Kind == "" {
					return "task"
				}
				return n.Kind
			},
			func(k string) {
				patchNode("", flowfile.NodePatch{Kind: &k})
			},
			disabled),
		propSelectCell(cx, tr.PropStatus(), "prop-status", statusOpts,
			func() string {
				n, _ := getNode()
				return n.Status
			},
			func(s string) {
				patchNode("", flowfile.NodePatch{Status: &s})
			},
			disabled),
	}

	labelGroup := "node:" + key + ":label"
	noteGroup := "node:" + key + ":note"
	long := []core.Node{
		propEditInput(cx, propInputOptions{
			label: tr.PropLabel(), testID: "prop-label", inputTestID: "prop-label-input",
			liveGroup: labelGroup, onBlur: clearGroup(labelGroup), disabled: disabled,
			get: func() string {
				n, _ := getNode()
				return n.Label
			},
			commit: func(v, g string) bool {
				return patchNode(g, flowfile.NodePatch{Label: &v})
			},
		}),
		core.Show{
			When: func() bool {
				n, _ := getNode()
				return noteOpen.Get() || n.Note != ""
			},
			Then: func(cx *core.Scope) core.Node {
				return propEditInput(cx, propInputOptions{
					label: tr.Note(), testID: "prop-note", inputTestID: "prop-note-edit",
					multiline: true, minHeight: 48, maxHeight: 120,
					liveGroup: noteGroup,
					onBlur: func() {
						clearGroup(noteGroup)()
						if n, ok := nodeOf(d.doc.GetUntracked(), key); ok && n.Note == "" {
							noteOpen.Set(false)
						}
					},
					disabled: disabled,
					get: func() string {
						n, _ := getNode()
						return n.Note
					},
					commit: func(v, g string) bool {
						return patchNode(g, flowfile.NodePatch{Note: &v})
					},
				})
			},
			Else: func(cx *core.Scope) core.Node {
				return ui.Button{
					Text:     tr.InspAddNote(),
					Icon:     lucide.StickyNote,
					Variant:  ui.ButtonGhost,
					Size:     ui.SizeSmall,
					TestID:   "prop-note-add",
					Disabled: disabled,
					Style:    core.Style{AlignSelf: core.AlignStart, Padding: core.Symmetric(0, 6)},
					OnPress:  func() { noteOpen.Set(true) },
				}
			},
		},
	}

	actions := []core.Node{
		ui.Button{
			Text:     tr.InspDeleteNode(),
			Icon:     lucide.Trash,
			Variant:  ui.ButtonDanger,
			Size:     ui.SizeSmall,
			TestID:   "prop-node-delete",
			Disabled: disabled,
			Style:    core.Style{Width: core.Pct(100)},
			OnPress: func() {
				commitDocClear(e, d, true, func(f flowfile.File) (flowfile.File, bool) {
					return removeFlowNode(f, key)
				})
			},
		},
	}
	return propGroups(cx, propGrid(short), long, actions)
}
