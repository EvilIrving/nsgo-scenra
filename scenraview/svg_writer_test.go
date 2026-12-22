package scenraview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestDrawingToSVGAllPrimitivesAndDeterminism(t *testing.T) {
	var pngBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	img.SetNRGBA(1, 1, color.NRGBA{R: 0, G: 128, B: 255, A: 180})
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	d := core.NewDrawing(nil)
	d.Save()
	d.Translate(10, 12)
	d.BeginPath()
	d.Rect(0, 0, 80, 40)
	d.SetFillColor(core.RGB(0x2563eb))
	d.Fill()
	d.Restore()

	d.Save()
	d.BeginPath()
	d.RoundRect(20, 60, 100, 44, 8)
	d.SetShadow(core.RGBA(0x000000, 0.25), 0, 2, 8)
	d.SetFillGradient(core.CanvasLinear(20, 60, 120, 104,
		core.GradientStop{Offset: 0, Color: core.RGB(0x10b981)},
		core.GradientStop{Offset: 1, Color: core.RGB(0x059669)},
	))
	d.Fill()
	d.SetShadow(0, 0, 0, 0)
	d.SetStrokeColor(core.RGB(0x111827))
	d.SetLineWidth(2)
	d.SetLineCap(core.CapRound)
	d.SetLineJoin(core.JoinRound)
	d.SetLineDash(6, 3)
	d.SetLineDashOffset(1.5)
	d.Stroke()
	d.Restore()

	// Clip + transform + multi-segment path.
	d.Save()
	d.BeginPath()
	d.Rect(140, 20, 60, 60)
	d.Clip()
	d.BeginPath()
	d.MoveTo(130, 50)
	d.LineTo(160, 30)
	d.QuadTo(180, 10, 195, 50)
	d.CubicTo(190, 80, 160, 85, 145, 70)
	d.Arc(170, 50, 12, 0, 3.14159, false)
	d.ClosePath()
	d.SetStrokeColor(core.RGB(0xdc2626))
	d.SetLineWidth(1.5)
	d.Stroke()
	d.Restore()

	// Conic gradient + alpha replace semantics.
	d.Save()
	d.SetAlpha(0.2)
	d.SetAlpha(0.8) // replaces 0.2, does not multiply to 0.16
	d.BeginPath()
	d.Ellipse(240, 50, 20, 16)
	d.SetFillGradient(core.CanvasConic(0, 240, 50,
		core.GradientStop{Offset: 0, Color: core.RGB(0xfbbf24)},
		core.GradientStop{Offset: 1, Color: core.RGB(0xef4444)},
	))
	d.Fill()
	d.Restore()

	// Escaped text with font styling.
	d.SetFillColor(core.RGB(0x111114))
	d.FillText(`cancel < 0.45 & "ok"`, 20, 130, core.Font{
		Family:  core.FontMonospace,
		Size:    12,
		Weight:  core.FontWeightBold,
		Italic:  true,
		Variant: core.FontTabularNums,
	})

	// Base64 embedded PNG image.
	d.DrawImageIn(core.ImageSource{Data: pngBuf.Bytes()}, 20, 145, 24, 24)

	bg := core.RGB(0xffffff)
	svg1 := DrawingToSVG(d, 300, 190, &bg)
	svg2 := DrawingToSVG(d, 300, 190, &bg)
	if svg1 != svg2 {
		t.Fatal("DrawingToSVG output is not deterministic across identical calls")
	}
	assertValidXML(t, svg1)

	for _, want := range []string{
		`<rect `,
		`<path `,
		`<linearGradient `,
		`<clipPath `,
		`<filter `,
		`stroke-dasharray="6 3"`,
		`stroke-dashoffset="1.5"`,
		`stroke-linecap="round"`,
		`stroke-linejoin="round"`,
		`opacity="0.8"`,
		`cancel &lt; 0.45 &amp; &quot;ok&quot;`,
		`data:image/png;base64,`,
	} {
		if !strings.Contains(svg1, want) {
			t.Errorf("SVG missing expected fragment %q", want)
		}
	}
}
