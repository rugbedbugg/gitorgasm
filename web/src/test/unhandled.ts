import { expect } from 'vitest';

interface Config {
  method?: string;
  url?: string;
}

const strays: string[] = [];

// For a request no handler in the test expected. It fails the request and, because a component may
// turn that into a quiet error state, setup.ts also fails the test after it ends.
export function unhandled(config: Config): never {
  const call = `${(config.method ?? 'get').toUpperCase()} ${config.url}`;
  strays.push(call);
  throw new Error(`Unhandled ${call}`);
}

export function expectNoUnhandledRequests() {
  const seen = strays.splice(0);
  expect(seen, 'requests no test handler expected').toEqual([]);
}
