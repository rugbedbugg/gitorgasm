import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { ActivityBreakdown } from '../activity-breakdown';

const zero = {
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

describe('ActivityBreakdown', () => {
  it('lists every activity type with its count and share', () => {
    render(<ActivityBreakdown counts={{ ...zero, commit: 3, review: 1 }} />);
    const table = screen.getByRole('table', { name: 'Contributions by type' });
    const commits = within(table).getByRole('row', { name: /Commits/ });
    expect(commits).toHaveTextContent('75.0%');
    expect(within(table).getAllByRole('row')).toHaveLength(Object.keys(zero).length + 1);
  });

  it('shows a dash for shares when nothing was recorded', () => {
    render(<ActivityBreakdown counts={zero} />);
    expect(screen.getAllByText('—')).toHaveLength(Object.keys(zero).length);
  });
});
