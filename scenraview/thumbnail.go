package scenraview

import (
	"os"
	"time"

	"github.com/nsgo-dev/nsgo/base/camera"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// thumbnailModelBudget bounds the total time a thumbnail spends building and rendering 3D models so Finder's 10-second thumbnail limit never drops the whole thumbnail.
var thumbnailModelBudget = 4 * time.Second

// Thumbnail draws a Scenra file still and whole, fitted to Size, as a
// QuickLook thumbnail: like Preview it reads Path and its project's
// components when it can, but without tools. A file that is broken, empty
// or unreadable draws nothing, so Finder keeps the file's icon.
type Thumbnail struct {
	Path string
	Size core.Size
	// Models, when set, draws the 3D models, placeholders without it.
	Models Models
	TestID string
}

// Render implements core.Node.
func (t Thumbnail) Render(cx *core.Scope) core.Node {
	data, err := os.ReadFile(t.Path)
	if err != nil {
		return core.View{TestID: t.TestID}
	}
	source := string(data)
	f, err := flowfile.Parse(source)
	if err != nil || (f.Kind == flowfile.Chart && !hasFlowNodes(f)) || (f.Kind != flowfile.Chart && len(f.Screens) == 0) {
		return core.View{TestID: t.TestID}
	}
	colors := ui.ColorsOf(cx)
	bg := colors.Inset
	if f.Kind == flowfile.Chart {
		bg = colors.Background
	}
	// A sixteenth of the side keeps small icons from being mostly margin.
	margin := min(t.Size.Width, t.Size.Height) / 16
	return core.View{
		TestID:    t.TestID,
		Style:     ui.FillRest.Merge(core.Style{Overflow: core.Hidden}),
		StyleFunc: ui.Filled(bg),
		NoFocus:   true,
		Children: []core.Node{camera.View{
			State:     &camera.State{},
			FitMargin: margin,
			Content:   Still{Source: source, Project: ProjectOf(t.Path), Models: t.Models, wait: true, modelBudget: thumbnailModelBudget, TestID: "thumbnail-still"},
		}},
	}
}
