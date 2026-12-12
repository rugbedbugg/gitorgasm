import Link from 'next/link';
import { parseAsInteger, useQueryStates } from 'nuqs';

import {
  DataTable,
  EmptyState,
  LoadingRows,
  Pagination,
  SearchField,
  SectionCard,
  TableToolbar,
  usePageParams,
  UserAvatar,
  useSearchParam,
  useSortParam,
  type Column,
} from '@/components/common';
import { routes } from '@/lib';

import { ReadError } from '../../feedback';
import { useMemberDirectory } from '../data';
import { RoleFilter } from '../editor/role-filter';
import { roleLabel } from '../model';
import { MEMBER_SORT_DEFAULT, MEMBER_SORTS, memberRequest, memberUrlParsers } from './member-url';

interface Member {
  id: number;
  login: string;
  role: 'member' | 'admin';
}

function columns(org: string): Column<Member>[] {
  return [
    {
      id: 'member',
      header: 'Member',
      sortKey: 'login',
      cell: row => (
        <span className="flex items-center gap-3">
          <UserAvatar login={row.login} githubId={row.id} size="sm" />
          <Link
            href={routes.org(org).contributor(row.id)}
            prefetch={false}
            className="font-medium wrap-anywhere underline-offset-4 hover:underline"
          >
            {row.login}
          </Link>
        </span>
      ),
    },
    { id: 'role', header: 'Role', sortKey: 'role', cell: row => roleLabel(row.role) },
  ];
}

export function PeopleDirectory({ login }: { login: string }) {
  const [filters, setFilters] = useQueryStates(
    { role: memberUrlParsers.role, page: parseAsInteger },
    { history: 'replace' }
  );
  const { role } = filters;
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const search = useSearchParam();
  const { sort, order, setSort } = useSortParam(MEMBER_SORTS, MEMBER_SORT_DEFAULT);
  const query = useMemberDirectory(
    login,
    memberRequest({ role, sort, order, page, per_page: perPage, q: search.q })
  );
  const data = query.data;

  return (
    <SectionCard
      title="Members"
      description="Members from the last sync. Recent changes on GitHub can take a moment to show up."
    >
      <div className="space-y-4">
        <TableToolbar>
          <SearchField
            label="Search members"
            value={search.text}
            onChange={search.setText}
            onClear={search.clear}
          />
          <RoleFilter
            label="Role"
            value={role}
            onChange={next => void setFilters({ role: next, page: null })}
          />
        </TableToolbar>
        {query.isPending && <LoadingRows columns={2} />}
        {data && (
          <DataTable
            caption={`Members of ${login}`}
            columns={columns(login)}
            rows={data.data}
            getKey={row => String(row.id)}
            sort={{ key: sort, order, onSortChange: setSort }}
            empty={<EmptyState pose="search" title="No members match" headingLevel={3} />}
          />
        )}
        {data && data.page.total_pages > 0 && (
          <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
        )}
        {query.isError && (
          <ReadError
            error={query.error}
            subject="members"
            org={login}
            retrying={query.isFetching}
            onRetry={() => void query.refetch()}
          />
        )}
      </div>
    </SectionCard>
  );
}
