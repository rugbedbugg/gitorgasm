import type { Counts } from '../data';

export function eventTotal(counts: Counts): number {
  return Object.values(counts).reduce((total, count) => total + count, 0);
}
