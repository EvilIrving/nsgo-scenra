package main

import (
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	agio "github.com/nsgo-dev/nsgo-agio"
	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/agent/builtin"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo-agio/shellenv"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/models"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// keyDisabledModels is the storage key of the models the settings turned
// off, a line each.
const keyDisabledModels = "agents.disabledModels"

// resourcesDir is where the app's resources are, which NSGo puts in the bundle's Contents/Resources on macOS and beside the executable elsewhere, as NSGo names that directory to no app; "" when the executable is unknown.
func resourcesDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	root := filepath.Dir(exe)
	if runtime.GOOS == "darwin" {
		root = filepath.Join(root, "..", "Resources")
	}
	return root
}

// skillDirs are the skills among the app's resources: scenra teaching the files, scenra-app working in the app, and scenra-3d authoring and displaying 3D models in Scenra; none when they are not there, as in tests. Kiln's own skill comes from its command line, as kiln skill prints it.
func skillDirs() []string {
	root := resourcesDir()
	if root == "" {
		return nil
	}
	var dirs []string
	for _, name := range []string{"scenra", "scenra-app", "scenra-3d"} {
		dir := filepath.Join(root, "skills", name)
		if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// lines splits a stored list.
func lines(s string) []string {
	return slices.DeleteFunc(strings.Split(s, "\n"), func(s string) bool { return s == "" })
}

// startAgents runs the coding agents for the window's scope, offering each the scenra skills, the server telling what the user sees and the app itself as kiln, and keeps the models turned off in the storage. opts.Drivers, when set, stands for the agent CLIs, as in tests.
func startAgents(cx *core.Scope, opts host.Options, prefs *prefsStore) (*chatview.Model, *scenraview.Server) {
	st := cx.Storage()
	offModels, _ := st.GetItem(keyDisabledModels)
	s := prefs.get()
	opts.Disabled = s.disabledAgents()
	opts.DisabledModels = lines(offModels)
	if opts.ReadQuota != nil {
		opts.Quotas = enabledQuotas(s.allProviders())
		opts.ReadQuota = quotaReader(func() []modelProvider { return prefs.get().allProviders() }, opts.ReadQuota)
	}
	var sessionsDir, piDir, userPi string
	if opts.Env == nil {
		if config, err := os.UserConfigDir(); err == nil {
			base := filepath.Join(config, "Scenra")
			sessionsDir = filepath.Join(base, "sessions")
			env := shellenv.Load()
			home := opts.Home
			if home == "" {
				home, _ = os.UserHomeDir()
			}
			piDir, userPi = filepath.Join(base, "pi"), userPiDir(env, home)
			if err := writePiDir(piDir, userPi, s.Pi); err != nil {
				log.Printf("write pi's configuration: %v", err)
			}
			opts.Env = withPiDir(env, piDir)
		}
	} else if opts.Home != "" {
		sessionsDir = filepath.Join(opts.Home, "sessions")
	}
	if opts.Drivers == nil || (slices.Contains(opts.Tools, agent.Builtin) && opts.Drivers[agent.Builtin] == nil) {
		opts.Drivers = maps.Clone(opts.Drivers)
		if opts.Drivers == nil {
			opts.Drivers = map[agent.Tool]agent.Driver{}
		}
		opts.Drivers[agent.Builtin] = &builtin.Driver{
			SessionsDir: sessionsDir,
			Models:      func() []builtin.ModelConfig { return prefs.get().builtinModelConfigs() },
		}
	}
	opts.Skills = append(opts.Skills, skillDirs()...)
	// The link is made off the window's goroutine, and conversations wait for it; without a cache directory, or when the link cannot be made, agents still model through the server.
	kiln := &kilnLink{done: make(chan struct{})}
	cache := cx.CacheDir()
	go func() {
		defer close(kiln.done)
		if cache == "" {
			return
		}
		bin, err := models.LinkKiln(filepath.Join(cache, "kiln"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "scenra: agents get no kiln command: %v\n", err)
			return
		}
		kiln.dir = bin
	}()
	srv, err := scenraview.Listen()
	if err == nil {
		opts.MCPServers = append(opts.MCPServers, srv.Agent())
	}
	h := host.New(opts)
	cx.Cleanup(func() {
		// The link writes in the cache directory, which must not change after the app is gone.
		<-kiln.done
		h.Close()
		if srv != nil {
			srv.Close()
		}
	})
	m := chatview.Bind(cx, pathBackend{Host: h, kiln: kiln})
	prefs.model = m
	prefs.discover = h.Discover
	if opts.ReadQuota != nil {
		prefs.setQuotas = h.SetQuotas
	}
	prefs.followGatewayModels()
	if piDir != "" {
		prefs.piSync = func(_, after providerPrefs) {
			if err := writePiDir(piDir, userPi, after.Pi); err != nil {
				log.Printf("write pi's configuration: %v", err)
			}
			h.Discover()
		}
	}
	cx.Effect(func() {
		var keys []string
		for _, t := range m.State().Tools {
			for _, id := range t.DisabledModels {
				keys = append(keys, agent.Key(t.Tool, id))
			}
		}
		core.Untracked(cx, func() bool {
			st.SetItem(keyDisabledModels, strings.Join(keys, "\n"))
			return true
		})
	})
	return m, srv
}

// kilnLink is the folder holding the agents' kiln, dir, once done closes; "" when there is none.
type kilnLink struct {
	done chan struct{}
	dir  string
}

// pathBackend is the host putting the kiln link's folder before the PATH of each conversation it creates, so its agent runs kiln as any other command. Agio fixes a conversation's environment when it is created and keeps it when the conversation resumes, and the agents' own PATH stays where agent.InheritedPath stands.
type pathBackend struct {
	*host.Host
	kiln *kilnLink
}

// Create implements agio.Backend, leaving a PATH the conversation sets its own.
func (b pathBackend) Create(c agio.Create) (string, error) {
	<-b.kiln.done
	if _, ok := c.Env["PATH"]; !ok && b.kiln.dir != "" {
		c.Env = maps.Clone(c.Env)
		if c.Env == nil {
			c.Env = map[string]string{}
		}
		c.Env["PATH"] = b.kiln.dir + string(filepath.ListSeparator) + agent.InheritedPath
	}
	return b.Host.Create(c)
}
