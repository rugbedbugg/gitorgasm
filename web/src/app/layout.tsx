import type { Metadata, Viewport } from 'next';
import { NuqsAdapter } from 'nuqs/adapters/next/app';

import './globals.css';

import { SignInProvider } from '@/components/auth';
import { QueryProvider, ThemeProvider } from '@/components/providers';
import { ServiceWorkerProvider } from '@/components/pwa';
import { Toaster } from '@/components/ui';
import { TooltipProvider } from '@/components/ui/tooltip';
import { cn } from '@/lib';
import { fontVariables } from '@/styles';

export const metadata: Metadata = {
  title: { default: 'Gitorgasm', template: '%s · Gitorgasm' },
  description: 'See who moves your GitHub organization forward.',
  appleWebApp: { capable: true, title: 'Gitorgasm', statusBarStyle: 'default' },
};

export const viewport: Viewport = {
  themeColor: [
    { media: '(prefers-color-scheme: light)', color: '#f4b02a' },
    { media: '(prefers-color-scheme: dark)', color: '#14202e' },
  ],
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" suppressHydrationWarning className={cn('h-full', 'antialiased', fontVariables)}>
      {/* Browser extensions add attributes to body before hydration. The suppression covers only body's own attributes. */}
      <body suppressHydrationWarning className="min-h-svh bg-background">
        <ThemeProvider
          attribute="class"
          defaultTheme="system"
          enableSystem
          disableTransitionOnChange
        >
          <QueryProvider>
            <ServiceWorkerProvider>
              <NuqsAdapter>
                <SignInProvider>
                  <TooltipProvider delay={300}>{children}</TooltipProvider>
                </SignInProvider>
              </NuqsAdapter>
            </ServiceWorkerProvider>
          </QueryProvider>
          <Toaster />
        </ThemeProvider>
      </body>
    </html>
  );
}
