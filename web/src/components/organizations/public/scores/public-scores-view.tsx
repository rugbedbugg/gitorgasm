'use client';

import { PageBody, PageHeader, PageSkeleton, Timestamp, Working } from '@/components/common';

import {
  isPublicDataMissing,
  isScoresPending,
  usePublicOrganization,
  usePublicScores,
} from '../data';
import { PublicReadError } from '../feedback/public-read-error';
import { PublicDataNotice } from '../notice/public-data-notice';
import { ReportState } from '../report/report-state';
import { PublicScoreTabs } from './public-score-tabs';
import { publicScoreRequest } from './public-score-url';
import { usePublicScoreParams } from './use-public-score-params';

export function PublicScoresView({ login }: { login: string }) {
  const params = usePublicScoreParams();
  const organization = usePublicOrganization(login);
  const scores = usePublicScores(
    login,
    publicScoreRequest({
      view: params.view,
      page: params.page,
      per_page: params.perPage,
      q: params.q,
      sort: params.sort,
      order: params.order,
    })
  );
  const data = scores.data;
  const missing = isPublicDataMissing(scores.error);
  const pending = isScoresPending(scores.error);
  const error = scores.isError && !missing && !pending ? scores.error : organization.error;

  return (
    <PageBody>
      <PageHeader
        title="Scores"
        description="Public activity from the last 30 days."
        meta={
          data?.data_as_of && (
            <span>
              Data up to <Timestamp value={data.data_as_of} />
            </span>
          )
        }
      />
      {data && <PublicDataNotice login={login} source={data.source} />}
      {error && (
        <PublicReadError
          error={error}
          retrying={scores.isFetching || organization.isFetching}
          onRetry={() => {
            void scores.refetch();
            void organization.refetch();
          }}
        />
      )}
      {!error && (scores.isPending || (missing && organization.isPending)) && <PageSkeleton />}
      {!error && pending && <Working title="Calculating scores…" />}
      {!error && missing && organization.data && (
        <ReportState login={login} organization={organization.data} />
      )}
      {data && (
        <PublicScoreTabs
          login={login}
          result={data}
          view={params.view}
          q={params.q}
          sort={{ key: params.sort, order: params.order, onSortChange: params.setSort }}
          onViewChange={params.setView}
          onPageChange={params.setPage}
          onPerPageChange={params.setPerPage}
        />
      )}
    </PageBody>
  );
}
