import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { NuqsTestingAdapter } from 'nuqs/adapters/testing';
import { afterEach, describe, expect, it } from 'vitest';

import { SignInProvider } from '@/components/auth';
import { failWith } from '@/test/api-response';

import { ContributorView } from '../contributor-view';

let restore = () => {};
afterEach(() => restore());

function renderView() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <NuqsTestingAdapter>
      <QueryClientProvider client={client}>
        <SignInProvider>
          <ContributorView login="acme" userID="9" />
        </SignInProvider>
      </QueryClientProvider>
    </NuqsTestingAdapter>
  );
}

describe('ContributorView read failures', () => {
  it('asks a signed-out visitor to sign in', async () => {
    restore = failWith({ status: 401, code: 'unauthenticated' });
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Your session ended. Sign in again.'
    );
    await userEvent.setup().click(screen.getByRole('button', { name: 'Sign in again' }));
    expect(
      within(await screen.findByRole('dialog')).getByRole('link', { name: 'Sign in with GitHub' })
    ).toHaveAttribute('href', expect.stringMatching(/^\/api\/v1\/auth\/login\?return_to=/));
  });

  // The API hides an organization the viewer cannot see behind organization_not_found.
  it('offers access recovery when the organization is no longer visible', async () => {
    restore = failWith({ status: 404, code: 'organization_not_found' });
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "We couldn't find acme, or you don't have access to it."
    );
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
  });

  it('offers access recovery when GitHub denies the read', async () => {
    restore = failWith({ status: 403, code: 'github_forbidden' });
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent('Your access to acme changed.');
    expect(screen.getByRole('link', { name: 'Refresh GitHub access' })).toHaveAttribute(
      'href',
      '/api/v1/auth/login'
    );
  });

  it('describes outages without upstream text', async () => {
    restore = failWith({ status: 502 });
    renderView();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not load contributor activity. The service may be temporarily unavailable. Try again in a moment.'
    );
    expect(screen.queryByText(/proxy detail/)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeEnabled();
  });
});
