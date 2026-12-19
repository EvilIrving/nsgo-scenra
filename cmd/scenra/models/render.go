package models

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"
	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/modelview"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

const (
	// defaultRenderWait gives MCP callers time to receive a pending reply before their own timeout.
	defaultRenderWait = 25 * time.Second
	// maxBuildDuration bounds a detached full-quality background build so it cannot run forever.
	maxBuildDuration = 5 * time.Minute
	// maxCachedBuilds bounds how many built full-quality scenes stay resident in memory for quick follow-up angle renders.
	maxCachedBuilds = 8

	defaultSingleSize = 768
	defaultSheetTile  = 384
	minRenderSize     = 128
	maxSingleSize     = 1024
	maxSheetTile      = 768
)

type buildCache struct {
	mu   sync.Mutex
	jobs map[string]*buildJob
}

type buildJob struct {
	key        string
	path       string
	startStamp stamp
	started    time.Time
	done       chan struct{}
	used       time.Time

	renderMu sync.Mutex
	res      *kiln.BuildResult
	deps     map[string]stamp
	err      error
}

func newBuildCache() *buildCache {
	return &buildCache{jobs: map[string]*buildJob{}}
}

func (j *buildJob) finished() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *buildJob) depsMatch() bool {
	if len(j.deps) == 0 {
		return false
	}
	for dep, was := range j.deps {
		if stampOf(dep) != was {
			return false
		}
	}
	return true
}

func buildCacheKey(path string, opts kiln.BuildOptions) string {
	var b strings.Builder
	b.WriteString(path)
	if opts.Camera != "" {
		b.WriteString("\x00cam=" + opts.Camera)
	}
	if opts.Floor {
		b.WriteString("\x00floor=1")
	}
	if len(opts.Isolate) > 0 {
		b.WriteString("\x00iso=" + strings.Join(opts.Isolate, ","))
	}
	if len(opts.Hide) > 0 {
		b.WriteString("\x00hide=" + strings.Join(opts.Hide, ","))
	}
	if len(opts.Params) > 0 {
		b.WriteString("\x00params=" + flowfile.FormatModelParams(opts.Params))
	}
	if opts.Seed != nil {
		b.WriteString("\x00seed=" + strconv.FormatInt(*opts.Seed, 10))
	}
	return b.String()
}

func (c *buildCache) acquire(key, path string, run func(context.Context, string) (*kiln.BuildResult, error)) *buildJob {
	nowStamp := stampOf(path)
	c.mu.Lock()
	if job, ok := c.jobs[key]; ok {
		if !job.finished() && job.startStamp == nowStamp {
			job.used = time.Now()
			c.mu.Unlock()
			return job
		}
		if job.finished() && job.err == nil && job.depsMatch() {
			job.used = time.Now()
			c.mu.Unlock()
			return job
		}
	}
	if len(c.jobs) >= maxCachedBuilds {
		var oldestKey string
		var oldest time.Time
		for k, v := range c.jobs {
			if !v.finished() {
				continue
			}
			if oldestKey == "" || v.used.Before(oldest) {
				oldestKey, oldest = k, v.used
			}
		}
		if oldestKey != "" {
			delete(c.jobs, oldestKey)
		}
	}
	job := &buildJob{
		key:        key,
		path:       path,
		startStamp: nowStamp,
		started:    time.Now(),
		done:       make(chan struct{}),
		used:       time.Now(),
	}
	c.jobs[key] = job
	c.mu.Unlock()

	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), maxBuildDuration)
		defer cancel()
		res, err := run(bgCtx, path)
		job.res, job.err = res, err
		if res != nil && err == nil {
			deps := stampsOfDeps(path, res.Dependencies)
			if stampsFresh(path, job.startStamp, job.started, deps) {
				job.deps = deps
			}
		}
		close(job.done)
	}()
	return job
}

// RenderModel implements scenraview.ModelRenderer. It always builds at full quality (never draft), reuses in-flight and up-to-date builds across calls, returns model summary metrics, and returns Pending=true rather than timing out when a heavy build exceeds the wait window.
func (k *Kiln) RenderModel(ctx context.Context, path string, opts scenraview.ModelRenderOptions) (scenraview.ModelRenderResult, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	views := opts.Views
	if opts.SceneCamera == "" && len(views) == 0 {
		for _, v := range kiln.DefaultViews() {
			views = append(views, scenraview.ModelView{Name: v})
		}
	}
	for _, v := range views {
		if v.Name != "" && !kiln.ValidView(v.Name) {
			return scenraview.ModelRenderResult{}, fmt.Errorf("unknown view %q (want %s)", v.Name, strings.Join(kiln.AllViews(), ", "))
		}
	}

	bopts := kiln.BuildOptions{
		AssetOptions: kiln.AssetOptions{
			Camera:  opts.SceneCamera,
			Floor:   opts.Floor,
			Isolate: opts.Isolate,
			Hide:    opts.Hide,
		},
		Quality:  kiln.QualityFull,
		Params:   opts.Params,
		Seed:     opts.Seed,
		CacheDir: k.dir,
	}
	buildFn := func(bctx context.Context, p string) (*kiln.BuildResult, error) {
		if k.buildFull != nil {
			return k.buildFull(bctx, p, bopts)
		}
		return kiln.Build(bctx, p, bopts)
	}
	job := k.builds.acquire(buildCacheKey(path, bopts), path, buildFn)

	wait := k.renderWait
	if wait <= 0 {
		wait = defaultRenderWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-job.done:
	case <-timer.C:
		return scenraview.ModelRenderResult{Pending: true}, nil
	case <-ctx.Done():
		return scenraview.ModelRenderResult{}, ctx.Err()
	}

	var diags []scenraview.ModelProblem
	if job.res != nil {
		diags = convertDiagnostics(path, job.res.Diagnostics)
	}
	if job.err != nil || job.res == nil || job.res.Scene == nil || job.res.Scene.Built() == nil || kiln.HasErrors(job.res.Diagnostics) {
		if job.err != nil && !hasErrorProblem(diags) {
			msg, _ := SanitizeDiagnostic(job.err.Error(), "")
			diags = append(diags, scenraview.ModelProblem{Severity: "error", File: path, Message: msg})
		}
		if len(diags) == 0 {
			diags = append(diags, scenraview.ModelProblem{Severity: "error", File: path, Message: "model could not be built"})
		}
		return scenraview.ModelRenderResult{Diagnostics: diags}, nil
	}

	opts.Views = views
	if runtime.GOOS == "windows" {
		return k.awaitModelPreview(ctx, timer.C, job, opts, diags)
	}
	return k.drawModel(ctx, job, opts, diags)
}

func (k *Kiln) drawModel(ctx context.Context, job *buildJob, opts scenraview.ModelRenderOptions, diags []scenraview.ModelProblem) (scenraview.ModelRenderResult, error) {
	select {
	case k.turn <- struct{}{}:
		defer func() { <-k.turn }()
	case <-ctx.Done():
		return scenraview.ModelRenderResult{}, ctx.Err()
	}

	img, summary, animDiags, err := renderModelViews(job, opts.Views, opts)
	diags = append(diags, animDiags...)
	return scenraview.ModelRenderResult{Image: img, Summary: summary, Diagnostics: diags}, err
}

func summarizeScene(sc *kiln.Scene, kind kiln.AssetKind) *scenraview.ModelSummary {
	if sc == nil || sc.Built() == nil {
		return nil
	}
	built := sc.Built()
	tris := 0
	for _, d := range built.Drawables {
		if d == nil || (d.Node != nil && !d.Node.Visible) {
			continue
		}
		for _, p := range d.Parts {
			if n := len(p.Mesh.Indices); n > 0 {
				tris += n / 3
			} else {
				tris += len(p.Mesh.Positions) / 3
			}
		}
	}
	objs := len(sc.ObjectIDs())
	if objs == 0 {
		objs = len(built.Drawables)
	}
	sum := &scenraview.ModelSummary{
		Kind:      string(kind),
		Triangles: tris,
		Objects:   objs,
		Materials: built.Materials,
		Cameras:   slices.Clone(sc.CameraIDs()),
	}
	if b, ok, err := sc.Bounds(""); err == nil && ok {
		sum.HasBounds = true
		sum.BoundsMin = [3]float64{float64(b.Min.X), float64(b.Min.Y), float64(b.Min.Z)}
		sum.BoundsMax = [3]float64{float64(b.Max.X), float64(b.Max.Y), float64(b.Max.Z)}
	}
	return sum
}

func renderModelViews(job *buildJob, views []scenraview.ModelView, opts scenraview.ModelRenderOptions) (*image.RGBA, *scenraview.ModelSummary, []scenraview.ModelProblem, error) {
	job.renderMu.Lock()
	defer job.renderMu.Unlock()

	sc := job.res.Scene
	restoreLight := applyLightingToScene(sc, opts.Lighting, job.res.Kind)
	defer restoreLight()

	var animDiags []scenraview.ModelProblem
	var activeCut *kiln.Cutscene
	if opts.Anim != "" {
		cs, cds, err := kiln.LoadCutscene(opts.Anim, sc, kiln.CutsceneOptions{Aspect: 1})
		animDiags = convertDiagnostics(opts.Anim, cds)
		if err != nil {
			if !hasErrorProblem(animDiags) {
				msg, _ := SanitizeDiagnostic(err.Error(), "")
				animDiags = append(animDiags, scenraview.ModelProblem{Severity: "error", File: opts.Anim, Message: msg})
			}
			return nil, summarizeScene(sc, job.res.Kind), animDiags, nil
		}
		if cs == nil || kiln.HasErrors(cds) {
			if !hasErrorProblem(animDiags) {
				animDiags = append(animDiags, scenraview.ModelProblem{Severity: "error", File: opts.Anim, Message: "cutscene could not be loaded"})
			}
			return nil, summarizeScene(sc, job.res.Kind), animDiags, nil
		}
		cs.Seek(time.Duration(opts.AnimTime * float64(time.Second)))
		defer cs.Reset()
		activeCut = cs
	}

	summary := summarizeScene(sc, job.res.Kind)

	tileSize := opts.Size
	single := opts.SceneCamera != "" || len(views) == 1
	if single {
		if tileSize <= 0 {
			tileSize = defaultSingleSize
		}
		tileSize = min(max(tileSize, minRenderSize), maxSingleSize)
	} else {
		if tileSize <= 0 {
			tileSize = defaultSheetTile
		}
		tileSize = min(max(tileSize, minRenderSize), maxSheetTile)
	}

	bounds, hasBounds, _ := sc.Bounds("")
	if !hasBounds {
		bounds = kiln.AABB{Min: kiln.Vec3{X: -0.5, Y: -0.5, Z: -0.5}, Max: kiln.Vec3{X: 0.5, Y: 0.5, Z: 0.5}}
	}

	// Wireframe and Grid overlays are drawn by modelview.RenderSceneStill; use it whenever requested with compatible shading.
	useModelView := opts.Grid || opts.Shading == "wireframe"
	if useModelView && isModelViewShading(opts.Shading) {
		img, err := renderViaModelView(sc, bounds, hasBounds, activeCut, views, opts, tileSize)
		return img, summary, animDiags, err
	}

	sessShading := kilnShadingMode(opts.Shading)
	sess, err := openRenderSession(sc, tileSize, tileSize, sessShading)
	if err != nil {
		return nil, summary, animDiags, err
	}
	defer sess.Close()

	if opts.SceneCamera != "" {
		var cam *kiln.Camera
		var ok bool
		if activeCut != nil {
			cam, ok = activeCut.Camera(time.Duration(opts.AnimTime * float64(time.Second)))
		}
		if !ok {
			cam, ok = sc.ActiveCamera(1)
		}
		if !ok || cam == nil {
			return nil, summary, animDiags, fmt.Errorf("scene camera %q not found", opts.SceneCamera)
		}
		frame, _, ferr := sess.Render(cam)
		if ferr != nil && !errors.Is(ferr, kiln.ErrEmptyRender) {
			return nil, summary, animDiags, fmt.Errorf("render scene camera %s: %w", opts.SceneCamera, ferr)
		}
		cp := image.NewRGBA(image.Rect(0, 0, tileSize, tileSize))
		if frame != nil {
			copy(cp.Pix, frame.Pix)
		}
		return cp, summary, animDiags, nil
	}

	tiles := make([]*image.RGBA, 0, len(views))
	labels := make([]string, 0, len(views))
	for _, v := range views {
		var cam *kiln.Camera
		var label string
		if v.Name != "" {
			cam, err = kiln.ViewCamera(bounds, v.Name, 1)
			if err != nil {
				return nil, summary, animDiags, err
			}
			label = strings.ToUpper(v.Name)
		} else {
			oc := modelview.FrameBounds(bounds, angleOf(v.Camera))
			cam = oc.SceneCamera(float32(tileSize), float32(tileSize))
			label = v.Camera.String()
		}
		frame, _, ferr := sess.Render(cam)
		if ferr != nil && !errors.Is(ferr, kiln.ErrEmptyRender) {
			return nil, summary, animDiags, fmt.Errorf("render view %s: %w", label, ferr)
		}
		cp := image.NewRGBA(image.Rect(0, 0, tileSize, tileSize))
		if frame != nil {
			copy(cp.Pix, frame.Pix)
		}
		tiles = append(tiles, cp)
		labels = append(labels, label)
	}
	if len(tiles) == 1 {
		return tiles[0], summary, animDiags, nil
	}
	return packSheet(tiles, labels), summary, animDiags, nil
}

func renderViaModelView(sc *kiln.Scene, bounds kiln.AABB, hasBounds bool, cs *kiln.Cutscene, views []scenraview.ModelView, opts scenraview.ModelRenderOptions, tileSize int) (*image.RGBA, error) {
	baseOpts := modelview.StillOptions{
		Width:    tileSize,
		Height:   tileSize,
		Shading:  shadingOf(opts.Shading),
		ShowGrid: opts.Grid,
		ShowSky:  opts.Sky,
	}
	if !opts.Sky {
		baseOpts.Background = core.RGBA(0x282c34, 1)
	}
	if opts.SceneCamera != "" {
		var cam *kiln.Camera
		var ok bool
		if cs != nil {
			cam, ok = cs.Camera(time.Duration(opts.AnimTime * float64(time.Second)))
		}
		if !ok {
			cam, ok = sc.ActiveCamera(1)
		}
		if !ok || cam == nil {
			return nil, fmt.Errorf("scene camera %q not found", opts.SceneCamera)
		}
		oc, ok := orbitFromCamera(cam, bounds, hasBounds)
		if !ok {
			return nil, fmt.Errorf("scene camera %q has invalid orientation", opts.SceneCamera)
		}
		o := baseOpts
		o.Camera = &oc
		img, _, err := modelview.RenderSceneStill(sc, o)
		return img, err
	}
	tiles := make([]*image.RGBA, 0, len(views))
	labels := make([]string, 0, len(views))
	for _, v := range views {
		o := baseOpts
		var label string
		if v.Name != "" {
			cam, err := kiln.ViewCamera(bounds, v.Name, 1)
			if err != nil {
				return nil, err
			}
			if oc, ok := orbitFromCamera(cam, bounds, hasBounds); ok {
				o.Camera = &oc
			}
			label = strings.ToUpper(v.Name)
		} else {
			a := angleOf(v.Camera)
			o.Angle = &a
			label = v.Camera.String()
		}
		img, _, err := modelview.RenderSceneStill(sc, o)
		if err != nil {
			return nil, fmt.Errorf("render view %s: %w", label, err)
		}
		tiles = append(tiles, img)
		labels = append(labels, label)
	}
	if len(tiles) == 1 {
		return tiles[0], nil
	}
	return packSheet(tiles, labels), nil
}

func packSheet(tiles []*image.RGBA, labels []string) *image.RGBA {
	cols := 3
	switch len(tiles) {
	case 2, 4:
		cols = 2
	}
	return labeledSheet(tiles, labels, cols)
}

func isModelViewShading(s string) bool {
	switch s {
	case "", "lit", "clay", "wireframe", "normal":
		return true
	default:
		return false
	}
}

func kilnShadingMode(s string) string {
	switch s {
	case "clay":
		return kiln.ShadingClay
	case "unlit":
		return kiln.ShadingUnlit
	case "depth":
		return kiln.ShadingDepth
	case "normal":
		return kiln.ShadingNormal
	case "id":
		return kiln.ShadingID
	case "face-orientation":
		return kiln.ShadingFaceOrientation
	case "uv":
		return kiln.ShadingUV
	case "matcap":
		return kiln.ShadingMatcap
	case "ao":
		return kiln.ShadingAO
	default:
		return kiln.ShadingLit
	}
}

func openRenderSession(sc *kiln.Scene, w, h int, shading string) (*kiln.Session, error) {
	open := func(dev string, msaa int) (*kiln.Session, error) {
		return kiln.NewSession(sc, kiln.SessionOptions{
			Width:   w,
			Height:  h,
			MSAA:    msaa,
			FXAA:    kiln.FXAAOff,
			Shading: shading,
			Device:  dev,
		})
	}
	if sess, err := open(kiln.DeviceGPU, 4); err == nil {
		if sess.Device().Device == kiln.DeviceGPU {
			return sess, nil
		}
		_ = sess.Close()
	}
	return open(kiln.DeviceAuto, 1)
}
