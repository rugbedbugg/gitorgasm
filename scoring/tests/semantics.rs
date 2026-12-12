//! Checks scoring rules, shared totals, and error contracts.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

use gitorgasm_scoring::{Ruleset, ScoreQuery, ScoringError, SignalType, TeamDefinition, TeamMembership, score};

mod common;
use crate::common::{assert_score, user_signal as signal};

#[test]
fn balanced_defaults_reward_review_and_pr_without_double_scoring_across_views() {
    let at = "2026-01-05T10:00:00Z";
    let mut bot = signal(1, SignalType::PrMerge, "org/api", at);
    bot.metadata.is_bot = Some(true);
    let mut self_review = signal(2, SignalType::Review, "org/api", at);
    self_review.metadata.is_self_review = Some(true);
    let signals = vec![
        signal(1, SignalType::Commit, "org/api", at),
        signal(1, SignalType::PrOpen, "org/api", at),
        signal(1, SignalType::PrMerge, "org/api", at),
        signal(2, SignalType::Review, "org/api", at),
        signal(2, SignalType::IssueOpen, "org/api", at),
        signal(2, SignalType::IssueClose, "org/api", at),
        bot,
        self_review,
    ];
    let teams = vec![
        TeamDefinition {
            team_slug: "dev".into(),
            team_name: "Developers".into(),
            repository_names: Some(vec!["org/api".into()]),
        },
        TeamDefinition {
            team_slug: "other".into(),
            team_name: "Other repository".into(),
            repository_names: Some(vec!["other/api".into()]),
        },
        TeamDefinition {
            team_slug: "unassigned".into(),
            team_name: "No repositories".into(),
            repository_names: Some(vec![]),
        },
        TeamDefinition {
            team_slug: "empty".into(),
            team_name: "No members".into(),
            repository_names: Some(vec!["org/api".into()]),
        },
    ];
    let memberships =
        [(1, "dev"), (2, "dev"), (1, "dev"), (1, "other"), (1, "unassigned")].map(|(user_id, slug)| TeamMembership {
            user_id,
            team_slug: slug.into(),
            team_name: "Membership name must not replace definition".into(),
            repository_names: None,
        });

    let scored = score(&signals, &teams, &memberships, &ScoreQuery::default()).unwrap();
    assert_eq!(scored.contributors.len(), 2);
    assert_eq!(scored.contributors[0].user_id, 1);
    assert_score(scored.contributors[0].totals.score, 9.0);
    assert_eq!(scored.contributors[1].user_id, 2);
    assert_score(scored.contributors[1].totals.score, 6.0);
    assert_eq!(scored.repositories.len(), 1);
    assert_eq!(scored.repositories[0].repo_name, "org/api");
    assert_score(scored.repositories[0].totals.score, 15.0);
    assert_eq!(scored.teams.len(), 4);
    assert_eq!(scored.teams[0].team_slug, "dev");
    assert_eq!(scored.teams[0].team_name, "Developers");
    assert_eq!(scored.teams[0].totals, scored.repositories[0].totals);
    assert_eq!(scored.teams[0].member_count, 2);
    for (row, (slug, members)) in scored.teams[1..]
        .iter()
        .zip([("other", 1), ("unassigned", 1), ("empty", 0)])
    {
        assert_eq!(row.team_slug, slug);
        assert_eq!(row.member_count, members);
        assert_score(row.totals.score, 0.0);
        assert_eq!(row.totals.counts.commits, 0);
        assert_eq!(row.totals.counts.pull_requests, 0);
        assert_eq!(row.totals.counts.reviews, 0);
    }
    assert_eq!(scored.repositories[0].totals.counts.pull_requests, 3);
    assert_eq!(scored.repositories[0].totals.counts.reviews, 2);
    assert_eq!(scored.repositories[0].totals.counts.issues, 2);
}

#[test]
fn bots_and_self_reviews_count_but_do_not_score() {
    let at = "2026-01-05T10:00:00Z";
    let mut bot = signal(1, SignalType::PrMerge, "api", at);
    bot.metadata.is_bot = Some(true);
    let mut review = signal(1, SignalType::Review, "api", at);
    review.metadata.is_self_review = Some(true);
    let signals = vec![bot, review];
    let totals = &score(&signals, &[], &[], &ScoreQuery::default()).unwrap().contributors[0].totals;
    assert_score(totals.score, 0.0);
    assert_eq!(totals.counts.pull_requests, 1);
    assert_eq!(totals.counts.reviews, 1);
}

#[test]
fn daily_quota_and_weekly_decay_follow_utc_calendar() {
    let mut signals = Vec::new();
    for day in 5..=7 {
        for hour in 0..10 {
            signals.push(signal(
                1,
                SignalType::Commit,
                "api",
                &format!("2026-01-{day:02}T{hour:02}:00:00Z"),
            ));
        }
    }
    signals.push(signal(1, SignalType::Commit, "api", "2026-01-07T11:00:00Z"));
    // Sunday offset is Monday UTC; it falls into the following UTC day/week.
    signals.push(signal(1, SignalType::Commit, "api", "2026-01-11T23:30:00-02:00"));

    let row = &score(&signals, &[], &[], &ScoreQuery::default()).unwrap().contributors[0];
    // 20 full points, 10 decayed (0.95 down to 0.5), one new-week point.
    assert!((row.totals.score - 28.25).abs() < 1e-9);
    assert_eq!(row.totals.counts.commits, 32);
}

#[test]
fn rules_reject_non_finite_or_negative_inputs_and_scores_count_all_events() {
    let signals = vec![signal(1, SignalType::Commit, "api", "2026-01-05T10:00:00Z")];

    let mut query = ScoreQuery::default();
    query.rules.base_points[0].points = -1.0;
    assert_eq!(
        score(&signals, &[], &[], &query),
        Err(ScoringError::InvalidRule("basePoints.points"))
    );
    query.rules.base_points[0].points = f64::INFINITY;
    assert_eq!(
        score(&signals, &[], &[], &query),
        Err(ScoringError::NonFiniteRule("basePoints.points"))
    );
    assert_score(Ruleset::balanced_default().base_points[0].points, 1.0);
}

#[test]
fn utc_day_month_rollovers_reset_quotas_and_first_activity_multipliers() {
    use gitorgasm_scoring::{DailyQuota, MultiplierKind, MultiplierRule};

    let signals = vec![
        signal(1, SignalType::Commit, "api", "2024-03-01T01:59:59.999999999+02:00"),
        signal(1, SignalType::Commit, "api", "2024-02-29T23:59:59.999999998Z"),
        signal(1, SignalType::Commit, "api", "2024-03-01T00:00:00Z"),
        signal(1, SignalType::Commit, "api", "2024-02-29T23:00:00-01:00"),
    ];
    let membership = TeamMembership {
        user_id: 1,
        team_slug: "dev".into(),
        team_name: "Development".into(),
        repository_names: None,
    };
    let memberships = vec![membership];
    let mut query = ScoreQuery::default();
    query.rules.daily_quotas = vec![DailyQuota {
        kind: SignalType::Commit,
        limit: 1,
    }];
    query.rules.multipliers = vec![MultiplierRule {
        kind: MultiplierKind::FirstActivity,
        factor: 3.0,
        applies_to: vec![SignalType::Commit],
    }];
    let boards = score(&signals, &[], &memberships, &query).unwrap();
    for totals in [
        &boards.contributors[0].totals,
        &boards.repositories[0].totals,
        &boards.teams[0].totals,
    ] {
        assert_score(totals.score, 6.0);
        assert_eq!(totals.counts.commits, 4);
    }
}

#[test]
fn iso_week_counts_continue_across_calendar_year_then_reset_on_monday() {
    let signals = vec![
        signal(1, SignalType::Commit, "api", "2020-12-31T23:59:59Z"),
        signal(1, SignalType::Commit, "api", "2021-01-01T00:00:00Z"),
        signal(1, SignalType::Commit, "api", "2021-01-03T23:00:00-01:00"),
    ];

    let mut query = ScoreQuery::default();
    query.rules.diminishing_returns.weekly_threshold = 1;
    query.rules.diminishing_returns.decay_factor = 0.5;
    let boards = score(&signals, &[], &[], &query).unwrap();
    assert_score(boards.contributors[0].totals.score, 2.5);
    assert_eq!(boards.contributors[0].totals.counts.commits, 3);
}

#[test]
fn rules_reject_unknown_nested_fields() {
    let mut base_unknown: serde_json::Value = serde_json::to_value(ScoreQuery::default()).unwrap();
    base_unknown["rules"]["diminishingReturns"]["extra"] = serde_json::json!(1);
    assert!(serde_json::from_value::<ScoreQuery>(base_unknown).is_err());
}
