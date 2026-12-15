import { expect, test } from '@playwright/test';
import { credentials, loggedIn, loginURL, single, submit } from './live-fixture';

test('untrusted return targets stay inside the application; a large cursor is not rounded', async ({ page }) => {
  await page.goto('/login?returnTo=%2F%2Fexample.invalid%2Fleave');
  await credentials(page);
  await submit(page).click();
  await loggedIn(page, single.name, '/home');
  const cursor = '9223372036854775806';
  const loaded = page.waitForResponse(response => {
    const url = new URL(response.url());
    return url.pathname === '/api/v1/me/notifications' && url.searchParams.get('cursor') === cursor;
  });
  await page.goto(`/inbox?cursor=${cursor}`);
  expect((await loaded).status()).toBe(200);
  await page.getByRole('link', { name: '返回最新通知' }).click();
  await expect(page).toHaveURL(url => url.pathname === '/inbox' && !url.searchParams.has('cursor'));
});

test('network loss cannot report successful logout; a retry revokes the cookie', async ({ page, context }) => {
  await page.goto('/login');
  await credentials(page);
  await submit(page).click();
  await loggedIn(page, single.name, '/home');
  await context.setOffline(true);
  await page.getByRole('button', { name: '退出登录' }).click();
  await expect(page.getByRole('alert').getByText(/检查连接后重试/).first()).toBeVisible();
  await expect(page).toHaveURL(url => url.pathname === '/home');
  await context.setOffline(false);
  await expect(page.getByRole('button', { name: '退出登录' })).toBeEnabled();
  await page.getByRole('button', { name: '退出登录' }).click();
  await expect(page).toHaveURL(loginURL);
  expect((await page.request.get('/api/v1/me')).status()).toBe(401);
});
