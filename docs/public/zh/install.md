---
title: 安装
description: 下载 macOS、Windows 或 Linux 版 Scenra，保持更新，或从源码运行。
group: 入门
order: 10
---

从[最新版本](https://github.com/nsgo-dev/nsgo-scenra/releases/latest)下载适合你系统的安装包，或在终端中安装：

```sh
curl -fsSL https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.sh | sh    # macOS 和 Linux
```

```powershell
irm https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.ps1 | iex         # Windows
```

| 系统 | 构建 |
| --- | --- |
| macOS | Apple 芯片 |
| Windows | x64 和 ARM64 |
| Linux | x64，AppImage、Debian 包和 Arch 包 |

界面支持英文和简体中文。要用它设计，你还需要一个编程智能体，见[快速开始](getting-started.md)。

## 更新

Scenra 每天检查更新并自行安装；在 Linux 上会更新已安装的软件包或 AppImage。

- 在**设置 › 关于**中关闭自动检查和自动下载。
- 用应用菜单中的**检查更新…**立即检查。
- 更新日志见 [GitHub Releases](https://github.com/nsgo-dev/nsgo-scenra/releases)。

## 打开文件和文件夹

- 在 macOS 上，可以从访达用 Scenra 打开 `.scenra` 文件，快速查看也能预览它们。
- 在 Windows 和 Linux 上，命令行中给出的 Scenra 文件或文件夹会在启动时打开。
- 文件会连同所在的文件夹一起打开，显示在该文件夹的标签页中。

要从终端打开文件夹、操控窗口，把 `scenra` 命令加入 PATH，见[命令行](command-line.md)。

## 从源码运行

Scenra 需要 [Go](https://go.dev/dl/)。在仓库的克隆中执行：

```sh
git clone https://github.com/nsgo-dev/nsgo-scenra.git
cd nsgo-scenra
go tool nsgo dev cmd/scenra     # 运行
go tool nsgo build cmd/scenra   # 构建 macOS、Windows 和 Linux 版本到 cmd/scenra/dist/
```

`nsgo dev` 运行的构建不发送使用统计。
