use serde::{Deserialize, Serialize};
use time::{Date, Duration, Time};

use super::instant::PeriodInstant;
use crate::ScoringError;

/// A UTC period anchored to an explicit instant.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum PeriodPreset {
    /// Since midnight UTC today.
    Today,
    /// Since Monday midnight UTC.
    ThisWeek,
    /// Since the first day of this UTC month.
    ThisMonth,
    /// The previous seven 24-hour days.
    Last7Days,
    /// The previous thirty 24-hour days.
    Last30Days,
    /// The previous ninety 24-hour days.
    Last90Days,
    /// The previous 365 24-hour days.
    Last365Days,
}

/// A time interval. Every bounded interval includes its start and excludes its end.
#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case", deny_unknown_fields)]
pub enum Period {
    /// Include all signals.
    #[default]
    All,
    /// Resolve a period in UTC using `as_of` as the exclusive end.
    Preset {
        /// Named period.
        preset: PeriodPreset,
        /// Exclusive end. Supplying it explicitly keeps results and cache keys stable.
        as_of: PeriodInstant,
    },
    /// An arbitrary UTC interval with an inclusive start and exclusive end.
    Custom {
        /// Inclusive start.
        start: PeriodInstant,
        /// Exclusive end.
        end: PeriodInstant,
    },
}

type TimeBounds = (PeriodInstant, PeriodInstant);

impl Period {
    pub(super) fn bounds(&self) -> Result<Option<TimeBounds>, ScoringError> {
        let (start, end) = match self {
            Self::All => return Ok(None),
            Self::Custom { start, end } => (*start, *end),
            Self::Preset { preset, as_of } => {
                let date = as_of.date();
                let start = match preset {
                    PeriodPreset::Last7Days => as_of.checked_sub_days(7),
                    PeriodPreset::Last30Days => as_of.checked_sub_days(30),
                    PeriodPreset::Last90Days => as_of.checked_sub_days(90),
                    PeriodPreset::Last365Days => as_of.checked_sub_days(365),
                    PeriodPreset::Today | PeriodPreset::ThisWeek | PeriodPreset::ThisMonth => {
                        let day = match preset {
                            PeriodPreset::Today => Some(date),
                            PeriodPreset::ThisWeek => {
                                date.checked_sub(Duration::days(i64::from(date.weekday().number_days_from_monday())))
                            }
                            PeriodPreset::ThisMonth => Date::from_calendar_date(date.year(), date.month(), 1).ok(),
                            PeriodPreset::Last7Days
                            | PeriodPreset::Last30Days
                            | PeriodPreset::Last90Days
                            | PeriodPreset::Last365Days => None,
                        };
                        day.and_then(|day| PeriodInstant::try_from(day.with_time(Time::MIDNIGHT).assume_utc()).ok())
                    }
                };
                (start.ok_or(ScoringError::InvalidPeriod)?, *as_of)
            }
        };
        if start >= end {
            return Err(ScoringError::InvalidPeriod);
        }
        Ok(Some((start, end)))
    }
}
