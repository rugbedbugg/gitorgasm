import { describe, expect, it } from 'vitest';

import { isEmptyRange, periodRange, smallestPeriodContaining } from '../period';

const asOf = '2026-12-01T00:00:00.000Z';

describe('periodRange', () => {
  it('marks a calendar period that starts at the data clock as empty', () => {
    expect(isEmptyRange(periodRange('today', asOf))).toBe(true);
    expect(isEmptyRange(periodRange('today', '2026-12-01T15:30:00.000Z'))).toBe(false);
    expect(isEmptyRange(periodRange('7d', asOf))).toBe(false);
  });

  it('anchors windows to data_as_of', () => {
    expect(periodRange('7d', asOf)).toEqual({ from: '2026-11-24T00:00:00.000Z', to: asOf });
    expect(periodRange('12m', asOf)).toEqual({ from: '2025-12-01T00:00:00.000Z', to: asOf });
  });

  it('starts calendar periods at UTC midnight with Monday weeks', () => {
    const thursday = '2026-12-03T15:30:00.000Z';
    expect(periodRange('today', thursday)).toEqual({
      from: '2026-12-03T00:00:00.000Z',
      to: thursday,
    });
    expect(periodRange('this_week', thursday)).toEqual({
      from: '2026-11-30T00:00:00.000Z',
      to: thursday,
    });
    expect(periodRange('this_month', thursday)).toEqual({
      from: '2026-12-01T00:00:00.000Z',
      to: thursday,
    });
    const sunday = '2026-12-06T08:00:00.000Z';
    expect(periodRange('this_week', sunday).from).toBe('2026-11-30T00:00:00.000Z');
  });

  it('counts twelve months as 365 days like the last365_days preset', () => {
    // 2028 is a leap year, so a calendar year back would land a day earlier.
    expect(periodRange('12m', '2028-03-01T00:00:00.000Z').from).toBe('2027-03-02T00:00:00.000Z');
  });

  it('omits from for all time and everything before the first sync', () => {
    // An omitted `from` would mean the preceding 30 days on the server.
    expect(periodRange('all', asOf)).toEqual({ from: '2008-01-01T00:00:00.000Z', to: asOf });
    expect(periodRange('90d', null)).toEqual({});
  });
});

describe('smallestPeriodContaining', () => {
  it('picks the narrowest preset that reaches the date', () => {
    expect(smallestPeriodContaining('2026-10-20T00:00:00Z', asOf)).toBe('90d');
    expect(smallestPeriodContaining('2026-11-30T00:00:00Z', asOf)).toBe('7d');
    expect(smallestPeriodContaining('2020-01-01T00:00:00Z', asOf)).toBe('all');
  });

  it('never widens to a calendar period', () => {
    expect(smallestPeriodContaining(asOf, asOf)).toBe('7d');
  });
});
