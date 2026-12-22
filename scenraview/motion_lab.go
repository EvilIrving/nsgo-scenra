package scenraview

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const (
	motionLabStepSec     = 0.004
	motionLabSimDuration = 1.5
	motionLabBoundX      = 110.0
	motionLabBoundY      = 60.0
	motionLabPulseDist   = 110.0
	motionLabFlickVel    = 420.0
	motionLabDecayVel    = 1200.0
	motionLabPuckW       = core.Points(124)
	motionLabPuckH       = core.Points(56)
	motionLabArenaH      = core.Points(216)
	motionLabCurveH      = core.Points(178)
)

type motionLabPreset struct {
	name string
	spec flowfile.SpringSpec
}

var motionLabPresets = []motionLabPreset{
	{name: "snap", spec: flowfile.SpringSpec{Stiffness: 200, Mass: 1, Ratio: 1}},
	{name: "reveal", spec: flowfile.SpringSpec{Stiffness: 110, Mass: 1, Ratio: 1}},
	{name: "bounce", spec: flowfile.SpringSpec{Stiffness: 80, Damping: 18, Mass: 1}},
	{name: "elastic", spec: flowfile.SpringSpec{Stiffness: 320, Damping: 16, Mass: 1}},
}

var motionLabPresetOrder = []string{"snap", "reveal", "bounce", "elastic"}

type motionLabLoaded struct {
	motion *flowfile.Motion
	rel    string
	exists bool
	broken string
	raw    string
}

type motionLabSample struct {
	t float64
	x float64
	v float64
}

type motionLabSimResult struct {
	samples      []motionLabSample
	overshootPct float64
	settledMs    float64
	settled      bool
	critical     float64
	ratio        float64
	maxAbsX      float64
	maxAbsV      float64
}

type motionLabState struct {
	e             *Editor
	reload        *core.Signal[int]
	loaded        *core.Memo[motionLabLoaded]
	draft         *core.Signal[*flowfile.Motion]
	baseline      *core.Signal[string]
	cat           *core.Signal[string]
	activeSpring  *core.Signal[string]
	activeDecay   *core.Signal[string]
	activeBand    *core.Signal[string]
	activeGesture *core.Signal[string]
	exportTab     *core.Signal[string]
	newName       *core.Signal[string]
	reduced       *core.Signal[bool]
	dragging      *core.Signal[bool]
	dispX         *core.Signal[float64]
	dispY         *core.Signal[float64]
	velX          *core.Signal[float64]
	velY          *core.Signal[float64]
	lastX0        *core.Signal[float64]
	lastV0        *core.Signal[float64]
	playTime      *core.Signal[float64]
	playing       *core.Signal[bool]
	statusMsg     *core.Signal[string]
	statusErr     *core.Signal[bool]
	copied        *core.Signal[bool]
	puckX         *core.AnimatedValue
	puckY         *core.AnimatedValue
	puckScale     *core.AnimatedValue
	animRun       *core.AnimationRun
	stopPlay      func()
	lastLoadedKey string
	copyTimer     func() bool
}

// motionLabPane builds the interactive Gesture & Motion Physics Sandbox for the
// open project's motion.yaml (or GestureGuide presets when absent).
func motionLabPane(cx *core.Scope, e *Editor) core.Node {
	colors := ui.ColorsOf(cx)
	st := newMotionLabState(cx, e)
	cx.Cleanup(st.stopAnimations)

	cx.Effect(func() {
		ld := st.loaded.Get()
		key := fmt.Sprintf("%t|%s|%s|%s", ld.exists, ld.rel, ld.broken, ld.raw)
		if key == st.lastLoadedKey {
			return
		}
		wasInitial := st.lastLoadedKey == ""
		wasDirty := !wasInitial && st.isDirtyUntracked()
		st.lastLoadedKey = key
		if ld.broken != "" {
			return
		}
		if wasDirty {
			return
		}
		next := motionLabClone(ld.motion)
		st.baseline.Set(motionLabFormatSafe(next))
		st.draft.Set(next)
		st.syncSelection(next)
	})

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		ld := st.loaded.Get()
		if ld.broken != "" {
			tr := locales.For(cx)
			return problemPane(cx, e, func() string {
				return tr.MotionBrokenTitle(ld.rel, ld.broken)
			}, e.a.ask(), func() string {
				return tr.MotionFixPrompt(ld.rel, ld.broken)
			}, "motion-broken")
		}
		return ui.ScrollView{
			TestID: "motion-lab",
			Style:  ui.FillRest,
			ContentStyle: core.Style{
				Padding:  core.Symmetric(20, 28),
				Gap:      18,
				MaxWidth: core.Pt(1140),
			},
			Children: []core.Node{
				motionLabHeader(cx, st),
				core.Show{
					When: func() bool { return !st.loaded.Get().exists },
					Then: func(cx *core.Scope) core.Node { return motionLabMissingBanner(cx, st) },
				},
				core.View{
					Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 16, AlignItems: core.AlignStretch},
					Children: []core.Node{
						core.View{
							Style:    core.Style{FlexGrow: 1.2, FlexBasis: core.Pt(420), MinWidth: core.Pt(340), Gap: 12},
							Children: []core.Node{motionLabSandboxCard(cx, st), motionLabMetricsRow(cx, st), motionLabCurveCard(cx, st)},
						},
						core.View{
							Style:    core.Style{FlexGrow: 1, FlexBasis: core.Pt(360), MinWidth: core.Pt(320), Gap: 12},
							Children: []core.Node{motionLabTunerCard(cx, st)},
						},
					},
				},
				motionLabExportCard(cx, st),
			},
		}
	})
	return core.View{Style: ui.FillRest, Children: []core.Node{backdrop(e, colors.Background), body}}
}

func newMotionLabState(cx *core.Scope, e *Editor) *motionLabState {
	reload := core.NewSignal(cx, 0)
	loaded := core.NewMemoFunc(cx, func() motionLabLoaded {
		reload.Get()
		e.assets.Get()
		dir := e.folder.Get()
		proj := e.project.Get()
		return motionLabLoadProject(e, dir, proj)
	}, func(a, b motionLabLoaded) bool {
		return a.exists == b.exists && a.rel == b.rel && a.broken == b.broken && a.raw == b.raw
	})
	initial := motionLabClone(loaded.GetUntracked().motion)
	st := &motionLabState{
		e:             e,
		reload:        reload,
		loaded:        loaded,
		draft:         core.NewSignal(cx, initial),
		baseline:      core.NewSignal(cx, motionLabFormatSafe(initial)),
		cat:           core.NewSignal(cx, "springs"),
		activeSpring:  core.NewSignal(cx, motionLabFirstKey(initial.Springs, motionLabPresetOrder)),
		activeDecay:   core.NewSignal(cx, motionLabFirstKey(initial.Decays, []string{"default"})),
		activeBand:    core.NewSignal(cx, motionLabFirstKey(initial.RubberBands, []string{"default"})),
		activeGesture: core.NewSignal(cx, motionLabFirstKey(initial.Gestures, nil)),
		exportTab:     core.NewSignal(cx, "nsgo"),
		newName:       core.NewSignal(cx, ""),
		reduced:       core.NewSignal(cx, false),
		dragging:      core.NewSignal(cx, false),
		dispX:         core.NewSignal(cx, 0.0),
		dispY:         core.NewSignal(cx, 0.0),
		velX:          core.NewSignal(cx, 0.0),
		velY:          core.NewSignal(cx, 0.0),
		lastX0:        core.NewSignal(cx, motionLabPulseDist),
		lastV0:        core.NewSignal(cx, 0.0),
		playTime:      core.NewSignal(cx, motionLabSimDuration),
		playing:       core.NewSignal(cx, false),
		statusMsg:     core.NewSignal(cx, ""),
		statusErr:     core.NewSignal(cx, false),
		copied:        core.NewSignal(cx, false),
		puckX:         core.NewAnimatedValue(cx, 0),
		puckY:         core.NewAnimatedValue(cx, 0),
		puckScale:     core.NewAnimatedValue(cx, 1),
	}
	return st
}

func (st *motionLabState) stopAnimations() {
	if st.animRun != nil {
		st.animRun.Stop()
		st.animRun = nil
	}
	if st.stopPlay != nil {
		st.stopPlay()
		st.stopPlay = nil
	}
	if st.copyTimer != nil {
		st.copyTimer()
		st.copyTimer = nil
	}
}

func (st *motionLabState) isDirty() bool {
	return motionLabFormatSafe(st.draft.Get()) != st.baseline.Get()
}

func (st *motionLabState) isDirtyUntracked() bool {
	return motionLabFormatSafe(st.draft.GetUntracked()) != st.baseline.GetUntracked()
}

func (st *motionLabState) syncSelection(m *flowfile.Motion) {
	if name := st.activeSpring.GetUntracked(); name == "" || !motionLabHasKey(m.Springs, name) {
		st.activeSpring.Set(motionLabFirstKey(m.Springs, motionLabPresetOrder))
	}
	if name := st.activeDecay.GetUntracked(); name == "" || !motionLabHasKey(m.Decays, name) {
		st.activeDecay.Set(motionLabFirstKey(m.Decays, []string{"default"}))
	}
	if name := st.activeBand.GetUntracked(); name == "" || !motionLabHasKey(m.RubberBands, name) {
		st.activeBand.Set(motionLabFirstKey(m.RubberBands, []string{"default"}))
	}
	if name := st.activeGesture.GetUntracked(); name == "" || !motionLabHasKey(m.Gestures, name) {
		st.activeGesture.Set(motionLabFirstKey(m.Gestures, nil))
	}
}

func (st *motionLabState) updateDraft(fn func(*flowfile.Motion)) {
	next := motionLabClone(st.draft.GetUntracked())
	motionLabEnsureMaps(next)
	fn(next)
	st.draft.Set(next)
	st.statusMsg.Set("")
	st.statusErr.Set(false)
}

func (st *motionLabState) currentSpring() flowfile.SpringSpec {
	m := st.draft.Get()
	name := st.activeSpring.Get()
	if s, ok := m.Springs[name]; ok {
		return s
	}
	if k := motionLabFirstKey(m.Springs, motionLabPresetOrder); k != "" {
		return m.Springs[k]
	}
	return motionLabPresets[0].spec
}

func (st *motionLabState) currentBand() flowfile.RubberBandSpec {
	m := st.draft.Get()
	name := st.activeBand.Get()
	if b, ok := m.RubberBands[name]; ok {
		return b
	}
	if k := motionLabFirstKey(m.RubberBands, []string{"default"}); k != "" {
		return m.RubberBands[k]
	}
	return flowfile.RubberBandSpec{Coefficient: 0.55, Range: 200, VelocityScale: 0.2}
}

func (st *motionLabState) currentDecay() flowfile.DecaySpec {
	m := st.draft.Get()
	name := st.activeDecay.Get()
	if d, ok := m.Decays[name]; ok {
		return d
	}
	if k := motionLabFirstKey(m.Decays, []string{"default"}); k != "" {
		return m.Decays[k]
	}
	return flowfile.DecaySpec{Deceleration: 0.998}
}

func (st *motionLabState) launchSpring(cx *core.Scope, x0, y0, vx0, vy0 float64) {
	st.stopAnimations()
	st.dragging.Set(false)
	st.lastX0.Set(x0)
	st.lastV0.Set(vx0)

	if st.reduced.GetUntracked() {
		st.puckX.Set(0)
		st.puckY.Set(0)
		st.puckScale.Set(1)
		st.dispX.Set(0)
		st.dispY.Set(0)
		st.velX.Set(0)
		st.velY.Set(0)
		st.playTime.Set(motionLabSimDuration)
		st.playing.Set(false)
		return
	}

	k, b, mass, _ := st.currentSpring().Resolved()
	if k <= 0 {
		k = 200
	}
	if mass <= 0 {
		mass = 1
	}
	st.puckX.Set(x0)
	st.puckY.Set(y0)
	st.puckScale.Set(1.04)
	st.animRun = cx.StartAnimation(core.Parallel(
		core.Spring(st.puckX, 0, core.SpringConfig{Stiffness: k, Damping: b, Mass: mass, Velocity: vx0}),
		core.Spring(st.puckY, 0, core.SpringConfig{Stiffness: k, Damping: b, Mass: mass, Velocity: vy0}),
		core.Spring(st.puckScale, 1, core.SpringConfig{Stiffness: 320, Damping: 26, Mass: 1}),
	), nil)

	simX := motionLabSimulateSpring(x0, vx0, 0, st.currentSpring(), motionLabSimDuration)
	simY := motionLabSimulateSpring(y0, vy0, 0, st.currentSpring(), motionLabSimDuration)
	st.dispX.Set(x0)
	st.dispY.Set(y0)
	st.velX.Set(vx0)
	st.velY.Set(vy0)
	st.playTime.Set(0)
	st.playing.Set(true)

	linear := core.Curve{X1: 0, Y1: 0, X2: 1, Y2: 1}
	st.stopPlay = cx.Animate(time.Duration(motionLabSimDuration*float64(time.Second)), linear, func(p float64) {
		t := p * motionLabSimDuration
		sx := motionLabSampleAt(simX.samples, t)
		sy := motionLabSampleAt(simY.samples, t)
		st.playTime.Set(t)
		st.dispX.Set(sx.x)
		st.dispY.Set(sy.x)
		st.velX.Set(sx.v)
		st.velY.Set(sy.v)
		if p >= 1 {
			st.playing.Set(false)
			st.dispX.Set(0)
			st.dispY.Set(0)
			st.velX.Set(0)
			st.velY.Set(0)
			st.stopPlay = nil
		}
	})
}

func (st *motionLabState) resetPuck() {
	st.stopAnimations()
	st.dragging.Set(false)
	st.puckX.Set(0)
	st.puckY.Set(0)
	st.puckScale.Set(1)
	st.dispX.Set(0)
	st.dispY.Set(0)
	st.velX.Set(0)
	st.velY.Set(0)
	st.playTime.Set(motionLabSimDuration)
	st.playing.Set(false)
}

func (st *motionLabState) save(createOnly bool) {
	if st.e.locked() {
		return
	}
	tr := locales.For(st.e.cx)
	if st.e.folder.GetUntracked() == "" {
		st.statusMsg.Set(tr.MotionNoFolderErr())
		st.statusErr.Set(true)
		return
	}
	target := st.draft.GetUntracked()
	if createOnly {
		target = flowfile.DefaultMotionPresets()
	}
	data, err := target.Format()
	if err != nil {
		st.statusMsg.Set(err.Error())
		st.statusErr.Set(true)
		return
	}
	if _, err := flowfile.ParseMotion(data); err != nil {
		st.statusMsg.Set(err.Error())
		st.statusErr.Set(true)
		return
	}
	_, _, err = st.e.writeAssetAsked(flowfile.MotionFile, data, false)
	if err != nil {
		st.statusMsg.Set(err.Error())
		st.statusErr.Set(true)
		return
	}
	formatted := string(data)
	cloned := motionLabClone(target)
	st.baseline.Set(formatted)
	st.draft.Set(cloned)
	st.syncSelection(cloned)
	if createOnly {
		st.statusMsg.Set(tr.MotionCreatedStatus())
	} else {
		st.statusMsg.Set(tr.MotionSavedStatus())
	}
	st.statusErr.Set(false)
	st.reload.Update(func(n int) int { return n + 1 })
}

func (st *motionLabState) revert() {
	ld := st.loaded.GetUntracked()
	next := motionLabClone(ld.motion)
	st.baseline.Set(motionLabFormatSafe(next))
	st.draft.Set(next)
	st.syncSelection(next)
	st.statusMsg.Set("")
	st.statusErr.Set(false)
}

func (st *motionLabState) applyPreset(cx *core.Scope, p motionLabPreset) {
	st.cat.Set("springs")
	st.updateDraft(func(m *flowfile.Motion) {
		targetName := st.activeSpring.GetUntracked()
		if targetName == "" {
			targetName = p.name
		}
		m.Springs[targetName] = p.spec
		st.activeSpring.Set(targetName)
	})
	st.launchSpring(cx, motionLabPulseDist, 0, 0, 0)
}

func motionLabHeader(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 12},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Wrap: core.Wrap},
				Children: []core.Node{
					core.Text{Content: tr.MotionLab(), Style: ui.TypeHeading, StyleFunc: ui.Colored(colors.Text)},
					ui.Badge{
						TestID: "motion-file-badge",
						TextFunc: func() string {
							ld := st.loaded.Get()
							if ld.exists && ld.rel != "" {
								return ld.rel
							}
							return tr.MotionBadgePresets()
						},
						VariantFunc: func() ui.BadgeVariant {
							if st.loaded.Get().exists {
								return ui.BadgeSuccess
							}
							return ui.BadgeNeutral
						},
					},
					core.Show{
						When: st.isDirty,
						Then: func(*core.Scope) core.Node {
							return ui.Badge{Text: tr.MotionBadgeUnsaved(), Variant: ui.BadgeWarn, TestID: "motion-unsaved-badge"}
						},
					},
					core.Show{
						When: func() bool { return st.statusMsg.Get() != "" },
						Then: func(*core.Scope) core.Node {
							return core.Text{
								ContentFunc: st.statusMsg.Get,
								Style:       ui.TypeCaption,
								StyleFunc: func() core.Style {
									if st.statusErr.Get() {
										return core.Style{Color: colors.Danger()}
									}
									return core.Style{Color: colors.Up()}
								},
							}
						},
					},
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Wrap: core.Wrap},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							ui.Switch{
								TestID:   "motion-reduced-toggle",
								Size:     ui.SizeSmall,
								Label:    tr.MotionReducedMotion(),
								Checked:  st.reduced.Get,
								OnChange: func(on bool) { st.reduced.Set(on) },
							},
							core.Text{Content: tr.MotionReducedMotion(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
						},
					},
					core.Show{
						When: st.isDirty,
						Then: func(*core.Scope) core.Node {
							return ui.Button{
								TestID:  "motion-revert",
								Text:    tr.MotionRevert(),
								Variant: ui.ButtonSecondary,
								Size:    ui.SizeSmall,
								Icon:    lucide.Undo2,
								OnPress: st.revert,
							}
						},
					},
					ui.Button{
						TestID:  "motion-save",
						Text:    tr.Save(),
						Variant: ui.ButtonPrimary,
						Size:    ui.SizeSmall,
						Icon:    lucide.Save,
						Disabled: func() bool {
							return st.e.locked() || (st.loaded.Get().exists && !st.isDirty())
						},
						OnPress: func() { st.save(false) },
					},
				},
			},
		},
	}
}

func motionLabMissingBanner(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "motion-missing-banner",
		Style: core.Style{
			Direction:      core.Row,
			Wrap:           core.Wrap,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween,
			Gap:            12,
			Padding:        core.Symmetric(12, 16),
			CornerRadius:   ui.RadiusInset,
			BorderWidth:    1,
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Inset(), BorderColor: colors.Border()}
		},
		Children: []core.Node{
			core.Text{
				Content:   tr.MotionMissingBanner(),
				Style:     ui.TypeCaption.Merge(core.Style{FlexGrow: 1, FlexBasis: core.Pt(260), FlexShrink: core.Shrink(1)}),
				StyleFunc: ui.Colored(colors.Muted),
			},
			ui.Button{
				TestID:   "motion-create",
				Text:     tr.MotionCreateFile(),
				Variant:  ui.ButtonTinted,
				Size:     ui.SizeSmall,
				Icon:     lucide.Plus,
				Disabled: func() bool { return st.e.locked() },
				OnPress:  func() { st.save(true) },
			},
		},
	}
}

func motionLabSandboxCard(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	arena := core.View{
		TestID: "motion-arena",
		Style: core.Style{
			Height:         core.Pt(motionLabArenaH),
			CornerRadius:   ui.RadiusInset,
			BorderWidth:    1,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Overflow:       core.Hidden,
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Inset(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Canvas{
				TestID: "motion-anchor-canvas",
				Style:  core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				Draw: func(d *core.Drawing, size core.Size) {
					motionLabDrawArena(d, size, colors, st.dispX.Get(), st.dispY.Get(), st.dragging.Get())
				},
			},
			core.View{
				TestID:        "motion-puck",
				PanActivation: core.PanActivation{ActiveOffsetX: 2, ActiveOffsetY: 2},
				OnPan: func(ev core.PanEvent) {
					switch ev.Phase {
					case core.GestureBegan:
						st.stopAnimations()
						st.dragging.Set(true)
						st.puckScale.Set(1.04)
					case core.GestureChanged:
						band := st.currentBand()
						rx := motionLabRubberBand(float64(ev.Translation.X), motionLabBoundX, band)
						ry := motionLabRubberBand(float64(ev.Translation.Y), motionLabBoundY, band)
						st.puckX.Set(rx)
						st.puckY.Set(ry)
						st.dispX.Set(rx)
						st.dispY.Set(ry)
						st.velX.Set(float64(ev.Velocity.X))
						st.velY.Set(float64(ev.Velocity.Y))
					case core.GestureEnded, core.GestureCancelled:
						band := st.currentBand()
						_, _, velScale := band.Resolved()
						rx := motionLabRubberBand(float64(ev.Translation.X), motionLabBoundX, band)
						ry := motionLabRubberBand(float64(ev.Translation.Y), motionLabBoundY, band)
						vx := float64(ev.Velocity.X)
						vy := float64(ev.Velocity.Y)
						if math.Abs(float64(ev.Translation.X)) > motionLabBoundX {
							vx *= velScale
						}
						if math.Abs(float64(ev.Translation.Y)) > motionLabBoundY {
							vy *= velScale
						}
						st.launchSpring(cx, rx, ry, vx, vy)
					}
				},
				Style: core.Style{
					Width:          core.Pt(motionLabPuckW),
					Height:         core.Pt(motionLabPuckH),
					CornerRadius:   12,
					BorderWidth:    1,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
					Gap:            2,
					Animated:       &core.AnimatedStyle{TranslateX: st.puckX, TranslateY: st.puckY, Scale: st.puckScale},
				},
				StyleFunc: func() core.Style {
					cur := core.CursorGrab
					border := colors.Accent().Faded(0.55)
					if st.dragging.Get() {
						cur = core.CursorGrabbing
						border = colors.Accent()
					}
					return core.Style{
						Background:  colors.Surface(),
						BorderColor: border,
						Cursor:      cur,
						Shadows:     []core.BoxShadow{ui.Shadow(0, 4, 14, 0, ui.Black(0.14))},
					}
				},
				Children: []core.Node{
					core.Text{
						Content:   tr.MotionPuckLabel(),
						MaxLines:  1,
						Style:     ui.TypeLabel,
						StyleFunc: ui.Colored(colors.Text),
					},
					core.Text{
						MaxLines:  1,
						Style:     ui.TypeCode.Merge(core.Style{FontSize: 10, LineHeight: 13, FontVariant: core.FontTabularNums}),
						StyleFunc: ui.Colored(colors.Muted),
						ContentFunc: func() string {
							return fmt.Sprintf("x:%.0f  v:%.0f", st.dispX.Get(), st.velX.Get())
						},
					},
				},
			},
		},
	}

	presetButtons := make([]core.Node, 0, len(motionLabPresets))
	for _, p := range motionLabPresets {
		preset := p
		presetButtons = append(presetButtons, ui.Button{
			TestID:  "motion-preset-" + preset.name,
			Text:    preset.name,
			Size:    ui.SizeSmall,
			Variant: ui.ButtonGhost,
			OnPress: func() { st.applyPreset(cx, preset) },
		})
	}

	controls := core.View{
		Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Wrap: core.Wrap},
				Children: []core.Node{
					ui.Button{
						TestID:  "motion-pulse",
						Text:    tr.MotionPulse(),
						Variant: ui.ButtonPrimary,
						Size:    ui.SizeSmall,
						Icon:    lucide.Zap,
						OnPress: func() { st.launchSpring(cx, motionLabPulseDist, 0, 0, 0) },
					},
					ui.Button{
						TestID:  "motion-flick",
						Text:    tr.MotionFlick(),
						Variant: ui.ButtonSecondary,
						Size:    ui.SizeSmall,
						Icon:    lucide.Play,
						OnPress: func() { st.launchSpring(cx, motionLabPulseDist*0.6, 0, motionLabFlickVel, 0) },
					},
					ui.Button{
						TestID:  "motion-reset",
						Text:    tr.MotionReset(),
						Variant: ui.ButtonGhost,
						Size:    ui.SizeSmall,
						Icon:    lucide.RotateCcw,
						OnPress: st.resetPuck,
					},
				},
			},
			core.View{
				Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 2, Wrap: core.Wrap},
				Children: presetButtons,
			},
		},
	}

	return motionLabCard(cx,
		core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8, Wrap: core.Wrap},
			Children: []core.Node{
				core.Text{Content: tr.MotionSandboxTitle(), Style: ui.TypeTitle, StyleFunc: ui.Colored(colors.Text)},
				core.Text{Content: tr.MotionDragHint(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
			},
		},
		arena,
		controls,
	)
}

func motionLabMetricsRow(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	sim := core.NewMemoFunc(cx, func() motionLabSimResult {
		return motionLabSimulateSpring(st.lastX0.Get(), st.lastV0.Get(), 0, st.currentSpring(), motionLabSimDuration)
	}, motionLabSameSim)
	tile := func(label, testID string, value func() string, accent bool) core.Node {
		return core.View{
			TestID: testID,
			Style: core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pt(96),
				MinWidth:     core.Pt(88),
				Padding:      core.Symmetric(8, 10),
				CornerRadius: ui.RadiusInset,
				BorderWidth:  1,
				Gap:          2,
			},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors.Surface(), BorderColor: colors.Border()}
			},
			Children: []core.Node{
				core.Text{Content: label, MaxLines: 1, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				core.Text{
					ContentFunc: value,
					MaxLines:    1,
					Style:       ui.TypeCode.Merge(core.Style{FontWeight: ui.Semibold, FontVariant: core.FontTabularNums}),
					StyleFunc: func() core.Style {
						if accent {
							return core.Style{Color: colors.Accent()}
						}
						return core.Style{Color: colors.Text()}
					},
				},
			},
		}
	}
	return core.View{
		Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8},
		Children: []core.Node{
			tile(tr.MotionMetricOvershoot(), "motion-metric-overshoot", func() string {
				if st.reduced.Get() {
					return "0.0%"
				}
				return fmt.Sprintf("%.1f%%", sim.Get().overshootPct)
			}, true),
			tile(tr.MotionMetricSettling(), "motion-metric-settling", func() string {
				if st.reduced.Get() {
					return "0 ms"
				}
				r := sim.Get()
				if !r.settled {
					return fmt.Sprintf(">%.0f ms", motionLabSimDuration*1000)
				}
				return fmt.Sprintf("%.0f ms", r.settledMs)
			}, false),
			tile(tr.MotionMetricCritical(), "motion-metric-critical", func() string {
				return fmt.Sprintf("%.2f", sim.Get().critical)
			}, false),
			tile(tr.MotionMetricRatio(), "motion-metric-ratio", func() string {
				r := sim.Get().ratio
				return fmt.Sprintf("%.2f (%s)", r, motionLabRegimeLabel(r, tr))
			}, false),
		},
	}
}

func motionLabSameSim(a, b motionLabSimResult) bool {
	return a.overshootPct == b.overshootPct &&
		a.settledMs == b.settledMs &&
		a.settled == b.settled &&
		a.critical == b.critical &&
		a.ratio == b.ratio &&
		a.maxAbsX == b.maxAbsX &&
		a.maxAbsV == b.maxAbsV &&
		slices.Equal(a.samples, b.samples)
}

func motionLabCurveCard(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	sim := core.NewMemoFunc(cx, func() motionLabSimResult {
		return motionLabSimulateSpring(st.lastX0.Get(), st.lastV0.Get(), 0, st.currentSpring(), motionLabSimDuration)
	}, motionLabSameSim)
	legendDot := func(label string, col func() core.Color) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4}, StyleFunc: ui.Filled(col)},
				core.Text{Content: label, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
			},
		}
	}
	header := core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8, Wrap: core.Wrap},
		Children: []core.Node{
			core.Text{
				Style:     ui.TypeLabel,
				StyleFunc: ui.Colored(colors.Text),
				ContentFunc: func() string {
					switch st.cat.Get() {
					case "decays":
						return tr.MotionCurveDecayTitle()
					case "bands":
						return tr.MotionCurveBandTitle()
					default:
						return tr.MotionCurveTitle()
					}
				},
			},
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
				Children: []core.Node{
					core.Show{
						When: func() bool { return st.cat.Get() == "decays" },
						Then: func(*core.Scope) core.Node {
							return core.Text{
								Style:     ui.TypeCode.Merge(core.Style{FontSize: 11, FontVariant: core.FontTabularNums}),
								StyleFunc: ui.Colored(colors.Accent),
								ContentFunc: func() string {
									decel := st.currentDecay().Resolved()
									dist := core.ProjectDecay(0, core.DecayConfig{Velocity: motionLabDecayVel, Deceleration: decel})
									return tr.MotionDecayProjLabel(fmt.Sprintf("%.0f", dist))
								},
							}
						},
						Else: func(*core.Scope) core.Node {
							return core.Show{
								When: func() bool { return st.cat.Get() != "bands" },
								Then: func(*core.Scope) core.Node {
									return core.View{
										Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10},
										Children: []core.Node{
											legendDot(tr.MotionLegendPos(), colors.Accent),
											legendDot(tr.MotionLegendVel(), colors.Info),
											legendDot(tr.MotionLegendSettle(), colors.Up),
										},
									}
								},
							}
						},
					},
				},
			},
		},
	}

	canvas := core.Canvas{
		TestID: "motion-curve-canvas",
		Style:  core.Style{Width: core.Pct(100), Height: core.Pt(motionLabCurveH)},
		Draw: func(d *core.Drawing, size core.Size) {
			switch st.cat.Get() {
			case "decays":
				motionLabDrawDecayPlot(d, size, colors, st.currentDecay())
			case "bands":
				motionLabDrawBandPlot(d, size, colors, st.currentBand())
			default:
				motionLabDrawSpringPlot(d, size, colors, sim.Get(), st.playTime.Get(), st.reduced.Get(), tr)
			}
		},
	}
	return motionLabCard(cx, header, canvas)
}

func motionLabTunerCard(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	tabs := ui.Tabs[string]{
		TestID:  "motion-category-tabs",
		Variant: ui.TabsSegmented,
		Size:    ui.SizeSmall,
		Equal:   true,
		Label:   tr.MotionTunerTitle(),
		Value:   st.cat.Get,
		OnChange: func(v string) {
			st.cat.Set(v)
			st.newName.Set("")
		},
		Options: []ui.Option[string]{
			{Value: "springs", Label: tr.MotionCatSprings(), TestID: "motion-cat-springs"},
			{Value: "decays", Label: tr.MotionCatDecays(), TestID: "motion-cat-decays"},
			{Value: "bands", Label: tr.MotionCatBands(), TestID: "motion-cat-bands"},
			{Value: "gestures", Label: tr.MotionCatGestures(), TestID: "motion-cat-gestures"},
		},
	}

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		cat := st.cat.Get()
		switch cat {
		case "decays":
			return motionLabDecayTuner(cx, st)
		case "bands":
			return motionLabBandTuner(cx, st)
		case "gestures":
			return motionLabGestureTuner(cx, st)
		default:
			return motionLabSpringTuner(cx, st)
		}
	})

	return motionLabCard(cx,
		core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
			Children: []core.Node{
				core.Text{Content: tr.MotionTunerTitle(), Style: ui.TypeTitle, StyleFunc: ui.Colored(colors.Text)},
			},
		},
		tabs,
		motionLabTokenBar(cx, st),
		body,
	)
}

func motionLabTokenBar(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	keysFor := func(cat string, m *flowfile.Motion) []string {
		switch cat {
		case "decays":
			return motionLabSortedKeys(m.Decays)
		case "bands":
			return motionLabSortedKeys(m.RubberBands)
		case "gestures":
			return motionLabSortedKeys(m.Gestures)
		default:
			return motionLabSortedKeys(m.Springs)
		}
	}
	activeFor := func(cat string) *core.Signal[string] {
		switch cat {
		case "decays":
			return st.activeDecay
		case "bands":
			return st.activeBand
		case "gestures":
			return st.activeGesture
		default:
			return st.activeSpring
		}
	}
	addToken := func() {
		name := strings.TrimSpace(st.newName.GetUntracked())
		if name == "" {
			st.statusMsg.Set(tr.MotionNameEmptyErr())
			st.statusErr.Set(true)
			return
		}
		cat := st.cat.GetUntracked()
		m := st.draft.GetUntracked()
		var exists bool
		switch cat {
		case "decays":
			exists = motionLabHasKey(m.Decays, name)
		case "bands":
			exists = motionLabHasKey(m.RubberBands, name)
		case "gestures":
			exists = motionLabHasKey(m.Gestures, name)
		default:
			exists = motionLabHasKey(m.Springs, name)
		}
		if exists {
			st.statusMsg.Set(tr.MotionNameExistsErr(name))
			st.statusErr.Set(true)
			return
		}
		st.updateDraft(func(next *flowfile.Motion) {
			switch cat {
			case "decays":
				next.Decays[name] = flowfile.DecaySpec{Deceleration: 0.998}
			case "bands":
				next.RubberBands[name] = flowfile.RubberBandSpec{Coefficient: 0.55, Range: 200, VelocityScale: 0.2}
			case "gestures":
				next.Gestures[name] = flowfile.GestureSpec{
					TouchSlop:        8,
					VelocityWindowMs: 100,
					HoldMs:           500,
					DoubleTouchMs:    300,
					SwipeThreshold:   48,
					SwipeVelocity:    600,
					AxisLock:         "single",
					Arbitration:      "exclusive",
				}
			default:
				next.Springs[name] = flowfile.SpringSpec{Stiffness: 200, Damping: 28, Mass: 1}
			}
		})
		activeFor(cat).Set(name)
		st.newName.Set("")
	}
	deleteToken := func() {
		cat := st.cat.GetUntracked()
		sig := activeFor(cat)
		name := sig.GetUntracked()
		if name == "" {
			return
		}
		st.updateDraft(func(next *flowfile.Motion) {
			switch cat {
			case "decays":
				delete(next.Decays, name)
				sig.Set(motionLabFirstKey(next.Decays, []string{"default"}))
			case "bands":
				delete(next.RubberBands, name)
				sig.Set(motionLabFirstKey(next.RubberBands, []string{"default"}))
			case "gestures":
				delete(next.Gestures, name)
				sig.Set(motionLabFirstKey(next.Gestures, nil))
			default:
				delete(next.Springs, name)
				sig.Set(motionLabFirstKey(next.Springs, motionLabPresetOrder))
			}
		})
	}

	chips := core.Dynamic(func(cx *core.Scope) core.Node {
		cat := st.cat.Get()
		keys := keysFor(cat, st.draft.Get())
		sig := activeFor(cat)
		if len(keys) == 0 {
			return core.Text{Content: tr.MotionNoTokens(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}
		}
		nodes := make([]core.Node, 0, len(keys))
		for _, k := range keys {
			name := k
			nodes = append(nodes, core.View{
				TestID: "motion-token-" + cat + "-" + name,
				OnPress: func(core.PressEvent) {
					sig.Set(name)
				},
				Style: core.Style{
					Padding:      core.Symmetric(4, 9),
					CornerRadius: 6,
					BorderWidth:  1,
					Cursor:       core.CursorPointer,
				},
				StyleFunc: func() core.Style {
					if sig.Get() == name {
						return core.Style{Background: colors.Accent().Faded(0.84), BorderColor: colors.Accent().Faded(0.4)}
					}
					return core.Style{Background: colors.Inset(), BorderColor: colors.Line()}
				},
				Children: []core.Node{
					core.Text{
						Content: name,
						Style:   ui.TypeCode.Merge(core.Style{FontSize: 11, LineHeight: 15}),
						StyleFunc: func() core.Style {
							if sig.Get() == name {
								return core.Style{Color: colors.Accent()}
							}
							return core.Style{Color: colors.Text()}
						},
					},
				},
			})
		}
		return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: nodes}
	})

	addRow := core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
		Children: []core.Node{
			ui.Input{
				TestID:      "motion-new-token-name",
				Value:       st.newName.Get,
				OnChange:    st.newName.Set,
				OnSubmit:    func(string) { addToken() },
				Placeholder: tr.MotionAddPlaceholder(),
				Label:       tr.MotionAddPlaceholder(),
				Style:       core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12},
			},
			ui.Button{
				TestID:  "motion-add-token",
				Text:    tr.MotionAdd(),
				Variant: ui.ButtonSecondary,
				Size:    ui.SizeSmall,
				Icon:    lucide.Plus,
				OnPress: addToken,
			},
			ui.Button{
				TestID:  "motion-delete-token",
				Label:   tr.Delete(),
				Variant: ui.ButtonDanger,
				Size:    ui.SizeSmall,
				Icon:    lucide.Trash,
				Disabled: func() bool {
					return activeFor(st.cat.Get()).Get() == ""
				},
				OnPress: deleteToken,
			},
		},
	}

	return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{chips, addRow}}
}

func motionLabSpringTuner(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	name := st.activeSpring.Get()
	if name == "" {
		return core.Text{Content: tr.MotionNoTokens(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}
	}
	updateSpring := func(fn func(k, b, m float64) (float64, float64, float64)) {
		st.updateDraft(func(m *flowfile.Motion) {
			cur := m.Springs[name]
			k, b, mass, _ := cur.Resolved()
			if k <= 0 {
				k = 200
			}
			if mass <= 0 {
				mass = 1
			}
			nk, nb, nm := fn(k, b, mass)
			m.Springs[name] = flowfile.SpringSpec{
				Stiffness: math.Round(nk*100) / 100,
				Damping:   math.Round(nb*100) / 100,
				Mass:      math.Round(nm*100) / 100,
			}
		})
	}
	return core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			motionLabSliderRow(cx, tr.MotionFieldStiffness(), "motion-k", 10, 800, 1,
				func() float64 { k, _, _, _ := st.currentSpring().Resolved(); return k },
				func(v float64) { updateSpring(func(_, b, m float64) (float64, float64, float64) { return v, b, m }) }),
			motionLabSliderRow(cx, tr.MotionFieldDamping(), "motion-b", 0, 120, 0.5,
				func() float64 { _, b, _, _ := st.currentSpring().Resolved(); return b },
				func(v float64) { updateSpring(func(k, _, m float64) (float64, float64, float64) { return k, v, m }) }),
			motionLabSliderRow(cx, tr.MotionFieldMass(), "motion-m", 0.2, 10, 0.1,
				func() float64 { _, _, m, _ := st.currentSpring().Resolved(); return m },
				func(v float64) { updateSpring(func(k, b, _ float64) (float64, float64, float64) { return k, b, v }) }),
			core.View{
				Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Edges{Top: 4}},
				Children: func() []core.Node {
					row := []core.Node{
						core.Text{Content: tr.MotionPresetsLabel(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
					}
					for _, p := range motionLabPresets {
						preset := p
						row = append(row, ui.Button{
							TestID:  "motion-tuner-preset-" + preset.name,
							Text:    preset.name,
							Variant: ui.ButtonOutline,
							Size:    ui.SizeSmall,
							OnPress: func() { st.applyPreset(cx, preset) },
						})
					}
					return row
				}(),
			},
		},
	}
}

func motionLabDecayTuner(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	name := st.activeDecay.Get()
	if name == "" {
		return core.Text{Content: tr.MotionNoTokens(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}
	}
	updateDecay := func(fn func(*flowfile.DecaySpec)) {
		st.updateDraft(func(m *flowfile.Motion) {
			d := m.Decays[name]
			fn(&d)
			m.Decays[name] = d
		})
	}
	return core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			motionLabSliderRow(cx, tr.MotionFieldDecel(), "motion-decel", 0.900, 0.9999, 0.0005,
				func() float64 { return st.currentDecay().Resolved() },
				func(v float64) {
					updateDecay(func(d *flowfile.DecaySpec) { d.Deceleration = math.Min(0.9999, math.Max(0.900, v)) })
				}),
			motionLabSliderRow(cx, tr.MotionFieldBounce(), "motion-bounce", 0, 1, 0.05,
				func() float64 { return st.currentDecay().Bounce },
				func(v float64) { updateDecay(func(d *flowfile.DecaySpec) { d.Bounce = math.Round(v*100) / 100 }) }),
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
				Children: []core.Node{
					core.Text{Content: tr.MotionFieldClamp(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
					ui.Switch{
						TestID:   "motion-decay-clamp",
						Size:     ui.SizeSmall,
						Label:    tr.MotionFieldClamp(),
						Checked:  func() bool { return st.currentDecay().Clamp },
						OnChange: func(on bool) { updateDecay(func(d *flowfile.DecaySpec) { d.Clamp = on }) },
					},
				},
			},
		},
	}
}

func motionLabBandTuner(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	name := st.activeBand.Get()
	if name == "" {
		return core.Text{Content: tr.MotionNoTokens(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}
	}
	updateBand := func(fn func(*flowfile.RubberBandSpec)) {
		st.updateDraft(func(m *flowfile.Motion) {
			b := m.RubberBands[name]
			fn(&b)
			m.RubberBands[name] = b
		})
	}
	return core.View{
		Style: core.Style{Gap: 10},
		Children: []core.Node{
			motionLabSliderRow(cx, tr.MotionFieldCoeff(), "motion-coeff", 0.1, 1.5, 0.05,
				func() float64 { c, _, _ := st.currentBand().Resolved(); return c },
				func(v float64) {
					updateBand(func(b *flowfile.RubberBandSpec) { b.Coefficient = math.Round(v*100) / 100 })
				}),
			motionLabSliderRow(cx, tr.MotionFieldRange(), "motion-range", 40, 600, 10,
				func() float64 { _, r, _ := st.currentBand().Resolved(); return r },
				func(v float64) { updateBand(func(b *flowfile.RubberBandSpec) { b.Range = math.Round(v) }) }),
			motionLabSliderRow(cx, tr.MotionFieldVelScale(), "motion-velscale", 0, 1, 0.05,
				func() float64 { _, _, vs := st.currentBand().Resolved(); return vs },
				func(v float64) {
					updateBand(func(b *flowfile.RubberBandSpec) { b.VelocityScale = math.Round(v*100) / 100 })
				}),
		},
	}
}

func motionLabGestureTuner(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	name := st.activeGesture.Get()
	if name == "" {
		return core.Text{Content: tr.MotionNoTokens(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}
	}
	get := func() flowfile.GestureSpec {
		return st.draft.Get().Gestures[name]
	}
	update := func(fn func(*flowfile.GestureSpec)) {
		st.updateDraft(func(m *flowfile.Motion) {
			g := m.Gestures[name]
			fn(&g)
			m.Gestures[name] = g
		})
	}
	numRow := func(label, testID string, step, maxVal float64, read func() float64, write func(float64)) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
			Children: []core.Node{
				core.Text{Content: label, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				ui.NumberInput{
					TestID:   testID,
					Label:    label,
					Min:      0,
					Max:      maxVal,
					Step:     step,
					NoSnap:   true,
					Value:    read,
					OnChange: write,
					Style:    core.Style{Width: core.Pt(104), Height: core.Pt(ui.SizeSmall.Height()), FlexShrink: core.NoShrink},
				},
			},
		}
	}
	selectRow := func(label, testID string, opts []ui.Option[string], read func() string, write func(string)) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
			Children: []core.Node{
				core.Text{Content: label, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
				ui.Select[string]{
					TestID:      testID,
					Label:       label,
					Placeholder: tr.MotionOptionNone(),
					Options:     opts,
					Value:       read,
					OnChange:    write,
					Style:       core.Style{Width: core.Pt(156), Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12},
				},
			},
		}
	}
	return core.View{
		Style: core.Style{Gap: 8},
		Children: []core.Node{
			numRow(tr.MotionFieldTouchSlop(), "motion-g-slop", 1, 100, func() float64 { return get().TouchSlop }, func(v float64) { update(func(g *flowfile.GestureSpec) { g.TouchSlop = v }) }),
			numRow(tr.MotionFieldVelWindow(), "motion-g-velwin", 10, 1000, func() float64 { return get().VelocityWindowMs }, func(v float64) { update(func(g *flowfile.GestureSpec) { g.VelocityWindowMs = v }) }),
			numRow(tr.MotionFieldHoldMs(), "motion-g-hold", 25, 3000, func() float64 { return get().HoldMs }, func(v float64) { update(func(g *flowfile.GestureSpec) { g.HoldMs = v }) }),
			numRow(tr.MotionFieldDoubleTouch(), "motion-g-double", 25, 1000, func() float64 { return get().DoubleTouchMs }, func(v float64) { update(func(g *flowfile.GestureSpec) { g.DoubleTouchMs = v }) }),
			numRow(tr.MotionFieldSwipeThresh(), "motion-g-swipeth", 4, 400, func() float64 { return get().SwipeThreshold }, func(v float64) { update(func(g *flowfile.GestureSpec) { g.SwipeThreshold = v }) }),
			numRow(tr.MotionFieldSwipeVel(), "motion-g-swipevel", 50, 5000, func() float64 { return get().SwipeVelocity }, func(v float64) { update(func(g *flowfile.GestureSpec) { g.SwipeVelocity = v }) }),
			selectRow(tr.MotionFieldAxisLock(), "motion-g-axislock", []ui.Option[string]{
				{Value: "", Label: tr.MotionOptionNone()},
				{Value: "single", Label: "single"},
				{Value: "radial", Label: "radial"},
				{Value: "x", Label: "x"},
				{Value: "y", Label: "y"},
			}, func() string { return get().AxisLock }, func(v string) { update(func(g *flowfile.GestureSpec) { g.AxisLock = v }) }),
			selectRow(tr.MotionFieldArbitration(), "motion-g-arbitration", []ui.Option[string]{
				{Value: "", Label: tr.MotionOptionNone()},
				{Value: "exclusive", Label: "exclusive"},
				{Value: "simultaneous", Label: "simultaneous"},
				{Value: "require-failure", Label: "require-failure"},
			}, func() string { return get().Arbitration }, func(v string) { update(func(g *flowfile.GestureSpec) { g.Arbitration = v }) }),
		},
	}
}

func motionLabSliderRow(cx *core.Scope, label, testID string, minVal, maxVal, step float64, read func() float64, write func(float64)) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{Gap: 4},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
				Children: []core.Node{
					core.Text{Content: label, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
					ui.NumberInput{
						TestID:   testID + "-input",
						Label:    label,
						Min:      minVal,
						Max:      maxVal,
						Step:     step,
						NoSnap:   true,
						Value:    read,
						OnChange: write,
						Style:    core.Style{Width: core.Pt(92), Height: core.Pt(ui.SizeSmall.Height()), FlexShrink: core.NoShrink},
					},
				},
			},
			ui.Slider{
				TestID:   testID + "-slider",
				Label:    label,
				Min:      minVal,
				Max:      maxVal,
				Step:     step,
				Value:    read,
				OnChange: write,
				Style:    core.Style{Width: core.Pct(100)},
			},
		},
	}
}

func motionLabExportCard(cx *core.Scope, st *motionLabState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	code := core.NewMemo(cx, func() string {
		targets := st.draft.Get().ExportTargets()
		return motionLabFormatExportFor(targets, st.exportTab.Get(), tr)
	})
	copyCode := func() {
		cx.SetClipboard(code.GetUntracked())
		st.copied.Set(true)
		if st.copyTimer != nil {
			st.copyTimer()
		}
		st.copyTimer = cx.AfterFunc(1600*time.Millisecond, func() {
			st.copied.Set(false)
			st.copyTimer = nil
		})
	}
	header := core.View{
		Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 10},
		Children: []core.Node{
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Wrap: core.Wrap},
				Children: []core.Node{
					core.Text{Content: tr.MotionExportTitle(), Style: ui.TypeTitle, StyleFunc: ui.Colored(colors.Text)},
					ui.Tabs[string]{
						TestID:   "motion-export-tabs",
						Variant:  ui.TabsSegmented,
						Size:     ui.SizeSmall,
						Label:    tr.MotionExportTitle(),
						Value:    st.exportTab.Get,
						OnChange: st.exportTab.Set,
						Options: []ui.Option[string]{
							{Value: "nsgo", Label: tr.MotionTabNSGo(), TestID: "motion-export-nsgo"},
							{Value: "swiftui", Label: tr.MotionTabSwiftUI(), TestID: "motion-export-swiftui"},
							{Value: "compose", Label: tr.MotionTabCompose(), TestID: "motion-export-compose"},
							{Value: "css", Label: tr.MotionTabCSS(), TestID: "motion-export-css"},
						},
					},
				},
			},
			ui.Button{
				TestID:  "motion-export-copy",
				Variant: ui.ButtonSecondary,
				Size:    ui.SizeSmall,
				Icon: func() *core.SVG {
					if st.copied.Get() {
						return lucide.Check()
					}
					return lucide.Copy()
				},
				TextFunc: func() string {
					if st.copied.Get() {
						return tr.MotionCopied()
					}
					return tr.MotionCopy()
				},
				OnPress: copyCode,
			},
		},
	}

	block := core.View{
		TestID: "motion-export-code",
		Style:  core.Style{Padding: core.All(14), CornerRadius: ui.RadiusInset, BorderWidth: 1},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Inset(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{
				TestID:      "motion-export-text",
				Selectable:  core.SelectableOn,
				ContentFunc: code.Get,
				Style:       ui.TypeCode.Merge(core.Style{FontSize: 12, LineHeight: 18}),
				StyleFunc:   ui.Colored(colors.Text),
			},
		},
	}
	return motionLabCard(cx, header, block)
}

func motionLabCard(cx *core.Scope, children ...core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{Padding: core.All(16), Gap: 12, CornerRadius: ui.RadiusCard, BorderWidth: 1},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Border()}
		},
		Children: children,
	}
}

func motionLabDrawArena(d *core.Drawing, size core.Size, colors ui.Colors, dx, dy float64, dragging bool) {
	cx := float32(size.Width) / 2
	cy := float32(size.Height) / 2
	bx := float32(motionLabBoundX)
	by := float32(motionLabBoundY)
	px := cx + float32(dx)
	py := cy + float32(dy)

	// Bound guide box.
	d.SetStrokeColor(colors.Line()).SetLineWidth(1).SetLineDash(4, 4)
	d.BeginPath().RoundRect(cx-bx, cy-by, bx*2, by*2, 10).Stroke()
	d.SetLineDash()

	// Center crosshair.
	d.SetStrokeColor(colors.Muted().Faded(0.5)).SetLineWidth(1)
	d.BeginPath().MoveTo(cx-8, cy).LineTo(cx+8, cy).MoveTo(cx, cy-8).LineTo(cx, cy+8).Stroke()

	// Anchor tether line.
	tether := colors.Accent().Faded(0.55)
	if dragging {
		tether = colors.Accent()
	}
	d.SetStrokeColor(tether).SetLineWidth(2).SetLineCap(core.CapRound)
	d.BeginPath().MoveTo(cx, cy).LineTo(px, py).Stroke()

	// Anchor dot.
	d.SetFillColor(colors.Accent())
	d.BeginPath().Ellipse(cx, cy, 3.5, 3.5).Fill()
}

func motionLabDrawSpringPlot(d *core.Drawing, size core.Size, colors ui.Colors, sim motionLabSimResult, playTime float64, reduced bool, tr locales.Messages) {
	const (
		padL = float32(36)
		padR = float32(12)
		padT = float32(14)
		padB = float32(22)
	)
	w := float32(size.Width) - padL - padR
	h := float32(size.Height) - padT - padB
	if w <= 10 || h <= 10 || len(sim.samples) < 2 {
		return
	}
	yScale := math.Max(sim.maxAbsX*1.18, 10.0)
	vScale := math.Max(sim.maxAbsV*1.18, 10.0)
	toX := func(t float64) float32 { return padL + float32(t/motionLabSimDuration)*w }
	toY := func(val, scale float64) float32 { return padT + h/2 - float32(val/scale)*(h/2) }

	// Baseline grid.
	d.SetStrokeColor(colors.Line()).SetLineWidth(1)
	d.BeginPath().MoveTo(padL, toY(0, yScale)).LineTo(padL+w, toY(0, yScale)).Stroke()
	d.SetLineDash(3, 4)
	for _, frac := range []float64{0.5, 1.0} {
		gx := toX(frac)
		d.BeginPath().MoveTo(gx, padT).LineTo(gx, padT+h).Stroke()
	}
	d.SetLineDash()

	// Axis labels.
	font := core.Font{Family: ui.Mono, Size: 10}
	d.SetFillColor(colors.Muted()).SetTextBaseline(core.BaselineTop)
	d.SetTextAlign(core.TextAlignLeft).FillText(tr.MotionAxisTimeZero(), padL, padT+h+6, font)
	d.SetTextAlign(core.TextAlignCenter).FillText(tr.MotionAxisTimeMid(), toX(0.5), padT+h+6, font)
	d.SetTextAlign(core.TextAlignCenter).FillText(tr.MotionAxisTimeOne(), toX(1.0), padT+h+6, font)
	d.SetTextAlign(core.TextAlignRight).FillText(tr.MotionAxisTimeEnd(), padL+w, padT+h+6, font)

	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignRight)
	d.FillText(fmt.Sprintf("%.0f", yScale), padL-6, padT+4, font)
	d.FillText("0", padL-6, toY(0, yScale), font)
	d.FillText(fmt.Sprintf("%.0f", -yScale), padL-6, padT+h-4, font)

	// Settling marker.
	if !reduced && sim.settled && sim.settledMs > 0 && sim.settledMs < motionLabSimDuration*1000 {
		sx := toX(sim.settledMs / 1000)
		d.SetStrokeColor(colors.Up().Faded(0.75)).SetLineWidth(1).SetLineDash(4, 3)
		d.BeginPath().MoveTo(sx, padT).LineTo(sx, padT+h).Stroke()
		d.SetLineDash()
	}

	if reduced {
		y0 := toY(sim.samples[0].x, yScale)
		yz := toY(0, yScale)
		d.SetStrokeColor(colors.Accent()).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
		d.BeginPath().MoveTo(padL, y0).LineTo(padL, yz).LineTo(padL+w, yz).Stroke()
		return
	}

	// Velocity curve v(t).
	d.SetStrokeColor(colors.Info().Faded(0.7)).SetLineWidth(1.5).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	d.BeginPath()
	for i, s := range sim.samples {
		if i == 0 {
			d.MoveTo(toX(s.t), toY(s.v, vScale))
		} else {
			d.LineTo(toX(s.t), toY(s.v, vScale))
		}
	}
	d.Stroke()

	// Displacement curve x(t).
	d.SetStrokeColor(colors.Accent()).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	d.BeginPath()
	for i, s := range sim.samples {
		if i == 0 {
			d.MoveTo(toX(s.t), toY(s.x, yScale))
		} else {
			d.LineTo(toX(s.t), toY(s.x, yScale))
		}
	}
	d.Stroke()

	// Playhead indicator.
	pt := math.Min(math.Max(playTime, 0), motionLabSimDuration)
	sp := motionLabSampleAt(sim.samples, pt)
	px := toX(pt)
	py := toY(sp.x, yScale)
	d.SetStrokeColor(colors.Accent().Faded(0.35)).SetLineWidth(1)
	d.BeginPath().MoveTo(px, padT).LineTo(px, padT+h).Stroke()
	d.SetFillColor(colors.Accent())
	d.BeginPath().Ellipse(px, py, 4, 4).Fill()
}

func motionLabDrawDecayPlot(d *core.Drawing, size core.Size, colors ui.Colors, spec flowfile.DecaySpec) {
	const (
		padL = float32(42)
		padR = float32(12)
		padT = float32(16)
		padB = float32(22)
	)
	w := float32(size.Width) - padL - padR
	h := float32(size.Height) - padT - padB
	if w <= 10 || h <= 10 {
		return
	}
	decel := spec.Resolved()
	samples := core.SampleDecay(0, core.DecayConfig{Velocity: motionLabDecayVel, Deceleration: decel})
	if len(samples) < 2 {
		return
	}
	maxX := math.Max(samples[len(samples)-1], 10)
	for _, v := range samples {
		if v > maxX {
			maxX = v
		}
	}
	maxX *= 1.12
	toX := func(i int) float32 { return padL + float32(i)/float32(len(samples)-1)*w }
	toY := func(v float64) float32 { return padT + h - float32(v/maxX)*h }

	d.SetStrokeColor(colors.Line()).SetLineWidth(1)
	d.BeginPath().MoveTo(padL, padT+h).LineTo(padL+w, padT+h).Stroke()

	d.SetStrokeColor(colors.Accent()).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	d.BeginPath()
	for i, v := range samples {
		if i == 0 {
			d.MoveTo(toX(i), toY(v))
		} else {
			d.LineTo(toX(i), toY(v))
		}
	}
	d.Stroke()

	font := core.Font{Family: ui.Mono, Size: 10}
	d.SetFillColor(colors.Muted()).SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignRight)
	d.FillText(fmt.Sprintf("%.0f", maxX), padL-6, padT+4, font)
	d.FillText("0", padL-6, padT+h, font)
	d.SetTextBaseline(core.BaselineTop).SetTextAlign(core.TextAlignLeft).FillText("0s", padL, padT+h+6, font)
	dur := float64(len(samples)-1) / 60.0
	d.SetTextAlign(core.TextAlignRight).FillText(fmt.Sprintf("%.2fs", dur), padL+w, padT+h+6, font)
}

func motionLabDrawBandPlot(d *core.Drawing, size core.Size, colors ui.Colors, spec flowfile.RubberBandSpec) {
	const (
		padL  = float32(42)
		padR  = float32(12)
		padT  = float32(16)
		padB  = float32(22)
		maxIn = 400.0
	)
	w := float32(size.Width) - padL - padR
	h := float32(size.Height) - padT - padB
	if w <= 10 || h <= 10 {
		return
	}
	_, rng, _ := spec.Resolved()
	maxOut := math.Max(rng, 40)
	toX := func(x float64) float32 { return padL + float32(x/maxIn)*w }
	toY := func(y float64) float32 { return padT + h - float32(y/maxOut)*h }

	// Asymptote line at range.
	d.SetStrokeColor(colors.Line()).SetLineWidth(1).SetLineDash(4, 3)
	d.BeginPath().MoveTo(padL, padT).LineTo(padL+w, padT).Stroke()
	d.SetLineDash()
	d.BeginPath().MoveTo(padL, padT+h).LineTo(padL+w, padT+h).Stroke()

	d.SetStrokeColor(colors.Accent()).SetLineWidth(2).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	d.BeginPath()
	const steps = 80
	for i := 0; i <= steps; i++ {
		in := maxIn * float64(i) / float64(steps)
		out := motionLabRubberBand(motionLabBoundX+in, motionLabBoundX, spec) - motionLabBoundX
		if i == 0 {
			d.MoveTo(toX(in), toY(out))
		} else {
			d.LineTo(toX(in), toY(out))
		}
	}
	d.Stroke()

	font := core.Font{Family: ui.Mono, Size: 10}
	d.SetFillColor(colors.Muted()).SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignRight)
	d.FillText(fmt.Sprintf("%.0f", maxOut), padL-6, padT+4, font)
	d.FillText("0", padL-6, padT+h, font)
	d.SetTextBaseline(core.BaselineTop).SetTextAlign(core.TextAlignLeft).FillText("0pt", padL, padT+h+6, font)
	d.SetTextAlign(core.TextAlignRight).FillText("400pt", padL+w, padT+h+6, font)
}

// motionLabSimulateSpring integrates a damped harmonic spring with a fixed 4ms
// symplectic Euler step matching GestureGuide physics.
func motionLabSimulateSpring(x0, v0, target float64, spec flowfile.SpringSpec, duration float64) motionLabSimResult {
	k, b, m, ratio := spec.Resolved()
	if k <= 0 || !motionLabFinite(k) {
		k = 200
	}
	if m <= 0 || !motionLabFinite(m) {
		m = 1
	}
	if b < 0 || !motionLabFinite(b) {
		b = 0
	}
	critical := 2 * math.Sqrt(k*m)
	if ratio == 0 && critical > 0 {
		ratio = b / critical
	}
	steps := int(math.Round(duration / motionLabStepSec))
	if steps < 1 {
		steps = 1
	}
	samples := make([]motionLabSample, steps+1)
	x, v := x0, v0
	samples[0] = motionLabSample{t: 0, x: x, v: v}
	maxAbsX := math.Abs(x)
	maxAbsV := math.Abs(v)

	disp0 := x0 - target
	dir := 0.0
	if disp0 > 0 {
		dir = 1
	} else if disp0 < 0 {
		dir = -1
	}
	maxOver := 0.0

	for i := 1; i <= steps; i++ {
		accel := (-k*(x-target) - b*v) / m
		v += accel * motionLabStepSec
		x += v * motionLabStepSec
		t := float64(i) * motionLabStepSec
		samples[i] = motionLabSample{t: t, x: x, v: v}
		if ax := math.Abs(x - target); ax > maxAbsX {
			maxAbsX = ax
		}
		if av := math.Abs(v); av > maxAbsV {
			maxAbsV = av
		}
		if dir != 0 {
			if over := -(x - target) * dir; over > maxOver {
				maxOver = over
			}
		}
	}

	overshootPct := 0.0
	if math.Abs(disp0) > 1e-6 {
		overshootPct = (maxOver / math.Abs(disp0)) * 100
	}
	amp := math.Max(math.Abs(disp0), maxAbsX)
	posTol := math.Max(0.5, 0.005*amp)
	velTol := math.Max(2.0, 0.02*amp)

	settled := true
	settledMs := 0.0
	lastOutside := -1
	for i := len(samples) - 1; i >= 0; i-- {
		if math.Abs(samples[i].x-target) > posTol || math.Abs(samples[i].v) > velTol {
			lastOutside = i
			break
		}
	}
	switch {
	case lastOutside < 0:
		settledMs = 0
	case lastOutside >= len(samples)-1:
		settled = false
		settledMs = duration * 1000
	default:
		settledMs = samples[lastOutside+1].t * 1000
	}
	return motionLabSimResult{
		samples:      samples,
		overshootPct: overshootPct,
		settledMs:    settledMs,
		settled:      settled,
		critical:     critical,
		ratio:        ratio,
		maxAbsX:      maxAbsX,
		maxAbsV:      maxAbsV,
	}
}

func motionLabSampleAt(samples []motionLabSample, t float64) motionLabSample {
	if len(samples) == 0 {
		return motionLabSample{}
	}
	if t <= 0 {
		return samples[0]
	}
	idx := int(t / motionLabStepSec)
	if idx >= len(samples)-1 {
		return samples[len(samples)-1]
	}
	a, b := samples[idx], samples[idx+1]
	frac := (t - a.t) / motionLabStepSec
	return motionLabSample{
		t: t,
		x: a.x + (b.x-a.x)*frac,
		v: a.v + (b.v-a.v)*frac,
	}
}

func motionLabRubberBand(x, bound float64, spec flowfile.RubberBandSpec) float64 {
	c, rng, _ := spec.Resolved()
	if math.Abs(x) <= bound {
		return x
	}
	if math.Abs(c-0.55) < 1e-9 {
		return core.RubberBandClamp(x, -bound, bound, rng)
	}
	over := math.Abs(x) - bound
	resist := rng * (1 - 1/(over*c/rng+1))
	if x < 0 {
		return -bound - resist
	}
	return bound + resist
}

func motionLabRegime(ratio float64) string {
	return motionLabRegimeLabel(ratio, locales.In(locales.Source))
}

func motionLabRegimeLabel(ratio float64, tr locales.Messages) string {
	switch {
	case ratio <= 0:
		return tr.MotionRegimeZero()
	case math.Abs(ratio-1) < 0.03:
		return tr.MotionRegimeCritical()
	case ratio < 1:
		return tr.MotionRegimeUnderdamped()
	default:
		return tr.MotionRegimeOverdamped()
	}
}

func motionLabLoadProject(e *Editor, dir, proj string) motionLabLoaded {
	if dir == "" {
		return motionLabLoaded{motion: flowfile.DefaultMotionPresets()}
	}
	t := e.treeFor(dir)
	root := t.projectRoot(dir, proj)
	absPath, ok := t.findProjectFile(root, flowfile.MotionFile)
	if !ok {
		return motionLabLoaded{motion: flowfile.DefaultMotionPresets(), rel: flowfile.MotionFile}
	}
	rel := e.relTo(root, absPath)
	data, err := t.readFile(absPath)
	if err != nil {
		return motionLabLoaded{motion: flowfile.DefaultMotionPresets(), rel: rel, exists: true, broken: err.Error()}
	}
	m, err := flowfile.ParseMotion(data)
	if err != nil {
		return motionLabLoaded{motion: flowfile.DefaultMotionPresets(), rel: rel, exists: true, broken: err.Error(), raw: string(data)}
	}
	motionLabEnsureMaps(m)
	return motionLabLoaded{motion: m, rel: rel, exists: true, raw: string(data)}
}

func motionLabEnsureMaps(m *flowfile.Motion) {
	if m.Springs == nil {
		m.Springs = map[string]flowfile.SpringSpec{}
	}
	if m.Decays == nil {
		m.Decays = map[string]flowfile.DecaySpec{}
	}
	if m.RubberBands == nil {
		m.RubberBands = map[string]flowfile.RubberBandSpec{}
	}
	if m.Timings == nil {
		m.Timings = map[string]flowfile.TimingSpec{}
	}
	if m.Gestures == nil {
		m.Gestures = map[string]flowfile.GestureSpec{}
	}
	if m.Machines == nil {
		m.Machines = map[string]flowfile.StateMachineSpec{}
	}
}

func motionLabClone(src *flowfile.Motion) *flowfile.Motion {
	if src == nil {
		return flowfile.DefaultMotionPresets()
	}
	dst := &flowfile.Motion{
		Version:       src.Version,
		ReducedMotion: src.ReducedMotion,
		Springs:       maps.Clone(src.Springs),
		Decays:        make(map[string]flowfile.DecaySpec, len(src.Decays)),
		RubberBands:   maps.Clone(src.RubberBands),
		Timings:       maps.Clone(src.Timings),
		Gestures:      make(map[string]flowfile.GestureSpec, len(src.Gestures)),
		Machines:      make(map[string]flowfile.StateMachineSpec, len(src.Machines)),
	}
	for k, d := range src.Decays {
		if d.Min != nil {
			v := *d.Min
			d.Min = &v
		}
		if d.Max != nil {
			v := *d.Max
			d.Max = &v
		}
		dst.Decays[k] = d
	}
	for k, g := range src.Gestures {
		if g.Thresholds != nil {
			g.Thresholds = maps.Clone(g.Thresholds)
		}
		dst.Gestures[k] = g
	}
	for k, sm := range src.Machines {
		sm.States = slices.Clone(sm.States)
		sm.Transitions = slices.Clone(sm.Transitions)
		dst.Machines[k] = sm
	}
	motionLabEnsureMaps(dst)
	return dst
}

func motionLabFormatSafe(m *flowfile.Motion) string {
	data, err := m.Format()
	if err != nil {
		return ""
	}
	return string(bytes.TrimSpace(data))
}

func motionLabSortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func motionLabHasKey[V any](m map[string]V, key string) bool {
	_, ok := m[key]
	return ok
}

func motionLabFirstKey[V any](m map[string]V, preferred []string) string {
	for _, k := range preferred {
		if _, ok := m[k]; ok {
			return k
		}
	}
	keys := motionLabSortedKeys(m)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

func motionLabFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// motionLabFormatExport formats one target entry from Motion.ExportTargets into
// readable, copyable platform code snippets.
func motionLabFormatExport(targets map[string]any, target string) string {
	return motionLabFormatExportFor(targets, target, locales.In(locales.Source))
}

func motionLabFormatExportFor(targets map[string]any, target string, tr locales.Messages) string {
	raw, ok := targets[target].(map[string]any)
	if !ok {
		return tr.MotionEmptyExport()
	}
	var b strings.Builder
	writeSection := func(title string, section any) {
		entries, ok := section.(map[string]any)
		if !ok || len(entries) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "// %s\n", title)
		for _, name := range motionLabSortedKeys(entries) {
			entry, ok := entries[name].(map[string]any)
			if !ok {
				continue
			}
			snippet, _ := entry["snippet"].(string)
			fmt.Fprintf(&b, "%s: %s\n", name, snippet)
		}
	}
	writeSection("Springs", raw["springs"])
	writeSection("Decays", raw["decays"])
	writeSection("Rubber Bands", raw["rubberBands"])
	writeSection("Timings", raw["timings"])
	if gestures, ok := raw["gestures"].(map[string]flowfile.GestureSpec); ok && len(gestures) > 0 {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("// Gestures\n")
		for _, name := range motionLabSortedKeys(gestures) {
			g := gestures[name]
			var parts []string
			if g.TouchSlop > 0 {
				parts = append(parts, "touchSlop="+motionLabFmtNum(g.TouchSlop))
			}
			if g.VelocityWindowMs > 0 {
				parts = append(parts, "velocityWindowMs="+motionLabFmtNum(g.VelocityWindowMs))
			}
			if g.HoldMs > 0 {
				parts = append(parts, "holdMs="+motionLabFmtNum(g.HoldMs))
			}
			if g.DoubleTouchMs > 0 {
				parts = append(parts, "doubleTouchMs="+motionLabFmtNum(g.DoubleTouchMs))
			}
			if g.SwipeThreshold > 0 {
				parts = append(parts, "swipeThreshold="+motionLabFmtNum(g.SwipeThreshold))
			}
			if g.SwipeVelocity > 0 {
				parts = append(parts, "swipeVelocity="+motionLabFmtNum(g.SwipeVelocity))
			}
			if g.AxisLock != "" {
				parts = append(parts, "axisLock="+g.AxisLock)
			}
			if g.Arbitration != "" {
				parts = append(parts, "arbitration="+g.Arbitration)
			}
			fmt.Fprintf(&b, "%s: %s\n", name, strings.Join(parts, ", "))
		}
	}
	if rm, ok := raw["reducedMotion"].(string); ok && rm != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "// reducedMotion: %s\n", rm)
	}
	if b.Len() == 0 {
		return tr.MotionEmptyExport()
	}
	return strings.TrimRight(b.String(), "\n")
}

func motionLabFmtNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
