<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/zh-dark.webp">
    <img src=".github/banner/zh-light.webp" alt="Scenra：和 AI 助手一起设计应用界面与流程" width="100%">
  </picture>
</p>

<p align="center">
  <a href="README.md">English</a> |
  <strong>简体中文</strong> |
  <a href="https://nsgo.dev/zh/scenra/">官网</a> |
  <a href="https://nsgo.dev/zh/scenra/docs/">文档</a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="博客" src="https://img.shields.io/badge/%E5%8D%9A%E5%AE%A2-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub 赞助" src="https://img.shields.io/badge/GitHub%20%E8%B5%9E%E5%8A%A9-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  一款桌面应用与流程设计工具：和 AI 助手对话来设计应用的界面和流程图，助手按商定的内容把它们画出来。
</p>

<p align="center">
  <img src=".github/screenshots/zh/app-light.png" alt="Scenra">
</p>

## 名称由来

Scenra 是一个自造词：*scene*（场景）指构成应用的一个个界面，*-ra* 指从一个界面走向下一个界面的流程。一个 Scenra 项目装的正是这两样：一个文件夹，里面有各个界面的设计，以及它们之间路径的流程图。

## 功能

- 以文件夹为工作区，每个文件夹一个标签页：侧边栏列出各平台的界面、流程、子视图和组件，以及每个文件的 Git 改动。
- 手机、平板和桌面设计由方块、文本、图标、图片和 SVG 组成，用 Tailwind CSS 类名塑造外观，草图可以画成任何样子。
- 和你已在用的编程 agent 对话，如 Claude Code、Codex、pi 或 CodeBuddy Code：它先问清需要的信息，再编写文件，画面随之重绘。
- 选中元素查看其属性与记下设计图表达不了内容的备注；助手的每一轮修改可作为一步撤销。
- 设计可以像应用一样点着用：点击会打开、关闭或切换界面，界面还可以填进窗口的内容区。
- 共享带变体、覆盖和插槽的组件，`assets/` 中的图片、`locales/` 语言包中的文字，以及 `variables.yaml` 中带模式的变量。
- 用内置的 [Kiln](https://github.com/nsgo-dev/headless-kiln) 在设计稿里直接显示 `assets/` 中的 3D 模型源文件，由助手编写和检查模型，并可在画布上转动它们。
- 助手可以把应用内置的同一份 Kiln 当作 `kiln` 命令行使用，导入、绑定骨骼、制作动画和导出模型，或渲染转台动画和精灵图。
- 设计和流程图都保存为纯文本 `.scenra` 文件；运行于 macOS、Windows（x64 与 ARM64）和 Linux，支持英文和简体中文。

## 安装

从[最新版本](https://github.com/nsgo-dev/nsgo-scenra/releases/latest)下载 macOS、Windows 或 Linux 的安装包，或在终端中安装：

```sh
curl -fsSL https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/nsgo-dev/nsgo-scenra/releases/latest/download/install.ps1 | iex         # Windows
```

Scenra 每天检查一次更新（可在**设置 › 关于**中关闭），也可从菜单中的**检查更新…**手动检查；在 Linux 上会更新 Debian 包。

## 运行

Scenra 需要 [Go](https://go.dev/dl/)。在仓库根目录执行：

```sh
go tool nsgo dev cmd/scenra     # run
go tool nsgo build cmd/scenra   # build macOS, Windows and Linux into cmd/scenra/dist/
```

在 macOS 上，可以从访达用本应用打开 `.scenra` 文件；在 Windows 和 Linux 上，命令行中给出的 Scenra 文件或文件夹会在启动时打开。打开文件时会一并打开它所在的文件夹。

## 快速开始

1. 安装并登录一个编程 agent，如 [Claude Code](https://claude.com/claude-code) 或 [Codex](https://github.com/openai/codex)；**设置**（⌘,）会列出 Scenra 找到的 agent。
2. 可在**设置** → **对话命名**中填写一个 OpenAI 兼容接口的模型，为新对话命名。
3. 打开一个文件夹（⌘O），比如某个项目的文件夹，助手会在那里工作；也可以打开 `examples/coffee-shop` 从示例开始；它在新标签页中打开，之后也可从首页的**最近**再次打开。
4. 在助手中描述一个应用或流程，例如“设计一个咖啡店应用的登录界面”或“画出我们处理订单的流程”。
5. 回答它的问题，看它新建并画出设计和流程；在左侧的列表中选择要看的文件。
6. 按 ⌘N 开始新对话；新对话沿用上次选择的 agent、模型及其设置。

项目、设置和命令行见[使用指南](https://nsgo.dev/zh/scenra/docs/)，文件格式见 [`flowfile` 包注释](flowfile/)。

## 命令行

`scenra` 让终端、脚本或编程 agent 操作正在运行的 Scenra，没在运行时会先启动它；它做的改动立刻显示在窗口中。Windows 和 Linux 的安装程序会把它加入 PATH；在 macOS 上，选择 Scenra 菜单中的**安装命令行工具…**，会把 `~/.local/bin/scenra` 链接到本应用。

```sh
scenra open ~/projects/shop                      # 打开文件夹，并把窗口带到前面
scenra show home.scenra --design sign-in         # 显示一个设计，不抢焦点
scenra view                                      # 标签页显示的内容、选中项和问题
scenra write home.scenra < draft.scenra          # 由应用写入文件，有未保存的修改时拒绝
scenra check designs/                            # 不用应用，直接报告问题
```

`scenra help` 列出所有命令。只有 `open` 会把窗口带到前面；你运行的任何程序都能使用这个命令，就像它们能修改你的文件一样。

## 使用统计

正式构建会向 Umami 发送匿名使用统计：应用的使用次数和时长，附带一个随机的安装 ID。不会发送流程图、消息或文件路径。可在**设置** → **统计**中关闭。`nsgo dev` 的构建和测试不发送任何统计。

## 在你的应用中使用

`scenraview` 为其他 NSGo 应用提供 Scenra 的 `.scenra` 文件编辑器：一个管理文件夹的 `Editor`，可用 `Window` 整体显示，也可用 `Header`、`Sidebar`、`Workspace` 和 `Assistant` 自行布局。

- 助手运行 [Agio](https://github.com/oneo-me/nsgo-agio) 后端的 agent。请把 `Server` 和 `cmd/scenra/resources/skills/` 中的技能交给它们：`scenra` 讲解格式，`scenra-app` 讲解服务器。
- `Still`、`Showcase`、`Cover`、`Preview` 和 `Thumbnail` 在应用自己的画布上只读地画出文件、组件和项目。
- `Check` 不需要编辑器即可报告文件夹中的问题，例如供 agent 的检查工具使用。

```sh
go get github.com/oneo-me/nsgo-scenra
```

```go
nsgo.Run(func(cx *core.Scope) core.Node {
	e := scenraview.New(cx, scenraview.Options{})
	e.OpenPath("designs") // a folder, or a file, which opens with its folder
	return core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, Children: []core.Node{
		scenraview.Sidebar{Editor: e}, scenraview.Workspace{Editor: e},
	}}
})
```

`flowfile` 不依赖 NSGo 即可读写该格式。

## 开发

在仓库根目录执行：

```sh
go tool nsgo check          # vet, catalogs and generated files
go tool nsgo test           # tests, headless against a scripted agent
```

设计见 [ARCHITECTURE.md](ARCHITECTURE.md)，贡献规则见 [AGENTS.md](AGENTS.md)。

变更记录见 [GitHub Releases](https://github.com/nsgo-dev/nsgo-scenra/releases)。

## 许可证

Scenra 以 [MIT 许可证](LICENSE) 发布。贡献内容按同一许可证接受。
