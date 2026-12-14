import { DataTable, type Column } from '@/components/common';
import { formatCount } from '@/utils/number';

import type { Counts } from './data';
import { COUNT_LABELS } from './model/count-labels';
import { eventTotal } from './model/event-total';

type Kind = keyof Counts;

interface Row {
  kind: Kind;
  count: number;
  share: string;
}

const columns: Column<Row>[] = [
  { id: 'kind', header: 'Activity', cell: row => COUNT_LABELS[row.kind] },
  { id: 'count', header: 'Contributions', align: 'end', cell: row => formatCount(row.count) },
  { id: 'share', header: 'Share', align: 'end', cell: row => row.share },
];

export function ActivityBreakdown({ counts }: { counts: Counts }) {
  const total = eventTotal(counts);
  const rows: Row[] = (Object.keys(COUNT_LABELS) as Kind[]).map(kind => ({
    kind,
    count: counts[kind],
    share: total === 0 ? '—' : `${((counts[kind] / total) * 100).toFixed(1)}%`,
  }));
  return (
    <DataTable
      caption="Contributions by type"
      columns={columns}
      rows={rows}
      getKey={row => row.kind}
    />
  );
}
