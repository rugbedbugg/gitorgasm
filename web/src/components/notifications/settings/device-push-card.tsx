'use client';

import { Notice, SectionCard } from '@/components/common';
import { Button } from '@/components/ui/button';

import { useDevicePush } from './use-device-push';

export function DevicePushCard({ serverEnabled }: { serverEnabled: boolean }) {
  const push = useDevicePush(serverEnabled);
  return (
    <SectionCard
      title="This device"
      description="Push shows alerts here even when Gitorgasm is closed."
    >
      <DeviceState push={push} serverEnabled={serverEnabled} />
    </SectionCard>
  );
}

function DeviceState({
  push,
  serverEnabled,
}: {
  push: ReturnType<typeof useDevicePush>;
  serverEnabled: boolean;
}) {
  if (!serverEnabled) {
    return (
      <Notice>
        Push is not set up on this server. Your inbox still collects every notification.
      </Notice>
    );
  }
  if (push.permission === 'unsupported') {
    return <Notice>This browser cannot receive push notifications.</Notice>;
  }
  if (push.permission === 'denied') {
    return (
      <Notice tone="warning" title="Notifications are blocked">
        Allow notifications for this site in your browser settings, then reload this page.
      </Notice>
    );
  }
  if (!push.enabled) {
    return (
      <Button disabled={push.busy || !push.ready} onClick={() => void push.turnOn()}>
        Turn on push on this device
      </Button>
    );
  }
  return (
    <div className="flex flex-wrap gap-2">
      <Button variant="outline" disabled={push.busy} onClick={() => void push.turnOff()}>
        Turn off on this device
      </Button>
      <Button variant="secondary" disabled={push.testing} onClick={push.sendTest}>
        Send a test notification
      </Button>
    </div>
  );
}
