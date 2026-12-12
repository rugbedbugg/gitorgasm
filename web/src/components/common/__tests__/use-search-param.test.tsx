import type { ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { NuqsTestingAdapter, type OnUrlUpdateFunction } from 'nuqs/adapters/testing';
import { describe, expect, it, vi } from 'vitest';

import { useSearchParam } from '../pagination/use-search-param';

const pause = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));

function setup(initial: string) {
  const onUrlUpdate = vi.fn<OnUrlUpdateFunction>();
  let url = initial;
  const wrapper = ({ children }: { children: ReactNode }) => (
    <NuqsTestingAdapter searchParams={url} onUrlUpdate={onUrlUpdate} hasMemory>
      {children}
    </NuqsTestingAdapter>
  );
  const hook = renderHook(() => useSearchParam(), { wrapper });
  const navigate = (next: string) => {
    url = next;
    hook.rerender();
  };
  const written = () => onUrlUpdate.mock.calls.map(([update]) => update.searchParams.get('q'));
  return { hook, navigate, written };
}

describe('useSearchParam', () => {
  it('commits typed text after the pause', async () => {
    const { hook, written } = setup('');
    act(() => hook.result.current.setText('cat'));
    expect(hook.result.current.pending).toBe(true);
    await waitFor(() => expect(written()).toContain('cat'));
    expect(hook.result.current.text).toBe('cat');
  });

  it('takes the URL value on back navigation instead of writing the old text back', async () => {
    const { hook, navigate, written } = setup('?q=old');
    navigate('');
    await waitFor(() => expect(hook.result.current.text).toBe(''));
    await act(() => pause(400));
    expect(written()).not.toContain('old');
    expect(hook.result.current.q).toBe('');
  });

  it('follows the URL back to a search this field committed earlier', async () => {
    const { hook, navigate, written } = setup('?page=2');
    act(() => hook.result.current.setText('abc'));
    await waitFor(() => expect(hook.result.current.q).toBe('abc'));
    navigate('');
    await waitFor(() => expect(hook.result.current.text).toBe(''));
    navigate('?q=abc');
    await waitFor(() => expect(hook.result.current.text).toBe('abc'));
    await act(() => pause(400));
    expect(written().filter(q => q === null)).toHaveLength(0);
  });
});
