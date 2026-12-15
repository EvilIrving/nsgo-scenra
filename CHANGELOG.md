# Changelog

Published release notes live on [GitHub Releases](https://github.com/nsgo-dev/nsgo-scenra/releases); upcoming changes wait in [`changelog.d/`](changelog.d/README.md).

## [0.6.3] - 2026-12-16

### Added

- Publish a user guide in English and Simplified Chinese at nsgo.dev/scenra/docs. (#104 by @oneo-me)

### Changed

- Move the website to nsgo.dev/scenra and open it from the app's Website links. (#105 by @oneo-me)

### Fixed

- Accept Windows-style paths in the assistant’s design layout and image tools. (#103 by @vicnoah)
- Explain when a folder is dropped on the assistant on Windows. (#103 by @vicnoah)
- Load Scenra’s design skills with Claude Code and CodeBuddy’s Windows command launchers. (#103 by @vicnoah)
- Keep slow 3D renders available for the assistant to retrieve on Windows. (#103 by @vicnoah)
- Retry replacing a design file when a reader briefly locks it on Windows. (#103 by @vicnoah)
- Build against NSGo v0.6.1-nightly.20261215, which Onegit and Heron require. (#106 by @oneo-me)
