import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { serverClient } from '@/api/server';
import { NotificationSettingsView, preferencesQueryOptions } from '@/components/notifications';
import { getQueryClient } from '@/lib';

export const metadata: Metadata = { title: 'Notifications' };

export default async function NotificationSettingsPage() {
  const qc = getQueryClient();
  await qc.prefetchQuery({ ...preferencesQueryOptions(await serverClient()), retry: false });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <NotificationSettingsView />
    </HydrationBoundary>
  );
}
