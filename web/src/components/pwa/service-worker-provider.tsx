'use client';

import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';

import { IS_DEVELOPMENT } from '@/constants';

interface InstallPromptEvent extends Event {
  prompt(): Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

interface PwaState {
  installPrompt: InstallPromptEvent | null;
  promptInstall: () => Promise<void>;
  updateReady: boolean;
}

const PwaContext = createContext<PwaState>({
  installPrompt: null,
  promptInstall: async () => {},
  updateReady: false,
});

export function usePwa() {
  return useContext(PwaContext);
}

export function ServiceWorkerProvider({ children }: { children: ReactNode }) {
  const [installPrompt, setInstallPrompt] = useState<InstallPromptEvent | null>(null);
  const [updateReady, setUpdateReady] = useState(false);

  useEffect(() => {
    const capture = (event: Event) => {
      event.preventDefault();
      setInstallPrompt(event as InstallPromptEvent);
    };
    const installed = () => setInstallPrompt(null);
    window.addEventListener('beforeinstallprompt', capture);
    window.addEventListener('appinstalled', installed);
    return () => {
      window.removeEventListener('beforeinstallprompt', capture);
      window.removeEventListener('appinstalled', installed);
    };
  }, []);

  useEffect(() => {
    // A development worker would serve stale bundles across hot reloads.
    if (IS_DEVELOPMENT || !('serviceWorker' in navigator)) return;
    navigator.serviceWorker
      .register('/sw.js', { scope: '/', updateViaCache: 'none' })
      .then(registration => {
        registration.addEventListener('updatefound', () => {
          const worker = registration.installing;
          worker?.addEventListener('statechange', () => {
            if (worker.state === 'installed' && navigator.serviceWorker.controller) {
              worker.postMessage({ type: 'skip-waiting' });
              setUpdateReady(true);
            }
          });
        });
      })
      .catch(() => {
        // Without a worker the app still works online; nothing to tell the user.
      });
  }, []);

  const promptInstall = async () => {
    if (!installPrompt) return;
    await installPrompt.prompt();
    await installPrompt.userChoice;
    setInstallPrompt(null);
  };

  return (
    <PwaContext.Provider value={{ installPrompt, promptInstall, updateReady }}>
      {children}
    </PwaContext.Provider>
  );
}
