import type { ComponentProps } from 'react';
import { render } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { CardLink } from '../card-link';

const linkProps = vi.hoisted(() => [] as Record<string, unknown>[]);
vi.mock('next/link', () => ({
  default: ({ prefetch, children, ...props }: ComponentProps<'a'> & { prefetch?: boolean }) => {
    linkProps.push({ prefetch });
    return <a {...props}>{children}</a>;
  },
}));

// Each card leads to a dynamic organization route; prefetching a grid of them costs one server
// render and one sync read per card.
describe('CardLink', () => {
  it('does not prefetch its route', () => {
    render(<CardLink href="/organizations/acme">acme</CardLink>);
    expect(linkProps).toEqual([{ prefetch: false }]);
  });
});
