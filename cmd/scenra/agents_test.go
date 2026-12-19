package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kilncli"
	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// recording is a scripted agent keeping what each of its sessions was offered.
type recording struct {
	*scripted
	mu      sync.Mutex
	offered []agent.StartOptions
}

func (d *recording) Start(o agent.StartOptions, onEvent func(agent.Event), onExit func(error)) (agent.Session, agent.Info, error) {
	d.mu.Lock()
	d.offered = append(d.offered, o)
	d.mu.Unlock()
	return d.scripted.Start(o, onEvent, onExit)
}

// started is what the first session was offered, once one started.
func (d *recording) started() (agent.StartOptions, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.offered) == 0 {
		return agent.StartOptions{}, false
	}
	return d.offered[0], true
}

// A new conversation's agent finds the app itself as kiln first on its PATH, linked in the app's cache folder, and the agent's own PATH after it.
func TestTheAssistantRunsTheAppAsKiln(t *testing.T) {
	d := &recording{scripted: &scripted{}}
	var cache string
	app := testRootWith(t, d)
	a := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cache = cx.CacheDir()
		return app(cx)
	}, nsgotest.Size(1280, 800))
	shown.openFolder(folder(t, "alpha"))
	send(a, "Draw a 3D mug")
	var o agent.StartOptions
	a.WaitUntil(10*time.Second, func() bool { var ok bool; o, ok = d.started(); return ok })
	sep := string(filepath.ListSeparator)
	bin, rest, _ := strings.Cut(o.Env["PATH"], sep)
	if filepath.Dir(bin) != filepath.Join(cache, "kiln") || rest != agent.InheritedPath {
		t.Fatalf("PATH = %q, want a folder of %s before the agent's own", o.Env["PATH"], filepath.Join(cache, "kiln"))
	}
	entries, err := os.ReadDir(bin)
	if err != nil || !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.HasPrefix(strings.ToLower(e.Name()), "kiln") }) {
		t.Fatalf("%s holds %v (%v), want kiln", bin, entries, err)
	}
	for _, s := range o.Skills {
		if filepath.Base(s) == "kiln" {
			t.Errorf("the agent was offered a kiln skill %s, which kiln skill prints instead", s)
		}
	}
}

// The app runs as kiln only if main hands over to Kiln before anything of the app starts, as the kiln link agents run starts this executable.
func TestMainDispatchesToKilnFirst(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "main" || fn.Recv != nil {
			continue
		}
		if len(fn.Body.List) > 0 {
			if e, ok := fn.Body.List[0].(*ast.ExprStmt); ok {
				if c, ok := e.X.(*ast.CallExpr); ok && len(c.Args) == 0 {
					if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Dispatch" {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == "kilncli" {
							return
						}
					}
				}
			}
		}
		t.Fatal("main does not call kilncli.Dispatch() first")
	}
	t.Fatal("main.go has no main")
}

// The skills send agents to the linked Kiln's own skill and to commands for what Scenra's built-in loop lacks, so that Kiln must print its skill and know each of those commands.
func TestTheLinkedKilnHasWhatTheSkillsSendAgentsTo(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := kilncli.Run([]string{"skill"}, nil, &out, &errOut); code != 0 || !strings.HasPrefix(out.String(), "---\nname: kiln\n") {
		t.Fatalf("kiln skill = %d, printing %.80q (%s), want the kiln skill", code, out.String(), errOut.String())
	}
	// The capabilities scenra-3d leaves to kiln: importing, projecting, rigging, clips, exports, turntables, sprite sheets and fitting.
	for _, c := range []string{"import", "project", "rig", "clip", "export", "turntable", "sprite", "fit"} {
		out.Reset()
		errOut.Reset()
		if code := kilncli.Run([]string{c, "-h"}, nil, &out, &errOut); code != 0 {
			t.Errorf("kiln %s -h = %d (%s), want the linked Kiln to know it", c, code, errOut.String())
		}
	}
}
