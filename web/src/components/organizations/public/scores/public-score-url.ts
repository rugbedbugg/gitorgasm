import { parseAsStringLiteral } from 'nuqs/server';

import {
  pageNumber,
  pageParsers,
  searchParsers,
  sortParsers,
  type PerPage,
} from '@/components/common';

import { SCORE_SORT_DEFAULT, SCORE_SORTS } from '../../scores/state/score-url';
import type { PublicScoreParams } from '../data/types';

export const PUBLIC_VIEWS = ['contributors', 'repositories'] as const;

// Public boards have no team view, so the URL accepts only the two the API serves.
export const publicScoreUrlParsers = {
  view: parseAsStringLiteral(PUBLIC_VIEWS).withDefault('contributors'),
  ...pageParsers,
  ...searchParsers,
  ...sortParsers(SCORE_SORTS, SCORE_SORT_DEFAULT),
};

interface PublicScoreUrl {
  view: (typeof PUBLIC_VIEWS)[number];
  page: number;
  per_page: PerPage;
  q: string;
  sort: (typeof SCORE_SORTS)[number];
  order: 'asc' | 'desc';
}

// Defaults stay off the wire so the default board keeps one cache entry.
export function publicScoreRequest(url: PublicScoreUrl): PublicScoreParams {
  return {
    view: url.view,
    page: pageNumber(url.page),
    per_page: url.per_page,
    ...(url.q ? { q: url.q } : {}),
    ...(url.sort !== 'rank' || url.order !== 'asc' ? { sort: url.sort, order: url.order } : {}),
  };
}
