'use client';

import { useEffect, useEffectEvent } from 'react';

import { SignInButton, useSignIn } from '@/components/auth';
import { EmptyState } from '@/components/common';
import { routes } from '@/lib/routes';

export function SignInSection() {
  const { openSignIn } = useSignIn();
  // Opens once when the signed-out visitor lands here; the button reopens it after a dismissal.
  const open = useEffectEvent(() => openSignIn(routes.organizations));
  useEffect(() => open(), []);

  return (
    <EmptyState
      pose="wave"
      title="Sign in to get started"
      description="Use your GitHub account. We only read what the app is allowed to see."
      action={<SignInButton returnTo={routes.organizations} />}
    />
  );
}
