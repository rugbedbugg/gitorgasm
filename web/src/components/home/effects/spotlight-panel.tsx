'use client';

import { lazy, Suspense } from 'react';
import type { CSSProperties, ReactNode } from 'react';

import { cn } from '@/lib/utils';

import styles from './effects.module.css';
import { useFieldEffects } from './use-field-effects';

// The card's own file, not the barrel, so this chunk does not carry the WebGL light rays. lazy, not
// next/dynamic, because the Suspense fallback must render the children.
const SpotlightCard = lazy(() => import('@/components/react-bits/spotlight-card'));

// The vendor reads these variables, so the panel keeps the card and border tokens.
const palette = {
  '--spotlight-card-surface': 'var(--card)',
  '--spotlight-card-border': 'var(--border)',
  '--spotlight-card-shadow': 'none',
} as CSSProperties;

interface Props {
  children: ReactNode;
  className?: string;
}

export function SpotlightPanel({ children, className }: Props) {
  const enabled = useFieldEffects();
  const surface = cn(styles.surface, className);

  return enabled ? (
    <Suspense fallback={<div className={surface}>{children}</div>}>
      <SpotlightCard
        className={surface}
        style={palette}
        spotlightColor="var(--primary)"
        intensity={0.06}
        borderGlow={0.2}
        proximity={0}
        flare={false}
        ambient={false}
      >
        {children}
      </SpotlightCard>
    </Suspense>
  ) : (
    <div className={surface}>{children}</div>
  );
}
