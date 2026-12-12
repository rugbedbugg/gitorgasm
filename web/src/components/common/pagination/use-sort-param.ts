'use client';

import { parseAsInteger, useQueryStates } from 'nuqs';

import type { SortOrder } from '../data-table-types';
import { sortParsers } from './url-state';

// A new sort starts again at page one, since the old page number points at different rows.
export function useSortParam<K extends string>(
  keys: readonly K[],
  fallback: { key: K; order: SortOrder }
) {
  const [params, setParams] = useQueryStates(
    { ...sortParsers(keys, fallback), page: parseAsInteger },
    { history: 'replace' }
  );
  return {
    sort: params.sort,
    order: params.order,
    // Column keys arrive as plain strings from the table, so unknown ones are ignored.
    setSort: (key: string, order: SortOrder) => {
      const known = keys.find(candidate => candidate === key);
      if (known === undefined) return;
      void setParams({ sort: known, order, page: null });
    },
  };
}
