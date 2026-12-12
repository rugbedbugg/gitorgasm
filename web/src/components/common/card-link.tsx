import type { ReactNode } from 'react';
import Link from 'next/link';

import { cn } from '@/lib/utils';

interface Props {
  href: string;
  children: ReactNode;
  className?: string;
}

// Stretches over the nearest positioned ancestor, so the whole card is the click target.
export function CardLink({ href, children, className }: Props) {
  return (
    // A grid of cards would prefetch one dynamic render, and one sync read, per card.
    <Link
      href={href}
      prefetch={false}
      className={cn('outline-none after:absolute after:inset-0 after:rounded-2xl', className)}
    >
      {children}
    </Link>
  );
}
