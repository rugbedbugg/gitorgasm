'use client';

import { EmptyState } from '@/components/common';
import { Button } from '@/components/ui';
import { formatDate, formatInstantRange, parseInstant } from '@/utils/time';

import type { ScoreResult, ScoreView } from '../data';
import { useLastActivity } from './use-last-activity';

interface Props {
  login: string;
  view: ScoreView;
  period: ScoreResult['period'];
  q: string;
  onShowLastYear: () => void;
}

const TITLES: Record<ScoreView, string> = {
  contributors: 'No contributor activity for these filters',
  repositories: 'No repository activity for these filters',
  teams: 'No team activity for these filters',
};

function description(period: ScoreResult['period'], lastActivity: string | null): string {
  const start = parseInstant(period.start);
  const end = parseInstant(period.end);
  if (!start || !end) return 'No activity recorded yet.';
  const last = parseInstant(lastActivity);
  const range = `No activity between ${formatInstantRange(start, end)}.`;
  return last ? `${range} The last recorded activity was on ${formatDate(last)}.` : range;
}

export function BoardEmpty({ login, view, period, q, onShowLastYear }: Props) {
  const lastActivity = useLastActivity(login);
  if (q) {
    return (
      <EmptyState
        pose="search"
        headingLevel={3}
        title="No rows match"
        description="Try a different search, or clear it to see the whole table."
      />
    );
  }
  const bounded = Boolean(period.start && period.end);
  return (
    <EmptyState
      pose="search"
      headingLevel={3}
      title={TITLES[view]}
      description={description(period, lastActivity)}
      action={
        bounded && (
          <Button variant="outline" onClick={onShowLastYear}>
            Show last 12 months
          </Button>
        )
      }
    />
  );
}
