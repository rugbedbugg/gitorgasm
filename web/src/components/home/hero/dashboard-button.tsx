'use client';

import type { ComponentProps } from 'react';

import { SignInButton } from '@/components/auth';
import { useSession } from '@/components/organizations/authorization';
import { LinkButton } from '@/components/ui';
import { routes } from '@/lib/routes';

type Props = Pick<ComponentProps<typeof LinkButton>, 'size' | 'variant' | 'className'>;

// A signed-out visitor gets the sign-in dialog; everyone else, and the pending state, goes straight in.
export function DashboardButton(props: Props) {
  const session = useSession();
  if (session.data === null) {
    return (
      <SignInButton returnTo={routes.organizations} {...props}>
        Open dashboard
      </SignInButton>
    );
  }
  return (
    <LinkButton href={routes.organizations} {...props}>
      Open dashboard
    </LinkButton>
  );
}
