import { queryOptions } from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import { request } from '@/api';
import type { QueryParams } from '@/api/transport';
import type { PeriodRange, PerPage } from '@/components/common';
import { apiRoutes, createQueryKeys } from '@/lib';

import { contributorSchema, heatmapSchema } from './schemas';

export const contributorKeys = createQueryKeys('contributor');
export const heatmapKeys = createQueryKeys('contributor-heatmap');

interface Paging {
  page: number;
  perPage: PerPage;
}

const contributorPath = (login: string, userID: string) =>
  `${apiRoutes.org(login)}/contributors/${encodeURIComponent(userID)}`;

export function contributorQueryOptions(
  login: string,
  userID: string,
  range: PeriodRange,
  { page, perPage }: Paging,
  client?: AxiosInstance
) {
  const url = contributorPath(login, userID);
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: contributorKeys.detail(url, { ...range, page, perPage }),
    queryFn: ({ signal }) =>
      request({
        url,
        params: {
          ...range,
          page,
          per_page: perPage,
        } satisfies QueryParams<'/v1/organizations/{login}/contributors/{userID}'>,
        signal,
        schema: contributorSchema,
        client,
      }),
    retry: false,
  });
}

// start opens the window at the selected period's first day; the server picks a year without it.
export function heatmapQueryOptions(
  login: string,
  userID: string,
  start?: string,
  client?: AxiosInstance
) {
  const url = contributorPath(login, userID);
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: [...heatmapKeys.detail(url), start ?? null] as const,
    queryFn: ({ signal }) =>
      request({
        url: `${url}/heatmap`,
        params: (start
          ? { start }
          : {}) satisfies QueryParams<'/v1/organizations/{login}/contributors/{userID}/heatmap'>,
        signal,
        schema: heatmapSchema,
        client,
      }),
    retry: false,
  });
}
