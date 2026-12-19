# Changelog fragments

Each pull request with a user-visible change adds a kebab-case Markdown file here, such as `keep-caret-after-paste.md`, instead of editing `CHANGELOG.md`:

```markdown
### Fixed

- Keep the caret after a paste on Linux. (#12 by @alice)
```

- Use only the Keep a Changelog headings `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` and `### Security`.
- Write one short sentence per bullet (≤120 characters), starting with a verb and stating only what a user notices, ending with the pull requests and their authors.
- Update an existing fragment for the same capability instead of adding another.

Releasing rewrites `CHANGELOG.md` as one `## [X.Y.Z] - YYYY-MM-DD` section from every fragment and deletes them; the Release workflow refuses to run while fragments remain.
