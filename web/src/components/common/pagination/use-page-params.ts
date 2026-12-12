'use client';

import { useQueryStates } from 'nuqs';

import type { PER_PAGE_OPTIONS } from './constants';
import { pageNumber, pageParsers } from './url-state';

export function usePageParams() {
  const [params, setParams] = useQueryStates(pageParsers, { history: 'replace' });
  return {
    page: pageNumber(params.page),
    perPage: params.per_page,
    setPage: (page: number) => setParams({ page }),
    setPerPage: (perPage: (typeof PER_PAGE_OPTIONS)[number]) =>
      setParams({ per_page: perPage, page: 1 }),
  };
}
