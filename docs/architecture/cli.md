# Command line

`scenra <command>` acts on the running app, so what it asks shows in the window at once, or checks files without it. It is the app's own executable: `main` hands a known command to `cmd/scenra/cli` before `nsgo.Run`, since NSGo's `commands:` cannot take the app's name.

## Reaching the app

- The app runs a second loopback MCP server, `scenraview`'s `Control`, beside the agents' one.
- Agents never get its address or token, as Agio lists a server's tools to every caller, so tools that change what the user sees stay out of their reach; the agents' tools answer through both from one implementation.
- Each window publishes a session file of its process, URL, token and whether it is a development build, under the user's configuration folder in `<app id>/control`.
- The folder is the user's alone and the file is written whole before it gets its name. NSGo's data folder would do, but no API gives it outside a running app.
- The app removes its file as the window closes; a client removes those whose process is gone, tries the rest, those of its own kind of build first, and takes no answer from any as Scenra not running.
- Any process of the user may drive the window, the commands agents run included, as they may write the files anyway. A page in a browser cannot: it knows no token, and the server refuses other origins.

## Starting the app

- A command needing the app starts it when no session answers, unless `--no-launch`, and waits up to 15 seconds for its session: through Launch Services on macOS, behind other apps (`open -g`) for every command but `open`, and as a process of its own elsewhere.
- `open` sends its path through the control server rather than the launch, so it reports whether the path opened.
- Only `open` brings the window to the front; other commands change the window where it is.
- NSGo keeps no single instance on macOS, so the installed app's executable run from a terminal, not by launchd, hands its paths to the installed Scenra answering through `open -b` and exits instead of opening a second window. Development builds start as `nsgo dev` runs them.
- On Windows and Linux, `nsgo.LaunchFiles` opens folders named at launch as well as files, which NSGo's own scan leaves out, and never a command's arguments; `folders: true` registers the app for folders with the system.

## On the PATH

- Linux packages link `/usr/bin/scenra` to the app already.
- On Windows NSGo's console companion, `Scenra.com`, which a console finds before `Scenra.exe`, runs the app with the console's streams and exit code, and the installer puts the app's folder on the user's Path; store builds have neither.
- macOS puts no app's executable on the PATH, nor do NSGo's install script and disk image, so the app menu's Install Command Line Tool… links `~/.local/bin/scenra`, which needs no administrator, to the executable.
- It replaces only its own link or one going nowhere, refuses a copy macOS translocated, which moves on each start, and warns when the login shell's PATH lacks the folder.

## Naming the tab

- A call names its tab by ID, by folder, by a file in it, by the working directory, or else acts on the tab shown, and the deepest folder holding a path wins.
- The server decides, comparing paths with their links resolved, since a tab's ID hashes its folder as opened and `/tmp` is `/private/tmp` on macOS.
- A call ends once its tab closes instead of waiting for its caller to give up, as the editor's scope drops the work posted to it; this holds for agents too.
- Reading a hidden tab lays it out as the shown one, since hidden tabs stay laid out.

## Changing the window

- `show`, `select`, `zoom` and `set` act through tools only `Control` serves, over the editor's exported setters the menus use too, then show the tab they changed without bringing the window forward.
- `select` fails on an element or node the file lacks, as a script would otherwise not learn its selection was dropped.
- `set lang` takes only a language the project has messages in, since the editor shows the app's otherwise.

## Editing

- `write` has the app write a file as an agent's does, so the file shown takes it at once as a change undo reverts, and a new file where the sidebar lists it shows. A file written otherwise reaches the window within a second, and one made outside an agent's turn does not open.
- It refuses while the file shown has unsaved changes, which the editor keeps over the file until they are saved, and while an agent works, whose turn would undo the write with its own; `--force` saves the changes first and writes anyway.
- It writes only Scenra files of the tab's project, links resolved, and only what parses, and answers the file's problems as `view` tells them. A path is the working directory's when the file or its folder is there and no flag names the tab, else the project's.
- `save`, `undo` and `redo` act on the file shown as the menu does, so undo waits for the agent too.

## Words and results

- Its words are English only, like the tools' descriptions, as it runs before NSGo knows the user's language.
- Exit codes tell callers apart: 0 done, 1 refused or problems found, 2 misused, 3 Scenra not running and not started, 4 timed out. `--json` writes what a script reads.
- `check` needs no app: it reports what the server would through `scenraview.Checked`, without layout.
