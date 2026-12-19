---
title: 在你的应用中使用
description: 为 NSGo 应用加入 Scenra 的编辑器，只读绘制 Scenra 文件，或在 Go 中读写这种格式。
group: 开发者
order: 80
---

`scenraview` 为其他 [NSGo](https://nsgo.dev/zh/) 应用提供 Scenra 的 `.scenra` 文件编辑器，`flowfile` 不依赖 NSGo 就能读写这种格式。

```sh
go get github.com/nsgo-dev/nsgo-scenra
```

## 加入编辑器

一个 `Editor` 对应一个文件夹。用 `Window` 显示整个编辑器，或用 `Header`、`Sidebar`、`Workspace` 和 `Assistant` 自行排布：

```go
nsgo.Run(func(cx *core.Scope) core.Node {
	e := scenraview.New(cx, scenraview.Options{})
	e.OpenPath("designs") // 一个文件夹，或一个文件（连同所在文件夹一起打开）
	return core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, Children: []core.Node{
		scenraview.Sidebar{Editor: e}, scenraview.Workspace{Editor: e},
	}}
})
```

`scenraview` 不绑定具体产品：菜单、设置和窗口由你的应用自己管理，快捷键由应用绑定，右键菜单也由应用自己打开。它不带应用语言包，所以从不设置你的应用的语言。

## 运行助手

助手运行 [Agio](https://github.com/nsgo-dev/nsgo-agio) 后端的智能体。没有后端时，编辑器没有助手。

- 在窗口之前启动一个 `Server`，把它同时交给编辑器的选项和智能体，智能体通过它询问用户看到了什么。
- 把 [`cmd/scenra/resources/skills/`](../../../cmd/scenra/resources/skills/) 中的技能交给智能体：`scenra` 教格式，`scenra-app` 教服务器，`scenra-3d` 教 3D 模型。
- 只有应用为编辑器提供 `Models` 时才会绘制 3D 模型；否则显示占位图，你的应用也不会带上 3D 引擎。

## 只读绘制文件

| 视图 | 画出 |
| --- | --- |
| `Still` | 像编辑器一样显示一个 Scenra 文件，例如 Git 保存的某个版本，来自磁盘或 `ProjectFiles` 在别处收集的文件。 |
| `Showcase` | 所有组件及其变体。 |
| `Cover` | 缩小绘制的项目。 |
| `Preview`、`Thumbnail` | 文件的预览和缩略图。 |

## 不打开编辑器做检查

`Check` 不打开编辑器就能报告文件夹或文件的问题，例如作为智能体的检查工具。它报告的内容与服务器相同，但不含设计的布局问题。

## 不依赖 NSGo 读写格式

`flowfile` 解析、格式化和编辑 Scenra 文件，从不导入 NSGo。它的[包注释](../../../flowfile/flowfile.go)是格式参考；另见 [Scenra 格式](file-format.md)。

## 参与贡献

在仓库根目录执行：

```sh
go tool nsgo check          # vet、语言包和生成的文件
go tool nsgo test           # 测试，无界面运行，使用脚本化的智能体
```

设计见 [ARCHITECTURE.md](../../../ARCHITECTURE.md)，贡献者遵循的规则见 [AGENTS.md](../../../AGENTS.md)。
