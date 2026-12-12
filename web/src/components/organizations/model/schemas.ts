import * as z from 'zod';

import type { components } from '@/api/generated/schema';

type Organization = components['schemas']['Organization'];
// The client reads a subset of the organization; each field it keeps must match the contract.
type OrganizationField =
  'login' | 'github_id' | 'avatar_url' | 'repository_count' | 'suspended' | 'last_synced_at';

export const userSchema = z.object({
  github_id: z.number(),
  login: z.string(),
  name: z.string().nullable(),
  avatar_url: z.string().nullable(),
}) satisfies z.ZodType<components['schemas']['User']>;

export const organizationsSchema = z.object({
  data: z.array(
    z.object({
      login: z.string(),
      github_id: z.number(),
      avatar_url: z.string().nullable(),
      repository_count: z.number(),
      suspended: z.boolean(),
      last_synced_at: z.string().nullable(),
    })
  ),
}) satisfies z.ZodType<{ data: Pick<Organization, OrganizationField>[] }>;
