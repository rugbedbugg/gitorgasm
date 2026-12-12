import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';
import { createLoader, type SearchParams } from 'nuqs/server';

import { serverClient } from '@/api/server';
import { DEFAULT_PERIOD, pageNumber, pageParsers, periodParsers } from '@/components/common';
import {
  contributorQueryOptions,
  ContributorView,
  heatmapQueryOptions,
} from '@/components/organizations/contributors';
import { PublicSectionLocked } from '@/components/organizations/public';
import { getOrgAccess } from '@/components/organizations/sync/org-access';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string; userID: string }>;
  searchParams: Promise<SearchParams>;
}

const loadContributorUrl = createLoader({ ...pageParsers, ...periodParsers });

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Contributor · ${login}` };
}

// The prefetch uses the URL's page, and on the default period also loads the heatmap the profile opens with.
export default async function Page({ params, searchParams }: Props) {
  const [{ login, userID }, search] = await Promise.all([params, searchParams]);
  if ((await getOrgAccess(login)).mode === 'public') {
    return <PublicSectionLocked section="Contributor profile" />;
  }
  const qc = getQueryClient();
  const client = await serverClient();
  const url = loadContributorUrl(search);
  const profile = contributorQueryOptions(
    login,
    userID,
    {},
    { page: pageNumber(url.page), perPage: url.per_page },
    client
  );
  await qc.prefetchQuery({ ...profile, retry: false });
  const from = qc.getQueryData(profile.queryKey)?.from;
  if (url.period === DEFAULT_PERIOD && from) {
    await qc.prefetchQuery({ ...heatmapQueryOptions(login, userID, from, client), retry: false });
  }
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <ContributorView login={login} userID={userID} />
    </HydrationBoundary>
  );
}
