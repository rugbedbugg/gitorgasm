import { screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';
import { renderWithProviders } from '@/test/render';

import { DashboardButton } from '../dashboard-button';

const user = { github_id: 1, login: 'octo', name: null, avatar_url: null };

function serve(signedIn: boolean) {
  return vi.spyOn(api, 'request').mockImplementation(async config => {
    if (config.url !== '/v1/me') return { data: { data: [] } };
    if (!signedIn)
      throw new ApiError({ message: 'unauthorized', code: 'unauthorized', status: 401 });
    return { data: user };
  });
}

afterEach(() => vi.restoreAllMocks());

describe('DashboardButton', () => {
  it('links a signed-in visitor to the dashboard without loading their organizations', async () => {
    const spy = serve(true);
    const { client } = renderWithProviders(<DashboardButton />);
    await waitFor(() =>
      expect(client.getQueryCache().find({ queryKey: ['session'] })?.state.status).toBe('success')
    );
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(screen.getByRole('link', { name: 'Open dashboard' })).toBeInTheDocument();
    expect(spy.mock.calls.map(([config]) => config.url)).toEqual(['/v1/me']);
  });

  it('offers sign-in to a signed-out visitor', async () => {
    serve(false);
    renderWithProviders(<DashboardButton />);
    expect(await screen.findByRole('button', { name: 'Open dashboard' })).toBeInTheDocument();
  });
});
