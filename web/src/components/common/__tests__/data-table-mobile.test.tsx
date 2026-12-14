import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { DataTable } from '../data-table';
import type { Column } from '../data-table-types';

interface Row {
  id: string;
  name: string;
  stars: number;
}

const COLUMNS: Column<Row>[] = [
  { id: 'name', header: 'Repository', sortKey: 'name', cell: row => row.name },
  { id: 'stars', header: 'Stars', align: 'end', cell: row => row.stars },
];

beforeEach(() => {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches: query === '(max-width: 767px)',
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))
  );
});
afterEach(() => vi.unstubAllGlobals());

describe('DataTable on a phone', () => {
  it('stacks each row into a card with labelled values instead of a table', async () => {
    render(
      <DataTable
        caption="Repositories"
        columns={COLUMNS}
        rows={[
          { id: '1', name: 'frontend', stars: 3 },
          { id: '2', name: 'backend', stars: 12 },
        ]}
        getKey={row => row.id}
        rowLabel={row => row.name}
        rowExpansion={row => <p>Details of {row.name}</p>}
        sort={{ key: 'name', order: 'asc', onSortChange: vi.fn() }}
      />
    );
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
    const list = screen.getByRole('list', { name: 'Repositories' });
    const cards = within(list).getAllByRole('listitem');
    expect(cards).toHaveLength(2);
    expect(within(cards[0]).getByText('frontend')).toBeInTheDocument();
    expect(within(cards[0]).getByText('Stars')).toBeInTheDocument();
    expect(within(cards[0]).getByText('3')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Repository' })).not.toBeInTheDocument();

    const toggle = within(cards[1]).getByRole('button', { name: 'Show details for backend' });
    await userEvent.setup().click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const details = screen.getByText('Details of backend').parentElement!;
    expect(toggle).toHaveAttribute('aria-controls', details.id);
  });

  it('keeps sorting reachable through a labelled select', async () => {
    const onSortChange = vi.fn();
    render(
      <DataTable
        caption="Repositories"
        columns={COLUMNS}
        rows={[{ id: '1', name: 'frontend', stars: 3 }]}
        getKey={row => row.id}
        sort={{ key: 'name', order: 'asc', onSortChange }}
      />
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole('combobox', { name: 'Sort by' }));
    await user.click(await screen.findByRole('option', { name: 'Repository, descending' }));
    expect(onSortChange).toHaveBeenCalledWith('name', 'desc');
  });
});
