'use client';

import { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { toast } from 'sonner';

import { isApiError } from '@/api';
import { useMounted } from '@/hooks';

import {
  pushKeyQueryOptions,
  useSendTestNotification,
  useSubscribePush,
  useUnsubscribePush,
} from '../data';
import {
  currentEndpoint,
  disablePush,
  enablePush,
  pushPermission,
  PushPermissionError,
  type PushPermission,
} from '../push';

export function useDevicePush(serverEnabled: boolean) {
  const mounted = useMounted();
  // Notification.permission is read during render once mounted; a request's answer overrides it.
  const [answered, setPermission] = useState<PushPermission | null>(null);
  const permission = answered ?? (mounted ? pushPermission() : 'unsupported');
  const [endpoint, setEndpoint] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const key = useQuery({ ...pushKeyQueryOptions(), enabled: serverEnabled });
  const subscribe = useSubscribePush();
  const unsubscribe = useUnsubscribePush();
  const test = useSendTestNotification();

  useEffect(() => {
    if (pushPermission() !== 'unsupported') void currentEndpoint().then(setEndpoint);
  }, []);

  const turnOn = async () => {
    if (!key.data) return;
    setBusy(true);
    try {
      const sub = await enablePush(key.data.public_key);
      if (!sub.endpoint || !sub.keys?.p256dh || !sub.keys.auth)
        throw new Error('incomplete subscription');
      await subscribe.mutateAsync({
        endpoint: sub.endpoint,
        keys: { p256dh: sub.keys.p256dh, auth: sub.keys.auth },
        user_agent: navigator.userAgent,
      });
      setEndpoint(sub.endpoint);
      toast.success('Push is on for this device.');
    } catch (error) {
      if (error instanceof PushPermissionError) setPermission(error.permission);
      else toast.error('Could not turn on push. Try again.');
    } finally {
      setBusy(false);
      setPermission(pushPermission());
    }
  };

  const turnOff = async () => {
    setBusy(true);
    try {
      const removed = await disablePush();
      if (removed) await unsubscribe.mutateAsync(removed);
      setEndpoint(null);
      toast.success('Push is off for this device.');
    } catch {
      toast.error('Could not turn off push. Try again.');
    } finally {
      setBusy(false);
    }
  };

  const sendTest = () =>
    test.mutate(undefined, {
      onSuccess: () => toast.success('Test notification sent.'),
      onError: error =>
        toast.error(
          isApiError(error) && error.status === 429
            ? 'You sent 3 tests this hour. Try again later.'
            : 'Could not send a test notification.'
        ),
    });

  return {
    permission,
    enabled: endpoint !== null,
    busy,
    ready: !!key.data,
    turnOn,
    turnOff,
    sendTest,
    testing: test.isPending,
  };
}
