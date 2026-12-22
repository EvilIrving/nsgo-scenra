// Package cli is Scenra's command line, the app's own executable run with a command: it acts on the running app, starting it when it is not running, through the control server the app publishes a session file for, so what it asks shows in the window at once, and checks files without the app. Its words are English only, as it runs before NSGo knows the user's language.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/models"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

// The exit codes of a command.
const (
	ExitOK = iota
	// ExitFailed is a command the app or the check refused or found problems with.
	ExitFailed
	// ExitUsage is a command line that names no command or misuses one.
	ExitUsage
	// ExitUnreachable is no running Scenra answering.
	ExitUnreachable
	// ExitTimeout is the app answering too late.
	ExitTimeout
)

// The app's own tools: ToolTabs lists its tabs as JSON of []Tab, ToolOpen opens a folder or file and answers its Tab as JSON, and ToolHome shows the home page.
const (
	ToolTabs = "list_tabs"
	ToolOpen = "open"
	ToolHome = "home"
)

// Tab is a folder open in the app: the ID its tools take, the folder, the file shown, whether the tab shows, its file has unsaved changes and an agent works in it.
type Tab struct {
	ID      string `json:"id"`
	Folder  string `json:"folder"`
	File    string `json:"file,omitempty"`
	Shown   bool   `json:"shown"`
	Unsaved bool   `json:"unsaved"`
	Working bool   `json:"working"`
}

// command is a command of the command line: what it takes, what it does, whether it needs the running app and acts on one of its tabs, and how it runs.
type command struct {
	name, args, summary string
	app, tab            bool
	flags               func(fs *flag.FlagSet) func(c *run, args []string) int
}

// commands are the command line's commands, in the order help lists them.
var commands = []command{
	{name: "open", args: "PATH", summary: "Open a folder, or a Scenra file in the tab of its project, and bring the window to the front.", app: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		noFocus := fs.Bool("no-focus", false, "leave the window where it is, behind other windows too")
		return func(c *run, args []string) int { return c.open(args, !*noFocus) }
	}},
	{name: "home", summary: "Show the home page, of the folders opened lately.", app: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return (*run).home
	}},
	{name: "tabs", summary: "List the open tabs, * marking the one shown.", app: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return (*run).tabs
	}},
	{name: "view", summary: "Tell what the tab shows: the file open, the selection, the notes and the problems of its files.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		notes := fs.String("notes", scenraview.NotesAll, "which notes to list: all, open or none")
		return func(c *run, args []string) int { return c.view(args, *notes) }
	}},
	{name: "layout", args: "FILE", summary: "Tell where the elements of FILE's designs or component lay out.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		design := fs.String("design", "", "the `ID` of one design of a file of several")
		variant := fs.String("variant", "", "the `ID` of the component's variant to lay out")
		element := fs.String("element", "", "the `PATH` of one element, such as 0.2.1, to tell only it and what it holds")
		depth := fs.Int("depth", -1, "how many `LEVELS` under the element to list; all when negative")
		return func(c *run, args []string) int {
			a := map[string]any{"design": *design, "variant": *variant, "element": *element}
			if *depth >= 0 {
				a["depth"] = *depth
			}
			return c.file(scenraview.ToolLayout, args, a)
		}
	}},
	{name: "image", args: "FILE", summary: "Render a design, component, variant or element of FILE to a PNG.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		design := fs.String("design", "", "the `ID` of one design of a file of several")
		variant := fs.String("variant", "", "the `ID` of the component's variant to render")
		element := fs.String("element", "", "the `PATH` of one element to render alone")
		out := fs.String("o", "", "the `PNG` file to write, instead of telling where the app wrote one")
		return func(c *run, args []string) int {
			return c.image(args, map[string]any{"design": *design, "variant": *variant, "element": *element}, *out)
		}
	}},
	{name: "show", args: "[FILE]", summary: "Show FILE, or the file shown, in its tab, fitting the canvas to one design or the whole file.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		design := fs.String("design", "", "the `ID` of the design to fit; the whole file when left out")
		return func(c *run, args []string) int {
			return c.steer(scenraview.ToolShow, args, map[string]any{"design": *design})
		}
	}},
	{name: "select", args: "[FILE]", summary: "Select an element or node of FILE, or of the file shown, or nothing.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		design := fs.String("design", "", "the `ID` of the design holding the element, or of the flow holding the node, in a file of several")
		element := fs.String("element", "", "the `PATH` of the element to select, such as 0.2.1")
		node := fs.String("node", "", "the `ID` of the flow's node to select")
		clear := fs.Bool("clear", false, "select nothing")
		return func(c *run, args []string) int {
			if n := len(slices.DeleteFunc([]bool{*element != "", *node != "", *clear}, func(b bool) bool { return !b })); n != 1 {
				return c.failed(ExitUsage, "scenra select: takes one of --element, --node or --clear")
			}
			return c.steer(scenraview.ToolSelect, args, map[string]any{"design": *design, "element": *element, "node": *node, "clear": *clear})
		}
	}},
	{name: "zoom", args: "in|out|fit|actual", summary: "Zoom the canvas in or out, fit what it shows, or show it at its actual size.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return (*run).zoom
	}},
	{name: "set", args: "SETTING VALUE", summary: "Change how the tab shows designs: wireframe, outlines or panels on|off, theme light|dark|app, lang CODE|app.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return (*run).set
	}},
	{name: "write", args: "FILE", summary: "Write FILE, a Scenra file of the tab's project, from standard input through the app, which shows it at once, opening a new file, and tell its problems.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		force := fs.Bool("force", false, "save the file shown's unsaved changes first, and write even while an agent is at work")
		return func(c *run, args []string) int { return c.write(args, *force) }
	}},
	{name: "save", summary: "Save the file the tab shows.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return func(c *run, args []string) int { return c.edit(scenraview.EditSave, args) }
	}},
	{name: "undo", summary: "Undo a change of the file the tab shows, leaving it unsaved.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return func(c *run, args []string) int { return c.edit(scenraview.EditUndo, args) }
	}},
	{name: "redo", summary: "Redo a change of the file the tab shows, leaving it unsaved.", app: true, tab: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return func(c *run, args []string) int { return c.edit(scenraview.EditRedo, args) }
	}},
	{name: "check", args: "PATH...", summary: "Tell the problems of the Scenra files of folders or files, without the app; exits 1 when there are some.", flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return (*run).check
	}},
	{name: "import", args: "FILE [OUT_DIR]", summary: "Import a Figma .fig archive or REST JSON document into a Scenra project.", flags: func(fs *flag.FlagSet) func(*run, []string) int {
		varsPath := fs.String("vars", "", "attach a Figma REST variables `JSON` file when importing REST JSON")
		extractVectors := fs.Bool("extract-vectors", false, "write vector nodes to assets/icons/*.svg and emit image elements")
		return func(c *run, args []string) int {
			var fwd []string
			if *varsPath != "" {
				fwd = append(fwd, "--vars", *varsPath)
			}
			if *extractVectors {
				fwd = append(fwd, "--extract-vectors")
			}
			if c.json {
				fwd = append(fwd, "--json")
			}
			fwd = append(fwd, args...)
			return runImport(fwd, c.stdout, c.stderr)
		}
	}},
	{name: "tokens", args: "import|export ...", summary: "Import or export W3C DTCG 2025.10 tokens.json with variables.yaml.", flags: func(fs *flag.FlagSet) func(*run, []string) int {
		return func(c *run, args []string) int {
			var fwd []string
			if c.json {
				fwd = append(fwd, "--json")
			}
			fwd = append(fwd, args...)
			return runTokens(fwd, c.stdout, c.stderr)
		}
	}},
	{name: "mcp", summary: "Run a stdio MCP server exposing the running Scenra's tools and offline check.", app: true, flags: func(fs *flag.FlagSet) func(*run, []string) int {
		folder := fs.String("folder", "", "the `DIR` to use as the default project folder when calls omit tab and folder")
		return func(c *run, args []string) int {
			c.folder = *folder
			return c.mcp(args)
		}
	}},
}

// run is a command running: what it reads and where it writes, its common flags, and whether Scenra, started for it, comes to the front.
type run struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	json           bool
	tab, folder    string
	timeout        time.Duration
	dev, noLaunch  bool
	focus          bool
}

// Main runs the command args name, before the app starts, and returns its exit code; ok is false when args name no command, so the app starts with them.
func Main(args []string) (code int, ok bool) {
	if !isCommand(args) {
		return 0, false
	}
	return Run(args, os.Stdin, os.Stdout, os.Stderr), true
}

// isCommand says args name a command, or ask for help, rather than start the app.
func isCommand(args []string) bool {
	return len(args) > 0 && (isHelp(args[0]) || slices.ContainsFunc(commands, func(c command) bool { return c.name == args[0] }))
}

// isHelp says arg asks for help.
func isHelp(arg string) bool { return slices.Contains([]string{"help", "-h", "-help", "--help"}, arg) }

// Run runs the command args name, reading stdin and writing to stdout and stderr, and returns its exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || isHelp(args[0]) {
		if len(args) > 1 {
			if i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[1] }); i >= 0 {
				fs, _ := commands[i].flagSet(&run{}, stdout)
				fs.Usage()
				return ExitOK
			}
		}
		usage(stdout)
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })
	if i < 0 {
		fmt.Fprintf(stderr, "scenra: no command %s\n", args[0])
		usage(stderr)
		return ExitUsage
	}
	c := &run{stdin: stdin, stdout: stdout, stderr: stderr}
	fs, do := commands[i].flagSet(c, stderr)
	rest, err := parse(fs, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}
	if err != nil {
		return ExitUsage
	}
	return do(c, rest)
}

// flagSet is the flags of the command, the common ones with its own, which write their usage to w, and what runs the command.
func (cmd command) flagSet(c *run, w io.Writer) (*flag.FlagSet, func(*run, []string) int) {
	fs := flag.NewFlagSet("scenra "+cmd.name, flag.ContinueOnError)
	fs.SetOutput(w)
	fs.BoolVar(&c.json, "json", false, "write JSON")
	if cmd.tab {
		fs.StringVar(&c.tab, "tab", "", "the `ID` of the tab to act on, as scenra tabs lists it")
		fs.StringVar(&c.folder, "folder", "", "the `DIR` open in the tab to act on; else the tab holding FILE or the working directory, else the tab shown")
	}
	if cmd.app {
		fs.DurationVar(&c.timeout, "timeout", 30*time.Second, "how long to wait for the app; 0 waits as long as it takes")
		fs.BoolVar(&c.dev, "dev", false, "prefer a development build of the app, run by nsgo dev, to the installed one")
		fs.BoolVar(&c.noLaunch, "no-launch", false, "fail rather than start Scenra when it is not running")
	}
	do := cmd.flags(fs)
	fs.Usage = func() {
		fmt.Fprintf(w, "usage: scenra %s [flags] %s\n\n%s\n\n", cmd.name, cmd.args, cmd.summary)
		fs.PrintDefaults()
	}
	return fs, do
}

// parse parses args with fs, flags after the arguments too, and returns the arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var out []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return out, nil
		}
		out, args = append(out, args[0]), args[1:]
	}
}

// usage tells the commands.
func usage(w io.Writer) {
	fmt.Fprint(w, "usage: scenra <command> [flags] [arguments]\n\nCommands acting on the running Scenra, or checking files without it:\n\n")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-28s %s\n", strings.TrimSpace(c.name+" "+c.args), c.summary)
	}
	fmt.Fprint(w, "\nRun scenra help <command> for a command's flags. Without a command, scenra starts the app. A command needing the app starts it when it is not running, in front only for open.\n\nExit codes: 0 done, 1 refused or problems found, 2 misused, 3 Scenra not running and not started, 4 timed out.\n")
}

// failed tells why the command failed and returns code.
func (c *run) failed(code int, text string) int {
	text = strings.TrimSpace(text)
	if c.json {
		c.writeJSON(map[string]any{"error": text})
	} else {
		fmt.Fprintln(c.stderr, text)
	}
	return code
}

// writeJSON writes v as JSON to stdout.
func (c *run) writeJSON(v any) {
	enc := json.NewEncoder(c.stdout)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

// say writes text, or {"text": text} as JSON.
func (c *run) say(text string) int {
	if c.json {
		c.writeJSON(map[string]any{"text": text})
	} else {
		fmt.Fprint(c.stdout, strings.TrimRight(text, "\n")+"\n")
	}
	return ExitOK
}

// call calls the tool name of the running app with args, naming the tab the flags name and the working directory, and returns what it answered or the exit code of why it did not.
func (c *run) call(name string, args map[string]any) (string, int) {
	if args == nil {
		args = map[string]any{}
	}
	// Flags left empty are left out; a file's content is what write was given, empty too.
	for k, v := range args {
		if v == "" && k != "content" {
			delete(args, k)
		}
	}
	if c.tab != "" {
		args["tab"] = c.tab
	}
	if c.folder != "" {
		abs, err := filepath.Abs(c.folder)
		if err != nil {
			return "", c.failed(ExitUsage, "scenra: "+err.Error())
		}
		args["folder"] = abs
	}
	if wd, err := os.Getwd(); err == nil {
		args["cwd"] = wd
	}
	ctx := context.Background()
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	text, refused, err := c.reach(ctx, name, args)
	if err != nil && ctx.Err() == nil && !c.noLaunch {
		text, refused, err = c.launch(ctx, name, args)
	}
	switch {
	case ctx.Err() != nil:
		return "", c.failed(ExitTimeout, "scenra: Scenra did not answer within "+c.timeout.String())
	case err != nil:
		return "", c.failed(ExitUnreachable, "scenra: "+err.Error())
	case refused:
		return "", c.failed(ExitFailed, text)
	}
	return text, ExitOK
}

// reach calls the tool name with args of the first session answering, and says why none did.
func (c *run) reach(ctx context.Context, name string, args map[string]any) (text string, refused bool, err error) {
	found, err := sessions(c.dev || core.App().Development)
	if err != nil {
		return "", false, err
	}
	err = errors.New("Scenra is not running")
	for _, s := range found {
		text, refused, e := mcp.CallTool(ctx, s.server(), name, args)
		switch {
		case ctx.Err() != nil:
			return "", false, ctx.Err()
		case e != nil:
			// Another app may have the process's ID now, or the app is closing.
			err = fmt.Errorf("Scenra is not running, or did not answer: %w", e)
		default:
			return text, refused, nil
		}
	}
	return "", false, err
}

// launch starts Scenra, unless a copy of it runs already, then calls the tool name with args once it publishes its session, and says why it did not.
func (c *run) launch(ctx context.Context, name string, args map[string]any) (string, bool, error) {
	running := AppRunning()
	if !running {
		if err := LaunchApp(c.focus); err != nil {
			return "", false, fmt.Errorf("Scenra is not running, and did not start: %w", err)
		}
	}
	wait := time.NewTimer(launchWait)
	defer wait.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", false, ctx.Err()
		case <-wait.C:
			if running {
				return "", false, errors.New("Scenra runs but does not answer the command line, as versions before 0.5.4 do; update it or quit it")
			}
			return "", false, fmt.Errorf("Scenra did not start within %s", launchWait)
		case <-tick.C:
			if text, refused, err := c.reach(ctx, name, args); err == nil || ctx.Err() != nil {
				return text, refused, err
			}
		}
	}
}

// tabs lists the open tabs.
func (c *run) tabs(args []string) int {
	if len(args) > 0 {
		return c.failed(ExitUsage, "scenra tabs: takes no arguments")
	}
	text, code := c.call(ToolTabs, nil)
	if code != ExitOK {
		return code
	}
	var tabs []Tab
	if err := json.Unmarshal([]byte(text), &tabs); err != nil {
		return c.failed(ExitFailed, "scenra: the app listed its tabs unreadably: "+err.Error())
	}
	if c.json {
		if tabs == nil {
			tabs = []Tab{}
		}
		c.writeJSON(tabs)
		return ExitOK
	}
	for _, t := range tabs {
		fmt.Fprintln(c.stdout, t.line())
	}
	return ExitOK
}

// line is the tab as tabs lists it.
func (t Tab) line() string {
	mark := " "
	if t.Shown {
		mark = "*"
	}
	line := mark + " " + t.ID + "  " + t.Folder
	if t.File != "" {
		if rel, err := filepath.Rel(t.Folder, t.File); err == nil && !strings.HasPrefix(rel, "..") {
			line += "  " + filepath.ToSlash(rel)
		} else {
			line += "  " + t.File
		}
	}
	if t.Unsaved {
		line += "  (unsaved)"
	}
	if t.Working {
		line += "  (agent working)"
	}
	return line
}

// open shows the folder or file args name in its tab, bringing the window to the front with focus.
func (c *run) open(args []string, focus bool) int {
	if len(args) != 1 {
		return c.failed(ExitUsage, "scenra open: takes one folder or FILE")
	}
	// The app runs elsewhere, so it takes the path whole.
	path, err := filepath.Abs(args[0])
	if err != nil {
		return c.failed(ExitUsage, "scenra: "+err.Error())
	}
	c.focus = focus
	text, code := c.call(ToolOpen, map[string]any{"path": path, "focus": focus})
	if code != ExitOK {
		return code
	}
	var t Tab
	if err := json.Unmarshal([]byte(text), &t); err != nil {
		return c.failed(ExitFailed, "scenra: the app told of the tab unreadably: "+err.Error())
	}
	if c.json {
		c.writeJSON(t)
	} else {
		fmt.Fprintln(c.stdout, t.line())
	}
	return ExitOK
}

// home shows the home page.
func (c *run) home(args []string) int {
	if len(args) > 0 {
		return c.failed(ExitUsage, "scenra home: takes no arguments")
	}
	text, code := c.call(ToolHome, nil)
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// view tells what the tab shows.
func (c *run) view(args []string, notes string) int {
	if len(args) > 0 {
		return c.failed(ExitUsage, "scenra view: takes no arguments")
	}
	text, code := c.call(scenraview.ToolView, map[string]any{"notes": notes})
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// fileArg is the file a command names in args: its absolute path when it is there from the working directory, so it names the tab holding it too, else as given, relative to the tab's project.
func (c *run) fileArg(name string, args []string) (string, int) {
	if len(args) != 1 {
		return "", c.failed(ExitUsage, "scenra "+name+": takes one FILE")
	}
	path := args[0]
	if _, err := os.Stat(path); err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	return path, ExitOK
}

// file calls the tool name about the file args name.
func (c *run) file(name string, args []string, a map[string]any) int {
	path, code := c.fileArg(strings.TrimPrefix(name, "get_"), args)
	if code != ExitOK {
		return code
	}
	a["path"] = path
	text, code := c.call(name, a)
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// image renders what args and a name to a PNG, copied to out when set.
func (c *run) image(args []string, a map[string]any, out string) int {
	path, code := c.fileArg("image", args)
	if code != ExitOK {
		return code
	}
	a["path"] = path
	text, code := c.call(scenraview.ToolImage, a)
	if code != ExitOK {
		return code
	}
	png := scenraview.RenderedPNG(text)
	if out != "" {
		if png == "" {
			return c.failed(ExitFailed, "scenra: the app told of no PNG: "+text)
		}
		data, err := os.ReadFile(png)
		if err != nil {
			return c.failed(ExitFailed, "scenra: "+err.Error())
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return c.failed(ExitFailed, "scenra: "+err.Error())
		}
		os.Remove(png)
		if abs, err := filepath.Abs(out); err == nil {
			out = abs
		}
		text, png = strings.Replace(text, png, out, 1), out
	}
	if c.json {
		c.writeJSON(map[string]any{"path": png, "text": text})
		return ExitOK
	}
	return c.say(text)
}

// check tells the problems of the files and folders args name.
func (c *run) check(args []string) int {
	if len(args) == 0 {
		return c.failed(ExitUsage, "scenra check: takes a folder or file, or several")
	}
	type result struct {
		Path     string `json:"path"`
		Text     string `json:"text,omitempty"`
		Problems bool   `json:"problems"`
		Error    string `json:"error,omitempty"`
	}
	var results []result
	code := ExitOK
	kilnModels := models.New("")
	for _, path := range args {
		text, found, err := scenraview.CheckedWith(path, scenraview.CheckOptions{Models: kilnModels})
		r := result{Path: path, Text: text, Problems: found}
		if err != nil {
			r.Error = err.Error()
		}
		if err != nil || found {
			code = ExitFailed
		}
		results = append(results, r)
	}
	if c.json {
		c.writeJSON(results)
		return code
	}
	for i, r := range results {
		if i > 0 {
			fmt.Fprintln(c.stdout)
		}
		if r.Error != "" {
			fmt.Fprintln(c.stderr, "scenra check: "+r.Error)
			continue
		}
		fmt.Fprint(c.stdout, r.Text)
	}
	return code
}

// steer calls the tool name changing what the tab shows, about the file args name, if any.
func (c *run) steer(name string, args []string, a map[string]any) int {
	switch len(args) {
	case 0:
	case 1:
		path, _ := c.fileArg(name, args)
		a["path"] = path
	default:
		return c.failed(ExitUsage, "scenra "+name+": takes at most one FILE")
	}
	if a["clear"] == false {
		delete(a, "clear")
	}
	text, code := c.call(name, a)
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// zoom moves the canvas's camera as args say.
func (c *run) zoom(args []string) int {
	zooms := []string{scenraview.ZoomIn, scenraview.ZoomOut, scenraview.ZoomFit, scenraview.ZoomActual}
	if len(args) != 1 || !slices.Contains(zooms, args[0]) {
		return c.failed(ExitUsage, "scenra zoom: takes one of "+strings.Join(zooms, ", "))
	}
	text, code := c.call(scenraview.ToolZoom, map[string]any{"to": args[0]})
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// set changes the setting args name to the value they give.
func (c *run) set(args []string) int {
	const use = "scenra set: takes wireframe, outlines or panels with on or off, theme with light, dark or app, or lang with a language or app"
	if len(args) != 2 {
		return c.failed(ExitUsage, use)
	}
	a := map[string]any{}
	switch setting, value := args[0], args[1]; setting {
	case "wireframe", "outlines", "panels":
		if value != "on" && value != "off" {
			return c.failed(ExitUsage, use)
		}
		a[setting] = value == "on"
	case "theme":
		if !slices.Contains([]string{"light", "dark", scenraview.ThemeApp}, value) {
			return c.failed(ExitUsage, use)
		}
		a[setting] = value
	case "lang":
		a[setting] = value
	default:
		return c.failed(ExitUsage, use)
	}
	text, code := c.call(scenraview.ToolSetView, a)
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// write writes the file args name with what standard input holds, through the app, forced as force says.
func (c *run) write(args []string, force bool) int {
	if len(args) != 1 {
		return c.failed(ExitUsage, "scenra write: takes one FILE, and its content on standard input")
	}
	if f, ok := c.stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return c.failed(ExitUsage, "scenra write: takes FILE's content on standard input, such as scenra write "+args[0]+" < draft.scenra")
		}
	}
	path := args[0]
	// A path is the working directory's when its folder is there, unless the flags name the tab, whose project a path is relative to then, even one there is a file of here.
	if _, err := os.Stat(filepath.Dir(path)); err == nil && !filepath.IsAbs(path) && c.tab == "" && c.folder == "" {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	data, err := io.ReadAll(c.stdin)
	if err != nil {
		return c.failed(ExitUsage, "scenra write: "+err.Error())
	}
	a := map[string]any{"path": path, "content": string(data)}
	if force {
		a["force"] = true
	}
	text, code := c.call(scenraview.ToolWrite, a)
	if code != ExitOK {
		return code
	}
	return c.say(text)
}

// edit saves the file the tab shows, or undoes or redoes a change of it, as action says.
func (c *run) edit(action string, args []string) int {
	if len(args) > 0 {
		return c.failed(ExitUsage, "scenra "+action+": takes no arguments")
	}
	text, code := c.call(scenraview.ToolEdit, map[string]any{"action": action})
	if code != ExitOK {
		return code
	}
	return c.say(text)
}
