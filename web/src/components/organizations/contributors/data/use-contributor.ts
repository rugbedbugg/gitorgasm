import { keepPreviousData, useQuery } from '@tanstack/react-query';

import {
  DEFAULT_PERIOD,
  isEmptyRange,
  periodRange,
  usePageParams,
  type Period,
  type PeriodRange,
} from '@/components/common';

import { ZERO_COUNTS } from '../../analytics';
import { contributorQueryOptions, heatmapQueryOptions } from './contributor-query';
import { contributorIDSchema } from './schemas';
import type { Contributor, HeatmapQuery, ProfileQuery } from './types';

interface ContributorQueries {
  profile: ProfileQuery;
  // The profile to show: the query's data, or zero activity for an empty calendar window.
  data: Contributor | undefined;
  heatmap: HeatmapQuery;
  // False when the period holds no whole UTC day before the ingestion watermark, so no heatmap exists.
  completeDays: boolean;
  validID: boolean;
}

const DAY_MS = 86_400_000;

// An empty calendar window holds no activity; the person and the last recorded activity stay.
function emptyProfile(base: Contributor, range: PeriodRange): Contributor {
  return {
    ...base,
    from: range.from ?? null,
    to: range.to ?? null,
    counts: ZERO_COUNTS,
    additions: 0,
    deletions: 0,
    repositories: {
      data: [],
      page: { ...base.repositories.page, total_items: 0, total_pages: 0 },
    },
  };
}

// The first read has no range, so the server's default window supplies the data_as_of that anchors every other period.
export function useContributor(login: string, userID: string, period: Period): ContributorQueries {
  const enabled = contributorIDSchema.safeParse(userID).success;
  const { page, perPage } = usePageParams();
  const paging = { page, perPage };
  const base = useQuery({
    ...contributorQueryOptions(login, userID, {}, paging),
    enabled,
    placeholderData: keepPreviousData,
  });
  const anchor = base.data?.state.data_as_of ?? null;
  const range = periodRange(period, anchor);
  const empty = period !== DEFAULT_PERIOD && isEmptyRange(range);
  const ranged = useQuery({
    ...contributorQueryOptions(login, userID, range, paging),
    enabled: enabled && period !== DEFAULT_PERIOD && anchor !== null && !empty,
    placeholderData: keepPreviousData,
  });
  const profile = period === DEFAULT_PERIOD || anchor === null || empty ? base : ranged;
  const data = empty && base.data ? emptyProfile(base.data, range) : profile.data;
  // The heatmap covers the same period as the profile, opening on its first day. It counts only
  // whole UTC days before the ingestion watermark's day, and the API rejects a start on or after it.
  const start = data?.from ?? undefined;
  const watermark = data?.state.last_ingested_at;
  const completeDays =
    !start ||
    !watermark ||
    Math.floor(Date.parse(start) / DAY_MS) < Math.floor(Date.parse(watermark) / DAY_MS);
  const heatmap = useQuery({
    ...heatmapQueryOptions(login, userID, start),
    enabled: enabled && profile.isSuccess && completeDays,
    placeholderData: keepPreviousData,
  });
  return { profile, data, heatmap, completeDays, validID: enabled };
}
