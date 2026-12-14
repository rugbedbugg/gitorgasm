'use client';

import { Notice, Pagination, SearchField, TableToolbar, useSearchParam } from '@/components/common';
import { Badge, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui';
import { formatCount } from '@/utils/number';
import { formatInstantRange, parseInstant } from '@/utils/time';

import { canonical, type ScoreResult, type ScoreView } from '../data';
import { BoardEmpty } from './board-empty';
import { ScoreBoard } from './score-board';
import type { BoardControls } from './types';
import { useTopScore } from './use-top-score';

const VIEWS: { value: ScoreView; label: string }[] = [
  { value: 'contributors', label: 'Contributors' },
  { value: 'repositories', label: 'Repositories' },
  { value: 'teams', label: 'Teams' },
];

interface Props {
  login: string;
  result: ScoreResult;
  controls: BoardControls;
}

// Teams are listed even when idle, so a page of idle teams says so instead of contradicting the
// other tabs. A zero score alone is not idleness: rules can award no points for counted events.
// Search and paging narrow the rows, so the notice speaks only for the teams shown.
function idleTeamsRange(view: ScoreView, result: ScoreResult): string | null {
  if (view !== 'teams' || result.data.length === 0) return null;
  const start = parseInstant(result.period.start);
  const end = parseInstant(result.period.end);
  const idle = result.data.every(
    row => row.score === 0 && Object.values(row.counts).every(count => count === 0)
  );
  if (!start || !end || !idle) return null;
  return formatInstantRange(start, end);
}

export function ScoreTabs({ login, result, controls }: Props) {
  const { view, q, sort, applied } = controls;
  const search = useSearchParam();
  const scope = [view, q, applied ? canonical(applied) : ''].join('|');
  const topScore = useTopScore(scope, sort, result.page.page, result.data);
  const idleRange = idleTeamsRange(view, result);
  return (
    <Tabs
      value={view}
      onValueChange={next =>
        controls.onViewChange(VIEWS.find(v => v.value === next)?.value ?? view)
      }
    >
      <TabsList>
        {VIEWS.map(item => (
          <TabsTrigger key={item.value} value={item.value}>
            {item.label}
            <Badge variant="secondary" className="tabular">
              {formatCount(result.totals[item.value])}
            </Badge>
          </TabsTrigger>
        ))}
      </TabsList>
      <TabsContent value={view} className="space-y-3 pt-2">
        <TableToolbar>
          <SearchField
            label="Find in table"
            value={search.text}
            updating={search.pending}
            onChange={search.setText}
            onClear={search.clear}
          />
        </TableToolbar>
        {idleRange && (
          <Notice tone="info">
            The teams shown recorded no activity between {idleRange}. They are listed with zero
            scores.
          </Notice>
        )}
        <ScoreBoard
          login={login}
          view={view}
          rows={result.data}
          topScore={topScore}
          sort={sort}
          mode="private"
          empty={
            <BoardEmpty
              login={login}
              view={view}
              period={result.period}
              q={q}
              onShowLastYear={controls.onShowLastYear}
            />
          }
        />
        {result.page.total_pages > 0 && (
          <Pagination
            info={result.page}
            onPageChange={controls.onPageChange}
            onPerPageChange={controls.onPerPageChange}
          />
        )}
      </TabsContent>
    </Tabs>
  );
}
