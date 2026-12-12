import { humanizeKey } from '@/utils/text';

import type { AuditAction, AuditActionFilter } from './types';

export const AUDIT_ACTIONS = [
  'organization.administration_requested',
  'organization.administration_planned',
  'organization.administration_confirmed',
  'organization.administration_item',
  'organization.administration_completed',
  'organization.administration_cancelled',
  'organization.scoring_preset_saved',
  'organization.scoring_preset_deleted',
  'organization.scoring_preset_activated',
] as const;

function label(action: AuditAction): string {
  return humanizeKey(action.replace('organization.', ''));
}

export const ACTION_OPTIONS: { value: AuditActionFilter; label: string }[] = [
  { value: 'all', label: 'All actions' },
  ...AUDIT_ACTIONS.map(action => ({ value: action, label: label(action) })),
];
