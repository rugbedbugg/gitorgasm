import type { Operation } from '../data';
import type { Draft } from './types';

export function canRetryPeople(operation: Operation) {
  return (
    operation.mode === 'execute' &&
    [
      'invite',
      'team_membership',
      'organization_role',
      'member_removal',
      'team_member_removal',
    ].includes(operation.kind) &&
    operation.results.every(result => result.target_kind === 'login' && result.login !== null)
  );
}

export function draftFromPlan(operation: Operation): Draft | null {
  if (operation.mode !== 'plan') return null;
  const invitation = operation.results.find(result => result.target_kind === 'invitation');
  const id = invitation ? Number(invitation.target_ref) : null;
  if (operation.kind === 'invitation_cancellation' && (!id || !Number.isSafeInteger(id)))
    return null;
  const teamKind = operation.kind === 'team_update' || operation.kind === 'team_delete';
  // Team edits store no slug, so the team comes from the first result; without one there is no draft.
  const teamRef = operation.team_slug ?? (teamKind ? operation.results[0]?.target_ref : undefined);
  if (teamKind && !teamRef) return null;
  return {
    kind: operation.kind,
    people: operation.results.flatMap(result =>
      result.login === null
        ? []
        : [{ login: result.login, key: result.login.toLowerCase(), id: null, member: false }]
    ),
    team: teamRef ? { slug: teamRef, name: teamRef } : null,
    role: operation.role,
    payload: operation.payload,
    invitation: id ? { id, invitee_login: invitation?.login ?? null } : null,
  };
}

export function retryDraft(operation: Operation): Draft | null {
  if (!canRetryPeople(operation)) return null;
  return {
    kind: operation.kind,
    people: operation.results.flatMap(result =>
      result.status === 'not_attempted' && result.login !== null
        ? [{ login: result.login, key: result.login.toLowerCase(), id: null, member: false }]
        : []
    ),
    team: operation.team_slug ? { slug: operation.team_slug, name: operation.team_slug } : null,
    role: operation.role,
  };
}
