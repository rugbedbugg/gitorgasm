import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { TooltipProvider } from '@/components/ui/tooltip';

import { StatusLabel } from '../status-label';

// A word inside an sr-only element is read aloud but never seen.
function visible(element: HTMLElement) {
  return element.closest('.sr-only') === null;
}

describe('StatusLabel', () => {
  it('shows the status word beside the icon', () => {
    render(<StatusLabel tone="error">Missing</StatusLabel>);
    const word = screen.getByText('Missing');
    expect(visible(word)).toBe(true);
    expect(word.parentElement?.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');
    expect(word.parentElement).not.toHaveAttribute('tabindex');
  });

  it('keeps the word for screen readers only in the compact form', () => {
    render(
      <TooltipProvider>
        <StatusLabel tone="success" compact>
          Up to date
        </StatusLabel>
      </TooltipProvider>
    );
    expect(visible(screen.getByText('Up to date'))).toBe(false);
  });
});
