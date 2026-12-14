import { queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import { apiRoutes } from '@/lib';

import { notificationKeys, preferenceKeys } from './keys';
import { notificationPageSchema, preferencesSchema, pushKeySchema } from './schemas';

interface ListParams {
  page: number;
  perPage: 10 | 25 | 50 | 100;
  unread: boolean;
}

export function notificationsQueryOptions({ page, perPage, unread }: ListParams) {
  return queryOptions({
    queryKey: notificationKeys.list({ page, perPage, unread }),
    queryFn: ({ signal }) =>
      request({
        url: apiRoutes.notifications,
        params: {
          page,
          per_page: perPage,
          ...(unread ? { unread: true } : {}),
        } satisfies QueryParams<'/v1/notifications'>,
        signal,
        schema: notificationPageSchema,
      }),
    retry: false,
    // The bell count follows new notifications without a push.
    refetchInterval: 60_000,
  });
}

export function preferencesQueryOptions(client?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the transport only picks the origin
  return queryOptions({
    queryKey: preferenceKeys.all(),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.notifications}/preferences`,
        signal,
        schema: preferencesSchema,
        client,
      }),
    retry: false,
  });
}

export function pushKeyQueryOptions() {
  return queryOptions({
    queryKey: [...preferenceKeys.all(), 'push-key'] as const,
    queryFn: ({ signal }) =>
      request({ url: `${apiRoutes.notifications}/push-key`, signal, schema: pushKeySchema }),
    retry: false,
    staleTime: Infinity,
  });
}
