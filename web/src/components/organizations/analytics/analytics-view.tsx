'use client';

import { isOrganizationMissing } from '@/api';
import {
  PageBody,
  PageHeader,
  PageSkeleton,
  PeriodSelect,
  SectionCard,
  usePeriod,
} from '@/components/common';

import { isReadDenied, ReadError } from '../feedback';
import { processingProgress, usePublicationRefetch, useSyncStatus } from '../sync';
import { ActivityBreakdown } from './activity-breakdown';
import { AnalyticsStats } from './analytics-stats';
import { useOverview } from './data';
import { DataStatus, PeriodLabel } from './display';
import { PeriodActivity } from './period-activity';
import { TopContributors } from './top-contributors';
import { usePeriodFallback } from './use-period-fallback';

interface Props {
  login: string;
}

export function AnalyticsView({ login }: Props) {
  const [period] = usePeriod();
  const overview = useOverview(login, period);
  const sync = useSyncStatus(login);
  usePublicationRefetch(sync.isError ? undefined : sync.data, overview.refetch);
  // A failed status read must not leave stale queue state on screen.
  const processing = processingProgress(sync.isError ? undefined : sync.data);
  const data = isReadDenied(overview.error) ? undefined : overview.data;
  usePeriodFallback(data);

  return (
    <PageBody>
      <PageHeader
        title="Analytics"
        description={
          isOrganizationMissing(overview.error) ? undefined : 'Activity across your organization.'
        }
        actions={<PeriodSelect />}
        meta={data && <PeriodLabel from={data.from} to={data.to} />}
      />
      {overview.isPending && <PageSkeleton />}
      {overview.isError && (
        <ReadError
          error={overview.error}
          subject="activity"
          org={login}
          retrying={overview.isFetching}
          onRetry={() => void overview.refetch()}
        />
      )}
      {data && (
        <>
          {sync.isError && (
            <ReadError
              error={sync.error}
              subject="sync status"
              org={login}
              retrying={sync.isFetching}
              onRetry={() => void sync.refetch()}
            />
          )}
          <DataStatus login={login} state={data.state} processing={processing} />
          <AnalyticsStats overview={data} />
          <div className="grid gap-6 lg:grid-cols-3">
            <SectionCard
              title="Activity"
              description="Contributions by type in this period. Bots are included."
              className="lg:col-span-2"
            >
              <PeriodActivity overview={data} period={period} accessibleTable={false} />
            </SectionCard>
            <TopContributors login={login} overview={data} />
          </div>
          <SectionCard title="Breakdown" description="Every recorded activity type in this period.">
            <ActivityBreakdown counts={data.counts} />
          </SectionCard>
        </>
      )}
    </PageBody>
  );
}
