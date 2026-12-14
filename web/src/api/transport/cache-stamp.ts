// The service worker marks API responses it served from cache; the offline banner reads the stamp.
type Listener = () => void;

let stamp: string | null = null;
const listeners = new Set<Listener>();

function set(next: string | null) {
  if (next === stamp) return;
  stamp = next;
  listeners.forEach(listener => listener());
}

export const cacheStamp = {
  subscribe(listener: Listener): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
  getSnapshot(): string | null {
    return stamp;
  },
  markCached(value: string): void {
    // Keep the oldest stamp among cached reads, so the banner never overstates freshness.
    set(stamp === null || value < stamp ? value : stamp);
  },
  markFresh(): void {
    set(null);
  },
};
