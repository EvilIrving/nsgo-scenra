---
title: Settings
description: Choose agents, models and conversation titles, and manage updates and statistics.
group: Use Scenra
order: 50
---

Open **Settings** with ⌘, (Ctrl+, on Windows and Linux). Search finds any setting by name.

| Section | Pages |
| --- | --- |
| Application | **General**: the interface's language and theme. |
| Assistant | **Conversation titles**; **Accounts**: the usage limits of providers you are signed in to. |
| Providers | A page per provider: coding agents, the built-in agent, pi's models and OpenAI-compatible model services. |
| About | **Statistics**; **About**: the version, updates and links. |

## Providers and models

- Each provider's page turns its models on or off, one at a time or all at once. A provider whose models are all off shows dimmed.
- Add an OpenAI-compatible service with its base URL and API key, then fetch its models or add one by name.
- **Pi's models** are kept in Scenra's configuration folder, where pi uses them in place of the computer's own `models.json`; pi's sign-in and conversations stay as they are.
- Claude Code's EveryAPI gateway models follow the EveryAPI provider's settings, which reuse the `everyapi` command's sign-in.

## Conversation titles

New conversations are titled from their first message by a model service you choose, or else by that message's first line. Pick the model, the title language and how long it reasons, and use **Test** to try it.

## Updates

Under **About**, turn off checking for or downloading updates automatically. **Check for Updates…** in the app menu checks at once.

## Statistics

Release builds send anonymous usage statistics; turn them off under **Statistics**. [Privacy](privacy.md) says what they hold and what stays on your device.
