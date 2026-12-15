---
title: 命令行
description: 用 scenra 命令从终端、脚本或编程智能体操控正在运行的 Scenra。
group: 开发者
order: 70
---

`scenra` 操控正在运行的 Scenra，未运行时会先启动它，所做的改变立即显示在窗口中。`scenra check` 不需要应用。

```sh
scenra open ~/projects/shop                      # 打开文件夹并把窗口带到前台
scenra show home.scenra --design sign-in         # 显示一个设计，不抢焦点
scenra view                                      # 标签页显示的内容、选中项和问题
scenra write home.scenra < draft.scenra          # 让应用写入文件，有未保存修改时拒绝
scenra check designs/                            # 不启动应用，报告问题
```

## 加入 PATH

| 系统 | 方法 |
| --- | --- |
| macOS | 在 Scenra 菜单中选择**安装命令行工具…**，它把 `~/.local/bin/scenra` 链接到应用。登录 shell 的 PATH 缺少 `~/.local/bin` 时，Scenra 会提醒。 |
| Windows | 安装程序把它加入你的 Path。 |
| Linux | Debian 和 Arch 软件包会安装 `/usr/bin/scenra`。 |

## 命令

| 命令 | 作用 |
| --- | --- |
| `open PATH` | 打开文件夹，或在项目的标签页中打开 Scenra 文件，并把窗口带到前台。 |
| `home`、`tabs` | 显示首页；列出打开的标签页，`*` 标出当前显示的那个。 |
| `view` | 告知打开的文件、选中项、备注，以及标签页中文件的问题。 |
| `layout FILE`、`image FILE` | 告知元素的布局位置；把设计、组件、变体或元素渲染为 PNG。 |
| `show [FILE]`、`select [FILE]`、`zoom` | 显示文件并适配某个设计或整个文件；选中元素或节点；`in`、`out`、`fit` 或 `actual` 缩放。 |
| `set SETTING VALUE` | 把 `wireframe`、`outlines` 或 `panels` 设为 `on` 或 `off`，或设置设计稿的 `theme` 或 `lang`。 |
| `write FILE` | 从标准输入经由应用写入标签页项目中的 Scenra 文件，并告知它的问题。 |
| `save`、`undo`、`redo` | 像菜单一样作用于标签页显示的文件。 |
| `check PATH...` | 不启动应用，告知 Scenra 文件或文件夹的问题。 |

`scenra help` 列出所有命令，`scenra help <command>` 列出命令的参数。

## 行为

- 只有 `open` 会把窗口带到前台；其他命令在窗口原处改变它。
- 命令用 `--tab` 或 `--folder` 指定标签页，否则按它给出的文件或工作目录查找，再否则作用于当前显示的标签页。
- 标签页显示的文件有未保存修改或智能体正在工作时，`write` 会拒绝；`--force` 先保存修改再写入。它写入的内容可以像智能体的编辑一样撤销。
- `--no-launch` 不启动 Scenra 而直接失败，`--dev` 优先使用 `nsgo dev` 运行的构建，`--json` 输出供脚本读取的 JSON。

退出码：0 完成，1 被拒绝或发现问题，2 用法错误，3 Scenra 未运行且未能启动，4 超时。

你运行的任何程序都能使用这个命令，正如它们本来就能编辑你的文件。网页不能。
