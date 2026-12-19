package models

import (
	"image"
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// keptSide bounds the side of a picture kept, and keptBytes what all of them take.
const (
	keptSide  = 1024
	keptBytes = 64 << 20
)

// pictures are those kept of the models drawn, the latest last. They are safe for concurrent use.
type pictures struct {
	mu   sync.Mutex
	all  []picture
	size int
}

type picture struct {
	model scenraview.Model
	image *image.RGBA
}

func newPictures() *pictures { return &pictures{} }

// keep keeps img as how m looks, in place of the one it had, dropping the oldest beyond keptBytes.
func (p *pictures) keep(m scenraview.Model, img *image.RGBA) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.all = slices.DeleteFunc(p.all, func(o picture) bool {
		gone := sameModel(o.model, m) && o.model.Camera == m.Camera
		if gone {
			p.size -= len(o.image.Pix)
		}
		return gone
	})
	p.all = append(p.all, picture{m, img})
	p.size += len(img.Pix)
	for p.size > keptBytes && len(p.all) > 1 {
		p.size -= len(p.all[0].image.Pix)
		p.all = slices.Delete(p.all, 0, 1)
	}
}

// of is the picture kept of m seen from camera, or else the latest seen from elsewhere, and where it is seen from; nil for none.
func (p *pictures) of(m scenraview.Model, camera flowfile.Camera) (*image.RGBA, flowfile.Camera) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var found picture
	for _, o := range p.all {
		if sameModel(o.model, m) && (o.model.Camera == camera || found.image == nil || found.model.Camera != camera) {
			found = o
		}
	}
	return found.image, found.model.Camera
}

// sameModel says a and b describe the same model asset and lookdev configuration (apart from orbit Camera).
func sameModel(a, b scenraview.Model) bool {
	if !sameFile(a, b) {
		return false
	}
	if a.SceneCamera != b.SceneCamera || a.HasCamera != b.HasCamera ||
		a.Lighting != b.Lighting || a.Shading != b.Shading ||
		a.Sky != b.Sky || a.Grid != b.Grid || a.Floor != b.Floor ||
		a.Anim != b.Anim || a.AnimTime != b.AnimTime {
		return false
	}
	if !slices.Equal(a.Isolate, b.Isolate) || !slices.Equal(a.Hide, b.Hide) || !maps.Equal(a.Params, b.Params) {
		return false
	}
	if (a.Seed == nil) != (b.Seed == nil) || (a.Seed != nil && *a.Seed != *b.Seed) {
		return false
	}
	return true
}

// sameFile says a and b are the model of one file.
func sameFile(a, b scenraview.Model) bool {
	if a.File != b.File || (a.Files == nil) != (b.Files == nil) {
		return false
	}
	// Files may be of a type that does not compare, such as a map.
	return a.Files == nil || reflect.TypeOf(a.Files).Comparable() && a.Files == b.Files
}
