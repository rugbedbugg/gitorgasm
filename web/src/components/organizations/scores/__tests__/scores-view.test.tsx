import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';
import { boardFor, daily, teamBoard, totals } from '@/test/fixtures/scores';
import { unhandled } from '@/test/unhandled';

import { ScoresView } from '../scores-view';

vi.mock('../../authorization', () => ({ useOwnerAccess: () => ({ data: false, isError: false }) }));
vi.mock('../../sync/use-sync-status', () => ({
  useSyncStatus: () => ({ data: undefined }),
  syncKeys: { detail: (login: string) => ['organization-sync', login] },
}));
afterEach(() => vi.restoreAllMocks());

function renderScores(searchParams = '') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter hasMemory searchParams={searchParams}>
      <QueryClientProvider client={client}>
        <ScoresView login="acme" />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
  return client;
}

describe('ScoresView', () => {
  it('offers explicit retry when scores are unreachable', async () => {
    const retried = Promise.withResolvers<{ data: typeof daily }>();
    let scoreCalls = 0;
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      if (++scoreCalls === 1) throw new ApiError({ message: 'Bad gateway', status: 502 });
      return retried.promise;
    });
    renderScores();
    const retry = await screen.findByRole('button', { name: 'Try again' });
    await userEvent.setup().click(retry);
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
    retried.resolve({ data: daily });
    expect(await screen.findByRole('link', { name: 'alice' })).toBeInTheDocument();
  });

  it('keeps the score-specific copy when the organization has not been scored', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      throw new ApiError({ message: 'raw upstream', code: 'scores_pending', status: 503 });
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Scores are not ready yet. Check again after the next update.'
    );
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });

  it('classifies transport failures with the shared panel', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      throw new ApiError({
        message: 'secret gateway detail',
        code: 'ERR_BAD_RESPONSE',
        status: 503,
      });
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not load scores. The service may be temporarily unavailable. Try again in a moment.'
    );
    expect(screen.queryByText(/secret gateway detail/)).not.toBeInTheDocument();
  });

  it('offers access recovery when scores are denied', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      throw new ApiError({ message: 'raw', status: 404 });
    });
    renderScores();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
  });

  it('retries failed saved presets and never shows raw error text', async () => {
    let presetCalls = 0;
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) {
        if (++presetCalls === 1) throw new Error('database password leaked');
        return { data: { data: [] } };
      }
      if (config.url?.endsWith('/scores')) return { data: daily };
      return unhandled(config);
    });
    renderScores();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Saved views' }));
    const retry = await screen.findByRole('button', { name: 'Try loading views again' });
    expect(screen.getByRole('alert')).toHaveTextContent('Could not load saved views. Try again.');
    expect(screen.queryByText(/leaked/)).not.toBeInTheDocument();
    await user.click(retry);
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Try loading views again' })
      ).not.toBeInTheDocument()
    );
    expect(presetCalls).toBe(2);
  });

  it('shows validation guidance but not raw text from unknown calculation errors', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (config.url?.endsWith('/query')) throw new Error('socket hang up 10.0.0.7');
      if (config.url?.endsWith('/scores')) return { data: daily };
      return unhandled(config);
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'More filters' }));
    await user.type(screen.getByLabelText('Scoring rules (JSON)'), 'nope');
    expect(await screen.findByText('Scoring rules must be valid JSON.')).toBeInTheDocument();
    await user.clear(screen.getByLabelText('Scoring rules (JSON)'));
    await user.type(screen.getByLabelText('Repository'), 'acme/api');
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't calculate scores.");
    expect(screen.getByRole('button', { name: 'Try again' })).toBeEnabled();
    expect(screen.queryByText(/socket hang up/)).not.toBeInTheDocument();
  });

  it('exposes all boards, stable contributor links, details, and no nonowner mutations', async () => {
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      return { data: boardFor((config.params as { view?: string } | undefined)?.view) };
    });
    renderScores();
    expect(await screen.findByRole('link', { name: 'alice' })).toHaveAttribute(
      'href',
      '/organizations/acme/contributors/9'
    );
    expect(screen.getByRole('heading', { level: 1, name: 'Scores' })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Show details for alice' }));
    expect(screen.getByText('Penalties')).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: /^Teams/ }));
    expect(screen.getByText('Empty team')).toBeInTheDocument();
    expect(screen.getByText('0 members')).toBeInTheDocument();
    expect(screen.getByText('+12')).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: /^Repositories/ }));
    expect(screen.getByText('acme/api')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Saved views' }));
    expect(await screen.findByRole('button', { name: 'Export JSON' })).toBeEnabled();
    expect(screen.queryByRole('button', { name: 'Save current filters' })).not.toBeInTheDocument();
  });

  it('keeps the previous board while a custom query calculates, then reports its failure', async () => {
    const pending = Promise.withResolvers<never>();
    // A request React Query has already cancelled never awaits the rejection, so mark it handled.
    pending.promise.catch(() => undefined);
    const custom = { ...daily, data: [{ ...daily.data[0]!, userId: 6, userLogin: 'bob' }] };
    let calculations = 0;
    vi.spyOn(api, 'request').mockImplementation(config => {
      if (config.url?.endsWith('/presets')) return Promise.resolve({ data: { data: [] } });
      if (config.url?.endsWith('/query'))
        return ++calculations === 1 ? Promise.resolve({ data: custom }) : pending.promise;
      if (config.url?.endsWith('/scores')) return Promise.resolve({ data: daily });
      return unhandled(config);
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'More filters' }));
    await user.type(screen.getByLabelText('Repository'), 'acme/a');
    await screen.findByRole('link', { name: 'bob' });
    await user.type(screen.getByLabelText('Repository'), 'p');
    await waitFor(() =>
      expect(screen.getByRole('form', { name: 'Score filters' })).toHaveAttribute(
        'aria-busy',
        'true'
      )
    );
    expect(screen.getByRole('link', { name: 'bob' })).toBeInTheDocument();
    pending.reject(new ApiError({ message: 'pending', code: 'scores_pending', status: 503 }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/not ready yet/);
  });

  it('blocks export until the edited filters are on the board', async () => {
    const calculation = Promise.withResolvers<{ data: typeof daily }>();
    vi.spyOn(api, 'request').mockImplementation(config => {
      if (config.url?.endsWith('/presets')) return Promise.resolve({ data: { data: [] } });
      if (config.url?.endsWith('/query')) return calculation.promise;
      if (config.url?.endsWith('/scores')) return Promise.resolve({ data: daily });
      return unhandled(config);
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const exportButton = screen.getByRole('button', { name: 'Export CSV' });
    expect(exportButton).toBeEnabled();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'More filters' }));
    await user.type(screen.getByLabelText('Repository'), 'acme/frontend');
    // Before the pause applies the edit, export would send the old filters.
    expect(exportButton).toBeDisabled();
    // While the edit calculates, the board still shows the old filters.
    await waitFor(() =>
      expect(screen.getByRole('form', { name: 'Score filters' })).toHaveAttribute(
        'aria-busy',
        'true'
      )
    );
    expect(exportButton).toBeDisabled();
    calculation.resolve({ data: daily });
    await waitFor(() => expect(exportButton).toBeEnabled());
  });

  it('uses the applied query and selected board for server CSV and surfaces its error', async () => {
    const spy = vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (config.url?.endsWith('/export'))
        throw new ApiError({ message: 'busy', code: 'scores_busy', status: 503 });
      // A filtered board is calculated by POST /scores/query and answers in the board's shape.
      if (!/\/scores(\/query)?$/.test(config.url ?? '')) return unhandled(config);
      return { data: boardFor((config.params as { view?: string } | undefined)?.view) };
    });
    renderScores();
    await screen.findByRole('link', { name: 'alice' });
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'More filters' }));
    await user.type(screen.getByLabelText('Repository'), 'acme/frontend');
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({ url: expect.stringMatching(/\/query$/) })
      )
    );
    await user.click(screen.getByRole('tab', { name: /^Teams/ }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled());
    await user.click(screen.getByRole('button', { name: 'Export CSV' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(/Scoring is busy/);
    expect(spy).toHaveBeenCalledWith(
      expect.objectContaining({
        method: 'POST',
        url: '/v1/organizations/acme/scores/export',
        params: { view: 'teams' },
        data: expect.objectContaining({
          filter: expect.objectContaining({ repositories: ['acme/frontend'] }),
        }),
        responseType: 'blob',
      })
    );
  });

  it('restores a long preset from the URL and calculates it', async () => {
    const spy = vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!/\/scores(\/query)?$/.test(config.url ?? '')) return unhandled(config);
      return { data: daily };
    });
    renderScores('?period=last90_days');
    expect(await screen.findByLabelText('Period')).toHaveTextContent('Last 90 days');
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({
          method: 'POST',
          url: '/v1/organizations/acme/scores/query',
          data: expect.objectContaining({
            period: { kind: 'preset', preset: 'last90_days' },
          }),
        })
      )
    );
  });

  it('explains an idle teams board and counts one member in the singular', async () => {
    const noCounts = Object.fromEntries(Object.keys(totals.counts).map(key => [key, 0]));
    const idle = {
      ...teamBoard,
      data: [
        {
          ...totals,
          score: 0,
          counts: noCounts,
          teamSlug: 'solo',
          teamName: 'Solo team',
          memberCount: 1,
        },
      ],
    };
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      const view = (config.params as { view?: string } | undefined)?.view;
      return { data: view === 'teams' ? idle : boardFor(view) };
    });
    renderScores('?view=teams');
    expect(await screen.findByText('1 member')).toBeInTheDocument();
    expect(
      screen.getByText(
        /^The teams shown recorded no activity between .+\. They are listed with zero scores\.$/
      )
    ).toBeInTheDocument();
  });

  it('does not call a team idle when its events earned no points', async () => {
    const unscored = {
      ...teamBoard,
      data: [{ ...totals, score: 0, teamSlug: 'solo', teamName: 'Solo team', memberCount: 1 }],
    };
    vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url?.endsWith('/presets')) return { data: { data: [] } };
      if (!config.url?.endsWith('/scores')) return unhandled(config);
      const view = (config.params as { view?: string } | undefined)?.view;
      return { data: view === 'teams' ? unscored : boardFor(view) };
    });
    renderScores('?view=teams');
    expect(await screen.findByText('1 member')).toBeInTheDocument();
    expect(screen.queryByText(/recorded no activity/)).not.toBeInTheDocument();
  });
});
