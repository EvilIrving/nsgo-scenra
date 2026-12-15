---
title: Get started
description: Connect a coding agent, open a folder and have the assistant draw a first screen and flow.
group: Get started
order: 20
---

Scenra's assistant is a coding agent you already have, run with your own sign-ins. Scenra finds the agents on your login shell's PATH.

## Set up an agent

1. Install and sign in to a coding agent, such as [Claude Code](https://claude.com/claude-code), [Codex](https://github.com/openai/codex), pi or CodeBuddy Code.
2. Open **Settings** (⌘,) to see the agents Scenra found, and turn them or their models on or off.
3. Optionally, set an OpenAI-compatible model under **Settings › Conversation titles** to name new conversations; see [Settings](settings.md#conversation-titles).

## Open a folder

Choose **Open Folder…** (⌘O) and pick the folder to design in. It opens in a tab of its own, and the assistant works in it.

- Open a project's own folder, so the assistant can read its code and chart how it really works.
- Or open [`examples/coffee-shop`](../../../examples/coffee-shop) from the repository to start from a small coffee shop app with screens, components and flows.
- Folders you opened lately are listed on the **Home** tab, and open tabs come back at the next start.

## Ask for a design

Click the composer at the bottom, or press ⌘L, and describe what you want:

- "Design the sign-in screen of a coffee shop app"
- "Chart how we handle an order"

The assistant asks what it needs, then writes the files; each redraws as it is written. Pick a file in the sidebar on the left to show it, and select an element to talk about it: "make this bigger" means the element you selected.

## Keep going

- Start another conversation with ⌘N. New conversations keep the agent, model and settings chosen last.
- A folder keeps its conversations, and opening it again resumes them.
- Continue with [Design with the assistant](assistant.md) to review, play and undo what it draws.

On Windows and Linux, shortcuts written with ⌘ use Ctrl.
