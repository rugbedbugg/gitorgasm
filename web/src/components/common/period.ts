import type { Period, PeriodRange } from './types';

// Display order. Calendar periods use UTC days and Monday-start weeks, matching the score presets.
export const PERIOD_OPTIONS = [
  { value: 'today', label: 'Today', days: null, rolling: false },
  { value: 'this_week', label: 'This week', days: null, rolling: false },
  { value: 'this_month', label: 'This month', days: null, rolling: false },
  { value: '7d', label: '7 days', days: 7, rolling: true },
  { value: '30d', label: '30 days', days: 30, rolling: true },
  { value: '90d', label: '90 days', days: 90, rolling: true },
  { value: '12m', label: '12 months', days: 365, rolling: true },
  { value: 'all', label: 'All time', days: null, rolling: false },
] as const;

export const PERIOD_VALUES = PERIOD_OPTIONS.map(option => option.value);
export const DEFAULT_PERIOD: Period = '30d';

export function periodOption(period: Period) {
  return (
    PERIOD_OPTIONS.find(option => option.value === period) ??
    PERIOD_OPTIONS.find(option => option.value === DEFAULT_PERIOD)!
  );
}

// The analytics API reads an omitted `from` as the preceding 30 days, so all time needs an explicit
// start. It matches the server's history floor, which predates GitHub: nothing is collected before it.
export const ALL_TIME_START = '2008-01-01T00:00:00.000Z';

// Ranges anchor to the data's own clock so a stale sync never shows an empty trailing window.
export function periodRange(period: Period, dataAsOf: string | null): PeriodRange {
  if (!dataAsOf) return {};
  const to = new Date(dataAsOf);
  if (Number.isNaN(to.getTime())) return {};
  const end = to.toISOString();
  if (period === 'all') return { from: ALL_TIME_START, to: end };
  const option = periodOption(period);
  if (option.rolling) {
    const from = new Date(to);
    from.setUTCDate(from.getUTCDate() - option.days);
    return { from: from.toISOString(), to: end };
  }
  const from = new Date(Date.UTC(to.getUTCFullYear(), to.getUTCMonth(), to.getUTCDate()));
  if (period === 'this_week') from.setUTCDate(from.getUTCDate() - ((from.getUTCDay() + 6) % 7));
  else if (period === 'this_month') from.setUTCDate(1);
  return { from: from.toISOString(), to: end };
}

// A calendar period whose first instant is the data's own clock has no elapsed time yet. The API
// rejects an empty range, so callers answer it locally with zero activity.
export function isEmptyRange(range: PeriodRange): boolean {
  return (
    range.from !== undefined &&
    range.to !== undefined &&
    Date.parse(range.from) >= Date.parse(range.to)
  );
}

export function smallestPeriodContaining(lastActivityAt: string, dataAsOf: string | null): Period {
  const last = Date.parse(lastActivityAt);
  // Only rolling windows widen: a calendar period can be shorter than the one before it.
  const preset = PERIOD_OPTIONS.filter(option => option.rolling).find(option => {
    const from = periodRange(option.value, dataAsOf).from;
    return from !== undefined && last >= Date.parse(from);
  });
  return preset?.value ?? 'all';
}
