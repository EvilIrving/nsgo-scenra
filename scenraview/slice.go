package scenraview

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// decodeImageSize reads the intrinsic pixel dimensions of a PNG, JPEG,
// GIF, WebP or SVG image from its header bytes. It returns (0, 0) when the
// format is unrecognized or truncated.
func decodeImageSize(data []byte) (int, int) {
	if len(data) == 0 {
		return 0, 0
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height
	}
	if w, h := decodeWebPSize(data); w > 0 && h > 0 {
		return w, h
	}
	return decodeSVGSize(data)
}

// decodeWebPSize parses the width and height from a RIFF/WEBP header
// (VP8, VP8L or VP8X bitstream).
func decodeWebPSize(data []byte) (int, int) {
	if len(data) < 25 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0
	}
	switch string(data[12:16]) {
	case "VP8 ":
		// Lossy keyframe: 3-byte frame tag, 3-byte start code 0x9d 0x01 0x2a,
		// then 16-bit LE width and height (lower 14 bits each).
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
		if w > 0 && h > 0 {
			return w, h
		}
	case "VP8L":
		// Lossless: signature byte 0x2f at offset 20, followed by 14-bit
		// (width-1) and 14-bit (height-1) packed in a 32-bit LE word.
		if data[20] != 0x2f {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		if w > 0 && h > 0 {
			return w, h
		}
	case "VP8X":
		// Extended: 24-bit LE (width-1) at 24..26, 24-bit LE (height-1) at 27..29.
		if len(data) < 30 {
			return 0, 0
		}
		w := (int(data[24]) | int(data[25])<<8 | int(data[26])<<16) + 1
		h := (int(data[27]) | int(data[28])<<8 | int(data[29])<<16) + 1
		if w > 0 && h > 0 {
			return w, h
		}
	}
	return 0, 0
}

// decodeGIFStillFrame decodes only the first frame of a GIF into an *image.RGBA
// so static thumbnails (such as Home covers) avoid decoding and animating all
// frames of large animated GIFs (workaround until core.Image exposes a Still
// option: https://github.com/nsgo-dev/nsgo/issues/3745). Returns nil for
// non-GIF or undecodable data.
func decodeGIFStillFrame(data []byte) *image.RGBA {
	if len(data) < 6 || (!bytes.HasPrefix(data, []byte("GIF87a")) && !bytes.HasPrefix(data, []byte("GIF89a"))) {
		return nil
	}
	img, err := gif.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	b := img.Bounds()
	if b.Empty() {
		return nil
	}
	if rgba, ok := img.(*image.RGBA); ok && b.Min == (image.Point{}) {
		return rgba
	}
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	return rgba
}

// imageSize returns the cached pixel dimensions of pic, loading from disk on
// first use for lazy image assets.
func imageSize(pic asset) (int, int) {
	return pic.dimensions()
}

// sliceRegion is one DrawImageFrom call in a 9-slice draw: source
// rectangle (in image pixels) and destination rectangle (in points).
type sliceRegion struct {
	sx, sy, sw, sh float32
	dx, dy, dw, dh float32
}

// nineSliceRegions computes up to 9 source/destination rectangle pairs
// for drawing a srcW×srcH image into a dstW×dstH box with insets sl and
// border scale multiplier scale. Source insets exceeding the source
// image and scaled destination insets exceeding the destination box are
// clamped proportionally so corners never overlap.
func nineSliceRegions(srcW, srcH int, sl flowfile.ImageSlice, scale float64, dstW, dstH float64) []sliceRegion {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return nil
	}
	if scale <= 0 {
		scale = 1
	}
	sw, sh := float64(srcW), float64(srcH)

	sLeft, sRight := max(0.0, sl.Left), max(0.0, sl.Right)
	sTop, sBottom := max(0.0, sl.Top), max(0.0, sl.Bottom)
	if sum := sLeft + sRight; sum > sw {
		k := sw / sum
		sLeft *= k
		sRight *= k
	}
	if sum := sTop + sBottom; sum > sh {
		k := sh / sum
		sTop *= k
		sBottom *= k
	}

	dLeft, dRight := sLeft*scale, sRight*scale
	dTop, dBottom := sTop*scale, sBottom*scale
	if sum := dLeft + dRight; sum > dstW {
		k := dstW / sum
		dLeft *= k
		dRight *= k
	}
	if sum := dTop + dBottom; sum > dstH {
		k := dstH / sum
		dTop *= k
		dBottom *= k
	}

	sx := [4]float32{0, float32(sLeft), float32(sw - sRight), float32(sw)}
	sy := [4]float32{0, float32(sTop), float32(sh - sBottom), float32(sh)}
	dx := [4]float32{0, float32(dLeft), float32(dstW - dRight), float32(dstW)}
	dy := [4]float32{0, float32(dTop), float32(dstH - dBottom), float32(dstH)}

	regions := make([]sliceRegion, 0, 9)
	for row := 0; row < 3; row++ {
		rsh := sy[row+1] - sy[row]
		rdh := dy[row+1] - dy[row]
		if rsh <= 0 || rdh <= 0 {
			continue
		}
		for col := 0; col < 3; col++ {
			rsw := sx[col+1] - sx[col]
			rdw := dx[col+1] - dx[col]
			if rsw <= 0 || rdw <= 0 {
				continue
			}
			regions = append(regions, sliceRegion{
				sx: sx[col], sy: sy[row], sw: rsw, sh: rsh,
				dx: dx[col], dy: dy[row], dw: rdw, dh: rdh,
			})
		}
	}
	return regions
}

// drawNineSlice records the 9-slice DrawImageFrom operations on d.
func drawNineSlice(d *core.Drawing, source core.ImageSource, srcW, srcH int, sl flowfile.ImageSlice, scale float64, size core.Size) {
	for _, r := range nineSliceRegions(srcW, srcH, sl, scale, float64(size.Width), float64(size.Height)) {
		d.DrawImageFrom(source, r.sx, r.sy, r.sw, r.sh, r.dx, r.dy, r.dw, r.dh)
	}
}
