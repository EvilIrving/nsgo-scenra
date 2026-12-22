package scenraview

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

type exportBackdropImage struct {
	clipX, clipY, clipW, clipH float64 // screen-space visible clip bounds
	sx, sy, sw, sh             float64 // source pixel crop rect
	dx, dy, dw, dh             float64 // screen-space drawn rect of the source crop
	img                        image.Image
}

func resolveGlassBlurSigma(glassStyle string, hasGlass bool, blurPx float64, hasBlur bool, bw, bh float32) float64 {
	var sigma float64
	if hasGlass {
		m := float64(min(bw, bh))
		if glassStyle == "clear" {
			sigma = 2.0
		} else {
			sigma = min(max(m*0.045, 6.0), 14.0)
		}
	}
	if hasBlur {
		if blurPx <= 0 {
			if !hasGlass {
				return 0
			}
		} else {
			sigma = max(sigma, blurPx)
		}
	}
	return sigma
}

func computeObjectFitRects(natW, natH float64, class string, dark bool, x, y, bw, bh float32) (sx, sy, sw, sh, dx, dy, dw, dh float64, isSubrect bool) {
	fit, posX, posY := parseObjectFitAndPos(class, dark)
	switch fit {
	case "fill":
		return 0, 0, natW, natH, float64(x), float64(y), float64(bw), float64(bh), false
	case "contain", "scale-down":
		scale := min(float64(bw)/natW, float64(bh)/natH)
		if fit == "scale-down" {
			scale = min(1, scale)
		}
		dw, dh = natW*scale, natH*scale
		dx = float64(x) + (float64(bw)-dw)*posX
		dy = float64(y) + (float64(bh)-dh)*posY
		return 0, 0, natW, natH, dx, dy, dw, dh, false
	case "none":
		dx = float64(x) + (float64(bw)-natW)*posX
		dy = float64(y) + (float64(bh)-natH)*posY
		return 0, 0, natW, natH, dx, dy, natW, natH, false
	default: // cover
		scale := max(float64(bw)/natW, float64(bh)/natH)
		sw = float64(bw) / scale
		sh = float64(bh) / scale
		sx = max(0, (natW-sw)*posX)
		sy = max(0, (natH-sh)*posY)
		return sx, sy, sw, sh, float64(x), float64(y), float64(bw), float64(bh), true
	}
}

func sampleImageBilinear(img image.Image, fx, fy float64) (r, g, b, a float64) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, 0, 0
	}
	fx = max(0, min(float64(w-1), fx))
	fy = max(0, min(float64(h-1), fy))
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	x1 := min(w-1, x0+1)
	y1 := min(h-1, y0+1)
	tx := fx - float64(x0)
	ty := fy - float64(y0)

	read := func(px, py int) (float64, float64, float64, float64) {
		cr, cg, cb, ca := img.At(bounds.Min.X+px, bounds.Min.Y+py).RGBA()
		if ca == 0 {
			return 0, 0, 0, 0
		}
		// Convert premultiplied 16-bit RGBA to straight [0,1].
		af := float64(ca) / 65535.0
		return (float64(cr) / float64(ca)), (float64(cg) / float64(ca)), (float64(cb) / float64(ca)), af
	}
	r00, g00, b00, a00 := read(x0, y0)
	r10, g10, b10, a10 := read(x1, y0)
	r01, g01, b01, a01 := read(x0, y1)
	r11, g11, b11, a11 := read(x1, y1)

	lerp := func(u, v, t float64) float64 { return u + (v-u)*t }
	r = lerp(lerp(r00, r10, tx), lerp(r01, r11, tx), ty)
	g = lerp(lerp(g00, g10, tx), lerp(g01, g11, tx), ty)
	b = lerp(lerp(b00, b10, tx), lerp(b01, b11, tx), ty)
	a = lerp(lerp(a00, a10, tx), lerp(a01, a11, tx), ty)
	return r, g, b, a
}

func renderGlassBackdropImage(backdrops []exportBackdropImage, x, y, w, h float32, glassStyle string, blurSigma float64, dark bool) (*image.NRGBA, float32, float32, float32, float32, bool) {
	if len(backdrops) == 0 || w <= 0 || h <= 0 {
		return nil, 0, 0, 0, 0, false
	}
	gx0, gy0 := float64(x), float64(y)
	gx1, gy1 := gx0+float64(w), gy0+float64(h)

	ix0, iy0 := math.Inf(1), math.Inf(1)
	ix1, iy1 := math.Inf(-1), math.Inf(-1)
	var hits []exportBackdropImage
	for _, bd := range backdrops {
		if bd.img == nil || bd.dw <= 0 || bd.dh <= 0 || bd.sw <= 0 || bd.sh <= 0 {
			continue
		}
		ox0 := max(gx0, max(bd.clipX, bd.dx))
		oy0 := max(gy0, max(bd.clipY, bd.dy))
		ox1 := min(gx1, min(bd.clipX+bd.clipW, bd.dx+bd.dw))
		oy1 := min(gy1, min(bd.clipY+bd.clipH, bd.dy+bd.dh))
		if ox1 <= ox0+0.5 || oy1 <= oy0+0.5 {
			continue
		}
		hits = append(hits, bd)
		ix0 = min(ix0, ox0)
		iy0 = min(iy0, oy0)
		ix1 = max(ix1, ox1)
		iy1 = max(iy1, oy1)
	}
	if len(hits) == 0 {
		return nil, 0, 0, 0, 0, false
	}

	iw, ih := ix1-ix0, iy1-iy0
	const maxDim = 256.0
	scale := 1.0
	if max(iw, ih) > maxDim {
		scale = maxDim / max(iw, ih)
	}
	outW := max(1, int(math.Round(iw*scale)))
	outH := max(1, int(math.Round(ih*scale)))
	scaledSigma := blurSigma * scale
	pad := 0
	if scaledSigma > 0.2 {
		pad = min(48, max(2, int(math.Ceil(scaledSigma*2.5))))
	}
	bufW := outW + 2*pad
	bufH := outH + 2*pad
	buf := image.NewNRGBA(image.Rect(0, 0, bufW, bufH))

	for py := range bufH {
		syScreen := iy0 + (float64(py-pad)+0.5)/scale
		for px := range bufW {
			sxScreen := ix0 + (float64(px-pad)+0.5)/scale
			var dr, dg, db, da float64
			for _, bd := range hits {
				u := max(0, min(1, (sxScreen-bd.dx)/bd.dw))
				v := max(0, min(1, (syScreen-bd.dy)/bd.dh))
				sr, sg, sb, sa := sampleImageBilinear(bd.img, bd.sx+u*bd.sw-0.5, bd.sy+v*bd.sh-0.5)
				if sa <= 0 {
					continue
				}
				// Source-over in straight space.
				outA := sa + da*(1-sa)
				if outA > 0 {
					dr = (sr*sa + dr*da*(1-sa)) / outA
					dg = (sg*sa + dg*da*(1-sa)) / outA
					db = (sb*sa + db*da*(1-sa)) / outA
					da = outA
				}
			}
			off := py*buf.Stride + px*4
			buf.Pix[off+0] = uint8(math.Round(clampF(dr*255, 0, 255)))
			buf.Pix[off+1] = uint8(math.Round(clampF(dg*255, 0, 255)))
			buf.Pix[off+2] = uint8(math.Round(clampF(db*255, 0, 255)))
			buf.Pix[off+3] = uint8(math.Round(clampF(da*255, 0, 255)))
		}
	}

	if scaledSigma > 0.2 {
		blurNRGBA(buf, scaledSigma)
	}

	cropped := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	for py := range outH {
		sOff := (py+pad)*buf.Stride + pad*4
		dOff := py * cropped.Stride
		copy(cropped.Pix[dOff:dOff+outW*4], buf.Pix[sOff:sOff+outW*4])
	}
	applyGlassLuminanceLift(cropped, glassStyle, dark)
	return cropped, float32(ix0), float32(iy0), float32(iw), float32(ih), true
}

func renderGlassBackdropPNG(backdrops []exportBackdropImage, x, y, w, h float32, glassStyle string, blurSigma float64, dark bool) (data []byte, size core.Size, dx, dy, dw, dh float32, ok bool) {
	img, ox, oy, ow, oh, hit := renderGlassBackdropImage(backdrops, x, y, w, h, glassStyle, blurSigma, dark)
	if !hit {
		return nil, core.Size{}, 0, 0, 0, 0, false
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, core.Size{}, 0, 0, 0, 0, false
	}
	b := img.Bounds()
	return buf.Bytes(), core.Size{Width: core.Points(b.Dx()), Height: core.Points(b.Dy())}, ox, oy, ow, oh, true
}

// blurNRGBA applies a 3-pass separable box blur approximating a Gaussian blur
// with standard deviation sigma in pixels.
func blurNRGBA(img *image.NRGBA, sigma float64) {
	if img == nil || sigma <= 0.2 {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 1 && h <= 1 {
		return
	}
	// Peter Kovesi box-blur radius for 3 passes: 3*((2r+1)^2 - 1)/12 = sigma^2.
	radius := max(1, int(math.Round((math.Sqrt(4*sigma*sigma+1)-1)/2)))
	tmp := make([]byte, len(img.Pix))
	for range 3 {
		boxBlurPassH(img.Pix, tmp, w, h, img.Stride, radius)
		boxBlurPassV(tmp, img.Pix, w, h, img.Stride, radius)
	}
}

func boxBlurPassH(src, dst []byte, w, h, stride, radius int) {
	span := uint32(2*radius + 1)
	half := span / 2
	for y := range h {
		row := y * stride
		var sr, sg, sb, sa uint32
		for i := -radius; i <= radius; i++ {
			sx := max(0, min(w-1, i))
			off := row + sx*4
			sr += uint32(src[off+0])
			sg += uint32(src[off+1])
			sb += uint32(src[off+2])
			sa += uint32(src[off+3])
		}
		for x := range w {
			off := row + x*4
			dst[off+0] = uint8((sr + half) / span)
			dst[off+1] = uint8((sg + half) / span)
			dst[off+2] = uint8((sb + half) / span)
			dst[off+3] = uint8((sa + half) / span)

			addX := min(w-1, x+radius+1)
			remX := max(0, x-radius)
			aOff := row + addX*4
			rOff := row + remX*4
			sr += uint32(src[aOff+0]) - uint32(src[rOff+0])
			sg += uint32(src[aOff+1]) - uint32(src[rOff+1])
			sb += uint32(src[aOff+2]) - uint32(src[rOff+2])
			sa += uint32(src[aOff+3]) - uint32(src[rOff+3])
		}
	}
}

func boxBlurPassV(src, dst []byte, w, h, stride, radius int) {
	span := uint32(2*radius + 1)
	half := span / 2
	for x := range w {
		var sr, sg, sb, sa uint32
		for i := -radius; i <= radius; i++ {
			sy := max(0, min(h-1, i))
			off := sy*stride + x*4
			sr += uint32(src[off+0])
			sg += uint32(src[off+1])
			sb += uint32(src[off+2])
			sa += uint32(src[off+3])
		}
		for y := range h {
			off := y*stride + x*4
			dst[off+0] = uint8((sr + half) / span)
			dst[off+1] = uint8((sg + half) / span)
			dst[off+2] = uint8((sb + half) / span)
			dst[off+3] = uint8((sa + half) / span)

			addY := min(h-1, y+radius+1)
			remY := max(0, y-radius)
			aOff := addY*stride + x*4
			rOff := remY*stride + x*4
			sr += uint32(src[aOff+0]) - uint32(src[rOff+0])
			sg += uint32(src[aOff+1]) - uint32(src[rOff+1])
			sb += uint32(src[aOff+2]) - uint32(src[rOff+2])
			sa += uint32(src[aOff+3]) - uint32(src[rOff+3])
		}
	}
}

func applyGlassLuminanceLift(img *image.NRGBA, glassStyle string, dark bool) {
	if img == nil || glassStyle == "" {
		return
	}
	var tr, tg, tb, ta, sat, bright float64
	switch {
	case glassStyle == "clear" && dark:
		tr, tg, tb, ta = 1.0, 1.0, 1.0, 0.08
		sat, bright = 1.15, 0.96
	case glassStyle == "clear":
		tr, tg, tb, ta = 1.0, 1.0, 1.0, 0.14
		sat, bright = 1.20, 1.06
	case dark:
		tr, tg, tb, ta = 30.0/255.0, 30.0/255.0, 34.0/255.0, 0.45
		sat, bright = 1.60, 0.88
	default: // regular light
		tr, tg, tb, ta = 1.0, 1.0, 1.0, 0.42
		sat, bright = 1.35, 1.10
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	for y := range h {
		row := y * img.Stride
		for x := range w {
			off := row + x*4
			a := img.Pix[off+3]
			if a == 0 {
				continue
			}
			r := float64(img.Pix[off+0]) / 255.0
			g := float64(img.Pix[off+1]) / 255.0
			bl := float64(img.Pix[off+2]) / 255.0

			// Mix glass tint, adjust saturation around Rec.709 luminance, apply brightness lift.
			r = r*(1-ta) + tr*ta
			g = g*(1-ta) + tg*ta
			bl = bl*(1-ta) + tb*ta

			lum := 0.2126*r + 0.7152*g + 0.0722*bl
			r = lum + (r-lum)*sat
			g = lum + (g-lum)*sat
			bl = lum + (bl-lum)*sat

			img.Pix[off+0] = uint8(math.Round(clampF(r*bright*255.0, 0, 255)))
			img.Pix[off+1] = uint8(math.Round(clampF(g*bright*255.0, 0, 255)))
			img.Pix[off+2] = uint8(math.Round(clampF(bl*bright*255.0, 0, 255)))
		}
	}
}
