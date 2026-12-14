import type { AxiosAdapter, InternalAxiosRequestConfig } from 'axios';

import { api } from '@/api';

type Handler = (config: InternalAxiosRequestConfig) => unknown;

// Answers the shared client by "METHOD /path", so screen tests run the real transport and schemas.
export function routeApi(routes: Record<string, Handler>) {
  const adapter: AxiosAdapter = async config => {
    const key = `${(config.method ?? 'get').toUpperCase()} ${config.url}`;
    const handler = routes[key];
    if (!handler) throw new Error(`unexpected request ${key}`);
    const data = handler(config);
    return { status: data === undefined ? 204 : 200, statusText: '', data, headers: {}, config };
  };
  const previous = api.defaults.adapter;
  api.defaults.adapter = adapter;
  return () => {
    api.defaults.adapter = previous;
  };
}
