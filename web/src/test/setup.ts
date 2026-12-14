import { cleanup, configure } from '@testing-library/react';
import { afterEach, vi } from 'vitest';

import '@testing-library/jest-dom/vitest';

import { expectNoUnhandledRequests } from './unhandled';

// jsdom has no matchMedia. Every query reads as unmatched (desktop) unless a test stubs it.
if (typeof window !== 'undefined' && typeof window.matchMedia !== 'function') {
  window.matchMedia = vi.fn((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(() => false),
  }));
}

// The default 1 s wait for findBy and waitFor is too short while the whole suite runs in parallel.
configure({ asyncUtilTimeout: 5_000 });

afterEach(cleanup);
afterEach(expectNoUnhandledRequests);
