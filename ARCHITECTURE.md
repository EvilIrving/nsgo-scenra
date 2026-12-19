# Scenra architecture

Scenra is a single-window [NSGo](https://github.com/nsgo-dev/nsgo) desktop app built from `scenraview`, which gives other NSGo apps the same editor for Scenra files, as Agio's `chatview` does for conversations. Its title bar holds a Home tab of recent folders, a tab per open folder and a gear opening the settings.

Each folder tab is an editor: a sidebar of the folder's Scenra files, the file shown on a canvas, and an assistant whose coding agent designs by writing those files, its composer floating at the bottom. A file holds designs of screens, one component or flow charts, never two kinds.

## Code map

| Path | Responsibility |
| --- | --- |
| `flowfile/` | The Scenra file format: parsing, canonical formatting and edits. Its package comment is the format's reference. |
| `scenraview/` | The `Editor` of a folder and its views: `Window`, or the `Header`, `Sidebar`, `Workspace` and `Assistant` a host lays out. |
| `scenraview/editor.go`, `folder.go`, `diagram.go`, `mockup.go` | The open folder and its scan, the document and its history, the flow chart, and drawing and playing designs. |
| `scenraview/outlet.go`, `layout.go` | Designs filling others' outlets, and the folder laid out unseen for agents. |
| `scenraview/assistant.go`, `chat.go`, `server.go`, `control.go`, `check.go` | The folder's conversations and their transcript and composer, the MCP server telling agents what the user sees, the control server a host's own clients drive, and problems told without an editor. |
| `scenraview/model.go` | The interface a host draws 3D models through, and turning them on the canvas. |
| `scenraview/showcase.go`, `cover.go`, `preview.go`, `thumbnail.go` | Read-only drawings: components together, a project drawn small, previews and thumbnails. |
| `scenraview/locales/` | The views' messages. |
| `cmd/scenra/` | The app: window, tabs, Home tab, menu, settings, agents, statistics, a demo build for screenshots, QuickLook extensions and its own `locales/`. |
| `cmd/scenra/models/` | 3D models drawn with Kiln, for the app, and the `kiln` link it gives agents. |
| `cmd/scenra/cli/` | The `scenra` command line, which acts on the running app through its control server or checks files without it. |
| `cmd/scenra/resources/skills/` | `scenra`, teaching agents the format anywhere, `scenra-app`, teaching them the app's server, and `scenra-3d`, teaching built-in 3D modelling and display with format references generated from the linked Kiln. Kiln's own skill comes from the linked Kiln, as `kiln skill` prints it. |
| `tools/iconsgen/` | Generates the Lucide icon names `flowfile` accepts and the map `scenraview` draws them from. |
| `docs/public/` | The user guide, the same pages in `en/` and `zh/`, which nsgo.dev renders from `main` at /scenra/docs/. |
| `.github/screenshots/` | The READMEs' screenshots, the music project the demo build shows in them and the script retaking them on macOS. |

## Boundaries

- `flowfile` never imports NSGo, so the format stays testable on its own.
- `scenraview` is product-neutral: the host gives it the Agio backend, the server and skills, its toaster and storage prefix. Menus, settings, statistics and the window stay in `cmd/scenra`.
- `scenraview` ships no app catalog, so it never sets the app's languages; it reports right clicks so a host can open menus of its own.
- The assistant is a coding agent run through [Agio](https://github.com/nsgo-dev/nsgo-agio), not a model client of Scenra's own, so it brings the user's accounts and can read the project's code.
- Only titling a new conversation asks a model directly, an OpenAI-compatible one the user sets, through Agio's `naming`, since a title needs no agent.
- Agents edit the files with their own tools, as the skill teaches, because plain text is what they edit best. The editor's MCP server tells them what they cannot see.
- The files are the only channel between the user and the agent: sending a message saves the user's changes, and the user cannot edit while the agent works.
- Every change to a document goes through the editor, which records it for undo; what an agent writes in one turn undoes together.
- Files are made by agents, as the skill teaches where each kind goes, or by the command line's `write`, so the editor has no way to make one and ⌘N starts a conversation.
- Scenra's skills ship as resources, not embedded, so agents read them from the app's package; Kiln's skill stays inside the linked Kiln, and agents read it from `kiln skill` only when they need the command line, so it never competes with `scenra-3d`.
- The format's skill names no tool, so it serves agents editing files anywhere.
- User-visible words live in `locales/`, in both languages.
- Statistics never carry document content, messages or paths, and `nsgo dev` builds and test binaries send none.
- 3D models are files of `assets/` drawn in place by [Kiln](https://github.com/nsgo-dev/headless-kiln), which only `cmd/scenra` links, so apps embedding `scenraview` carry no 3D engine.
- Agents author and display 3D models through Scenra's built-in `model` element and server tools (`scenra-3d`). The app's executable is also the `kiln` command line, which agents find on their `PATH`, so Kiln is linked once.

## Core flows

**Assistant turn.** Sending a message saves the documents and sends it to the folder's conversation. The agent asks the server what the user sees, then reads, writes and makes files. The editor polls the open files and reads a changed one into its document as part of the running turn; the server rescans first, so the agent hears of what it just wrote.

**Files.** The app opens a folder from the picker, the Finder or the command line; a file opens its project unless it is already open. A folder without Scenra files but with a `design/` folder shows that project, while the assistant still works in the folder opened, so it reads the code it designs. A document saves in canonical form, dropping hand-written `#` comments.

**Statistics.** Release builds send an Umami pageview at start, an event per message and heartbeats while the user works. A queue on its own goroutine posts them and drops failures.

## Data and state

- Documents live only in the folder's files; transcripts stay in the agents' own sessions.
- NSGo's private storage on the device keeps the settings (including added providers and their API keys), the window's frame, open tabs, recent folders, each folder's resumable conversations, the last agent choices and the random statistics ID.

## Verification

`go tool nsgo test` drives `scenraview`'s views and the app headless against a scripted Agio driver whose agent writes files and calls the server, and covers the format and the skill's coverage of it. Real agents need manual review. Check layout and platform behavior by hand with `go tool nsgo dev cmd/scenra`, or with `go tool nsgo test -target macos`.

## Subjects

| Document | When to read |
| --- | --- |
| [`flowfile` package comment](flowfile/) | Changing the Scenra file format |
| [Projects](docs/architecture/projects.md) | Changing how a folder's files, components, outlets, pictures, catalogs or variables fit together |
| [Editor](docs/architecture/editor.md) | Changing tabs, saving, the canvas, playing designs, the assistant or the server |
| [3D models](docs/architecture/models.md) | Building or changing the `model` element, how Kiln is linked or how agents make 3D objects |
| [Command line](docs/architecture/cli.md) | Changing the `scenra` command, the control server or how it finds the app |
