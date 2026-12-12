import type { ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, renderHook, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { processing, settled, syncStatus } from '@/test/fixtures/sync';
import { unhandled } from '@/test/unhandled';

import { processingProgress } from '../processing';
import { processingMessage } from '../processing-message';
import { syncStatusSchema } from '../schemas';
import { SyncActivity } from '../sync-activity';
import { useSyncStatus } from '../use-sync-status';

const running = { state: 'running', retry_at: null } as const;
const retrying = { state: 'retrying', retry_at: '2026-12-03T10:30:00+05:30' } as const;

describe('processing contract', () => {
  it('accepts servers with and without processing and rejects unknown states', () => {
    const old = syncStatus();
    expect(syncStatusSchema.parse(old).processing).toBeUndefined();
    const next = { ...old, processing: processing({ scoring: running }) };
    expect(syncStatusSchema.parse(next).processing?.scoring.state).toBe('running');
    const bad = {
      ...old,
      processing: processing({ scoring: { state: 'stalled', retry_at: null } as never }),
    };
    expect(syncStatusSchema.safeParse(bad).success).toBe(false);
  });

  it('explains ingestion before scoring and ignores settled stages', () => {
    expect(processingProgress(undefined)).toBeNull();
    expect(processingProgress(syncStatus())).toBeNull();
    expect(
      processingProgress(
        syncStatus({
          processing: processing({
            ingestion: settled,
            scoring: { state: 'complete', retry_at: null },
          }),
        })
      )
    ).toBeNull();
    const both = processingProgress(
      syncStatus({ processing: processing({ ingestion: running, scoring: retrying }) })
    );
    expect(both).toMatchObject({ stage: 'ingestion', state: 'running', retryAt: null });
    const scoring = processingProgress(
      syncStatus({ processing: processing({ scoring: retrying }) })
    );
    expect(scoring).toMatchObject({
      stage: 'scoring',
      state: 'retrying',
      retryAt: '2026-12-03T05:00:00.000Z',
      terminal: false,
    });
  });

  it('keeps handled coverage bounded, ingestion-owned, and out of the live message', () => {
    const progress = processingProgress(
      syncStatus({
        processing: processing({
          ingestion: running,
          repositories: { completed: 45, total: 40 },
        }),
      })
    );
    expect(progress?.coverage).toEqual({ completed: 40, total: 40 });
    expect(processingMessage(progress!, { subject: 'scores', published: false }).text).not.toMatch(
      /\d+ of/
    );
    const scoringOnly = processingProgress(
      syncStatus({
        processing: processing({ scoring: running, repositories: { completed: 1, total: 4 } }),
      })
    );
    expect(scoringOnly?.coverage).toBeNull();
  });

  it('lets running work win over a historical failure and never treats retry time as completion', () => {
    const progress = processingProgress(
      syncStatus({ processing: processing({ ingestion: running }) })
    )!;
    const message = processingMessage(progress, {
      subject: 'scores',
      published: true,
      previousFailure: true,
    });
    expect(message).toEqual({
      text: 'Collecting activity from GitHub. The last try failed. Showing the last ready scores.',
    });
    const retry = processingProgress(
      syncStatus({ processing: processing({ ingestion: retrying }) })
    )!;
    const retryMessage = processingMessage(retry, { subject: 'activity', published: false });
    expect(retryMessage).toEqual({
      text: "Collecting activity hit a problem. We'll try again. No activity is ready yet.",
      at: '2026-12-03T05:00:00.000Z',
    });
    expect(retryMessage.text).not.toMatch(/complete|finish|estimate|UTC/i);
  });

  it('labels provisional scores as early results', () => {
    const progress = processingProgress(
      syncStatus({ processing: processing({ scoring: running }) })
    )!;
    expect(
      processingMessage(progress, { subject: 'scores', published: true, provisional: true }).text
    ).toBe(
      'Scoring is running. These are early results from the data collected so far. Final scores will replace them.'
    );
  });
});

describe('SyncActivity with processing', () => {
  it('shows one live announcement with running copy winning over ingestion_failed', () => {
    const status = syncStatus({
      scoring: { ...syncStatus().scoring, ingestion_failed: true },
      processing: processing({
        ingestion: running,
        repositories: { completed: 12, total: 40 },
      }),
    });
    render(<SyncActivity status={status} />);
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByRole('status')).toHaveTextContent(
      'Collecting activity from GitHub. The last try failed. Showing the last ready scores.'
    );
    expect(screen.getByText('12 of 40')).toBeInTheDocument();
    expect(screen.queryByText(/%/)).not.toBeInTheDocument();
  });

  it('shows the retry time as a local timestamp of the UTC instant', () => {
    const { container } = render(
      <SyncActivity status={syncStatus({ processing: processing({ ingestion: retrying }) })} />
    );
    expect(screen.getByRole('status')).toHaveTextContent('Next try');
    expect(container.querySelector('time')).toHaveAttribute('datetime', '2026-12-03T05:00:00.000Z');
  });

  it('keeps a quiet note when the server sends no processing', () => {
    render(
      <SyncActivity
        status={syncStatus({ scoring: { ...syncStatus().scoring, pending_work: true } })}
      />
    );
    expect(screen.getByText('Collecting activity or scoring is in progress.')).toBeInTheDocument();
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
  });
});

describe('sync polling', () => {
  let client: QueryClient;
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const respond = (...statuses: ReturnType<typeof syncStatus>[]) => {
    let call = 0;
    return vi.spyOn(api, 'request').mockImplementation(async config => {
      if (!config.url?.endsWith('/sync')) return unhandled(config);
      return { data: statuses[Math.min(call++, statuses.length - 1)] };
    });
  };
  const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    client = new QueryClient();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('polls running work and stops once only terminal failures remain', async () => {
    const request = respond(
      syncStatus({ processing: processing({ ingestion: running }) }),
      syncStatus({ processing: processing({ ingestion: running }) }),
      // The older flags still claim work; the failed stage is authoritative.
      syncStatus({
        scoring: { ...syncStatus().scoring, pending_work: true },
        processing: processing({ ingestion: { state: 'failed', retry_at: null } }),
      })
    );
    renderHook(() => useSyncStatus('acme'), { wrapper });
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    await tick(3_000);
    expect(request).toHaveBeenCalledTimes(2);
    await tick(3_000);
    expect(request).toHaveBeenCalledTimes(3);
    await tick(30_000);
    expect(request).toHaveBeenCalledTimes(3);
  });

  it('stops when work completes and keeps polling retries and old-server pending work', async () => {
    const done = syncStatus({
      processing: processing({ scoring: { state: 'complete', retry_at: null } }),
    });
    const request = respond(syncStatus({ processing: processing({ scoring: retrying }) }), done);
    renderHook(() => useSyncStatus('acme'), { wrapper });
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    await tick(3_000);
    expect(request).toHaveBeenCalledTimes(2);
    await tick(30_000);
    expect(request).toHaveBeenCalledTimes(2);

    client.clear();
    request.mockClear();
    respond(syncStatus({ scoring: { ...syncStatus().scoring, pending_work: true } }), syncStatus());
    renderHook(() => useSyncStatus('legacy'), { wrapper });
    await waitFor(() => expect(api.request).toHaveBeenCalledTimes(1));
    await tick(3_000);
    expect(api.request).toHaveBeenCalledTimes(2);
  });

  it('does not poll a hidden tab', async () => {
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    const request = respond(syncStatus({ processing: processing({ ingestion: running }) }));
    renderHook(() => useSyncStatus('acme'), { wrapper });
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    await tick(30_000);
    expect(request).toHaveBeenCalledTimes(1);
  });
});
