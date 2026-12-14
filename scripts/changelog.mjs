#!/usr/bin/env node
// Validates CHANGELOG.md against Keep a Changelog 1.1.0 and prints one version's release notes.
//   node scripts/changelog.mjs check            exit 1 and list every problem
//   node scripts/changelog.mjs notes 1.4.0      print the 1.4.0 section body, or exit 1
// The release workflow publishes only what `notes` prints, so a release always follows this format.
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

export const SECTIONS = ['Added', 'Changed', 'Deprecated', 'Removed', 'Fixed', 'Security'];

const VERSION_HEADING =
  /^## \[(Unreleased|(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?)\](?: - (\d{4}-\d{2}-\d{2}))?$/;
const SECTION_HEADING = /^### (.+)$/;
const LINK_REFERENCE = /^\[([^\]]+)\]: (\S+)$/;
const BULLET = /^- \S/;
const CONTINUATION = /^ {2,}\S/;

function validDate(text) {
  const date = new Date(`${text}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === text;
}

// Negative when a is older than b. A prerelease sorts before its release.
function compareVersions(a, b) {
  for (const key of ['major', 'minor', 'patch']) {
    if (a[key] !== b[key]) return a[key] - b[key];
  }
  if (a.pre === b.pre) return 0;
  if (a.pre === null) return 1;
  if (b.pre === null) return -1;
  return a.pre < b.pre ? -1 : 1;
}

// Returns { errors, versions }. Each version is { name, date, line, sections: [{ name, lines }] }.
export function parseChangelog(text) {
  const lines = text.replace(/\r\n/g, '\n').split('\n');
  const errors = [];
  const fail = (line, message) => errors.push(`CHANGELOG.md:${line}: ${message}`);
  const versions = [];
  const links = new Map();
  let version = null;
  let section = null;

  if (lines[0] !== '# Changelog') fail(1, 'the first line must be "# Changelog"');

  lines.forEach((raw, index) => {
    const n = index + 1;
    const line = raw.trimEnd();
    if (raw !== line) fail(n, 'remove the trailing whitespace');
    const link = LINK_REFERENCE.exec(line);
    if (link) {
      if (links.has(link[1])) fail(n, `the link [${link[1]}] is defined twice`);
      links.set(link[1], { url: link[2], line: n });
      version = null;
      section = null;
      return;
    }
    if (links.size > 0 && line !== '') {
      fail(n, 'only link references may follow the first link reference');
      return;
    }
    if (line.startsWith('## ')) {
      const match = VERSION_HEADING.exec(line);
      if (!match) {
        fail(n, 'a version heading must be "## [Unreleased]" or "## [X.Y.Z] - YYYY-MM-DD"');
        version = null;
        section = null;
        return;
      }
      const unreleased = match[1] === 'Unreleased';
      if (unreleased && match[6]) fail(n, '[Unreleased] takes no date');
      if (!unreleased && !match[6]) fail(n, `[${match[1]}] needs a release date: " - YYYY-MM-DD"`);
      if (match[6] && !validDate(match[6])) fail(n, `${match[6]} is not a calendar date`);
      if (unreleased && versions.length > 0) fail(n, '[Unreleased] must come before every version');
      version = {
        name: match[1],
        date: match[6] ?? null,
        line: n,
        sections: [],
        semver: unreleased
          ? null
          : { major: +match[2], minor: +match[3], patch: +match[4], pre: match[5] ?? null },
      };
      versions.push(version);
      section = null;
      return;
    }
    if (line.startsWith('#')) {
      const match = SECTION_HEADING.exec(line);
      if (!version) {
        if (index > 0) fail(n, 'headings before the first version heading are not allowed');
        return;
      }
      if (!match || !SECTIONS.includes(match[1])) {
        fail(n, `a section heading must be "### " and one of: ${SECTIONS.join(', ')}`);
        section = null;
        return;
      }
      const previous = version.sections.at(-1);
      if (version.sections.some(s => s.name === match[1])) {
        fail(n, `### ${match[1]} appears twice in [${version.name}]`);
      } else if (previous && SECTIONS.indexOf(previous.name) > SECTIONS.indexOf(match[1])) {
        fail(n, `### ${match[1]} must come before ### ${previous.name} (order: ${SECTIONS.join(', ')})`);
      }
      section = { name: match[1], line: n, lines: [] };
      version.sections.push(section);
      return;
    }
    if (!version || line === '') {
      if (section && line === '' && section.lines.length > 0) section.lines.push(line);
      return;
    }
    if (!section) {
      fail(n, `text in [${version.name}] must sit under a ### section heading`);
      return;
    }
    if (BULLET.test(line) || (CONTINUATION.test(line) && section.lines.some(l => l !== ''))) {
      section.lines.push(line);
      return;
    }
    fail(n, 'entries are "- " bullets; indent a continuation line by two spaces');
  });

  const seen = new Set();
  versions.forEach((v, i) => {
    if (seen.has(v.name)) fail(v.line, `[${v.name}] appears twice`);
    seen.add(v.name);
    for (const s of v.sections) {
      if (!s.lines.some(l => l !== '')) fail(s.line, `### ${s.name} in [${v.name}] has no entries`);
    }
    if (v.semver && v.sections.length === 0) fail(v.line, `[${v.name}] lists no changes`);
    if (!links.has(v.name)) fail(v.line, `add a link reference "[${v.name}]: https://…" at the end`);
    const older = versions.slice(i + 1).find(o => o.semver);
    if (v.semver && older) {
      if (compareVersions(v.semver, older.semver) <= 0) {
        fail(v.line, `[${v.name}] must be newer than [${older.name}] below it`);
      }
      if (older.date && v.date && older.date > v.date) {
        fail(v.line, `[${v.name}] is dated before [${older.name}] below it`);
      }
    }
  });
  for (const [name, { url, line }] of links) {
    if (!seen.has(name)) fail(line, `the link [${name}] has no version heading`);
    if (!url.startsWith('https://')) fail(line, `the link [${name}] must be an https URL`);
  }
  if (!versions.some(v => v.name === 'Unreleased')) {
    fail(lines.length, 'keep a "## [Unreleased]" heading for changes not yet released');
  }
  return { errors, versions };
}

// The body of one released version, sections and entries only, for a GitHub release.
export function releaseNotes(text, name) {
  const { errors, versions } = parseChangelog(text);
  if (errors.length > 0) return { errors, notes: null };
  const version = versions.find(v => v.name === name);
  if (!version || !version.semver) {
    return { errors: [`CHANGELOG.md has no released section "## [${name}] - YYYY-MM-DD"`], notes: null };
  }
  const notes = version.sections
    .map(s => [`### ${s.name}`, '', ...s.lines].join('\n').trimEnd())
    .join('\n\n');
  return { errors: [], notes: `${notes}\n` };
}

function main([command, arg]) {
  const text = readFileSync(new URL('../CHANGELOG.md', import.meta.url), 'utf8');
  if (command === 'check') {
    const { errors } = parseChangelog(text);
    errors.forEach(e => console.error(e));
    return errors.length > 0 ? 1 : 0;
  }
  if (command === 'notes' && arg) {
    const { errors, notes } = releaseNotes(text, arg.replace(/^v/, ''));
    if (errors.length > 0) {
      errors.forEach(e => console.error(e));
      return 1;
    }
    process.stdout.write(notes);
    return 0;
  }
  console.error('usage: node scripts/changelog.mjs check | notes <version>');
  return 2;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  process.exitCode = main(process.argv.slice(2));
}
