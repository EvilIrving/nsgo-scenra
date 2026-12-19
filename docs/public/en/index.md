---
title: Introduction
description: What Scenra is, what it draws and where to start.
group: Get started
order: 1
---

Scenra is a desktop app for macOS, Windows and Linux where you design an app's screens and flow charts by talking with an AI assistant. The assistant is the coding agent you already use, such as Claude Code, Codex, pi or CodeBuddy Code. It asks what it needs, then writes plain-text `.scenra` files in your folder, and each file redraws as it writes.

## What it draws

- **Designs** of phone, tablet and desktop screens, made of boxes, texts, icons, images, SVG, videos and 3D models shaped by Tailwind CSS classes, so a draft can look like the finished app. Designs play: a tap opens, closes or switches screens.
- **Components** designs share, such as a tab bar drawn once, with variants, overrides and slots.
- **Flow charts** of the workflows between screens, such as checkout or sign-up, laid out for you.

Everything lives in a folder of plain-text files beside your code, which you can read, diff and commit. Scenra keeps no database and needs no account of its own: the agent runs with your own sign-ins.

## Where to start

1. [Install](install.md) Scenra.
2. [Get started](getting-started.md): connect a coding agent, open a folder and ask for a first screen.
3. [Design with the assistant](assistant.md): review, play, undo and steer what it draws.
4. [Projects](projects.md): how a folder of designs, components, flows and assets fits together.
5. [Settings](settings.md): agents, models, conversation titles and updates.
6. [Privacy](privacy.md): what Scenra counts, what it never sends and what stays on your device.

For developers and agents:

- [The Scenra format](file-format.md): what a `.scenra` file holds.
- [Command line](command-line.md): drive the running app from a terminal or script.
- [Use in your app](embedding.md): put Scenra's editor in an NSGo app, or read the format from Go.

Scenra is free and open source under the [MIT License](../../../LICENSE). It is built with [NSGo](https://nsgo.dev/) and runs agents through [Agio](https://github.com/nsgo-dev/nsgo-agio).
