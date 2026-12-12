import type { Period } from '@/components/common';

import { ActivityChart } from './activity-chart';
import type { Overview } from './data';
import { NoPeriodActivity } from './display';
import { eventTotal } from './model/event-total';

interface Props {
  overview: Overview;
  period: Period;
}

export function PeriodActivity({ overview, period }: Props) {
  if (eventTotal(overview.counts) === 0 && overview.last_activity_at) {
    return (
      <NoPeriodActivity
        period={period}
        lastActivityAt={overview.last_activity_at}
        dataAsOf={overview.state.data_as_of}
      />
    );
  }
  return <ActivityChart counts={overview.counts} />;
}
