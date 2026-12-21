# Changelog

Published release notes live on [GitHub Releases](https://github.com/nsgo-dev/nsgo-scenra/releases); upcoming changes wait in [`changelog.d/`](changelog.d/README.md).

## [0.7.0] - 2026-12-21

Scenra 0.7.0 brings automatic updates to Windows and Linux and moves the Go module to `nsgo-dev`, which needs import changes.

### Changes

- Breaking: Move the Go module to `github.com/nsgo-dev/nsgo-scenra`. (#109 by @oneo-me)
- Require NSGo 0.7.0 and Agio from `github.com/nsgo-dev/nsgo-agio`. (#109 by @oneo-me)
- Offer automatic update downloads on Windows and Linux as well as macOS. (#109 by @oneo-me)
- Add `scenraview.Options.Files` so host apps can open a project from an `fs.FS` and draw their own sidebar. (#107 by @oneo-me)
- Keep the assistant expanded when using the model and thinking pickers, without stale popovers. (#110 by @gaoyang)

### Migrating from 0.6

```diff
- import "github.com/oneo-me/nsgo-scenra/scenraview"
+ import "github.com/nsgo-dev/nsgo-scenra/scenraview"
```
