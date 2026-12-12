import { useSyncExternalStore } from 'react';

const subscribe = () => () => {};

// False during server rendering and hydration, true after.
export function useMounted() {
  return useSyncExternalStore(
    subscribe,
    () => true,
    () => false
  );
}
