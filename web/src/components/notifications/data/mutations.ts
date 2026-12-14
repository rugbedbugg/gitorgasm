import { useMutation, useQueryClient } from '@tanstack/react-query';

import { request } from '@/api';
import { apiRoutes } from '@/lib';

import { notificationKeys, preferenceKeys } from './keys';
import { preferencesSchema } from './schemas';
import type { NotificationPreferencesInput, PushSubscriptionInput } from './types';

const base = apiRoutes.notifications;

function useInvalidating<V, R>(fn: (vars: V) => Promise<R>, key: readonly unknown[]) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    retry: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: key }),
  });
}

export function useMarkRead() {
  return useInvalidating(
    (id: number) => request({ method: 'POST', url: `${base}/${id}/read` }),
    notificationKeys.all()
  );
}

export function useMarkAllRead() {
  return useInvalidating(
    () => request({ method: 'POST', url: `${base}/read-all` }),
    notificationKeys.all()
  );
}

export function useSavePreferences() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (data: NotificationPreferencesInput) =>
      request({ method: 'PUT', url: `${base}/preferences`, data, schema: preferencesSchema }),
    retry: 0,
    onSuccess: saved => client.setQueryData(preferenceKeys.all(), saved),
  });
}

export function useSubscribePush() {
  return useInvalidating(
    (data: PushSubscriptionInput) =>
      request({ method: 'POST', url: `${base}/subscriptions`, data }),
    preferenceKeys.all()
  );
}

export function useUnsubscribePush() {
  return useInvalidating(
    (endpoint: string) =>
      request({ method: 'POST', url: `${base}/subscriptions/remove`, data: { endpoint } }),
    preferenceKeys.all()
  );
}

export function useSendTestNotification() {
  return useInvalidating(
    () => request({ method: 'POST', url: `${base}/test` }),
    notificationKeys.all()
  );
}
