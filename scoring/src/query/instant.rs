use std::cmp::Ordering;
use std::fmt;
use std::str::FromStr;

use serde::{Deserialize, Deserializer, Serialize, Serializer, de};
use time::{Date, Duration, OffsetDateTime, UtcOffset};

use crate::ScoringError;

mod parse;
use self::parse::parse;

/// A UTC query boundary, including an explicitly supplied leap second.
///
/// Parse a timestamp with `str::parse`, or convert an ordinary `time::OffsetDateTime`
/// with `PeriodInstant::try_from`, which rejects unsupported years. Calendar operations are delegated to `time`.
///
/// # Examples
///
/// ```
/// use gitorgasm_scoring::PeriodInstant;
///
/// let start: PeriodInstant = "2024-02-29T00:00:00Z".parse()?;
/// let same: PeriodInstant = "2024-02-29T02:00:00+02:00".parse()?;
/// assert_eq!(start, same);
/// // A leap second is accepted only on a real leap-second boundary, and sorts after :59.
/// let leap: PeriodInstant = "2016-12-31T23:59:60Z".parse()?;
/// assert!(leap > "2016-12-31T23:59:59Z".parse()?);
/// // Dates that do not exist are rejected.
/// assert!("2023-02-29T00:00:00Z".parse::<PeriodInstant>().is_err());
/// # Ok::<(), gitorgasm_scoring::ScoringError>(())
/// ```
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PeriodInstant {
    instant: OffsetDateTime,
    leap_second: bool,
}

impl PeriodInstant {
    pub(super) fn date(self) -> Date {
        self.instant.date()
    }

    pub(super) fn checked_sub_days(self, days: i64) -> Option<Self> {
        // Subtracting a duration from an explicit leap second counts that extra second.
        let duration = Duration::days(days) - Duration::seconds(i64::from(self.leap_second));
        let instant = self.instant.checked_sub(duration)?;
        Self::try_from(instant).ok()
    }

    fn supported(instant: OffsetDateTime) -> bool {
        (-262_143..=262_142).contains(&instant.year())
    }

    pub(super) fn key(self) -> (i64, bool, u32) {
        (
            self.instant.unix_timestamp(),
            self.leap_second,
            self.instant.nanosecond(),
        )
    }
}

impl TryFrom<OffsetDateTime> for PeriodInstant {
    type Error = ScoringError;

    fn try_from(instant: OffsetDateTime) -> Result<Self, Self::Error> {
        let instant = instant
            .checked_to_offset(UtcOffset::UTC)
            .ok_or(ScoringError::InvalidPeriod)?;
        if !Self::supported(instant) {
            return Err(ScoringError::InvalidPeriod);
        }
        Ok(Self {
            instant,
            leap_second: false,
        })
    }
}

impl Ord for PeriodInstant {
    fn cmp(&self, other: &Self) -> Ordering {
        self.key().cmp(&other.key())
    }
}

impl PartialOrd for PeriodInstant {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

impl FromStr for PeriodInstant {
    type Err = ScoringError;

    fn from_str(input: &str) -> Result<Self, Self::Err> {
        parse(input).ok_or(ScoringError::InvalidPeriod)
    }
}

impl fmt::Display for PeriodInstant {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let (year, month, day) = self.instant.to_calendar_date();
        if year < 0 {
            write!(f, "-{:04}", year.unsigned_abs())?;
        } else if year > 9999 {
            write!(f, "+{year}")?;
        } else {
            write!(f, "{year:04}")?;
        }
        let (hour, minute, second) = self.instant.to_hms();
        let second = second + u8::from(self.leap_second);
        write!(f, "-{:02}-{day:02}T{hour:02}:{minute:02}:{second:02}", u8::from(month))?;
        let nanos = self.instant.nanosecond();
        if nanos != 0 {
            if nanos.is_multiple_of(1_000_000) {
                write!(f, ".{:03}", nanos / 1_000_000)?;
            } else if nanos.is_multiple_of(1_000) {
                write!(f, ".{:06}", nanos / 1_000)?;
            } else {
                write!(f, ".{nanos:09}")?;
            }
        }
        f.write_str("Z")
    }
}

impl Serialize for PeriodInstant {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.collect_str(self)
    }
}

impl<'de> Deserialize<'de> for PeriodInstant {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct Visitor;
        impl de::Visitor<'_> for Visitor {
            type Value = PeriodInstant;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("an RFC 3339 date and time string")
            }

            fn visit_str<E: de::Error>(self, value: &str) -> Result<Self::Value, E> {
                value.parse().map_err(E::custom)
            }
        }
        deserializer.deserialize_str(Visitor)
    }
}
