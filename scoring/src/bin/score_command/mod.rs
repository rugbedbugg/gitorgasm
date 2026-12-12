use std::io::{self, BufReader, Read, Write};
use std::process::ExitCode;

use gitorgasm_scoring::{ScoreQuery, score};
use serde::de::DeserializeOwned;

mod protocol;

use protocol::{Capped, Failure, Request};

/// Largest accepted stdin request.
const MAX_INPUT_BYTES: u64 = 512 << 20;

fn read_json<T: DeserializeOwned>(input: impl Read) -> Result<T, Failure> {
    read_json_capped(input, MAX_INPUT_BYTES)
}

fn read_json_capped<T: DeserializeOwned>(input: impl Read, cap: u64) -> Result<T, Failure> {
    let mut de = serde_json::Deserializer::from_reader(BufReader::new(Capped::new(input, cap)));
    let value = serde_path_to_error::deserialize(&mut de)?;
    de.end()?;
    Ok(value)
}

fn write(scores: &impl serde::Serialize) -> io::Result<()> {
    let mut stdout = io::BufWriter::new(io::stdout().lock());
    serde_json::to_writer(&mut stdout, scores)?;
    writeln!(stdout)?;
    stdout.flush()
}

fn execute() -> Result<(), Failure> {
    let mut args = std::env::args_os().skip(1);
    match (args.next(), args.next()) {
        (Some(flag), None) if flag == "--validate-query" => {
            let query: ScoreQuery = read_json(io::stdin().lock())?;
            query.validate()?;
            return Ok(());
        }
        (None, None) => {}
        _ => return Err(Failure::Usage),
    }
    let request: Request = read_json(io::stdin().lock())?;
    if request.organization.trim().is_empty() {
        return Err(Failure::Input("organization name must not be empty".into()));
    }
    let scores = score(&request.signals, &request.teams, &request.memberships, &request.query)?;
    match write(&scores) {
        Err(error) if error.kind() != io::ErrorKind::BrokenPipe => Err(error.into()),
        _ => Ok(()),
    }
}

pub(super) fn run() -> ExitCode {
    match execute() {
        Ok(()) => ExitCode::SUCCESS,
        Err(Failure::Usage) => {
            let _ = writeln!(io::stderr(), "score: usage: score [--validate-query]");
            ExitCode::from(2)
        }
        Err(Failure::Input(message)) => {
            let _ = writeln!(io::stderr(), "score: invalid input: {message}");
            ExitCode::from(2)
        }
        Err(Failure::Internal(message)) => {
            let _ = writeln!(io::stderr(), "score: {message}");
            ExitCode::FAILURE
        }
    }
}
