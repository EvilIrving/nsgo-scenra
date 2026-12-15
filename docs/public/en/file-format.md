---
title: The Scenra format
description: What a .scenra file holds, its elements and taps, and where its full reference lives.
group: For developers
order: 60
---

A `.scenra` file is plain text, one element a line, so an agent edits it well and a pull request reviews it well. Its first line says what it holds: designs, one component or flows, never two kinds. A `#` starts a comment, and indentation is free.

The [`flowfile` package comment](../../../flowfile/flowfile.go) is the format's full reference. Agents learn it from the [`scenra` skill](../../../cmd/scenra/resources/skills/scenra/SKILL.md), which works with any agent editing the files, in Scenra or elsewhere.

## A design

```text
design device=phone name="Phone/Now playing"
box class="flex-1 bg-zinc-950"
  use status-bar variant=dark class="px-6"
  icon chevron-down class="size-5 text-white/70" tap="close"
  image "Album art" src="assets/cover.jpg" class="size-64 rounded-3xl"
  text "Blue in Green" class="text-2xl font-bold text-white"
  box class="flex-row items-center justify-between px-8"
    icon skip-back class="size-7 text-white"
    box class="size-16 items-center justify-center rounded-full bg-white"
      icon pause class="size-7 text-zinc-900"
    end
    icon skip-forward class="size-7 text-white" note="Next in the playlist"
  end
end
```

- `device=` is `phone`, `tablet` or `desktop`; `width=` and `height=` resize it. `name=` is what the sidebar shows, its group before the `/`.
- A `box` holds the lines up to its `end`. Tailwind CSS classes in `class=` shape every element.
- A file may hold several designs, each with an ID on its line, such as `design sign-up`.

## Elements

| Element | Draws |
| --- | --- |
| `box` | A container laid out by its classes; `outlet=` lets designs of other files fill it, `panel=` makes it a tab's content. |
| `text` | Words, or with `key=` a message of `locales/`. |
| `icon` | A [Lucide](https://lucide.dev/) icon by name. |
| `image` | A picture of `assets/` or a URL, else a placeholder its text describes. |
| `video` | A clip of `assets/`, muted and repeating, with a `poster=` picture. |
| `model` | A 3D model of `assets/`, seen from `camera=` and turning at `spin=`. |
| `svg` | Inline SVG. |
| `use` | A component of `components/`, with its variant, overrides and fills. |

Any element may carry a `note=` saying what the design cannot show.

## Taps

A `tap=` makes an element play when pressed:

| Tap | Does |
| --- | --- |
| `open menu`, `open auth#sign-up`, `open #sign-up` | Opens a design by file name, and `#id` for one of several. |
| `close` | Closes the design shown, back to the one that opened it. |
| `close window` | Closes the window the design shows in. |
| `tab mail` | Shows the panels named `mail` in place of their siblings. |

## A component

```text
component width=fill name="Phone/Mini player"
box name=player class="flex-row items-center gap-3 rounded-2xl bg-white p-2"
  image "Album art" name=cover class="size-10 rounded-xl"
  box class="flex-1"
    text "Blue in Green" name=title class="text-xs font-semibold"
    text "Miles Davis" name=artist class="text-[10px] text-zinc-400"
  end
  box name=toggle class="size-9 items-center justify-center rounded-full bg-rose-600"
    icon pause name=toggle-icon class="size-4 text-white"
  end
end
variant paused toggle-icon=play
```

`name=` marks what a use may change, and `variant` declares a state uses pick. A use such as `use mini-player variant=paused title.class="text-rose-600"` changes only named elements, and fills the component's `slot`s with `fill` blocks.

## A flow

```text
flow name="Phone: from Discover to the player"
node open "Open the app" kind=start
node feed "See the daily mix" note="The banner plays right away"
node pick "Tap where?" kind=decision
node list "Open a playlist"
node daily "Play the daily mix"
node play "Open the player"
open -> feed
feed -> pick
pick -> list "playlist card"
pick -> daily "daily mix"
list -> play "a song"
daily -> play
```

Nodes are steps unless `kind=` makes them a `start`, `decision` or `end`. `->` draws an edge, `..>` a dashed one, and `a -> b -> c` a chain. `direction=right` lays the flow out left to right instead of down. Scenra lays the chart out, so the file says only what happens.

## Saving and checking

- Scenra saves files in a canonical form, which drops `#` comments.
- `scenra check designs/` reports a folder's problems without the app; see [Command line](command-line.md).
- To read and write the format from Go, see [Use in your app](embedding.md#read-the-format-without-nsgo).
