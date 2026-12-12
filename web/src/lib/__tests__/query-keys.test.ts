import { QueryClient } from '@tanstack/react-query';
import { describe, expect, it } from 'vitest';

import { createQueryKeys } from '../query';

const keys = createQueryKeys('overview');

describe('createQueryKeys', () => {
  it('puts request inputs after the id', () => {
    expect(keys.detail('acme')).toEqual(['overview', 'detail', 'acme']);
    expect(keys.detail('acme', { from: 'a' })).toEqual([
      'overview',
      'detail',
      'acme',
      { from: 'a' },
    ]);
  });

  it('reads every variant of one detail by its id, and no other id', () => {
    const client = new QueryClient();
    client.setQueryData(keys.detail('acme', { from: 'a' }), 1);
    client.setQueryData(keys.detail('acme', { from: 'b' }), 2);
    client.setQueryData(keys.detail('acme-labs', { from: 'a' }), 3);
    client.setQueryData(keys.list({ login: 'acme' }), 4);
    const values = client.getQueriesData({ queryKey: keys.detail('acme') }).map(([, v]) => v);
    expect(values.sort()).toEqual([1, 2]);
  });
});
