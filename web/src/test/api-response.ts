import { AxiosError, type AxiosAdapter } from 'axios';

import { api } from '@/api';

interface Raw {
  status: number;
  // The API's error envelope; omit it for a proxy or gateway answer with no JSON body.
  code?: string;
  message?: string;
}

// Answers every request on the shared client with a raw HTTP failure, so screen tests go through
// the response interceptor and toApiError, as the app does, instead of injecting an ApiError.
export function failWith({ status, code, message = 'raw' }: Raw) {
  const adapter: AxiosAdapter = async config => {
    const data = code ? { error: { code, message, request_id: 'test' } } : 'Bad gateway';
    const response = { status, statusText: '', data, headers: {}, config };
    throw new AxiosError('Request failed', 'ERR_BAD_RESPONSE', config, undefined, response);
  };
  const previous = api.defaults.adapter;
  api.defaults.adapter = adapter;
  return () => {
    api.defaults.adapter = previous;
  };
}
