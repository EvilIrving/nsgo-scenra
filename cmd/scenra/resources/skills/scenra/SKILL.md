---
name: scenra
description: The Scenra file format (.scenra) of app designs and flow charts, and how a project of them is laid out. Use when asked to design, draw or change an app's screens, interfaces or flows in a .scenra file, or to build its designs in an NSGo app.
---

# Scenra files

Scenra files (`.scenra`) are plain text, and each holds one kind of thing: designs, drafts of how screens of an app look, or flow charts of workflows, such as how an order is paid and shipped, never both. An editor, such as the Scenra app, lists a folder's Scenra files and draws the one open, laying out the designs or flows of a file side by side. A project is a folder of them, each kind in its place, so the user finds everything from the windows and screens the app opens:

- The top of the open folder holds those windows and screens, a design file each, named after it, such as `sign-in.scenra` or `settings.scenra`.
- `views/` holds the views, the designs that fill a box of another design, such as a settings window's pages or a main window's content, each starting with `in=`, as Windows and outlets says, such as `views/settings-theme.scenra`. A design whose first line has `in=` goes there, and one without it at the top.
- `flows/` holds the flow charts.
- `components/` holds the pieces designs share, flat or in nested folders such as `components/buttons/primary.scenra` (`use buttons/primary`).
- `.scenra-board.yaml` at the project root stores spatial board coordinates and section frames (`sections:` and `items:` with `path`, `x`, `y`, `w`, `h`, `section`, `hidden`, `locked`) across designs, components and flows.

An app on several platforms, such as a desktop app and its phone app, keeps one project whose top shares everything but the screens: `components/`, `views/`, `flows/`, `assets/`, `locales/` and `variables.yaml` stay at the top, and each platform's windows and screens go in a folder of its own, such as `desktop/main.scenra` and `mobile/tasks.scenra`, which holds those design files alone, never `components/`, `views/` or other folders. The editor shows each platform folder as a project of its own, switched to by tabs atop its list, and marks each screen with its device icon, so never add a platform or device suffix (such as `Desktop`, `Mobile`, `Phone`, `电脑版` or `手机版`) to a screen's file name or display title (`name=` or its `locales/` message)—write `Main menu` (`主菜单`), not `Main menu · Desktop` (`主菜单 · 电脑版`). Its screens use the shared components, fill their outlets with the shared views and tap into them by name as if they were their own. A platform's screens may share names with another's, and a screen hides a shared view of its name from its platform, so give a view a name no screen of the platforms it fills has, and disambiguate a platform-specific view or component by its file name when needed, such as `views/mobile-settings.scenra` or `components/mobile-nav-bar.scenra`, grouping its display title with `/` rather than adding a device suffix; a view's `in=` names its host's file alone, such as `in="main#content"`. Move a project that grows a second platform this way: its screens into the first platform's folder, the rest staying at the top.

Let a design show what happens on it, as the user sees it there: taps opening the screens it leads to, outlets showing a window's pages inside it, as Windows and outlets says, and notes on elements for what the drawing cannot show, such as when a block appears. Never draw a flow for one screen. A flow is a workflow of its own, a process that spans screens or runs without them, such as checkout or an agent working on an issue, in `flows/`, named in English for what it does, such as `flows/checkout.scenra`, never after a screen; the editor lists flows in a tab apart from designs, and a design's note may name the flow it starts. Draw one design or one flow in a file: give another screen, a screen's other state or another flow a file of its own, and put several designs or several flows in one file only when the user asks for them together. Designs and components may live in nested folders under the project root or `components/` (such as `orders/detail.scenra` referenced by `tap="open orders/detail"` or `components/buttons/primary.scenra` referenced by `use buttons/primary`), while `..` traversal, absolute paths and hidden segments are rejected; keep views directly in `views/` unless grouped by name. Group files generously with `/` in their display names (`name=` or its `locales/` message) instead of leaving a flat list. Whenever a project has more than a handful of screens, views, components or flows, organize related files into clear functional groups with one group and `/`, such as `design name="Orders/Order detail"` or `Combat/HUD` and `Town/Merchant` (`战斗/HUD`, `城镇/商人`): the editor lists each file under that group by the rest of its name, so never repeat the group in it (write `Settings/Workflows`, not `Settings/Settings · Workflows`) and never append a platform or device suffix (the editor already sorts by platform tab and device icon). Groups do not nest, so write one `/` at most. Flows, views and components group by `/` in their names too, each kind in a tab of its own, so name a view after its window, such as `Settings/Theme`. When the user only wants a flow chart, make only a flow file, still in `flows/`. Put the pieces several screens share, such as a tab bar, a navigation bar or a card, in `components/` (flat or in nested subfolders, such as `components/nav/item.scenra`); group them by name as designs are, such as `component name="Forms/Text field"`, and the editor lists each group's components together. Put the pictures designs show in one folder, `assets/`, beside it, the words of designs in several languages in `locales/`, and the colors, lengths and modes designs share in `variables.yaml`. Make a folder of screens at the top for a platform, as above, or to organize related designs.

## Working on files

1. Read the files and edit them, or make new ones in the folder, with your own file tools. Change only what the request needs, keep the IDs and files that exist and never invent screens or nodes the user did not ask for without saying so.
2. Say briefly what you changed. Keep labels short and put detail in notes. By default, support both light and dark mode in every design and component, and keep interface copy in `locales/` catalogs for the user's language and English (`en.yaml`)—or `en.yaml` alone when the user writes in English.

When the editor tells you what the user sees and reports the problems of the files, as the Scenra app's MCP server does, the scenra-app skill says how to ask it; the problems it reports are those this skill names. Without an editor, a check tool your host gives, if any, reports the same problems, except how the designs lay out; run it after writing the files.

The editor saves files in their canonical form, which drops `#` comments, so do not keep notes in them.

When a design or flow is about code at hand, read the code first and draw what it actually does, naming the files behind a step in its note when that helps.

When asked to build designs in an NSGo app, read [references/nsgo.md](references/nsgo.md) for the components each one becomes.

## The scenra command

When `command -v scenra` finds the Scenra app's command line, use it beside your file tools; `scenra help <command>` tells a command's flags.

- `scenra check <file or folder>...` reports the problems the editor would, except layout, without the app; run it after writing files when no editor reports them.
- While the app has the folder open, `scenra view` tells what the user sees and selected and the problems, layout included; `scenra layout <file>` and `scenra image <file>` give the real frames and a PNG, as the scenra-app skill's tools do.
- `scenra show <file> --design <id>` and `scenra select <file> --element <path>` show the user what you made, without bringing the window to the front; only `scenra open <path>` does.
- `scenra write <file> < source` has the app write a file, which then shows at once, a new one opened. It refuses while the user has unsaved changes there, which the editor keeps over anything written to the file until they save, so ask them to save, or pass `--force` once they agree to have their changes saved first; it refuses too while an agent of the app works, so wait for it. When you are that agent, write with your own tools instead.
- `scenra import <input.fig|input.json> [outDir] [--vars <variables.json>] [--extract-vectors] [--json]` imports a Figma `.fig` archive or REST JSON document into a Scenra project, writing screens, components, `variables.yaml`, `motion.yaml`, `.scenra-board.yaml` and embedded assets (`--vars` attaches Figma REST variables JSON; `--extract-vectors` writes vector nodes to `assets/icons/*.svg` as `image` elements), and prints exact counts and all warnings.
- `scenra tokens import <tokens.json> [projectDir] [--json]` imports W3C DTCG 2025.10 tokens into `variables.yaml`; `scenra tokens export [projectDir] [out.json] [--json]` exports `variables.yaml` back to DTCG 2025.10 JSON (stdout when `out.json` is omitted or `-`).
- Export formats supported by the editor and exporters include PNG, JPEG, SVG and vector PDF (single- or multi-page designs and routed flows).
- Over the Scenra MCP bridge (`scenra mcp`), control clients also expose handoff, audit and file-mutation tools: `get_metadata`, `get_design_context`, `get_variables`, `get_locales`, `get_motion_context`, `get_flow`, `export_assets`, `get_libraries`, `audit_design`, `read_file`, `patch_design`, `patch_flow`, `write_asset`, `move_file` and `delete_file`.

## Format

A file's first line says what it holds: `design`, with `device=` phone (390 by 800 points, the default), tablet (820 by 1080) or desktop (1200 by 760), and optional `width=` and `height=` in points, 100 to 4000, which replace the device's size where the screen needs another, such as `design device=desktop width=1440 height=900` or a long page; `component`, a piece designs share, with `width=`, `width=fill`, `height=`, `device=` and `backdrop=` as Components says, or `flow`, with `direction=down` (the default) to lay it out top to bottom or `direction=right` left to right. Any of these lines may take `name="…"`, the name the editor shows, such as `design name="Sign in" device=phone`; the first line's names the file in place of its file name. Give one when a readable title in the user's language says more than the file name, which stays short and in English. Where the project keeps catalogs, give the line `key=` instead, naming the message that holds the name, group and all, in each language, such as `component key=backButton` with `backButton: Navigation/Back button` in `locales/en.yaml` and `backButton: 导航/返回按钮` in `locales/zh-Hans.yaml`; the editor shows it in its own language as it shows texts, else the line's `name=`.

When the user asks for them together, a file may hold several designs, or several flows, never both: each starts with its own `design` or `flow` line, a blank line after the one before, and then each needs an ID right after the word, letters, digits, `_`, `-` or `.`, unique in the file, such as `design sign-up name="Sign up"`; the editor shows each under its name, or else its ID. A file holds one component. The editor packs a file's designs or flows in rows with the least margin, `gap=` points apart, 80 unless the file's first line sets another from 1 to 2000, such as `design sign-in gap=120`: widen it for large desktop designs or wide flows, and narrow it for small components or a few short flows.

```
# A comment runs to the end of the line; indentation is free.
design device=phone
box class="flex-1 gap-4 p-6 pt-16"
  text key=welcome class="text-3xl font-bold text-foreground"
  box class="h-12 flex-row items-center gap-3 rounded-xl border border-border bg-card px-4"
    icon mail class="size-4 text-muted-foreground"
    text "you@example.com" class="text-muted-foreground"
  end
  box class="h-12 items-center justify-center rounded-xl bg-primary"
    text key=signIn class="font-semibold text-primary-foreground"
  end
  image "Latte art seen from above" class="h-40 rounded-2xl"
  svg "<svg viewBox='0 0 120 40'><path d='M0 32 L30 20 L60 26 L90 8 L120 14' stroke='#d97706' stroke-width='3' fill='none'/></svg>" class="h-16 w-full"
end
```

```
design sign-in name="Sign in" gap=120
box class="flex-1 gap-4 p-6 pt-16"
  text "Sign in" class="text-3xl font-bold"
  text "No account? Sign up" class="text-amber-700" tap="open #sign-up"
end

design sign-up name="Sign up"
box class="flex-1 gap-4 p-6 pt-16"
  text "Create your account" class="text-3xl font-bold"
end
```

```
flow direction=right
node start "Tap Sign in" kind=start
node check "Check password" kind=decision note="Lock after 5 tries"
node home "Show home" kind=end status=done
start -> check
check -> home "valid"
check ..> start "invalid"
a -> b -> c
```

- A design is one element a line, and a `box` holds the lines up to its `end`.
- `node <id> "<label>"` is a step of a flow, with optional `note="…"`, `kind=` task (the default), start, end, decision, data or note, and `status=` todo, doing, done, blocked or skipped, when the chart tracks progress; skipped fades the step.
- `a -> b "label"` connects nodes, `a ..> b` dashed for optional or indirect links, and `a -> b -> c` chains them. An edge may name nodes no line declares; they take their ID as their label.
- Node IDs are letters, digits, `_`, `-` or `.`, unique in their flow; each flow of a file has its own nodes, and edges join nodes of their own flow.
- The file's name is its title: there is no title line.
- Quote a value with spaces or quotes in it; inside quotes, write `\"` for a quote, `\\` for a backslash and `\n` for a new line, such as `text "Say \"hi\""`.

Use `kind=start` and `kind=end` for entry and exit points and `kind=decision` for branches, with the answers as edge labels.

## Designs

A design is drawn with a few primitives, an element a line, each styled with Tailwind CSS 4 classes in `class="…"`:

- `box`: a rectangle laying out what it holds, a column unless its class has flex-row: with classes, any bar, panel, card, button, field, pill, circle or line; `glass="…"` draws Liquid Glass (`regular`, `clear` or `none`, with optional `interactive`, such as `glass=regular` or `glass="clear interactive"`) over what sits behind it, paired with `backdrop-blur-*` and a translucent `bg-*` tint as a fallback where Liquid Glass is unavailable; `mask="…"` clips it by linear progress (`bottom`, `top`, `left` or `right` `<0-100>%`, such as `mask="bottom 65%"`) or radial clock sweep (`sweep-cw` or `sweep-ccw` `<0-100>%` or `<0-360>deg` with optional `from <0-360>deg`, such as `mask="sweep-cw 35%"`, or `none`)
- `text`: its text, which wraps; size, weight and color it with classes; `key="…"` shows a message of `locales/` instead, as Languages says
- `rich`: a paragraph holding inline `span` lines up to its `end`, which wrap together with the block's text classes
- `span`: inside a `rich` block, an inline run of text styled with `class="…"`, optional `tap="…"` and `note="…"`, and `key="…"` for a `locales/` message in place of its text
- `icon`: a built-in Lucide icon or a custom SVG icon from `assets/icons/`, sized with `size-*` and colored with `text-*` (see icon namespaces below)
- `image`: a picture its text describes: the one `src="…"` names, a file of `assets/` such as `src="assets/latte.jpg"` or a URL, or else a placeholder; `rendering="…"` sets scaling (`smooth` by default, or `pixelated` for crisp nearest-neighbor pixel art); `slice="…"` sets 1, 2 or 4 non-negative pixel insets for 9-slice scaling (such as `slice="8"`, `slice="8 12"` or `slice="8 12 8 12"`), scaled by optional `slice-scale="…"` (positive multiplier, default `1`); `repeat="…"` tiles the image across its bounds (`both`, `x` or `y`), scaled by optional `tile-scale="…"` (positive multiplier, default `1`); `mask="…"` clips it by linear progress or radial clock sweep as on `box`; size and fit it with classes (`object-cover`, `object-contain`, `object-fill`, `object-none`, `object-scale-down`, and `object-*` positioning); see Pictures
- `video`: a clip its text describes, such as a 3D model's turntable: the one `src="…"` names, a file of `assets/` ending in `.mp4`, `.mov` or `.m4v` such as `src="assets/mug-turntable.mp4"`, which the editor plays muted and repeating without controls, or else a placeholder; `poster="…"` names the picture, as an image's `src` does, that previews, thumbnails and rendered PNGs show in its place, so give every clip one; size and fit it with classes as an image; see Pictures
- `model`: a 3D object its text describes, drawn from its file whole and over whatever is behind it: the one `src="…"` names, a file of `assets/` ending in `.cad.yaml`, `.sculpt.yaml`, `.assembly.yaml`, `.scene.yaml`, `.glb`, `.gltf`, `.obj` or `.stl` such as `src="assets/models/mug/mug.assembly.yaml"`, or else a placeholder; `camera="…"` sets where it is seen from as the degrees around it, 0 in front and 90 at its right, and above it, such as `camera="35 20"`, the default; `scene-camera="…"` picks a named camera inside a `*.scene.yaml` or glTF model; `spin="…"` turns it in the editor by that many degrees a second, such as `spin=30`, while still drawings show it at its camera; `lighting="…"` (`auto`, `studio` or `scene`), `shading="…"` (`lit`, `clay`, `wireframe` or `normal`), `sky="…"` (`true` or `false`), `grid="…"` (`true` or `false`) and `floor="…"` (`true` or `false`) configure lookdev; `isolate="…"` and `hide="…"` filter scene object IDs apart by spaces; `params="…"` (space-separated `key=number` pairs) and `seed="…"` override CAD, sculpt or assembly parameters; `anim="…"` plays a `*.cutscene.yaml` file in `assets/` live on the canvas and poses it at `anim-time="…"` seconds in stills. Size it with classes, as it is `h-40` unless they say otherwise. The editor draws it again as its file or one it is made from changes, and the user may turn it, which changes its `camera`, so keep the one the file has. When asked to make, edit or review a 3D model, load the `scenra-3d` skill and write its source files under `assets/models/<name>/`; for tasks outside built-in display and authoring (such as reference fitting, rigging, spritesheets, turntable/cutscene videos, path tracing, exports or free asset libraries), use the `kiln` command line, run `kiln skill` first, and follow the skill it prints.
- `svg`: any drawing, such as a chart, a logo or an illustration: its text is an SVG document, quoted with single quotes inside, sized by its class or else its viewBox
- `use`: the component its text names, a file of `components/`, or else the design or view of that name, drawn as the component's element, its classes added; see Components
- `slot`: inside a component, a box holding what a use's `fill` supplies, or else its own fallback elements; takes `glass="…"`
- `fill`: inside a `use`, what the named (or default) slot of its component renders, holding elements up to `end`
- `scroll`: a scrolling container holding elements up to `end`, with `axis="…"` (`y`, `x` or `both`), `snap="…"` (`none`, `page`, `start` or `center`), `scrollbar="…"` (`auto`, `always` or `hidden`) and `sticky="…"` (`true` or `false`)
- `chart`: a data chart, with `type="…"` (`line`, `area`, `bar`, `stacked`, `grouped`, `hbar`, `pie`, `donut`, `scatter`, `heatmap`, `radar`, `sankey`, `treemap` or `sparkline`), `src="…"` (data file under `assets/`, such as `.csv`, `.tsv` or `.json`), `data="…"` (inline CSV or JSON), `x="…"`, `y="…"`, `series="…"`, `legend="…"` (`true`, `false`, `top`, `bottom`, `left`, `right` or `none`), `grid="…"`, `axes="…"`, `tooltip="…"`, `smooth="…"` (`true` or `false`), `inner="…"` (`0` to `1` or `0%` to `100%`) and `colors="…"`
- `table`: a data table, with `columns="…"`, `rows="…"` (inline CSV or JSON), `src="…"` (data file under `assets/`), `striped="…"`, `sortable="…"` (`true` or `false`), `selectable="…"` (`none`, `row`, `multi` or `cell`), `pinLeft="…"` and `pinRight="…"` (column counts)
- `calendar`: a date picker or month calendar, with `mode="…"` (`single`, `range` or `month`), `selected="…"` (`YYYY-MM-DD`, `YYYY-MM` or range), `months="…"` (`1` to `12`) and `weekStart="…"` (`mon` or `sun`)
- `map`: a map view, with `center="…"` (`lat,lng`), `zoom="…"` (`0` to `22`), `pins="…"`, `route="…"` and `theme="…"` (`light`, `dark` or `muted`)
- `overlay`: a floating layer holding elements up to `end`, with `kind="…"` (`sheet`, `dialog`, `popover`, `drawer` or `toast`), `open="…"` (`true` or `false`), `side="…"` (`bottom`, `left`, `right`, `top` or `center`) and `trigger="…"` (element name or ID)
- `switch`: a toggle switch control, with `key="…"`, `label="…"`, `checked="…"` (`true` or `false`), `disabled="…"` (`true` or `false`) and `variant="…"`
- `slider`: a range slider control, with `key="…"`, `value="…"`, `label="…"`, `min="…"`, `max="…"`, `step="…"`, `disabled="…"` (`true` or `false`) and `variant="…"`
- `input`: a text input control, with `key="…"`, `value="…"`, `label="…"`, `placeholder="…"`, `disabled="…"` (`true` or `false`), `variant="…"` and `multiline="…"` (`true` or `false`)
- `select`: a dropdown select control, with `key="…"`, `value="…"`, `label="…"`, `placeholder="…"`, `options="…"` (JSON array, `|`- or `,`-separated), `disabled="…"` (`true` or `false`) and `variant="…"`
- `checkbox`: a checkbox control, with `key="…"`, `label="…"`, `checked="…"` (`true` or `false`), `disabled="…"` (`true` or `false`) and `variant="…"`
- `radio`: a radio group control, with `key="…"`, `value="…"`, `label="…"`, `options="…"`, `disabled="…"` (`true` or `false`) and `variant="…"`
- `segmented`: a segmented control, with `key="…"`, `value="…"`, `label="…"`, `options="…"`, `disabled="…"` (`true` or `false`) and `variant="…"`
- `progress`: a progress bar or ring, with `key="…"`, `value="…"`, `label="…"`, `min="…"`, `max="…"`, `ring="…"` (`true` or `false`) and `variant="…"`
- `avatar`: a user avatar, with `key="…"`, `src="…"` (picture path under `assets/` or URL), `label="…"` (name or initials) and `variant="…"`
- `box` with `outlet="…"`: a place designs of other files fill; see Windows and outlets

Draw any interface with them, as a designer draws in Figma: buttons, fields, switches, tabs, cards, lists, charts and navigation are boxes, texts, icons and SVG shaped by classes, with exactly the look the app needs. Make designs look like a finished product, with a clear hierarchy, consistent spacing and realistic content, not wireframes.

Layout is flexbox: a box is a column unless flex-row, children stretch across it, flex-1 fills the rest, and absolute with top-*, left-*, right-* or bottom-* places a box over its parent, as a badge or a floating button. Classes cover sizes (w-*, h-*, size-*, w-full, w-1/2), spacing (p-*, gap-*, m-*), colors (bg-*, text-*, border-*, with /opacity such as bg-black/40, and any value as bg-[#0f172a]), the palette (zinc, slate, blue, amber, emerald, rose and the others, 50 to 950), corners (rounded-*, rounded-full), borders, shadows (shadow-sm to shadow-2xl), gradients (bg-linear-to-br from-indigo-500 to-pink-500), opacity, overflow-hidden, text (text-xs to text-6xl, font-medium, font-bold, leading-*, tracking-*, text-center, truncate, line-clamp-2, uppercase), `dark:*` overrides (such as `dark:bg-zinc-900` or `dark:text-amber-400`) and theme colors that follow light and dark mode (bg-background, text-foreground, bg-card, bg-primary, text-primary-foreground, bg-muted, text-muted-foreground, border-border). Extended surface utilities cover continuous corners (`squircle`, `rounded-squircle`, `squircle-none`), border stroke placement (`stroke-inside`, `stroke-center`, `stroke-outside`) and procedural grain overlays (`noise`, `bg-noise`, `noise-sm`, `noise-md`, `noise-lg`, `noise-[<alpha>]`, `noise-none`). Responsive breakpoint prefixes (`sm:`, `md:`, `lg:`, `xl:`, `2xl:`, `max-*` and arbitrary widths) resolve against the design's artboard width rather than the host window width.

The design is its size, the device's or its own, and clips what overflows; change `width=` or `height=` when the content needs room or the user asks for a screen size; give the main box flex-1 to fill it, and draw the status bar, navigation bars and tab bars yourself where the app has them. The design is the screen's frame, drawn on bg-background with an outline and the device's corners: shape it with `class="…"` on its line, such as `design device=desktop class="bg-zinc-50"` for another background or `class="rounded-none border-0"` for a frameless window, rather than with a box drawing a second background, border or corners inside it. Likewise, a component whose `backdrop=` gives what it sits on leaves that color off its own elements.

An icon takes the name of any Lucide icon (lucide.dev), by its current name or an older one such as home or alert-circle; common ones are house, search, bell, settings, user, users, circle-user, mail, message-circle, message-square, phone, send, inbox, heart, star, bookmark, share-2, link, paperclip, image, camera, video, mic, music, play, pause, calendar, clock, map-pin, navigation, compass, globe, shopping-cart, shopping-bag, store, credit-card, wallet, gift, tag, package, truck, file, file-text, folder, download, upload, cloud, plus, minus, x, check, pencil, trash, copy, funnel, sliders-horizontal, list, layout-grid, layout-dashboard, menu, ellipsis, ellipsis-vertical, chevron-right, chevron-left, chevron-down, chevron-up, arrow-right, arrow-left, arrow-up, arrow-down, external-link, refresh-cw, rotate-ccw, log-in, log-out, lock, key, shield, eye, eye-off, info, circle-alert, triangle-alert, circle-check, circle-x, circle-question-mark, chart-bar, chart-line, chart-pie, activity, trending-up, trending-down, zap, sparkles, flame, award, trophy, target, sun, moon, wifi, battery, smartphone, monitor, qr-code, scan, book, briefcase, building, coffee, utensils, car, plane, bike, dumbbell, headphones, graduation-cap. Project SVG icons placed under `assets/icons/` (optionally grouped in pack folders such as `assets/icons/sf/star-fill.svg` or `assets/icons/mat/home.svg`) resolve via `custom:<name>`, `sf:<name>`, `mat:<name>` (or `<pack>/<name>` and `assets/icons/...svg`); bare names check `assets/icons/<name>.svg` first and fall back to Lucide, while `lucide:<name>` always selects built-in Lucide. Draw a logo, a chart or an illustration with svg.

### Design defaults

Unless the user asks for another style, density or palette, keep designs clean with these defaults:

- **Light and dark mode in one design**: build every screen and component to work in both light and dark mode in a single file—never duplicate a design or component for light and dark, and never add light/dark variants. Prefer the project's variables and theme colors (`bg-background`, `bg-card`, `bg-muted`, `text-foreground`, `text-muted-foreground`, `border-border`, `bg-primary`, `text-primary-foreground`), and pair any fixed palette color with `dark:*` (such as `bg-amber-50 dark:bg-amber-950/40` or `text-amber-700 dark:text-amber-400`) so both appearances stay legible.
- **Multilingual by default**: put interface labels in `locales/` catalogs and reference them with `key=`—providing both the user's language and English (`en.yaml`), or `en.yaml` alone when the user writes in English; keep sample data such as names, emails or prices inline.
- **No boxes inside boxes**: avoid nested cards, redundant borders and extra dividers; separate groups with alignment and spacing instead.
- **No filler copy**: leave out taglines, subtitles, secondary labels and explanatory text that restate a heading or explain the interface unless requested.
- **90:10 color ratio**: keep roughly 90% of the screen in neutral surfaces and text and reserve one accent color (`bg-primary` or a single palette hue) for the primary action or key status.
- **Calm surfaces**: avoid gradients, saturated or neon fills and heavy shadows by default.
- **Generous whitespace**: give sections room to breathe for the target device and task; leave space empty rather than filling it with decoration.
- **Clear type hierarchy**: use a small, consistent set of sizes and weights—headings bolder and darker, body regular or medium, metadata smaller and muted—avoiding harsh pure black on white.
- **Standard spacing scale**: stick to Tailwind's 4pt spacing steps (`p-2`, `p-4`, `p-6`, `gap-2`, `gap-3`, `gap-4`, and `1.5` only for compact controls); never use arbitrary pixel spacings such as `p-[7px]` or `gap-[13px]`.
- **Scaled corners and uniform icons**: size corner radii to the element's scale (`rounded-md`/`rounded-lg` for buttons and fields, `rounded-xl`/`rounded-2xl` for cards and dialogs), and give sibling icons a uniform `size-*` (such as `size-4` or `size-5`) so rows stay aligned.
- **Reveal secondary actions by intent**: do not repeat edit, copy or delete buttons on every row. Keep resting rows clean; reveal row actions with `group` and `opacity-0 group-hover:opacity-100` (using `variant hover state=hover`, or one row with `state=hover` to show it) and note the hover behavior in `note=` when helpful.

## Pictures

Keep every picture a design shows in `assets/` at the top of the open folder, as a PNG, JPEG, GIF, WebP or `.svg` file, and name it by its path there: `image "Latte art seen from above" src="assets/latte.jpg" class="h-40 rounded-2xl"`. Fit non-tiled pictures with `object-cover` (the default), `object-contain`, `object-fill`, `object-none` or `object-scale-down`, plus `object-*` positioning (such as `object-top` or `object-center`). Add `rendering=pixelated` for low-resolution pixel-art sprites or icons so they scale with nearest-neighbor sampling instead of blurring. Add `slice="8"` (or 2/4 pixel insets) with optional `slice-scale=2` to stretch UI frames, panels or buttons as 9-slice images without distorting corners or borders. Add `repeat=both` (or `x`, `y`) with optional `tile-scale=2` to tile stone, parchment or pattern textures across an element's bounds without stretching. Keep custom `.ttf` and `.otf` font files in `assets/fonts/` so the editor and `Still` register them automatically; name their families in `variables.yaml` (`font-sans`, `font-serif`, `font-mono`, or a custom variable used via `font-(--name)`). When a repository keeps its Scenra project in `design/`, designs there (and in its nested platform folders) also inherit pictures and fonts from the repository root's `assets/` under the same `assets/...` path—with `design/assets/` taking precedence on the same path—so reference existing files under the repository's `assets/` directly without copying them into `design/assets/` or using `../`. When the user gives you another picture, or the code at hand keeps one outside `assets/`, copy it into `assets/`, in folders such as `assets/products/` as they grow, under a short English name, rather than pointing at it where it is: the editor shows only pictures in `assets/`, so the folder keeps working wherever it moves. Use a URL only for a picture that stays online. Without a picture, leave `src` out: the editor draws a placeholder its text describes, so write the text as what the picture shows. Never write a picture's path you have not made. Keep clips in `assets/` too, as MPEG-4 or QuickTime files, and show them with `video "The mug turning" src="assets/mug-turntable.mp4" poster="assets/mug.png" class="h-40"`, its poster a still of the clip such as its first frame. The editor reports the pictures images cannot show and the clips videos cannot play.

Elements are named by their paths: an element's index among its siblings at each level from 0, joined by dots, so 1.0 is the first element the second top-level element holds of its design, which it names by its ID in a file of several.

## Languages

By default, keep every design's interface words as messages in `locales/` at the top of the open folder, a YAML file per language named by its BCP 47 tag as NSGo's catalogs are: include the user's language and English (such as `locales/zh-Hans.yaml` and `locales/en.yaml`), or keep `locales/en.yaml` alone when the user writes in English. Each file maps keys, a letter then letters, digits and `_`, to messages, and each text names the key of its message instead of its words: `text key=signIn class="font-semibold text-primary-foreground"`. The editor shows texts in the language of its own interface, from the catalog that suits it best, else English's, as an NSGo app matches its catalogs, so an app built from the designs takes the catalogs as they are.

```
# locales/en.yaml
signIn: Sign in
welcome: Welcome back

# locales/zh-Hans.yaml
signIn: 登录
welcome: 欢迎回来
```

- Give every message in every catalog; a text whose message the catalog shown lacks shows its own words, as in `text "Sign in" key=signIn`, else English's message, else its key.
- Give a component's texts keys, and change them where it is used with `<name>.key="…"`, as Components says.
- Name designs, components and flows by `key=` on their first line too, putting the `/` group in each language's message (such as `Town/Merchant` and `城镇/商人`) and omitting platform or device suffixes, so the sidebar and captions follow the language as the texts do.
- Keep realistic sample data (such as names, emails, dates or prices) as inline text rather than catalog keys unless it needs translation.
- The editor reports keys a catalog lacks and catalogs it cannot read.

## Variables

Keep the values designs share, such as the brand's colors, spacing and radii, as variables in `variables.yaml` at the top of the open folder, as Figma's and Sketch's variables, when the user asks for a design system, a theme, tokens, brands or modes, or when the same values repeat across files: a change there reaches every design. Each variable is a theme color or token classes name: a color `brand` draws with `bg-brand`, `text-brand/60` or `border-(--brand)`, as `bg-primary` does, and a length or number `gutter` with `p-(--gutter)`, `gap-(--gutter)` or `rounded-(--radius)`.

```
# variables.yaml
modes:
  brand: [coffee, tea]             # the first of each axis shows by default
  density: [comfortable, compact]
variables:
  hue:
    coffee: 55
    tea: 150
  brand:                           # a value of each mode
    light: oklch(0.55 0.15 var(--hue))
    dark: oklch(0.78 0.13 var(--hue))
  brand-foreground: white
  accent: shades(#2563eb)          # accent-50 … accent-950 too
  surface: color-mix(in oklch, var(--brand) 8%, var(--background))
  gutter:
    default: 16px
    compact: calc(var(--gutter-base) * 0.75)
  gutter-base: 16px
  space:                           # a group: space-sm, space-md
    sm: 8px
    md: 16px
  radius: 10px
  font-sans: Inter, sans-serif
  font-serif: Noto Serif SC
  font-mono: JetBrains Mono
```

- A value is a CSS value: a color by hex, a Tailwind color such as `amber-500`, `rgb()`, `hsl()`, `oklch()`, `oklab()`, a relative color such as `oklch(from var(--brand) calc(l + 0.1) c h)`, or `color-mix()`; a length in `px` or `rem`, or a number, worked out with `calc()`, `min()`, `max()`, `clamp()` and `round()`; or words, such as a font family. Quote a hex color, as `#` starts a YAML comment. `font-sans`, `font-serif` and `font-mono` map directly to the `font-sans`, `font-serif` and `font-mono` classes, and any custom font variable (such as `font-display`) draws with `font-(--font-display)`.
- `var(--name)` names another variable, or one of the theme's, such as `var(--primary)` or `var(--background)`; `shade(var(--brand), 600)` is a color at the lightness of Tailwind's shade, and a variable whose value is `shades(color)` makes `<name>-50` to `<name>-950` besides itself, as Tailwind's palette.
- A mapping whose keys are names, such as `space:` above, is a group; one whose keys are modes gives a value in each: `light`, `dark`, the modes under `modes:`, several apart by spaces such as `tea dark`, and `default`. The key naming the most modes shown wins. Colors, lengths, numbers, shadows and strings may all change between `light`, `dark` and custom modes as long as each variable keeps one value kind.
- A design, component, element, use or variant shows other modes with `mode="…"`, such as `design mode=tea`, `box mode="tea compact"`, `use card mode=dark` or `variant dense mode=compact`, and `<name>.mode="…"` on a use; everything inside follows, so draw a brand's or density's screens as designs of one file each showing its modes. The editor draws each component beside it in the modes it does not show.
- Keep `dark:` classes for one-off fixed colors; a color that changes with the brand or appearance belongs in a variable.
- The editor reports variables that do not work out in some modes, modes no axis has, and classes that name no variable.

## Components

A component is a piece of interface several designs or components share, drawn once in a file of `components/` at the top of the open folder, so changing it changes every screen using it. Its first line is `component`; the rest is elements, as in a design. The editor draws it bare, outlined, as large as its elements need, so a button shows as a button. Give it `width=` in points for a piece of a fixed width, or `width=fill` for one that fills the width where it is used, such as a list row, a sidebar item or a tab bar, which the editor shows `preview=` points wide, or else at its `device=`'s width, phone unless set: set `preview=` to the width it has in the app, such as `component width=fill preview=224` for a sidebar item, so its spacing and truncation show true. `width=`, `preview=` and `height=` size only the component's own drawing, never its uses, which their classes size. `backdrop="…"` gives the classes of what it sits on in the app, such as `backdrop="bg-zinc-100"` for an item of a grey sidebar, so its look and selected state show as they will; its elements draw over it. Separate layers with `>`, from the bottom, as `backdrop="bg-background > bg-foreground/5"` for a translucent sidebar over the window; one layer without `>` draws over `bg-background`, so translucent colors show right in light and dark mode. `use <name>` draws the component named by its file name in `components/` without `.scenra`: `use tab-bar` draws `components/tab-bar.scenra`. Any design draws as a component too, by the name taps give it, at the top or in `views/`, as its first design draws: `use order-list` draws `views/order-list.scenra` where no component has that name, and changes its elements by their names as a component's use does. Keep `components/` for the general pieces many screens share, which the editor shows together, and use a design or view itself where a screen shows another, such as a page inside a dashboard.

```
# components/tab-bar.scenra
component
box class="flex-row border-t border-zinc-200 bg-white px-2 pt-2 pb-7"
  box class="flex-1 items-center gap-1"
    icon house class="size-6 text-amber-600"
    text "Home" class="text-[10px] font-medium text-amber-600"
  end
end
```

```
# menu.scenra
design
box class="flex-1 bg-zinc-50"
  text "Menu" class="p-5 text-2xl font-bold"
  use tab-bar class="mt-auto"
end
```

- A use is one element: it draws as the component's element at its top, its classes added after that element's, so they win, as React passes `className` to a component's root; `use composer class="w-full max-w-2xl"` lays out as `box class="w-full max-w-2xl"` written there. Give a component one element at its top: one of several draws inside a box with the use's classes. A use takes no end unless it fills slots.
- Make a component of a piece the app's screens repeat, such as their tab bar, or when the user asks for one.
- Components may use other components, and fill their slots with them, never themselves, directly or through others, as `a` using `b` whose fill uses `a`.
- Write a component as a whole, the same on every screen, and leave what pressing it does to the designs: name the elements a use makes tappable and write no `tap=` in it, as Interactions shows.
- Build each component once for both light and dark mode using theme colors or `dark:*` classes—never separate light and dark components or variants.
- The editor lists the components there are and reports uses of missing ones, loops and changes that reach nothing.

### Changing a component where it is used

As in Figma's instances or Sketch's symbols, a use changes the values of its component's elements that have a `name=`, of letters, digits, `_` and `-`, so one component draws every row of a list or every variant of a card:

```
# components/menu-item.scenra
component
box name=row class="flex-row items-center gap-3 py-3"
  box name=badge class="size-10 items-center justify-center rounded-xl bg-amber-100"
    icon coffee name=icon class="size-5 text-amber-700"
  end
  text "Latte" name=title class="flex-1 font-medium"
  text "$4.20" name=price class="font-semibold"
  use tag name=tag
end
```

```
use menu-item
use menu-item title="Cold brew" price="$4.00" icon=zap icon.class="text-sky-700" badge.class="bg-sky-100" row.tap="open cold-brew"
use menu-item title="Matcha" tag/label="New"
use menu-item title="Mocha" tag.class="hidden"
```

- `<name>="…"` replaces the text of the elements of that name: a text's words, an icon's name, an image's description, an SVG document, or the component a `use` draws, swapping it for another. A box has no text.
- `<name>.class="…"` adds classes to theirs, which win over the ones they conflict with, so it recolors, resizes or, with `hidden`, hides them; `<name>.glass="…"` replaces a box's or slot's Liquid Glass effect (`regular`, `clear`, `none`, with optional `interactive`), `<name>.mask="…"` replaces a box's or image's progress or radial sweep mask (`none`, `bottom`/`top`/`left`/`right`, `sweep-cw`/`sweep-ccw`), `<name>.src="…"` replaces an image's or avatar's picture, a video's clip, a model's file or a chart's/table's data file, `<name>.poster="…"` a video's poster, `<name>.camera="…"`, `<name>.scene-camera="…"`, `<name>.spin="…"`, `<name>.lighting="…"`, `<name>.shading="…"`, `<name>.sky="…"`, `<name>.grid="…"`, `<name>.floor="…"`, `<name>.isolate="…"`, `<name>.hide="…"`, `<name>.params="…"`, `<name>.seed="…"`, `<name>.anim="…"` and `<name>.anim-time="…"` configure a model's view, lookdev, filtering, parameters and cutscene animation, `<name>.rendering="…"` replaces an image's scaling (`smooth` or `pixelated`), `<name>.slice="…"` and `<name>.slice-scale="…"` replace an image's 9-slice insets and scale, `<name>.repeat="…"` and `<name>.tile-scale="…"` replace an image's tiling mode and scale, `<name>.key="…"` a text's or control's message, and `<name>.tap="…"` an element's tap. Scroll, data, calendar, map, overlay and control attributes may also be overridden by name: `<name>.axis="…"`, `<name>.snap="…"`, `<name>.scrollbar="…"`, `<name>.sticky="…"`, `<name>.type="…"`, `<name>.data="…"`, `<name>.x="…"`, `<name>.y="…"`, `<name>.series="…"`, `<name>.legend="…"`, `<name>.axes="…"`, `<name>.tooltip="…"`, `<name>.smooth="…"`, `<name>.inner="…"`, `<name>.colors="…"`, `<name>.columns="…"`, `<name>.rows="…"`, `<name>.striped="…"`, `<name>.sortable="…"`, `<name>.selectable="…"`, `<name>.pinLeft="…"`, `<name>.pinRight="…"`, `<name>.selected="…"`, `<name>.months="…"`, `<name>.weekStart="…"`, `<name>.center="…"`, `<name>.zoom="…"`, `<name>.pins="…"`, `<name>.route="…"`, `<name>.theme="…"`, `<name>.kind="…"`, `<name>.open="…"`, `<name>.side="…"`, `<name>.trigger="…"`, `<name>.label="…"`, `<name>.placeholder="…"`, `<name>.value="…"`, `<name>.options="…"`, `<name>.min="…"`, `<name>.max="…"`, `<name>.step="…"`, `<name>.checked="…"`, `<name>.disabled="…"`, `<name>.multiline="…"` and `<name>.ring="…"`. A text set by `<name>="…"` shows in place of its message.
- `<name>.panel="…"` makes them a panel a tab shows, as `panel=` does, and `<name>.note="…"` notes them where the use is: the note is the using file's, as a note on the use itself is.
- `<name>.variant="…"` picks the variants of the component a `use` of that name draws, and `<name>.state="…"` puts the elements in states, as Variants says.
- `<a>/<b>="…"` changes the elements named b of the component the use named a draws, and so on down.
- Every element of a name changes, so give one name to several elements that show one value. Name the elements that vary between uses, and keep the component's own values realistic: they show where a use changes nothing.
- A name is letters, digits, `_` and `-`, and never a reserved word elements take: name, class, glass, mask, tap, panel, note, variant, state, outlet, key, src, poster, rendering, slice, slice-scale, repeat or tile-scale.

### Variants

A component's file declares its states with `variant <id>` lines after its elements, each changing it as a use would, with `class="…"` and its names: the editor draws every variant beside the component, so a switch's on and off, a button's kinds or a row's selected state show at once, as the props of the code to come. Uses pick them by ID with `variant=`, so a change to a variant reaches every use picking it.

```
# components/button.scenra
component
box name=button class="h-10 items-center justify-center rounded-lg bg-blue-600 px-4"
  text "Save" name=label class="font-medium text-white"
end
variant secondary button.class="bg-zinc-100" label.class="text-zinc-900"
variant disabled class="opacity-50"
```

```
use button variant=secondary label="Cancel"
use flow-step variant="doing late" title="Open the PR"
use settings/agent-item switch.variant=off
```

- `variant=` takes one or more variant IDs apart by spaces. The component draws first, then each variant in the order written, then what the use changes itself: the later wins, classes written later over earlier ones and a name's text set again over the one before.
- A variant may start from others of its component with `variant=`, such as `variant late variant=next icon.class="text-rose-600"`, never in a loop.
- `state=` puts the component's element at its top in a state, as pointing at or tapping it would: selected, hover, pressed, disabled or focus. Its `selected:` or `hover:` classes apply, and the `group-selected:` or `group-hover:` classes of what any `group` inside it holds; `state=selected@<name>` puts the elements of that name in it instead, for a component whose top is no group. Write the selected look once with `selected:` and `group-selected:` classes, and give the variant `state=selected` rather than the same classes again: `variant selected state=selected`, then `use tab variant=selected`. A use may write `state=` too; a box whose tap leads to what shows is selected as well.
- Pick a variant rather than writing out its changes on a use: the editor suggests where a use's changes are a variant's, and reports variants a component does not have, variants picking each other in a loop and states that draw nothing.

### Slots

A component leaves room for what each use puts in it with `slot`, as Vue's slots do: a box shaped by its classes, holding up to its `end` what it shows when a use fills nothing there. `slot <name>` names it; `slot` alone is the default slot. A use fills them with `fill <name>`, or `fill` for the default slot, each right after the use and holding any elements up to its `end`, and the use then takes an `end` after its fills:

```
# components/card.scenra
component
box class="gap-3 rounded-2xl bg-white p-4 shadow-sm"
  slot header class="flex-row items-center gap-2"
    text "Title" class="font-semibold"
  end
  slot class="gap-2"
  end
end
```

```
use card class="mx-5"
  fill header
    icon coffee class="size-5 text-amber-700"
    text "Your order" class="font-semibold"
  end
  fill
    use menu-item title="Latte"
    use menu-item title="Mocha"
  end
end
```

- Use a slot where uses differ by more than values, such as a card's body, a sheet's content or a bar's actions; change values by names instead.
- What a fill holds belongs to the file using the component: it is selected and noted there, and its paths run through the use and the fill, so `0.1.0` is the first element of the second fill of the use at `0`.
- A fill inside a component may hold that component's own slot, passing on what its uses fill.
- A slot's name names it as `name=` does, and it may have a `name=` too: a variant or a use shapes it with `<name>.class="…"` and `<name>.glass="…"`, such as `variant stacked control.class="w-full"` or `use settings/item control.class="justify-end"`, its classes adding up as an element's do, the component's, then each variant's, then the use's. That is all a use changes of a slot: its text, tap and the rest are what the fill holds, which stays the using file's, and the editor reports `control="…"` or `control.tap="…"` on one.
- A fill takes only `note=`; a design has no slots. The editor reports fills of slots a component does not have and slots of one name written twice.

## Interactions

The editor plays a design as the app would run: pressing an element with `tap="…"`, or one inside it, does what the tap says, so the user can click through the screens.

- `tap="open <design>"` opens another design, named by its relative path without `.scenra`, such as `tap="open menu"`, `tap="open order-detail"` or `tap="open orders/detail"`, which opens the file's first design; add `#` and an ID for another design of a file, such as `tap="open auth#sign-up"`, or write `#` and the ID alone for one of the same file, such as `tap="open #sign-up"`, which the editor moves to.
- `tap="close"` closes the screen shown, returning to the design that opened it, as a back button, a dialog's Cancel or a sheet's close button.
- `tap="close window"` closes the window a design filling an outlet shows in, the outermost design of its `in=`, returning to the design that opened that, as the ✕ of a settings page closes the settings window; `tap="close <design>"`, such as `tap="close settings#general"`, closes that one of the designs it shows in. Each does nothing where no design opened the window.
- `tap="tab <name>"` shows the elements with `panel=<name>` in place of the panels beside them. The first panel among its siblings shows until a tab shows another, so draw the panels of one place side by side, as the content of a segmented control or of tabs.

A box whose tap leads to what shows, opening the design it is in or showing its panel there, is selected: style it with `selected:` classes, and what it holds with `group-selected:` classes and `group` on the box.

```
box class="flex-row gap-2"
  box class="group rounded-full px-4 py-2 selected:bg-zinc-900" tap="tab coffee"
    text "Coffee" class="text-zinc-700 group-selected:text-white"
  end
  box class="group rounded-full px-4 py-2 selected:bg-zinc-900" tap="tab tea"
    text "Tea" class="text-zinc-700 group-selected:text-white"
  end
end
box class="gap-2" panel=coffee
  text "Latte"
end
box class="gap-2" panel=tea
  text "Matcha"
end
```

Taps belong to the designs, as the panels they show do: a component gives its items names and the selected styles but no taps, and each use gives their taps with `<name>.tap="…"`, which play and mark what shows as if written there. Where items differ by more than their taps, leave a slot and write them in the fill.

```
# components/sidebar.scenra
component
box class="gap-1 p-3"
  box name=inbox class="group rounded-lg px-2 py-1.5 selected:bg-zinc-200"
    text "Inbox" class="text-zinc-600 group-selected:font-medium"
  end
  box name=archive class="group rounded-lg px-2 py-1.5 selected:bg-zinc-200"
    text "Archive" class="text-zinc-600 group-selected:font-medium"
  end
end
```

```
box class="flex-1 flex-row"
  use sidebar inbox.tap="tab inbox" archive.tap="tab archive"
  box class="flex-1" panel=inbox
    text "No new mail"
  end
  box class="flex-1" panel=archive
    text "Nothing archived"
  end
end
```

A tab bar's uses open the screens instead, such as `use tab-bar home.tap="open home" orders.tap="open orders"` on each, so every screen marks its own tab. Add taps where the user asks for a clickable prototype or where they make the flow between screens clear; open only designs that exist or that you make.

## Windows and outlets

Draw a window's frame, such as a sidebar beside a content area, once, and let the views of what it shows fill its content: mark the box they replace with `outlet=<name>`, whose own elements show until one does, put each view in `views/` and start it with `in="<file>#<outlet>"`, naming the host's file without `.scenra` or its folder, as taps do, and the outlet, or `in="<file>#<design>/<outlet>"` for an outlet of another design of a file of several; `#<design>/<outlet>` alone names one of the same file.

```
# main.scenra
design device=desktop name="Main window"
box class="flex-1 flex-row"
  box class="w-56 shrink-0"
    box class="group selected:bg-zinc-200" tap="open issues"
      text "Issues" class="group-selected:font-medium"
    end
  end
  box class="flex-1 rounded-xl bg-white" outlet=content
    text "New task"
  end
end
```

```
# views/issues.scenra
design in="main#content" name="Issues"
box class="flex-1"
  text "Issues" class="text-xl font-semibold"
end
```

- Taps and `in=` name a design by its file name alone, at the top or in `views/`, such as `tap="open issues"`, never `views/issues`, so moving a design between them breaks nothing; never give a view the name of a design at the top.
- A design filling an outlet draws alone at the size the outlet lays out at, framed as the outlet is, by its background, border and corners, rather than as a device, so it needs no `device=`, `width=` or `height=`, those it writes winning, and draws no frame of its own: shape the outlet's box where the window shows it.
- It plays inside its host: opening it, from the host or a design its outlet shows, swaps only the outlet's content, so the rest of the window stays and keeps working, and what opens it is selected. `tap="close"` returns the outlet to what it showed before, or to its own elements; `tap="close window"` closes the whole window, as Interactions says.
- A host may fill an outlet of its own, as the categories of a settings window fill its content, which fills the main window.
- The first design's `in=` stands for the others of its file that write none.
- The editor reports outlets `in=` names that are not there, designs filling each other in a loop, two outlets of one name in a design, and designs with `in=` at the top or without it in `views/`.

## Notes

An element's `note="…"` says what the design cannot show, such as what it does, where its data comes from or when it changes. Notes stay: read them as part of the design, keep them true as you change it, and add one when the user asks or when a behavior matters and the design cannot show it.
