'use client';

import {
  EmptyState,
  FilterSelect,
  LoadingRows,
  Pagination,
  SearchField,
  SectionCard,
  TableToolbar,
  usePageParams,
  useSearchParam,
} from '@/components/common';

import { KIND_OPTIONS } from '../../repositories/repository-filters';
import { RepositoryTable } from '../../repositories/repository-table';
import { publicRepositoryRequest } from '../../repositories/repository-url';
import { useRepositoryFilters } from '../../repositories/use-repository-filters';
import { usePublicRepositories } from '../data';
import { PublicReadError } from '../feedback/public-read-error';

export function PublicRepositoryList({ login }: { login: string }) {
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const search = useSearchParam();
  const filters = useRepositoryFilters();
  const { sort, order } = filters.sort;
  const repositories = usePublicRepositories(
    login,
    publicRepositoryRequest({
      page,
      per_page: perPage,
      q: search.q,
      sort,
      order,
      kind: filters.kind,
    })
  );
  const data = repositories.data;

  return (
    <SectionCard title="Public repositories">
      <div className="space-y-6">
        <TableToolbar>
          <SearchField
            label="Search repositories"
            value={search.text}
            updating={search.pending || (repositories.isFetching && !repositories.isPending)}
            onChange={search.setText}
            onClear={search.clear}
          />
          <FilterSelect
            label="Type"
            value={filters.kind}
            options={KIND_OPTIONS}
            onChange={filters.setKind}
          />
        </TableToolbar>
        {repositories.isPending && <LoadingRows columns={4} />}
        {repositories.isError && (
          <PublicReadError
            error={repositories.error}
            retrying={repositories.isFetching}
            onRetry={() => void repositories.refetch()}
          />
        )}
        {data?.data.length ? (
          <RepositoryTable
            repositories={data.data}
            mode="public"
            sort={{ key: sort, order, onSortChange: filters.sort.setSort }}
            info={data.page}
            onPageChange={setPage}
            onPerPageChange={setPerPage}
          />
        ) : data && data.page.total_pages > 0 ? (
          // A page past the end only needs the pager to correct itself.
          <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
        ) : (
          data && (
            <EmptyState pose="search" title="No public repositories match." headingLevel={3} />
          )
        )}
      </div>
    </SectionCard>
  );
}
