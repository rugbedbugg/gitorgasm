'use client';

import {
  CopyButton,
  DataTable,
  EmptyState,
  ExternalLink,
  FilterSelect,
  KeyValueList,
  LoadingRows,
  Pagination,
  SectionCard,
  TableToolbar,
  Timestamp,
  usePageParams,
  UserAvatar,
} from '@/components/common';
import { Button } from '@/components/ui';
import { githubUserUrl } from '@/lib/github';

import { ReadError } from '../../feedback';
import type { AuditEntry } from '../data/types';
import { useAudit } from '../data/use-audit';
import { ACTION_OPTIONS, auditActionLabel, auditTarget } from './audit-actions';
import { useAuditFilters } from './use-audit-filters';

function Details({ entry }: { entry: AuditEntry }) {
  const hasMetadata = Object.keys(entry.metadata).length > 0;
  const json = JSON.stringify(entry.metadata, null, 2);
  return (
    <div className="space-y-3">
      <KeyValueList items={[{ label: 'Request ID', value: entry.request_id ?? 'Not recorded' }]} />
      {hasMetadata && (
        <div className="flex items-start gap-2">
          <pre className="min-w-0 flex-1 overflow-x-auto rounded-lg bg-muted p-4 text-sm">
            {json}
          </pre>
          <CopyButton value={json} label="Copy event details" />
        </div>
      )}
    </div>
  );
}

function Actor({ entry }: { entry: AuditEntry }) {
  if (entry.actor_login !== null) {
    return (
      <span className="flex items-center gap-2">
        <UserAvatar
          login={entry.actor_login}
          githubId={entry.actor_github_id ?? undefined}
          size="sm"
        />
        <ExternalLink href={githubUserUrl(entry.actor_login)}>{entry.actor_login}</ExternalLink>
      </span>
    );
  }
  return entry.actor_user_id === null ? 'Not recorded' : `User #${entry.actor_user_id}`;
}

export function AuditPanel({ login }: { login: string }) {
  const { page, perPage, setPage, setPerPage } = usePageParams();
  const filters = useAuditFilters();
  const { action, order } = filters;
  const audit = useAudit(login, {
    page,
    per_page: perPage,
    ...(action !== 'all' ? { action } : {}),
    ...(order !== 'desc' ? { order } : {}),
  });
  const data = audit.data;

  return (
    <SectionCard
      title="Audit history"
      description={`Owner-only history for ${login}.`}
      footer={
        audit.isSuccess && (
          <Button
            variant="ghost"
            size="sm"
            disabled={audit.isFetching}
            onClick={() => void audit.refetch()}
          >
            Refresh
          </Button>
        )
      }
    >
      <div className="pb-4">
        <TableToolbar>
          <FilterSelect
            label="Action"
            value={action}
            options={ACTION_OPTIONS}
            onChange={filters.setAction}
          />
        </TableToolbar>
      </div>
      {audit.isPending && <LoadingRows rows={4} columns={4} />}
      {data && (
        <DataTable
          caption="Audit history"
          rows={data.data}
          getKey={entry => String(entry.id)}
          rowLabel={entry => entry.action}
          sort={{ key: 'occurred', order, onSortChange: filters.setSort }}
          empty={
            <EmptyState
              pose="search"
              headingLevel={3}
              title="No audit events"
              description={
                action === 'all'
                  ? 'Actions on this organization appear here.'
                  : 'No events match this action.'
              }
            />
          }
          rowExpansion={entry => <Details entry={entry} />}
          columns={[
            {
              id: 'action',
              header: 'Event',
              cell: entry => <span className="font-medium">{auditActionLabel(entry.action)}</span>,
            },
            {
              id: 'when',
              header: 'Occurred',
              sortKey: 'occurred',
              sortFirst: 'desc',
              cell: entry => <Timestamp value={entry.occurred_at} />,
            },
            {
              id: 'actor',
              header: 'By',
              cell: entry => <Actor entry={entry} />,
            },
            { id: 'target', header: 'Target', cell: entry => auditTarget(entry.target) },
          ]}
        />
      )}
      {data && data.page.total_pages > 0 && (
        <Pagination info={data.page} onPageChange={setPage} onPerPageChange={setPerPage} />
      )}
      {audit.isError && (
        <ReadError
          error={audit.error}
          subject="audit history"
          org={login}
          retrying={audit.isFetching}
          onRetry={() => void audit.refetch()}
        />
      )}
    </SectionCard>
  );
}
