import type { z } from 'zod';

import type { components } from '@/api/generated/schema';

import type { categoryPreferenceSchema, notificationSchema, preferencesSchema } from './schemas';

export type NotificationCategory = components['schemas']['NotificationCategory'];
export type Notification = z.infer<typeof notificationSchema>;
export type CategoryPreference = z.infer<typeof categoryPreferenceSchema>;
export type NotificationPreferences = z.infer<typeof preferencesSchema>;
export type NotificationPreferencesInput = components['schemas']['NotificationPreferencesInput'];
export type PushSubscriptionInput = components['schemas']['PushSubscriptionInput'];
