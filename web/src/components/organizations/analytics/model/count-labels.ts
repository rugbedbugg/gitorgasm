import type { Counts } from '../data';

// One set of names for each activity kind, so the private chart and the public overview agree.
export const COUNT_LABELS: Record<keyof Counts, string> = {
  commit: 'Commits',
  pr_open: 'PRs opened',
  pr_merge: 'PRs merged',
  pr_close_no_merge: 'PRs closed',
  review: 'Reviews',
  review_comment: 'Review comments',
  comment: 'Comments',
  issue_open: 'Issues opened',
  issue_close: 'Issues closed',
};
