---
title: Projects
description: How a folder of designs, components, flows, pictures, words and variables fits together.
group: Use Scenra
order: 40
---

A Scenra project is a folder the assistant grows file by file. Each kind of file has one place, and a file is named by its name alone, so moving it between those folders breaks no link. You rarely write these files yourself; the assistant follows these rules, and knowing them helps you ask for what you want.

```text
shop/
  sign-in.scenra       # windows and screens the app opens
  views/               # designs that fill other designs' outlets
  components/          # pieces designs share
  flows/               # flow charts
  assets/              # pictures, fonts, clips and 3D models
  locales/             # words in each language
  variables.yaml       # shared colors, lengths and modes
```

## Files and groups

- A file holds designs, one component or flows, never two kinds. Screens seen together, such as a screen's states, share a file.
- The sidebar groups files by their display names: `Phone/Discover` lists *Discover* under *Phone*. Groups do not nest.
- Scenra files in subfolders of these folders are left out, and the assistant is told to move them.

## Designs beside code

- Open your app's repository and keep the designs in a `design/` folder: a folder with no Scenra files of its own but a `design/` folder shows that project, while the assistant still works in the folder opened and reads the code.
- A subfolder holding a project of its own, outside the folders above, is a platform, such as a phone app beside the desktop one. A platform keeps only its screens and takes the components, views, pictures, words and variables it lacks from the project around it.

## Components and views

- A component in `components/` is drawn by its path there, so every use follows one file. Any design also draws as a component by its name.
- A use picks the component's variants, changes the texts, classes, pictures and taps of the elements the component names, and fills its slots, much as Figma's instances do.
- **Components** in the View menu draws every component with its variants.
- A view in `views/` fills an outlet of another design, such as a window's content area, and plays inside it.

## Flows

A flow chart in `flows/` is a workflow of its own, such as checkout, never one screen's: what happens on a screen belongs in its design, through taps, outlets and notes. Flows are made of steps, decisions and ends, and Scenra lays them out top to bottom or left to right.

## Pictures, fonts, clips and 3D models

- Pictures are files of `assets/`, named by their path there, such as `assets/latte.jpg`. Custom `.ttf` and `.otf` fonts go in `assets/fonts/`.
- Clips play muted and repeating on the canvas; previews and exported pictures show their poster.
- 3D models are source or mesh files of `assets/`, drawn in place by [Kiln](https://github.com/nsgo-dev/headless-kiln). The assistant writes and checks them, and can run Kiln as the `kiln` command, built into the app, to import, rig, animate and export models or render turntables and sprite sheets.
- When a `design/` project opens, it also uses the pictures and fonts of the opened folder's `assets/` unless `design/assets/` has its own.

## Words and variables

- Words in several languages are catalogs in `locales/`, such as `en.yaml` and `zh-Hans.yaml`. A text names its message by key, and the canvas toolbar picks the language designs show in.
- `variables.yaml` holds shared colors, lengths and other values, which classes name, such as `bg-brand` or `p-(--gutter)`. Values change by modes, such as a brand or density, so one design shows each mode without a copy.
- **Variables** in the View menu shows the file; the assistant edits it.
