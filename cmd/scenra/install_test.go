package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Windows can deny symlink creation without Developer Mode or elevation.
func requireInstallSymlink(t *testing.T, home, target string) {
	t.Helper()
	err := os.Symlink(target, filepath.Join(home, "symlink-probe"))
	const privilegeNotHeld = syscall.Errno(1314)
	if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
		t.Skip("Windows denied symbolic link creation")
	}
	if err != nil {
		t.Fatal(err)
	}
}

// bundleExe makes a Scenra bundle's executable under dir.
func bundleExe(t *testing.T, dir string) string {
	exe := filepath.Join(dir, "Scenra.app", "Contents", "MacOS", "Scenra")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("app"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// linked is where the command in home leads.
func linked(t *testing.T, home string) string {
	t.Helper()
	target, err := os.Readlink(filepath.Join(commandDir(home), commandName))
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// TestInstallCommandLinksTheApp makes the folder and the link, keeps it on a second install, and follows the app as it moves.
func TestInstallCommandLinksTheApp(t *testing.T) {
	home, apps := t.TempDir(), t.TempDir()
	exe := bundleExe(t, apps)
	requireInstallSymlink(t, home, exe)
	link, err := installCommand(home, exe)
	if err != nil || link != filepath.Join(home, ".local", "bin", "scenra") || linked(t, home) != exe {
		t.Fatalf("installed %q: %v", link, err)
	}
	if _, err := installCommand(home, exe); err != nil || linked(t, home) != exe {
		t.Fatalf("installing again: %v", err)
	}
	moved := bundleExe(t, t.TempDir())
	if _, err := installCommand(home, moved); err != nil || linked(t, home) != moved {
		t.Fatalf("installing the moved app: %v, links %s", err, linked(t, home))
	}
	// A link going nowhere, such as to an app since deleted, gives way.
	os.RemoveAll(filepath.Dir(filepath.Dir(filepath.Dir(moved))))
	if _, err := installCommand(home, exe); err != nil || linked(t, home) != exe {
		t.Fatalf("replacing a link going nowhere: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(commandDir(home), "*.new")); len(left) > 0 {
		t.Fatalf("left %v", left)
	}
}

// TestInstallCommandKeepsOtherPrograms refuses to replace a file, or a link to another program, of the command's name, and an app macOS runs from a temporary copy.
func TestInstallCommandKeepsOtherPrograms(t *testing.T) {
	exe := bundleExe(t, t.TempDir())
	home := t.TempDir()
	os.MkdirAll(commandDir(home), 0o755)
	file := filepath.Join(commandDir(home), commandName)
	os.WriteFile(file, []byte("#!/bin/sh\n"), 0o755)
	if _, err := installCommand(home, exe); !errors.Is(err, errCommandTaken) {
		t.Fatalf("replaced a file: %v", err)
	}
	if data, _ := os.ReadFile(file); string(data) != "#!/bin/sh\n" {
		t.Fatalf("the file holds %q", data)
	}
	if _, err := installCommand(t.TempDir(), "/private/var/folders/x/T/AppTranslocation/ABC/d/Scenra.app/Contents/MacOS/Scenra"); !errors.Is(err, errTranslocated) {
		t.Fatalf("linked a temporary copy: %v", err)
	}
	t.Run("existing symlink", func(t *testing.T) {
		requireInstallSymlink(t, home, exe)
		other := filepath.Join(t.TempDir(), "scenra")
		os.WriteFile(other, nil, 0o755)
		os.Remove(file)
		if err := os.Symlink(other, file); err != nil {
			t.Fatal(err)
		}
		if _, err := installCommand(home, exe); !errors.Is(err, errCommandTaken) || linked(t, home) != other {
			t.Fatalf("replaced another program's link: %v", err)
		}
	})
}

func TestOnPath(t *testing.T) {
	dir := filepath.Join("/Users", "a", ".local", "bin")
	path := "PATH=" + filepath.Join("/usr", "bin") + string(filepath.ListSeparator) + dir + string(filepath.Separator)
	if !onPath([]string{path}, dir) || onPath([]string{"PATH=" + filepath.Join("/usr", "bin")}, dir) || onPath(nil, dir) {
		t.Fatal("onPath")
	}
}

// TestTheMenuInstallsTheCommandLine links the command from the macOS app menu and says the shell's PATH lacks its folder.
func TestTheMenuInstallsTheCommandLine(t *testing.T) {
	home := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	requireInstallSymlink(t, home, exe)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return root(cx, host.Options{Env: []string{"PATH=" + filepath.Join(home, "bin")}, Home: home, Tools: []agent.Tool{agent.Claude}, Drivers: map[agent.Tool]agent.Driver{agent.Claude: fake{}}})
	}, nsgotest.Size(1280, 800), macOS)
	menuItem(t, app, "Scenra", "Install Command Line Tool…")
	app.ChooseMenu("Scenra", "Install Command Line Tool…")
	app.WaitFor("text:Installed the “scenra” command", 5*time.Second)
	app.WaitFor("text:Add "+homeRelative(commandDir(home))+" to your shell's PATH to run it from a terminal.", time.Second)
	exe, _ = filepath.EvalSymlinks(exe)
	if got := linked(t, home); got != exe {
		t.Fatalf("links %s, want %s", got, exe)
	}
}

func TestTheWindowsMenuOmitsCommandInstallation(t *testing.T) {
	other := startApp(t, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	if len(other.Menu) == 0 {
		t.Fatal("Windows has no menu")
	}
	for _, m := range other.Menu {
		if slices.ContainsFunc(m.Items, func(it nsgotest.MenuItem) bool { return it.Label == "Install Command Line Tool…" }) {
			t.Fatal("Windows offers to install the command")
		}
	}
}

// TestInstallCommandTwiceAtOnce installs from two choices of the menu item at once, which share the temporary link's name, and both succeed.
func TestInstallCommandTwiceAtOnce(t *testing.T) {
	exe := bundleExe(t, t.TempDir())
	requireInstallSymlink(t, t.TempDir(), exe)
	for range 20 {
		home := t.TempDir()
		errs := make(chan error, 8)
		for range cap(errs) {
			go func() {
				_, err := installCommand(home, exe)
				errs <- err
			}()
		}
		for range cap(errs) {
			if err := <-errs; err != nil {
				t.Fatalf("installing at once: %v", err)
			}
		}
	}
}
