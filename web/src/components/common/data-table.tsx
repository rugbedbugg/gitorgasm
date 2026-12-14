'use client';

import { Fragment, useState, type ReactNode } from 'react';

import {
  Table,
  TableBody,
  TableCaption,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { useIsMobile } from '@/hooks';

import { DataTableCards } from './data-table-cards';
import { DataTableRow } from './data-table-row';
import type { Column, TableSort } from './data-table-types';
import { SortHeader } from './sort-header';

interface Props<T> {
  caption: string;
  columns: Column<T>[];
  rows: T[];
  getKey(row: T): string;
  empty?: ReactNode;
  rowExpansion?: (row: T) => ReactNode;
  rowLabel?: (row: T) => string;
  sort?: TableSort;
}

export function DataTable<T>({
  caption,
  columns,
  rows,
  getKey,
  empty,
  rowExpansion,
  rowLabel,
  sort,
}: Props<T>) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const mobile = useIsMobile();
  if (rows.length === 0 && empty) return <>{empty}</>;

  const toggle = (key: string) =>
    setOpen(current => {
      const next = new Set(current);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  // A phone stacks each row into a card, so no column is clipped off-screen. Sorting stays desktop-only.
  if (mobile) {
    return (
      <DataTableCards
        caption={caption}
        columns={columns}
        rows={rows}
        getKey={getKey}
        rowExpansion={rowExpansion}
        rowLabel={rowLabel}
        sort={sort}
        open={open}
        onToggle={toggle}
      />
    );
  }

  return (
    <Table>
      <TableCaption className="sr-only">{caption}</TableCaption>
      <TableHeader>
        <TableRow>
          {rowExpansion && (
            <TableHead className="w-10">
              <span className="sr-only">Details</span>
            </TableHead>
          )}
          {columns.map(column => (
            <TableHead
              key={column.id}
              className={column.align === 'end' ? 'text-right' : ''}
              aria-sort={sortState(column, sort)}
            >
              {sort && column.sortKey ? (
                <SortHeader
                  label={column.header}
                  active={sort.key === column.sortKey}
                  order={sort.order}
                  onClick={() => select(column, sort)}
                />
              ) : (
                column.header
              )}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map(row => {
          const key = getKey(row);
          return (
            <Fragment key={key}>
              <DataTableRow
                row={row}
                rowKey={key}
                columns={columns}
                expansion={rowExpansion}
                label={rowLabel?.(row) ?? key}
                open={open.has(key)}
                onToggle={toggle}
              />
            </Fragment>
          );
        })}
      </TableBody>
    </Table>
  );
}

type SortColumn = Pick<Column<unknown>, 'sortKey' | 'sortFirst'>;

function sortState(column: SortColumn, sort: TableSort | undefined) {
  if (!sort || !column.sortKey) return undefined;
  if (sort.key !== column.sortKey) return 'none';
  return sort.order === 'asc' ? 'ascending' : 'descending';
}

function select(column: SortColumn, sort: TableSort) {
  if (!column.sortKey) return;
  if (sort.key === column.sortKey) {
    sort.onSortChange(column.sortKey, sort.order === 'asc' ? 'desc' : 'asc');
  } else {
    sort.onSortChange(column.sortKey, column.sortFirst ?? 'asc');
  }
}
