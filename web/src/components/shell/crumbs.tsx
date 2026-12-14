'use client';

import { Fragment } from 'react';
import Link from 'next/link';
import { usePathname } from 'next/navigation';

import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb';
import { routes } from '@/lib/routes';

import { useCrumbTitle } from './crumb-title';
import { activeSection, isContributorPath, SECTION_LABELS } from './nav-items';
import { useOrgMode } from './org-mode';
import type { OrgMode } from './types';

interface Crumb {
  label: string;
  href: string;
}

function trail(
  pathname: string,
  login: string | null,
  mode: OrgMode,
  title: string | null
): Crumb[] {
  // A public visitor has no organization list to go back to.
  const items: Crumb[] =
    mode === 'public' ? [] : [{ label: 'Organizations', href: routes.organizations }];
  if (!login) return items;
  const links = routes.org(login);
  const section = activeSection(pathname, login);
  items.push({ label: login, href: links.overview });
  items.push({ label: SECTION_LABELS[section], href: links[section] });
  if (isContributorPath(pathname)) items.push({ label: title ?? 'Contributor', href: pathname });
  return items;
}

export function Crumbs({ login }: { login: string | null }) {
  const pathname = usePathname();
  const items = trail(pathname, login, useOrgMode(), useCrumbTitle());

  return (
    <Breadcrumb className="min-w-0">
      <BreadcrumbList className="flex-nowrap">
        {items.map((item, index) => {
          const last = index === items.length - 1;
          return (
            <Fragment key={`${index}-${item.label}`}>
              {index > 0 && <BreadcrumbSeparator className="max-md:hidden" />}
              <BreadcrumbItem className={last ? 'min-w-0' : 'max-md:hidden'}>
                {last ? (
                  <BreadcrumbPage className="truncate">{item.label}</BreadcrumbPage>
                ) : (
                  <BreadcrumbLink render={<Link href={item.href} />}>{item.label}</BreadcrumbLink>
                )}
              </BreadcrumbItem>
            </Fragment>
          );
        })}
      </BreadcrumbList>
    </Breadcrumb>
  );
}
