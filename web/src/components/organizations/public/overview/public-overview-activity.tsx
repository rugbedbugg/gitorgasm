import { BarList, KeyValueList, SectionCard } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { NO_ACTIVITY_THIS_PERIOD } from '@/lib/copy';
import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';

import { COUNT_LABELS, eventsLabel, toContributorBar } from '../../analytics';
import type { PublicOverview } from '../data';

const KINDS: (keyof PublicOverview['counts'])[] = [
  'commit',
  'pr_open',
  'pr_merge',
  'review',
  'review_comment',
  'comment',
  'issue_open',
  'issue_close',
];

export function PublicOverviewActivity({ overview }: { overview: PublicOverview }) {
  const top = overview.top_contributors.map(toContributorBar);

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <SectionCard
        title="Top contributors"
        className="min-w-0"
        footer={
          <LinkButton variant="outline" size="sm" href={routes.org(overview.login).scores}>
            See all scores
          </LinkButton>
        }
      >
        {top.length ? (
          <BarList items={top} valueLabel={eventsLabel} />
        ) : (
          <p className="text-sm text-muted-foreground">{NO_ACTIVITY_THIS_PERIOD}</p>
        )}
      </SectionCard>
      <SectionCard title="Activity" className="min-w-0">
        <KeyValueList
          columns={2}
          items={KINDS.map(kind => ({
            label: COUNT_LABELS[kind],
            value: formatCount(overview.counts[kind]),
          }))}
        />
      </SectionCard>
    </div>
  );
}
