//! Pure, organization-scoped contributor, repository, and team scoring.

mod engine;
mod error;
mod model;
mod query;

pub use error::ScoringError;
pub use model::{
    BasePointRule, ContributionCounts, ContributorScore, DailyQuota, DiminishingReturns, Metadata, MultiplierKind,
    MultiplierRule, RepositoryScore, ReviewStateWeight, Ruleset, ScoreBreakdown, Signal, SignalType, TeamDefinition,
    TeamMembership, TeamScore, Totals, ZeroPointCondition, ZeroPointKind,
};
pub use query::{FilterPreset, Period, PeriodInstant, PeriodPreset, ScoreQuery, Scoreboards, SignalFilter, score};
