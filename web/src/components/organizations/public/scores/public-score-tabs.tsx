'use client';

import {
  EmptyState,
  Pagination,
  SearchField,
  TableToolbar,
  useSearchParam,
  type PerPage,
  type TableSort,
} from '@/components/common';
import { Badge, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui';
import { formatCount } from '@/utils/number';

import { ScoreBoard } from '../../scores/results/score-board';
import { useTopScore } from '../../scores/results/use-top-score';
import type { PublicScores } from '../data';
import type { PublicScoreView } from './types';

const VIEWS: { value: PublicScoreView; label: string }[] = [
  { value: 'contributors', label: 'Contributors' },
  { value: 'repositories', label: 'Repositories' },
];

interface Props {
  login: string;
  result: PublicScores;
  view: PublicScoreView;
  q: string;
  sort: TableSort;
  onViewChange: (view: PublicScoreView) => void;
  onPageChange: (page: number) => void;
  onPerPageChange: (perPage: PerPage) => void;
}

export function PublicScoreTabs({
  login,
  result,
  view,
  q,
  sort,
  onViewChange,
  onPageChange,
  onPerPageChange,
}: Props) {
  const search = useSearchParam();
  const scope = [login, view, q].join('|');
  const topScore = useTopScore(scope, sort, result.page.page, result.data);

  return (
    <Tabs
      value={view}
      onValueChange={next => onViewChange(VIEWS.find(item => item.value === next)?.value ?? view)}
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
        {/* An empty board offers no search over nothing, unless a search made it empty. */}
        {(result.data.length > 0 || q || search.text) && (
          <TableToolbar>
            <SearchField
              label="Find in table"
              value={search.text}
              updating={search.pending}
              onChange={search.setText}
              onClear={search.clear}
            />
          </TableToolbar>
        )}
        <ScoreBoard
          login={login}
          view={view}
          rows={result.data}
          topScore={topScore}
          sort={sort}
          mode="public"
          empty={
            <EmptyState
              pose="search"
              headingLevel={3}
              title={q ? 'No matches' : 'No scored activity in the last 30 days'}
            />
          }
        />
        {result.page.total_pages > 0 && (
          <Pagination
            info={result.page}
            onPageChange={onPageChange}
            onPerPageChange={onPerPageChange}
          />
        )}
      </TabsContent>
    </Tabs>
  );
}
