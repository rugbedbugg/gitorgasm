import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { daily } from '@/test/fixtures/scores';

import { ScoresView } from '../scores-view';

vi.mock('../../authorization', () => ({ useOwnerAccess: () => ({ data: false, isError: false }) }));
vi.mock('../../sync/use-sync-status', () => ({
  useSyncStatus: () => ({ data: undefined }),
  syncKeys: { detail: (login: string) => ['organization-sync', login] },
}));
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// The next-page prefetch also hits the API, so assert on every request, not just the last one.
function sentParams(spy: { mock: { calls: unknown[][] } }) {
  return spy.mock.calls.map(([config]) => (config as { params?: unknown }).params);
}

function serve(board: unknown = daily) {
  return vi.spyOn(api, 'request').mockImplementation(async config => {
    if (config.url?.endsWith('/presets')) return { data: { data: [] } };
    const page = (config.params as { page?: number } | undefined)?.page ?? 1;
    const base = board as typeof daily;
    return { data: { ...base, page: { ...base.page, page } } };
  });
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

const calls = (spy: ReturnType<typeof serve>, suffix: string) =>
  spy.mock.calls.filter(([config]) => config.url?.endsWith(suffix));

describe('Scores board', () => {
  it('auto-applies period-style fields after a pause and reads the custom board by POST', async () => {
    const spy = serve();
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    expect(calls(spy, '/query')).toHaveLength(0);
    await userEvent.setup().click(screen.getByRole('button', { name: 'Code' }));
    await waitFor(() => expect(calls(spy, '/query')).toHaveLength(1));
    expect(calls(spy, '/query')[0]![0]).toMatchObject({
      method: 'POST',
      params: { view: 'contributors', page: 1, per_page: 25 },
      data: { filter: { preset: 'code' } },
    });
    expect(screen.queryByText(/Filters changed/)).not.toBeInTheDocument();
  });

  it('applies text filters on their own once typing pauses, in one request', async () => {
    const spy = serve();
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'More filters' }));
    await user.type(screen.getByLabelText('Repository'), 'acme/api');
    await waitFor(() => expect(calls(spy, '/query')).toHaveLength(1));
    expect(calls(spy, '/query')[0]![0]).toMatchObject({
      data: { filter: expect.objectContaining({ repositories: ['acme/api'] }) },
    });
  });

  it('pages through the board with the page and per_page params', async () => {
    const spy = serve({
      ...daily,
      page: { page: 1, per_page: 25, total_items: 60, total_pages: 3 },
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    await userEvent.setup().click(screen.getByRole('button', { name: 'Next page' }));
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({ params: expect.objectContaining({ page: 2, per_page: 25 }) })
      )
    );
  });

  it('debounces the table search into the q param and resets to page 1', async () => {
    const spy = serve();
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    await userEvent.setup().type(screen.getByLabelText('Find in table'), 'ali');
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({ params: expect.objectContaining({ q: 'ali', page: 1 }) })
      )
    );
    expect(spy.mock.calls.some(([c]) => (c.params as { q?: string } | undefined)?.q === 'a')).toBe(
      false
    );
  });

  it('sorts by a column, starts numeric columns descending, and resets to page one', async () => {
    const spy = serve({
      ...daily,
      page: { page: 1, per_page: 25, total_items: 60, total_pages: 3 },
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Commits' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual(
        expect.objectContaining({
          sort: 'commits',
          order: 'desc',
          page: 1,
        })
      )
    );
    expect(screen.getByRole('columnheader', { name: 'Commits' })).toHaveAttribute(
      'aria-sort',
      'descending'
    );
    await user.click(screen.getByRole('button', { name: 'Commits' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual(
        expect.objectContaining({ sort: 'commits', order: 'asc' })
      )
    );
    expect(screen.getByRole('columnheader', { name: 'Reviews' })).toHaveAttribute(
      'aria-sort',
      'none'
    );
  });

  it('omits the pager when there are no pages', async () => {
    serve({
      ...daily,
      data: [],
      page: { page: 1, per_page: 25, total_items: 0, total_pages: 0 },
      totals: { contributors: 0, repositories: 0, teams: 0 },
    });
    renderScores();
    await screen.findByText(/^No activity between /);
    expect(screen.queryByRole('navigation', { name: 'Pagination' })).toBeNull();
  });

  it('shows tab counts from the totals', async () => {
    serve({ ...daily, totals: { contributors: 1234, repositories: 5, teams: 0 } });
    renderScores();
    expect(await screen.findByRole('tab', { name: /^Contributors\s*1,234$/ })).toBeInTheDocument();
  });

  it('explains an empty period and offers the last 12 months', async () => {
    serve({ ...daily, data: [], totals: { contributors: 0, repositories: 0, teams: 0 } });
    renderScores();
    expect(await screen.findByText(/^No activity between /)).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { name: 'No contributor activity for these filters' })
    ).toBeInTheDocument();
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
    );
    const spy = vi.spyOn(api, 'request');
    await userEvent.setup().click(screen.getByRole('button', { name: 'Show last 12 months' }));
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({
          method: 'POST',
          data: {
            period: expect.objectContaining({ kind: 'custom' }),
            filter: expect.anything(),
          },
        })
      )
    );
  });

  it('says nothing has been recorded when the period is all time', async () => {
    serve({ ...daily, data: [], period: { start: null, end: null } });
    renderScores();
    expect(await screen.findByText('No activity recorded yet.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Show last 12 months' })).not.toBeInTheDocument();
  });
});
