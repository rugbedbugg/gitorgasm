'use client';

import { parseAsInteger, useQueryStates } from 'nuqs';

import { usePageParams, useSortParam } from '@/components/common';

import { SCORE_SORT_DEFAULT, SCORE_SORTS } from '../../scores/state/score-url';
import { publicScoreUrlParsers } from './public-score-url';
import type { PublicScoreView } from './types';

export function usePublicScoreParams() {
  const [{ view, q }, setParams] = useQueryStates(
    { view: publicScoreUrlParsers.view, q: publicScoreUrlParsers.q, page: parseAsInteger },
    { history: 'replace' }
  );
  const pages = usePageParams();
  const { sort, order, setSort } = useSortParam(SCORE_SORTS, SCORE_SORT_DEFAULT);
  return {
    view,
    q,
    page: pages.page,
    perPage: pages.perPage,
    sort,
    order,
    setPage: pages.setPage,
    setPerPage: pages.setPerPage,
    setSort,
    setView: (next: PublicScoreView) => setParams({ view: next, page: null }),
  };
}
