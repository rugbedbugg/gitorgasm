'use client';

import type { ReactNode } from 'react';

import { OfflineBanner } from '@/components/pwa';
import { SidebarInset, SidebarProvider } from '@/components/ui/sidebar';

import { AppSidebar } from './app-sidebar';
import { CrumbTitleProvider } from './crumb-title';
import { OrgModeProvider } from './org-mode';
import { TopBar } from './top-bar';
import type { OrgMode } from './types';

interface Props {
  defaultOpen: boolean;
  mode: OrgMode;
  children: ReactNode;
}

export function AppShell({ defaultOpen, mode, children }: Props) {
  return (
    <OrgModeProvider mode={mode}>
      <CrumbTitleProvider>
        <SidebarProvider defaultOpen={defaultOpen}>
          <a
            href="#main"
            className="sr-only z-50 rounded-lg bg-card px-4 py-2 font-medium focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
          >
            Skip to content
          </a>
          <AppSidebar />
          <SidebarInset>
            <TopBar />
            <main id="main" tabIndex={-1} className="flex-1 focus:outline-none">
              <OfflineBanner />
              {children}
            </main>
          </SidebarInset>
        </SidebarProvider>
      </CrumbTitleProvider>
    </OrgModeProvider>
  );
}
