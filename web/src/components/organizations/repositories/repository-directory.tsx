'use client';

import {
  LoadingRows,
  Pagination,
  SearchField,
  SectionCard,
  TableToolbar,
  usePageParams,
  useSearchParam,
} from '@/components/common';

import { ReadError } from '../feedback';
import type { SyncStatus } from '../sync';
import { RepositoryEmpty } from './repository-empty';
import { RepositoryFilters } from './repository-filters';
import { RepositoryTable } from './repository-table';
import { repositoryRequest } from './repository-url';
import { useRepositories } from './use-repositories';
import { useRepositoryFilters } from './use-repository-filters';

interface Props {
  login: string;
  status: SyncStatus | undefined;
}

export function RepositoryDirectory({ login, status }: Props) {
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const search = useSearchParam();
  const filters = useRepositoryFilters();
  const { sort, order } = filters.sort;
  const repositories = useRepositories(
    login,
    repositoryRequest({
      page,
      per_page: perPage,
      q: search.q,
      sort,
      order,
      visibility: filters.visibility,
      kind: filters.kind,
    }),
    status ? status.succeeded_at : undefined
  );
  const data = !repositories.isError ? repositories.data : undefined;
  const updating = search.pending || repositories.isFetching || repositories.isPlaceholderData;

  return (
    <SectionCard title="Repository list">
      <div className="space-y-6">
        <TableToolbar>
          <SearchField
            label="Search repositories"
            value={search.text}
            updating={updating && !repositories.isPending}
            onChange={search.setText}
            onClear={search.clear}
          />
          <RepositoryFilters
            visibility={filters.visibility}
            kind={filters.kind}
            onVisibilityChange={filters.setVisibility}
            onKindChange={filters.setKind}
          />
        </TableToolbar>
        {repositories.isPending && <LoadingRows columns={3} />}
        {repositories.isError && (
          <ReadError
            error={repositories.error}
            subject="repositories"
            org={login}
            retrying={repositories.isFetching}
            onRetry={() => void repositories.refetch()}
          />
        )}
        {data?.data.length ? (
          <RepositoryTable
            repositories={data.data}
            mode="private"
            sort={{ key: sort, order, onSortChange: filters.sort.setSort }}
            info={data.page}
            onPageChange={setPage}
            onPerPageChange={setPerPage}
          />
        ) : data && data.page.total_pages > 0 ? (
          // A page past the end only needs the pager to correct itself.
          <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
        ) : (
          data &&
          !repositories.isPlaceholderData && (
            <RepositoryEmpty
              login={login}
              searching={
                search.q.trim().length > 0 || filters.visibility !== 'all' || filters.kind !== 'all'
              }
              status={status}
            />
          )
        )}
      </div>
    </SectionCard>
  );
}
