'use client';

import { Bar, BarChart, CartesianGrid, LabelList, XAxis, YAxis } from 'recharts';

import { DataTable, type Column } from '@/components/common';
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from '@/components/ui';
import { formatCount } from '@/utils/number';

import type { Counts } from './data';
import { COUNT_LABELS } from './model/count-labels';
import { eventTotal } from './model/event-total';

type Kind = keyof Counts;

const chartConfig = {
  count: { label: 'Contributions', color: 'var(--chart-1)' },
} satisfies ChartConfig;

interface Row {
  kind: Kind;
  label: string;
  count: number;
}

const columns: Column<Row>[] = [
  { id: 'kind', header: 'Activity', cell: row => row.label },
  { id: 'count', header: 'Contributions', cell: row => formatCount(row.count), align: 'end' },
];

interface Props {
  counts: Counts;
  // Off where a visible table on the page already carries the same numbers.
  accessibleTable?: boolean;
}

export function ActivityChart({ counts, accessibleTable = true }: Props) {
  const rows: Row[] = (Object.keys(COUNT_LABELS) as Kind[]).map(kind => ({
    kind,
    label: COUNT_LABELS[kind],
    count: counts[kind],
  }));

  // With nothing to measure, a 0-0 scale and empty ticks are noise.
  const empty = eventTotal(counts) === 0;

  return (
    <div className="min-w-0">
      {/* The table below, or the page's visible breakdown, carries the same numbers for assistive tech. */}
      <ChartContainer config={chartConfig} aria-hidden="true" className="aspect-auto h-80 w-full">
        <BarChart
          accessibilityLayer={false}
          data={rows}
          layout="vertical"
          margin={{ left: 4, right: 40 }}
        >
          <CartesianGrid horizontal={false} />
          {!empty && (
            <YAxis dataKey="label" type="category" tickLine={false} axisLine={false} width={132} />
          )}
          {!empty && <XAxis dataKey="count" type="number" allowDecimals={false} tickLine={false} />}
          <ChartTooltip cursor={false} content={<ChartTooltipContent />} />
          <Bar dataKey="count" fill="var(--color-count)" radius={4}>
            <LabelList
              dataKey="count"
              position="right"
              className="fill-muted-foreground"
              formatter={(value: unknown) => formatCount(Number(value))}
            />
          </Bar>
        </BarChart>
      </ChartContainer>
      {/* The table's scroll container would be a 1px scroll region that axe flags as unfocusable. */}
      {accessibleTable && (
        <div className="sr-only [&_[data-slot=table-container]]:overflow-visible">
          <DataTable
            caption="Contributions by type"
            columns={columns}
            rows={rows}
            getKey={row => row.kind}
          />
        </div>
      )}
    </div>
  );
}
