package models

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"

	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// maxCachedChecks bounds how many model check results stay in memory.
const maxCachedChecks = 256

type checkCache struct {
	mu       sync.Mutex
	entries  map[string]*checkEntry
	inflight map[string]*checkCall
}

type checkEntry struct {
	deps     map[string]stamp
	problems []scenraview.ModelProblem
	used     time.Time
}

type checkCall struct {
	done     chan struct{}
	problems []scenraview.ModelProblem
	err      error
}

func newCheckCache() *checkCache {
	return &checkCache{
		entries:  map[string]*checkEntry{},
		inflight: map[string]*checkCall{},
	}
}

// CheckModel implements scenraview.ModelChecker, caching diagnostics by the stamps of every dependency file Kiln read or looked for.
func (k *Kiln) CheckModel(ctx context.Context, path string) ([]scenraview.ModelProblem, error) {
	return k.checkModel(ctx, path, "")
}

// CheckModelAnim implements scenraview.ModelAnimChecker, validating both the model/scene and its attached cutscene together.
func (k *Kiln) CheckModelAnim(ctx context.Context, path, animPath string) ([]scenraview.ModelProblem, error) {
	return k.checkModel(ctx, path, animPath)
}

func (k *Kiln) checkModel(ctx context.Context, path, animPath string) ([]scenraview.ModelProblem, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if animPath != "" {
		if abs, err := filepath.Abs(animPath); err == nil {
			animPath = abs
		}
	}
	key := path
	if animPath != "" {
		key = path + "\x00" + animPath
	}
	if probs, ok := k.checks.lookup(key); ok {
		return probs, nil
	}
	k.checks.mu.Lock()
	if call, ok := k.checks.inflight[key]; ok {
		k.checks.mu.Unlock()
		select {
		case <-call.done:
			return slices.Clone(call.problems), call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &checkCall{done: make(chan struct{})}
	k.checks.inflight[key] = call
	k.checks.mu.Unlock()

	go func() {
		started := time.Now()
		startStamp := stampOf(path)
		res, err := kiln.Check(ctx, path, kiln.CheckOptions{Anim: animPath})
		probs, retErr := convertCheckResult(path, res, err, ctx.Err() != nil)
		if retErr == nil && ctx.Err() == nil && res != nil {
			deps := stampsOfDeps(path, res.Dependencies)
			if animPath != "" {
				deps[animPath] = stampOf(animPath)
			}
			if stampsFresh(path, startStamp, started, deps) {
				k.checks.store(key, deps, probs)
			}
		}
		call.problems, call.err = probs, retErr
		k.checks.mu.Lock()
		delete(k.checks.inflight, key)
		k.checks.mu.Unlock()
		close(call.done)
	}()

	select {
	case <-call.done:
		return slices.Clone(call.problems), call.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *checkCache) lookup(path string) ([]scenraview.ModelProblem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[path]
	if !ok {
		return nil, false
	}
	for dep, was := range e.deps {
		if stampOf(dep) != was {
			delete(c.entries, path)
			return nil, false
		}
	}
	e.used = time.Now()
	return slices.Clone(e.problems), true
}

func (c *checkCache) store(path string, deps map[string]stamp, probs []scenraview.ModelProblem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxCachedChecks {
		var oldestKey string
		var oldest time.Time
		for k, v := range c.entries {
			if oldestKey == "" || v.used.Before(oldest) {
				oldestKey, oldest = k, v.used
			}
		}
		delete(c.entries, oldestKey)
	}
	c.entries[path] = &checkEntry{
		deps:     deps,
		problems: slices.Clone(probs),
		used:     time.Now(),
	}
}

func convertCheckResult(path string, res *kiln.CheckResult, err error, cancelled bool) ([]scenraview.ModelProblem, error) {
	if cancelled {
		return nil, err
	}
	var diags []kiln.Diagnostic
	if res != nil {
		diags = res.Diagnostics
	}
	probs := convertDiagnostics(path, diags)
	if err != nil && !hasErrorProblem(probs) {
		msg, _ := SanitizeDiagnostic(err.Error(), "")
		probs = append(probs, scenraview.ModelProblem{
			Severity: "error",
			File:     path,
			Message:  msg,
		})
	}
	return probs, nil
}

func convertDiagnostics(fallbackFile string, ds []kiln.Diagnostic) []scenraview.ModelProblem {
	var out []scenraview.ModelProblem
	for _, d := range ds {
		if d.Severity == kiln.SeverityInfo {
			continue
		}
		sev := d.Severity
		if sev == "" {
			sev = "error"
		}
		file := d.File
		if file == "" {
			file = fallbackFile
		}
		msg, fix := SanitizeDiagnostic(d.Message, d.Fix)
		out = append(out, scenraview.ModelProblem{
			Severity: sev,
			File:     file,
			Line:     d.Line,
			Message:  msg,
			Fix:      fix,
		})
	}
	return out
}

func hasErrorProblem(probs []scenraview.ModelProblem) bool {
	for _, p := range probs {
		if p.Severity == "" || p.Severity == "error" {
			return true
		}
	}
	return false
}

func stampsOfDeps(path string, deps []string) map[string]stamp {
	m := make(map[string]stamp, len(deps)+1)
	m[path] = stampOf(path)
	for _, d := range deps {
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = abs
		}
		m[d] = stampOf(d)
	}
	return m
}

func stampsFresh(path string, startStamp stamp, started time.Time, deps map[string]stamp) bool {
	if stampOf(path) != startStamp {
		return false
	}
	for _, st := range deps {
		if st.mod.After(started) {
			return false
		}
	}
	return true
}
