import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';

import { DEFAULT_PERIOD, isEmptyRange, periodRange, type Period } from '@/components/common';

import { emptyOverview } from './empty-window';
import { overviewKeys, overviewQueryOptions } from './overview-query';

// The first read has no range, so the server's default window supplies the data_as_of that anchors every other period.
export function useOverview(login: string, period: Period) {
  const client = useQueryClient();
  const base = useQuery(overviewQueryOptions(login, {}));
  const anchor = base.data?.state.data_as_of ?? null;
  const range = periodRange(period, anchor);
  const empty = period !== DEFAULT_PERIOD && isEmptyRange(range);
  const ranged = useQuery({
    ...overviewQueryOptions(login, range),
    enabled: period !== DEFAULT_PERIOD && anchor !== null && !empty,
    placeholderData: keepPreviousData,
  });
  const selected = period === DEFAULT_PERIOD || anchor === null || empty ? base : ranged;

  return {
    data: empty && base.data ? emptyOverview(base.data, range) : selected.data,
    error: selected.error,
    isPending: selected.isPending,
    isError: selected.isError,
    isFetching: selected.isFetching,
    // A publication moves the anchor, so every cached range must reload.
    refetch: () => client.invalidateQueries({ queryKey: overviewKeys.detail(login) }),
  };
}
