---
title: Settings and privacy
description: Choose agents, models and conversation titles, manage updates, and see what Scenra keeps and sends.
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

## What Scenra sends

Release builds send anonymous usage statistics to a self-hosted [Umami](https://umami.is/), so the project can tell how often and how long the app is used.

- A pageview at start, an event for each message sent, and heartbeats while the designs or the conversation change.
- A random install ID kept on the device, with the platform, language and window size.
- Never a design, message, file path, folder name or API key.
- Turn it off under **Settings › Statistics**. Builds of `go tool nsgo dev` and tests send nothing.

## Where your data lives

- Designs live only in the folders you open; transcripts stay in the agents' own sessions.
- Settings, including providers and their API keys, open tabs, recent folders, each folder's conversations and the statistics ID stay in the app's private storage on the device.
- Your messages, and the files an agent reads, go to the provider of the agent you use, under that provider's terms. The model you set for titles receives each conversation's first message.
