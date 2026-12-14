import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

import { parseChangelog, releaseNotes } from './changelog.mjs';

const valid = `# Changelog

Intro text.

## [Unreleased]

### Fixed

- A pending fix.

## [1.1.0] - 2026-12-10

### Added

- Push notifications.
  They reach every device you turn on.

### Fixed

- The bell count.

## [1.0.0] - 2026-11-01

### Added

- First release.

[Unreleased]: https://github.com/o/r/compare/v1.1.0...HEAD
[1.1.0]: https://github.com/o/r/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/o/r/releases/tag/v1.0.0
`;

const errorsOf = text => parseChangelog(text).errors.map(e => e.replace(/^CHANGELOG\.md:\d+: /, ''));

test('the repository changelog follows the format', () => {
  const text = readFileSync(new URL('../CHANGELOG.md', import.meta.url), 'utf8');
  assert.deepEqual(parseChangelog(text).errors, []);
});

test('a valid changelog has no errors and yields one version body', () => {
  assert.deepEqual(parseChangelog(valid).errors, []);
  assert.equal(
    releaseNotes(valid, '1.1.0').notes,
    '### Added\n\n- Push notifications.\n  They reach every device you turn on.\n\n### Fixed\n\n- The bell count.\n'
  );
});

test('notes refuse a missing version and the unreleased section', () => {
  assert.match(releaseNotes(valid, '2.0.0').errors[0], /no released section "## \[2\.0\.0\]/);
  assert.match(releaseNotes(valid, 'Unreleased').errors[0], /no released section/);
});

test('notes refuse to publish from a malformed file', () => {
  const broken = valid.replace('### Fixed\n\n- The bell count.', '### Bugs\n\n- The bell count.');
  const { errors, notes } = releaseNotes(broken, '1.1.0');
  assert.equal(notes, null);
  assert.ok(errors.some(e => e.includes('one of: Added')));
});

const cases = [
  ['a missing title', valid.replace('# Changelog', '# Changes'), 'the first line must be "# Changelog"'],
  ['a version without a date', valid.replace('## [1.0.0] - 2026-11-01', '## [1.0.0]'), '[1.0.0] needs a release date'],
  ['an impossible date', valid.replace('2026-11-01', '2026-02-30'), '2026-02-30 is not a calendar date'],
  ['a bad version heading', valid.replace('## [1.0.0]', '## 1.0.0'), 'a version heading must be'],
  ['sections out of order', valid.replace(/### Added\n\n- Push notifications\.\n {2}They reach every device you turn on\.\n\n### Fixed\n\n- The bell count\./, '### Fixed\n\n- The bell count.\n\n### Added\n\n- Push.'), '### Added must come before ### Fixed'],
  ['an empty section', valid.replace('### Fixed\n\n- A pending fix.\n', '### Fixed\n'), '### Fixed in [Unreleased] has no entries'],
  ['prose instead of a bullet', valid.replace('- First release.', 'First release.'), 'entries are "- " bullets'],
  ['versions out of order', valid.replace('## [1.0.0] - 2026-11-01', '## [1.2.0] - 2026-11-01').replace('[1.0.0]: ', '[1.2.0]: '), '[1.1.0] must be newer than [1.2.0]'],
  ['a missing link reference', valid.replace(/\[1\.0\.0\]: .*\n/, ''), 'add a link reference "[1.0.0]'],
  ['an unreleased heading below a version', valid.replace('## [Unreleased]\n\n### Fixed\n\n- A pending fix.\n\n', '') + '', 'keep a "## [Unreleased]" heading'],
  ['text after the links', `${valid}\nmore`, 'only link references may follow'],
];

for (const [name, text, message] of cases) {
  test(`check rejects ${name}`, () => {
    assert.ok(
      errorsOf(text).some(e => e.includes(message)),
      `expected "${message}" in ${JSON.stringify(errorsOf(text))}`
    );
  });
}
