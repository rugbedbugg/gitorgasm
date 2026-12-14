import * as z from 'zod';

import type { components } from '@/api/generated/schema';
import { pageInfoSchema } from '@/components/common';

type Schemas = components['schemas'];

export const CATEGORIES = [
  'product_update',
  'release_note',
  'org_sync_failed',
  'org_scores_ready',
  'org_access_changed',
  'org_repositories_changed',
  'org_weekly_digest',
] as const;

export const categorySchema = z.enum(CATEGORIES) satisfies z.ZodType<
  Schemas['NotificationCategory']
>;

export const notificationSchema = z.object({
  id: z.number(),
  category: categorySchema,
  organization: z.string().nullable(),
  title: z.string(),
  body: z.string(),
  url: z.string(),
  created_at: z.string(),
  read_at: z.string().nullable(),
}) satisfies z.ZodType<Schemas['Notification']>;

export const notificationPageSchema = z.object({
  data: z.array(notificationSchema),
  page: pageInfoSchema,
  unread_count: z.number(),
}) satisfies z.ZodType<Schemas['NotificationPage']>;

export const categoryPreferenceSchema = z.object({
  category: categorySchema,
  push: z.boolean(),
  inbox: z.boolean(),
}) satisfies z.ZodType<Schemas['CategoryPreference']>;

export const preferencesSchema = z.object({
  push_supported: z.boolean(),
  defaults: z.array(categoryPreferenceSchema),
  organizations: z.array(
    z.object({
      login: z.string(),
      installation_id: z.number(),
      overrides: z.array(categoryPreferenceSchema),
    })
  ),
}) satisfies z.ZodType<Schemas['NotificationPreferences']>;

export const pushKeySchema = z.object({ public_key: z.string() }) satisfies z.ZodType<
  Schemas['PushKey']
>;
