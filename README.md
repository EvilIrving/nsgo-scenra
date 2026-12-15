<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/en-dark.webp">
    <img src=".github/banner/en-light.webp" alt="Scenra: design app screens and flows with an AI assistant" width="100%">
  </picture>
</p>

<p align="center">
  <strong>English</strong> |
  <a href="README.zh-CN.md">简体中文</a> |
  <a href="https://nsgo.dev/scenra/">Website</a> |
  <a href="https://nsgo.dev/scenra/docs/">Docs</a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="Blog" src="https://img.shields.io/badge/Blog-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub Sponsors" src="https://img.shields.io/badge/GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  A desktop app and flow designer where you design an app's screens and flow charts by talking with an AI assistant that draws them as you agree.
</p>

<p align="center">
  <img src=".github/screenshots/en/app-light.png" alt="Scenra">
</p>

## The name

Scenra is a coined word: *scene*, the screens an app is made of, joined by *-ra*, the flow that leads from one to the next. A Scenra project holds both: a folder of designs of the screens and charts of the paths between them.

## Features

- Work in a folder, in a tab of its own: the sidebar lists its screens by platform, its flows, views and components, and each file's Git changes.
- Draw phone, tablet and desktop designs from boxes, texts, icons, images and SVG shaped by Tailwind CSS classes, so a draft can look like anything.
- Talk to a coding agent you already use, such as Claude Code, Codex, pi or CodeBuddy Code; it asks what it needs, then writes the files as they redraw.
- Select elements to inspect their properties and notes for what a design cannot show; each assistant turn undoes as one step.
- Play designs as the app would: taps open, close and switch screens, and a screen can fill a window's content area.
- Share components with variants, overrides and slots, pictures in `assets/`, words in `locales/` catalogs and variables with modes in `variables.yaml`.
- Show 3D models in designs straight from their sources in `assets/` with [Kiln](https://github.com/nsgo-dev/headless-kiln), have the assistant author and inspect them, and turn them on the canvas.
- Let the assistant run the same Kiln as the `kiln` command line, built into the app, to import, rig, animate and export models or render turntables and sprite sheets.
- Keep designs and flow charts as plain-text `.scenra` files on macOS, Windows (x64 and ARM64) and Linux, in English and Simplified Chinese.

## Install

Download the macOS, Windows or Linux installer from the [latest release](https://github.com/nsgo-dev/nsgo-scenra/releases/latest), or install from a terminal:

```sh
curl -fsSL https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.ps1 | iex         # Windows
```

Scenra checks for updates daily, unless turned off under **Settings › About**, and from **Check for Updates…** in its menu; on Linux it updates the Debian package.

## Run

Scenra needs [Go](https://go.dev/dl/). From the repository root:

```sh
go tool nsgo dev cmd/scenra     # run
go tool nsgo build cmd/scenra   # build macOS, Windows and Linux into cmd/scenra/dist/
```

On macOS, `.scenra` files open with the app from the Finder; on Windows and Linux, a Scenra file or folder given on the command line opens at start. A file opens with the folder holding it.

## Getting started

1. Install and sign in to a coding agent such as [Claude Code](https://claude.com/claude-code) or [Codex](https://github.com/openai/codex); **Settings** (⌘,) shows the agents Scenra found.
2. Optionally set an OpenAI-compatible model under **Settings** → **Conversation titles** to name new conversations.
3. Open a folder (⌘O), such as a project's, which the assistant works in, or `examples/coffee-shop` to start from an example; it opens in a new tab, and again from **Recent** on the Home tab.
4. Describe an app or a process in the assistant, such as "Design the sign-in screen of a coffee shop app" or "Chart how we handle an order".
5. Answer its questions and watch it make and draw the designs and flows; pick one in the list on the left.
6. Start another conversation with ⌘N; new conversations keep the agent, model and settings chosen last.

The [guide](https://nsgo.dev/scenra/docs/) covers projects, settings and the command line, and the [`flowfile` package comment](flowfile/) describes the file format.

## Command line

`scenra` drives the running Scenra from a terminal, a script or a coding agent, starting it when it is not running; what it changes shows in the window at once. The Windows and Linux installers put it on the PATH; on macOS, choose **Install Command Line Tool…** in the Scenra menu, which links `~/.local/bin/scenra` to the app.

```sh
scenra open ~/projects/shop                      # open a folder and bring the window to the front
scenra show home.scenra --design sign-in         # show a design without taking the focus
scenra view                                      # what the tab shows, its selection and problems
scenra write home.scenra < draft.scenra          # have the app write a file, refused over unsaved changes
scenra check designs/                            # report problems without the app
```

`scenra help` lists every command. Only `open` brings the window forward, and any program you run can use the command, as it can edit your files.

## Usage statistics

Release builds send anonymous usage statistics to Umami: how often and how long the app is used, under a random install ID. No chart, message or file path is sent. Turn them off under **Settings** → **Statistics**. Builds of `nsgo dev` and tests send nothing.

## Use in your app

`scenraview` gives other NSGo apps Scenra's editor for `.scenra` files: an `Editor` of a folder, shown whole by `Window` or laid out from `Header`, `Sidebar`, `Workspace` and `Assistant`.

- The assistant runs the agents of an [Agio](https://github.com/oneo-me/nsgo-agio) backend. Give them the `Server` and the skills in `cmd/scenra/resources/skills/`: `scenra` teaches the format, `scenra-app` the server.
- `Still`, `Showcase`, `Cover`, `Preview` and `Thumbnail` draw files, components and projects read-only on a canvas of the app's own.
- `Check` reports a folder's problems without an editor, such as for an agent's check tool.

```sh
go get github.com/oneo-me/nsgo-scenra
```

```go
nsgo.Run(func(cx *core.Scope) core.Node {
	e := scenraview.New(cx, scenraview.Options{})
	e.OpenPath("designs") // a folder, or a file, which opens with its folder
	return core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, Children: []core.Node{
		scenraview.Sidebar{Editor: e}, scenraview.Workspace{Editor: e},
	}}
})
```

`flowfile` reads and writes the format without NSGo.

## Development

From the repository root:

```sh
go tool nsgo check          # vet, catalogs and generated files
go tool nsgo test           # tests, headless against a scripted agent
```

Read [ARCHITECTURE.md](ARCHITECTURE.md) for the design and [AGENTS.md](AGENTS.md) for the rules contributors follow.

See [GitHub Releases](https://github.com/nsgo-dev/nsgo-scenra/releases) for changes.

## License

Scenra is released under the [MIT License](LICENSE). Contributions are accepted under the same license.
