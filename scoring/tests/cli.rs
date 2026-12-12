//! Checks the score process protocol and query validation.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

use std::io::Write;
use std::process::{Command, Stdio};

use serde_json::{Value, json};

fn invoke(input: &Value) -> std::process::Output {
    invoke_mode(input, None)
}

fn invoke_mode(input: &Value, mode: Option<&str>) -> std::process::Output {
    let mut command = Command::new(env!("CARGO_BIN_EXE_score"));
    if let Some(mode) = mode {
        command.arg(mode);
    }
    let mut child = command
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    serde_json::to_writer(child.stdin.as_mut().unwrap(), input).unwrap();
    child.stdin.take().unwrap().flush().unwrap();
    child.wait_with_output().unwrap()
}

fn event(kind: &str, at: &str) -> Value {
    json!({"userId": 42, "userLogin": "alice", "type": kind,
        "repo": "org/api", "eventTimestamp": at, "metadata": {"isBot": false}})
}

#[test]
fn accepts_full_envelope_and_emits_complete_json_scoreboards() {
    let input = json!({"organization":"1234",
        "signals":[event("commit", "2026-01-05T10:00:00Z"),event("review", "2026-01-06T10:00:00Z")],
        "teams":[
            {"teamSlug":"dev","teamName":"Development","repositoryNames":["org/api"]},
            {"teamSlug":"unassigned","teamName":"Unassigned","repositoryNames":[]},
            {"teamSlug":"empty","teamName":"Empty","repositoryNames":["org/api"]}
        ],
        "memberships":[
            {"userId":42,"teamSlug":"dev","teamName":"Development"},
            {"userId":42,"teamSlug":"dev","teamName":"Development"},
            {"userId":42,"teamSlug":"unassigned","teamName":"Unassigned"}
        ],
        "query":{"period":{"kind":"custom","start":"2026-01-05T00:00:00Z","end":"2026-01-06T00:00:00Z"},
            "filter":{"preset":"code","excludeBots":true,"users":[42],"repositories":["org/api"],"kinds":["commit"],"search":"ALICE"}}
    });
    let output = invoke(&input);
    assert!(output.status.success(), "{}", String::from_utf8_lossy(&output.stderr));
    let data: Value = serde_json::from_slice(&output.stdout).unwrap();
    assert_eq!(data["contributors"][0]["userId"], 42);
    assert_eq!(data["contributors"][0]["score"], 1.0);
    assert_eq!(data["contributors"][0]["counts"]["commits"], 1);
    assert_eq!(data["repositories"][0]["repoName"], "org/api");
    assert_eq!(data["teams"][0]["teamSlug"], "dev");
    assert_eq!(data["teams"][0]["score"], 1.0);
    assert_eq!(data["teams"][0]["memberCount"], 1);
    assert_eq!(data["teams"][1]["teamSlug"], "unassigned");
    assert_eq!(data["teams"][1]["memberCount"], 1);
    assert_eq!(data["teams"][1]["score"], 0.0);
    assert_eq!(data["teams"][2]["teamSlug"], "empty");
    assert_eq!(data["teams"][2]["memberCount"], 0);
    assert_eq!(data["teams"][2]["score"], 0.0);
}

#[test]
fn defaults_query_and_accepts_empty_memberships() {
    let output = invoke(
        &json!({"organization":"account", "signals":[event("pr_open", "2026-01-05T10:00:00Z")], "memberships":[], "query":{}}),
    );
    assert!(output.status.success(), "{}", String::from_utf8_lossy(&output.stderr));
    let data: Value = serde_json::from_slice(&output.stdout).unwrap();
    assert_eq!(data["contributors"][0]["score"], 4.0);
    assert_eq!(data["teams"], json!([]));
}

#[test]
fn definitions_emit_empty_teams_without_synthetic_contributors_or_members() {
    let output = invoke(&json!({
        "organization":"org",
        "signals":[],
        "teams":[
            {"teamSlug":"empty","teamName":"Empty","repositoryNames":["org/api"]},
            {"teamSlug":"unassigned","teamName":"Unassigned","repositoryNames":[]}
        ],
        "memberships":[],
        "query":{}
    }));
    assert!(output.status.success(), "{}", String::from_utf8_lossy(&output.stderr));
    let data: Value = serde_json::from_slice(&output.stdout).unwrap();
    assert_eq!(data["contributors"], json!([]));
    assert_eq!(data["repositories"], json!([]));
    assert_eq!(data["teams"].as_array().unwrap().len(), 2);
    for (index, slug) in ["empty", "unassigned"].iter().enumerate() {
        let row = &data["teams"][index];
        assert_eq!(row["teamSlug"], *slug);
        assert_eq!(row["score"], 0.0);
        assert_eq!(row["memberCount"], 0);
        assert_eq!(row["counts"]["commits"], 0);
    }
}

#[test]
fn invalid_period_event_and_schema_fail_without_success_json() {
    let base = json!({"organization":"org", "signals":[], "memberships":[],
        "query":{"period":{"kind":"preset","preset":"today"}}});
    let output = invoke(&base);
    assert_eq!(output.status.code(), Some(2));
    assert_eq!(String::from_utf8_lossy(&output.stdout), "");
    assert_ne!(String::from_utf8_lossy(&output.stderr), "");

    let output =
        invoke(&json!({"organization":"org", "signals":[event("commit", "invalid")], "memberships":[], "query":{}}));
    assert_eq!(output.status.code(), Some(2));
    assert_eq!(String::from_utf8_lossy(&output.stdout), "");

    let output = invoke(&json!({"organization":"", "signals":[], "memberships":[], "query":{}}));
    assert_eq!(output.status.code(), Some(2));
    assert_eq!(String::from_utf8_lossy(&output.stdout), "");
}

#[test]
fn validates_bare_query_without_scoring() {
    let output = invoke_mode(&json!({}), Some("--validate-query"));
    assert!(output.status.success(), "{}", String::from_utf8_lossy(&output.stderr));
    assert_eq!(String::from_utf8_lossy(&output.stdout), "");

    let output = invoke_mode(
        &json!({"period":{"kind":"custom",
        "start":"2026-01-05T00:00:00Z","end":"2026-01-05T00:00:00Z"}}),
        Some("--validate-query"),
    );
    assert_eq!(output.status.code(), Some(2));
    assert_eq!(String::from_utf8_lossy(&output.stdout), "");

    let output = invoke_mode(&json!({"filter":{"preset":"not_a_filter"}}), Some("--validate-query"));
    assert_eq!(output.status.code(), Some(2));
    assert_eq!(String::from_utf8_lossy(&output.stdout), "");
}

#[test]
fn overflowing_period_utc_conversion_is_an_input_error() {
    let output = invoke_mode(
        &json!({"period":{"kind":"preset", "preset":"last7_days",
            "as_of":"+999999-12-31T23:59:59-23:59"}}),
        Some("--validate-query"),
    );
    assert_eq!(output.status.code(), Some(2));
    assert_eq!(output.stdout, [] as [u8; 0]);
}

#[test]
fn rfc3339_event_forms_produce_identical_consumer_json() {
    let request = |at| {
        json!({"organization":"org", "signals":[event("commit", at)],
            "memberships":[{"userId":42,"teamSlug":"dev","teamName":"Development"}],
            "query":{"period":{"kind":"custom",
                "start":"2024-02-29T23:59:59.122999999Z",
                "end":"2024-03-01T00:00:00Z"}}})
    };
    let expected = invoke(&request("2024-02-29T23:59:59.123Z"));
    assert!(expected.status.success());
    for at in [
        "2024-02-29t23:59:59.123z",
        "2024-02-29 23:59:59.123Z",
        "2024-02-29T23:59:59.123-00:00",
        "2024-03-01T01:59:59.123+02:00",
        "2024-02-29T21:59:59.123-02:00",
        "2024-02-29T21:59:59.123−02:00",
        "2024-02-29T23:59:59.123000000987Z",
    ] {
        let output = invoke(&request(at));
        assert!(
            output.status.success(),
            "{at}: {}",
            String::from_utf8_lossy(&output.stderr)
        );
        assert_eq!(output.stdout, expected.stdout, "{at}");
    }
}

#[test]
fn invalid_event_dates_remain_classified_input_errors() {
    for at in [
        "2023-02-29T00:00:00Z",
        "2100-02-29T00:00:00Z",
        "2024-04-31T00:00:00Z",
        "2024-02-29T24:00:00Z",
        "2024-02-29T23:59:60Z",
        "2024-02-29T23:59:59",
        "2024-02-29X23:59:59Z",
        "2024-02-29T23:59:59+24:00",
        "2024-02-29T23:59:59+02:60",
        "2024-02-29T23:59:59+0200",
        "2024-02-29T23:59:59.Z",
        "2024-02-29T23:59:59Z trailing",
    ] {
        let output = invoke(&json!({"organization":"org",
            "signals":[event("commit", at)], "memberships":[], "query":{}}));
        assert_eq!(output.status.code(), Some(2), "{at}");
        assert!(output.stdout.is_empty(), "{at}");
    }
}

#[test]
fn fractional_custom_bounds_preserve_nanoseconds() {
    let output = invoke(&json!({"organization":"org", "memberships":[],
        "signals":[
            event("commit", "2024-02-29T23:59:59.123456788Z"),
            event("commit", "2024-03-01T01:59:59.123456789+02:00"),
            event("commit", "2024-02-29T23:59:59.123999999Z"),
            event("commit", "2024-02-29T23:59:59.124Z")
        ],
        "query":{"period":{"kind":"custom",
            "start":"2024-02-29T23:59:59.123456789Z",
            "end":"2024-03-01T01:59:59.124+02:00"}}}));
    assert!(output.status.success(), "{}", String::from_utf8_lossy(&output.stderr));
    let data: Value = serde_json::from_slice(&output.stdout).unwrap();
    assert_eq!(data["contributors"][0]["counts"]["commits"], 2);
    assert_eq!(data["contributors"][0]["score"], 2.0);
    assert_eq!(data["repositories"][0]["counts"]["commits"], 2);
}

#[test]
fn misspelled_input_keys_are_rejected() {
    let team = json!({"teamSlug":"dev","teamName":"Development","repositoryName":["org/api"]});
    let membership = json!({"userId":42,"teamSlug":"dev","teamName":"Development","role":"member"});
    let mut signal = event("commit", "2026-01-05T10:00:00Z");
    signal["userName"] = json!("alice");
    for (name, input) in [
        (
            "team",
            json!({"organization":"org","signals":[],"teams":[team],"memberships":[],"query":{}}),
        ),
        (
            "membership",
            json!({"organization":"org","signals":[],"memberships":[membership],"query":{}}),
        ),
        (
            "signal",
            json!({"organization":"org","signals":[signal],"memberships":[],"query":{}}),
        ),
    ] {
        let output = invoke(&input);
        assert_eq!(output.status.code(), Some(2), "{name}");
        assert!(output.stdout.is_empty(), "{name}");
        assert!(
            String::from_utf8_lossy(&output.stderr).contains("unknown field"),
            "{name}"
        );
    }
}
