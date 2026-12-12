//! Compares the whole `score` output for each fixture in `tests/fixtures` byte for byte.
//!
//! Each `<name>.input.json` has a `<name>.expected.json` holding the exact stdout. After an
//! intended output change, run with `UPDATE_FIXTURES=1` and review the diff.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

use std::fs;
use std::path::Path;
use std::process::{Command, Stdio};

#[test]
fn score_output_matches_fixtures_exactly() {
    let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures");
    let update = std::env::var_os("UPDATE_FIXTURES").is_some();
    let mut checked = 0;
    for entry in fs::read_dir(&dir).unwrap() {
        let path = entry.unwrap().path();
        let Some(name) = path
            .file_name()
            .and_then(|n| n.to_str())
            .and_then(|n| n.strip_suffix(".input.json"))
        else {
            continue;
        };
        let output = Command::new(env!("CARGO_BIN_EXE_score"))
            .stdin(Stdio::from(fs::File::open(&path).unwrap()))
            .output()
            .unwrap();
        assert!(
            output.status.success(),
            "{name}: {}",
            String::from_utf8_lossy(&output.stderr)
        );
        let expected_path = dir.join(format!("{name}.expected.json"));
        if update {
            fs::write(&expected_path, &output.stdout).unwrap();
        } else {
            let expected = fs::read(&expected_path).unwrap();
            assert!(
                output.stdout == expected,
                "{name}: output differs from {}\n{}",
                expected_path.display(),
                String::from_utf8_lossy(&output.stdout)
            );
        }
        checked += 1;
    }
    assert!(checked >= 2, "expected at least two fixtures in {}", dir.display());
}
