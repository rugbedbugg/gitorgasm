'use client';

import { useEffect, useState } from 'react';
import { parseAsInteger, useQueryStates } from 'nuqs';

import { searchParsers } from './url-state';

const DEBOUNCE_MS = 300;

// The URL carries only the committed search, so typing never refetches until it pauses.
export function useSearchParam() {
  const [params, setParams] = useQueryStates(
    { ...searchParsers, page: parseAsInteger.withDefault(1) },
    { history: 'replace' }
  );
  const [text, setText] = useState(params.q);
  const [seen, setSeen] = useState(params.q);
  const [sent, setSent] = useState<string | null>(null);

  // Back, forward and links change q from outside; take their value so the debounce cannot undo them.
  if (params.q !== seen) {
    setSeen(params.q);
    if (params.q === sent) setSent(null);
    else setText(params.q);
  }

  useEffect(() => {
    if (text === params.q) return;
    const timer = window.setTimeout(() => {
      setSent(text);
      void setParams({ q: text === '' ? null : text, page: null });
    }, DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text, params.q, setParams]);

  return {
    text,
    q: params.q,
    pending: text !== params.q,
    setText,
    clear: () => {
      setText('');
      if (params.q !== '') setSent('');
      void setParams({ q: null, page: null });
    },
  };
}
