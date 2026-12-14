import {
  DataTable,
  EmptyState,
  ExternalLink,
  Pagination,
  SectionCard,
  usePageParams,
  type Column,
} from '@/components/common';
import { AFTER_FIRST_SYNC, NO_ACTIVITY_THIS_PERIOD } from '@/lib/copy';
import { githubRepositoryUrl } from '@/lib/github';
import { formatCount } from '@/utils/number';

import { eventTotal } from '../analytics';
import type { Contributor, Repository } from './data';

interface Props {
  repositories: Contributor['repositories'];
  collected: boolean;
}

const columns: Column<Repository>[] = [
  {
    id: 'repository',
    header: 'Repository',
    className: 'max-w-64 wrap-anywhere',
    cell: repository => (
      <ExternalLink
        href={githubRepositoryUrl(repository.full_name)}
        aria-label={`Open ${repository.full_name} on GitHub`}
        title={repository.full_name}
      >
        {repository.name}
      </ExternalLink>
    ),
  },
  {
    id: 'events',
    header: 'Contributions',
    align: 'end',
    cell: repository => formatCount(eventTotal(repository.counts)),
  },
  {
    id: 'additions',
    header: 'Lines added',
    align: 'end',
    cell: repository => formatCount(repository.additions),
  },
  {
    id: 'deletions',
    header: 'Lines removed',
    align: 'end',
    cell: repository => formatCount(repository.deletions),
  },
];

export function ProfileRepositories({ repositories, collected }: Props) {
  const { setPage, setPerPage } = usePageParams();
  return (
    <SectionCard title="Repositories">
      <div className="space-y-4">
        <DataTable
          caption="Contributions and line changes by repository in this period"
          columns={columns}
          rows={repositories.data}
          getKey={repository => String(repository.repository_id)}
          empty={
            <EmptyState
              pose="sleep"
              headingLevel={3}
              compact
              title="No repository activity"
              description={collected ? NO_ACTIVITY_THIS_PERIOD : AFTER_FIRST_SYNC}
            />
          }
        />
        {repositories.page.total_pages > 0 && (
          <Pagination
            info={repositories.page}
            onPageChange={setPage}
            onPerPageChange={setPerPage}
          />
        )}
      </div>
    </SectionCard>
  );
}
