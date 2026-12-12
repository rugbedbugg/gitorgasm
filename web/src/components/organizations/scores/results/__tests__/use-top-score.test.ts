import { renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import type { ScoreRow } from '../../data';
import { useTopScore } from '../use-top-score';

const rows = (...scores: number[]) => scores.map(score => ({ score }) as ScoreRow);
const rank = { key: 'rank', order: 'asc' } as const;

interface Props {
  scope: string;
  sort: { key: string; order: 'asc' | 'desc' };
  page: number;
  data: ScoreRow[];
}

function track(initial: Props) {
  return renderHook((p: Props) => useTopScore(p.scope, p.sort, p.page, p.data), {
    initialProps: initial,
  });
}

describe('useTopScore', () => {
  it('keeps the rank-order leader across later pages', () => {
    const hook = track({ scope: 'a', sort: rank, page: 1, data: rows(120.5, 80) });
    expect(hook.result.current).toBe(120.5);
    hook.rerender({ scope: 'a', sort: rank, page: 2, data: rows(40, 10) });
    expect(hook.result.current).toBe(120.5);
  });

  it('keeps the known leader when the same board is sorted another way', () => {
    const hook = track({ scope: 'a', sort: rank, page: 1, data: rows(90, 50) });
    hook.rerender({
      scope: 'a',
      sort: { key: 'lines', order: 'desc' },
      page: 1,
      data: rows(5, 50),
    });
    expect(hook.result.current).toBe(90);
  });

  it.each([
    [{ key: 'name', order: 'asc' as const }, rows(10, 60, 20)],
    [{ key: 'rank', order: 'desc' as const }, rows(3, 7, 60)],
    [{ key: 'commits', order: 'desc' as const }, rows(10, 60, 20)],
  ])('never scales below the rows on screen for %o', (sort, data) => {
    const hook = track({ scope: 'fresh', sort, page: 1, data });
    expect(hook.result.current).toBe(60);
    for (const row of data) expect(row.score / hook.result.current).toBeLessThanOrEqual(1);
  });

  it('drops a leader from another filter', () => {
    const hook = track({ scope: 'a', sort: rank, page: 1, data: rows(500) });
    hook.rerender({ scope: 'b', sort: { key: 'name', order: 'asc' }, page: 2, data: rows(4, 8) });
    expect(hook.result.current).toBe(8);
  });

  it('returns zero for an empty board', () => {
    expect(track({ scope: 'a', sort: rank, page: 1, data: [] }).result.current).toBe(0);
  });
});
