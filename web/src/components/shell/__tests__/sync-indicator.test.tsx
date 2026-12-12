import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import { renderToString } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import { api } from '@/api';
import { syncStatusQueryOptions } from '@/components/organizations/sync';
import { TooltipProvider } from '@/components/ui';
import { syncStatus } from '@/test/fixtures/sync';

import { SyncIndicator } from '../sync-indicator';

// The layout seeds sync status above the shell, so the pill is part of the server HTML and does not
// pop in after hydration.
describe('SyncIndicator', () => {
  it('renders the seeded status on the server', () => {
    const client = new QueryClient();
    client.setQueryData(syncStatusQueryOptions('acme').queryKey, syncStatus());
    const html = renderToString(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <SyncIndicator login="acme" />
        </TooltipProvider>
      </QueryClientProvider>
    );
    expect(html).toContain('Up to date');
  });

  it('announces a sync that fails while the page is open', async () => {
    // Keep the mounted query from replacing the seeded data with a live request.
    vi.spyOn(api, 'request').mockReturnValue(new Promise(() => {}));
    const client = new QueryClient();
    const key = syncStatusQueryOptions('acme').queryKey;
    client.setQueryData(key, syncStatus({ state: 'running', succeeded_at: null }));
    render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <SyncIndicator login="acme" />
        </TooltipProvider>
      </QueryClientProvider>
    );
    const status = screen.getByRole('status');
    expect(status).toBeEmptyDOMElement();

    act(() => client.setQueryData(key, syncStatus({ state: 'failed' })));
    await waitFor(() => expect(status).toHaveTextContent('Sync failed'));
    expect(screen.getByRole('status')).toBe(status);
  });

  it('stays icon-only and names the state on the button', () => {
    vi.spyOn(api, 'request').mockReturnValue(new Promise(() => {}));
    const client = new QueryClient();
    client.setQueryData(syncStatusQueryOptions('acme').queryKey, syncStatus());
    render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <SyncIndicator login="acme" />
        </TooltipProvider>
      </QueryClientProvider>
    );
    const button = screen.getByRole('button', { name: 'Sync status: Up to date. Show details' });
    const words = within(button).getAllByText('Up to date');
    for (const word of words) expect(word.closest('.sr-only')).not.toBeNull();
  });
});
