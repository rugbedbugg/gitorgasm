import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { routeApi } from '@/test/helpers/route-adapter';
import { renderWithProviders } from '@/test/render';

import { NotificationBell } from '../bell';

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }));

const item = (id: number) => ({
  id,
  category: 'org_scores_ready',
  organization: 'acme',
  title: `New scores ${id}`,
  body: 'Contributor, repository and team scores are up to date.',
  url: '/organizations/acme/scores',
  created_at: '2026-12-01T00:00:00Z',
  read_at: null as string | null,
});

let restore = () => {};
afterEach(() => restore());

describe('NotificationBell', () => {
  it('shows the unread count and clears it after Mark all as read', async () => {
    let read = false;
    restore = routeApi({
      'GET /v1/me': () => ({ github_id: 1, login: 'alice', name: null, avatar_url: null }),
      'GET /v1/notifications': () => ({
        data: [1, 2, 3].map(id => ({ ...item(id), read_at: read ? '2026-12-02T00:00:00Z' : null })),
        page: { page: 1, per_page: 10, total_items: 3, total_pages: 1 },
        unread_count: read ? 0 : 3,
      }),
      'POST /v1/notifications/read-all': () => {
        read = true;
        return undefined;
      },
    });
    renderWithProviders(<NotificationBell />);
    const bell = await screen.findByRole('button', { name: '3 unread notifications' });
    expect(bell).toHaveTextContent('3');
    await userEvent.click(bell);
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Mark all as read' }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Notifications' })).toBeVisible()
    );
  });
});
