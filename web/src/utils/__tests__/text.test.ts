import { describe, expect, it } from 'vitest';

import { humanizeKey } from '../text';

describe('humanizeKey', () => {
  it.each([
    ['pull_request_review', 'Pull request review'],
    ['scoring_preset_saved', 'Scoring preset saved'],
    ['push', 'Push'],
    ['', ''],
  ])('%j reads as %j', (key, label) => expect(humanizeKey(key)).toBe(label));
});
