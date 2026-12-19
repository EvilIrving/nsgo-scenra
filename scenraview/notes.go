package scenraview

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// noteSize is a note tag's diameter on screen.
const noteSize = 14

// noteColor and noteInk are a sticky note's yellow and the mark on it.
var (
	noteColor = core.RGB(0xfacc15)
	noteInk   = core.RGB(0x713f12)
)

// notePins mark the elements of the designs of s that carry a note with a
// small yellow tag on each one's top right corner that shows only while
// glow is up, so notes flash with the taps and stay out of the way; their
// size on screen is the same at any zoom.
func notePins(cx *core.Scope, s flowfile.File, sel selection, zoom func() float64, glow *core.AnimatedValue) []core.Node {
	var out []core.Node
	for _, n := range s.Notes() {
		key := elementKey(n.Screen, n.Path)
		out = append(out, core.View{TestID: "note-pin-" + key, PointerEvents: core.PointerEventsNone,
			StyleFunc: func() core.Style {
				sel.laidOut.Get()
				b, ok := sel.bounds(key)
				if !ok {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{Position: core.Absolute, Left: core.Pt(b.Origin.X + b.Size.Width - noteSize/2), Top: core.Pt(b.Origin.Y - noteSize/2),
					Width: core.Pt(noteSize), Height: core.Pt(noteSize), CornerRadius: noteSize / 2, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
					Background: noteColor, Transform: core.Transform{Scale: float32(1 / zoom())}, Animated: &core.AnimatedStyle{Opacity: glow}}
			},
			Children: []core.Node{ui.Icon(lucide.StickyNote, 9, func() core.Color { return noteInk })}})
	}
	return out
}

// elementOf is the element of f's designs at key.
func elementOf(f flowfile.File, key string) (flowfile.Element, bool) {
	screen, path, ok := splitKey(key)
	if !ok || screen >= len(f.Screens) {
		return flowfile.Element{}, false
	}
	return flowfile.ElementAt(f.Screens[screen].UI, path)
}

// keyLabel names the element of f's designs at key as the agent and the
// inspector do: its path, after its design's ID in a file of several.
func keyLabel(f flowfile.File, key string) string {
	screen, path, ok := splitKey(key)
	if !ok || !f.Several() || screen >= len(f.Screens) {
		return path
	}
	return f.Screens[screen].ID + " " + path
}
