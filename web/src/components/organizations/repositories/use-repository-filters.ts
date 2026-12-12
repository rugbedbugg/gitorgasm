'use client';

import { parseAsInteger, useQueryStates } from 'nuqs';

import { useSortParam } from '@/components/common';

import { REPOSITORY_SORT_DEFAULT, REPOSITORY_SORTS, repositoryUrlParsers } from './repository-url';
import type { RepositoryKind, Visibility } from './types';

export function useRepositoryFilters() {
  const sort = useSortParam(REPOSITORY_SORTS, REPOSITORY_SORT_DEFAULT);
  const [filters, setFilters] = useQueryStates(
    {
      visibility: repositoryUrlParsers.visibility,
      kind: repositoryUrlParsers.kind,
      page: parseAsInteger,
    },
    { history: 'replace' }
  );
  return {
    sort,
    visibility: filters.visibility,
    kind: filters.kind,
    setVisibility: (visibility: Visibility) => setFilters({ visibility, page: null }),
    setKind: (kind: RepositoryKind) => setFilters({ kind, page: null }),
  };
}
