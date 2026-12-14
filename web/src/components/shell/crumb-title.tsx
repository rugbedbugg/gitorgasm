'use client';

import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';

interface CrumbTitle {
  title: string | null;
  setTitle: (value: string | null) => void;
}

const CrumbTitleContext = createContext<CrumbTitle>({ title: null, setTitle: () => {} });

// Lets a page name the last breadcrumb, such as the contributor it shows, instead of a fixed word.
export function CrumbTitleProvider({ children }: { children: ReactNode }) {
  const [title, setTitle] = useState<string | null>(null);
  const value = useMemo(() => ({ title, setTitle }), [title]);
  return <CrumbTitleContext value={value}>{children}</CrumbTitleContext>;
}

export function useCrumbTitle(): string | null {
  return useContext(CrumbTitleContext).title;
}

export function useSetCrumbTitle(value: string | null) {
  const { setTitle } = useContext(CrumbTitleContext);
  useEffect(() => {
    setTitle(value);
    return () => setTitle(null);
  }, [setTitle, value]);
}
