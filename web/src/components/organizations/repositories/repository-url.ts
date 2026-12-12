import { parseAsStringLiteral } from 'nuqs/server';

import {
  pageNumber,
  pageParsers,
  searchParsers,
  sortParsers,
  type PerPage,
} from '@/components/common';

import type { PublicRepositoryParams } from '../public/data/types';
import type { RepositoryParams } from './types';

export const REPOSITORY_SORTS = ['name', 'pushed', 'stars'] as const;
export const REPOSITORY_SORT_DEFAULT = { key: 'name', order: 'asc' } as const;
export const VISIBILITIES = ['all', 'public', 'private'] as const;
export const KINDS = ['all', 'source', 'fork', 'archived'] as const;

// The repositories page reads these on the server too, so its prefetch matches the client's request.
export const repositoryUrlParsers = {
  ...pageParsers,
  ...searchParsers,
  ...sortParsers(REPOSITORY_SORTS, REPOSITORY_SORT_DEFAULT),
  visibility: parseAsStringLiteral(VISIBILITIES).withDefault('all'),
  kind: parseAsStringLiteral(KINDS).withDefault('all'),
};

interface RepositoryUrl {
  page: number;
  per_page: PerPage;
  q: string;
  sort: (typeof REPOSITORY_SORTS)[number];
  order: 'asc' | 'desc';
  visibility: (typeof VISIBILITIES)[number];
  kind: (typeof KINDS)[number];
}

// Defaults stay off the wire so the default list keeps one cache entry.
export function publicRepositoryRequest(
  url: Omit<RepositoryUrl, 'visibility'>
): PublicRepositoryParams {
  return {
    page: pageNumber(url.page),
    per_page: url.per_page,
    ...(url.q ? { q: url.q } : {}),
    ...(url.sort !== 'name' || url.order !== 'asc' ? { sort: url.sort, order: url.order } : {}),
    ...(url.kind !== 'all' ? { kind: url.kind } : {}),
  };
}

export function repositoryRequest(url: RepositoryUrl): RepositoryParams {
  return {
    ...publicRepositoryRequest(url),
    ...(url.visibility !== 'all' ? { visibility: url.visibility } : {}),
  };
}
