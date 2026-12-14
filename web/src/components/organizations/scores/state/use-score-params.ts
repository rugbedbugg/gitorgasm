import { parseAsInteger, useQueryStates } from 'nuqs';

import { usePageParams, useSortParam } from '@/components/common';

import type { ScoreView } from '../data';
import { SCORE_SORT_DEFAULT, SCORE_SORTS, scoreUrlParsers, type SCORE_PERIODS } from './score-url';

interface PeriodParams {
  period: (typeof SCORE_PERIODS)[number] | null;
  start: string | null;
  end: string | null;
}

// Paging and sorting come from the shared hooks, so this board follows the same URL rules as every table.
export function useScoreParams() {
  const [{ view, q, period, start, end }, set] = useQueryStates(
    {
      view: scoreUrlParsers.view,
      q: scoreUrlParsers.q,
      period: scoreUrlParsers.period,
      start: scoreUrlParsers.start,
      end: scoreUrlParsers.end,
      page: parseAsInteger,
    },
    { history: 'replace' }
  );
  const pages = usePageParams();
  const { sort, order, setSort } = useSortParam(SCORE_SORTS, SCORE_SORT_DEFAULT);
  return {
    view,
    page: pages.page,
    perPage: pages.perPage,
    q,
    period,
    start,
    end,
    sort,
    order,
    setPage: pages.setPage,
    setView: (next: ScoreView) => set({ view: next, page: null }),
    setPeriodParams: (next: PeriodParams) => set({ ...next, page: null }),
    setPerPage: pages.setPerPage,
    setSort,
  };
}
