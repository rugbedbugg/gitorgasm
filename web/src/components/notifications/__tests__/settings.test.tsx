import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';

import { routeApi } from '@/test/helpers/route-adapter';
import { renderWithProviders } from '@/test/render';

import { CATEGORIES } from '../data';
import { NotificationSettingsView } from '../settings';

let restore = () => {};
afterEach(() => restore());

describe('NotificationSettingsView', () => {
  it('saves the whole matrix after one category and one organization change', async () => {
    let saved: unknown;
    const prefs = {
      push_supported: false,
      defaults: CATEGORIES.map(category => ({ category, push: true, inbox: true })),
      organizations: [],
    };
    restore = routeApi({
      'GET /v1/me': () => ({ github_id: 1, login: 'alice', name: null, avatar_url: null }),
      'GET /v1/organizations': () => ({
        data: [
          {
            login: 'acme',
            github_id: 100,
            avatar_url: null,
            repository_count: 1,
            suspended: false,
            last_synced_at: null,
          },
        ],
      }),
      'GET /v1/notifications/preferences': () => prefs,
      'PUT /v1/notifications/preferences': config => {
        saved = JSON.parse(String(config.data));
        return prefs;
      },
    });
    renderWithProviders(<NotificationSettingsView />);
    const save = await screen.findByRole('button', { name: 'Save changes' });
    expect(save).toBeDisabled();

    await userEvent.click(screen.getByRole('checkbox', { name: 'Release notes: in app' }));
    await userEvent.click(await screen.findByRole('button', { name: /acme/ }));
    await userEvent.click(
      await screen.findByRole('switch', { name: 'Weekly digest for acme: push' })
    );
    await userEvent.click(save);

    await waitFor(() => expect(saved).toBeDefined());
    expect(saved).toEqual({
      defaults: CATEGORIES.map(category => ({
        category,
        push: category !== 'release_note',
        inbox: category !== 'release_note',
      })),
      organizations: [
        { login: 'acme', overrides: [{ category: 'org_weekly_digest', push: false, inbox: true }] },
      ],
    });
  });
});
