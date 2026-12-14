import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { CrumbTitleProvider, useSetCrumbTitle } from '../crumb-title';
import { Crumbs } from '../crumbs';

vi.mock('next/navigation', () => ({ usePathname: () => '/organizations/acme/contributors/9' }));

function Page({ title }: { title: string | null }) {
  useSetCrumbTitle(title);
  return null;
}

describe('Crumbs on a contributor page', () => {
  it('ends with the contributor the page names', async () => {
    render(
      <CrumbTitleProvider>
        <Crumbs login="acme" />
        <Page title="alice" />
      </CrumbTitleProvider>
    );
    expect(await screen.findByText('alice', { selector: '[aria-current="page"]' })).toBeVisible();
    expect(screen.queryByText('Contributor')).not.toBeInTheDocument();
  });

  it('falls back to the word Contributor while the page has no name', () => {
    render(
      <CrumbTitleProvider>
        <Crumbs login="acme" />
        <Page title={null} />
      </CrumbTitleProvider>
    );
    expect(screen.getByText('Contributor')).toBeInTheDocument();
  });
});
