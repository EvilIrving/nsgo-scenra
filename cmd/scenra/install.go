package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo-agio/shellenv"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
)

// commandName is the name the app's executable answers to as the command line.
const commandName = "scenra"

var (
	// errCommandTaken is a file of that name in the folder that is not a link Scenra made.
	errCommandTaken = errors.New("another program's file has the command's name")
	// errTranslocated is an app macOS runs from a random read-only copy, as it does for an app opened where it was downloaded, which a link would lose on the next start.
	errTranslocated = errors.New("the app runs from a temporary copy")
)

// installing serializes installs, as a second choice of the menu item while the first runs would take its temporary link's name.
var installing sync.Mutex

// commandDir is the folder in home the command is linked into: the one the XDG base directories give user executables, which needs no administrator, unlike /usr/local/bin.
func commandDir(home string) string { return filepath.Join(home, ".local", "bin") }

// installCommand links the command in home's command folder to exe, the app's executable, as macOS puts no app's executable on the PATH; Windows and Linux packages do it themselves. It replaces a link an earlier install made or one going nowhere, never another program's file, and is done the moment the link takes its name.
func installCommand(home, exe string) (string, error) {
	if strings.Contains(exe, "/AppTranslocation/") {
		return "", errTranslocated
	}
	installing.Lock()
	defer installing.Unlock()
	dir := commandDir(home)
	link := filepath.Join(dir, commandName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return link, err
	}
	switch fi, err := os.Lstat(link); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return link, err
	case fi.Mode()&fs.ModeSymlink == 0:
		return link, errCommandTaken
	default:
		target, err := os.Readlink(link)
		if err != nil {
			return link, err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		if _, err := os.Stat(target); err == nil && !sameApp(target, exe) {
			return link, errCommandTaken
		}
	}
	temp := fmt.Sprintf("%s.%d.new", link, os.Getpid())
	os.Remove(temp)
	if err := os.Symlink(exe, temp); err != nil {
		return link, err
	}
	if err := os.Rename(temp, link); err != nil {
		os.Remove(temp)
		return link, err
	}
	return link, nil
}

// sameApp says target is the executable of a Scenra bundle as exe is, wherever an earlier install found it, so moving or updating the app keeps its command.
func sameApp(target, exe string) bool {
	if target == exe {
		return true
	}
	macos := filepath.Dir(target)
	return filepath.Base(target) == filepath.Base(exe) && filepath.Base(macos) == "MacOS" && filepath.Base(filepath.Dir(macos)) == "Contents" &&
		strings.EqualFold(filepath.Ext(filepath.Dir(filepath.Dir(macos))), ".app")
}

// onPath says the login shell's PATH in env holds dir, so a terminal finds what is linked there.
func onPath(env []string, dir string) bool {
	return slices.ContainsFunc(filepath.SplitList(agent.EnvValue(env, "PATH")), func(p string) bool { return p != "" && filepath.Clean(p) == dir })
}

// commandInstaller is the menu's action linking the command and telling how it went in a toast; it reads the login shell's PATH, from agents' environment when they set one, off the UI thread.
func commandInstaller(cx *core.Scope, toasts *ui.Toaster, agents host.Options) func() {
	home := agents.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return func() {
		go func() {
			exe, err := os.Executable()
			if err == nil {
				exe, err = filepath.EvalSymlinks(exe)
			}
			var link string
			if err == nil {
				link, err = installCommand(home, exe)
			}
			path := true
			if err == nil {
				env := agents.Env
				if env == nil {
					env = shellenv.Load()
				}
				path = onPath(env, filepath.Dir(link))
			}
			cx.Post(func() {
				tr := locales.For(cx)
				c := ui.ToastContent{Type: ui.ToastSuccess, Title: tr.CommandInstalled(commandName), Description: homeRelative(link)}
				switch {
				case errors.Is(err, errTranslocated):
					c = ui.ToastContent{Type: ui.ToastError, Title: tr.CommandNotInstalled(commandName), Description: tr.MoveToApplications()}
				case errors.Is(err, errCommandTaken):
					c = ui.ToastContent{Type: ui.ToastError, Title: tr.CommandNotInstalled(commandName), Description: tr.CommandTaken(homeRelative(link))}
				case err != nil:
					c = ui.ToastContent{Type: ui.ToastError, Title: tr.CommandNotInstalled(commandName), Description: err.Error()}
				case !path:
					c.Type, c.Description = ui.ToastWarning, tr.CommandOffPath(homeRelative(filepath.Dir(link)))
				}
				toasts.Show(c)
			})
		}()
	}
}
