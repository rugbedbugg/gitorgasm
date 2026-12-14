import type { NotificationCategory } from '../data';

export const ORG_CATEGORIES = [
  'org_sync_failed',
  'org_scores_ready',
  'org_access_changed',
  'org_repositories_changed',
  'org_weekly_digest',
] as const satisfies readonly NotificationCategory[];

export const CATEGORY_COPY: Record<NotificationCategory, { label: string; description: string }> = {
  product_update: { label: 'Product updates', description: 'News about Gitorgasm itself.' },
  release_note: { label: 'Release notes', description: 'A new Gitorgasm release ships.' },
  org_sync_failed: {
    label: 'Sync failures',
    description: 'An organization stops syncing and needs a look.',
  },
  org_scores_ready: { label: 'New scores', description: 'Fresh scores are ready to read.' },
  org_access_changed: {
    label: 'Access changes',
    description: 'An owner suspends, resumes, or changes the app’s permissions.',
  },
  org_repositories_changed: {
    label: 'Repository changes',
    description: 'A sync finds added or removed repositories.',
  },
  org_weekly_digest: {
    label: 'Weekly digest',
    description: 'A Monday summary of last week’s activity.',
  },
};
