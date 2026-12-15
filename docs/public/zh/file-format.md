---
title: Scenra 格式
description: .scenra 文件装什么、有哪些元素和点击动作，以及完整参考在哪里。
group: 开发者
order: 60
---

`.scenra` 文件是纯文本，一行一个元素，智能体改得好，pull request 也审得清。第一行说明它装的是什么：设计、一个组件或流程，从不混装。`#` 开始一段注释，缩进随意。

[`flowfile` 包注释](../../../flowfile/flowfile.go)是这种格式的完整参考。智能体从 [`scenra` 技能](../../../cmd/scenra/resources/skills/scenra/SKILL.md)学习它；无论在 Scenra 里还是别处，任何编辑这些文件的智能体都能使用这个技能。

## 设计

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

- `device=` 取 `phone`、`tablet` 或 `desktop`；`width=` 和 `height=` 调整尺寸。`name=` 是侧边栏显示的名称，`/` 之前是分组。
- `box` 包含直到它的 `end` 为止的各行。`class=` 中的 Tailwind CSS 类决定每个元素的外观。
- 一个文件可以装多个设计，每个在自己的行上带一个 ID，例如 `design sign-up`。

## 元素

| 元素 | 画出 |
| --- | --- |
| `box` | 由类排布的容器；`outlet=` 让其他文件的设计填进来，`panel=` 让它成为某个标签的内容。 |
| `text` | 文字，或用 `key=` 引用 `locales/` 中的消息。 |
| `icon` | 按名称引用的 [Lucide](https://lucide.dev/) 图标。 |
| `image` | `assets/` 中的图片或 URL，否则显示由其文字描述的占位图。 |
| `video` | `assets/` 中的视频，静音循环，带一张 `poster=` 封面。 |
| `model` | `assets/` 中的 3D 模型，从 `camera=` 观看，按 `spin=` 转动。 |
| `svg` | 内联 SVG。 |
| `use` | `components/` 中的组件，带变体、覆盖和填充。 |

任何元素都可以带一个 `note=`，写下设计画不出来的东西。

## 点击动作

`tap=` 让元素在按下时演示：

| 点击动作 | 作用 |
| --- | --- |
| `open menu`、`open auth#sign-up`、`open #sign-up` | 按文件名打开设计，多个设计时用 `#id` 指定。 |
| `close` | 关闭当前设计，回到打开它的那个。 |
| `close window` | 关闭设计所在的窗口。 |
| `tab mail` | 显示名为 `mail` 的面板，替换它的兄弟面板。 |

## 组件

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

`name=` 标出使用处可以修改的元素，`variant` 声明供使用处挑选的状态。像 `use mini-player variant=paused title.class="text-rose-600"` 这样的使用只修改命名的元素，并用 `fill` 块填充组件的 `slot`。

## 流程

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

节点默认是步骤，`kind=` 可以把它设为 `start`、`decision` 或 `end`。`->` 画一条连线，`..>` 画虚线，`a -> b -> c` 画一串。`direction=right` 让流程从左到右排布，而不是从上到下。布局交给 Scenra，文件里只写发生了什么。

## 保存与检查

- Scenra 以规范格式保存文件，会去掉 `#` 注释。
- `scenra check designs/` 不启动应用就能报告文件夹的问题，见[命令行](command-line.md)。
- 要在 Go 中读写这种格式，见[在你的应用中使用](embedding.md#不依赖-nsgo-读写格式)。
