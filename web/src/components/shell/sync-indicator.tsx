'use client';

import { useState } from 'react';

import { StatusLabel, Timestamp } from '@/components/common';
import { celebrate } from '@/components/mascot';
import { SyncPanel, syncStatusPending, useSyncStatus } from '@/components/organizations/sync';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useBecame } from '@/hooks';

export function SyncIndicator({ login }: { login: string }) {
  const status = useSyncStatus(login);
  const data = status.data;
  const pending = data ? syncStatusPending(data) : false;
  const [sawPending, setSawPending] = useState(false);
  // Only a run seen in this session may celebrate; a page that loads already synced stays quiet.
  if (pending && !sawPending) setSawPending(true);

  useBecame(sawPending && !pending && data?.state === 'succeeded', () =>
    celebrate('Sync finished', 'New data is ready.')
  );

  if (!data) return null;
  const failed = data.state === 'failed';
  const tone = pending ? 'working' : failed ? 'error' : 'success';
  const label = pending ? 'Syncing' : failed ? 'Sync failed' : 'Up to date';

  return (
    <div className="flex items-center gap-2">
      {data.succeeded_at && !pending && (
        <span className="hidden text-sm text-muted-foreground md:inline">
          <Timestamp value={data.succeeded_at} />
        </span>
      )}
      <Popover>
        <PopoverTrigger
          aria-label={`Sync status: ${label}. Show details`}
          className="cursor-pointer rounded-md"
        >
          <StatusLabel tone={tone} compact>
            {label}
          </StatusLabel>
        </PopoverTrigger>
        <PopoverContent align="end" className="w-80">
          <SyncPanel login={login} query={status} size="compact" />
        </PopoverContent>
      </Popover>
      {/* A changed aria-label is not announced, so a run that fails while the page is open says so here. */}
      <span role="status" className="sr-only">
        {failed ? 'Sync failed' : ''}
      </span>
    </div>
  );
}
