import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';
import { createLoader, type SearchParams } from 'nuqs/server';

import { serverClient } from '@/api/server';
import {
  memberRequest,
  membersQueryOptions,
  memberUrlParsers,
  PeopleView,
} from '@/components/organizations/administration';
import { PublicSectionLocked } from '@/components/organizations/public';
import { getOrgAccess } from '@/components/organizations/sync/org-access';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string }>;
  searchParams: Promise<SearchParams>;
}

const loadMemberUrl = createLoader(memberUrlParsers);

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `People · ${login}` };
}

// The prefetch reads the same URL state as the directory, so it fills the cache entry the client reads.
export default async function Page({ params, searchParams }: Props) {
  const [{ login }, search] = await Promise.all([params, searchParams]);
  if ((await getOrgAccess(login)).mode === 'public') {
    return <PublicSectionLocked section="People" />;
  }
  const qc = getQueryClient();
  await qc.prefetchQuery(
    membersQueryOptions(login, memberRequest(loadMemberUrl(search)), await serverClient())
  );
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <PeopleView login={login} />
    </HydrationBoundary>
  );
}
