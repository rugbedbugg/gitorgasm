import type { PeriodRange } from '@/components/common';

import type { Counts, Overview } from './types';

export const ZERO_COUNTS: Counts = {
  commit: 0,
  pr_open: 0,
  pr_merge: 0,
  pr_close_no_merge: 0,
  review: 0,
  review_comment: 0,
  comment: 0,
  issue_open: 0,
  issue_close: 0,
};

// An empty calendar window holds no activity. The organization-wide fields and the last recorded
// activity still come from the default read, so the empty state can point at the latest day.
export function emptyOverview(base: Overview, range: PeriodRange): Overview {
  return {
    ...base,
    from: range.from ?? null,
    to: range.to ?? null,
    active_contributors: 0,
    counts: ZERO_COUNTS,
    top_contributors: [],
  };
}
