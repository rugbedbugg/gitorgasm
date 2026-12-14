import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ApiError } from '@/api';
import { mockApi, pageOf, selectOption } from '@/test/helpers/people-test-helpers';

import { AuditPanel } from '../audit-panel';

const entry = {
  id: 4,
  occurred_at: '2026-11-03T10:00:00Z',
  actor_user_id: 7,
  actor_login: null,
  actor_github_id: null,
  action: 'organization.administration_requested',
  target: 'administration_operation:receipt',
  metadata: { kind: 'team_create', target_count: 1 },
  request_id: 'request-4',
};

function renderAudit(search = '') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter searchParams={search} hasMemory>
      <QueryClientProvider client={client}>
        <AuditPanel login="acme" />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
  return userEvent.setup();
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('owner audit history', () => {
  it('sends page params, pages on request, and explicitly retries a failed page', async () => {
    let secondAttempts = 0;
    const api = mockApi({
      'GET /audit': ({ params }) => {
        if (params.page !== 2) {
          return {
            data: [entry],
            page: { page: 1, per_page: 25, total_items: 26, total_pages: 2 },
          };
        }
        secondAttempts += 1;
        if (secondAttempts === 1) throw new ApiError({ message: 'raw', status: 502 });
        return {
          data: [{ ...entry, id: 3, action: 'organization.administration_confirmed' }],
          page: { page: 2, per_page: 25, total_items: 26, total_pages: 2 },
        };
      },
    });
    const user = renderAudit();
    expect(await screen.findByText('Administration requested')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Next page' }));
    await screen.findByRole('alert');
    expect(secondAttempts).toBe(1);
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('Administration confirmed')).toBeInTheDocument();
    expect(api.to('GET', '/audit').map(call => call.params)).toEqual([
      { page: 1, per_page: 25 },
      { page: 2, per_page: 25 },
      { page: 2, per_page: 25 },
    ]);
  });

  it('filters by action and sorts by occurrence time from page one', async () => {
    const api = mockApi({
      'GET /audit': ({ params }) => ({
        data: [entry],
        page: { page: Number(params.page ?? 1), per_page: 25, total_items: 60, total_pages: 3 },
      }),
    });
    const user = renderAudit('?page=2');
    await screen.findByText('Administration requested');
    expect(api.to('GET', '/audit')[0]?.params).toEqual({ page: 2, per_page: 25 });

    await selectOption(user, 'Action', 'Administration planned');
    await waitFor(() =>
      expect(api.to('GET', '/audit').at(-1)?.params).toEqual({
        page: 1,
        per_page: 25,
        action: 'organization.administration_planned',
      })
    );

    expect(screen.getByRole('columnheader', { name: 'Occurred' })).toHaveAttribute(
      'aria-sort',
      'descending'
    );
    await user.click(screen.getByRole('button', { name: 'Occurred' }));
    await waitFor(() =>
      expect(api.to('GET', '/audit').at(-1)?.params).toEqual({
        page: 1,
        per_page: 25,
        action: 'organization.administration_planned',
        order: 'asc',
      })
    );
  });

  it('names actors, events and targets in words', async () => {
    mockApi({
      'GET /audit': () => ({
        data: [
          {
            ...entry,
            actor_user_id: 2,
            actor_login: 'alice',
            actor_github_id: 101,
            action: 'installation.sync_requested',
            target: 'installation:10',
          },
          { ...entry, id: 5, actor_user_id: 3 },
        ],
        ...pageOf(2),
      }),
    });
    renderAudit();
    expect(await screen.findByRole('link', { name: /alice/ })).toHaveAttribute(
      'href',
      'https://github.com/alice'
    );
    expect(screen.getByText('Sync requested')).toBeInTheDocument();
    expect(screen.getByText('Installation 10')).toBeInTheDocument();
    expect(screen.getByText('User #3')).toBeInTheDocument();
    expect(screen.getByText('Request receipt')).toBeInTheDocument();
    expect(screen.queryByText('installation.sync_requested')).not.toBeInTheDocument();
  });

  it('omits the details block when an event recorded no metadata', async () => {
    mockApi({
      'GET /audit': () => ({
        data: [
          { ...entry, metadata: {} },
          { ...entry, id: 5 },
        ],
        ...pageOf(2),
      }),
    });
    const user = renderAudit();
    const buttons = await screen.findAllByRole('button', { name: /Show details for/ });
    await user.click(buttons[0]);
    expect(await screen.findByText('request-4')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Copy event details' })).not.toBeInTheDocument();
    expect(screen.queryByText('{}')).not.toBeInTheDocument();
    await user.click(buttons[1]);
    expect(await screen.findByRole('button', { name: 'Copy event details' })).toBeInTheDocument();
  });

  it('shows a distinct empty audit history', async () => {
    mockApi({ 'GET /audit': () => ({ data: [], ...pageOf(0) }) });
    renderAudit();
    expect(await screen.findByRole('heading', { name: 'No audit events' })).toBeInTheDocument();
    expect(screen.getByText('Actions on this organization appear here.')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('reports access loss without inferring that the viewer is not an Owner', async () => {
    mockApi({
      'GET /audit': () => {
        throw new ApiError({ message: 'raw', status: 403 });
      },
    });
    renderAudit();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.queryByText(/not an Owner/i)).not.toBeInTheDocument();
    expect(screen.queryByText('No audit events')).not.toBeInTheDocument();
  });

  it('rejects malformed audit responses before rendering entries', async () => {
    mockApi({
      'GET /audit': () => ({ data: [{ ...entry, actor_user_id: 'owner' }], ...pageOf(1) }),
    });
    renderAudit();
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load audit history.');
    expect(screen.queryByText('Administration requested')).not.toBeInTheDocument();
  });
});
