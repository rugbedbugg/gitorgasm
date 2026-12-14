'use client';

import { Timestamp } from '@/components/common';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { NewTabHint } from '@/components/ui/new-tab-hint';

import type { Notification } from './data';

interface Props {
  notification: Notification;
  onOpen: (notification: Notification) => void;
}

export function NotificationRow({ notification, onOpen }: Props) {
  const unread = notification.read_at === null;
  const external = notification.url.startsWith('https://');
  return (
    <DropdownMenuItem className="items-start gap-3 py-2" onClick={() => onOpen(notification)}>
      <span
        aria-hidden="true"
        className={unread ? 'mt-1.5 size-2 shrink-0 rounded-full bg-primary' : 'size-2 shrink-0'}
      />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="truncate font-medium">
          {unread && <span className="sr-only">Unread: </span>}
          {notification.title}
          {external && <NewTabHint />}
        </span>
        <span className="line-clamp-2 text-sm text-muted-foreground">{notification.body}</span>
        <Timestamp value={notification.created_at} className="text-sm text-muted-foreground" />
      </span>
    </DropdownMenuItem>
  );
}
