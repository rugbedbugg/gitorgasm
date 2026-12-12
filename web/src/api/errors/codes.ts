export const REAUTHENTICATION_CODE = 'github_reauthentication_required';

export function scoreStateMessage(code: string | undefined): string | undefined {
  switch (code) {
    case 'scores_changed':
      return 'Scores changed during this request. Try again using the current generation.';
    case 'scores_pending':
      return 'Scores are not ready yet. Check again after the next update.';
    case 'scores_busy':
      return 'Scoring is busy. Try again in a moment.';
    default:
      return undefined;
  }
}
