import { useState } from 'react';

import type { TableSort } from '@/components/common';

import type { ScoreRow } from '../data';

// The leader of a filtered board is page 1's first row only in rank order. Other sorts and pages
// reuse that leader so bars stay comparable, and never scale below the rows on screen.
export function useTopScore(
  scope: string,
  sort: Pick<TableSort, 'key' | 'order'>,
  page: number,
  rows: ScoreRow[]
): number {
  const [cached, setCached] = useState<{ scope: string; score: number } | null>(null);
  const rankOrder = sort.key === 'rank' && sort.order === 'asc';
  const leader = rankOrder && page === 1 ? rows[0]?.score : undefined;
  if (leader !== undefined && (cached?.scope !== scope || cached.score !== leader)) {
    setCached({ scope, score: leader });
  }
  const known = leader ?? (cached?.scope === scope ? cached.score : 0);
  return Math.max(0, known, ...rows.map(row => row.score));
}
