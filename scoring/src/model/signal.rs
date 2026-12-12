//! Contribution events and their scoring metadata.

use std::borrow::Cow;

use serde::{Deserialize, Serialize};
use time::format_description::well_known::Rfc3339;
use time::{OffsetDateTime, UtcOffset};

use crate::ScoringError;

/// Kind of contribution event.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum SignalType {
    /// Commit on the default branch.
    Commit,
    /// Pull request opened.
    PrOpen,
    /// Pull request merged.
    PrMerge,
    /// Pull request closed without merge.
    PrCloseNoMerge,
    /// Issue opened.
    IssueOpen,
    /// Issue closed, credited to the actor who closed it.
    IssueClose,
    /// Pull request review.
    Review,
    /// Inline review comment.
    ReviewComment,
    /// Pull request conversation comment.
    Comment,
    /// Explicit spam marker.
    Spam,
}

impl SignalType {
    /// Every signal type in declaration order, so `ALL[t.index()] == t`.
    pub(crate) const ALL: [Self; 10] = [
        Self::Commit,
        Self::PrOpen,
        Self::PrMerge,
        Self::PrCloseNoMerge,
        Self::IssueOpen,
        Self::IssueClose,
        Self::Review,
        Self::ReviewComment,
        Self::Comment,
        Self::Spam,
    ];

    /// Number of signal types. Per-type counters are arrays of this length.
    pub(crate) const COUNT: usize = Self::ALL.len();

    pub(crate) fn index(self) -> usize {
        self as usize
    }
}

// A variant added without updating ALL fails the build instead of indexing past a counter array.
const _: () = {
    let mut i = 0;
    while i < SignalType::COUNT {
        assert!(
            SignalType::ALL[i] as usize == i,
            "SignalType::ALL is out of declaration order"
        );
        i += 1;
    }
    // No wildcard: a new variant stops compiling here until it is added to ALL.
    match SignalType::Commit {
        SignalType::Commit
        | SignalType::PrOpen
        | SignalType::PrMerge
        | SignalType::PrCloseNoMerge
        | SignalType::IssueOpen
        | SignalType::IssueClose
        | SignalType::Review
        | SignalType::ReviewComment
        | SignalType::Comment
        | SignalType::Spam => {}
    }
};

/// Signal metadata that scoring reads. Absent flags count as `false`.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Metadata {
    /// Author is a bot.
    pub is_bot: Option<bool>,
    /// Review of the reviewer's own pull request.
    pub is_self_review: Option<bool>,
    /// Pull request merged by its author.
    pub is_self_merge: Option<bool>,
    /// Commit belongs to a merged pull request.
    #[serde(rename = "isInMergedPR")]
    pub is_in_merged_pr: Option<bool>,
    /// Pull request closes an issue.
    pub has_linked_issue: Option<bool>,
    /// Closed issue is referenced by a pull request.
    #[serde(rename = "hasLinkedPR")]
    pub has_linked_pr: Option<bool>,
    /// Review state such as `approved`. Absent means `commented`.
    pub state: Option<String>,
    /// Lines added (commits only).
    pub additions: Option<i64>,
    /// Lines deleted (commits only).
    pub deletions: Option<i64>,
}

/// One contribution event attributed to a user.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Signal {
    /// GitHub user id.
    pub user_id: i64,
    /// GitHub login at ingest time.
    pub user_login: String,
    /// Event kind.
    #[serde(rename = "type")]
    pub kind: SignalType,
    /// Repository name.
    pub repo: String,
    /// RFC 3339 event timestamp. Calendar quotas use UTC days and ISO weeks.
    pub event_timestamp: String,
    /// Scoring flags.
    #[serde(default)]
    pub metadata: Metadata,
}

impl Signal {
    pub(crate) fn timestamp(&self) -> Result<OffsetDateTime, ScoringError> {
        let bytes = self.event_timestamp.as_bytes();
        // The parser permits other separators and clamps leap seconds; events must not.
        if !matches!(bytes.get(10), Some(b'T' | b't' | b' ')) || bytes.get(17..19) == Some(b"60") {
            return Err(ScoringError::InvalidTimestamp(self.event_timestamp.clone()));
        }
        let timestamp = match self.event_timestamp.find('−') {
            Some(index) if index >= 19 => Cow::Owned(self.event_timestamp.replacen('−', "-", 1)),
            _ => Cow::Borrowed(self.event_timestamp.as_str()),
        };
        OffsetDateTime::parse(&timestamp, &Rfc3339)
            .map(|time| time.to_offset(UtcOffset::UTC))
            .map_err(|_| ScoringError::InvalidTimestamp(self.event_timestamp.clone()))
    }
}
