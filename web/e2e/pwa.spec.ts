import { expect, test, type BrowserContext, type Page } from '@playwright/test';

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

// Loads the overview through the worker, so the page and its API reads are saved for octocat.
async function saveOverview(page: Page) {
  await page.goto('/organizations/acme');
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  // The first load ran before the worker took control; this one goes through it and is saved.
  await page.reload();
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null);
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
  await page.waitForLoadState('networkidle');
}

async function expectOfflineScreen(page: Page, context: BrowserContext) {
  await context.setOffline(true);
  await page.goto('/organizations/acme');
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeVisible();
  await context.setOffline(false);
}

test('offline, a visited page renders saved data and an unvisited one says so', async ({
  page,
  context,
}) => {
  await saveOverview(page);

  await context.setOffline(true);
  await page.goto('/organizations/acme/people');
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeVisible();

  await page.goto('/organizations/acme');
  await expect(page.getByText(/Showing data saved/)).toBeVisible();
  await expect(page.getByRole('button', { name: '3 unread notifications' })).toBeVisible();
  await context.setOffline(false);
});

test('another account on the same device gets none of the last account saved pages', async ({
  page,
  context,
  baseURL,
}) => {
  await saveOverview(page);
  // OAuth replaced the session without a sign-out: the cookie now names user 2.
  await context.addCookies([{ name: 'fixture_user', value: '2', url: baseURL! }]);
  await page.reload();
  await page.waitForLoadState('networkidle');
  await expectOfflineScreen(page, context);
});

test('starting a sign-in clears the saved pages', async ({ page, context }) => {
  await saveOverview(page);
  await page.goto('/api/v1/auth/login');
  await expectOfflineScreen(page, context);
});
