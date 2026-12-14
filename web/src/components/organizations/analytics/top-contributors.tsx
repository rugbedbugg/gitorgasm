import { BarList, EmptyState, SectionCard } from '@/components/common';
import { AFTER_FIRST_SYNC, NO_ACTIVITY_THIS_PERIOD } from '@/lib/copy';

import type { Overview } from './data';
import { eventsLabel, toTopContributorItems } from './model';

interface Props {
  login: string;
  overview: Overview;
}

export function TopContributors({ login, overview }: Props) {
  const items = toTopContributorItems(login, overview);

  return (
    <SectionCard
      title="Top contributors"
      description="Ranked by contributions in this period."
      className="min-w-0 self-start"
    >
      {items.length ? (
        <BarList items={items} valueLabel={eventsLabel} />
      ) : (
        <EmptyState
          pose="sleep"
          headingLevel={3}
          compact
          title="No contributors in this period"
          description={overview.from ? NO_ACTIVITY_THIS_PERIOD : AFTER_FIRST_SYNC}
        />
      )}
    </SectionCard>
  );
}
