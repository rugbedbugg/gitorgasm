'use client';

import { isOrganizationMissing } from '@/api';
import {
  ErrorState,
  PageBody,
  PageHeader,
  PageSkeleton,
  PeriodSelect,
  Timestamp,
  usePeriod,
  UserAvatar,
} from '@/components/common';
import { useSetCrumbTitle } from '@/components/shell';
import { LinkButton } from '@/components/ui';
import { githubUserUrl } from '@/lib/github';
import { displayLogin } from '@/utils/text';

import { DataStatus, PeriodLabel } from '../analytics/display';
import { isReadDenied, ReadError } from '../feedback';
import { ContributorProfile } from './contributor-profile';
import { useContributor } from './data';

interface Props {
  login: string;
  userID: string;
}

export function ContributorView({ login, userID }: Props) {
  const [period] = usePeriod();
  const { profile, data, heatmap, completeDays, validID } = useContributor(login, userID, period);
  const first = isReadDenied(profile.error) ? undefined : data;
  useSetCrumbTitle(first ? displayLogin(first.user_login, first.user_id) : null);

  return (
    <PageBody>
      <PageHeader
        title={
          first ? (
            <span className="flex items-center gap-3">
              <UserAvatar login={first.user_login} githubId={first.user_id} size="lg" />
              {displayLogin(first.user_login, first.user_id)}
            </span>
          ) : (
            'Contributor'
          )
        }
        description={isOrganizationMissing(profile.error) ? undefined : 'Contributor activity'}
        actions={
          <>
            <PeriodSelect />
            {first && (
              <LinkButton external variant="outline" href={githubUserUrl(first.user_login)}>
                View on GitHub
              </LinkButton>
            )}
          </>
        }
        // All time is requested from the server's history floor, not this person's first day. While
        // the all-time read loads, the retained data still belongs to the previous period's label.
        meta={
          first &&
          (period === 'all' && !profile.isPlaceholderData ? (
            <span>All time</span>
          ) : (
            <PeriodLabel from={first.from} to={first.to} />
          ))
        }
      />
      {first?.last_activity_at && (
        <p className="text-sm text-muted-foreground">
          Last recorded activity <Timestamp value={first.last_activity_at} />
        </p>
      )}
      {!validID ? (
        <ErrorState
          pose="shrug"
          title="This contributor link isn't valid"
          description="Open a contributor from Analytics instead."
        />
      ) : (
        <>
          {profile.isPending && <PageSkeleton height="h-40" />}
          {profile.isError && !first && (
            <ReadError
              error={profile.error}
              subject="contributor activity"
              org={login}
              retrying={profile.isFetching}
              onRetry={() => void profile.refetch()}
            />
          )}
          {first && (
            <>
              <DataStatus state={first.state} />
              <ContributorProfile
                login={login}
                profile={first}
                heatmap={heatmap}
                completeDays={completeDays}
              />
            </>
          )}
        </>
      )}
    </PageBody>
  );
}
