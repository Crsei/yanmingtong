import { expect, test } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { accountField, credentials, deliverMaterial, loggedIn, loginURL, multi, passwordField, session, single, submit } from './live-fixture';

test('login → home → real worker notification → persisted read → logout', async ({ page, request }) => {
  await page.goto('/login');
  await credentials(page);
  await submit(page).click();
  await loggedIn(page, single.name, '/home');
  const current = await session(page);
  expect(current.displayName).toBe(single.name);
  await page.getByRole('navigation', { name: '工作台导航' }).getByRole('link', { name: '消息通知' }).click();
  await loggedIn(page, single.name, '/inbox');
  await expect(page.getByText('暂无消息', { exact: true })).toBeVisible();
  const resourceId = await deliverMaterial(page, current);
  const ready = page.getByText('文件已就绪', { exact: true });
  await expect(ready).toBeVisible({ timeout: 20_000 });
  await page.getByRole('button', { name: '标为已读', exact: true }).click();
  await expect(page.getByText('已读', { exact: true })).toBeVisible();
  await page.reload();
  await expect(ready).toBeVisible();
  await expect(page.getByText('已读', { exact: true })).toBeVisible();
  const reply = await page.request.get('/api/v1/me/notifications');
  expect(reply.status()).toBe(200);
  const inbox: components['schemas']['NotificationPage'] = await reply.json();
  expect(inbox.items.find(item => item.kind === 'file.ready' && item.resourceId === resourceId)?.readAt).toBeTruthy();

  const cookie = (await page.context().cookies()).find(c => c.name === '__Host-ymt_session');
  if (!cookie?.httpOnly || !cookie.secure) throw new Error('Missing Secure HttpOnly session cookie');
  await page.getByRole('button', { name: '退出登录' }).click();
  await expect(page).toHaveURL(loginURL);
  // Removing the cookie in this tab is not sufficient: the previous cookie must be revoked at the API.
  const revoked = await request.get('/api/v1/me', { headers: { Cookie: `${cookie.name}=${cookie.value}` } });
  expect(revoked.status()).toBe(401);
  for (const path of ['/home', '/inbox']) {
    await page.goto(path);
    await expect(page).toHaveURL(loginURL);
    await expect(accountField(page)).toBeVisible();
    await expect(page.getByText(single.name, { exact: true })).toHaveCount(0);
    await expect(ready).toHaveCount(0);
  }
});

test('protected inbox deep link returns after login; remember stores only the identifier', async ({ page }) => {
  await page.goto('/inbox');
  await expect(page).toHaveURL(url => loginURL(url) && url.searchParams.get('returnTo') === '/inbox');
  const remember = page.getByRole('checkbox', { name: '记住账号' });
  await remember.check();
  await credentials(page);
  await submit(page).click();
  await loggedIn(page, single.name, '/inbox');
  const current = await session(page);
  const cookie = (await page.context().cookies()).find(c => c.name === '__Host-ymt_session');
  if (!cookie) throw new Error('Missing browser session');
  // Compare private values in memory only. Never attach a storage dump, cookie jar or actual password.
  const leaked = await page.evaluate(secrets => {
    const persisted = [JSON.stringify(localStorage), JSON.stringify(sessionStorage), location.href, document.cookie];
    return secrets.some(secret => persisted.some(value => value.includes(secret)));
  }, [single.password, current.csrfToken, current.bindingId, current.departmentId, current.userId, current.displayName, cookie.value]);
  expect(leaked).toBe(false);
  await page.getByRole('button', { name: '退出登录' }).click();
  await expect(page).toHaveURL(loginURL);
  await page.reload();
  await expect(accountField(page)).toHaveValue(single.identifier);
  expect(await passwordField(page).inputValue() === '').toBe(true);
  await expect(remember).toBeChecked();

  await remember.uncheck();
  await credentials(page);
  await submit(page).click();
  await expect(page.getByRole('button', { name: '退出登录' })).toBeVisible();
  await page.getByRole('button', { name: '退出登录' }).click();
  await expect(page).toHaveURL(loginURL);
  await page.reload();
  await expect(accountField(page)).toHaveValue('');
  expect(await passwordField(page).inputValue() === '').toBe(true);
});

test('two-tab logout clears the old identity; a dual-role account must explicitly choose a binding', async ({ page, context }) => {
  await page.goto('/login');
  await credentials(page);
  await submit(page).click();
  await loggedIn(page, single.name, '/home');
  const second = await context.newPage();
  await second.goto('/inbox');
  await loggedIn(second, single.name, '/inbox');
  await second.getByRole('button', { name: '退出登录' }).click();
  await expect(second).toHaveURL(loginURL);
  await page.bringToFront();
  await expect(page).toHaveURL(loginURL);
  await expect(page.getByText(single.name, { exact: true })).toHaveCount(0);

  await second.bringToFront();
  await second.goto('/login');
  await credentials(second, multi);
  const selection = second.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/sessions' && r.request().method() === 'POST');
  await submit(second).click();
  const challenge = await selection;
  expect(challenge.status()).toBe(409);
  const problem: components['schemas']['ApiError'] = await challenge.json();
  expect(problem.code).toBe('binding_required');
  const finance = problem.bindings?.find(choice => choice.role === 'finance');
  if (!finance) throw new Error('Setup expects an authorized finance binding');
  expect((await second.request.get('/api/v1/me')).status()).toBe(401);
  const group = second.getByRole('group', { name: '选择登录身份' });
  const roles = group.getByRole('radio');
  await expect(roles).toHaveCount(2);
  for (const option of await roles.all()) await expect(option).not.toBeChecked();
  await expect(group).not.toContainText(finance.departmentId);
  await group.getByRole('radio', { name: /E2EB.*财务/ }).check();
  await submit(second).click();
  await loggedIn(second, multi.name, '/home');
  const chosen = await session(second);
  expect([chosen.role, chosen.bindingId, chosen.departmentId]).toEqual(['finance', finance.id, finance.departmentId]);
  await page.bringToFront();
  // Without a reload, the first tab must discard its previous identity and use the new cookie.
  await expect(page.getByText(multi.name, { exact: true }).first()).toBeVisible();
  await page.getByRole('navigation', { name: '工作台导航' }).getByRole('link', { name: '消息通知' }).click();
  await loggedIn(page, multi.name, '/inbox');
  await expect(page.getByText('暂无消息', { exact: true })).toBeVisible();
  await expect(page.getByText(single.name, { exact: true })).toHaveCount(0);
  await expect(page.getByText('文件已就绪', { exact: true })).toHaveCount(0);
});
