import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';
import { createLoader, type SearchParams } from 'nuqs/server';

import { serverClient } from '@/api/server';
import { pageNumber } from '@/components/common';
import {
  publicOrganizationQueryOptions,
  publicScoreRequest,
  publicScoresQueryOptions,
  PublicScoresView,
  publicScoreUrlParsers,
} from '@/components/organizations/public';
import { scoresQueryOptions, ScoresView, scoreUrlParsers } from '@/components/organizations/scores';
import { getOrgAccess } from '@/components/organizations/sync/org-access';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string }>;
  searchParams: Promise<SearchParams>;
}

const loadPublicScoreUrl = createLoader(publicScoreUrlParsers);
const loadScoreUrl = createLoader(scoreUrlParsers);

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Scores · ${login}` };
}

// The prefetch reads the same URL state as the board, so a deep link hydrates the rows it shows.
export default async function Page({ params, searchParams }: Props) {
  const [{ login }, search] = await Promise.all([params, searchParams]);
  const qc = getQueryClient();
  const client = await serverClient();
  if ((await getOrgAccess(login)).mode === 'public') {
    await Promise.all([
      qc.prefetchQuery(publicOrganizationQueryOptions(login, client)),
      qc.prefetchQuery(
        publicScoresQueryOptions(login, publicScoreRequest(loadPublicScoreUrl(search)), client)
      ),
    ]);
    return (
      <HydrationBoundary state={dehydrate(qc)}>
        <PublicScoresView login={login} />
      </HydrationBoundary>
    );
  }
  const url = loadScoreUrl(search);
  await qc.prefetchQuery({
    ...scoresQueryOptions(login, { ...url, page: pageNumber(url.page) }, client),
    retry: false,
  });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <ScoresView login={login} />
    </HydrationBoundary>
  );
}
