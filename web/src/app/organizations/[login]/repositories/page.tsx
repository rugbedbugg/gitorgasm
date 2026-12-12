import type { Metadata } from 'next';
import { dehydrate, HydrationBoundary } from '@tanstack/react-query';
import { createLoader, type SearchParams } from 'nuqs/server';

import { serverClient } from '@/api/server';
import {
  publicOrganizationQueryOptions,
  publicRepositoriesQueryOptions,
  PublicRepositoriesView,
} from '@/components/organizations/public';
import {
  publicRepositoryRequest,
  repositoriesQueryOptions,
  RepositoriesView,
  repositoryRequest,
  repositoryUrlParsers,
} from '@/components/organizations/repositories';
import { getOrgAccess } from '@/components/organizations/sync/org-access';
import { getQueryClient } from '@/lib';

interface Props {
  params: Promise<{ login: string }>;
  searchParams: Promise<SearchParams>;
}

const loadRepositoryUrl = createLoader(repositoryUrlParsers);

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { login } = await params;
  return { title: `Repositories · ${login}` };
}

// The prefetch reads the same URL state as the list, so a deep link hydrates the rows it shows.
export default async function Page({ params, searchParams }: Props) {
  const [{ login }, search] = await Promise.all([params, searchParams]);
  const qc = getQueryClient();
  const client = await serverClient();
  const url = loadRepositoryUrl(search);
  if ((await getOrgAccess(login)).mode === 'public') {
    await Promise.all([
      qc.prefetchQuery(publicOrganizationQueryOptions(login, client)),
      qc.prefetchQuery(publicRepositoriesQueryOptions(login, publicRepositoryRequest(url), client)),
    ]);
    return (
      <HydrationBoundary state={dehydrate(qc)}>
        <PublicRepositoriesView login={login} />
      </HydrationBoundary>
    );
  }
  await qc.prefetchQuery({
    ...repositoriesQueryOptions(login, repositoryRequest(url), client),
    retry: false,
  });
  return (
    <HydrationBoundary state={dehydrate(qc)}>
      <RepositoriesView login={login} />
    </HydrationBoundary>
  );
}
