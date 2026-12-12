use std::io::{self, Read};

use gitorgasm_scoring::{ScoreQuery, Signal, TeamDefinition, TeamMembership};
use serde::Deserialize;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Request {
    pub(super) organization: String,
    pub(super) signals: Vec<Signal>,
    #[serde(default)]
    pub(super) teams: Vec<TeamDefinition>,
    pub(super) memberships: Vec<TeamMembership>,
    pub(super) query: ScoreQuery,
}

pub(super) enum Failure {
    Usage,
    Input(String),
    Internal(String),
}

/// Reader that fails with `FileTooLarge` once more than `remaining` bytes are read.
pub(super) struct Capped<R> {
    inner: R,
    cap: u64,
    remaining: u64,
}

impl<R> Capped<R> {
    pub(super) fn new(inner: R, cap: u64) -> Self {
        Self {
            inner,
            cap,
            remaining: cap,
        }
    }
}

impl<R: Read> Read for Capped<R> {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        // Allow one byte past the cap so an oversized input is detected rather than truncated.
        let allowed = usize::try_from(self.remaining.saturating_add(1)).unwrap_or(usize::MAX);
        let len = buf.len().min(allowed);
        let read = self.inner.read(&mut buf[..len])?;
        let read_u64 = u64::try_from(read).unwrap_or(u64::MAX);
        if read_u64 > self.remaining {
            self.remaining = 0;
            return Err(io::Error::new(
                io::ErrorKind::FileTooLarge,
                format!("input exceeds {} bytes", self.cap),
            ));
        }
        self.remaining -= read_u64;
        Ok(read)
    }
}

impl From<serde_path_to_error::Error<serde_json::Error>> for Failure {
    fn from(error: serde_path_to_error::Error<serde_json::Error>) -> Self {
        if error.inner().is_io() {
            Self::Internal(error.to_string())
        } else {
            Self::Input(error.to_string())
        }
    }
}

impl From<serde_json::Error> for Failure {
    fn from(error: serde_json::Error) -> Self {
        if error.is_io() {
            Self::Internal(error.to_string())
        } else {
            Self::Input(error.to_string())
        }
    }
}

impl From<gitorgasm_scoring::ScoringError> for Failure {
    fn from(error: gitorgasm_scoring::ScoringError) -> Self {
        Self::Input(error.to_string())
    }
}

impl From<io::Error> for Failure {
    fn from(error: io::Error) -> Self {
        Self::Internal(error.to_string())
    }
}

#[cfg(test)]
mod tests {
    use std::io::{ErrorKind, Read};

    use super::Capped;

    fn read_all(input: &[u8], cap: u64) -> std::io::Result<Vec<u8>> {
        let mut out = Vec::new();
        Capped::new(input, cap).read_to_end(&mut out)?;
        Ok(out)
    }

    #[test]
    fn input_of_exactly_the_cap_is_read_whole() {
        assert_eq!(read_all(b"abcd", 4).unwrap(), b"abcd");
        assert_eq!(read_all(b"", 0).unwrap(), b"");
    }

    #[test]
    fn one_byte_over_the_cap_is_an_error_naming_the_cap() {
        for (input, cap) in [(&b"abcde"[..], 4), (&b"a"[..], 0)] {
            let error = read_all(input, cap).unwrap_err();
            assert_eq!(error.kind(), ErrorKind::FileTooLarge);
            assert_eq!(error.to_string(), format!("input exceeds {cap} bytes"));
        }
    }

    #[test]
    fn oversized_json_is_an_internal_failure() {
        let result: Result<serde_json::Value, _> = super::super::read_json_capped(&b"[1,2,3]"[..], 4);
        assert!(matches!(result, Err(super::Failure::Internal(message)) if message.contains("input exceeds 4 bytes")));
    }
}
