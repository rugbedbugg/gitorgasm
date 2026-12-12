import { isServer, QueryClient } from '@tanstack/react-query';

import { QUERY_GC_TIME_MS, QUERY_STALE_TIME_MS } from '@/constants';

let browserQueryClient: QueryClient | undefined;

export function makeQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: QUERY_STALE_TIME_MS,
        gcTime: QUERY_GC_TIME_MS,
        retry: 1,
      },
      mutations: {
        retry: 0,
      },
    },
  });
}

export function getQueryClient() {
  if (isServer) return makeQueryClient();
  browserQueryClient ??= makeQueryClient();
  return browserQueryClient;
}

// Separate detail keys prevent an id such as "list" from matching list queries.
export function createQueryKeys<K extends string>(entity: K) {
  return {
    all: () => [entity] as const,
    lists: () => [entity, 'list'] as const,
    list: <F extends Record<string, unknown>>(filters?: F) => [entity, 'list', filters] as const,
    details: () => [entity, 'detail'] as const,
    // Request inputs go after the id, so detail(id) alone still matches every variant for prefix reads.
    detail: <P = never>(id: string | number, ...params: [] | [P]) =>
      [entity, 'detail', id, ...params] as const,
  };
}
