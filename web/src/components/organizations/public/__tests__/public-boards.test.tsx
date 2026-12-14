import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  contributor,
  mockPublicApi,
  noReport,
  pageOf,
  renderPublic,
  reportOrganization,
} from '@/test/helpers/public-test-helpers';

import { PublicRepositoriesView } from '../repositories/public-repositories-view';
import { PublicScoresView } from '../scores/public-scores-view';

afterEach(() => vi.restoreAllMocks());

const scores = {
  login: 'globex',
  source: 'report',
  data: [contributor],
  page: pageOf([contributor]).page,
  totals: { contributors: 1, repositories: 0 },
  period: { start: '2026-11-04T00:00:00Z', end: '2026-12-04T00:00:00Z' },
  data_as_of: '2026-12-04T00:00:00Z',
};

describe('PublicScoresView', () => {
  it('links contributors to GitHub in a new tab and sorts on the server', async () => {
    const spy = mockPublicApi({ '': reportOrganization, '/scores': scores });
    const user = userEvent.setup();
    renderPublic(<PublicScoresView login="globex" />);

    const link = await screen.findByRole('link', { name: /ada/ });
    expect(link).toHaveAttribute('href', 'https://github.com/ada');
    expect(link).toHaveAttribute('target', '_blank');

    await user.click(screen.getByRole('button', { name: /^Commits/ }));
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({
          params: expect.objectContaining({ sort: 'commits', order: 'desc' }),
        })
      )
    );
  });
});

describe('PublicScoresView with nothing scored', () => {
  it('offers no search over an empty board', async () => {
    mockPublicApi({
      '': reportOrganization,
      '/scores': {
        ...scores,
        data: [],
        page: pageOf([]).page,
        totals: { contributors: 0, repositories: 0 },
      },
    });
    renderPublic(<PublicScoresView login="globex" />);

    expect(
      await screen.findByRole('heading', { name: 'No scored activity in the last 30 days' })
    ).toBeInTheDocument();
    expect(screen.queryByRole('searchbox', { name: 'Find in table' })).not.toBeInTheDocument();
  });
});

describe('PublicRepositoriesView', () => {
  const repository = {
    github_id: 1,
    name: 'anvil',
    full_name: 'globex/anvil',
    description: null,
    fork: false,
    archived: false,
    language: 'Go',
    stargazers: 4,
    pushed_at: '2026-12-01T00:00:00Z',
  };

  it('lists public repositories without a Synced column', async () => {
    mockPublicApi({ '': reportOrganization, '/repositories': pageOf([repository]) });
    renderPublic(<PublicRepositoriesView login="globex" />);

    expect(
      await screen.findByRole('link', { name: 'Open globex/anvil on GitHub' })
    ).toHaveTextContent('anvil');
    expect(screen.getByRole('columnheader', { name: /Last push/ })).toBeInTheDocument();
    expect(screen.queryByRole('columnheader', { name: /Synced/ })).not.toBeInTheDocument();
  });

  it('waits for a report before listing anything', async () => {
    mockPublicApi({ '': noReport });
    renderPublic(<PublicRepositoriesView login="initech" />);

    expect(await screen.findByText('No public report yet')).toBeInTheDocument();
  });
});
