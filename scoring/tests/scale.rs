//! Checks that large contribution sets retain all scored events.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

use gitorgasm_scoring::{ScoreQuery, Signal, SignalType, score};

mod common;
use crate::common::signal;

#[test]
fn scores_ten_thousand_events_without_dropping_events_or_views() {
    let signals: Vec<Signal> = (0..10_000)
        .map(|i| {
            signal(
                i64::from(i % 100),
                &format!("member-{}", i % 100),
                &format!("repo-{}", i % 20),
                SignalType::Commit,
                &format!("2026-01-{:02}T{:02}:00:00Z", i / 1000 + 1, i / 100 % 10),
            )
        })
        .collect();
    let scores = score(&signals, &[], &[], &ScoreQuery::default()).unwrap();
    assert_eq!(scores.contributors.len(), 100);
    assert_eq!(scores.repositories.len(), 20);
    assert_eq!(scores.teams.len(), 0);
    assert_eq!(
        scores
            .contributors
            .iter()
            .map(|row| u64::from(row.totals.counts.commits))
            .sum::<u64>(),
        10_000
    );
    assert_eq!(
        scores
            .repositories
            .iter()
            .map(|row| u64::from(row.totals.counts.commits))
            .sum::<u64>(),
        10_000
    );
}
