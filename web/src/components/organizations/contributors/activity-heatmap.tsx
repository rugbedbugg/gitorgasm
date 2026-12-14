'use client';

import { useId, useState } from 'react';

import { EmptyState, SectionCard, UtcDay } from '@/components/common';
import { Slider } from '@/components/ui';
import { AFTER_FIRST_SYNC } from '@/lib/copy';
import { cn } from '@/lib/utils';
import { formatCount } from '@/utils/number';
import { formatUtcDay } from '@/utils/time';

import { eventsLabel } from '../analytics';
import type { Heatmap } from './data';
import { HeatmapGrid } from './heatmap-grid';
import { LEVELS } from './heatmap-layout';

interface Props {
  heatmap: Heatmap;
}

// Opening on the latest active day beats an empty trailing square.
function initialIndex(days: Heatmap['days']) {
  const active = days.findLastIndex(day => day.count > 0);
  return active === -1 ? days.length - 1 : active;
}

export function ActivityHeatmap({ heatmap }: Props) {
  const { days } = heatmap;
  const [picked, setSelected] = useState(() => initialIndex(days));
  // Derived rather than synced in an effect: a shorter series must never leave the pick out of range.
  const selected = picked < days.length ? picked : initialIndex(days);
  const labelId = useId();
  const maximum = Math.max(0, ...days.map(day => day.count));
  const day = days[selected];
  // Days are UTC buckets, so the covered range is named from them, never in the viewer's zone.
  const firstDay = days[0];
  const lastDay = days.at(-1);
  const covers =
    firstDay && lastDay
      ? ` Covers ${formatUtcDay(firstDay.date)} – ${formatUtcDay(lastDay.date)}.`
      : '';
  const valueText = (index: number) =>
    days[index] ? `${formatUtcDay(days[index].date)}: ${eventsLabel(days[index].count)}` : '';

  return (
    <SectionCard
      title="Daily activity"
      description={`Each square is one day, counted in UTC.${covers}`}
    >
      {!days.length || !day ? (
        <EmptyState
          pose="sleep"
          title="No activity yet"
          description={AFTER_FIRST_SYNC}
          headingLevel={3}
        />
      ) : (
        <div className="space-y-4">
          <HeatmapGrid days={days} maximum={maximum} selected={selected} onSelect={setSelected} />
          <div aria-hidden="true" className="flex items-center gap-1 text-xs text-muted-foreground">
            <span className="mr-1">Less</span>
            {LEVELS.map(level => (
              <span key={level} className={cn('size-3 rounded-sm', level)} />
            ))}
            <span className="ml-1">More</span>
          </div>
          <div className="max-w-md space-y-3">
            <span id={labelId} className="text-sm font-medium">
              Pick a day
            </span>
            <Slider
              aria-labelledby={labelId}
              min={0}
              max={days.length - 1}
              step={1}
              value={[selected]}
              onValueChange={value => setSelected(Array.isArray(value) ? value[0] : value)}
              getAriaValueText={(_formatted, value) => valueText(value)}
            />
            <p className="tabular">
              <UtcDay day={day.date} />: {eventsLabel(day.count)}
            </p>
          </div>
          <p className="text-sm text-muted-foreground">
            {maximum
              ? `Darker squares mean more contributions. The busiest day had ${eventsLabel(maximum)}.`
              : `No contributions in these ${formatCount(days.length)} days.`}
          </p>
        </div>
      )}
    </SectionCard>
  );
}
