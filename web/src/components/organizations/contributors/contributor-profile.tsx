import { EmptyState } from '@/components/common';
import { Skeleton } from '@/components/ui';

import { isReadDenied, ReadError } from '../feedback';
import { ActivityHeatmap } from './activity-heatmap';
import { ContributorStats } from './contributor-stats';
import type { Contributor, HeatmapQuery } from './data';
import { ProfileRepositories } from './profile-repositories';

interface Props {
  login: string;
  profile: Contributor;
  heatmap: HeatmapQuery;
  completeDays: boolean;
}

export function ContributorProfile({ login, profile, heatmap, completeDays }: Props) {
  return (
    <>
      <ContributorStats profile={profile} />
      {!completeDays && (
        <EmptyState
          pose="sleep"
          headingLevel={3}
          compact
          title="No complete days yet"
          description="Daily activity counts whole UTC days. This period has none before the latest sync."
        />
      )}
      {completeDays && heatmap.isPending && <Skeleton className="h-48" />}
      {completeDays && heatmap.isError && (
        <ReadError
          error={heatmap.error}
          subject="daily activity"
          org={login}
          retrying={heatmap.isFetching}
          onRetry={() => void heatmap.refetch()}
        />
      )}
      {completeDays && heatmap.data && !isReadDenied(heatmap.error) && (
        <ActivityHeatmap heatmap={heatmap.data} />
      )}
      <ProfileRepositories repositories={profile.repositories} collected={!!profile.from} />
    </>
  );
}
