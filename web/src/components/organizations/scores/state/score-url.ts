import { parseAsString, parseAsStringLiteral } from 'nuqs/server';

import { pageParsers, searchParsers, sortParsers } from '@/components/common';

import type { ScoreView } from '../data/types';
import { defaultForm } from '../form/form-query';
import type { ScoreFormValues } from '../form/types';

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

export const SCORE_PERIODS = [
  'last30_days',
  'last7_days',
  'last90_days',
  'last365_days',
  'today',
  'this_week',
  'this_month',
  'all',
  'custom',
] as const;

export const SCORE_SORT_DEFAULT = { key: 'rank', order: 'asc' } as const;

// The scores page reads these on the server too, so its prefetch matches the board the client asks for.
export const scoreUrlParsers = {
  view: parseAsStringLiteral(SCORE_VIEWS).withDefault('contributors'),
  period: parseAsStringLiteral(SCORE_PERIODS).withDefault('last30_days'),
  start: parseAsString.withDefault(''),
  end: parseAsString.withDefault(''),
  ...pageParsers,
  ...searchParsers,
  ...sortParsers(SCORE_SORTS, SCORE_SORT_DEFAULT),
};

// The period lives in the URL so a reload or a shared link keeps it; the other filters stay in the form.
// No hooks here: the scores page calls this on the server to prefetch the same board.
export function formFromUrl(url: { period: string; start: string; end: string }): ScoreFormValues {
  return { ...defaultForm, period: url.period, start: url.start, end: url.end };
}
