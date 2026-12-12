//! Property checks over bounded rules, signals and periods.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

use gitorgasm_scoring::{
    ContributionCounts, Period, PeriodInstant, Ruleset, ScoreQuery, Signal, SignalType, TeamDefinition, TeamMembership,
    ZeroPointCondition, ZeroPointKind,
};
use proptest::prelude::*;

mod common;
use crate::common::user_signal;

const KINDS: [SignalType; 10] = [
    SignalType::Commit,
    SignalType::PrOpen,
    SignalType::PrMerge,
    SignalType::PrCloseNoMerge,
    SignalType::IssueOpen,
    SignalType::IssueClose,
    SignalType::Review,
    SignalType::ReviewComment,
    SignalType::Comment,
    SignalType::Spam,
];

/// Kinds that never carry a penalty, so their scores are nonnegative.
const REWARD_KINDS: [SignalType; 8] = [
    SignalType::Commit,
    SignalType::PrOpen,
    SignalType::PrMerge,
    SignalType::IssueOpen,
    SignalType::IssueClose,
    SignalType::Review,
    SignalType::ReviewComment,
    SignalType::Comment,
];

/// 2026-01-01T00:00:00Z.
const BASE: i64 = 1_767_225_600;
const SPAN_SECONDS: i64 = 60 * 86_400;

fn timestamp(offset: i64) -> String {
    time::OffsetDateTime::from_unix_timestamp(BASE + offset)
        .unwrap()
        .format(&time::format_description::well_known::Rfc3339)
        .unwrap()
}

fn instant(offset: i64) -> PeriodInstant {
    timestamp(offset).parse().unwrap()
}

fn signal_strategy(kinds: &'static [SignalType]) -> impl Strategy<Value = Signal> {
    (
        1..=6_i64,
        0..kinds.len(),
        0..4_usize,
        0..SPAN_SECONDS,
        proptest::option::of(any::<bool>()),
        proptest::option::of(prop::sample::select(vec!["approved", "commented", "changes_requested"])),
    )
        .prop_map(move |(user_id, kind, repo, offset, is_bot, state)| {
            let mut signal = user_signal(user_id, kinds[kind], &format!("org/repo-{repo}"), &timestamp(offset));
            signal.metadata.is_bot = is_bot;
            signal.metadata.state = state.map(str::to_owned);
            signal
        })
}

fn rules_strategy() -> impl Strategy<Value = Ruleset> {
    (
        prop::collection::vec(0.0..=100.0_f64, KINDS.len()),
        prop::collection::vec(0.0..=10.0_f64, 0..4),
        prop::collection::vec(0.0..=10.0_f64, 3),
        -100.0..=0.0_f64,
        -100.0..=0.0_f64,
        any::<bool>(),
    )
        .prop_map(|(points, factors, weights, spam, closed, bots)| {
            // Quarter steps keep values exactly representable through JSON round trips.
            let q = |value: f64| (value * 4.0).round() / 4.0;
            let (points, factors, weights): (Vec<_>, Vec<_>, Vec<_>) = (
                points.into_iter().map(q).collect(),
                factors.into_iter().map(q).collect(),
                weights.into_iter().map(q).collect(),
            );
            let (spam, closed) = (q(spam), q(closed));
            let mut rules = Ruleset::balanced_default();
            for (rule, points) in rules.base_points.iter_mut().zip(&points) {
                rule.points = *points;
            }
            for (rule, factor) in rules.multipliers.iter_mut().zip(&factors) {
                rule.factor = *factor;
            }
            for (weight, value) in rules.review_state_weights.iter_mut().zip(&weights) {
                weight.weight = *value;
            }
            rules.spam_penalty = spam;
            rules.pr_closed_no_merge_penalty = closed;
            rules.zero_point_conditions.push(ZeroPointCondition {
                kind: ZeroPointKind::BotActivity,
                enabled: bots,
            });
            rules
        })
}

fn count_vector(counts: &ContributionCounts) -> [u32; 6] {
    [
        counts.commits,
        counts.pull_requests,
        counts.reviews,
        counts.review_comments,
        counts.issues,
        counts.comments,
    ]
}

fn sum_counts<'a>(rows: impl Iterator<Item = &'a ContributionCounts>) -> [u32; 6] {
    rows.fold([0; 6], |mut sum, counts| {
        for (total, value) in sum.iter_mut().zip(count_vector(counts)) {
            *total += value;
        }
        sum
    })
}

/// Signals whose timestamps are all distinct, so their order in the input carries no meaning.
fn distinct_signals() -> impl Strategy<Value = Vec<Signal>> {
    prop::collection::vec(signal_strategy(&KINDS), 0..60).prop_map(|mut signals| {
        for (i, signal) in signals.iter_mut().enumerate() {
            let offset = i64::try_from(i).unwrap() * 3_607;
            signal.event_timestamp = timestamp(offset % SPAN_SECONDS);
        }
        signals
    })
}

fn teams_strategy() -> impl Strategy<Value = (Vec<TeamDefinition>, Vec<TeamMembership>)> {
    let restriction = proptest::option::of(prop::collection::btree_set(0..4_usize, 0..4));
    (
        prop::collection::vec(restriction, 1..4),
        prop::collection::vec((1..=6_i64, 0..4_usize), 0..12),
    )
        .prop_map(|(restrictions, members)| {
            let teams: Vec<_> = restrictions
                .into_iter()
                .enumerate()
                .map(|(i, repos)| TeamDefinition {
                    team_slug: format!("team-{i}"),
                    team_name: format!("Team {i}"),
                    repository_names: repos.map(|r| r.into_iter().map(|n| format!("org/repo-{n}")).collect()),
                })
                .collect();
            let memberships = members
                .into_iter()
                .map(|(user_id, team)| {
                    let team = team % teams.len();
                    TeamMembership {
                        user_id,
                        team_slug: format!("team-{team}"),
                        team_name: format!("Team {team}"),
                        repository_names: None,
                    }
                })
                .collect();
            (teams, memberships)
        })
}

fn score(signals: &[Signal], query: &ScoreQuery) -> gitorgasm_scoring::Scoreboards {
    gitorgasm_scoring::score(signals, &[], &[], query).unwrap()
}

fn assert_competition_ranks(rows: &[(f64, u32)]) {
    for (i, (score, rank)) in rows.iter().enumerate() {
        let above = rows.iter().filter(|(other, _)| other > score).count();
        assert_eq!(*rank as usize, above + 1, "row {i}");
        for (other, other_rank) in rows {
            assert_eq!(other.to_bits() == score.to_bits(), other_rank == rank);
        }
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    #[test]
    fn reward_totals_are_finite_and_nonnegative(
        signals in prop::collection::vec(signal_strategy(&REWARD_KINDS), 0..60),
        rules in rules_strategy(),
    ) {
        let query = ScoreQuery { rules, ..ScoreQuery::default() };
        let boards = score(&signals, &query);
        for row in &boards.contributors {
            prop_assert!(row.totals.score.is_finite());
            prop_assert!(row.totals.score >= 0.0);
        }
        for row in &boards.repositories {
            prop_assert!(row.totals.score.is_finite());
            prop_assert!(row.totals.score >= 0.0);
        }
    }

    #[test]
    fn narrower_periods_never_increase_counts(
        signals in prop::collection::vec(signal_strategy(&KINDS), 0..60),
        outer in (0..SPAN_SECONDS / 2, SPAN_SECONDS / 2 + 1..=SPAN_SECONDS),
        inner in (0..=SPAN_SECONDS, 0..=SPAN_SECONDS),
    ) {
        let (lo, hi) = (inner.0.min(inner.1), inner.0.max(inner.1));
        let start = lo.max(outer.0);
        let end = hi.min(outer.1);
        prop_assume!(start < end);
        let wide = ScoreQuery {
            period: Period::Custom { start: instant(outer.0), end: instant(outer.1) },
            ..ScoreQuery::default()
        };
        let narrow = ScoreQuery {
            period: Period::Custom { start: instant(start), end: instant(end) },
            ..ScoreQuery::default()
        };
        let wide = score(&signals, &wide);
        let narrow = score(&signals, &narrow);
        for row in &narrow.contributors {
            let outer_row = wide.contributors.iter().find(|w| w.user_id == row.user_id);
            prop_assert!(outer_row.is_some());
            let (a, b) = (&row.totals.counts, &outer_row.unwrap().totals.counts);
            prop_assert!(a.commits <= b.commits);
            prop_assert!(a.pull_requests <= b.pull_requests);
            prop_assert!(a.reviews <= b.reviews);
            prop_assert!(a.review_comments <= b.review_comments);
            prop_assert!(a.issues <= b.issues);
            prop_assert!(a.comments <= b.comments);
        }
    }

    #[test]
    fn ranks_follow_competition_ranking(
        signals in prop::collection::vec(signal_strategy(&KINDS), 0..60),
        rules in rules_strategy(),
    ) {
        let query = ScoreQuery { rules, ..ScoreQuery::default() };
        let boards = score(&signals, &query);
        let contributors: Vec<_> = boards.contributors.iter().map(|r| (r.totals.score, r.rank)).collect();
        assert_competition_ranks(&contributors);
        let repositories: Vec<_> = boards.repositories.iter().map(|r| (r.totals.score, r.rank)).collect();
        assert_competition_ranks(&repositories);
    }

    #[test]
    fn score_query_json_round_trips(
        rules in rules_strategy(),
        bounds in (0..SPAN_SECONDS, 1..=SPAN_SECONDS),
        custom in any::<bool>(),
    ) {
        let period = if custom {
            Period::Custom { start: instant(bounds.0.min(bounds.1 - 1)), end: instant(bounds.1) }
        } else {
            Period::All
        };
        let query = ScoreQuery { period, rules, ..ScoreQuery::default() };
        let json = serde_json::to_string(&query).unwrap();
        let back: ScoreQuery = serde_json::from_str(&json).unwrap();
        prop_assert_eq!(back, query);
    }

    #[test]
    fn input_order_does_not_change_the_output(
        (signals, shuffled) in distinct_signals().prop_flat_map(|signals| {
            let shuffled = Just(signals.clone()).prop_shuffle();
            (Just(signals), shuffled)
        }),
        (teams, memberships) in teams_strategy(),
    ) {
        let query = ScoreQuery::default();
        let a = gitorgasm_scoring::score(&signals, &teams, &memberships, &query).unwrap();
        let b = gitorgasm_scoring::score(&shuffled, &teams, &memberships, &query).unwrap();
        prop_assert_eq!(serde_json::to_string(&a).unwrap(), serde_json::to_string(&b).unwrap());
    }

    #[test]
    fn contributor_and_repository_views_count_the_same_events(
        signals in prop::collection::vec(signal_strategy(&KINDS), 0..60),
        rules in rules_strategy(),
    ) {
        let query = ScoreQuery { rules, ..ScoreQuery::default() };
        let boards = score(&signals, &query);
        prop_assert_eq!(
            sum_counts(boards.contributors.iter().map(|r| &r.totals.counts)),
            sum_counts(boards.repositories.iter().map(|r| &r.totals.counts))
        );
        let lines = |rows: &mut dyn Iterator<Item = (i64, i64)>| rows.fold((0, 0), |s, r| (s.0 + r.0, s.1 + r.1));
        prop_assert_eq!(
            lines(&mut boards.contributors.iter().map(|r| (r.totals.additions, r.totals.deletions))),
            lines(&mut boards.repositories.iter().map(|r| (r.totals.additions, r.totals.deletions)))
        );
    }

    #[test]
    fn team_counts_never_exceed_their_members_counts(
        signals in prop::collection::vec(signal_strategy(&KINDS), 0..60),
        (teams, memberships) in teams_strategy(),
    ) {
        let boards = gitorgasm_scoring::score(&signals, &teams, &memberships, &ScoreQuery::default()).unwrap();
        for team in &boards.teams {
            let mut members: Vec<i64> = memberships
                .iter()
                .filter(|m| m.team_slug == team.team_slug)
                .map(|m| m.user_id)
                .collect();
            members.sort_unstable();
            members.dedup();
            prop_assert_eq!(team.member_count as usize, members.len());
            let member_sum = sum_counts(
                boards.contributors.iter().filter(|c| members.contains(&c.user_id)).map(|c| &c.totals.counts),
            );
            for (team_count, member_count) in count_vector(&team.totals.counts).into_iter().zip(member_sum) {
                prop_assert!(team_count <= member_count, "{} {:?} > {:?}", team.team_slug, team.totals.counts, member_sum);
            }
        }
    }
}
