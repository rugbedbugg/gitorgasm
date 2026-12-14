import * as z from 'zod';

export const activityKindSchema = z.enum([
  'commit',
  'pr_open',
  'pr_merge',
  'pr_close_no_merge',
  'review',
  'review_comment',
  'comment',
  'issue_open',
  'issue_close',
]);
const signalKindSchema = z.union([activityKindSchema, z.literal('spam')]);
const finite = z.number();
const count = z.number().int().nonnegative();
const rulesSchema = z.strictObject({
  basePoints: z.array(z.strictObject({ type: signalKindSchema, points: finite })),
  multipliers: z.array(
    z.strictObject({
      kind: z.enum(['merged_pr_commit', 'pr_linked_to_issue', 'first_activity']),
      factor: finite,
      appliesTo: z.array(signalKindSchema),
    })
  ),
  reviewStateWeights: z.array(z.strictObject({ state: z.string(), weight: finite })),
  dailyQuotas: z.array(z.strictObject({ type: signalKindSchema, limit: count })),
  diminishingReturns: z.strictObject({
    weeklyThreshold: count,
    decayFactor: finite,
    floorFraction: finite,
  }),
  zeroPointConditions: z.array(
    z.strictObject({
      kind: z.enum([
        'self_review',
        'self_merge',
        'bot_activity',
        'issue_closed_no_pr',
        'pr_closed_no_merge',
      ]),
      enabled: z.boolean(),
    })
  ),
  spamPenalty: finite.max(0),
  prClosedNoMergePenalty: finite.max(0),
});
const instant = z.iso.datetime({ offset: true });
export const scoreQuerySchema = z.strictObject({
  period: z
    .discriminatedUnion('kind', [
      z.strictObject({ kind: z.literal('all') }),
      z
        .strictObject({ kind: z.literal('custom'), start: instant, end: instant })
        .refine(
          value => new Date(value.start) < new Date(value.end),
          'Pick a start before the end.'
        ),
      z.strictObject({
        kind: z.literal('preset'),
        preset: z.enum([
          'today',
          'this_week',
          'this_month',
          'last7_days',
          'last30_days',
          'last90_days',
          'last365_days',
        ]),
        as_of: instant.optional(),
      }),
    ])
    .optional(),
  filter: z
    .strictObject({
      preset: z.enum(['all', 'code', 'reviews', 'issues']).optional(),
      search: z.string().nullable().optional(),
      users: z.array(z.number().int().positive().max(Number.MAX_SAFE_INTEGER)).optional(),
      repositories: z.array(z.string()).optional(),
      kinds: z.array(activityKindSchema).optional(),
      excludeBots: z.boolean().optional(),
    })
    .optional(),
  rules: rulesSchema.optional(),
});

export const MAX_QUERY_BYTES = 16 * 1024;

export function parseScoreQuery(text: string) {
  if (new TextEncoder().encode(text).length > MAX_QUERY_BYTES) {
    throw new Error('Scoring options must be no larger than 16 KiB.');
  }
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    throw new Error('Scoring options must be valid JSON.');
  }
  const parsed = scoreQuerySchema.safeParse(value);
  if (!parsed.success)
    throw new Error(
      'Check the complete scoring query: dates, filters, and rules must match the supported format.'
    );
  return parsed.data;
}
