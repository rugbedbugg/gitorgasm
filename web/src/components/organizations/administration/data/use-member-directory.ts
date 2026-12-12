import {
  infiniteQueryOptions,
  keepPreviousData,
  queryOptions,
  useInfiniteQuery,
  useQuery,
} from '@tanstack/react-query';
import type { AxiosInstance } from 'axios';

import type { QueryParams } from '@/api/transport';

import { adminGet } from './admin-get';
import { memberKeys } from './keys';
import { membersPageSchema } from './schemas';
import type { MemberRole } from './types';

export type MemberParams = QueryParams<'/v1/organizations/{login}/administration/members'>;

// The server orders members by login, so a page is a stable slice of the directory.
export function membersQueryOptions(login: string, params: MemberParams, axios?: AxiosInstance) {
  // eslint-disable-next-line @tanstack/query/exhaustive-deps -- the key holds every request input; the transport only picks the origin
  return queryOptions({
    queryKey: memberKeys.list({ login, ...params }),
    queryFn: context =>
      adminGet(
        { ...context, axios },
        login,
        '/members',
        membersPageSchema,
        params satisfies MemberParams
      ),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useMemberDirectory(login: string, params: MemberParams) {
  return useQuery({ ...membersQueryOptions(login, params), placeholderData: keepPreviousData });
}

// The picker scrolls through pages under its own key, so it never shares cache with the table.
export function useMemberPicker(login: string, role: MemberRole) {
  return useInfiniteQuery(
    infiniteQueryOptions({
      queryKey: memberKeys.list({ login, role, picker: true }),
      queryFn: context =>
        adminGet(context, login, '/members', membersPageSchema, {
          role,
          page: context.pageParam,
          per_page: 100,
        } satisfies MemberParams),
      initialPageParam: 1,
      getNextPageParam: last =>
        last.page.page < last.page.total_pages ? last.page.page + 1 : undefined,
      staleTime: 60_000,
      refetchOnWindowFocus: false,
      retry: false,
    })
  );
}
