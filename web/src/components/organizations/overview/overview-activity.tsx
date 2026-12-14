import { BarList, SectionCard, type Period } from '@/components/common';
import { LinkButton } from '@/components/ui';
import { NO_ACTIVITY_THIS_PERIOD } from '@/lib/copy';
import { routes } from '@/lib/routes';

import { eventsLabel, PeriodActivity, toTopContributorItems, type Overview } from '../analytics';

interface Props {
  login: string;
  overview: Overview;
  period: Period;
}

export function OverviewActivity({ login, overview, period }: Props) {
  const org = routes.org(login);
  const top = toTopContributorItems(login, overview, 5);

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <SectionCard
        title="Activity"
        className="min-w-0 lg:col-span-2"
        footer={
          <LinkButton variant="outline" size="sm" href={org.analytics}>
            Open analytics
          </LinkButton>
        }
      >
        <PeriodActivity overview={overview} period={period} />
      </SectionCard>
      <SectionCard
        title="Top contributors"
        className="min-w-0 self-start"
        footer={
          <LinkButton variant="outline" size="sm" href={org.scores}>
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
    </div>
  );
}
