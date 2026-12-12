'use client';

import { createContext, useContext, useState, type ReactNode } from 'react';

import { SignInDialog } from './sign-in-dialog';

interface SignInApi {
  openSignIn: (returnTo?: string) => void;
}

const SignInContext = createContext<SignInApi | null>(null);

export function SignInProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<{ open: boolean; returnTo?: string }>({ open: false });

  // React Compiler keeps this function and the context value stable between renders.
  const openSignIn = (returnTo?: string) => {
    setState({
      open: true,
      returnTo: returnTo ?? window.location.pathname + window.location.search,
    });
  };
  const api = { openSignIn };

  return (
    <SignInContext.Provider value={api}>
      {children}
      <SignInDialog
        open={state.open}
        returnTo={state.returnTo}
        onOpenChange={open => setState(current => ({ ...current, open }))}
      />
    </SignInContext.Provider>
  );
}

export function useSignIn(): SignInApi {
  const context = useContext(SignInContext);
  if (!context) throw new Error('useSignIn must be used inside SignInProvider');
  return context;
}
