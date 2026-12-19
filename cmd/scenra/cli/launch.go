package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"
)

// launchWait is how long a command waits for the Scenra it started to publish its session.
var launchWait = 15 * time.Second

// LaunchApp starts Scenra, in front of other apps with focus where the system can leave it behind, and returns once the system took the request, before the app publishes its session. Tests replace it, as they start no app.
var LaunchApp = func(focus bool) error {
	exe, err := executable()
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		// Launch Services starts the app as the Finder does, not as a child of the terminal, and -g keeps it behind.
		args := []string{"-a", ""}
		if bundle, ok := bundleOf(exe); ok {
			args[1] = bundle
		} else if id := core.App().ID; id != "" {
			args = []string{"-b", id}
		} else {
			return errors.New("the app has no ID, as only the nsgo tool builds one in")
		}
		if !focus {
			args = append([]string{"-g"}, args...)
		}
		return runOpen(args...)
	}
	// Windows has the window app beside the console companion that may run this one, and the app's process outlives the command's.
	if strings.EqualFold(filepath.Ext(exe), ".com") {
		exe = strings.TrimSuffix(exe, filepath.Ext(exe)) + ".exe"
	}
	cmd := exec.Command(exe)
	// The app outlives the command, so it should not hold the command's working directory, which Windows then refuses to delete.
	cmd.Dir = filepath.Dir(exe)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// AppRunning says whether a copy of Scenra runs on macOS, whichever bundle it was started from, so that a command waits for it rather than starting another copy beside it, which would share its storage. A copy may run without answering, as versions before the command line do. Tests replace it, as the user's own Scenra may run beside them.
var AppRunning = func() bool {
	app := core.App()
	if runtime.GOOS != "darwin" || app.ID == "" || app.Development {
		// Windows and Linux hand a second start to the copy running.
		return false
	}
	out, err := exec.Command("lsappinfo", "find", "bundleid="+app.ID).Output()
	return err == nil && strings.Contains(string(out), "ASN:")
}

// runOpen runs macOS's open with args, which tests replace.
var runOpen = func(args ...string) error {
	out, err := exec.Command("open", args...).CombinedOutput()
	if err != nil && len(out) > 0 {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return err
}

// executable is this program's file, its links resolved, as a link on the PATH runs it.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// bundleOf is the macOS app bundle whose executable exe is.
func bundleOf(exe string) (string, bool) {
	macos := filepath.Dir(exe)
	contents := filepath.Dir(macos)
	bundle := filepath.Dir(contents)
	return bundle, filepath.Base(macos) == "MacOS" && filepath.Base(contents) == "Contents" && strings.EqualFold(filepath.Ext(bundle), ".app")
}

// HandOff hands a start of the app with args, which name no command, to the Scenra running, and says it did, so this process ends rather than open a second window. Only macOS needs it, where NSGo keeps no single instance (https://github.com/nsgo-dev/nsgo/issues/3691): the executable in the installed app, run from a terminal or by an agent, would otherwise start a second app, whereas Launch Services, whose processes launchd parents, starts the app once. Development builds run as nsgo dev starts them.
func HandOff(args []string) bool {
	exe, err := executable()
	if err != nil {
		return false
	}
	app := core.App()
	return handOff(args, runtime.GOOS, app.ID, app.Development, os.Getppid(), exe)
}

// handOff is HandOff for the system goos and the app id, a development build or not, of the parent ppid and the executable exe.
func handOff(args []string, goos, id string, dev bool, ppid int, exe string) bool {
	if goos != "darwin" || dev || ppid == 1 || id == "" {
		return false
	}
	if _, ok := bundleOf(exe); !ok {
		return false
	}
	if !running() {
		return false
	}
	// open hands the files and folders to the app running, as the Finder does, and brings it to the front.
	return runOpen(append([]string{"-b", id}, LaunchFiles(args)...)...) == nil
}

// running says an installed Scenra answers its session.
func running() bool {
	found, err := sessions(false)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, s := range found {
		if s.Development {
			continue
		}
		if _, _, err := mcp.CallTool(ctx, s.server(), ToolTabs, map[string]any{}); err == nil {
			return true
		}
	}
	return false
}

// LaunchFiles are the folders and files the app's launch arguments args name, for nsgo.LaunchFiles on Windows and Linux: none for a command, which never reaches the app but is parsed where a launch is handed to the app running, and folders as well as files, which NSGo's own scan leaves out (https://github.com/nsgo-dev/nsgo/issues/3690).
func LaunchFiles(args []string) []string {
	if isCommand(args) {
		return nil
	}
	var out []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if _, err := os.Stat(arg); err == nil {
			out = append(out, arg)
		}
	}
	return out
}
