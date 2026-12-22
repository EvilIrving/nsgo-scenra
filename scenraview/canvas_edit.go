package scenraview

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	canvasMinDimPx        = 8
	canvasMaxDimPx        = 4000
	canvasHandleSize      = 8.0
	canvasEdgeHitThick    = 8.0
	canvasEdgePillLength  = 22.0
	canvasEdgePillThick   = 4.0
	canvasResizeGroup     = "canvas-resize"
	canvasCropGroup       = "canvas-crop"
	canvasMinZoomGuard    = 0.05
	canvasGuideEpsilon    = 0.5
	canvasGuideTickLen    = 5.0
	canvasGuideFontSize   = 10.0
	canvasGuidePillPadX   = 4.0
	canvasGuidePillHeight = 16.0
	canvasCropPillWidth   = 56.0
	canvasCropPillHeight  = 22.0
	canvasCropPillGap     = 6.0
	canvasDefaultIconName = "sparkles"
)

var (
	canvasGuideColor  = core.RGB(0xf24822)
	canvasHandleFill  = core.RGB(0xffffff)
	canvasOverlayInk  = core.RGB(0xffffff)
	canvasOverlayDark = core.RGBA(0x000000, 0.65)
	canvasGridLine    = core.RGBA(0xffffff, 0.55)
)

// canvasQuickKind identifies elements created from the canvas quick-create toolbar.
type canvasQuickKind int

const (
	canvasQuickBox canvasQuickKind = iota
	canvasQuickText
	canvasQuickIcon
	canvasQuickImage
)

// canvasEditHooks connects live mockup rendering to canvas direct-manipulation state.
type canvasEditHooks struct {
	editText func(key string) bool
}

// canvasEditState tracks transient inline text editing and image crop framing state
// for a single design canvas instance.
type canvasEditState struct {
	textKey       *core.Signal[string]
	textDraft     *core.Signal[string]
	textCancelled bool
	cropKey       *core.Signal[string]
	cropFocus     *core.Signal[[2]int]
	cropDragging  bool
}

// newCanvasEditState initializes transient direct-manipulation state bound to cx
// and resets it whenever the active document or selection changes incompatibly.
func newCanvasEditState(cx *core.Scope, e *Editor) *canvasEditState {
	st := &canvasEditState{
		textKey:   core.NewSignal(cx, ""),
		textDraft: core.NewSignal(cx, ""),
		cropKey:   core.NewSignal(cx, ""),
		cropFocus: core.NewSignal(cx, [2]int{50, 50}),
	}
	cx.Effect(func() {
		d := e.cur()
		selected := d.element.Get()
		f := d.doc.Get()
		locked := e.Working()
		core.Untracked(cx, func() bool {
			if locked {
				st.cancelTextEdit()
				st.exitCrop()
				return true
			}
			if tk := st.textKey.GetUntracked(); tk != "" {
				if _, _, _, ok := canvasEditableText(f, tk); !ok || (selected != "" && selected != tk) {
					st.cancelTextEdit()
				}
			}
			if ck := st.cropKey.GetUntracked(); ck != "" {
				el, _, _, ok := canvasEditableImage(f, ck)
				if !ok || selected != ck {
					st.exitCrop()
				} else if !st.cropDragging {
					fx, fy, _ := canvasParseObjectPos(el.Attr("class"))
					st.cropFocus.Set([2]int{fx, fy})
				}
			}
			return true
		})
	})
	return st
}

// canvasHooksFor builds selection.canvasEdit hooks wired to st.
func canvasHooksFor(e *Editor, st *canvasEditState) *canvasEditHooks {
	if st == nil {
		return nil
	}
	return &canvasEditHooks{
		editText: func(key string) bool {
			return st.startTextEdit(e, key)
		},
	}
}

// handleDoublePress starts inline text editing on a double-press when the target
// is an owned text element and not intercepted by a tap action.
func (st *canvasEditState) handleDoublePress(e *Editor, key string, hasTap, alt bool) bool {
	if st == nil || (hasTap && !alt) {
		return false
	}
	return st.startTextEdit(e, key)
}

func (st *canvasEditState) startTextEdit(e *Editor, key string) bool {
	if st == nil || e == nil || e.locked() || e.empty() {
		return false
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return false
	}
	el, _, _, ok := canvasEditableText(d.doc.GetUntracked(), key)
	if !ok {
		return false
	}
	st.exitCrop()
	st.textCancelled = false
	st.textDraft.Set(el.Text)
	st.textKey.Set(key)
	d.element.Set(key)
	return true
}

func (st *canvasEditState) cancelTextEdit() {
	if st == nil {
		return
	}
	st.textCancelled = true
	st.textKey.Set("")
}

func (st *canvasEditState) commitTextEdit(e *Editor) bool {
	if st == nil || e == nil {
		return false
	}
	k := st.textKey.GetUntracked()
	if k == "" || st.textCancelled {
		return false
	}
	draft := st.textDraft.GetUntracked()
	st.textCancelled = true
	st.textKey.Set("")
	return canvasCommitText(e, k, draft)
}

func (st *canvasEditState) toggleCrop(e *Editor, key string) bool {
	if st == nil || e == nil || e.locked() || e.empty() {
		return false
	}
	if st.cropKey.GetUntracked() == key {
		st.exitCrop()
		return true
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return false
	}
	el, _, _, ok := canvasEditableImage(d.doc.GetUntracked(), key)
	if !ok {
		return false
	}
	st.cancelTextEdit()
	fx, fy, _ := canvasParseObjectPos(el.Attr("class"))
	st.cropFocus.Set([2]int{fx, fy})
	st.cropKey.Set(key)
	return true
}

func (st *canvasEditState) exitCrop() {
	if st == nil {
		return
	}
	st.cropDragging = false
	st.cropKey.Set("")
}

func (st *canvasEditState) isCropping() bool {
	return st != nil && st.cropKey.Get() != ""
}

func canvasSafeZoom(zoom func() float64) float64 {
	if zoom == nil {
		return 1
	}
	return max(zoom(), canvasMinZoomGuard)
}

func canvasClearGroup(d *document, group string) {
	if d != nil && d.group == group {
		d.group = ""
	}
}

// canvasEditableElement checks whether key addresses an element owned directly by
// f (not inside a component instance or filled outlet, and not an outlet itself).
func canvasEditableElement(f flowfile.File, key string) (flowfile.Element, int, string, bool) {
	if f.Kind == flowfile.Chart || key == "" || strings.ContainsAny(key, ":"+outletSep) {
		return flowfile.Element{}, 0, "", false
	}
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return flowfile.Element{}, 0, "", false
	}
	el, found := flowfile.ElementAt(f.Screens[screen].UI, path)
	if !found || el.Kind == "outlet" || el.Attr("outlet") != "" {
		return flowfile.Element{}, 0, "", false
	}
	return el, screen, path, true
}

func canvasEditableText(f flowfile.File, key string) (flowfile.Element, int, string, bool) {
	el, screen, path, ok := canvasEditableElement(f, key)
	if !ok || el.Kind != "text" {
		return flowfile.Element{}, 0, "", false
	}
	return el, screen, path, true
}

func canvasEditableImage(f flowfile.File, key string) (flowfile.Element, int, string, bool) {
	el, screen, path, ok := canvasEditableElement(f, key)
	if !ok || el.Kind != "image" || el.Attr("src") == "" {
		return flowfile.Element{}, 0, "", false
	}
	return el, screen, path, true
}

// canvasQuickElement returns the starter element inserted for kind.
func canvasQuickElement(kind canvasQuickKind) flowfile.Element {
	return canvasQuickElementFor(kind, locales.In(locales.Source))
}

func canvasQuickElementFor(kind canvasQuickKind, tr locales.Messages) flowfile.Element {
	switch kind {
	case canvasQuickBox:
		return flowfile.Element{
			Kind:  "box",
			Attrs: map[string]string{"class": "w-[120px] h-[80px] rounded-lg bg-muted border border-border p-3"},
		}
	case canvasQuickText:
		return flowfile.Element{
			Kind:  "text",
			Text:  tr.CanvasDefaultText(),
			Attrs: map[string]string{"class": "text-sm text-foreground"},
		}
	case canvasQuickIcon:
		return flowfile.Element{
			Kind:  "icon",
			Text:  canvasDefaultIconName,
			Attrs: map[string]string{"class": "size-6 text-foreground"},
		}
	case canvasQuickImage:
		return flowfile.Element{
			Kind:  "image",
			Text:  tr.CanvasDefaultImageLabel(),
			Attrs: map[string]string{"class": "w-[160px] h-[120px] rounded-lg object-cover"},
		}
	default:
		return flowfile.Element{}
	}
}

// canvasInsertTarget picks the screen and parent container path for quick-create:
// the selected owned non-outlet box when one is selected, else the screen's root
// box at "0", else the screen's root UI ("").
func canvasInsertTarget(f flowfile.File, selectedKey string) (screen int, parentPath string, ok bool) {
	if f.Kind == flowfile.Chart || len(f.Screens) == 0 {
		return 0, "", false
	}
	if selectedKey != "" && !strings.ContainsAny(selectedKey, ":"+outletSep) {
		if sc, path, valid := splitKey(selectedKey); valid && sc < len(f.Screens) {
			screen = sc
			if el, found := flowfile.ElementAt(f.Screens[sc].UI, path); found && (el.Kind == "box" || el.Kind == "scroll" || el.Kind == "overlay") && el.Attr("outlet") == "" {
				return sc, path, true
			}
		}
	}
	uiEls := f.Screens[screen].UI
	if len(uiEls) > 0 && (uiEls[0].Kind == "box" || uiEls[0].Kind == "scroll" || uiEls[0].Kind == "overlay") && uiEls[0].Attr("outlet") == "" {
		return screen, "0", true
	}
	return screen, "", true
}

// canvasInsertElement returns a copy of f with el appended to the target container
// resolved from selectedKey, along with the newly inserted element's key.
func canvasInsertElement(f flowfile.File, selectedKey string, el flowfile.Element) (flowfile.File, string, error) {
	screen, parentPath, ok := canvasInsertTarget(f, selectedKey)
	if !ok {
		return f, "", fmt.Errorf("cannot insert element into %q file", f.Kind)
	}
	next := f
	next.Screens = slices.Clone(f.Screens)
	inserted := canvasCloneElement(el)
	if parentPath == "" {
		els := slices.Clone(next.Screens[screen].UI)
		els = append(els, inserted)
		next.Screens[screen].UI = els
		return next, elementKey(screen, strconv.Itoa(len(els)-1)), nil
	}
	parent, found := flowfile.ElementAt(next.Screens[screen].UI, parentPath)
	if !found {
		return f, "", fmt.Errorf("no container at %s", parentPath)
	}
	parent.Children = append(slices.Clone(parent.Children), inserted)
	els, err := flowfile.ReplaceElement(next.Screens[screen].UI, parentPath, []flowfile.Element{parent})
	if err != nil {
		return f, "", err
	}
	next.Screens[screen].UI = els
	newPath := parentPath + "." + strconv.Itoa(len(parent.Children)-1)
	return next, elementKey(screen, newPath), nil
}

// canvasQuickCreate inserts a starter element of kind into the active document,
// commits it for undo/redo, and selects the new element.
func canvasQuickCreate(e *Editor, kind canvasQuickKind) (string, bool) {
	if e == nil || e.locked() || e.empty() {
		return "", false
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return "", false
	}
	f := d.doc.GetUntracked()
	next, newKey, err := canvasInsertElement(f, d.element.GetUntracked(), canvasQuickElementFor(kind, locales.For(e.cx)))
	if err != nil {
		return "", false
	}
	d.change(next, "")
	d.element.Set(newKey)
	return newKey, true
}

// canvasQuickCreateToolbar renders compact Box, Text, Icon, and Image creation
// buttons for the design canvas toolbar while editing is unlocked.
func canvasQuickCreateToolbar(cx *core.Scope, e *Editor) core.Node {
	tr := locales.For(cx)
	return core.Show{
		When: func() bool {
			return !e.locked() && !e.empty() && !e.cur().unread() && e.cur().doc.Get().Kind != flowfile.Chart
		},
		Then: func(*core.Scope) core.Node {
			btn := func(icon func() *core.SVG, label string, kind canvasQuickKind, testID string) core.Node {
				return ui.IconButton{
					Icon:    icon,
					Label:   label,
					OnPress: func() { canvasQuickCreate(e, kind) },
					TestID:  testID,
				}
			}
			return core.View{
				Style: core.Style{Direction: core.Row, Gap: 2},
				Children: []core.Node{
					btn(lucide.Square, tr.CanvasAddBox(), canvasQuickBox, "canvas-add-box"),
					btn(lucide.Type, tr.CanvasAddText(), canvasQuickText, "canvas-add-text"),
					btn(lucide.Sparkles, tr.CanvasAddIcon(), canvasQuickIcon, "canvas-add-icon"),
					btn(lucide.Image, tr.CanvasAddImage(), canvasQuickImage, "canvas-add-image"),
				},
			}
		},
	}
}

// canvasSetText returns a copy of f with the owned text element at key updated.
// It reports changed=false when the element already has text.
func canvasSetText(f flowfile.File, key, text string) (flowfile.File, bool, error) {
	el, screen, path, ok := canvasEditableText(f, key)
	if !ok {
		return f, false, fmt.Errorf("element %q is not editable text", key)
	}
	if el.Text == text {
		return f, false, nil
	}
	el.Text = text
	els, err := flowfile.ReplaceElement(f.Screens[screen].UI, path, []flowfile.Element{el})
	if err != nil {
		return f, false, err
	}
	next := f
	next.Screens = slices.Clone(f.Screens)
	next.Screens[screen].UI = els
	return next, true, nil
}

func canvasCommitText(e *Editor, key, text string) bool {
	if e == nil || e.locked() || e.empty() {
		return false
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return false
	}
	next, changed, err := canvasSetText(d.doc.GetUntracked(), key, text)
	if err != nil || !changed {
		return false
	}
	d.change(next, "")
	return true
}

func canvasCloneElement(el flowfile.Element) flowfile.Element {
	out := el
	out.Attrs = maps.Clone(el.Attrs)
	if len(el.Children) > 0 {
		out.Children = make([]flowfile.Element, len(el.Children))
		for i, child := range el.Children {
			out.Children[i] = canvasCloneElement(child)
		}
	}
	return out
}

// canvasDuplicateElement clones the owned element at selectedKey and inserts the
// copy immediately after it, returning the new element's key.
func canvasDuplicateElement(f flowfile.File, selectedKey string) (flowfile.File, string, error) {
	el, screen, path, ok := canvasEditableElement(f, selectedKey)
	if !ok {
		return f, "", fmt.Errorf("element %q cannot be duplicated", selectedKey)
	}
	at, err := flowfile.ParsePath(path)
	if err != nil {
		return f, "", err
	}
	copyEl := canvasCloneElement(el)
	els, err := flowfile.ReplaceElement(f.Screens[screen].UI, path, []flowfile.Element{el, copyEl})
	if err != nil {
		return f, "", err
	}
	at[len(at)-1]++
	next := f
	next.Screens = slices.Clone(f.Screens)
	next.Screens[screen].UI = els
	return next, elementKey(screen, flowfile.FormatPath(at)), nil
}

// canvasDuplicateSelected duplicates the currently selected element if editable.
func canvasDuplicateSelected(e *Editor) bool {
	if e == nil || e.locked() || e.empty() {
		return false
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return false
	}
	next, newKey, err := canvasDuplicateElement(d.doc.GetUntracked(), d.element.GetUntracked())
	if err != nil {
		return false
	}
	d.change(next, "")
	d.element.Set(newKey)
	return true
}

// canvasDeleteElement removes the owned element at selectedKey and returns the
// next sensible selection key (previous sibling, next sibling, parent, or "").
func canvasDeleteElement(f flowfile.File, selectedKey string) (flowfile.File, string, error) {
	_, screen, path, ok := canvasEditableElement(f, selectedKey)
	if !ok {
		return f, "", fmt.Errorf("element %q cannot be deleted", selectedKey)
	}
	at, err := flowfile.ParsePath(path)
	if err != nil {
		return f, "", err
	}
	els, err := flowfile.ReplaceElement(f.Screens[screen].UI, path, nil)
	if err != nil {
		return f, "", err
	}
	next := f
	next.Screens = slices.Clone(f.Screens)
	next.Screens[screen].UI = els

	var nextKey string
	idx := at[len(at)-1]
	if idx > 0 {
		prev := slices.Clone(at)
		prev[len(prev)-1] = idx - 1
		nextKey = elementKey(screen, flowfile.FormatPath(prev))
	} else {
		sameKey := elementKey(screen, path)
		if _, exists := elementOf(next, sameKey); exists {
			nextKey = sameKey
		} else if len(at) > 1 {
			nextKey = elementKey(screen, flowfile.FormatPath(at[:len(at)-1]))
		}
	}
	return next, nextKey, nil
}

// canvasDeleteSelected deletes the currently selected element if editable.
func canvasDeleteSelected(e *Editor) bool {
	if e == nil || e.locked() || e.empty() {
		return false
	}
	d := e.shown()
	if d == nil || core.Untracked(e.cx, d.unread) {
		return false
	}
	next, nextKey, err := canvasDeleteElement(d.doc.GetUntracked(), d.element.GetUntracked())
	if err != nil {
		return false
	}
	d.change(next, "")
	d.element.Set(nextKey)
	return true
}

// canvasBindShortcuts registers duplicate (mod+d) and delete (backspace/delete)
// shortcuts for the design canvas, disabled while editing text inputs or locked.
func canvasBindShortcuts(cx *core.Scope, e *Editor, focusWithin *core.Ref) {
	opts := core.KeyOptions{When: core.KeyNotEditing, FocusWithin: focusWithin}
	active := func() bool { return e.page.GetUntracked() == "" }
	cx.OnKeyWith("mod+z", opts, func() {
		if active() || e.BoardShown() {
			e.Undo()
		}
	})
	cx.OnKeyWith("shift+mod+z", opts, func() {
		if active() || e.BoardShown() {
			e.Redo()
		}
	})
	cx.OnKeyWith("mod+p", opts, func() {
		if active() {
			e.TogglePreview()
		}
	})
	cx.OnKeyWith("mod+0", opts, func() {
		if active() && e.folder.GetUntracked() != "" {
			e.ShowBoard()
		}
	})
	cx.OnKeyWith("alt+mod+c", opts, func() {
		if active() {
			canvasCopyStyle(e)
		}
	})
	cx.OnKeyWith("alt+mod+v", opts, func() {
		if active() {
			canvasPasteStyle(e)
		}
	})
	cx.OnKeyWith("mod+d", opts, func() {
		if active() {
			canvasDuplicateSelected(e)
		}
	})
	cx.OnKeyWith("backspace", opts, func() {
		if active() {
			canvasDeleteSelected(e)
		}
	})
	cx.OnKeyWith("delete", opts, func() {
		if active() {
			canvasDeleteSelected(e)
		}
	})
}

func canvasClampDim(px float64) int {
	n := int(math.Round(px))
	return min(max(n, canvasMinDimPx), canvasMaxDimPx)
}

// canvasSetClassDim replaces bare Tailwind width or height classes for axis
// ('w' or 'h') with <axis>-[<px>px], splitting bare size-* shorthands so the
// perpendicular axis stays intact and leaving variant-prefixed or min/max classes.
func canvasSetClassDim(class string, axis rune, px int) string {
	clamped := canvasClampDim(float64(px))
	prefix := string(axis) + "-"
	other := "h-"
	if axis == 'h' {
		other = "w-"
	}
	want := fmt.Sprintf("%c-[%dpx]", axis, clamped)

	tokens := strings.Fields(class)
	out := make([]string, 0, len(tokens)+1)
	replaced := false
	for _, tok := range tokens {
		if !strings.Contains(tok, ":") {
			if strings.HasPrefix(tok, prefix) {
				if !replaced {
					out = append(out, want)
					replaced = true
				}
				continue
			}
			if val, ok := strings.CutPrefix(tok, "size-"); ok && val != "" {
				out = append(out, other+val)
				if !replaced {
					out = append(out, want)
					replaced = true
				}
				continue
			}
		}
		out = append(out, tok)
	}
	if !replaced {
		out = append(out, want)
	}
	return strings.Join(out, " ")
}

// canvasSetElementSize updates w and/or h classes on the owned element at key.
func canvasSetElementSize(f flowfile.File, key string, w, h *int) (flowfile.File, bool, error) {
	el, screen, path, ok := canvasEditableElement(f, key)
	if !ok {
		return f, false, fmt.Errorf("element %q cannot be resized", key)
	}
	prev := el.Attr("class")
	class := prev
	if w != nil {
		class = canvasSetClassDim(class, 'w', *w)
	}
	if h != nil {
		class = canvasSetClassDim(class, 'h', *h)
	}
	if class == prev {
		return f, false, nil
	}
	els, err := flowfile.SetAttr(f.Screens[screen].UI, path, "class", class)
	if err != nil {
		return f, false, err
	}
	next := f
	next.Screens = slices.Clone(f.Screens)
	next.Screens[screen].UI = els
	return next, true, nil
}

func canvasClampPct(v float64) int {
	n := int(math.Round(v))
	return min(max(n, 0), 100)
}

func canvasHasObjectFit(class string) bool {
	for _, tok := range strings.Fields(class) {
		if strings.Contains(tok, ":") {
			continue
		}
		switch tok {
		case "object-cover", "object-contain", "object-fill", "object-none", "object-scale-down":
			return true
		}
	}
	return false
}

func canvasParsePctToken(s string) (int, bool) {
	num, ok := strings.CutSuffix(s, "%")
	if !ok || num == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return canvasClampPct(v), true
}

func canvasParseObjectPosToken(tok string) (x, y int, isPos bool) {
	if strings.Contains(tok, ":") {
		return 0, 0, false
	}
	val, ok := strings.CutPrefix(tok, "object-")
	if !ok || val == "" {
		return 0, 0, false
	}
	switch val {
	case "cover", "contain", "fill", "none", "scale-down":
		return 0, 0, false
	case "center":
		return 50, 50, true
	case "top":
		return 50, 0, true
	case "bottom":
		return 50, 100, true
	case "left":
		return 0, 50, true
	case "right":
		return 100, 50, true
	case "top-left", "left-top":
		return 0, 0, true
	case "top-right", "right-top":
		return 100, 0, true
	case "bottom-left", "left-bottom":
		return 0, 100, true
	case "bottom-right", "right-bottom":
		return 100, 100, true
	}
	inner, ok := strings.CutPrefix(val, "[")
	if !ok {
		return 0, 0, false
	}
	inner, ok = strings.CutSuffix(inner, "]")
	if !ok || inner == "" {
		return 0, 0, false
	}
	parts := strings.Split(inner, "_")
	if len(parts) == 1 {
		if px, ok := canvasParsePctToken(parts[0]); ok {
			return px, 50, true
		}
		return 0, 0, false
	}
	if len(parts) != 2 {
		return 0, 0, false
	}
	parseAxis := func(s string, horiz bool) (int, bool) {
		switch s {
		case "center":
			return 50, true
		case "left":
			if horiz {
				return 0, true
			}
		case "right":
			if horiz {
				return 100, true
			}
		case "top":
			if !horiz {
				return 0, true
			}
		case "bottom":
			if !horiz {
				return 100, true
			}
		}
		return canvasParsePctToken(s)
	}
	px, okX := parseAxis(parts[0], true)
	py, okY := parseAxis(parts[1], false)
	if !okX || !okY {
		return 0, 0, false
	}
	return px, py, true
}

// canvasParseObjectPos reads the last bare Tailwind object-position class in
// class, defaulting to (50, 50, false) when none is present.
func canvasParseObjectPos(class string) (x, y int, hasPos bool) {
	x, y = 50, 50
	for _, tok := range strings.Fields(class) {
		if px, py, ok := canvasParseObjectPosToken(tok); ok {
			x, y, hasPos = px, py, true
		}
	}
	return x, y, hasPos
}

// canvasSetObjectPos rewrites bare object-position classes to object-[<X>%_<Y>%],
// clamping both axes to 0..100 and adding object-cover if no fit class is present.
func canvasSetObjectPos(class string, x, y int) string {
	cx := canvasClampPct(float64(x))
	cy := canvasClampPct(float64(y))
	want := fmt.Sprintf("object-[%d%%_%d%%]", cx, cy)
	hasFit := canvasHasObjectFit(class)

	tokens := strings.Fields(class)
	out := make([]string, 0, len(tokens)+2)
	replaced := false
	for _, tok := range tokens {
		if _, _, ok := canvasParseObjectPosToken(tok); ok {
			if !replaced {
				out = append(out, want)
				replaced = true
			}
			continue
		}
		out = append(out, tok)
	}
	if !hasFit {
		if replaced {
			out = append(out, "object-cover")
		} else {
			out = append(out, "object-cover", want)
			return strings.Join(out, " ")
		}
	}
	if !replaced {
		out = append(out, want)
	}
	return strings.Join(out, " ")
}

// canvasSetImageFocal updates object-[<X>%_<Y>%] on an owned image element with src=.
func canvasSetImageFocal(f flowfile.File, key string, x, y int) (flowfile.File, bool, error) {
	el, screen, path, ok := canvasEditableImage(f, key)
	if !ok {
		return f, false, fmt.Errorf("element %q is not an editable image", key)
	}
	prev := el.Attr("class")
	class := canvasSetObjectPos(prev, x, y)
	if class == prev {
		return f, false, nil
	}
	els, err := flowfile.SetAttr(f.Screens[screen].UI, path, "class", class)
	if err != nil {
		return f, false, err
	}
	next := f
	next.Screens = slices.Clone(f.Screens)
	next.Screens[screen].UI = els
	return next, true, nil
}

// canvasFocalAfterDrag computes the updated focal percentage when dragging the
// image content inside its frame by (dx, dy) points. Dragging right reveals more
// of the left side (smaller X%); dragging down reveals more of the top (smaller Y%).
func canvasFocalAfterDrag(startX, startY int, dx, dy, width, height float64) (int, int) {
	nx, ny := startX, startY
	if width > 0 {
		nx = canvasClampPct(float64(startX) - (dx/width)*100)
	}
	if height > 0 {
		ny = canvasClampPct(float64(startY) - (dy/height)*100)
	}
	return nx, ny
}

// canvasGuideLine is one Alt-hover spacing measurement segment and its pixel label.
type canvasGuideLine struct {
	x1, y1, x2, y2 float64
	distance       int
	labelX, labelY float64
	horizontal     bool
}

func canvasGuideContains(outer, inner core.Bounds) bool {
	oL, oT := float64(outer.Origin.X), float64(outer.Origin.Y)
	oR, oB := oL+float64(outer.Size.Width), oT+float64(outer.Size.Height)
	iL, iT := float64(inner.Origin.X), float64(inner.Origin.Y)
	iR, iB := iL+float64(inner.Size.Width), iT+float64(inner.Size.Height)
	return iL >= oL-canvasGuideEpsilon && iT >= oT-canvasGuideEpsilon &&
		iR <= oR+canvasGuideEpsilon && iB <= oB+canvasGuideEpsilon
}

func canvasContainerGuides(outer, inner core.Bounds) []canvasGuideLine {
	oL, oT := float64(outer.Origin.X), float64(outer.Origin.Y)
	oR, oB := oL+float64(outer.Size.Width), oT+float64(outer.Size.Height)
	iL, iT := float64(inner.Origin.X), float64(inner.Origin.Y)
	iR, iB := iL+float64(inner.Size.Width), iT+float64(inner.Size.Height)
	midX := (iL + iR) / 2
	midY := (iT + iB) / 2
	var out []canvasGuideLine
	if d := int(math.Round(iL - oL)); d > 0 {
		out = append(out, canvasGuideLine{x1: oL, y1: midY, x2: iL, y2: midY, distance: d, labelX: (oL + iL) / 2, labelY: midY, horizontal: true})
	}
	if d := int(math.Round(oR - iR)); d > 0 {
		out = append(out, canvasGuideLine{x1: iR, y1: midY, x2: oR, y2: midY, distance: d, labelX: (iR + oR) / 2, labelY: midY, horizontal: true})
	}
	if d := int(math.Round(iT - oT)); d > 0 {
		out = append(out, canvasGuideLine{x1: midX, y1: oT, x2: midX, y2: iT, distance: d, labelX: midX, labelY: (oT + iT) / 2, horizontal: false})
	}
	if d := int(math.Round(oB - iB)); d > 0 {
		out = append(out, canvasGuideLine{x1: midX, y1: iB, x2: midX, y2: oB, distance: d, labelX: midX, labelY: (iB + oB) / 2, horizontal: false})
	}
	return out
}

// canvasMeasureGuides returns spacing guides between sel and hov: parent/child
// inset distances when nested, edge-to-edge gaps when separated, or edge offsets
// when partially overlapping.
func canvasMeasureGuides(sel, hov core.Bounds) []canvasGuideLine {
	if canvasGuideContains(hov, sel) {
		return canvasContainerGuides(hov, sel)
	}
	if canvasGuideContains(sel, hov) {
		return canvasContainerGuides(sel, hov)
	}
	sL, sT := float64(sel.Origin.X), float64(sel.Origin.Y)
	sR, sB := sL+float64(sel.Size.Width), sT+float64(sel.Size.Height)
	hL, hT := float64(hov.Origin.X), float64(hov.Origin.Y)
	hR, hB := hL+float64(hov.Size.Width), hT+float64(hov.Size.Height)
	sMidX, sMidY := (sL+sR)/2, (sT+sB)/2

	y := sMidY
	if ovTop, ovBot := max(sT, hT), min(sB, hB); ovBot > ovTop {
		y = (ovTop + ovBot) / 2
	}
	x := sMidX
	if ovLeft, ovRight := max(sL, hL), min(sR, hR); ovRight > ovLeft {
		x = (ovLeft + ovRight) / 2
	}

	var out []canvasGuideLine
	if hL >= sR || sL >= hR || hT >= sB || sT >= hB {
		if hL >= sR {
			if d := int(math.Round(hL - sR)); d > 0 {
				out = append(out, canvasGuideLine{x1: sR, y1: y, x2: hL, y2: y, distance: d, labelX: (sR + hL) / 2, labelY: y, horizontal: true})
			}
		} else if sL >= hR {
			if d := int(math.Round(sL - hR)); d > 0 {
				out = append(out, canvasGuideLine{x1: hR, y1: y, x2: sL, y2: y, distance: d, labelX: (hR + sL) / 2, labelY: y, horizontal: true})
			}
		}
		if hT >= sB {
			if d := int(math.Round(hT - sB)); d > 0 {
				out = append(out, canvasGuideLine{x1: x, y1: sB, x2: x, y2: hT, distance: d, labelX: x, labelY: (sB + hT) / 2, horizontal: false})
			}
		} else if sT >= hB {
			if d := int(math.Round(sT - hB)); d > 0 {
				out = append(out, canvasGuideLine{x1: x, y1: hB, x2: x, y2: sT, distance: d, labelX: x, labelY: (hB + sT) / 2, horizontal: false})
			}
		}
		return out
	}

	// Partially overlapping without containment: measure edge offsets.
	addOffsetH := func(a, b float64) {
		lo, hi := min(a, b), max(a, b)
		if d := int(math.Round(hi - lo)); d > 0 {
			out = append(out, canvasGuideLine{x1: lo, y1: y, x2: hi, y2: y, distance: d, labelX: (lo + hi) / 2, labelY: y, horizontal: true})
		}
	}
	addOffsetV := func(a, b float64) {
		lo, hi := min(a, b), max(a, b)
		if d := int(math.Round(hi - lo)); d > 0 {
			out = append(out, canvasGuideLine{x1: x, y1: lo, x2: x, y2: hi, distance: d, labelX: x, labelY: (lo + hi) / 2, horizontal: false})
		}
	}
	addOffsetH(sL, hL)
	addOffsetH(sR, hR)
	addOffsetV(sT, hT)
	addOffsetV(sB, hB)
	return out
}

// canvasGuidesOverlay draws read-only Figma-style distance lines and pixel badges
// when Alt/Option is held over another element on the same screen.
func canvasGuidesOverlay(cx *core.Scope, altHeld func() bool, selectedKey, hoveredKey func() string, bounds func(string) (core.Bounds, bool), zoom func() float64) core.Node {
	if altHeld == nil {
		altHeld = func() bool { return core.KeyHeld(cx, "alt") }
	}
	return core.Dynamic(func(*core.Scope) core.Node {
		if !altHeld() {
			return core.Group{}
		}
		selKey, hovKey := selectedKey(), hoveredKey()
		if selKey == "" || hovKey == "" || selKey == hovKey {
			return core.Group{}
		}
		selScreen, _, okS := splitKey(selKey)
		hovScreen, _, okH := splitKey(hovKey)
		if !okS || !okH || selScreen != hovScreen {
			return core.Group{}
		}
		selB, ok1 := bounds(selKey)
		hovB, ok2 := bounds(hovKey)
		if !ok1 || !ok2 {
			return core.Group{}
		}
		guides := canvasMeasureGuides(selB, hovB)
		if len(guides) == 0 {
			return core.Group{}
		}
		z := canvasSafeZoom(zoom)
		stroke := core.Points(1 / z)
		tick := core.Points(canvasGuideTickLen / z)
		nodes := make([]core.Node, 0, 1+len(guides)*4)
		nodes = append(nodes, core.View{
			PointerEvents: core.PointerEventsNone,
			Style: core.Style{
				Position: core.Absolute,
				Left:     core.Pt(hovB.Origin.X), Top: core.Pt(hovB.Origin.Y),
				Width: core.Pt(hovB.Size.Width), Height: core.Pt(hovB.Size.Height),
				BorderWidth: stroke, BorderColor: canvasGuideColor, BorderStyle: core.BorderDashed,
			},
		})
		for _, g := range guides {
			if g.horizontal {
				nodes = append(nodes,
					core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(g.x1)), Top: core.Pt(core.Points(g.y1) - stroke/2),
						Width: core.Pt(core.Points(g.x2 - g.x1)), Height: core.Pt(stroke), Background: canvasGuideColor,
					}},
					core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(g.x1) - stroke/2), Top: core.Pt(core.Points(g.y1) - tick/2),
						Width: core.Pt(stroke), Height: core.Pt(tick), Background: canvasGuideColor,
					}},
					core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(g.x2) - stroke/2), Top: core.Pt(core.Points(g.y1) - tick/2),
						Width: core.Pt(stroke), Height: core.Pt(tick), Background: canvasGuideColor,
					}},
				)
			} else {
				nodes = append(nodes,
					core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(g.x1) - stroke/2), Top: core.Pt(core.Points(g.y1)),
						Width: core.Pt(stroke), Height: core.Pt(core.Points(g.y2 - g.y1)), Background: canvasGuideColor,
					}},
					core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(g.x1) - tick/2), Top: core.Pt(core.Points(g.y1) - stroke/2),
						Width: core.Pt(tick), Height: core.Pt(stroke), Background: canvasGuideColor,
					}},
					core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(g.x1) - tick/2), Top: core.Pt(core.Points(g.y2) - stroke/2),
						Width: core.Pt(tick), Height: core.Pt(stroke), Background: canvasGuideColor,
					}},
				)
			}
			label := strconv.Itoa(g.distance)
			pillW := core.Points(max(float64(len(label))*6.5+2*canvasGuidePillPadX, 18))
			pillH := core.Points(canvasGuidePillHeight)
			nodes = append(nodes, core.View{
				PointerEvents: core.PointerEventsNone,
				Style: core.Style{
					Position: core.Absolute,
					Left:     core.Pt(core.Points(g.labelX) - pillW/2),
					Top:      core.Pt(core.Points(g.labelY) - pillH/2),
					Width:    core.Pt(pillW), Height: core.Pt(pillH),
					CornerRadius:   pillH / 2,
					Background:     canvasGuideColor,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
					Transform:      core.Transform{Scale: float32(1 / z)},
				},
				Children: []core.Node{
					core.Text{
						Content:  label,
						MaxLines: 1,
						Style: core.Style{
							FontSize:    canvasGuideFontSize,
							LineHeight:  canvasGuidePillHeight,
							FontWeight:  ui.Medium,
							FontVariant: core.FontTabularNums,
							Color:       canvasOverlayInk,
						},
					},
				},
			})
		}
		return core.View{
			TestID:        "canvas-spacing-guides",
			PointerEvents: core.PointerEventsNone,
			Style:         core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
			Children:      nodes,
		}
	})
}

// canvasTextEditOverlay renders a floating ui.Input over the active text element
// when inline text editing is open. Enter commits; Escape cancels.
func canvasTextEditOverlay(cx *core.Scope, e *Editor, st *canvasEditState, bounds func(string) (core.Bounds, bool), zoom func() float64) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.Dynamic(func(cx *core.Scope) core.Node {
		key := st.textKey.Get()
		if key == "" || e.Working() {
			return core.Group{}
		}
		cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() {
			st.cancelTextEdit()
		})
		return ui.Input{
			Value:     st.textDraft.Get,
			AutoFocus: true,
			Label:     tr.CanvasInlineTextLabel(),
			TestID:    "canvas-inline-text-input",
			OnChange:  st.textDraft.Set,
			OnSubmit: func(text string) {
				st.textDraft.Set(text)
				st.commitTextEdit(e)
			},
			OnBlur: func() {
				st.commitTextEdit(e)
			},
			StyleFunc: func() core.Style {
				b, ok := bounds(key)
				if !ok {
					return core.Style{Display: core.DisplayNone}
				}
				z := canvasSafeZoom(zoom)
				w := max(b.Size.Width, 96)
				h := max(b.Size.Height, 28)
				return core.Style{
					Position:     core.Absolute,
					Left:         core.Pt(b.Origin.X),
					Top:          core.Pt(b.Origin.Y),
					Width:        core.Pt(w),
					Height:       core.Pt(h),
					BorderWidth:  core.Points(1.5 / z),
					BorderColor:  colors.Accent(),
					CornerRadius: core.Points(4 / z),
					Background:   colors.Field(),
					Color:        colors.Text(),
				}
			},
		}
	})
}

type canvasResizeEdge int

const (
	canvasResizeRight canvasResizeEdge = iota
	canvasResizeBottom
	canvasResizeCorner
)

// canvasResizeHandles draws right-edge, bottom-edge, and bottom-right corner drag
// handles in screen-constant size around the selected owned element.
func canvasResizeHandles(cx *core.Scope, e *Editor, st *canvasEditState, bounds func(string) (core.Bounds, bool), zoom func() float64) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	target := core.NewMemo(cx, func() string {
		if e.Working() || (st != nil && (st.isCropping() || st.textKey.Get() != "")) {
			return ""
		}
		d := e.cur()
		key := d.element.Get()
		if _, _, _, ok := canvasEditableElement(d.doc.Get(), key); !ok {
			return ""
		}
		return key
	})
	return core.Dynamic(func(*core.Scope) core.Node {
		key := target.Get()
		if key == "" {
			return core.Group{}
		}
		makeHandle := func(edge canvasResizeEdge, cursor core.Cursor, label, testID string) core.Node {
			var (
				d         *document
				startPos  core.Point
				startW    float64
				startH    float64
				startZoom float64
				didMutate bool
			)
			pan := func(ev core.PanEvent) {
				switch ev.Phase {
				case core.GestureBegan:
					if e.locked() {
						d = nil
						return
					}
					d = e.shown()
					b, ok := bounds(key)
					if !ok || d == nil {
						d = nil
						return
					}
					startPos = ev.PagePosition
					startW = float64(b.Size.Width)
					startH = float64(b.Size.Height)
					startZoom = canvasSafeZoom(zoom)
					didMutate = false
				case core.GestureChanged, core.GestureEnded:
					if d == nil || e.locked() || d != e.shown() {
						if ev.Phase == core.GestureEnded {
							canvasClearGroup(d, canvasResizeGroup)
							d = nil
						}
						return
					}
					dx := float64(ev.PagePosition.X-startPos.X) / startZoom
					dy := float64(ev.PagePosition.Y-startPos.Y) / startZoom
					var wPtr, hPtr *int
					if edge == canvasResizeRight || edge == canvasResizeCorner {
						nw := canvasClampDim(startW + dx)
						wPtr = &nw
					}
					if edge == canvasResizeBottom || edge == canvasResizeCorner {
						nh := canvasClampDim(startH + dy)
						hPtr = &nh
					}
					next, changed, err := canvasSetElementSize(d.doc.GetUntracked(), key, wPtr, hPtr)
					if err == nil && changed {
						if !didMutate {
							canvasClearGroup(d, canvasResizeGroup)
							didMutate = true
						}
						d.change(next, canvasResizeGroup)
					}
					if ev.Phase == core.GestureEnded {
						canvasClearGroup(d, canvasResizeGroup)
						d = nil
					}
				case core.GestureCancelled:
					canvasClearGroup(d, canvasResizeGroup)
					d = nil
				}
			}
			var children []core.Node
			if edge == canvasResizeRight || edge == canvasResizeBottom {
				children = []core.Node{core.View{
					PointerEvents: core.PointerEventsNone,
					StyleFunc: func() core.Style {
						z := canvasSafeZoom(zoom)
						pw := core.Points(canvasEdgePillThick / z)
						pl := core.Points(canvasEdgePillLength / z)
						w, h := pw, pl
						if edge == canvasResizeBottom {
							w, h = pl, pw
						}
						return core.Style{
							Width: core.Pt(w), Height: core.Pt(h), CornerRadius: min(w, h) / 2,
							Background: canvasHandleFill, BorderWidth: core.Points(1.2 / z), BorderColor: colors.Accent(),
						}
					},
				}}
			}
			return core.View{
				TestID:   testID,
				Label:    label,
				NoFocus:  true,
				OnPan:    pan,
				Children: children,
				StyleFunc: func() core.Style {
					b, ok := bounds(key)
					if !ok {
						return core.Style{Display: core.DisplayNone}
					}
					z := canvasSafeZoom(zoom)
					h := core.Points(canvasHandleSize / z)
					thick := core.Points(canvasEdgeHitThick / z)
					switch edge {
					case canvasResizeRight:
						return core.Style{
							Position:       core.Absolute,
							Left:           core.Pt(b.Origin.X + b.Size.Width - thick/2),
							Top:            core.Pt(b.Origin.Y),
							Width:          core.Pt(thick),
							Height:         core.Pt(max(b.Size.Height-h/2, 0)),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							Cursor:         cursor,
						}
					case canvasResizeBottom:
						return core.Style{
							Position:       core.Absolute,
							Left:           core.Pt(b.Origin.X),
							Top:            core.Pt(b.Origin.Y + b.Size.Height - thick/2),
							Width:          core.Pt(max(b.Size.Width-h/2, 0)),
							Height:         core.Pt(thick),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							Cursor:         cursor,
						}
					default:
						return core.Style{
							Position:     core.Absolute,
							Left:         core.Pt(b.Origin.X + b.Size.Width - h/2),
							Top:          core.Pt(b.Origin.Y + b.Size.Height - h/2),
							Width:        core.Pt(h),
							Height:       core.Pt(h),
							Background:   canvasHandleFill,
							BorderWidth:  core.Points(1.5 / z),
							BorderColor:  colors.Accent(),
							CornerRadius: core.Points(2 / z),
							Cursor:       cursor,
						}
					}
				},
			}
		}
		return core.View{
			TestID:        "canvas-resize-handles",
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
			Children: []core.Node{
				makeHandle(canvasResizeRight, core.CursorColResize, tr.CanvasResizeRight(), "canvas-resize-right"),
				makeHandle(canvasResizeBottom, core.CursorRowResize, tr.CanvasResizeBottom(), "canvas-resize-bottom"),
				makeHandle(canvasResizeCorner, core.CursorNwseResize, tr.CanvasResizeCorner(), "canvas-resize-corner"),
			},
		}
	})
}

// canvasCropOverlay adds a Crop/Done toggle pill on selected owned images and,
// when active, lets the user drag inside the frame to adjust object-[<X>%_<Y>%].
func canvasCropOverlay(cx *core.Scope, e *Editor, st *canvasEditState, bounds func(string) (core.Bounds, bool), zoom func() float64) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	target := core.NewMemo(cx, func() string {
		if e.Working() || (st != nil && st.textKey.Get() != "") {
			return ""
		}
		d := e.cur()
		key := d.element.Get()
		if _, _, _, ok := canvasEditableImage(d.doc.Get(), key); !ok {
			return ""
		}
		return key
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		key := target.Get()
		if key == "" {
			return core.Group{}
		}
		active := func() bool { return st != nil && st.cropKey.Get() == key }
		toggleBtn := core.View{
			TestID: "canvas-crop-toggle",
			Role:   core.RoleButton,
			LabelFunc: func() string {
				if active() {
					return tr.CanvasDone()
				}
				return tr.CanvasCrop()
			},
			NoFocus: true,
			OnPress: func(core.PressEvent) {
				st.toggleCrop(e, key)
			},
			StyleFunc: func() core.Style {
				b, ok := bounds(key)
				if !ok {
					return core.Style{Display: core.DisplayNone}
				}
				z := canvasSafeZoom(zoom)
				bg := canvasOverlayDark
				if active() {
					bg = colors.Accent()
				}
				return core.Style{
					Position:       core.Absolute,
					Left:           core.Pt(b.Origin.X + b.Size.Width - canvasCropPillWidth),
					Top:            core.Pt(b.Origin.Y - canvasCropPillHeight - core.Points(canvasCropPillGap/z)),
					Width:          core.Pt(canvasCropPillWidth),
					Height:         core.Pt(canvasCropPillHeight),
					CornerRadius:   canvasCropPillHeight / 2,
					Direction:      core.Row,
					Gap:            4,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
					Background:     bg,
					Cursor:         core.CursorPointer,
					Transform:      core.Transform{Scale: float32(1 / z)},
					TransformOrigin: core.ObjectPosition{
						X: core.PositionAxis{Offset: core.Pct(100)},
						Y: core.PositionAxis{Offset: core.Pct(100)},
					},
				}
			},
			Children: []core.Node{
				core.Dynamic(func(*core.Scope) core.Node {
					icon := lucide.Crop
					label := tr.CanvasCrop()
					if active() {
						icon = lucide.Check
						label = tr.CanvasDone()
					}
					return core.Group{
						ui.Icon(icon, 12, func() core.Color { return canvasOverlayInk }),
						core.Text{
							Content:  label,
							MaxLines: 1,
							Style:    core.Style{FontSize: 11, LineHeight: 14, FontWeight: ui.Medium, Color: canvasOverlayInk},
						},
					}
				}),
			},
		}

		cropFrame := core.Show{
			When: active,
			Then: func(cx *core.Scope) core.Node {
				cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAuto}, func() {
					st.exitCrop()
				})
				var (
					d         *document
					startPos  core.Point
					startX    int
					startY    int
					frameW    float64
					frameH    float64
					startZoom float64
					didMutate bool
				)
				pan := func(ev core.PanEvent) {
					switch ev.Phase {
					case core.GestureBegan:
						if e.locked() {
							d = nil
							return
						}
						d = e.shown()
						b, ok := bounds(key)
						el, _, _, editable := canvasEditableImage(d.doc.GetUntracked(), key)
						if !ok || !editable {
							d = nil
							return
						}
						startPos = ev.PagePosition
						startX, startY, _ = canvasParseObjectPos(el.Attr("class"))
						frameW = float64(b.Size.Width)
						frameH = float64(b.Size.Height)
						startZoom = canvasSafeZoom(zoom)
						didMutate = false
						st.cropDragging = true
						st.cropFocus.Set([2]int{startX, startY})
					case core.GestureChanged, core.GestureEnded:
						if d == nil || e.locked() || d != e.shown() {
							if ev.Phase == core.GestureEnded {
								st.cropDragging = false
								canvasClearGroup(d, canvasCropGroup)
								d = nil
							}
							return
						}
						dx := float64(ev.PagePosition.X-startPos.X) / startZoom
						dy := float64(ev.PagePosition.Y-startPos.Y) / startZoom
						nx, ny := canvasFocalAfterDrag(startX, startY, dx, dy, frameW, frameH)
						st.cropFocus.Set([2]int{nx, ny})
						next, changed, err := canvasSetImageFocal(d.doc.GetUntracked(), key, nx, ny)
						if err == nil && changed {
							if !didMutate {
								canvasClearGroup(d, canvasCropGroup)
								didMutate = true
							}
							d.change(next, canvasCropGroup)
						}
						if ev.Phase == core.GestureEnded {
							st.cropDragging = false
							canvasClearGroup(d, canvasCropGroup)
							d = nil
						}
					case core.GestureCancelled:
						st.cropDragging = false
						canvasClearGroup(d, canvasCropGroup)
						d = nil
					}
				}
				return core.View{
					TestID:  "canvas-crop-frame",
					NoFocus: true,
					OnPan:   pan,
					StyleFunc: func() core.Style {
						b, ok := bounds(key)
						if !ok {
							return core.Style{Display: core.DisplayNone}
						}
						z := canvasSafeZoom(zoom)
						return core.Style{
							Position:    core.Absolute,
							Left:        core.Pt(b.Origin.X),
							Top:         core.Pt(b.Origin.Y),
							Width:       core.Pt(b.Size.Width),
							Height:      core.Pt(b.Size.Height),
							BorderWidth: core.Points(1.5 / z),
							BorderColor: colors.Accent(),
							Cursor:      core.CursorGrab,
							Overflow:    core.Hidden,
						}
					},
					Children: []core.Node{
						core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
							b, ok := bounds(key)
							if !ok {
								return core.Style{Display: core.DisplayNone}
							}
							stroke := core.Points(1 / canvasSafeZoom(zoom))
							return core.Style{Position: core.Absolute, Left: core.Pt(b.Size.Width / 3), Top: core.Pt(0), Width: core.Pt(stroke), Height: core.Pt(b.Size.Height), Background: canvasGridLine}
						}},
						core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
							b, ok := bounds(key)
							if !ok {
								return core.Style{Display: core.DisplayNone}
							}
							stroke := core.Points(1 / canvasSafeZoom(zoom))
							return core.Style{Position: core.Absolute, Left: core.Pt(b.Size.Width * 2 / 3), Top: core.Pt(0), Width: core.Pt(stroke), Height: core.Pt(b.Size.Height), Background: canvasGridLine}
						}},
						core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
							b, ok := bounds(key)
							if !ok {
								return core.Style{Display: core.DisplayNone}
							}
							stroke := core.Points(1 / canvasSafeZoom(zoom))
							return core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(b.Size.Height / 3), Width: core.Pt(b.Size.Width), Height: core.Pt(stroke), Background: canvasGridLine}
						}},
						core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
							b, ok := bounds(key)
							if !ok {
								return core.Style{Display: core.DisplayNone}
							}
							stroke := core.Points(1 / canvasSafeZoom(zoom))
							return core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(b.Size.Height * 2 / 3), Width: core.Pt(b.Size.Width), Height: core.Pt(stroke), Background: canvasGridLine}
						}},
						core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
							b, ok := bounds(key)
							if !ok {
								return core.Style{Display: core.DisplayNone}
							}
							z := canvasSafeZoom(zoom)
							fp := st.cropFocus.Get()
							size := core.Points(14 / z)
							return core.Style{
								Position:     core.Absolute,
								Left:         core.Pt(b.Size.Width*core.Points(fp[0])/100 - size/2),
								Top:          core.Pt(b.Size.Height*core.Points(fp[1])/100 - size/2),
								Width:        core.Pt(size),
								Height:       core.Pt(size),
								CornerRadius: size / 2,
								BorderWidth:  core.Points(2 / z),
								BorderColor:  canvasOverlayInk,
								Background:   colors.Accent().Faded(0.35),
							}
						}},
						core.View{PointerEvents: core.PointerEventsNone, StyleFunc: func() core.Style {
							z := canvasSafeZoom(zoom)
							return core.Style{
								Position:     core.Absolute,
								Left:         core.Pt(core.Points(6 / z)),
								Bottom:       core.Pt(core.Points(6 / z)),
								Padding:      core.Symmetric(2, 6),
								CornerRadius: 6,
								Background:   canvasOverlayDark,
								Transform:    core.Transform{Scale: float32(1 / z)},
								TransformOrigin: core.ObjectPosition{
									X: core.PositionAxis{Offset: core.Pct(0)},
									Y: core.PositionAxis{Offset: core.Pct(100)},
								},
							}
						}, Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									fp := st.cropFocus.Get()
									return fmt.Sprintf("%d%% %d%%", fp[0], fp[1])
								},
								MaxLines: 1,
								Style: core.Style{
									FontSize:    10,
									LineHeight:  14,
									FontWeight:  ui.Medium,
									FontVariant: core.FontTabularNums,
									Color:       canvasOverlayInk,
								},
							},
						}},
					},
				}
			},
		}

		return core.View{
			TestID:        "canvas-crop-overlay",
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
			Children:      []core.Node{cropFrame, toggleBtn},
		}
	})
}

// canvasEditOverlay bundles the spacing guides, resize handles, image crop
// overlay, and inline text editor into a single layer placed inside
// camera.View.Content alongside the design picture and modelTurner.
func canvasEditOverlay(cx *core.Scope, e *Editor, st *canvasEditState, hoveredKey func() string, altHeld func() bool, bounds func(string) (core.Bounds, bool), zoom func() float64) core.Node {
	selectedKey := func() string { return e.cur().element.Get() }
	return core.View{
		TestID:        "canvas-edit-overlay",
		PointerEvents: core.PointerEventsBoxNone,
		Style:         core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
		Children: []core.Node{
			canvasGuidesOverlay(cx, altHeld, selectedKey, hoveredKey, bounds, zoom),
			canvasResizeHandles(cx, e, st, bounds, zoom),
			canvasCropOverlay(cx, e, st, bounds, zoom),
			canvasTextEditOverlay(cx, e, st, bounds, zoom),
		},
	}
}
