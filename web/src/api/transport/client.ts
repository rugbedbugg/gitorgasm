import axios, { isAxiosError } from 'axios';

import { API_TIMEOUT_MS } from '@/constants';

import { toApiError } from '../errors';
import { cacheStamp } from './cache-stamp';

const CACHED_AT = 'x-gitorgasm-cached-at';

export function createApiClient(baseURL: string) {
  const client = axios.create({
    baseURL,
    headers: { 'Content-Type': 'application/json' },
    timeout: API_TIMEOUT_MS,
  });

  client.interceptors.response.use(
    response => {
      const stamp: unknown = response.headers[CACHED_AT];
      if (typeof stamp === 'string') cacheStamp.markCached(stamp);
      else cacheStamp.markFresh();
      return response;
    },
    async (error: unknown) => {
      if (isAxiosError(error) && error.response?.data instanceof Blob) {
        try {
          const body: unknown = JSON.parse(await error.response.data.text());
          error.response.data = body;
        } catch {
          // A non-JSON download failure still retains its HTTP error/status.
        }
      }
      throw toApiError(error);
    }
  );

  return client;
}

export const api = createApiClient('/api');
