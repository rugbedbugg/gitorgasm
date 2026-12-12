import { useEffect, useEffectEvent, useRef } from 'react';

// Fires only on a false → true transition, never for a condition already true on mount.
export function useBecame(condition: boolean, onBecame: () => void) {
  const previous = useRef(condition);
  const fire = useEffectEvent(onBecame);

  useEffect(() => {
    const was = previous.current;
    previous.current = condition;
    if (condition && !was) fire();
  }, [condition]);
}
