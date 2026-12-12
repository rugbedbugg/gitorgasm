//! Balanced event scoring shared by contributor, repository, and team views.

mod aggregation;
mod points;
mod teams;

pub(crate) use aggregation::{score_timestamps, scoreboards};
