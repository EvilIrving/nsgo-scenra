---
title: 简介
description: Scenra 是什么、能画什么，以及从哪里开始。
group: 入门
order: 1
---

Scenra 是一款运行于 macOS、Windows 和 Linux 的桌面应用：和 AI 助手对话，设计应用的界面和流程图。助手就是你已经在用的编程智能体，例如 Claude Code、Codex、pi 或 CodeBuddy Code。它先问清需要什么，再把纯文本的 `.scenra` 文件写进你的文件夹，每个文件边写边重画。

## 能画什么

- **设计**：手机、平板和桌面界面，由盒子、文字、图标、图片、SVG、视频和 3D 模型组成，外观由 Tailwind CSS 类控制，草稿可以画得和成品一样。设计可以演示：点击会打开、关闭或切换界面。
- **组件**：设计之间共享的部件，例如只画一次的标签栏，支持变体、覆盖和插槽。
- **流程图**：界面之间的工作流，例如结账或注册，自动排布。

所有内容都是放在代码旁边的纯文本文件，可以阅读、diff 和提交。Scenra 没有数据库，也不需要自己的账号：智能体用你自己的登录状态运行。

## 从哪里开始

1. [安装](install.md) Scenra。
2. [快速开始](getting-started.md)：连接编程智能体，打开文件夹，让它画出第一个界面。
3. [和助手一起设计](assistant.md)：检查、演示、撤销并引导它画的内容。
4. [项目](projects.md)：一个文件夹里的设计、组件、流程和资源如何组织。
5. [设置](settings.md)：智能体、模型、对话命名和更新。
6. [隐私](privacy.md)：Scenra 统计什么、从不发送什么，以及哪些数据留在你的设备上。

面向开发者和智能体：

- [Scenra 格式](file-format.md)：`.scenra` 文件里写什么。
- [命令行](command-line.md)：从终端或脚本操控正在运行的应用。
- [在你的应用中使用](embedding.md)：把 Scenra 的编辑器放进 NSGo 应用，或在 Go 中读写这种格式。

Scenra 免费开源，采用 [MIT 许可证](../../../LICENSE)。它用 [NSGo](https://nsgo.dev/zh/) 构建，通过 [Agio](https://github.com/nsgo-dev/nsgo-agio) 运行智能体。
