import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';
import { daily } from '@/test/fixtures/scores';
import { checkpoint, processing, settled, syncStatus } from '@/test/fixtures/sync';

import type { SyncStatus } from '../../sync';
import { ScoresView } from '../scores-view';

// The search field keeps its own status region mounted; these tests are about the score notice.
const NOTICE = { name: (name: string) => name !== 'Search progress' };

vi.mock('../../authorization', () => ({ useOwnerAccess: () => ({ data: false, isError: false }) }));

const running = { state: 'running', retry_at: null } as const;
const pendingError = () =>
  new ApiError({ message: 'raw upstream', code: 'scores_pending', status: 503 });
const published = syncStatus().scoring;
const unpublished: SyncStatus['scoring'] = {
  ...published,
  generation: 0,
  scored_generation: 0,
  last_ingested_at: null,
  last_scored_at: null,
  data_as_of: null,
};

interface Script {
  scores: () => unknown;
  sync: () => unknown;
}

function serve(script: Script) {
  const calls = { scores: 0, sync: 0 };
  vi.spyOn(api, 'request').mockImplementation(async config => {
    if (config.url?.endsWith('/presets')) return { data: { data: [] } };
    const kind = config.url?.endsWith('/sync') ? 'sync' : 'scores';
    calls[kind]++;
    const value = script[kind]();
    if (value instanceof Error) throw value;
    return { data: value };
  });
  return calls;
}

function renderScores() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <ScoresView login="acme" />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
}

const COLD = 'Collecting activity from GitHub. No scores are ready yet.';

// The loading skeleton is also a status region, so wait for the processing one.
async function coldStatus() {
  await waitFor(() => expect(screen.getByRole('status', NOTICE)).toHaveTextContent(COLD));
  return screen.getByRole('status', NOTICE);
}

const tick = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }));
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('Scores with queue progress', () => {
  it('explains a cold wait with running ingestion, then shows the first published results', async () => {
    let step = 0;
    const calls = serve({
      sync: () => {
        step++;
        if (step === 1) {
          return syncStatus({
            scoring: unpublished,
            processing: processing({
              ingestion: running,
              repositories: { completed: 3, total: 10 },
            }),
          });
        }
        if (step === 2) {
          // A repository checkpoint only: no publication, so scores are not reloaded.
          return syncStatus({
            scoring: unpublished,
            processing: processing({
              ingestion: running,
              repositories: { completed: 6, total: 10 },
            }),
          });
        }
        return syncStatus({
          processing: processing({ ingestion: { state: 'complete', retry_at: null } }),
        });
      },
      scores: () => (step < 3 ? pendingError() : daily),
    });
    renderScores();

    await coldStatus();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.queryByText('raw upstream')).not.toBeInTheDocument();
    expect(screen.getAllByText(/\b3 of 10\b/).length).toBeGreaterThan(0);
    expect(
      screen.queryByText('Scores are not ready yet. Check again after the next update.')
    ).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Check progress again' })).toBeInTheDocument();
    // The first status only sets the baseline: an unpublished board is not loaded twice (WP-04).
    expect(calls.scores).toBe(1);

    const before = calls.scores;
    await tick(3_000);
    expect(screen.getAllByText(/\b6 of 10\b/).length).toBeGreaterThan(0);
    expect(calls.scores).toBe(before);

    await tick(3_000);
    expect(await screen.findByText('alice')).toBeInTheDocument();
    expect(screen.getByText('Up to date')).toBeInTheDocument();
    expect(screen.queryByRole('status', NOTICE)).not.toBeInTheDocument();
    expect(screen.queryByText(/\bof 10\b/)).not.toBeInTheDocument();
  });

  it('keeps prior results visible while retrying and shows the next try time', async () => {
    serve({
      scores: () => ({ ...daily, fresh: false, state: { ...daily.state, ingestion_failed: true } }),
      sync: () =>
        syncStatus({
          processing: processing({
            ingestion: { state: 'retrying', retry_at: '2026-12-03T10:30:00+05:30' },
          }),
        }),
    });
    renderScores();
    expect(await screen.findByText('alice')).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole('status', NOTICE)).toHaveLength(1));
    const status = screen.getByRole('status', NOTICE);
    expect(status).toHaveTextContent(
      "Collecting activity hit a problem. We'll try again. The last try failed. Showing the last ready scores."
    );
    expect(status).toHaveTextContent('Next try');
    expect(status.querySelector('time')).toHaveAttribute('datetime', '2026-12-03T05:00:00.000Z');
    expect(screen.queryByText(/The last update failed/)).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Check sync status' })).not.toBeInTheDocument();
  });

  it.each([1, 2])('only dates scores from the current generation (published %i)', async scored => {
    const scoring = { ...published, scored_generation: scored };
    const current = scored === scoring.generation;
    serve({
      scores: () => ({ ...daily, fresh: current, state: scoring }),
      sync: () =>
        syncStatus({
          scoring,
          processing: processing({ scoring: current ? settled : running }),
        }),
    });
    renderScores();
    expect(await screen.findByText('alice')).toBeInTheDocument();
    if (current) {
      const asOf = screen.getByText(/Data up to/);
      expect(asOf.querySelector('time')).toHaveAttribute('datetime', '2026-12-01T00:00:00.000Z');
    } else {
      expect(screen.queryByText(/Data up to/)).not.toBeInTheDocument();
      expect(screen.getByRole('status', NOTICE)).toHaveTextContent(
        'Showing the last ready scores.'
      );
    }
  });

  it('offers a status path for stopped work without hiding published results', async () => {
    const calls = serve({
      scores: () => daily,
      sync: () =>
        syncStatus({ processing: processing({ scoring: { state: 'failed', retry_at: null } }) }),
    });
    renderScores();
    expect(await screen.findByRole('link', { name: 'Check sync status' })).toHaveAttribute(
      'href',
      '/organizations/acme/repositories'
    );
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Scoring stopped after an error. Showing the last ready scores.'
    );
    expect(screen.getByText('alice')).toBeInTheDocument();
    const settledCalls = calls.sync;
    await tick(30_000);
    expect(calls.sync).toBe(settledCalls);
  });

  it('keeps the generic pending error when processing cannot explain it', async () => {
    serve({
      scores: pendingError,
      sync: () => syncStatus({ processing: processing({ ingestion: settled }) }),
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Scores are not ready yet. Check again after the next update.'
    );
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('keeps the generic pending error and retries both reads when the status read fails', async () => {
    const calls = serve({
      scores: pendingError,
      sync: () => new ApiError({ message: 'secret', status: 502 }),
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent('Scores are not ready yet.');
    await waitFor(() => expect(calls.sync).toBe(1));
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(calls.sync).toBe(2));
  });

  it('shows one long repository checkpoint without re-announcing it as the count grows', async () => {
    let step = 0;
    serve({
      scores: pendingError,
      sync: () =>
        syncStatus({
          scoring: unpublished,
          processing: processing({
            ingestion: running,
            active_repositories: [checkpoint({ events_collected: 35_214 + 1_000 * step++ })],
          }),
        }),
    });
    renderScores();

    const status = await coldStatus();
    const group = screen.getByRole('group', { name: 'Repositories being collected now' });
    expect(group).toHaveTextContent('acme/monolith');
    expect(group).toHaveTextContent('Commits');
    expect(group).toHaveTextContent('35,214');
    expect(group.querySelector('time')).toHaveAttribute('datetime', '2026-12-03T05:00:00.000Z');
    expect(status).not.toContainElement(group);

    await tick(3_000);
    await waitFor(() =>
      expect(
        screen.getByRole('group', { name: 'Repositories being collected now' })
      ).toHaveTextContent('36,214')
    );
    expect(screen.getByRole('status', NOTICE)).toHaveTextContent(COLD);
  });

  it('labels early results, keeps their rows and checkpoints, then lets final scores replace them', async () => {
    let final = false;
    serve({
      scores: () =>
        final ? { ...daily, provisional: false } : { ...daily, fresh: false, provisional: true },
      sync: () =>
        final
          ? syncStatus({
              scoring: { ...published, generation: 3, scored_generation: 3 },
              processing: processing({ ingestion: { state: 'complete', retry_at: null } }),
            })
          : syncStatus({
              processing: processing({
                ingestion: running,
                active_repositories: [checkpoint()],
              }),
            }),
    });
    renderScores();

    expect(await screen.findByText('alice')).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole('status', NOTICE)).toHaveLength(1));
    expect(screen.getByRole('status', NOTICE)).toHaveTextContent(
      'Collecting activity from GitHub. These are early results from the data collected so far. Final scores will replace them.'
    );
    expect(screen.getByText('Early results')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeDisabled();
    expect(screen.getByRole('status', NOTICE)).not.toHaveTextContent('Showing the last ready');
    expect(
      screen.getByRole('group', { name: 'Repositories being collected now' })
    ).toHaveTextContent('acme/monolith');

    final = true;
    await tick(3_000);
    await waitFor(() => expect(screen.getByText('Up to date')).toBeInTheDocument());
    expect(screen.getByText('alice')).toBeInTheDocument();
    expect(screen.queryByText('Early results')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled();
    expect(screen.queryByText(/early results/)).not.toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Repositories being collected now' })).toBeNull();
  });

  it('keeps access recovery for denied cold reads even while work is running', async () => {
    serve({
      scores: () => new ApiError({ message: 'raw', status: 403 }),
      sync: () => syncStatus({ processing: processing({ ingestion: running }) }),
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toBeInTheDocument();
    expect(screen.queryByText(/Collecting activity/)).not.toBeInTheDocument();
  });
});
