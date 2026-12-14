'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useQuery } from '@tanstack/react-query';
import { Bell } from 'lucide-react';

import { useSession } from '@/components/organizations/authorization';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { routes } from '@/lib/routes';

import { notificationsQueryOptions, useMarkAllRead, useMarkRead, type Notification } from './data';
import { NotificationRow } from './notification-row';

export function NotificationBell() {
  const session = useSession();
  if (!session.data) return null;
  return <SignedInBell />;
}

function SignedInBell() {
  const router = useRouter();
  const list = useQuery(notificationsQueryOptions({ page: 1, perPage: 10, unread: false }));
  const markRead = useMarkRead();
  const markAll = useMarkAllRead();
  const unread = list.data?.unread_count ?? 0;
  const items = list.data?.data ?? [];

  const open = (n: Notification) => {
    if (n.read_at === null) markRead.mutate(n.id);
    if (n.url.startsWith('https://')) window.open(n.url, '_blank', 'noopener,noreferrer');
    else router.push(n.url);
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="ghost"
            size="icon"
            className="relative"
            aria-label={unread ? `${unread} unread notifications` : 'Notifications'}
          />
        }
      >
        <Bell aria-hidden="true" />
        {unread > 0 && (
          <Badge aria-hidden="true" className="absolute -top-1 -right-1 h-5 min-w-5 px-1 tabular">
            {unread > 99 ? '99+' : unread}
          </Badge>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-80">
        <DropdownMenuGroup>
          <DropdownMenuLabel>Notifications</DropdownMenuLabel>
          {items.length === 0 ? (
            <p className="px-2 py-3 text-sm text-muted-foreground">No notifications yet</p>
          ) : (
            items.map(n => <NotificationRow key={n.id} notification={n} onOpen={open} />)
          )}
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          disabled={unread === 0 || markAll.isPending}
          onClick={() => markAll.mutate()}
        >
          Mark all as read
        </DropdownMenuItem>
        <DropdownMenuItem render={<Link href={routes.settings.notifications} />}>
          Notification settings
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
