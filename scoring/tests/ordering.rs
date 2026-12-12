//! Checks input ordering and deterministic ties.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

use gitorgasm_scoring::{ScoreQuery, SignalType, TeamDefinition, TeamMembership, score};

mod common;
use crate::common::{assert_score, user_signal as signal};

#[test]
fn equal_timestamp_quotas_and_equal_scores_retain_input_and_definition_order() {
    use gitorgasm_scoring::DailyQuota;

    let at = "2026-01-05T10:00:00Z";
    let signals = vec![
        signal(1, SignalType::Commit, "org/z", at),
        signal(1, SignalType::Commit, "org/a", at),
    ];
    let definitions = ["z", "a"].map(|slug| TeamDefinition {
        team_slug: slug.into(),
        team_name: slug.into(),
        repository_names: None,
    });
    let memberships = ["a", "z"].map(|slug| TeamMembership {
        user_id: 1,
        team_slug: slug.into(),
        team_name: slug.into(),
        repository_names: None,
    });
    let mut query = ScoreQuery::default();
    query.rules.daily_quotas = vec![DailyQuota {
        kind: SignalType::Commit,
        limit: 1,
    }];
    let first = score(&signals, &definitions, &memberships, &query).unwrap();
    assert_eq!(first.repositories[0].repo_name, "org/z");
    assert_score(first.repositories[0].totals.score, 1.0);
    assert_eq!(first.repositories[1].repo_name, "org/a");
    assert_score(first.repositories[1].totals.score, 0.0);
    assert_eq!(first.teams[0].team_slug, "z");
    assert_eq!(first.teams[1].team_slug, "a");
    assert_score(first.teams[0].totals.score, 1.0);
    assert_score(first.teams[1].totals.score, 1.0);
    assert_eq!([first.teams[0].rank, first.teams[1].rank], [1, 1]);
    assert_eq!(score(&signals, &definitions, &memberships, &query).unwrap(), first);
}

#[test]
fn nanosecond_order_and_equal_instant_input_order_choose_latest_login() {
    let mut later = signal(1, SignalType::Commit, "api", "2024-02-29T23:59:59.123000002Z");
    later.user_login = "later".into();
    let mut earlier = signal(1, SignalType::Commit, "api", "2024-02-29T23:59:59.123000001Z");
    earlier.user_login = "earlier".into();
    let mut tied = signal(1, SignalType::Commit, "api", "2024-03-01T01:59:59.123000002+02:00");
    tied.user_login = "last-tied".into();
    let boards = score(&[later, earlier, tied], &[], &[], &ScoreQuery::default()).unwrap();
    assert_eq!(boards.contributors[0].user_login, "last-tied");
    assert_score(boards.contributors[0].totals.score, 3.0);
}
