//! Filter and period behavior of the scoring entry point.
#![allow(
    clippy::unwrap_used,
    clippy::expect_used,
    clippy::panic,
    reason = "test helpers fail by panicking"
)]

#[path = "query/filters.rs"]
mod filters;
#[path = "query/periods.rs"]
mod periods;

mod common;
