import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { syncStatusSchema } from '../schemas';
import { SyncActivity } from '../sync-activity';
import { SyncSummary } from '../sync-summary';
import type { SyncStatus } from '../types';
import { peopleSyncPending, syncStatusPending } from '../use-sync-status';

const complete: SyncStatus = {
  state: 'succeeded',
  requested_at: '2026-12-01T00:00:00Z',
  started_at: '2026-12-01T00:00:01Z',
  finished_at: '2026-12-01T00:00:02Z',
  succeeded_at: '2026-12-01T00:00:02Z',
  next_sync_at: null,
  repositories_seen: 2,
  error: null,
  people: {
    last_started_at: '2026-12-01T00:00:01Z',
    last_succeeded_at: '2026-12-01T00:00:02Z',
    last_finished_at: '2026-12-01T00:00:02Z',
    last_error_code: null,
  },
  scoring: {
    generation: 2,
    scored_generation: 2,
    last_ingested_at: '2026-12-01T00:00:02Z',
    last_scored_at: '2026-12-01T00:00:03Z',
    ingestion_failed: false,
    input_version: 3,
    data_as_of: '2026-12-01T00:00:00Z',
    pending_work: false,
  },
};

describe('independent organization sync state', () => {
  it('validates all three published stages', () => {
    expect(syncStatusSchema.parse(complete)).toEqual(complete);
    expect(syncStatusSchema.safeParse({ ...complete, scoring: { generation: 1 } }).success).toBe(
      false
    );
    expect(syncStatusSchema.safeParse({ ...complete, error: 'upstream secret' }).success).toBe(
      false
    );
  });

  it('stops pending detection after every stage settles', () => {
    expect(syncStatusPending(complete)).toBe(false);
    expect(syncStatusPending({ ...complete, state: 'failed', error: 'github_forbidden' })).toBe(
      false
    );
  });

  it('keeps metadata and score generation work independent', () => {
    expect(syncStatusPending({ ...complete, state: 'queued' })).toBe(true);
    expect(syncStatusPending({ ...complete, state: 'running' })).toBe(true);
    expect(
      syncStatusPending({ ...complete, scoring: { ...complete.scoring, pending_work: true } })
    ).toBe(true);
    expect(
      syncStatusPending({ ...complete, scoring: { ...complete.scoring, scored_generation: 1 } })
    ).toBe(true);
  });

  it('recognizes a new People sync even when the previous finish exists', () => {
    const people = { ...complete.people, last_started_at: '2026-12-02T00:00:00Z' };
    expect(peopleSyncPending(people)).toBe(true);
    expect(syncStatusPending({ ...complete, people })).toBe(true);
    expect(peopleSyncPending({ ...people, last_finished_at: '2026-12-02T00:00:01Z' })).toBe(false);
  });

  it.each([
    [0, 'Collecting activity failed. No scores are ready yet.'],
    [2, 'Collecting activity failed. The last ready scores are still shown.'],
  ])('reports whether a failed collection has ready scores (%i)', (generation, message) => {
    render(
      <SyncActivity
        status={{
          ...complete,
          scoring: {
            ...complete.scoring,
            generation,
            scored_generation: generation,
            last_ingested_at: generation ? complete.scoring.last_ingested_at : null,
            last_scored_at: generation ? complete.scoring.last_scored_at : null,
            data_as_of: generation ? complete.scoring.data_as_of : null,
            ingestion_failed: true,
          },
        }}
      />
    );
    expect(screen.getByRole('alert')).toHaveTextContent(message);
  });

  it('explains a repository sync failure in plain words', () => {
    render(
      <SyncActivity status={{ ...complete, state: 'failed', error: 'github_rate_limited' }} />
    );
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent('Repository sync failed');
    expect(alert).toHaveTextContent(
      'GitHub rate limit reached. The last synced data is still shown.'
    );
  });

  it('asks for patience while activity inputs are still incomplete', () => {
    render(
      <SyncActivity status={{ ...complete, scoring: { ...complete.scoring, input_version: 1 } }} />
    );
    expect(
      screen.getByText("Activity is still being collected. Scores appear once it's done.")
    ).toBeInTheDocument();
  });

  it('marks up database offsets as UTC instants across repositories, people, and scores', () => {
    const { container } = render(
      <SyncSummary
        status={{
          ...complete,
          succeeded_at: '2026-12-01T05:30:02+05:30',
          people: {
            ...complete.people,
            last_succeeded_at: '2026-12-02T05:30:02+05:30',
          },
          scoring: {
            ...complete.scoring,
            last_scored_at: null,
            data_as_of: '2026-12-03T05:30:02+05:30',
          },
        }}
      />
    );

    expect(container).not.toHaveTextContent('+05:30');
    expect(container).not.toHaveTextContent('UTC');
    const instants = [...container.querySelectorAll('time')].map(time =>
      time.getAttribute('datetime')
    );
    expect(instants).toEqual([
      '2026-12-01T00:00:02.000Z',
      '2026-12-02T00:00:02.000Z',
      '2026-12-03T00:00:02.000Z',
    ]);
    expect(screen.getByText('Not ready yet')).toBeInTheDocument();
    expect(screen.getByText('Synced')).toBeInTheDocument();
  });
});
