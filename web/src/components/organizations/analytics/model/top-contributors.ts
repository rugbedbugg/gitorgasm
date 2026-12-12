import { routes } from '@/lib/routes';
import { formatCount } from '@/utils/number';
import { displayLogin, pluralize } from '@/utils/text';

interface TopContributor {
  user_id: number;
  user_login: string;
  event_count: number;
}

export function toContributorBar(contributor: TopContributor) {
  return {
    key: String(contributor.user_id),
    label: displayLogin(contributor.user_login, contributor.user_id),
    value: contributor.event_count,
  };
}

export function toTopContributorItems(
  login: string,
  overview: { top_contributors: TopContributor[] },
  limit?: number
) {
  return overview.top_contributors.slice(0, limit).map(contributor => ({
    ...toContributorBar(contributor),
    href: routes.org(login).contributor(contributor.user_id),
  }));
}

export function eventsLabel(count: number) {
  return `${formatCount(count)} ${pluralize(count, 'contribution')}`;
}
