import { expect, test } from '@playwright/test';

import { fixtureRequests } from './support';

test('a report organization shows partial data in public mode', async ({ page }) => {
  await page.goto('/organizations/globex');

  await expect(page.getByText('Partial data')).toBeVisible();
  await expect(page.getByText('Public data', { exact: true })).toBeVisible();
  for (const name of ['Overview', 'Scores', 'Repositories']) {
    await expect(page.getByRole('link', { name, exact: true }).first()).toBeVisible();
  }
  for (const name of ['People', 'Access', 'Analytics']) {
    await expect(page.getByRole('link', { name, exact: true })).toHaveCount(0);
  }
});

test('the public overview names its 30-day window', async ({ page }) => {
  await page.goto('/organizations/globex');

  await expect(page.getByText('Public GitHub activity from the last 30 days.')).toBeVisible();
  await expect(page.getByText(/^Nov \d+ – Dec \d+, 2026$/)).toBeVisible();
});

test('public scores sort and paginate on the server', async ({ page }) => {
  await page.goto('/organizations/globex/scores');
  // Clicking before hydration would be lost; wait for the app to settle.
  await page.waitForLoadState('networkidle');
  await fetch('http://127.0.0.1:3199/__requests', { method: 'DELETE' });

  await page
    .getByRole('columnheader', { name: /Commits/ })
    .getByRole('button')
    .click();
  await expect
    .poll(async () =>
      (await fixtureRequests()).some(
        r =>
          r.path === '/v1/public/organizations/globex/scores' &&
          r.query.sort === 'commits' &&
          r.query.order === 'desc'
      )
    )
    .toBe(true);

  const pagination = page.getByRole('navigation', { name: 'Pagination' });
  await pagination.getByRole('button', { name: 'Next page' }).click();
  await expect
    .poll(async () =>
      (await fixtureRequests()).some(
        r => r.path === '/v1/public/organizations/globex/scores' && r.query.page === '2'
      )
    )
    .toBe(true);
});

test('the home form requests a report and shows its progress', async ({ page }) => {
  await page.goto('/');
  await page.waitForLoadState('networkidle');

  await page.getByRole('textbox', { name: 'GitHub organization' }).fill('initech');
  await page.getByRole('button', { name: 'Get report' }).click();

  await expect(page).toHaveURL(/\/organizations\/initech$/);
  await expect(page.getByText('Collecting public activity…')).toBeVisible();
});

test('private sections are locked in public mode', async ({ page }) => {
  await page.goto('/organizations/globex/people');

  await expect(page.getByRole('heading', { name: 'People is private' })).toBeVisible();
});
