---
title: Install
description: Download Scenra for macOS, Windows or Linux, keep it updated, or run it from source.
group: Get started
order: 10
---

Download the installer for your system from the [latest release](https://github.com/nsgo-dev/nsgo-scenra/releases/latest), or install from a terminal:

```sh
curl -fsSL https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.ps1 | iex         # Windows
```

| System | Builds |
| --- | --- |
| macOS | Apple silicon |
| Windows | x64 and ARM64 |
| Linux | x64, as AppImage, Debian and Arch packages |

The interface is in English and Simplified Chinese. To design with it you also need a coding agent; see [Get started](getting-started.md).

## Updates

Scenra checks for updates daily and installs them itself; on Linux it updates the installed package or AppImage.

- Turn automatic checks and downloads off under **Settings › About**.
- Check now with **Check for Updates…** in the app menu.
- Release notes are on [GitHub Releases](https://github.com/nsgo-dev/nsgo-scenra/releases).

## Open files and folders

- On macOS, `.scenra` files open with Scenra from the Finder, and Quick Look previews them.
- On Windows and Linux, a Scenra file or folder given on the command line opens at start.
- A file opens with the folder holding it, in that folder's tab.

To open folders and drive the window from a terminal, put the `scenra` command on your PATH; see [Command line](command-line.md).

## Run from source

Scenra needs [Go](https://go.dev/dl/). From a clone of the repository:

```sh
git clone https://github.com/nsgo-dev/nsgo-scenra.git
cd nsgo-scenra
go tool nsgo dev cmd/scenra     # run
go tool nsgo build cmd/scenra   # build macOS, Windows and Linux into cmd/scenra/dist/
```

Builds run by `nsgo dev` send no usage statistics.
