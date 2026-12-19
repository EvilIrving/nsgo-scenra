package models

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"

	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// On Windows a cold render can outlast the MCP client's timeout, so keep its
// result until a retry takes it. The bound includes both queued jobs and images.
const maxModelPreviews = 8

type modelPreviews struct {
	mu   sync.Mutex
	jobs map[modelPreviewKey]*modelPreview
}

type modelPreviewKey struct {
	build   *buildJob
	options string
	anim    stamp
}

type modelPreview struct {
	done    chan struct{}
	started time.Time
	result  scenraview.ModelRenderResult
	err     error
	deps    map[string]stamp
}

func (k *Kiln) awaitModelPreview(ctx context.Context, deadline <-chan time.Time, build *buildJob, opts scenraview.ModelRenderOptions, diags []scenraview.ModelProblem) (scenraview.ModelRenderResult, error) {
	if err := ctx.Err(); err != nil {
		return scenraview.ModelRenderResult{}, err
	}
	options, err := json.Marshal(opts)
	if err != nil {
		return k.drawModel(ctx, build, opts, diags)
	}
	key := modelPreviewKey{build: build, options: string(options), anim: stampOf(opts.Anim)}
	opts.Views = slices.Clone(opts.Views)
	return k.previews.await(ctx, deadline, key, func(bg context.Context) (scenraview.ModelRenderResult, error, map[string]stamp) {
		var deps map[string]stamp
		started := time.Now()
		if opts.Anim != "" {
			// Cutscenes can refer to separate animation sources.
			if checked, _ := kiln.Check(bg, build.path, kiln.CheckOptions{Anim: opts.Anim}); checked != nil {
				deps = stampsOfDeps(opts.Anim, checked.Dependencies)
			}
		}
		result, err := k.drawModel(bg, build, opts, diags)
		if opts.Anim != "" && !stampsFresh(opts.Anim, key.anim, started, deps) {
			return scenraview.ModelRenderResult{Pending: true}, nil, nil
		}
		return result, err, deps
	})
}

func (p *modelPreviews) await(ctx context.Context, deadline <-chan time.Time, key modelPreviewKey,
	draw func(context.Context) (scenraview.ModelRenderResult, error, map[string]stamp),
) (scenraview.ModelRenderResult, error) {
	job, start := p.acquire(key)
	if job == nil {
		return scenraview.ModelRenderResult{Pending: true}, nil
	}

	if start {
		go func() {
			bg, cancel := context.WithTimeout(context.Background(), maxBuildDuration)
			defer cancel()
			job.result, job.err, job.deps = draw(bg)
			close(job.done)
		}()
	}
	select {
	case <-job.done:
		p.mu.Lock()
		if p.jobs[key] == job {
			delete(p.jobs, key)
		}
		p.mu.Unlock()
		if len(key.build.deps) > 0 && !key.build.depsMatch() {
			return scenraview.ModelRenderResult{Pending: true}, nil
		}
		for path, before := range job.deps {
			if stampOf(path) != before {
				return scenraview.ModelRenderResult{Pending: true}, nil
			}
		}
		return job.result, job.err
	case <-deadline:
		return scenraview.ModelRenderResult{Pending: true}, nil
	case <-ctx.Done():
		return scenraview.ModelRenderResult{}, ctx.Err()
	}
}

func (p *modelPreviews) acquire(key modelPreviewKey) (*modelPreview, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if job := p.jobs[key]; job != nil {
		return job, false
	}
	if len(p.jobs) >= maxModelPreviews {
		var oldest *modelPreview
		var discard modelPreviewKey
		for key, job := range p.jobs {
			select {
			case <-job.done:
				if oldest == nil || job.started.Before(oldest.started) {
					oldest, discard = job, key
				}
			default:
			}
		}
		if oldest == nil {
			return nil, false
		}
		delete(p.jobs, discard)
	}
	job := &modelPreview{done: make(chan struct{}), started: time.Now()}
	if p.jobs == nil {
		p.jobs = make(map[modelPreviewKey]*modelPreview)
	}
	p.jobs[key] = job
	return job, true
}
