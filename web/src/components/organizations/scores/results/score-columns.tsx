import Link from 'next/link';

import { ExternalLink, UserAvatar, type Column } from '@/components/common';
import type { OrgMode } from '@/components/shell/types';
import { githubUserUrl } from '@/lib/github';
import { routes } from '@/lib/routes';
import { formatCount, formatScore } from '@/utils/number';
import { displayLogin, pluralize } from '@/utils/text';

import type { ScoreRow, ScoreView } from '../data';

const NAME_HEADER: Record<ScoreView, string> = {
  contributors: 'Contributor',
  repositories: 'Repository',
  teams: 'Team',
};

export function rowName(row: ScoreRow): string {
  if ('userId' in row) return displayLogin(row.userLogin, row.userId);
  return 'repoName' in row ? row.repoName : row.teamName || row.teamSlug;
}

function Name({ login, row, mode }: { login: string; row: ScoreRow; mode: OrgMode }) {
  if ('userId' in row) {
    return (
      <span className="flex items-center gap-2">
        <UserAvatar login={rowName(row)} githubId={row.userId} size="sm" />
        {mode === 'public' ? (
          <ExternalLink href={githubUserUrl(row.userLogin)}>{rowName(row)}</ExternalLink>
        ) : (
          <Link
            className="underline underline-offset-4"
            href={routes.org(login).contributor(row.userId)}
            // Each row prefetch would be a dynamic server render; rows load on click instead.
            prefetch={false}
          >
            {rowName(row)}
          </Link>
        )}
      </span>
    );
  }
  if ('repoName' in row) return <span className="wrap-anywhere">{row.repoName}</span>;
  return (
    <span>
      {rowName(row)}
      <span className="block text-sm text-muted-foreground">
        {row.memberCount} {pluralize(row.memberCount, 'member')}
      </span>
    </span>
  );
}

function Score({ score, max }: { score: number; max: number }) {
  const width = max > 0 ? Math.max(0, (score / max) * 100) : 0;
  return (
    <span className="inline-flex items-center gap-2">
      {formatScore(score)}
      <span aria-hidden="true" className="h-1.5 w-16 overflow-hidden rounded-full bg-chart-track">
        <span className="block h-full rounded-full bg-chart-1" style={{ width: `${width}%` }} />
      </span>
    </span>
  );
}

const count = (
  id: string,
  header: string,
  sortKey: string,
  pick: (row: ScoreRow) => number
): Column<ScoreRow> => ({
  id,
  header,
  align: 'end',
  sortKey,
  sortFirst: 'desc',
  cell: row => formatCount(pick(row)),
});

export function scoreColumns(
  login: string,
  view: ScoreView,
  max: number,
  mode: OrgMode
): Column<ScoreRow>[] {
  return [
    {
      id: 'rank',
      header: 'Rank',
      sortKey: 'rank',
      cell: row => <span className="tabular">{row.rank}</span>,
    },
    {
      id: 'name',
      header: NAME_HEADER[view],
      sortKey: 'name',
      cell: row => <Name login={login} row={row} mode={mode} />,
    },
    {
      id: 'score',
      header: 'Score',
      align: 'end',
      // Rank follows score, so this column shares the rank key and starts at the best score.
      sortKey: 'rank',
      cell: row => <Score score={row.score} max={max} />,
    },
    count('commits', 'Commits', 'commits', row => row.counts.commits),
    count('prs', 'PRs', 'pull_requests', row => row.counts.pullRequests),
    count('reviews', 'Reviews', 'reviews', row => row.counts.reviews),
    count('issues', 'Issues', 'issues', row => row.counts.issues),
    {
      id: 'lines',
      header: 'Lines +/−',
      align: 'end',
      sortKey: 'lines',
      sortFirst: 'desc',
      cell: row => (
        <span className="whitespace-nowrap">
          <span className="text-success">+{formatCount(row.additions)}</span>{' '}
          <span className="text-destructive">−{formatCount(row.deletions)}</span>
        </span>
      ),
    },
  ];
}
