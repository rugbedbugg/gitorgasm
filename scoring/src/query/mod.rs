//! Scoring options and organization query results.

use crate::ScoringError;
use crate::engine::{score_timestamps, scoreboards};
use crate::model::{Signal, TeamDefinition, TeamMembership};

mod filter;
mod instant;
mod period;
mod types;

pub use filter::{FilterPreset, SignalFilter};
pub use instant::PeriodInstant;
pub use period::{Period, PeriodPreset};
pub use types::{ScoreQuery, Scoreboards};

impl ScoreQuery {
    /// Validate time bounds and scoring rules without scoring any events.
    ///
    /// # Errors
    /// Returns an error for an invalid period or ruleset.
    ///
    /// # Examples
    ///
    /// ```
    /// use gitorgasm_scoring::{Period, PeriodInstant, ScoreQuery};
    ///
    /// let instant = |s: &str| s.parse::<PeriodInstant>().unwrap();
    /// let ok = ScoreQuery {
    ///     period: Period::Custom { start: instant("2026-01-01T00:00:00Z"), end: instant("2026-02-01T00:00:00Z") },
    ///     ..ScoreQuery::default()
    /// };
    /// assert!(ok.validate().is_ok());
    ///
    /// let backwards = ScoreQuery {
    ///     period: Period::Custom { start: instant("2026-02-01T00:00:00Z"), end: instant("2026-01-01T00:00:00Z") },
    ///     ..ScoreQuery::default()
    /// };
    /// assert!(backwards.validate().is_err());
    /// ```
    pub fn validate(&self) -> Result<(), ScoringError> {
        self.period.bounds()?;
        scoreboards(std::iter::empty(), &self.rules, &[], &[])?;
        Ok(())
    }
}

/// Score one organization's complete snapshot. Callers pass only that organization's signals,
/// team definitions and memberships; every view gets the same points for each selected event.
///
/// # Errors
/// Returns an error for an invalid period, timestamp or ruleset, or a total that is not finite.
///
/// # Examples
///
/// ```
/// use gitorgasm_scoring::{Metadata, ScoreQuery, Signal, SignalType, TeamDefinition, TeamMembership, score};
///
/// let commit = Signal {
///     user_id: 42,
///     user_login: "alice".into(),
///     kind: SignalType::Commit,
///     repo: "acme/api".into(),
///     event_timestamp: "2026-01-05T10:00:00Z".into(),
///     metadata: Metadata::default(),
/// };
/// let teams = [TeamDefinition {
///     team_slug: "docs".into(),
///     team_name: "Docs".into(),
///     // An empty list allows no repositories; None would allow all of them.
///     repository_names: Some(vec![]),
/// }];
/// let members =
///     [TeamMembership { user_id: 42, team_slug: "docs".into(), team_name: "Docs".into(), repository_names: None }];
///
/// let boards = score(&[commit], &teams, &members, &ScoreQuery::default())?;
/// assert_eq!(boards.contributors[0].user_login, "alice");
/// assert_eq!(boards.repositories[0].repo_name, "acme/api");
/// assert_eq!(boards.teams[0].member_count, 1);
/// assert_eq!(boards.teams[0].totals.counts.commits, 0);
/// # Ok::<(), gitorgasm_scoring::ScoringError>(())
/// ```
pub fn score(
    signals: &[Signal],
    teams: &[TeamDefinition],
    memberships: &[TeamMembership],
    query: &ScoreQuery,
) -> Result<Scoreboards, ScoringError> {
    let bounds = query.period.bounds()?;
    let filter = query.filter.compile();
    let selected = signals.iter().filter(|signal| filter.includes(signal));
    let Some((start, end)) = bounds else {
        return scoreboards(selected, &query.rules, teams, memberships);
    };

    let keys = start.key()..end.key();
    let mut timed = Vec::new();
    for signal in selected {
        let timestamp = signal.timestamp()?;
        let instant = PeriodInstant::try_from(timestamp)?;
        if keys.contains(&instant.key()) {
            timed.push((timestamp, signal));
        }
    }
    score_timestamps(timed, &query.rules, teams, memberships)
}
