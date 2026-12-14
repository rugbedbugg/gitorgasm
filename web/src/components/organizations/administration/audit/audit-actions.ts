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
  'installation.sync_requested',
  'session.created',
  'session.revoked_by_github',
] as const;

// Names an action by what happened, without its subject prefix: installation.sync_requested reads Sync requested.
export function auditActionLabel(action: string): string {
  return humanizeKey(action.slice(action.indexOf('.') + 1));
}

function label(action: AuditAction): string {
  return auditActionLabel(action);
}

// Targets are stored as kind:id; the kinds the server writes get a readable name.
export function auditTarget(target: string | null): string {
  if (target === null) return '—';
  const colon = target.indexOf(':');
  if (colon < 0) return target;
  const kind = target.slice(0, colon);
  const id = target.slice(colon + 1);
  if (kind === 'installation') return `Installation ${id}`;
  if (kind === 'administration_operation') return `Request ${id}`;
  return `${humanizeKey(kind)} ${id}`;
}

export const ACTION_OPTIONS: { value: AuditActionFilter; label: string }[] = [
  { value: 'all', label: 'All actions' },
  ...AUDIT_ACTIONS.map(action => ({ value: action, label: label(action) })),
];
