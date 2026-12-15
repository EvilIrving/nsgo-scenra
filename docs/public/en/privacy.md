---
title: Privacy
description: What the Scenra app counts, what it never sends, and what stays on your device.
group: Use Scenra
order: 55
---

Scenra is built to know as little about you as possible. Release builds send anonymous usage statistics to a self-hosted [Umami](https://umami.is/), so the project can tell how often and how long the app is used.

## What the app counts

- A pageview at start, an event for each message sent, and heartbeats while the designs or the conversation change.
- A random install ID kept on the device, so installs are counted without identifying people. The platform, language and window size go with each event.

## What it never sends

No design, message, file path, folder name or API key is ever sent.

## Turn statistics off

Turn them off under **Settings › Statistics**. Builds of `go tool nsgo dev` and test binaries send nothing.

## What stays on your device

- Settings, including providers and their API keys, the open tabs, the folders opened lately, each folder's conversations and the random statistics ID live in the app's own storage.
- Designs live only in the folders you open; transcripts stay in the agents' own sessions.

## Agents and models

Your messages, and the files an agent reads, go to the provider of the agent you use, under that provider's terms. The model you set to title conversations receives each conversation's first message.

## Contact

Questions or requests? [Open an issue on GitHub](https://github.com/nsgo-dev/nsgo-scenra/issues).
