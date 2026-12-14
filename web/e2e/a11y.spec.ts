import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';

const pages = {
  home: '/',
  directory: '/organizations',
  scores: '/organizations/acme/scores',
  overview: '/organizations/acme',
  analytics: '/organizations/acme/analytics',
  people: '/organizations/acme/people',
  repositories: '/organizations/acme/repositories',
  access: '/organizations/acme/access',
  publicOverview: '/organizations/globex',
  publicScores: '/organizations/globex/scores',
  notificationSettings: '/settings/notifications',
};

// Summarised so a failure names the rule and the node instead of dumping the whole report.
async function violations(page: Page) {
  const results = await new AxeBuilder({ page }).analyze();
  return results.violations.map(({ id, help, nodes }) => ({
    id,
    help,
    nodes: nodes.map(
      node => `${node.target.join(' ')} :: ${node.failureSummary?.split('\n')[1]?.trim()}`
    ),
  }));
}

// Contrast differs per theme, and jsdom cannot check it, so both themes run here.
for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(`${colorScheme} theme`, () => {
    test.use({ colorScheme });

    for (const [name, path] of Object.entries(pages)) {
      test(`${name} has no axe violations`, async ({ page }) => {
        await page.goto(path);
        await page.waitForLoadState('networkidle');
        expect(await violations(page)).toEqual([]);
      });
    }

    test('access statuses show their word', async ({ page }) => {
      await page.goto(pages.access);
      const permissions = page.getByRole('region', { name: 'Permissions' });
      await expect(permissions.getByText('Granted', { exact: true }).last()).toBeVisible();
      await expect(permissions.getByText('Missing', { exact: true }).first()).toBeVisible();
      await expect(page.getByText('Not subscribed', { exact: true }).first()).toBeVisible();
      await expect(page.getByText('Active', { exact: true }).first()).toBeVisible();
    });

    test('the people change sheet has no axe violations', async ({ page }) => {
      await page.goto(pages.people);
      await page.getByRole('button', { name: 'New change' }).click();
      await expect(page.getByRole('dialog', { name: 'New change' })).toBeVisible();
      expect(await violations(page)).toEqual([]);
    });
  });
}
