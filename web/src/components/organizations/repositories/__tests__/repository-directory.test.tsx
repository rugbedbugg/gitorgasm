import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';
import { unhandled } from '@/test/unhandled';

import { RepositoryDirectory } from '../repository-directory';

interface Params {
  q?: string;
  sort?: string;
  order?: string;
  visibility?: string;
  kind?: string;
  page: number;
  per_page: number;
}

function repository(name: string) {
  return {
    github_id: [...name].reduce((sum, char) => sum + char.charCodeAt(0), 1),
    name,
    full_name: `acme/${name}`,
    description: null,
    private: false,
    fork: false,
    archived: false,
    visibility: 'public',
    default_branch: 'main',
    language: 'Go',
    stargazers: 1,
    pushed_at: null,
    synced_at: '2026-12-01T00:00:00Z',
  };
}

function page(names: string[], number = 1, totalPages = names.length ? 1 : 0) {
  return {
    data: names.map(repository),
    page: { page: number, per_page: 25, total_items: names.length, total_pages: totalPages },
  };
}

// The next-page prefetch also hits the API, so assert on every request, not just the last one.
function sentParams(spy: { mock: { calls: unknown[][] } }) {
  return spy.mock.calls.map(([config]) => (config as { params?: unknown }).params);
}

type Handler = (params: Params, login: string) => unknown | Promise<unknown>;

function mockRepositories(handler: Handler) {
  return vi.spyOn(api, 'request').mockImplementation(async config => {
    const match = config.url?.match(/^\/v1\/organizations\/([^/]+)\/repositories$/);
    if (!match?.[1]) return unhandled(config);
    return { data: await handler(config.params as Params, decodeURIComponent(match[1])) };
  });
}

function directory(login: string) {
  return (
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <RepositoryDirectory login={login} status={undefined} />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
}

let client: QueryClient;
function setup(login = 'acme') {
  const view = render(directory(login));
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
  return { ...view, user, rerender: (next: string) => view.rerender(directory(next)) };
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('RepositoryDirectory search', () => {
  it('sends one committed search after typing pauses and keeps rows and focus', async () => {
    const pending = Promise.withResolvers<unknown>();
    const spy = mockRepositories(params => (params.q ? pending.promise : page(['alpha'])));
    const { user } = setup();
    await screen.findByText('alpha');

    const input = screen.getByRole('searchbox', { name: 'Search repositories' });
    await user.type(input, 'abcde');
    expect(input).toHaveValue('abcde');
    expect(spy).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('status', { name: 'Search progress' })).toHaveTextContent('Updating');

    await act(() => vi.advanceTimersByTimeAsync(200));
    expect(spy).toHaveBeenCalledTimes(1);
    await act(() => vi.advanceTimersByTimeAsync(150));
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
    expect(spy.mock.calls[1]?.[0].params).toMatchObject({ q: 'abcde' });
    expect(screen.getByText('alpha')).toBeInTheDocument();
    expect(input).toHaveFocus();

    await act(async () => pending.resolve(page(['abcdef'])));
    await screen.findByText('abcdef');
    expect(screen.queryByText('alpha')).not.toBeInTheDocument();
    expect(screen.getByRole('status', { name: 'Search progress' })).toBeEmptyDOMElement();
  });

  it('resets to page one with the committed search and disables paging while updating', async () => {
    const pending = Promise.withResolvers<unknown>();
    const spy = mockRepositories(params => {
      if (params.q) return pending.promise;
      return params.page === 2 ? page(['bravo'], 2, 3) : page(['alpha'], 1, 3);
    });
    const { user } = setup();
    await user.click(await screen.findByRole('button', { name: 'Next page' }));
    await act(() => vi.advanceTimersByTimeAsync(100));
    await screen.findByText('bravo');
    expect(spy.mock.calls.some(([config]) => (config.params as Params).page === 2)).toBe(true);

    const input = screen.getByRole('searchbox', { name: 'Search repositories' });
    await user.type(input, 'z');
    await act(() => vi.advanceTimersByTimeAsync(300));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual(expect.objectContaining({ q: 'z', page: 1 }))
    );
    // The previous page stays visible while the new search loads.
    expect(screen.getByText('bravo')).toBeInTheDocument();

    await act(async () => pending.resolve(page(['zulu'])));
    await screen.findByText('zulu');
  });

  it('describes the committed search when nothing matches', async () => {
    mockRepositories(params => (params.q ? page([]) : page(['alpha'])));
    const { user } = setup();
    await screen.findByText('alpha');
    await user.type(screen.getByRole('searchbox', { name: 'Search repositories' }), 'nope');
    expect(screen.queryByText('No repositories match')).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(300));
    await screen.findByRole('heading', { name: 'No repositories match' });
  });

  it('prefetches the next page and sends page params', async () => {
    const spy = mockRepositories(params => page(['alpha'], params.page, 3));
    setup();
    await screen.findByText('alpha');
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
    expect(spy.mock.calls[0]?.[0].params).toEqual({ page: 1, per_page: 25 });
    expect(spy.mock.calls[1]?.[0].params).toEqual({ page: 2, per_page: 25 });
    expect(screen.getByRole('navigation', { name: 'Pagination' })).toBeInTheDocument();
  });

  it('sorts by a column and resets to page one', async () => {
    const spy = mockRepositories(params => page(['alpha'], params.page, 3));
    const { user } = setup();
    await user.click(await screen.findByRole('button', { name: 'Next page' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual(expect.objectContaining({ page: 2 }))
    );
    await user.click(screen.getByRole('button', { name: 'Stars' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual({
        page: 1,
        per_page: 25,
        sort: 'stars',
        order: 'desc',
      })
    );
    expect(screen.getByRole('columnheader', { name: 'Stars' })).toHaveAttribute(
      'aria-sort',
      'descending'
    );
    expect(screen.getByRole('columnheader', { name: 'Repository' })).toHaveAttribute(
      'aria-sort',
      'none'
    );
    await user.click(screen.getByRole('button', { name: 'Stars' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual(
        expect.objectContaining({ sort: 'stars', order: 'asc' })
      )
    );
  });

  it('filters by visibility and type, sends them only when set, and resets the page', async () => {
    const spy = mockRepositories(params => page(['alpha'], params.page, 3));
    const { user } = setup();
    await user.click(await screen.findByRole('button', { name: 'Next page' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual(expect.objectContaining({ page: 2 }))
    );

    await user.click(screen.getByRole('combobox', { name: 'Visibility' }));
    await user.click(await screen.findByRole('option', { name: 'Private' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual({
        page: 1,
        per_page: 25,
        visibility: 'private',
      })
    );

    await user.click(screen.getByRole('combobox', { name: 'Type' }));
    await user.click(await screen.findByRole('option', { name: 'Forks' }));
    await waitFor(() =>
      expect(sentParams(spy)).toContainEqual({
        page: 1,
        per_page: 25,
        visibility: 'private',
        kind: 'fork',
      })
    );
  });

  it('shows repository rows with GitHub links and times', async () => {
    mockRepositories(() => page(['alpha']));
    setup();
    const link = await screen.findByRole('link', { name: 'Open acme/alpha on GitHub' });
    expect(link).toHaveAttribute('href', 'https://github.com/acme/alpha');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    expect(screen.getByRole('columnheader', { name: 'Last push' })).toBeInTheDocument();
    expect(screen.getByText('Not reported')).toBeInTheDocument();
    expect(document.querySelector('time')).toHaveAttribute('datetime', '2026-12-01T00:00:00.000Z');
  });

  it('names repositories without the owner and marks private, fork and archived ones', async () => {
    mockRepositories(() => ({
      ...page(['alpha', 'bravo']),
      data: [{ ...repository('alpha'), private: true, archived: true }, repository('bravo')],
    }));
    setup();
    const link = await screen.findByRole('link', { name: 'Open acme/alpha on GitHub' });
    expect(link).toHaveTextContent('alpha');
    expect(link).not.toHaveTextContent('acme/');
    expect(link).toHaveAttribute('title', 'acme/alpha');
    expect(screen.getAllByText('Private')).toHaveLength(1);
    expect(screen.getAllByText('Archived')).toHaveLength(1);
    expect(screen.queryByText('Fork')).not.toBeInTheDocument();
  });

  it('resets immediately and cancels the pending commit', async () => {
    const spy = mockRepositories(() => page(['alpha']));
    const { user } = setup();
    await screen.findByText('alpha');
    const input = screen.getByRole('searchbox', { name: 'Search repositories' });
    await user.type(input, 'abc');
    await user.click(screen.getByRole('button', { name: 'Clear search' }));
    expect(input).toHaveValue('');
    await act(() => vi.advanceTimersByTimeAsync(1_000));
    expect(spy).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('button', { name: 'Clear search' })).toBeNull();
  });

  it('cancels the pending commit on unmount', async () => {
    const spy = mockRepositories(() => page(['alpha']));
    const { user, unmount } = setup();
    await screen.findByText('alpha');
    await user.type(screen.getByRole('searchbox', { name: 'Search repositories' }), 'abc');
    unmount();
    await act(() => vi.advanceTimersByTimeAsync(1_000));
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('never shows another organization’s rows while loading a new one', async () => {
    const pending = Promise.withResolvers<unknown>();
    mockRepositories((_params, login) => (login === 'other' ? pending.promise : page(['alpha'])));
    const { rerender } = setup('acme');
    await screen.findByText('alpha');
    rerender('other');
    expect(screen.queryByText('alpha')).not.toBeInTheDocument();
    expect(screen.getByRole('status', { name: 'Loading' })).toBeInTheDocument();
    await act(async () => pending.resolve(page(['gamma'])));
    await screen.findByText('gamma');
  });

  it('hides rows and offers recovery when the query fails', async () => {
    mockRepositories(() => {
      throw new ApiError({ message: 'secret upstream text', status: 404 });
    });
    setup();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
    expect(screen.queryByText('secret upstream text')).not.toBeInTheDocument();
  });
});
