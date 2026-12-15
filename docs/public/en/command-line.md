---
title: Command line
description: Drive the running Scenra from a terminal, a script or a coding agent with the scenra command.
group: For developers
order: 70
---

`scenra` drives the running Scenra, starting it when it is not running, and what it changes shows in the window at once. `scenra check` works without the app.

```sh
scenra open ~/projects/shop                      # open a folder and bring the window to the front
scenra show home.scenra --design sign-in         # show a design without taking the focus
scenra view                                      # what the tab shows, its selection and problems
scenra write home.scenra < draft.scenra          # have the app write a file, refused over unsaved changes
scenra check designs/                            # report problems without the app
```

## Put it on the PATH

| System | How |
| --- | --- |
| macOS | Choose **Install Command Line Tool…** in the Scenra menu, which links `~/.local/bin/scenra` to the app. Scenra warns when your login shell's PATH lacks `~/.local/bin`. |
| Windows | The installer puts it on your Path. |
| Linux | The Debian and Arch packages install `/usr/bin/scenra`. |

## Commands

| Command | Does |
| --- | --- |
| `open PATH` | Opens a folder, or a Scenra file in its project's tab, and brings the window to the front. |
| `home`, `tabs` | Shows the Home tab; lists the open tabs, `*` marking the one shown. |
| `view` | Tells the file open, the selection, the notes and the problems of the tab's files. |
| `layout FILE`, `image FILE` | Tells where elements lay out; renders a design, component, variant or element to a PNG. |
| `show [FILE]`, `select [FILE]`, `zoom` | Shows a file fitted to a design or the whole; selects an element or node; zooms `in`, `out`, `fit` or `actual`. |
| `set SETTING VALUE` | Turns `wireframe`, `outlines` or `panels` `on` or `off`, or sets `theme` or `lang` for the designs. |
| `write FILE` | Writes a Scenra file of the tab's project from standard input through the app, and tells its problems. |
| `save`, `undo`, `redo` | Acts on the file the tab shows, as the menu does. |
| `check PATH...` | Tells the problems of Scenra files or folders without the app. |

`scenra help` lists every command, and `scenra help <command>` its flags.

## How it acts

- Only `open` brings the window forward; other commands change the window where it is.
- A command names its tab with `--tab` or `--folder`, else by the file it names or the working directory, else acts on the tab shown.
- `write` refuses while the file shown has unsaved changes or an agent is working; `--force` saves the changes first and writes anyway. What it writes undoes like an agent's edit.
- `--no-launch` fails instead of starting Scenra, `--dev` prefers a build run by `nsgo dev`, and `--json` writes output for scripts.

Exit codes: 0 done, 1 refused or problems found, 2 misused, 3 Scenra not running and not started, 4 timed out.

Any program you run can use the command, as it can edit your files anyway. A web page cannot.
