'use client';

import { useSyncExternalStore } from 'react';

import { cacheStamp } from '@/api/transport';

function subscribeOnline(listener: () => void) {
  window.addEventListener('online', listener);
  window.addEventListener('offline', listener);
  return () => {
    window.removeEventListener('online', listener);
    window.removeEventListener('offline', listener);
  };
}

export function useOfflineData() {
  const offline = useSyncExternalStore(
    subscribeOnline,
    () => !navigator.onLine,
    () => false
  );
  const cachedAt = useSyncExternalStore(cacheStamp.subscribe, cacheStamp.getSnapshot, () => null);
  return { offline, cachedAt };
}
