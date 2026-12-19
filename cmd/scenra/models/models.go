// Package models draws the 3D models of Scenra's designs with Kiln, for the app, and gives its agents the same Kiln as the kiln command line. scenraview only asks for drawings through its Models, so apps embedding it and the macOS QuickLook extensions link no 3D engine.
package models

import (
	"context"
	"image"
	"math"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"
	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/modelview"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// settle is how long a drawing rests before its picture is kept, and swap how long the kept one covers a new drawing once its model is built, which is then rendered.
const (
	settle = 400 * time.Millisecond
	swap   = 250 * time.Millisecond
)

// renders bounds how many pictures render at once, each on a GPU session or a CPU's worth of threads of its own.
const renders = 2

//go:generate go run ../../../tools/kilnspecgen

// Kiln is scenraview.Models drawing with Kiln, also implementing scenraview.ModelChecker, scenraview.ModelAnimChecker, scenraview.ModelRenderer and scenraview.ModelDraftRenderer.
type Kiln struct {
	// dir keeps what Kiln builds, "" keeping nothing.
	dir       string
	turn      chan struct{}
	draftTurn chan struct{}
	kept      *pictures
	checks    *checkCache
	builds    *buildCache
	previews  modelPreviews
	// renderWait overrides defaultRenderWait and buildFull overrides kiln.Build in tests.
	renderWait time.Duration
	buildFull  func(context.Context, string, kiln.BuildOptions) (*kiln.BuildResult, error)
}

// New draws models with Kiln, keeping what it builds in the app's cache folder cache, "" for none.
func New(cache string) *Kiln {
	k := &Kiln{
		turn:      make(chan struct{}, renders),
		draftTurn: make(chan struct{}, renders),
		kept:      newPictures(),
		checks:    newCheckCache(),
		builds:    newBuildCache(),
	}
	if cache != "" {
		k.dir = filepath.Join(cache, "models")
	}
	return k
}

func buildOptionsOf(m scenraview.Model, cacheDir string) kiln.BuildOptions {
	return kiln.BuildOptions{
		AssetOptions: kiln.AssetOptions{
			Camera:  m.SceneCamera,
			Floor:   m.Floor,
			Isolate: m.Isolate,
			Hide:    m.Hide,
		},
		Params:   m.Params,
		Seed:     m.Seed,
		CacheDir: cacheDir,
	}
}

func lightingOf(s string) modelview.Lighting {
	switch s {
	case "studio":
		return modelview.LightingStudio
	case "scene":
		return modelview.LightingScene
	default:
		return modelview.LightingAuto
	}
}

func shadingOf(s string) modelview.Shading {
	switch s {
	case "clay":
		return modelview.ShadingClay
	case "wireframe":
		return modelview.ShadingWireframe
	case "normal":
		return modelview.ShadingNormal
	default:
		return modelview.ShadingLit
	}
}

func angleOf(c flowfile.Camera) modelview.Angle {
	return modelview.Angle{Azimuth: float32(c.Azimuth), Elevation: float32(c.Elevation)}
}

// orbitFromCamera converts a *kiln.Camera (from a scene camera or cutscene track) into a modelview.OrbitCamera for interactive/still display.
func orbitFromCamera(cam *kiln.Camera, bounds kiln.AABB, hasBounds bool) (modelview.OrbitCamera, bool) {
	if cam == nil {
		return modelview.OrbitCamera{}, false
	}
	fwd := cam.Forward()
	fLen := math.Sqrt(float64(fwd.X)*float64(fwd.X) + float64(fwd.Y)*float64(fwd.Y) + float64(fwd.Z)*float64(fwd.Z))
	if fLen < 1e-6 || math.IsNaN(fLen) {
		return modelview.OrbitCamera{}, false
	}
	fx, fy, fz := float64(fwd.X)/fLen, float64(fwd.Y)/fLen, float64(fwd.Z)/fLen

	dist := 4.0
	if hasBounds {
		c := bounds.Center()
		dx, dy, dz := float64(c.X-cam.Pos.X), float64(c.Y-cam.Pos.Y), float64(c.Z-cam.Pos.Z)
		if proj := dx*fx + dy*fy + dz*fz; proj > 1e-3 {
			dist = proj
		} else if d := math.Sqrt(dx*dx + dy*dy + dz*dz); d > 1e-3 {
			dist = d
		}
	}
	tx := float64(cam.Pos.X) + fx*dist
	ty := float64(cam.Pos.Y) + fy*dist
	tz := float64(cam.Pos.Z) + fz*dist

	ox, oy, oz := -fx, -fy, -fz
	az := math.Atan2(ox, oz) * 180 / math.Pi
	el := math.Asin(min(max(oy, -1), 1)) * 180 / math.Pi
	el = min(max(el, -float64(modelview.MaxElevation)), float64(modelview.MaxElevation))

	ortho := cam.Projection.OrthoHeight > 0 && cam.Projection.FOVY == 0
	fovDeg := float32(modelview.DefaultFOV)
	if !ortho && cam.Projection.FOVY > 0 {
		fovDeg = float32(float64(cam.Projection.FOVY) * 180 / math.Pi)
	}
	if ortho {
		// OrthoHeight = 2 * dist * tan(fov/2), so pick dist matching OrthoHeight at DefaultFOV.
		fovRad := float64(fovDeg) * math.Pi / 180
		if denom := 2 * math.Tan(fovRad*0.5); denom > 1e-6 {
			dist = float64(cam.Projection.OrthoHeight) / denom
		}
	}
	return modelview.OrbitCamera{
		Target:       [3]float32{float32(tx), float32(ty), float32(tz)},
		Azimuth:      float32(az),
		Elevation:    float32(el),
		Distance:     float32(dist),
		FOV:          fovDeg,
		Near:         cam.Projection.Near,
		Far:          cam.Projection.Far,
		Orthographic: ortho,
	}, true
}

func loadCutsceneFor(m scenraview.Model, sc *kiln.Scene, aspect float32) (*kiln.Cutscene, error) {
	if m.Anim == "" || sc == nil {
		return nil, nil
	}
	opts := kiln.CutsceneOptions{Loop: true, Aspect: aspect}
	var (
		cs  *kiln.Cutscene
		err error
	)
	if m.AnimFiles != nil {
		cs, _, err = kiln.LoadCutsceneFS(m.AnimFiles, m.Anim, sc, opts)
	} else {
		cs, _, err = kiln.LoadCutscene(m.Anim, sc, opts)
	}
	if err != nil {
		return nil, err
	}
	return cs, nil
}

// HasDraft implements scenraview.ModelDraftRenderer: only a sculpt or assembly has a draft stage, and not when posed by a cutscene or seen from a scene camera, which the still draft cannot show as Render would.
func (k *Kiln) HasDraft(m scenraview.Model) bool {
	kind, ok := kiln.DetectAssetKind(m.File)
	return ok && (kind == kiln.AssetSculpt || kind == kiln.AssetAssembly) && m.Anim == "" && m.SceneCamera == ""
}

// RenderDraft implements scenraview.ModelDraftRenderer, drawing a fast draft with the same parameters, visibility and look as Render, and (nil, nil) for a model HasDraft rejects.
func (k *Kiln) RenderDraft(ctx context.Context, m scenraview.Model, width, height int) (*image.RGBA, error) {
	if !k.HasDraft(m) {
		return nil, nil
	}
	select {
	case k.draftTurn <- struct{}{}:
		defer func() { <-k.draftTurn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	angle := angleOf(m.Camera)
	res, err := modelview.RenderStill(ctx, modelview.StillOptions{
		Source:       m.File,
		FS:           m.Files,
		Width:        width,
		Height:       height,
		Angle:        &angle,
		Lighting:     lightingOf(m.Lighting),
		Shading:      shadingOf(m.Shading),
		ShowGrid:     m.Grid,
		ShowSky:      m.Sky,
		Quality:      kiln.QualityDraft,
		CacheDir:     k.dir,
		BuildOptions: buildOptionsOf(m, k.dir),
	})
	if err != nil {
		return nil, err
	}
	return res.Image, nil
}

// Render implements scenraview.Models.
func (k *Kiln) Render(ctx context.Context, m scenraview.Model, width, height int) (*image.RGBA, error) {
	select {
	case k.turn <- struct{}{}:
		defer func() { <-k.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	angle := angleOf(m.Camera)
	bopts := buildOptionsOf(m, k.dir)
	if m.Anim == "" && m.SceneCamera == "" {
		res, err := modelview.RenderStill(ctx, modelview.StillOptions{
			Source:       m.File,
			FS:           m.Files,
			Width:        width,
			Height:       height,
			Angle:        &angle,
			Lighting:     lightingOf(m.Lighting),
			Shading:      shadingOf(m.Shading),
			ShowGrid:     m.Grid,
			ShowSky:      m.Sky,
			CacheDir:     k.dir,
			BuildOptions: bopts,
		})
		if err != nil {
			return nil, err
		}
		return res.Image, nil
	}

	bopts.Quality = kiln.QualityFull
	var (
		res *kiln.BuildResult
		err error
	)
	if m.Files != nil {
		res, err = kiln.BuildFS(ctx, m.Files, m.File, bopts)
	} else {
		res, err = kiln.Build(ctx, m.File, bopts)
	}
	if err != nil {
		return nil, err
	}
	if res == nil || res.Scene == nil || res.Scene.Built() == nil {
		return nil, kiln.ErrNotBuilt
	}
	sc := res.Scene
	aspect := float32(width) / float32(max(height, 1))
	var explicitCam *modelview.OrbitCamera
	bounds, hasBounds, _ := sc.Bounds("")

	if m.Anim != "" {
		if cs, cerr := loadCutsceneFor(m, sc, aspect); cerr == nil && cs != nil {
			t := time.Duration(m.AnimTime * float64(time.Second))
			cs.Seek(t)
			defer cs.Reset()
			bounds, hasBounds, _ = sc.Bounds("")
			if !m.HasCamera {
				if c, ok := cs.Camera(t); ok {
					if oc, ok := orbitFromCamera(c, bounds, hasBounds); ok {
						explicitCam = &oc
					}
				}
			}
		}
	}
	if explicitCam == nil && m.SceneCamera != "" && !m.HasCamera {
		if c, ok := sc.ActiveCamera(aspect); ok {
			if oc, ok := orbitFromCamera(c, bounds, hasBounds); ok {
				explicitCam = &oc
			}
		}
	}
	img, _, err := modelview.RenderSceneStill(sc, modelview.StillOptions{
		Width:    width,
		Height:   height,
		Angle:    &angle,
		Camera:   explicitCam,
		Lighting: lightingOf(m.Lighting),
		Shading:  shadingOf(m.Shading),
		ShowGrid: m.Grid,
		ShowSky:  m.Sky,
	})
	if err != nil {
		return nil, err
	}
	return img, nil
}

// View implements scenraview.Models. A design drawn again mounts its models afresh, which takes as long as loading what Kiln built, and one whose source no longer builds would have nothing to show, so the picture kept of the model as it last was covers the new drawing until it is ready.
func (k *Kiln) View(cx *core.Scope, m scenraview.Model, look scenraview.ModelLook) core.Node {
	// Stopping a spin starts over at the camera, which Kiln's component leaves where the spin got to.
	spin := core.NewMemo(cx, look.Spin)
	return core.Dynamic(func(cx *core.Scope) core.Node { return k.mount(cx, m, look, spin.Get()) })
}

func (k *Kiln) mount(cx *core.Scope, m scenraview.Model, look scenraview.ModelLook, spin float64) core.Node {
	held, at := k.kept.of(m, core.Untracked(cx, look.Camera))
	// built counts the models built here whole, ready says the last one is drawn, and failed that none could be.
	built, ready, failed := core.NewSignal(cx, 0), core.NewSignal(cx, false), core.NewSignal(cx, false)
	// covering says the kept picture shows: as the new drawing is not ready, where it is seen from the same place, or in place of none.
	covering := func() bool {
		if held == nil || ready.Get() {
			return false
		}
		return failed.Get() || !look.Turning() && look.Camera() == at
	}
	if held != nil && at == core.Untracked(cx, look.Camera) {
		look.OnShown(true)
	}
	reloads := core.NewSignal(cx, uint64(0))
	files := newWatch(cx, m, func() { reloads.Update(func(n uint64) uint64 { return n + 1 }) })
	if m.Anim != "" && m.AnimFiles == nil {
		files.built([]string{m.Anim})
	}
	size := core.NewSignal(cx, core.Size{})
	k.keep(cx, m, look, built, size)

	if m.Anim != "" || m.SceneCamera != "" {
		return k.mountControlled(cx, m, look, spin, held, covering, built, ready, failed, reloads, files, size)
	}

	view := modelview.Props{
		Source:       m.File,
		FS:           m.Files,
		CacheDir:     k.dir,
		BuildOptions: buildOptionsOf(m, k.dir),
		Lighting:     lightingOf(m.Lighting),
		Shading:      shadingOf(m.Shading),
		ShowGrid:     m.Grid,
		ShowSky:      m.Sky,
		AngleFunc:    func() modelview.Angle { return angleOf(look.Camera()) },
		Spin:         spin > 0,
		SpinSpeed:    float32(spin),
		ReloadFunc:   reloads.Get,
		// Kiln renders again once the zoom settles.
		DisplayScaleFunc: func() float32 { return float32(look.Zoom()) },
		OnBuild: func(ev modelview.BuildEvent) {
			files.built(ev.Dependencies)
			failed.Set(false)
			look.OnShown(true)
			if ev.Quality == kiln.QualityDraft {
				return
			}
			built.Update(func(n int) int { return n + 1 })
			time.AfterFunc(swap, func() {
				cx.Post(func() {
					if !cx.Disposed() {
						ready.Set(true)
					}
				})
			})
		},
		OnError: func(ev modelview.ErrorEvent) {
			files.built(ev.Dependencies)
			if built.GetUntracked() > 0 {
				return
			}
			failed.Set(true)
			look.OnShown(held != nil)
		},
		Class: "absolute inset-0",
		StyleFunc: func() core.Style {
			if covering() {
				return core.Style{Opacity: core.Alpha(0)}
			}
			return core.Style{}
		},
		OnLayout: func(b core.Bounds) { size.Set(b.Size) },
	}
	return core.Group{
		core.Show{When: covering, Then: func(*core.Scope) core.Node {
			return core.Image{Source: core.ImageSource{Pixels: held}, ResizeMode: core.Contain, Class: "absolute inset-0"}
		}},
		view,
	}
}

// mountControlled drives modelview via a Controller when a model plays a cutscene (anim=) or frames through a named scene camera (scene-camera=).
func (k *Kiln) mountControlled(
	cx *core.Scope,
	m scenraview.Model,
	look scenraview.ModelLook,
	spin float64,
	held *image.RGBA,
	covering func() bool,
	built *core.Signal[int],
	ready, failed *core.Signal[bool],
	reloads *core.Signal[uint64],
	files *watch,
	size *core.Signal[core.Size],
) core.Node {
	ctrl := modelview.NewController()
	ctrl.SetShading(shadingOf(m.Shading))
	ctrl.SetShowGrid(m.Grid)
	ctrl.SetShowSky(m.Sky)

	var (
		activeScene   *kiln.Scene
		activeCut     *kiln.Cutscene
		activeBounds  kiln.AABB
		hasActiveBnds bool
		buildGen      atomic.Uint64
		buildCancel   context.CancelFunc
	)
	hasCut := core.NewSignal(cx, false)

	cx.Cleanup(func() {
		buildGen.Add(1)
		if buildCancel != nil {
			buildCancel()
		}
	})

	applyInitialCamera := func(sc *kiln.Scene, cs *kiln.Cutscene, bounds kiln.AABB, hasBounds bool) {
		aspect := float32(1)
		if s := size.GetUntracked(); s.Width > 0 && s.Height > 0 {
			aspect = float32(s.Width / s.Height)
		}
		if !m.HasCamera {
			if cs != nil {
				t := time.Duration(m.AnimTime * float64(time.Second))
				if c, ok := cs.Camera(t); ok {
					if oc, ok := orbitFromCamera(c, bounds, hasBounds); ok {
						ctrl.SetCamera(oc)
						return
					}
				}
			}
			if m.SceneCamera != "" {
				if c, ok := sc.ActiveCamera(aspect); ok {
					if oc, ok := orbitFromCamera(c, bounds, hasBounds); ok {
						ctrl.SetCamera(oc)
						return
					}
				}
			}
		}
		a := angleOf(core.Untracked(cx, look.Camera))
		if hasBounds {
			ctrl.SetCamera(modelview.FrameBounds(bounds, a))
		} else {
			oc := modelview.DefaultCamera()
			oc.Azimuth, oc.Elevation = a.Azimuth, a.Elevation
			ctrl.SetCamera(oc)
		}
	}

	// Build and reload the model and optional cutscene in the background.
	cx.Effect(func() {
		_ = reloads.Get()
		if buildCancel != nil {
			buildCancel()
			buildCancel = nil
		}
		gen := buildGen.Add(1)
		bctx, cancel := context.WithCancel(cx.Context())
		buildCancel = cancel
		bopts := buildOptionsOf(m, k.dir)
		bopts.Quality = kiln.QualityFull
		go func() {
			var (
				res *kiln.BuildResult
				err error
			)
			if m.Files != nil {
				res, err = kiln.BuildFS(bctx, m.Files, m.File, bopts)
			} else {
				res, err = kiln.Build(bctx, m.File, bopts)
			}
			if bctx.Err() != nil {
				return
			}
			if err != nil || res == nil || res.Scene == nil || res.Scene.Built() == nil {
				var deps []string
				if res != nil {
					deps = res.Dependencies
				}
				cx.Post(func() {
					if cx.Disposed() || buildGen.Load() != gen {
						return
					}
					files.built(deps)
					if built.GetUntracked() > 0 {
						return
					}
					failed.Set(true)
					look.OnShown(held != nil)
				})
				return
			}
			sc := res.Scene
			applyLightingToScene(sc, m.Lighting, res.Kind)
			cs, _ := loadCutsceneFor(m, sc, 1)
			if cs != nil {
				cs.Seek(time.Duration(m.AnimTime * float64(time.Second)))
			}
			bounds, hasBounds, _ := sc.Bounds("")
			deps := res.Dependencies
			cx.Post(func() {
				if cx.Disposed() || buildGen.Load() != gen {
					return
				}
				files.built(deps)
				activeScene = sc
				activeCut = cs
				activeBounds = bounds
				hasActiveBnds = hasBounds
				ctrl.SetScene(sc, false)
				applyInitialCamera(sc, cs, bounds, hasBounds)
				ctrl.NotifyLightingChanged()
				ctrl.NotifyPoseChanged()
				hasCut.Set(cs != nil && cs.Length() > 0)
				failed.Set(false)
				look.OnShown(true)
				built.Update(func(n int) int { return n + 1 })
				time.AfterFunc(swap, func() {
					cx.Post(func() {
						if !cx.Disposed() {
							ready.Set(true)
						}
					})
				})
			})
		}()
	})

	// Track interactive camera turns from the canvas.
	cx.Effect(func() {
		cam := look.Camera()
		turning := look.Turning()
		if activeScene == nil {
			return
		}
		if turning || m.HasCamera {
			a := angleOf(cam)
			if hasActiveBnds {
				ctrl.SetCamera(modelview.FrameBounds(activeBounds, a))
			} else {
				oc := ctrl.Camera()
				oc.Azimuth, oc.Elevation = a.Azimuth, a.Elevation
				ctrl.SetCamera(oc)
			}
		}
	})

	// Drive cutscene playback when live and a GPU is available; pause at AnimTime when selected or reduced-motion.
	cx.Effect(func() {
		playing := hasCut.Get() && cx.Env().SupportsGPU() && look.Play != nil && look.Play() && !look.Turning()
		if !playing || activeCut == nil || activeCut.Length() <= 0 {
			ctrl.SetLive(false)
			if activeCut != nil {
				t := time.Duration(m.AnimTime * float64(time.Second))
				activeCut.Seek(t)
				if !m.HasCamera && !look.Turning() {
					if c, ok := activeCut.Camera(t); ok {
						if oc, ok := orbitFromCamera(c, activeBounds, hasActiveBnds); ok {
							ctrl.SetCamera(oc)
						}
					}
				}
				ctrl.NotifyPoseChanged()
			}
			return
		}
		ctrl.SetLive(true)
		length := activeCut.Length()
		startOffset := time.Duration(m.AnimTime * float64(time.Second))
		if startOffset >= length && length > 0 {
			startOffset %= length
		}
		var (
			startedAt time.Time
			stopRAF   func()
			step      func(at time.Time)
		)
		step = func(at time.Time) {
			if cx.Disposed() || activeCut == nil || length <= 0 {
				return
			}
			if startedAt.IsZero() {
				startedAt = at
			}
			elapsed := (at.Sub(startedAt) + startOffset) % length
			activeCut.Seek(elapsed)
			if !m.HasCamera {
				if c, ok := activeCut.Camera(elapsed); ok {
					if oc, ok := orbitFromCamera(c, activeBounds, hasActiveBnds); ok {
						ctrl.SetCamera(oc)
					}
				}
			}
			ctrl.NotifyPoseChanged()
			stopRAF = cx.RequestAnimationFrame(step)
		}
		stopRAF = cx.RequestAnimationFrame(step)
		cx.Cleanup(func() {
			if stopRAF != nil {
				stopRAF()
			}
			ctrl.SetLive(false)
		})
	})

	view := modelview.Props{
		Controller:       ctrl,
		Spin:             spin > 0,
		SpinSpeed:        float32(spin),
		DisplayScaleFunc: func() float32 { return float32(look.Zoom()) },
		Class:            "absolute inset-0",
		StyleFunc: func() core.Style {
			if covering() {
				return core.Style{Opacity: core.Alpha(0)}
			}
			return core.Style{}
		},
		OnLayout: func(b core.Bounds) { size.Set(b.Size) },
	}
	return core.Group{
		core.Show{When: covering, Then: func(*core.Scope) core.Node {
			return core.Image{Source: core.ImageSource{Pixels: held}, ResizeMode: core.Contain, Class: "absolute inset-0"}
		}},
		view,
	}
}

func applyLightingToScene(sc *kiln.Scene, mode string, kind kiln.AssetKind) func() {
	if sc == nil || sc.Built() == nil {
		return func() {}
	}
	switch mode {
	case "studio":
		return sc.ApplyStudioLighting()
	case "scene":
		return func() {}
	default:
		if kind != kiln.AssetScene || !sc.Built().HasSceneLighting() {
			return sc.ApplyStudioLighting()
		}
		return func() {}
	}
}

// keep keeps the picture of the model as it is at rest once it is built whole, and again as it is built, seen from elsewhere or sized anew.
func (k *Kiln) keep(cx *core.Scope, m scenraview.Model, look scenraview.ModelLook, built *core.Signal[int], size *core.Signal[core.Size]) {
	cx.Effect(func() {
		n, s, turning := built.Get(), size.Get(), look.Turning()
		m.Camera = look.Camera()
		if n == 0 || turning || s.Width <= 0 || s.Height <= 0 {
			return
		}
		m := m
		ratio := float64(cx.Env().PixelRatio())
		fit := min(1, keptSide/max(float64(s.Width)*ratio, float64(s.Height)*ratio))
		w, h := max(1, int(math.Round(float64(s.Width)*ratio*fit))), max(1, int(math.Round(float64(s.Height)*ratio*fit)))
		ctx, cancel := context.WithCancel(cx.Context())
		timer := time.AfterFunc(settle, func() {
			if img, err := k.Render(ctx, m, w, h); err == nil && ctx.Err() == nil {
				k.kept.keep(m, img)
			}
		})
		cx.Cleanup(func() {
			timer.Stop()
			cancel()
		})
	})
}
