import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  missing,
  mockPublicApi,
  noReport,
  overview,
  renderPublic,
  reportOrganization,
} from '@/test/helpers/public-test-helpers';

import { PublicOverviewView } from '../overview/public-overview-view';

afterEach(() => vi.restoreAllMocks());

describe('PublicOverviewView', () => {
  it('says a report is partial and shows the scanned repositories', async () => {
    mockPublicApi({ '': reportOrganization, '/overview': overview });
    renderPublic(<PublicOverviewView login="globex" />);

    expect(await screen.findByText('Partial data')).toBeInTheDocument();
    expect(screen.getByText('12+')).toBeInTheDocument();
    expect(screen.getByText('Repositories read in full')).toBeInTheDocument();
    expect(screen.getByText('out of 30 public')).toBeInTheDocument();
    expect(screen.getByText('ada')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Install GitHub App/ })).toHaveAttribute(
      'target',
      '_blank'
    );
  });

  it('limits installed data to public repositories and hides unknown counts', async () => {
    mockPublicApi({
      '': { ...reportOrganization, source: 'installation', report: null },
      '/overview': {
        ...overview,
        source: 'installation',
        repositories_scanned: null,
        member_count: null,
        member_count_capped: false,
      },
    });
    renderPublic(<PublicOverviewView login="globex" />);

    expect(await screen.findByText('Public repositories only')).toBeInTheDocument();
    expect(screen.queryByText('Public members')).not.toBeInTheDocument();
    expect(screen.queryByText('Hidden')).not.toBeInTheDocument();
    expect(screen.queryByText('Repositories read in full')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Refresh report' })).not.toBeInTheDocument();
  });

  it('names the 30-day window and says when nobody contributed publicly', async () => {
    mockPublicApi({
      '': reportOrganization,
      '/overview': { ...overview, top_contributors: [] },
    });
    renderPublic(<PublicOverviewView login="globex" />);

    expect(await screen.findByText('No public activity in the last 30 days.')).toBeInTheDocument();
    expect(screen.getByText('Public GitHub activity from the last 30 days.')).toBeInTheDocument();
  });

  it('reads as not found when GitHub has no organization by that name', async () => {
    mockPublicApi({
      '': {
        ...noReport,
        source: 'report',
        report: {
          status: 'failed',
          error_code: 'organization_not_found',
          requested_at: '2026-12-04T00:00:00Z',
          finished_at: '2026-12-04T00:01:00Z',
          data_as_of: null,
        },
      },
      '/overview': missing,
    });
    renderPublic(<PublicOverviewView login="initech" />);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'No GitHub organization named initech'
    );
    expect(screen.getByRole('link', { name: 'Go to dashboard' })).toHaveAttribute(
      'href',
      '/organizations'
    );
    expect(screen.queryByRole('link', { name: /View on GitHub/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Refresh report' })).not.toBeInTheDocument();
  });

  it('keeps the last good report when a refresh finds no organization', async () => {
    mockPublicApi({
      '': {
        ...reportOrganization,
        report: {
          status: 'failed',
          error_code: 'organization_not_found',
          requested_at: '2026-12-04T00:00:00Z',
          finished_at: '2026-12-04T00:01:00Z',
          data_as_of: null,
        },
      },
      '/overview': overview,
    });
    renderPublic(<PublicOverviewView login="globex" />);

    expect(
      await screen.findByText('Public GitHub activity from the last 30 days.')
    ).toBeInTheDocument();
    expect(screen.queryByText(/No GitHub organization named/)).not.toBeInTheDocument();
  });

  it('offers a report when the organization has none and requests it', async () => {
    const spy = mockPublicApi({
      '': noReport,
      '/overview': missing,
      '/report': {
        status: 'queued',
        error_code: null,
        requested_at: '2026-12-04T00:00:00Z',
        finished_at: null,
        data_as_of: null,
      },
    });
    const user = userEvent.setup();
    renderPublic(<PublicOverviewView login="initech" />);

    await user.click(await screen.findByRole('button', { name: 'Build a report' }));
    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith(
        expect.objectContaining({ method: 'POST', url: '/v1/public/organizations/initech/report' })
      )
    );
  });

  it('shows progress while a report is being collected', async () => {
    mockPublicApi({
      '': {
        ...noReport,
        source: 'report',
        report: {
          status: 'collecting',
          error_code: null,
          requested_at: '2026-12-04T00:00:00Z',
          finished_at: null,
          data_as_of: null,
        },
      },
      '/overview': missing,
    });
    renderPublic(<PublicOverviewView login="initech" />);

    expect(await screen.findByText('Collecting public activity…')).toBeInTheDocument();
  });
});
