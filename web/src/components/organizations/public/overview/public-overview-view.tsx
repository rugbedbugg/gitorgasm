'use client';

import { ErrorState, PageBody, PageHeader, PageSkeleton, Timestamp } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { githubOrganizationUrl } from '@/lib/github';
import { routes } from '@/lib/routes';

import { PeriodLabel } from '../../analytics/display';
import { isPublicDataMissing, usePublicOrganization, usePublicOverview } from '../data';
import { PublicReadError } from '../feedback/public-read-error';
import { PublicDataNotice } from '../notice/public-data-notice';
import { ReportState } from '../report/report-state';
import { RequestReportButton } from '../report/request-report-button';
import { PublicOverviewActivity } from './public-overview-activity';
import { PublicOverviewStats } from './public-overview-stats';

export function PublicOverviewView({ login }: { login: string }) {
  const organization = usePublicOrganization(login);
  const overview = usePublicOverview(login);
  const data = overview.data;
  const missing = isPublicDataMissing(overview.error);
  const error = overview.isError && !missing ? overview.error : organization.error;
  const asOf = data?.data_as_of ?? organization.data?.data_as_of;
  const report = organization.data?.report;
  // A report for a login GitHub does not know: offer neither GitHub nor another report. A failed
  // refresh keeps the last good report, so only an overview with no data reads as not found.
  if (missing && report?.status === 'failed' && report.error_code === 'organization_not_found') {
    return (
      <PageBody>
        <PageHeader title={login} />
        <ErrorState
          pose="shrug"
          title={`No GitHub organization named ${login}`}
          description="Check the spelling, or open another organization."
          action={
            <>
              <LinkButton href={routes.organizations}>Go to dashboard</LinkButton>
              <LinkButton variant="outline" href={routes.home}>
                Home
              </LinkButton>
            </>
          }
        />
      </PageBody>
    );
  }

  return (
    <PageBody>
      <PageHeader
        title={login}
        description="Public GitHub activity from the last 30 days."
        actions={
          <>
            <LinkButton external variant="outline" href={githubOrganizationUrl(login)}>
              View on GitHub
            </LinkButton>
            {organization.data?.source === 'report' && (
              <RequestReportButton login={login} variant="outline">
                Refresh report
              </RequestReportButton>
            )}
          </>
        }
        meta={
          (data || asOf) && (
            <>
              {data && <PeriodLabel from={data.from} to={data.to} />}
              {asOf && (
                <span>
                  Data up to <Timestamp value={asOf} />
                </span>
              )}
            </>
          )
        }
      />
      {data && <PublicDataNotice login={login} source={data.source} />}
      {error && (
        <PublicReadError
          error={error}
          retrying={overview.isFetching || organization.isFetching}
          onRetry={() => {
            void overview.refetch();
            void organization.refetch();
          }}
        />
      )}
      {!error && (overview.isPending || (missing && organization.isPending)) && <PageSkeleton />}
      {!error && missing && organization.data && (
        <ReportState login={login} organization={organization.data} />
      )}
      {data && (
        <>
          <PublicOverviewStats overview={data} />
          <PublicOverviewActivity overview={data} />
        </>
      )}
    </PageBody>
  );
}
