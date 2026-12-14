'use client';

import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { toast } from 'sonner';

import { ErrorState, PageBody, PageHeader, Working } from '@/components/common';
import { Button } from '@/components/ui/button';

import { preferencesQueryOptions, useSavePreferences, type NotificationPreferences } from '../data';
import { CategoryTable } from './category-table';
import { DevicePushCard } from './device-push-card';
import { OrganizationOverrides } from './organization-overrides';
import { fromPreferences, toInput, type PreferenceState } from './preference-state';

export function NotificationSettingsView() {
  const prefs = useQuery(preferencesQueryOptions());
  return (
    <PageBody width="narrow">
      <PageHeader
        title="Notifications"
        description="Choose what reaches your inbox and your devices."
      />
      {prefs.data ? (
        <PreferenceForm key={JSON.stringify(prefs.data)} saved={prefs.data} />
      ) : prefs.isError ? (
        <ErrorState
          title="Could not load your notification settings"
          action={
            <Button variant="outline" onClick={() => void prefs.refetch()}>
              Try again
            </Button>
          }
        />
      ) : (
        <Working title="Loading notification settings" />
      )}
    </PageBody>
  );
}

function PreferenceForm({ saved }: { saved: NotificationPreferences }) {
  const initial = fromPreferences(saved);
  const [state, setState] = useState<PreferenceState>(initial);
  const save = useSavePreferences();
  const dirty = JSON.stringify(toInput(state)) !== JSON.stringify(toInput(initial));
  const submit = () =>
    save.mutate(toInput(state), {
      onSuccess: () => toast.success('Notification settings saved.'),
      onError: () => toast.error('Could not save notification settings. Try again.'),
    });
  return (
    <div className="grid gap-6">
      <DevicePushCard serverEnabled={saved.push_supported} />
      <CategoryTable state={state} onChange={setState} />
      <OrganizationOverrides state={state} onChange={setState} />
      <div className="flex justify-end">
        <Button disabled={!dirty || save.isPending} onClick={submit}>
          {save.isPending ? 'Saving…' : 'Save changes'}
        </Button>
      </div>
    </div>
  );
}
