import type { ReactNode } from 'react';

import { cn } from '@/lib/utils';

import { detailsIdFor, DetailsToggle } from './data-table-row';
import type { Column, SortOrder, TableSort } from './data-table-types';
import { FilterSelect } from './filter-select';

interface Props<T> {
  caption: string;
  columns: Column<T>[];
  rows: T[];
  getKey(row: T): string;
  rowExpansion?: (row: T) => ReactNode;
  rowLabel?: (row: T) => string;
  sort?: TableSort;
  open: ReadonlySet<string>;
  onToggle(key: string): void;
}

// The first column titles each card; every other column becomes a label and value line. Sortable
// columns move into one labelled select, since cards have no headers to click.
export function DataTableCards<T>({
  caption,
  columns,
  rows,
  getKey,
  rowExpansion,
  rowLabel,
  sort,
  open,
  onToggle,
}: Props<T>) {
  const [first, ...rest] = columns;
  const sortOptions = columns.flatMap(column =>
    column.sortKey
      ? (['asc', 'desc'] as const).map(order => ({
          value: `${column.sortKey}:${order}`,
          label: `${column.header}, ${order === 'asc' ? 'ascending' : 'descending'}`,
        }))
      : []
  );
  return (
    <div className="space-y-3">
      {sort && sortOptions.length > 0 && (
        <FilterSelect
          label="Sort by"
          value={`${sort.key}:${sort.order}`}
          options={sortOptions}
          onChange={value => {
            const split = value.lastIndexOf(':');
            sort.onSortChange(value.slice(0, split), value.slice(split + 1) as SortOrder);
          }}
        />
      )}
      <ul className="space-y-3" aria-label={caption}>
        {rows.map(row => {
          const key = getKey(row);
          const expanded = open.has(key);
          const detailsId = detailsIdFor(key);
          return (
            <li key={key}>
              <div className="space-y-3 rounded-2xl border bg-card p-4">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0 font-medium wrap-anywhere">{first?.cell(row)}</div>
                  {rowExpansion && (
                    <DetailsToggle
                      label={rowLabel?.(row) ?? key}
                      open={expanded}
                      detailsId={detailsId}
                      onClick={() => onToggle(key)}
                    />
                  )}
                </div>
                {rest.map(column => (
                  <div key={column.id} className="flex items-baseline justify-between gap-3">
                    <span className="text-sm text-muted-foreground">{column.header}</span>
                    <span className={cn('min-w-0 text-right', column.align === 'end' && 'tabular')}>
                      {column.cell(row)}
                    </span>
                  </div>
                ))}
                {rowExpansion && expanded && (
                  <div id={detailsId} className="border-t pt-3">
                    {rowExpansion(row)}
                  </div>
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
