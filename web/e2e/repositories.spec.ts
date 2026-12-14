import { expect, test } from '@playwright/test';

test('repository rows show the short name and visibility badges', async ({ page }) => {
  await page.goto('/organizations/acme/repositories');
  const link = page.getByRole('link', { name: 'Open acme/repo-1 on GitHub' });
  await expect(link).toHaveText(/^repo-1/);
  const row = page.getByRole('row').filter({ has: link });
  await expect(row.getByText('Private', { exact: true })).toBeVisible();
  const archived = page
    .getByRole('row')
    .filter({ has: page.getByRole('link', { name: 'Open acme/repo-2 on GitHub' }) });
  await expect(archived.getByText('Archived', { exact: true })).toBeVisible();
});

test('repository rows stack into cards that fit a phone', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/organizations/acme/repositories');
  const card = page
    .getByRole('listitem')
    .filter({ has: page.getByRole('link', { name: 'Open acme/repo-1 on GitHub' }) });
  await expect(card.getByText('Private', { exact: true })).toBeVisible();
  await expect(page.getByRole('table')).toHaveCount(0);
  const box = await card.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.width).toBeLessThanOrEqual(390);
});
