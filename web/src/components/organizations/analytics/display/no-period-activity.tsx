'use client';

import {
  periodOption,
  smallestPeriodContaining,
  usePeriod,
  type Period,
} from '@/components/common';
import { Button } from '@/components/ui';
import { NO_ACTIVITY_IN_PERIOD } from '@/lib/copy';
import { formatUtcDay } from '@/utils/time';

interface Props {
  period: Period;
  lastActivityAt: string;
  dataAsOf: string | null;
}

export function NoPeriodActivity({ period, lastActivityAt, dataAsOf }: Props) {
  const [, setPeriod] = usePeriod();
  const target = smallestPeriodContaining(lastActivityAt, dataAsOf);
  const option = periodOption(period);
  const lastDay = formatUtcDay(lastActivityAt.slice(0, 10));

  return (
    <div className="flex flex-col items-start gap-3">
      <p className="text-muted-foreground">
        {option.days
          ? NO_ACTIVITY_IN_PERIOD(option.days, lastDay)
          : `No activity in ${option.label.toLowerCase()}. The last recorded activity was on ${lastDay}.`}
      </p>
      <Button variant="outline" size="sm" onClick={() => void setPeriod(target)}>
        Show {periodOption(target).label}
      </Button>
    </div>
  );
}
