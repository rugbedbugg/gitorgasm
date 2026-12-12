use std::error::Error;
use std::time::{Duration, Instant};

use gitorgasm_scoring::{ScoreQuery, score};

mod workload;

use workload::EVENTS;

pub(super) fn run() -> Result<(), Box<dyn Error>> {
    let mut args = std::env::args_os().skip(1);
    let limit = match (args.next(), args.next(), args.next()) {
        (None, None, None) => 60,
        (Some(flag), Some(seconds), None) if flag == "--limit-seconds" => seconds
            .to_str()
            .ok_or("--limit-seconds must be a number")?
            .parse::<u64>()?,
        _ => return Err("usage: score-bench [--limit-seconds 60]".into()),
    };
    if limit == 0 {
        return Err("--limit-seconds must be positive".into());
    }
    let signals = workload::signals();
    let started = Instant::now();
    let scores = score(&signals, &[], &[], &ScoreQuery::default())?;
    let elapsed = started.elapsed();
    println!(
        "events={EVENTS} contributors={} repositories={} teams={} elapsed_seconds={:.3}",
        scores.contributors.len(),
        scores.repositories.len(),
        scores.teams.len(),
        elapsed.as_secs_f64()
    );
    if elapsed > Duration::from_secs(limit) {
        return Err(format!("scoring exceeded {limit}s limit: {elapsed:?}").into());
    }
    Ok(())
}
