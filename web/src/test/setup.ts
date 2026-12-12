import { cleanup, configure } from '@testing-library/react';
import { afterEach } from 'vitest';

import '@testing-library/jest-dom/vitest';

import { expectNoUnhandledRequests } from './unhandled';

// The default 1 s wait for findBy and waitFor is too short while the whole suite runs in parallel.
configure({ asyncUtilTimeout: 5_000 });

afterEach(cleanup);
afterEach(expectNoUnhandledRequests);
