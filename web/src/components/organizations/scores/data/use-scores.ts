import { useEffect } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';

import { usePublicationRefetch, useSyncStatus } from '../../sync';
import { scoresQueryOptions } from './scores-query';
import type { ScoreRequest } from './types';
import { usePresets } from './use-presets';

export function useScores(login: string, req: ScoreRequest) {
  const client = useQueryClient();
  const sync = useSyncStatus(login);
  const board = useQuery(scoresQueryOptions(login, req));
  usePublicationRefetch(sync.isError ? undefined : sync.data, board.refetch);
  const { page, per_page, view, q, sort, order, applied } = req;
  const totalPages = board.data?.page.total_pages ?? 0;
  useEffect(() => {
    if (page < totalPages) {
      void client.prefetchQuery(
        scoresQueryOptions(login, { view, page: page + 1, per_page, q, sort, order, applied })
      );
    }
  }, [client, login, view, page, per_page, q, sort, order, applied, totalPages]);
  return { board, sync, ...usePresets(login) };
}
