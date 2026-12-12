#![allow(
    dead_code,
    reason = "each test binary uses a different subset of these helpers, so expect would fail in the ones that use them all"
)]

use gitorgasm_scoring::{Metadata, Signal, SignalType};

pub(crate) fn signal(user_id: i64, user_login: &str, repo: &str, kind: SignalType, at: &str) -> Signal {
    Signal {
        user_id,
        user_login: user_login.into(),
        repo: repo.into(),
        kind,
        event_timestamp: at.into(),
        metadata: Metadata::default(),
    }
}

pub(crate) fn user_signal(user_id: i64, kind: SignalType, repo: &str, at: &str) -> Signal {
    signal(user_id, &format!("user-{user_id}"), repo, kind, at)
}

pub(crate) fn assert_score(actual: f64, expected: f64) {
    assert_eq!(actual.to_bits(), expected.to_bits());
}
