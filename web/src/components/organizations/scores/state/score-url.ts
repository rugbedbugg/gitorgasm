import { parseAsStringLiteral } from 'nuqs/server';

import { pageParsers, searchParsers, sortParsers } from '@/components/common';

import type { ScoreView } from '../data/types';

export const SCORE_VIEWS = [
  'contributors',
  'repositories',
  'teams',
] as const satisfies readonly ScoreView[];

export const SCORE_SORTS = [
  'rank',
  'name',
  'commits',
  'pull_requests',
  'reviews',
  'issues',
  'lines',
] as const;

export const SCORE_SORT_DEFAULT = { key: 'rank', order: 'asc' } as const;

// The scores page reads these on the server too, so its prefetch matches the board the client asks for.
export const scoreUrlParsers = {
  view: parseAsStringLiteral(SCORE_VIEWS).withDefault('contributors'),
  ...pageParsers,
  ...searchParsers,
  ...sortParsers(SCORE_SORTS, SCORE_SORT_DEFAULT),
};
