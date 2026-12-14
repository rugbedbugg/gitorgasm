import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';
import { createLoader, type SearchParams } from 'nuqs/server';

import { isApiError } from '@/api';
import { serverClient } from '@/api/server';
import { pageNumber } from '@/components/common';
import {
  publicOrganizationQueryOptions,
  publicScoreRequest,
  publicScoresQueryOptions,
  PublicScoresView,
  publicScoreUrlParsers,
} from '@/components/organizations/public';
import {
  formFromUrl,
  scoresQueryOptions,
  ScoresView,
  scoreUrlParsers,
  toQuery,
} from '@/components/organizations/scores';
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
  const board = { ...url, page: pageNumber(url.page) };
  const fallback = scoresQueryOptions(login, board, client);
  let prefetch = fallback;
  if (url.period !== 'last30_days') {
    // A hand-typed invalid range falls back to the default board; the client shows the form error.
    try {
      prefetch = scoresQueryOptions(
        login,
        { ...board, applied: toQuery(formFromUrl(url)) },
        client
      );
    } catch {
      // Keep the default prefetch.
    }
  }
  await qc.prefetchQuery({ ...prefetch, retry: false });
  // Early results refuse a custom query, and the client then shows the default board, so send that.
  const failed = qc.getQueryState(prefetch.queryKey)?.error;
  if (prefetch !== fallback && isApiError(failed) && failed.code === 'scores_pending') {
    await qc.prefetchQuery({ ...fallback, retry: false });
  }
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <ScoresView login={login} />
    </HydrationBoundary>
  );
}
