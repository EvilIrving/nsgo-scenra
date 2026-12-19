---
title: Use in your app
description: Give an NSGo app Scenra's editor, draw Scenra files read-only, or read the format from Go.
group: For developers
order: 80
---

`scenraview` gives other [NSGo](https://nsgo.dev/) apps Scenra's editor for `.scenra` files, and `flowfile` reads and writes the format without NSGo.

```sh
go get github.com/nsgo-dev/nsgo-scenra
```

## Add the editor

An `Editor` holds one folder. Show it whole with `Window`, or lay it out from `Header`, `Sidebar`, `Workspace` and `Assistant`:

```go
nsgo.Run(func(cx *core.Scope) core.Node {
	e := scenraview.New(cx, scenraview.Options{})
	e.OpenPath("designs") // a folder, or a file, which opens with its folder
	return core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, Children: []core.Node{
		scenraview.Sidebar{Editor: e}, scenraview.Workspace{Editor: e},
	}}
})
```

`scenraview` is product-neutral: your app keeps its own menus, settings and window, binds the editor's keys and opens its own menus on right clicks. It ships no app catalog, so it never sets your app's languages.

## Run the assistant

The assistant runs the agents of an [Agio](https://github.com/nsgo-dev/nsgo-agio) backend. Without one, the editor has no assistant.

- Start a `Server` before the window and give it both to the editor's options and to the agents, which ask it what the user sees.
- Give the agents the skills in [`cmd/scenra/resources/skills/`](../../../cmd/scenra/resources/skills/): `scenra` teaches the format, `scenra-app` the server and `scenra-3d` 3D models.
- 3D models draw only when your app gives the editor `Models`; otherwise they are placeholders, and your app carries no 3D engine.

## Draw files read-only

| View | Draws |
| --- | --- |
| `Still` | A Scenra file as the editor shows it, such as a version Git keeps, from the disk or from files `ProjectFiles` gathered elsewhere. |
| `Showcase` | Components together, beside their variants. |
| `Cover` | A project drawn small. |
| `Preview`, `Thumbnail` | A file's preview and thumbnail. |

## Check without an editor

`Check` reports the problems of a folder or file without opening an editor, such as for an agent's check tool. It tells what the server would, apart from how designs lay out.

## Read the format without NSGo

`flowfile` parses, formats and edits Scenra files and never imports NSGo. Its [package comment](../../../flowfile/flowfile.go) is the format's reference; see also [The Scenra format](file-format.md).

## Contribute

From the repository root:

```sh
go tool nsgo check          # vet, catalogs and generated files
go tool nsgo test           # tests, headless against a scripted agent
```

Read [ARCHITECTURE.md](../../../ARCHITECTURE.md) for the design and [AGENTS.md](../../../AGENTS.md) for the rules contributors follow.
