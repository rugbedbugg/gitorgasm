import { parseAsStringLiteral } from 'nuqs/server';

import {
  pageNumber,
  pageParsers,
  searchParsers,
  sortParsers,
  type PerPage,
} from '@/components/common';

import type { MemberRole } from '../data/types';
import type { MemberParams } from '../data/use-member-directory';

// Owners sort before members. The server breaks ties by login.
export const MEMBER_SORTS = ['role', 'login'] as const;
export const MEMBER_SORT_DEFAULT = { key: 'role', order: 'asc' } as const;
export const ROLES = ['all', 'member', 'admin'] as const satisfies readonly MemberRole[];

// The people page reads these on the server too, so its prefetch matches the client's request.
export const memberUrlParsers = {
  ...pageParsers,
  ...searchParsers,
  ...sortParsers(MEMBER_SORTS, MEMBER_SORT_DEFAULT),
  role: parseAsStringLiteral(ROLES).withDefault('all'),
};

interface MemberUrl {
  page: number;
  per_page: PerPage;
  q: string;
  sort: (typeof MEMBER_SORTS)[number];
  order: 'asc' | 'desc';
  role: (typeof ROLES)[number];
}

export function memberRequest(url: MemberUrl): MemberParams {
  return {
    ...(url.role !== 'all' ? { role: url.role } : {}),
    sort: url.sort,
    order: url.order,
    page: pageNumber(url.page),
    per_page: url.per_page,
    ...(url.q ? { q: url.q } : {}),
  };
}
