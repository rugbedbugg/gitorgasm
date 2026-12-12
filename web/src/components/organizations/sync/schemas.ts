import * as z from 'zod';

import type { components } from '@/api/generated/schema';

const timestamp = z.iso.datetime({ offset: true }).nullable();

export const scoringStateSchema = z.object({
  generation: z.number().int(),
  scored_generation: z.number().int(),
  last_ingested_at: timestamp,
  last_scored_at: timestamp,
  ingestion_failed: z.boolean(),
  input_version: z.number().int().nonnegative(),
  data_as_of: timestamp,
  pending_work: z.boolean(),
});

const processingStageSchema = z.object({
  state: z.enum(['idle', 'queued', 'running', 'retrying', 'recovering', 'failed', 'complete']),
  // A not-before time for the next attempt, never an estimate of completion.
  retry_at: timestamp,
});

export const activeRepositorySchema = z.object({
  repository: z.string().min(1),
  phase: z.enum(['commits', 'pulls', 'issues', 'comments', 'review_comments']),
  // Unique staged events. They are collected, not necessarily published.
  events_collected: z.number().int().nonnegative(),
  // Null for state migrated from before checkpoints recorded a time.
  checkpoint_at: timestamp,
});

// Optional: servers from before queue visibility omit it.
export const processingSchema = z.object({
  ingestion: processingStageSchema,
  scoring: processingStageSchema,
  // Handled repositories include skipped ones. Null when no full run is unfinished.
  repositories: z
    .object({
      completed: z.number().int().nonnegative(),
      total: z.number().int().nonnegative(),
    })
    .nullable(),
  // Optional: servers from before checkpoint detail omit it. The server sends at most 8.
  active_repositories: z.array(activeRepositorySchema).optional(),
});

export const syncStatusSchema = z.object({
  state: z.enum(['never', 'queued', 'running', 'succeeded', 'failed']),
  requested_at: timestamp,
  started_at: timestamp,
  finished_at: timestamp,
  succeeded_at: timestamp,
  // Optional: servers from before the sync gap omit it. Null means a sync may start now.
  next_sync_at: timestamp,
  repositories_seen: z.number().int().nonnegative(),
  error: z
    .enum([
      'github_rate_limited',
      'github_unavailable',
      'github_forbidden',
      'installation_not_found',
      'installation_suspended',
      'github_invalid',
      'interrupted',
      'internal_error',
    ])
    .nullable(),
  people: z.object({
    last_started_at: timestamp,
    last_succeeded_at: timestamp,
    last_finished_at: timestamp,
    last_error_code: z.string().nullable(),
  }),
  scoring: scoringStateSchema,
  processing: processingSchema.optional(),
}) satisfies z.ZodType<components['schemas']['InstallationSyncStatus']>;

export const syncAcceptedSchema = z.object({
  job_id: z.number().int().positive(),
  duplicate: z.boolean(),
});
