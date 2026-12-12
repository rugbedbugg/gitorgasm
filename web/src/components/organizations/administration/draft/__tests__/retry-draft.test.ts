import { describe, expect, it } from 'vitest';

import { operation } from '@/test/helpers/people-test-helpers';

import { draftFromPlan } from '../retry-draft';

describe('draftFromPlan', () => {
  it('reads a team edit from its first result', () => {
    const plan = operation({
      kind: 'team_update',
      mode: 'plan',
      results: [{ target_kind: 'team', target_ref: 'platform', login: null, status: 'queued' }],
    });
    expect(draftFromPlan(plan)?.team).toEqual({ slug: 'platform', name: 'platform' });
  });

  it('returns no draft for a team edit with no results instead of throwing', () => {
    const plan = operation({ kind: 'team_delete', mode: 'plan', results: [] });
    expect(draftFromPlan(plan)).toBeNull();
  });

  it('keeps the stored slug for team membership plans', () => {
    const plan = operation({ kind: 'team_membership', mode: 'plan', team_slug: 'web' });
    expect(draftFromPlan(plan)?.team).toEqual({ slug: 'web', name: 'web' });
  });
});
