import * as z from 'zod';

import type { components } from '@/api/generated/schema';
import { pageInfoSchema } from '@/components/common';

export const auditEntrySchema = z.object({
  id: z.number().int(),
  occurred_at: z.iso.datetime({ offset: true }),
  actor_user_id: z.number().int().nullable(),
  actor_login: z.string().nullable(),
  actor_github_id: z.number().int().positive().nullable(),
  action: z.string(),
  target: z.string().nullable(),
  metadata: z.record(z.string(), z.unknown()),
  request_id: z.string().nullable(),
});

export const auditPageSchema = z.object({
  data: z.array(auditEntrySchema),
  page: pageInfoSchema,
}) satisfies z.ZodType<components['schemas']['AdministrationAuditPage']>;
