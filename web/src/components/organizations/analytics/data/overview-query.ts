import { queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import type { PeriodRange } from '@/components/common';
import { apiRoutes, createQueryKeys } from '@/lib';

import { overviewSchema } from './schemas';

export const overviewKeys = createQueryKeys('analytics-overview');

export function overviewQueryOptions(login: string, range: PeriodRange, client?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: overviewKeys.detail(login, range),
    queryFn: ({ signal }) =>
      request({
        url: `${apiRoutes.org(login)}/analytics/overview`,
        params: { ...range } satisfies QueryParams<'/v1/organizations/{login}/analytics/overview'>,
        signal,
        schema: overviewSchema,
        client,
      }),
    retry: false,
  });
}
