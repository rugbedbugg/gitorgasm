import type { ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { NuqsTestingAdapter, type OnUrlUpdateFunction } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { syncStatus } from '@/test/fixtures/sync';

import type { Overview } from '../data';
import { usePeriodFallback } from '../use-period-fallback';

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

const quiet: Overview = {
  state: {
    ...syncStatus().scoring,
    data_as_of: '2026-12-01T00:00:00Z',
    fresh: true,
    pending: false,
  },
  from: '2026-11-01T00:00:00Z',
  to: '2026-12-01T00:00:00Z',
  repository_count: 1,
  member_count: 1,
  team_count: 0,
  active_contributors: 0,
  counts: zero,
  top_contributors: [],
  last_activity_at: '2026-10-20T00:00:00Z',
};

function run(overview: Overview, search = '') {
  const onUrlUpdate = vi.fn<OnUrlUpdateFunction>();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <NuqsTestingAdapter searchParams={search} onUrlUpdate={onUrlUpdate}>
      {children}
    </NuqsTestingAdapter>
  );
  renderHook(() => usePeriodFallback(overview), { wrapper });
  return onUrlUpdate;
}

// Runs every pending timer and effect, so a URL update that was coming has landed by the assertion.
async function settle() {
  await act(() => vi.advanceTimersByTimeAsync(1000));
}

afterEach(() => {
  vi.useRealTimers();
});

describe('usePeriodFallback', () => {
  it('widens an empty default period to the smallest one with the last activity', async () => {
    const onUrlUpdate = run(quiet);
    await waitFor(() => expect(onUrlUpdate).toHaveBeenCalled());
    expect(onUrlUpdate.mock.calls[0][0].searchParams.get('period')).toBe('90d');
  });

  it('lands its update within the settle window', async () => {
    vi.useFakeTimers();
    const onUrlUpdate = run(quiet);
    await settle();
    expect(onUrlUpdate).toHaveBeenCalledTimes(1);
  });

  it('leaves a period someone picked alone', async () => {
    vi.useFakeTimers();
    const onUrlUpdate = run(quiet, '?period=7d');
    await settle();
    expect(onUrlUpdate).not.toHaveBeenCalled();
  });

  it('keeps the default when it has activity or nothing was ever recorded', async () => {
    vi.useFakeTimers();
    const busy = run({ ...quiet, counts: { ...zero, commit: 3 } });
    const never = run({ ...quiet, last_activity_at: null });
    await settle();
    expect(busy).not.toHaveBeenCalled();
    expect(never).not.toHaveBeenCalled();
  });
});
