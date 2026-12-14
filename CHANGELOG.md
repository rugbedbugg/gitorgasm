# Changelog

All notable changes to Gitorgasm are listed here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

A release is a `vX.Y.Z` tag on `main`. The release workflow publishes the matching section below as
the GitHub release notes, and it refuses a tag whose section is missing or malformed. Gitorgasm
sends those notes to every user as a release-note notification. Write each entry for the people
who use the app.

Rules that `node scripts/changelog.mjs check` enforces:

- Keep `## [Unreleased]` first. A release is `## [X.Y.Z] - YYYY-MM-DD`, newest first.
- Group entries under `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` and
  `### Security`, in that order, each at most once and never empty.
- Write each entry as a `- ` bullet. Indent a continuation line by two spaces.
- End the file with one link reference per heading.

## [Unreleased]

### Added

- Install Gitorgasm as an app from the browser. Pages you opened before still work offline, with a
  note that shows when the data was saved.
- A notification inbox in the top bar, with Web Push alerts on the devices you turn on.
- Notifications for sync failures, new scores, access changes, added or removed repositories, a
  Monday digest of last week's activity, product updates and release notes.
- Notification settings per category and per organization, at Settings > Notifications.

[Unreleased]: https://github.com/upayanmazumder/gitorgasm/commits/main
