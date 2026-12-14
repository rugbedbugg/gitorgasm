use gitorgasm_scoring::{Period, PeriodInstant, PeriodPreset, ScoreQuery, ScoringError, SignalType, score};
use time::OffsetDateTime;
use time::format_description::well_known::Rfc3339;

use crate::common::signal;

fn instant(value: &str) -> PeriodInstant {
    value.parse().unwrap()
}

#[test]
fn timestamp_and_rules_errors_keep_their_precedence() {
    let signals = vec![signal(1, "alice", "repo", SignalType::Commit, "invalid")];
    let mut query = ScoreQuery::default();
    query.rules.spam_penalty = 1.0;
    assert_eq!(
        score(&signals, &[], &[], &query),
        Err(ScoringError::InvalidRule("spamPenalty"))
    );

    query.period = Period::Custom {
        start: instant("2026-01-01T00:00:00Z"),
        end: instant("2026-02-01T00:00:00Z"),
    };
    assert_eq!(
        score(&signals, &[], &[], &query),
        Err(ScoringError::InvalidTimestamp("invalid".into()))
    );

    query.filter.users = vec![2];
    assert_eq!(
        score(&signals, &[], &[], &query),
        Err(ScoringError::InvalidRule("spamPenalty"))
    );
}

#[test]
fn custom_and_relative_periods_use_utc_half_open_boundaries() {
    let signals = vec![
        signal(1, "before", "repo", SignalType::Commit, "2026-01-04T23:59:59Z"),
        signal(2, "start", "repo", SignalType::Commit, "2026-01-05T02:00:00+02:00"),
        signal(3, "inside", "repo", SignalType::Commit, "2026-01-07T23:59:59Z"),
        signal(4, "end", "repo", SignalType::Commit, "2026-01-08T00:00:00Z"),
    ];
    let mut query = ScoreQuery::default();
    let end = instant("2026-01-08T00:00:00Z");
    query.period = Period::Custom {
        start: instant("2026-01-05T00:00:00Z"),
        end,
    };
    let names: Vec<_> = score(&signals, &[], &[], &query)
        .unwrap()
        .contributors
        .into_iter()
        .map(|r| r.user_login)
        .collect();
    assert_eq!(names, ["start", "inside"]);
    query.period = Period::Preset {
        preset: PeriodPreset::ThisWeek,
        as_of: end,
    };
    assert_eq!(score(&signals, &[], &[], &query).unwrap().contributors.len(), 2);
    query.period = Period::Preset {
        preset: PeriodPreset::Last7Days,
        as_of: end,
    };
    assert_eq!(score(&signals, &[], &[], &query).unwrap().contributors.len(), 3);
    query.period = Period::Custom { start: end, end };
    assert_eq!(score(&signals, &[], &[], &query), Err(ScoringError::InvalidPeriod));
}

#[test]
fn calendar_presets_use_utc_across_leap_days_months_and_iso_years() {
    for (preset, as_of, start) in [
        (PeriodPreset::Today, "2024-03-01T01:30:00+02:00", "2024-02-29T00:00:00Z"),
        (
            PeriodPreset::ThisMonth,
            "2024-03-01T01:30:00+02:00",
            "2024-02-01T00:00:00Z",
        ),
        (PeriodPreset::ThisWeek, "2021-01-01T12:00:00Z", "2020-12-28T00:00:00Z"),
        (
            PeriodPreset::Last7Days,
            "2024-03-01T12:34:56.123456789Z",
            "2024-02-23T12:34:56.123456789Z",
        ),
        (
            PeriodPreset::Last30Days,
            "2024-03-01T12:34:56.123456789Z",
            "2024-01-31T12:34:56.123456789Z",
        ),
        (PeriodPreset::Last7Days, "2100-03-01T12:00:00Z", "2100-02-22T12:00:00Z"),
        (PeriodPreset::Last7Days, "2000-03-01T12:00:00Z", "2000-02-23T12:00:00Z"),
    ] {
        let start = OffsetDateTime::parse(start, &Rfc3339).unwrap();
        let end = OffsetDateTime::parse(as_of, &Rfc3339).unwrap();
        let signals = vec![
            signal(
                1,
                "before",
                "repo",
                SignalType::Commit,
                &(start - time::Duration::NANOSECOND).format(&Rfc3339).unwrap(),
            ),
            signal(2, "start", "repo", SignalType::Commit, &start.format(&Rfc3339).unwrap()),
            signal(
                3,
                "inside",
                "repo",
                SignalType::Commit,
                &(end - time::Duration::NANOSECOND).format(&Rfc3339).unwrap(),
            ),
            signal(4, "end", "repo", SignalType::Commit, as_of),
        ];
        let query = ScoreQuery {
            period: Period::Preset {
                preset,
                as_of: end.try_into().unwrap(),
            },
            ..ScoreQuery::default()
        };
        let names: Vec<_> = score(&signals, &[], &[], &query)
            .unwrap()
            .contributors
            .into_iter()
            .map(|row| row.user_login)
            .collect();
        assert_eq!(names, ["start", "inside"], "{preset:?} at {as_of}");
    }
}

#[test]
fn offset_periods_normalize_utc_and_round_trip_without_precision_loss() {
    let query: ScoreQuery = serde_json::from_value(serde_json::json!({
        "period": {"kind":"custom",
            "start":"2024-03-01T01:59:59.123456789+02:00",
            "end":"2024-03-01T02:00:00+02:00"}
    }))
    .unwrap();
    query.validate().unwrap();
    let json = serde_json::to_value(&query).unwrap();
    assert_eq!(json["period"]["start"], "2024-02-29T23:59:59.123456789Z");
    assert_eq!(json["period"]["end"], "2024-03-01T00:00:00Z");
    assert_eq!(serde_json::from_value::<ScoreQuery>(json).unwrap(), query);
}

#[test]
fn midnight_presets_and_reversed_periods_remain_invalid() {
    for preset in [PeriodPreset::Today, PeriodPreset::ThisWeek, PeriodPreset::ThisMonth] {
        let query = ScoreQuery {
            period: Period::Preset {
                preset,
                as_of: instant("2024-01-01T02:00:00+02:00"),
            },
            ..ScoreQuery::default()
        };
        assert_eq!(query.validate(), Err(ScoringError::InvalidPeriod));
    }
    let query = ScoreQuery {
        period: Period::Custom {
            start: instant("2024-03-01T00:00:00.000000001Z"),
            end: instant("2024-03-01T00:00:00Z"),
        },
        ..ScoreQuery::default()
    };
    assert_eq!(query.validate(), Err(ScoringError::InvalidPeriod));
}

#[test]
fn period_offsets_reject_whole_day_hours() {
    assert_eq!(
        "2026-01-08T12:34:56+24:00".parse::<PeriodInstant>(),
        Err(ScoringError::InvalidPeriod)
    );
}

#[test]
fn relaxed_period_inputs_retain_canonical_utc_json() {
    for (input, canonical) in [
        ("2024-2-29t1:2:3.1z", "2024-02-29T01:02:03.100Z"),
        (" 2024 - 2 -29  1 : 2 :3.1234 UTC ", "2024-02-29T01:02:03.123400Z"),
        ("2024-03-01T01:02:03+0200", "2024-02-29T23:02:03Z"),
        ("2024-03-01T01:02:03−02:00", "2024-03-01T03:02:03Z"),
        ("+010000-01-01T00:00:00Z", "+10000-01-01T00:00:00Z"),
        ("-0001-01-01T00:00:00.000000001Z", "-0001-01-01T00:00:00.000000001Z"),
        ("9999-12-31T23:59:59-23:59", "+10000-01-01T23:58:59Z"),
        ("2016-12-31T23:59:60.123456789123Z", "2016-12-31T23:59:60.123456789Z"),
        ("2024-02-29T12:00:60.1Z", "2024-02-29T12:00:60.100Z"),
    ] {
        let query: ScoreQuery = serde_json::from_value(serde_json::json!({
            "period": {"kind":"preset", "preset":"last7_days", "as_of":input}
        }))
        .unwrap();
        query.validate().unwrap();
        let json = serde_json::to_value(&query).unwrap();
        assert_eq!(json["period"]["as_of"], canonical, "{input}");
        assert_eq!(serde_json::from_value::<ScoreQuery>(json).unwrap(), query);
    }
}

#[test]
fn leap_second_boundaries_do_not_clamp_or_round_regular_events() {
    let signals = vec![
        signal(
            1,
            "last-nanosecond",
            "repo",
            SignalType::Commit,
            "2016-12-31T23:59:59.999999999Z",
        ),
        signal(2, "next-minute", "repo", SignalType::Commit, "2017-01-01T00:00:00Z"),
    ];
    let mut query = ScoreQuery {
        period: Period::Custom {
            start: instant("2016-12-31T23:59:59Z"),
            end: instant("2016-12-31T23:59:60Z"),
        },
        ..ScoreQuery::default()
    };
    let rows = &score(&signals, &[], &[], &query).unwrap().contributors;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].user_login, "last-nanosecond");
    query.period = Period::Custom {
        start: instant("2016-12-31T23:59:60Z"),
        end: instant("2017-01-01T00:00:00.000000001Z"),
    };
    let rows = &score(&signals, &[], &[], &query).unwrap().contributors;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].user_login, "next-minute");
    query.period = Period::Custom {
        start: instant("2016-12-31T23:59:60.1Z"),
        end: instant("2016-12-31T23:59:60.2Z"),
    };
    query.validate().unwrap();
    assert_eq!(
        score(&signals, &[], &[], &query).unwrap().contributors,
        [] as [gitorgasm_scoring::ContributorScore; 0]
    );
}

#[test]
fn rolling_periods_count_an_explicit_leap_second_when_subtracting_days() {
    let signals = vec![
        signal(
            1,
            "before",
            "repo",
            SignalType::Commit,
            "2016-12-25T00:00:00.249999999Z",
        ),
        signal(2, "start", "repo", SignalType::Commit, "2016-12-25T00:00:00.250Z"),
        signal(3, "end", "repo", SignalType::Commit, "2017-01-01T00:00:00Z"),
    ];
    let query = ScoreQuery {
        period: Period::Preset {
            preset: PeriodPreset::Last7Days,
            as_of: instant("2016-12-31T23:59:60.250Z"),
        },
        ..ScoreQuery::default()
    };
    let rows = &score(&signals, &[], &[], &query).unwrap().contributors;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].user_login, "start");
}

#[test]
fn long_rolling_presets_start_exactly_n_days_of_24_hours_before_as_of() {
    for (preset, before, start) in [
        (
            PeriodPreset::Last90Days,
            "2026-09-05T15:29:59.999999999Z",
            "2026-09-05T15:30:00Z",
        ),
        (
            PeriodPreset::Last365Days,
            "2025-12-04T15:29:59.999999999Z",
            "2025-12-04T15:30:00Z",
        ),
    ] {
        let signals = vec![
            signal(1, "before", "repo", SignalType::Commit, before),
            signal(2, "start", "repo", SignalType::Commit, start),
            signal(3, "end", "repo", SignalType::Commit, "2026-12-04T15:30:00Z"),
        ];
        let query = ScoreQuery {
            period: Period::Preset {
                preset,
                as_of: instant("2026-12-04T15:30:00Z"),
            },
            ..ScoreQuery::default()
        };
        let names: Vec<_> = score(&signals, &[], &[], &query)
            .unwrap()
            .contributors
            .into_iter()
            .map(|r| r.user_login)
            .collect();
        assert_eq!(names, ["start"], "{preset:?}");
    }
}
