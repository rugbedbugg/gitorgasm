import * as z from 'zod';

import type { components } from '@/api/generated/schema';

export const installationAccessSchema = z.object({
  installation_id: z.number().int().positive(),
  repository_selection: z.enum(['all', 'selected']),
  suspended: z.boolean(),
  permissions: z.record(z.string(), z.string()),
  events: z.array(z.string()),
  requirements: z.array(
    z.object({
      key: z.string(),
      required: z.enum(['read', 'write', 'admin', 'subscribed']),
      granted: z.string(),
      satisfied: z.boolean(),
      feature: z.enum([
        'sync',
        'ingest',
        'team_scores',
        'people',
        'directory_sync',
        'incremental_ingest',
      ]),
    })
  ),
  capabilities: z.object({
    sync: z.boolean(),
    ingest: z.boolean(),
    team_scores: z.boolean(),
    people: z.boolean(),
  }),
  checked_at: z.iso.datetime({ offset: true }),
}) satisfies z.ZodType<components['schemas']['InstallationAccess']>;
