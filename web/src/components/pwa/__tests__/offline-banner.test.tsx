import { act, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { cacheStamp } from '@/api/transport';
import { TooltipProvider } from '@/components/ui';

import { OfflineBanner } from '../offline-banner';

afterEach(() => {
  vi.restoreAllMocks();
  cacheStamp.markFresh();
});

describe('OfflineBanner', () => {
  it('appears only while offline and showing saved data', () => {
    const online = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    const { rerender } = render(
      <TooltipProvider>
        <OfflineBanner />
      </TooltipProvider>
    );
    expect(screen.queryByText('Offline')).not.toBeInTheDocument();

    act(() => cacheStamp.markCached(new Date(Date.now() - 60_000).toISOString()));
    expect(screen.getByText('Offline')).toBeInTheDocument();
    expect(screen.getByText(/Showing data saved/)).toBeInTheDocument();

    online.mockReturnValue(true);
    act(() => window.dispatchEvent(new Event('online')));
    rerender(
      <TooltipProvider>
        <OfflineBanner />
      </TooltipProvider>
    );
    expect(screen.queryByText('Offline')).not.toBeInTheDocument();
  });
});
