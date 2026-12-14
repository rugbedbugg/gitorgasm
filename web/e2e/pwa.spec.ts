import { expect, test } from '@playwright/test';

test('the manifest and icons make the app installable', async ({ request }) => {
  const manifest = await request.get('/manifest.webmanifest');
  expect(manifest.status()).toBe(200);
  const body = await manifest.json();
  expect(body.display).toBe('standalone');
  expect(body.icons).toHaveLength(3);
  const icon = await request.get('/icons/192');
  expect(icon.headers()['content-type']).toBe('image/png');
});

test('the bell shows the unread count', async ({ page }) => {
  await page.goto('/organizations');
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
});

test('offline, a visited page renders saved data and an unvisited one says so', async ({
  page,
  context,
}) => {
  await page.goto('/organizations/acme');
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  // The first load ran before the worker took control; this one goes through it and is saved.
  await page.reload();
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
  await page.waitForLoadState('networkidle');

  await context.setOffline(true);
  await page.goto('/organizations/acme/people');
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeVisible();

  await page.goto('/organizations/acme');
  await expect(page.getByText(/Showing data saved/)).toBeVisible();
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
  await context.setOffline(false);
});
