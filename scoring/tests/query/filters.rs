use gitorgasm_scoring::{
    ContributorScore, FilterPreset, ScoreQuery, ScoringError, Signal, SignalFilter, SignalType, TeamMembership, score,
};

use crate::common::{assert_score, signal};

#[test]
fn filters_search_and_rules_compose_before_scoring() {
    let at = "2026-01-06T10:00:00Z";
    let mut bot = signal(3, "build-bot", "api", SignalType::Commit, at);
    bot.metadata.is_bot = Some(true);
    let signals = vec![
        signal(1, "Alice", "api", SignalType::Commit, at),
        signal(1, "Alice", "api", SignalType::Review, "2026-01-06T11:00:00Z"),
        signal(2, "bob", "web", SignalType::Commit, at),
        bot,
    ];
    let mut query = ScoreQuery {
        filter: SignalFilter {
            preset: FilterPreset::Code,
            users: vec![1, 2, 3],
            repositories: vec!["api".into()],
            kinds: vec![SignalType::Commit],
            exclude_bots: true,
            search: Some("ALIce".into()),
        },
        ..ScoreQuery::default()
    };
    let rows = &score(&signals, &[], &[], &query).unwrap().contributors;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].user_login, "Alice");
    assert_score(rows[0].totals.score, 1.0);
    query
        .rules
        .base_points
        .iter_mut()
        .find(|r| r.kind == SignalType::Commit)
        .unwrap()
        .points = 8.0;
    assert_score(
        score(&signals, &[], &[], &query).unwrap().contributors[0].totals.score,
        8.0,
    );
    query.filter.search = Some("API".into());
    assert_eq!(
        score(&signals, &[], &[], &query).unwrap().contributors[0].user_login,
        "Alice"
    );
    query.filter.preset = FilterPreset::Reviews;
    assert_eq!(
        score(&signals, &[], &[], &query).unwrap().contributors,
        [] as [ContributorScore; 0]
    );
}

#[test]
fn team_scores_use_filtered_signals_but_retain_membership_rows() {
    let at = "2026-01-06T10:00:00Z";
    let member = |user_id, team_slug: &str| TeamMembership {
        user_id,
        team_slug: team_slug.into(),
        team_name: team_slug.into(),
        repository_names: None,
    };
    let signals = vec![
        signal(1, "alice", "api", SignalType::Commit, at),
        signal(2, "bob", "web", SignalType::Commit, at),
    ];
    let memberships = vec![member(1, "shared"), member(2, "shared"), member(2, "web-only")];
    let mut query = ScoreQuery::default();
    query.filter.repositories.push("api".into());
    let teams = &score(&signals, &[], &memberships, &query).unwrap().teams;
    assert_score(
        teams
            .iter()
            .find(|team| team.team_slug == "shared")
            .unwrap()
            .totals
            .score,
        1.0,
    );
    assert_score(
        teams
            .iter()
            .find(|team| team.team_slug == "web-only")
            .unwrap()
            .totals
            .score,
        0.0,
    );
    assert_eq!(
        teams
            .iter()
            .find(|team| team.team_slug == "shared")
            .unwrap()
            .member_count,
        2
    );
}

#[test]
fn query_json_uses_explicit_periods_and_defaults() {
    let default: ScoreQuery = serde_json::from_str("{}").unwrap();
    assert_eq!(default, ScoreQuery::default());
    let query: ScoreQuery = serde_json::from_str(
        r#"{
        "period": {"kind": "preset", "preset": "last30_days", "as_of": "2026-01-31T00:00:00Z"},
        "filter": {"preset": "issues", "excludeBots": true, "kinds": ["issue_open"]}
    }"#,
    )
    .unwrap();
    assert_eq!(query.filter.preset, FilterPreset::Issues);
    assert!(query.filter.exclude_bots);
    assert_eq!(query.filter.kinds, vec![SignalType::IssueOpen]);
    assert_eq!(
        serde_json::from_value::<ScoreQuery>(serde_json::to_value(query.clone()).unwrap()).unwrap(),
        query
    );
    assert!(serde_json::from_str::<ScoreQuery>(r#"{"period":{"kind":"preset","preset":"today"}}"#).is_err());
    assert!(serde_json::from_str::<ScoreQuery>(r#"{"filter":{"exclude_bots":true}}"#).is_err());
}

fn filter_signals(with_bot: bool) -> Vec<Signal> {
    let at = "2026-01-06T10:00:00Z";
    let mut signals = vec![
        signal(1, "Alice", "api", SignalType::Commit, at),
        signal(1, "Alice", "api", SignalType::Review, "2026-01-06T11:00:00Z"),
        signal(2, "bob", "web", SignalType::Commit, at),
        signal(4, "carol", "Api", SignalType::Commit, at),
    ];
    if with_bot {
        let mut bot = signal(3, "build-bot", "api", SignalType::Commit, at);
        bot.metadata.is_bot = Some(true);
        signals.push(bot);
    }
    signals
}

#[test]
fn duplicate_filter_entries_leave_scoreboards_unchanged() {
    let signals = filter_signals(true);
    let mut duplicated = ScoreQuery {
        filter: SignalFilter {
            users: vec![1, 2, 1],
            repositories: vec!["api".into(), "web".into(), "api".into()],
            kinds: vec![SignalType::Commit, SignalType::Commit, SignalType::Review],
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };
    let mut deduped = duplicated.clone();
    deduped.filter.users = vec![1, 2];
    deduped.filter.repositories = vec!["api".into(), "web".into()];
    deduped.filter.kinds = vec![SignalType::Commit, SignalType::Review];

    let deduped_rows = score(&signals, &[], &[], &deduped).unwrap();
    let duplicated_rows = score(&signals, &[], &[], &duplicated).unwrap();
    assert_eq!(deduped_rows, duplicated_rows);

    duplicated.filter.users.push(9);
    let extra_user_rows = score(&signals, &[], &[], &duplicated).unwrap();
    assert_eq!(deduped_rows, extra_user_rows);
}

#[test]
fn empty_filter_fields_accept_every_signal() {
    let signals = filter_signals(true);
    let all_kinds = vec![SignalType::Commit, SignalType::Review];
    let explicit = ScoreQuery {
        filter: SignalFilter {
            users: vec![1, 2, 3, 4],
            repositories: vec!["api".into(), "web".into(), "Api".into()],
            kinds: all_kinds,
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let default_rows = score(&signals, &[], &[], &ScoreQuery::default()).unwrap();
    let explicit_rows = score(&signals, &[], &[], &explicit).unwrap();
    assert_eq!(default_rows, explicit_rows);
}

#[test]
fn repository_filter_is_case_sensitive() {
    let signals = filter_signals(true);
    let with_repo = |repo: &str| ScoreQuery {
        filter: SignalFilter {
            repositories: vec![repo.into()],
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let lowercase = score(&signals, &[], &[], &with_repo("api")).unwrap();
    let uppercase = score(&signals, &[], &[], &with_repo("Api")).unwrap();
    let missing = score(&signals, &[], &[], &with_repo("API")).unwrap();

    assert_eq!(
        lowercase
            .repositories
            .iter()
            .map(|row| row.repo_name.as_str())
            .collect::<Vec<_>>(),
        ["api"]
    );
    assert_eq!(
        uppercase
            .repositories
            .iter()
            .map(|row| row.repo_name.as_str())
            .collect::<Vec<_>>(),
        ["Api"]
    );
    assert_eq!(missing.repositories, []);
    assert_eq!(missing.contributors, []);
    let uppercase_only_signals = vec![signal(4, "carol", "Api", SignalType::Commit, "2026-01-06T10:00:00Z")];
    let uppercase_expected = score(&uppercase_only_signals, &[], &[], &ScoreQuery::default()).unwrap();
    assert_eq!(uppercase_expected, uppercase);
}

#[test]
fn bot_exclusion_matches_catalog_without_bots() {
    let with_bot = filter_signals(true);
    let without_bot = filter_signals(false);
    let excluding = ScoreQuery {
        filter: SignalFilter {
            exclude_bots: true,
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let excluded = score(&with_bot, &[], &[], &excluding).unwrap();
    let catalog_without_bots = score(&without_bot, &[], &[], &ScoreQuery::default()).unwrap();
    assert_eq!(catalog_without_bots, excluded);
    assert!(!excluded.contributors.iter().any(|row| row.user_login == "build-bot"));
    assert!(
        catalog_without_bots
            .contributors
            .iter()
            .all(|row| row.user_login != "build-bot")
    );
    let catalog_with_bots = score(&with_bot, &[], &[], &ScoreQuery::default()).unwrap();
    assert!(
        catalog_with_bots
            .contributors
            .iter()
            .any(|row| row.user_login == "build-bot")
    );
}

#[test]
fn search_trims_whitespace_and_ignores_ascii_case() {
    let signals = filter_signals(true);
    let with_search = |search: &str| ScoreQuery {
        filter: SignalFilter {
            search: Some(search.into()),
            ..SignalFilter::default()
        },
        ..ScoreQuery::default()
    };

    let plain = score(&signals, &[], &[], &with_search("api")).unwrap();
    let padded = score(&signals, &[], &[], &with_search("  api  ")).unwrap();
    assert_eq!(plain, padded);

    let lowercase = score(&signals, &[], &[], &with_search("alice")).unwrap();
    let uppercase = score(&signals, &[], &[], &with_search("  ALICE  ")).unwrap();
    assert_eq!(lowercase, uppercase);

    let default_rows = score(&signals, &[], &[], &ScoreQuery::default()).unwrap();
    let blank = score(&signals, &[], &[], &with_search(" \t ")).unwrap();
    assert_eq!(default_rows, blank);

    let matched = score(&signals, &[], &[], &with_search("  api  ")).unwrap();
    assert!(matched.contributors.iter().all(|row| row.user_login != "bob"));
}

#[test]
fn signals_removed_by_the_filter_are_never_parsed() {
    let signals = [signal(1, "alice", "api", SignalType::Commit, "invalid")];
    let mut query = ScoreQuery::default();
    assert_eq!(
        score(&signals, &[], &[], &query),
        Err(ScoringError::InvalidTimestamp("invalid".into()))
    );
    query.filter.repositories.push("other".into());
    assert_eq!(
        score(&signals, &[], &[], &query).unwrap().contributors,
        [] as [ContributorScore; 0]
    );
}
