import type { Metadata } from 'next';

import { OfflineView } from '@/components/pwa';

export const metadata: Metadata = { title: 'Offline' };

export default function OfflinePage() {
  return <OfflineView />;
}
