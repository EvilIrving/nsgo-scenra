package scenraview

import (
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// wireTone picks the wireframe outline palette for an element: default
// neutral for screen elements, purple for components, and teal for views
// (subviews and outlets).
type wireTone uint8

const (
	wireDefault wireTone = iota
	wireComponent
	wireView
)

// viewWireColor outlines subviews (views/ and outlets) in wireframe mode,
// telling them apart from regular screen elements and purple components.
var viewWireColor = core.RGB(0x0d9488)

// isComponentPart reports whether part comes from a components/ folder
// rather than a view or design used as a component.
func isComponentPart(p flowfile.Part) bool {
	if _, ok := flowfile.ComponentName(p.Path); ok {
		return true
	}
	return strings.Contains(p.Path, "/"+flowfile.ComponentsDir+"/")
}

// wireStroke returns a hairline width in design points that stays ~1pt on
// screen at any zoom, clamped so extreme zoom-out does not overwhelm small
// elements.
func (sel selection) wireStroke() core.Points {
	z := 1.0
	if sel.zoom != nil {
		if v := sel.zoom(); v > 0 {
			z = v
		}
	}
	return core.Points(min(max(1/z, 0.5), 2))
}

// wireColor returns the base wireframe color for sel's current tone.
func (sel selection) wireColor(colors ui.Colors) core.Color {
	switch sel.tone {
	case wireComponent:
		return componentColor
	case wireView:
		return viewWireColor
	default:
		return colors.Muted()
	}
}

// wireStrip clears fills, gradients, shadows, filters and colored borders
// without changing layout, draws an inside outline of width w in line, and
// sets text/icon ink so elements stay legible against the canvas backdrop.
func wireStrip(w core.Points, line, ink core.Color) core.Style {
	plain := core.Style{
		Background:      core.Transparent,
		Gradients:       []core.Gradient{},
		Shadows:         []core.BoxShadow{},
		ShadowColor:     core.Transparent,
		BackdropFilters: []core.Filter{},
		Filters:         []core.Filter{},
		BorderColor:     core.Transparent,
		BorderColors:    core.AllColors(core.Transparent),
		Color:           ink,
	}
	st := plain
	if w > 0 && line != 0 {
		st.OutlineStyle = core.BorderSolid
		st.OutlineWidth = w
		st.OutlineOffset = -w
		st.OutlineColor = line
	}
	st.Selected = &plain
	return st
}

// mergeStyleFunc combines two optional StyleFuncs, with over taking
// precedence over base.
func mergeStyleFunc(base, over func() core.Style) func() core.Style {
	if base == nil {
		return over
	}
	if over == nil {
		return base
	}
	return func() core.Style {
		return base().Merge(over())
	}
}

func (sel selection) wireFrameStyle(cx *core.Scope) func() core.Style {
	if !sel.wireframe {
		return nil
	}
	colors := ui.ColorsOf(cx)
	return func() core.Style {
		return wireStrip(sel.wireStroke(), sel.wireColor(colors).Faded(0.85), colors.Text().Faded(0.75))
	}
}

func (sel selection) wireBackdropStyle(cx *core.Scope) func() core.Style {
	if !sel.wireframe {
		return nil
	}
	colors := ui.ColorsOf(cx)
	return func() core.Style {
		return wireStrip(0, 0, colors.Text().Faded(0.75))
	}
}

func (sel selection) wireBoxStyle(cx *core.Scope) func() core.Style {
	if !sel.wireframe {
		return nil
	}
	colors := ui.ColorsOf(cx)
	alpha := float32(0.55)
	if sel.tone != wireDefault {
		alpha = 0.75
	}
	return func() core.Style {
		return wireStrip(sel.wireStroke(), sel.wireColor(colors).Faded(alpha), colors.Text().Faded(0.75))
	}
}

func (sel selection) wireTextStyle(cx *core.Scope) func() core.Style {
	if !sel.wireframe {
		return nil
	}
	colors := ui.ColorsOf(cx)
	alpha := float32(0.28)
	if sel.tone != wireDefault {
		alpha = 0.4
	}
	return func() core.Style {
		st := wireStrip(sel.wireStroke(), sel.wireColor(colors).Faded(alpha), colors.Text().Faded(0.75))
		st.TextShadowColor = core.Transparent
		return st
	}
}

func (sel selection) wireSVGStyle(cx *core.Scope) func() core.Style {
	if !sel.wireframe {
		return nil
	}
	colors := ui.ColorsOf(cx)
	alpha := float32(0.55)
	if sel.tone != wireDefault {
		alpha = 0.75
	}
	return func() core.Style {
		st := wireStrip(sel.wireStroke(), sel.wireColor(colors).Faded(alpha), colors.Text().Faded(0.75))
		st.Filters = []core.Filter{core.Grayscale(1)}
		return st
	}
}

// wireImage draws an image element in wireframe mode as an outlined box
// with diagonal cross lines, keeping the image's exact layout and corners.
func (sel selection) wireImage(cx *core.Scope, class, label, testID string, press func(core.PressEvent), layout func(core.Bounds), hide func() core.Style) core.Node {
	colors := ui.ColorsOf(cx)
	crossAlpha := float32(0.4)
	if sel.tone != wireDefault {
		crossAlpha = 0.55
	}
	return core.Canvas{
		Class:     "h-40 overflow-hidden " + class,
		Label:     label,
		OnPress:   press,
		OnLayout:  layout,
		TestID:    testID,
		StyleFunc: mergeStyleFunc(hide, sel.wireBoxStyle(cx)),
		Draw: func(d *core.Drawing, size core.Size) {
			if size.Width <= 0 || size.Height <= 0 {
				return
			}
			d.SetStrokeColor(sel.wireColor(colors).Faded(crossAlpha))
			d.SetLineWidth(float32(sel.wireStroke()))
			d.BeginPath()
			d.MoveTo(0, 0)
			d.LineTo(float32(size.Width), float32(size.Height))
			d.MoveTo(float32(size.Width), 0)
			d.LineTo(0, float32(size.Height))
			d.Stroke()
		},
	}
}
