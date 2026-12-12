import { cn } from '@/lib/utils';

function Skeleton({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    // Local patch: no pulse under prefers-reduced-motion (design-system.md, motion).
    <div
      data-slot="skeleton"
      className={cn('rounded-lg bg-muted motion-safe:animate-pulse', className)}
      {...props}
    />
  );
}

export { Skeleton };
