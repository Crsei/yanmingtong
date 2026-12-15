import { expect, test } from '@playwright/test';
import { accountField, capture, loginURL, passwordField, single, submit } from './live-fixture';

test('35:161 desktop login, password visibility, keyboard help and focus return', async ({ page }) => {
  await page.goto('/login');
  await expect(page.getByText('使用管理员分配的账号登录', { exact: true })).toBeVisible();
  await expect(accountField(page)).toHaveValue('');
  await expect(passwordField(page)).toHaveAttribute('type', 'password');
  await expect(submit(page)).toBeVisible();
  await capture(page, 'login-normal');

  // This is not an account credential. Actual provisioned passwords are never made visible.
  const sample = 'visibility-example';
  await passwordField(page).fill(sample);
  await page.getByRole('button', { name: '显示密码' }).click();
  await expect(passwordField(page)).toHaveAttribute('type', 'text');
  await expect(passwordField(page)).toHaveValue(sample);
  await page.getByRole('button', { name: '隐藏密码' }).click();
  await expect(passwordField(page)).toHaveAttribute('type', 'password');
  await passwordField(page).fill('');

  const trigger = page.getByRole('button', { name: '联系管理员', exact: true });
  await trigger.focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog');
  await expect(dialog).toBeVisible();
  const focusInside = () => dialog.evaluate(el => el.contains(document.activeElement));
  await expect.poll(focusInside).toBe(true);
  for (const key of ['Tab', 'Tab', 'Shift+Tab']) {
    await page.keyboard.press(key);
    expect(await focusInside()).toBe(true);
  }
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
  const forgot = page.getByRole('button', { name: '忘记密码请联系管理员' });
  await forgot.click();
  await expect(dialog).toContainText('请勿向任何人提供原密码');
  await dialog.getByRole('button', { name: '关闭' }).click();
  await expect(forgot).toBeFocused();
});

test('38:608 empty and malformed fields report their own errors', async ({ page }) => {
  await page.goto('/login');
  await submit(page).click();
  await expect(accountField(page)).toHaveAttribute('aria-invalid', 'true');
  await expect(passwordField(page)).toHaveAccessibleDescription(/密码不能为空/);
  await accountField(page).fill('not-an-email@');
  await submit(page).click();
  await expect(accountField(page)).toHaveAccessibleDescription(/请输入正确的手机号.*邮箱.*工号/);
  await expect(passwordField(page)).toHaveAttribute('aria-invalid', 'true');
  await expect(page.getByText(/请输入正确的手机号.*邮箱.*工号/)).toBeVisible();
  await expect(page.getByText('密码不能为空', { exact: true })).toBeVisible();
  await capture(page, 'login-invalid');
});

test('narrow login fits the viewport and the submit control stays reachable', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/login');
  await expect(accountField(page)).toBeVisible();
  await expect(submit(page)).toBeVisible();
  await capture(page, 'login-narrow');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  await submit(page).click();
  await expect(page.getByText('密码不能为空', { exact: true })).toBeVisible();
});

test('a well-formed identifier with the wrong password gets a real rejection', async ({ page }) => {
  await page.goto('/login');
  await accountField(page).fill(single.identifier);
  await passwordField(page).fill('deliberately-not-a-valid-password');
  const rejected = page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/sessions' && r.request().method() === 'POST');
  await submit(page).click();
  expect((await rejected).status()).toBe(401);
  await expect(page.getByText(/(账号|登录标识).*密码.*(错误|不正确)/)).toBeVisible();
  await expect(page).toHaveURL(loginURL);
  expect((await page.request.get('/api/v1/me')).status()).toBe(401);
});
