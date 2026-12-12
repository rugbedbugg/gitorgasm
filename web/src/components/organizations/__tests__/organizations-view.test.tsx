import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';
import { organization, setup, user } from '@/test/helpers/organizations-test-helpers';
import { unhandled } from '@/test/unhandled';

afterEach(() => vi.restoreAllMocks());

function serve(organizations: readonly object[] = [organization]) {
  return vi.spyOn(api, 'request').mockImplementation(async config => {
    if (config.url === '/v1/me') return { data: user };
    if (config.url === '/v1/organizations') return { data: { data: organizations } };
    return unhandled(config);
  });
}

describe('organization authorization', () => {
  it('offers sign-in without fetching organizations for a signed-out visitor', async () => {
    const request = vi
      .spyOn(api, 'request')
      .mockRejectedValue(new ApiError({ message: 'Unauthorized', status: 401 }));
    setup();
    const dialog = await screen.findByRole('dialog', { name: 'Sign in to Gitorgasm' });
    expect(within(dialog).getByRole('link', { name: 'Sign in with GitHub' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login?return_to=%2Forganizations'
    );
    await userEvent.setup().click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(screen.getByRole('heading', { name: 'Sign in to get started' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Sign in with GitHub' })).toBeInTheDocument();
    expect(request).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('link', { name: 'Install GitHub App' })).not.toBeInTheDocument();
  });

  it('keeps API failures distinct from being signed out and allows retry', async () => {
    vi.spyOn(api, 'request').mockRejectedValueOnce(
      new ApiError({ message: 'Unavailable', status: 503 })
    );
    setup();
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't check your session");
    expect(screen.queryByRole('link', { name: 'Sign in with GitHub' })).not.toBeInTheDocument();
    serve();
    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('link', { name: 'acme' })).toBeInTheDocument();
  });

  it('hides cached organizations when the session expires during a list refresh', async () => {
    const request = serve();
    const client = setup();
    await screen.findByRole('link', { name: 'acme' });
    request.mockRejectedValue(new ApiError({ message: 'Unauthorized', status: 401 }));
    await act(() =>
      client.refetchQueries({ predicate: query => query.queryKey[0] === 'organizations' })
    );
    expect(await screen.findByRole('link', { name: 'Sign in with GitHub' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'acme' })).not.toBeInTheDocument();
  });

  it('reports an unreachable service on the session check and recovers on an explicit retry', async () => {
    const retried = Promise.withResolvers<{ data: typeof user }>();
    vi.spyOn(api, 'request')
      .mockRejectedValueOnce(
        new ApiError({
          message: 'Request failed with status code 500',
          status: 500,
          code: 'ERR_BAD_RESPONSE',
        })
      )
      .mockReturnValueOnce(retried.promise)
      .mockImplementation(async config => ({
        data: config.url === '/v1/me' ? user : { data: [organization] },
      }));
    setup();
    expect(await screen.findByRole('alert')).toHaveTextContent(/temporarily unavailable/);
    expect(screen.queryByRole('link', { name: 'Sign in with GitHub' })).not.toBeInTheDocument();
    expect(screen.queryByText(/status code/i)).not.toBeInTheDocument();

    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }));
    // A refetch of a query that never had data returns to pending, so the alert and button leave.
    expect(await screen.findByRole('status', { name: 'Loading' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Sign in with GitHub' })).not.toBeInTheDocument();

    retried.resolve({ data: user });
    expect(await screen.findByRole('link', { name: 'acme' })).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('reports an unreachable organization list and recovers on Try again', async () => {
    const request = vi.spyOn(api, 'request').mockImplementation(async config => {
      if (config.url === '/v1/me') return { data: user };
      throw new ApiError({ message: 'Network Error', code: 'ERR_NETWORK' });
    });
    setup();
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load your organizations");
    expect(alert).toHaveTextContent(/temporarily unavailable/);
    expect(screen.queryByRole('link', { name: 'Sign in with GitHub' })).not.toBeInTheDocument();

    request.mockImplementation(async config => ({
      data: config.url === '/v1/me' ? user : { data: [organization] },
    }));
    await userEvent.setup().click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('link', { name: 'acme' })).toBeInTheDocument();
  });
});

describe('organization grid', () => {
  it('links each organization to its overview and shows its sync state', async () => {
    serve([
      organization,
      {
        login: 'beta',
        github_id: 12,
        avatar_url: null,
        repository_count: 1,
        suspended: true,
        last_synced_at: null,
      },
      {
        login: 'gamma',
        github_id: 13,
        avatar_url: null,
        repository_count: 1200,
        suspended: false,
        last_synced_at: '2026-12-04T09:00:00Z',
      },
    ]);
    setup();
    expect(await screen.findByRole('link', { name: 'acme' })).toHaveAttribute(
      'href',
      '/organizations/acme'
    );
    const cards = screen.getAllByRole('listitem');
    expect(cards[0]).toHaveTextContent('2 repositories');
    expect(cards[0]).toHaveTextContent('First sync pending');
    expect(cards[1]).toHaveTextContent('1 repository');
    expect(cards[1]).toHaveTextContent('Suspended');
    expect(cards[2]).toHaveTextContent('1,200 repositories');
    expect(cards[2]).toHaveTextContent('Synced');
    expect(cards[2].querySelector('time')).toHaveAttribute('datetime', '2026-12-04T09:00:00.000Z');
    const add = screen.getByRole('link', { name: /^Add organization\s*\(opens in a new tab\)$/ });
    expect(add).toHaveAttribute('href', '/api/v1/auth/install');
    expect(add).toHaveAttribute('target', '_blank');
    expect(add).toHaveAttribute('rel', 'noopener noreferrer');
  });

  it('offers the GitHub App install when no organization is connected', async () => {
    serve([]);
    setup();
    expect(
      await screen.findByRole('heading', { name: 'No organizations yet' })
    ).toBeInTheDocument();
    const install = screen.getByRole('link', {
      name: /^Install GitHub App\s*\(opens in a new tab\)$/,
    });
    expect(install).toHaveAttribute('href', '/api/v1/auth/install');
    expect(install).toHaveAttribute('target', '_blank');
  });
});
