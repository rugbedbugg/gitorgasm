import type {
  ActiveRepository,
  Processing,
  SyncStatus,
} from '@/components/organizations/sync/types';

export const settled = { state: 'idle', retry_at: null } as const;

export function syncStatus(overrides: Partial<SyncStatus> = {}): SyncStatus {
  return {
    state: 'succeeded',
    requested_at: '2026-12-01T00:00:00Z',
    started_at: '2026-12-01T00:00:01Z',
    finished_at: '2026-12-01T00:00:02Z',
    succeeded_at: '2026-12-01T00:00:02Z',
    next_sync_at: null,
    repositories_seen: 40,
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
    ...overrides,
  };
}

export function processing(overrides: Partial<Processing> = {}): Processing {
  return { ingestion: settled, scoring: settled, repositories: null, ...overrides };
}

export function checkpoint(overrides: Partial<ActiveRepository> = {}): ActiveRepository {
  return {
    repository: 'acme/monolith',
    phase: 'commits',
    events_collected: 35_214,
    checkpoint_at: '2026-12-03T10:30:00+05:30',
    ...overrides,
  };
}
