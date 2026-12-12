import { parseUtcDay } from '@/utils/time';

import type { MonthLabel } from './types';

export const LEVELS = ['bg-chart-track', 'bg-chart-1/30', 'bg-chart-1/60', 'bg-chart-1'] as const;

export function intensity(count: number, maximum: number): string {
  if (!count) return LEVELS[0];
  if (count <= maximum / 3) return LEVELS[1];
  if (count <= (maximum * 2) / 3) return LEVELS[2];
  return LEVELS[3];
}

// Heatmap days are server UTC buckets, so their month must not shift to the local zone.
const monthFormat = new Intl.DateTimeFormat('en-US', { month: 'short', timeZone: 'UTC' });

export function firstWeekday(day: string): number {
  return parseUtcDay(day)?.getUTCDay() ?? 0;
}

// One label per column where a new month starts, read from the first day in that column.
export function monthLabels(days: readonly { date: string }[]): MonthLabel[] {
  const start = days[0];
  if (!start) return [];
  const offset = firstWeekday(start.date);
  const columns = Math.ceil((days.length + offset) / 7);
  const labels: MonthLabel[] = [];
  let previous = '';
  for (let column = 0; column < columns; column++) {
    const day = parseUtcDay(days[Math.max(0, column * 7 - offset)]?.date ?? '');
    const label = day ? monthFormat.format(day) : '';
    if (label !== previous) labels.push({ column, label });
    previous = label;
  }
  // A partial first month next to the second label would overlap it.
  const [firstLabel, secondLabel] = labels;
  if (firstLabel && secondLabel && secondLabel.column - firstLabel.column < 3) labels.shift();
  return labels;
}
