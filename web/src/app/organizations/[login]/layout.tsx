import { cookies } from 'next/headers';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';

import { syncStatusQueryOptions } from '@/components/organizations/sync';
import { getOrgAccess } from '@/components/organizations/sync/org-access';
import { AppShell } from '@/components/shell';
import { getQueryClient } from '@/lib';

interface Props {
  children: React.ReactNode;
  params: Promise<{ login: string }>;
}

// The shell and the page both read sync status; seeding it keeps the first client render equal to the server's.
export default async function Layout({ children, params }: Props) {
  const { login } = await params;
  // The generated sidebar persists its state in this cookie; reading it avoids a collapsed flash.
  const open = (await cookies()).get('sidebar_state')?.value !== 'false';
  const { mode, sync } = await getOrgAccess(login);
  const qc = getQueryClient();
  if (sync) qc.setQueryData(syncStatusQueryOptions(login).queryKey, sync);
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <AppShell defaultOpen={open} mode={mode}>
        {children}
      </AppShell>
    </HydrationBoundary>
  );
}
