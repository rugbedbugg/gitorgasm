import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { TooltipProvider } from '@/components/ui/tooltip';

import { SearchField } from '../search-field';

function field(updating: boolean) {
  return (
    <TooltipProvider>
      <SearchField
        label="Search repositories"
        value="abc"
        updating={updating}
        onChange={() => {}}
        onClear={() => {}}
      />
    </TooltipProvider>
  );
}

describe('SearchField', () => {
  // Some screen readers skip a live region that is inserted already holding its text.
  it('keeps the status region mounted and fills it while updating', () => {
    const { rerender } = render(field(false));
    const status = screen.getByRole('status', { name: 'Search progress' });
    expect(status).toBeEmptyDOMElement();

    rerender(field(true));
    expect(screen.getByRole('status', { name: 'Search progress' })).toBe(status);
    expect(status).toHaveTextContent('Updating');
    expect(screen.getByRole('searchbox')).toHaveAttribute('aria-describedby', status.id);
  });

  it('adds no tab stop beside the input while updating', () => {
    render(field(true));
    const status = screen.getByRole('status', { name: 'Search progress' });
    expect(status.querySelector('[tabindex]')).toBeNull();
  });
});
