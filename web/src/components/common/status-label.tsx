'use client';

import type { ReactNode } from 'react';
import { CircleAlert, CircleCheck, CircleDot, CircleX, Info, LoaderCircle } from 'lucide-react';

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';

import type { StatusTone } from './types';

const ICONS = {
  neutral: CircleDot,
  info: Info,
  success: CircleCheck,
  warning: CircleAlert,
  error: CircleX,
  working: LoaderCircle,
} as const;

const COLORS: Record<StatusTone, string> = {
  neutral: 'text-muted-foreground',
  info: 'text-info',
  success: 'text-success',
  warning: 'text-warning',
  error: 'text-destructive',
  working: 'text-info motion-safe:animate-spin',
};

interface Props {
  tone: StatusTone;
  children: ReactNode;
  className?: string;
  // Icon only, with the word on hover and for screen readers. Only for a control that already
  // names the state in its own accessible name, such as the top-bar sync button.
  compact?: boolean;
}

// A colored icon beside the status word. Color and icon never carry the state alone.
export function StatusLabel({ tone, children, className, compact = false }: Props) {
  const Icon = ICONS[tone];
  if (!compact)
    return (
      <span className={cn('inline-flex items-center gap-1.5', className)}>
        <Icon aria-hidden="true" className={cn('size-4 shrink-0', COLORS[tone])} />
        <span>{children}</span>
      </span>
    );

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            className={cn('inline-flex size-5 shrink-0 items-center justify-center', className)}
          />
        }
      >
        <Icon aria-hidden="true" className={cn('size-4', COLORS[tone])} />
        <span className="sr-only">{children}</span>
      </TooltipTrigger>
      <TooltipContent>{children}</TooltipContent>
    </Tooltip>
  );
}
