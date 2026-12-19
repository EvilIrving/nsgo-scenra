package scenraview

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// maxTileDraws caps the number of tile draws in one canvas pass so a
// tiny tile-scale on a large element cannot stall rendering.
const maxTileDraws = 65536

// tileRegion is one DrawImageFrom call in a tiled image draw: source
// rectangle (in image pixels) and destination rectangle (in points).
type tileRegion struct {
	sx, sy, sw, sh float32
	dx, dy, dw, dh float32
}

// tileRegions computes the source/destination rectangle pairs for
// tiling a srcW×srcH image across a dstW×dstH box according to repeat
// ("both", "x" or "y") and scale multiplier scale (default 1). Edge
// tiles that extend past the destination box are cropped proportionally
// in both source and destination coordinates.
func tileRegions(srcW, srcH int, repeat string, scale float64, dstW, dstH float64) []tileRegion {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return nil
	}
	if scale <= 0 {
		scale = 1
	}
	tileW := float64(srcW) * scale
	tileH := float64(srcH) * scale
	if tileW <= 0 || tileH <= 0 {
		return nil
	}

	var cols, rows int
	switch repeat {
	case flowfile.ImageRepeatBoth:
		cols = int(math.Ceil(dstW / tileW))
		rows = int(math.Ceil(dstH / tileH))
	case flowfile.ImageRepeatX:
		cols = int(math.Ceil(dstW / tileW))
		rows = 1
	case flowfile.ImageRepeatY:
		cols = 1
		rows = int(math.Ceil(dstH / tileH))
	default:
		return nil
	}
	if cols <= 0 || rows <= 0 {
		return nil
	}
	if cols > maxTileDraws {
		cols = maxTileDraws
	}
	if rows > maxTileDraws/cols {
		rows = maxTileDraws / cols
	}

	regions := make([]tileRegion, 0, cols*rows)
	for row := 0; row < rows; row++ {
		dy := float64(row) * tileH
		if dy >= dstH {
			break
		}
		dh := min(tileH, dstH-dy)
		sh := float64(srcH) * (dh / tileH)
		for col := 0; col < cols; col++ {
			dx := float64(col) * tileW
			if dx >= dstW {
				break
			}
			dw := min(tileW, dstW-dx)
			sw := float64(srcW) * (dw / tileW)
			regions = append(regions, tileRegion{
				sx: 0, sy: 0, sw: float32(sw), sh: float32(sh),
				dx: float32(dx), dy: float32(dy), dw: float32(dw), dh: float32(dh),
			})
		}
	}
	return regions
}

// drawTiledImage records the tiled DrawImageFrom operations on d.
func drawTiledImage(d *core.Drawing, source core.ImageSource, srcW, srcH int, repeat string, scale float64, size core.Size) {
	for _, r := range tileRegions(srcW, srcH, repeat, scale, float64(size.Width), float64(size.Height)) {
		d.DrawImageFrom(source, r.sx, r.sy, r.sw, r.sh, r.dx, r.dy, r.dw, r.dh)
	}
}
