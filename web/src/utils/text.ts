export function pluralize(count: number, noun: string, plural = `${noun}s`): string {
  return count === 1 ? noun : plural;
}

export function displayLogin(login: string | null | undefined, id: number): string {
  return login || `User ${id}`;
}

// An API key such as "pull_request_review" as a sentence-case label: "Pull request review".
export function humanizeKey(key: string): string {
  const words = key.replaceAll('_', ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}
