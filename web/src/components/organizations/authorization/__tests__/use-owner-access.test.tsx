import type { ReactNode } from 'react';
import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { api, ApiError } from '@/api';

import { useOwnerAccess } from '../use-owner-access';

function denyWith(code: string) {
  return vi
    .spyOn(api, 'request')
    .mockRejectedValue(new ApiError({ message: 'denied', code, status: 403 }));
}

function renderOwner() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return renderHook(() => useOwnerAccess('acme'), { wrapper });
}

async function refocus() {
  await act(async () => {
    focusManager.setFocused(false);
    focusManager.setFocused(true);
  });
}

afterEach(() => {
  focusManager.setFocused(undefined);
  vi.restoreAllMocks();
});

describe('useOwnerAccess', () => {
  it('re-checks a non-owner on focus, since ownership can change', async () => {
    const spy = denyWith('not_owner');
    const { result } = renderOwner();
    await waitFor(() => expect(result.current.data).toBe(false));
    await refocus();
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
  });

  it('does not re-check an account type that cannot have owners', async () => {
    const spy = denyWith('unsupported_account');
    const { result } = renderOwner();
    await waitFor(() => expect(result.current.data).toBe(false));
    await refocus();
    await new Promise(resolve => setTimeout(resolve, 50));
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('reports an owner as true', async () => {
    vi.spyOn(api, 'request').mockResolvedValue({
      data: { data: [], page: { page: 1, per_page: 10, total_items: 0, total_pages: 0 } },
    });
    const { result } = renderOwner();
    await waitFor(() => expect(result.current.data).toBe(true));
  });
});
