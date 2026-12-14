# Scoring

This Rust crate scores a complete snapshot of one organization's GitHub contributions. It does not fetch contributions or persist them. The caller supplies complete signals, team definitions and memberships without mixing organizations. Re-run each refreshed snapshot rather than adding earlier point totals. Results are deterministic for the same inputs and query; no implicit current time is used.

## Module structure

- `model/` defines signals, totals, leaderboard rows, and nested scoring rules.
- `engine/` keeps event aggregation separate from point calculation and team membership.
- `query/` holds the options, period and filter types and the `score` entry point.
- `bin/score_command/` owns request/error protocol types and stdin/stdout execution.
- `bin/benchmark/` owns timing and its deterministic workload.
- Binary entrypoints only delegate to their private command modules.
- Each domain uses `mod.rs` for explicit exports. `lib.rs` exposes the crate API.
- Tests group query behavior by filter and period.

## Default scoring

| Event type | Points | Daily per-user limit |
| --- | ---: | ---: |
| `commit` | 1 | 10 |
| `pr_open` | 4 | 10 |
| `pr_merge` | 4 | 10 |
| `review` | 3 | 10 |
| `issue_open` | 2 | 10 |
| `issue_close` | 1 | 10 |
| `pr_close_no_merge`, `review_comment`, `comment`, `spam` | 0 | none |

Each eligible event receives its type's base points. Bot activity (`metadata.isBot: true`) and self-reviews (`metadata.isSelfReview: true` on reviews) receive zero points, but appear in event counts. An omitted flag is false. The ingestion source must determine the actor and flags; the scorer does not infer them from message text. `pr_open` and `pr_merge` are two distinct contributions, each scored once when the upstream source emits them. An issue close is credited to the actor represented by the signal's user ID. No linked-PR metadata is required to score it. Review states `approved`, `changes_requested`, and `commented` have default weight 1; absent state means `commented`, and unknown states have weight 1. Commit addition/deletion counts are reported as metadata, never used to increase points.

The first 10 eligible events **per user, type, UTC day** earn points. Further events that day remain counted but score zero. Among events that pass that limit, the first 20 **per user, type, ISO UTC week** receive full points. The 21st receives 95%, then 90%, etc., to a floor of 25%. Weekly counts reset at Monday 00:00 UTC; daily limits reset at UTC midnight. Signals are scored in timestamp order (equal timestamps retain input order). Flags that zero an event do not consume a quota. Points are attributed once to their contributor, repository, and each qualifying team; repositories do not independently re-score events. A team may restrict its events to named repositories. Duplicate team memberships do not duplicate events. Teams with no selected signals retain zero rows. Sort is descending by score; equal scores share a rank (1,1,3); row order among ties stays stable.

For custom `rules`, base points are per-type entries, later duplicate entries override earlier ones; zero-point conditions and daily quotas also use the last entry. Nonnegative finite base points, weights, multipliers, decay factors and floor fractions are required, with decay and floor at most 1. Penalties must be zero or negative. For each qualifying event, compute `base × max(floorFraction, 1 − max(0, weeklyOccurrence − weeklyThreshold) × decayFactor) × applicable multipliers × review state weight`. `first_activity` applies once per scored user/type/day; `merged_pr_commit` requires `metadata.isInMergedPR`, and `pr_linked_to_issue` requires a PR merge with `metadata.hasLinkedIssue`. Applied custom multiplier factors multiply together. `spamPenalty` and `prClosedNoMergePenalty` apply to their event types unless excluded by enabled zero-point conditions. The row `score` is the sum of category points and penalties, floored at zero. Category breakdowns, counts and `additions`/`deletions` are emitted alongside it. Default multipliers and penalties are zero/empty, so unobserved metadata does not confer points. `Ruleset::balanced_default()` is the canonical default; `ScoreQuery::default()` selects it.

## CLI JSON contract

From `scoring/`, run `cargo run --bin score < request.json > scores.json`, or build with `cargo build --bin score` and invoke `target/debug/score`. Input is **one** JSON object on stdin; `teams` is optional and defaults to `[]`:

```json
{
  "organization": "12345",
  "signals": [
    {"userId": 42, "userLogin": "alice", "type": "pr_open", "repo": "org/api", "eventTimestamp": "2026-01-05T10:00:00Z", "metadata": {"isBot": false}}
  ],
  "teams": [
    {"teamSlug": "backend", "teamName": "Backend", "repositoryNames": ["org/api"]}
  ],
  "memberships": [
    {"userId": 42, "teamSlug": "backend", "teamName": "Backend"}
  ],
  "query": {}
}
```

`organization` is a nonblank string (installation ID or account login); `signals` is the complete selected snapshot, not incremental point totals. Each signal requires integer `userId`, string `userLogin`, `type`, `repo`, and RFC 3339 `eventTimestamp`. Types are `commit`, `pr_open`, `pr_merge`, `pr_close_no_merge`, `issue_open`, `issue_close`, `review`, `review_comment`, `comment`, or standalone `spam` (the GitHub ingester never fabricates spam). Optional metadata contains `isBot`, `isSelfReview`, `isSelfMerge`, `isInMergedPR`, `hasLinkedIssue`, `hasLinkedPR` booleans, `state`, and integer `additions`/`deletions`; no message/body/content is needed.

Definitions contain `teamSlug`, `teamName` and optional `repositoryNames`. Definition restrictions are authoritative: absent/null means unrestricted, `[]` means no repositories, and a populated list restricts by qualified name. Definitions without members produce zero-score rows. Memberships contain real integer `userId`, `teamSlug`, `teamName`, and optional `repositoryNames`. Without a definition, listed membership restrictions are combined; no listed restriction means unrestricted. Duplicate memberships do not inflate member counts. Unknown keys on signals, definitions and memberships are input errors (exit 2), so a misspelled `repositoryNames` cannot lift a restriction.

The Go caller always sends `repositoryNames` on definitions. People sync publishes a team's repositories only after reading every page, so `[]` from Go means GitHub reported no accessible repositories for that team, and the team scores zero. Absent/null is kept for other callers and is never sent by Go.

`query: {}` selects all events with the balanced default rules. It can contain:

```json
{
  "period": {"kind": "custom", "start": "2026-01-01T00:00:00Z", "end": "2026-02-01T00:00:00Z"},
  "filter": {"preset": "code", "users": [42], "repositories": ["api"], "kinds": ["commit", "pr_open"], "excludeBots": true, "search": "ali"}
}
```

A period is `{ "kind": "all" }`, `{ "kind": "custom", "start": RFC3339, "end": RFC3339 }`, or `{ "kind": "preset", "preset": NAME, "as_of": RFC3339 }`. Preset names: `today`, `this_week`, `this_month`, `last7_days`, `last30_days`, `last90_days`, `last365_days`. `as_of` is **required**, is the exclusive end, and eliminates clock-dependent cache keys. Every bounded period includes its start and excludes its end; invalid or zero-width bounds fail. Note `as_of` is snake_case inside `period`, while filter and signal fields are camelCase. All optional filter fields default to no restriction. Preset is `all`, `code` (commits and PRs), `reviews` (reviews and comments), or `issues`. Lists intersect with the preset and each other. `search` is a trimmed ASCII case-insensitive substring of a login **or** repository name. Query may also contain `rules` as a complete camelCase `Ruleset` JSON object with `basePoints`, `multipliers`, `reviewStateWeights`, `dailyQuotas`, `diminishingReturns` (`weeklyThreshold`, `decayFactor`, `floorFraction`), `zeroPointConditions`, `spamPenalty`, and `prClosedNoMergePenalty`. Omit `rules` to use all defaults; specifying it requires the complete object. Rule entries use `type` for contribution types, `kind` for multiplier/zero-point kinds, and `appliesTo` for multiplier signal types.

Stdout is one `Scoreboards` JSON object `{ "contributors": [...], "repositories": [...], "teams": [...] }`. Contributor rows contain `userId`, `userLogin`; repository rows `repoName`; team rows `teamSlug`, `teamName`, `memberCount`. Every row also contains `rank`, `score`, `breakdown` (`commits`, `pullRequests`, `reviews`, `reviewComments`, `issues`, `comments`, `penalties`), `counts` (same categories except penalties), `additions`, and `deletions`. Empty definitions and memberships produce `teams: []`; definitions without members retain zero rows. Invalid JSON, incomplete envelopes, unsupported types, invalid timestamps/rules/periods, or empty organization names exit 2 with stderr, not success JSON. I/O/internal failures exit 1.

To validate a saved query without scoring a snapshot, run `cargo run --bin score -- --validate-query < query.json`. This mode reads a **bare** `ScoreQuery` object (for example `{}` or the query example above), writes no stdout on success, and exits with code 2 on invalid JSON, period, filter enum, or rules. `ScoreQuery::validate()` exposes the same validation to Rust callers.

Date/time parsing and calendar arithmetic use the maintained `time` crate. Signals retain nanosecond ordering and precision (including milliseconds), normalize offsets to UTC for quotas, and reject leap seconds as invalid timestamps. `T`, lowercase `t`, and a space separator, lowercase `z`, numeric offsets, and fractional seconds longer than nine digits (truncated, not rounded) remain accepted.

Period boundaries retain the existing relaxed timestamp input forms: unpadded components, component whitespace, `UTC`, colonless offsets, and signed expanded years. Query serialization normalizes to UTC `Z` with 0/3/6/9 fractional digits. Explicit leap-second boundaries remain ordered after the preceding second and before the next minute; this does not enable leap-second signal ingestion.
Out-of-range period dates or overflowing UTC conversions are invalid input, not scorer panics.

## Query API

`score(&signals, &teams, &memberships, &ScoreQuery::default())` scores one organization's snapshot and returns the contributor, repository and team boards. Custom periods use `Period::Custom { start, end }`, and relative periods use `Period::Preset { preset, as_of }`. `SignalFilter` selects users, repositories, types, bots and search. The crate keeps no state between calls: the Go core caches results per scoring generation (ADR 0004), and each CLI request scores once.

Rust callers use `PeriodInstant` for `start`, `end`, and `as_of`: `"2024-02-29T00:00:00Z".parse::<PeriodInstant>()?`, or `PeriodInstant::try_from(offset_datetime)?` for an ordinary `time::OffsetDateTime` (years outside ±262,142 are rejected). The small boundary type retains explicit leap-second metadata; date validity, UTC normalization, ISO weeks, and calendar arithmetic belong to `time`, not a separate calendar implementation.

## Deterministic scale check

`cargo run --release --bin score-bench -- --limit-seconds 60` scores 100,000 generated events through `score` and exits nonzero if scoring time exceeds 60 seconds. It reports real contributor/repository/team counts and measured elapsed seconds; there is no precomputed answer. The generated input and event order are deterministic. The timer measures scoring, not generation or compilation. Integration tests: `cargo test --locked` from `scoring/`.

## Output fixtures

`tests/fixtures/<name>.input.json` is piped to the `score` binary and its stdout must equal `<name>.expected.json` byte for byte, so renamed fields, a changed breakdown or a different float format fail the build. After an intended output change, run `UPDATE_FIXTURES=1 cargo test --locked --test fixtures` and review the diff. `tests/golden` holds older fixtures that no test reads; leave them as they are.
