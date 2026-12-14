'use client';

import { Notice, Timestamp } from '@/components/common';

import { useOfflineData } from './use-offline-data';

export function OfflineBanner() {
  const { offline, cachedAt } = useOfflineData();
  if (!offline || !cachedAt) return null;
  return (
    <div className="px-4 pt-4 md:px-6">
      <Notice tone="warning" title="Offline">
        Showing data saved <Timestamp value={cachedAt} />.
      </Notice>
    </div>
  );
}
