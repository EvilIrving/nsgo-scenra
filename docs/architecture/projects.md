# Projects

A Scenra project is a folder an agent grows file by file. Everything a design names, other designs, components, pictures, words and shared values, is found by a short name at a fixed place in the folder, so links never depend on where the file using them sits.

## Files

- A file holds designs or flows, never both. Screens or flows seen together, such as a screen's states, share a file.
- Once a file holds several designs or flows, each has an ID that taps, the selection and the server name it by. Element and node keys put that index before their paths.
- A file's first line may give it a display name, or name a message of the catalogs holding one per language, so files read in the user's language while their paths, which links rely on, stay short.
- The first line may also set the gap the editor packs the file's designs apart by, which the agent picks to suit their sizes.

## Layout

- A project is flat: windows and screens the app opens sit at the top, views filling their outlets in `views/`, flows in `flows/` and components in `components/`.
- A file's name alone names it in taps, `in=` and uses, so moving it between those folders breaks nothing.
- Each kind has one place, so the top lists only what the app opens. The first design's `in=` says which kind a file is, and the server tells agents to move a misplaced one.
- A design at the top wins over a view of its name, and a component wins over a design of its name; the server reports both.
- Files group by their names, one `/` splitting a group from the shown name, since a name is the user's language and changes no link. Groups do not nest.
- The scan still finds Scenra files in subfolders of the kind folders; the editor leaves them out and the server tells agents to move them.
- A flow is a workflow of its own, such as checkout, never one screen's: what happens on a screen shows in its design, through taps, outlets and notes.

## Platforms

- A subfolder holding a project, outside the kind folders, is a platform of its own, such as a phone app beside the desktop one.
- A platform keeps only its screens and draws the components, views, pictures, messages and variables it lacks from the projects around it, so platforms share them without copies or symlinks.
- The scan follows no symlinks, which is another reason sharing works by nesting rather than linking.
- The project around a platform reads the screens its views fill. A folder of only shared pieces opens on its first platform.
- The assistant still works in the folder opened and keeps its conversations about every platform.

## Components

- A component is a file of `components/`, drawn by its path there with `use`, so every use follows one file. Any design also draws as a component by its name, so a screen embeds another without a copy.
- A use draws as the component's top element given the use's classes after its own, as React passes `className` to a root, so it lays out where used as its elements written there would.
- A use changes its component only through the elements the component names, as Figma's instances do, so the component's author decides what varies and every other edit still reaches every use.
- The use's attributes carry its changes, so they stay with it in the file. Changes pass into nested components by names, never by element paths, which shift.
- Where uses differ by more than values, the component leaves slots the use fills. Filled elements stay the using file's, keyed and selected there, while the slot lays them out.
- Drawing a component keeps the chain of components around it, which it may not use again, so a card may hold a card but no loop draws forever.
- What a component holds selects the use, since the use is one element of the file using it.
- The server reports uses of missing components, loops by their chain of uses, and fills of no slot.

## Variants and states

- Uses pick a component's variants by ID, applied in order before the use's own changes, so a state is written once in the component.
- `state=` applies a component's `selected:`, `hover:` and `group-*:` classes by rewriting them rather than holding NSGo views in states, which NSGo cannot do for hover or press. A still drawing therefore shows them.
- A box whose tap opens the design holding it, or shows its current tab, counts as selected, so a tab bar marks the screen using it without a version per screen.

## Outlets

- A design may fill a box of another design that names itself an outlet, such as a window's content area, so the window is drawn once and its screens draw only what changes.
- A design filling an outlet draws alone at the size its outlet lays out at. The pane and `Still` learn it by laying the chain of hosts out unseen.
- What each outlet shows is the pane's state, keyed by the outlet, so taps inside a design shown there name its own file.
- A close naming a host closes that layer: an outlet goes back to what it showed, and a closed window forgets its outlets, as a window opens afresh.

## Pictures, words and values

- Pictures are files of `assets/`, named by their path there, so the folder carries them. Custom `.ttf` and `.otf` font files in `assets/fonts/` travel beside them and register with NSGo once per content hash across editor and `Still` draws.
- When a folder opens its `design/` project, the project and its nested platforms also inherit pictures and fonts from the opened folder's `assets/` unless `design/assets/` overrides them, so repositories share their art and fonts without copies or `../`.
- The scan reads their bytes, up to a size, because NSGo refuses to load files from the device.
- Clips are files of `assets/` too, but the scan only notices them change and the canvas plays a video from its file, so a clip costs no memory.
- Every other drawing, covers, thumbnails, previews, `Still` and rendered PNGs, shows its poster instead, since NSGo captures no native player offscreen and a host's files carry no clip.
- 3D models are files of `assets/` too, and what draws them follows the files they are made from; see [3D models](models.md).
- Words in several languages are catalogs of `locales/`, named and matched to the interface's language as NSGo's are, so the app can take them as they are.
- A text names its message by key rather than catalogs naming elements, so the words follow the text through edits.
- Shared values live in `variables.yaml` rather than an NSGo theme file, which has neither modes beyond light and dark nor expressions. A brand or density is a mode, not a copy of the designs.
- Values work out as CSS works out `calc()`, `color-mix()` and relative colors, then draw as an NSGo theme set on each design and element showing modes, so classes name them as they name the theme's.
- `font-sans`, `font-serif` and `font-mono` also extend the theme's Tailwind font families alongside `font-(--name)`.
- NSGo's spacing classes take no tokens, so lengths are written as `(--name)`. Only colors follow light and dark, as a theme's tokens are one for both.
- The **Variables** page only reads the file; the agent edits it.

## Scanning

- The scan reads a project from the local disk or from files a host gives `Still`, which `ProjectFiles` gathers, so a host drawing a project on another machine never repeats the rules of what a project reads.
- The scan runs off the UI's goroutine, skips hidden folders and `node_modules` and stops after a limit, so a large folder stays responsive.
- The scan keeps components, pictures and catalogs alongside the files, so a design redraws as an agent edits any of them.
