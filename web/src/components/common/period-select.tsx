'use client';

import { parseAsInteger, useQueryStates } from 'nuqs';

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui';

import { periodParsers } from './pagination/url-state';
import { DEFAULT_PERIOD, PERIOD_OPTIONS } from './period';
import type { Period } from './types';

export function usePeriod() {
  const [params, setParams] = useQueryStates(
    { ...periodParsers, page: parseAsInteger },
    { history: 'replace' }
  );
  // A new window changes the row count, so the old page may not exist.
  const setPeriod = (period: Period) => setParams({ period, page: null });
  // The default is not in the URL, so a period in the URL is one someone picked.
  const chosen = params.period !== DEFAULT_PERIOD;
  return [params.period, setPeriod, chosen] as const;
}

export function PeriodSelect() {
  const [period, setPeriod] = usePeriod();

  return (
    <Select
      value={period}
      onValueChange={next => {
        const parsed = PERIOD_OPTIONS.find(option => option.value === next);
        if (parsed) setPeriod(parsed.value);
      }}
    >
      <SelectTrigger size="sm" aria-label="Period">
        <SelectValue>{PERIOD_OPTIONS.find(option => option.value === period)?.label}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {PERIOD_OPTIONS.map(option => (
          <SelectItem key={option.value} value={option.value}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
