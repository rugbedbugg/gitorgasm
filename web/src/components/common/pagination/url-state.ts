import {
  parseAsInteger,
  parseAsNumberLiteral,
  parseAsString,
  parseAsStringLiteral,
} from 'nuqs/server';

import type { SortOrder } from '../data-table-types';
import { DEFAULT_PERIOD, PERIOD_VALUES } from '../period';
import { DEFAULT_PER_PAGE, PER_PAGE_OPTIONS } from './constants';

// Server pages and client hooks share these parsers, so an SSR prefetch reads the URL the same way.

export const SORT_ORDERS = ['asc', 'desc'] as const satisfies readonly SortOrder[];

export const pageParsers = {
  page: parseAsInteger.withDefault(1),
  per_page: parseAsNumberLiteral(PER_PAGE_OPTIONS).withDefault(DEFAULT_PER_PAGE),
};

export const searchParsers = { q: parseAsString.withDefault('') };

export const periodParsers = {
  period: parseAsStringLiteral(PERIOD_VALUES).withDefault(DEFAULT_PERIOD),
};

export function sortParsers<K extends string>(
  keys: readonly K[],
  fallback: { key: K; order: SortOrder }
) {
  return {
    sort: parseAsStringLiteral(keys).withDefault(fallback.key),
    order: parseAsStringLiteral(SORT_ORDERS).withDefault(fallback.order),
  };
}

// A hand-edited page of zero or less reads as the first page.
export const pageNumber = (page: number) => Math.max(1, page);
