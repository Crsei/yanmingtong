import { createHash, randomUUID } from 'node:crypto';
import { resolve } from 'node:path';
import { expect, type Page } from '@playwright/test';
import type { components, Session } from '@yanmingtong/api-client';

function required(key: string) {
  const value = process.env[key];
  if (!value) throw new Error(`Missing ${key}; use the disposable live test launcher.`);
  return value;
}
export const single = { identifier: required('E2E_USER'), name: required('E2E_NAME'), password: required('E2E_PASSWORD') };
export const multi = { identifier: required('E2E_MULTI'), name: required('E2E_MULTI_NAME'), password: required('E2E_MULTI_PASSWORD') };
export const accountField = (page: Page) => page.getByRole('textbox', { name: '账号', exact: true });
export const passwordField = (page: Page) => page.getByLabel('密码', { exact: true });
export const submit = (page: Page) => page.getByRole('button', { name: '登录', exact: true });
export const loginURL = (url: URL) => url.pathname === '/login';

export async function credentials(page: Page, account = single) {
  await accountField(page).fill(account.identifier);
  const field = passwordField(page);
  // Never reveal a real test password or include it in a locator/assertion/call log.
  await expect(field).toHaveAttribute('type', 'password');
  await field.fill('');
  await field.focus();
  await page.keyboard.insertText(account.password);
}

export async function loggedIn(page: Page, name: string, path: '/home' | '/inbox') {
  await expect(page).toHaveURL(url => url.pathname === path);
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  const nav = page.getByRole('navigation', { name: '工作台导航' });
  await expect(nav.getByRole('link', { name: '我的工作台', exact: true })).toBeVisible();
  await expect(nav.getByRole('link', { name: '消息通知', exact: true })).toBeVisible();
}

// Only the three explicitly password-free, anonymous login states are eligible for evidence.
export async function capture(page: Page, name: 'login-normal' | 'login-invalid' | 'login-narrow') {
  expect(await passwordField(page).inputValue() === '').toBe(true);
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  await page.screenshot({ path: resolve(required('SCREENSHOT_DIR'), `${name}.png`), animations: 'disabled' });
}

export async function session(page: Page): Promise<Session> {
  const response = await page.request.get('/api/v1/me');
  expect(response.status()).toBe(200);
  return response.json();
}

export async function deliverMaterial(page: Page, current: Session) {
  // Tiny 1x1 PNG, uploaded through the actual B0 contract; no DB writes and no S3 cookie/CSRF headers.
  const data = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aF1sAAAAASUVORK5CYII=', 'base64');
  const headers = { Origin: new URL(page.url()).origin, 'X-CSRF-Token': current.csrfToken };
  const created = await page.request.post('/api/v1/uploads', {
    headers: { ...headers, 'Idempotency-Key': randomUUID() },
    data: { departmentId: current.departmentId, filename: 'browser-acceptance.png', contentType: 'image/png',
      size: data.byteLength, sha256: createHash('sha256').update(data).digest('hex') },
  });
  expect(created.status()).toBe(201);
  const ticket: components['schemas']['UploadTicket'] = await created.json();
  expect(new URL(ticket.url).origin).toBe(`http://${required('S3_ENDPOINT')}`);
  const uploaded = await fetch(ticket.url, { method: 'PUT', headers: ticket.headers, redirect: 'error', body: data });
  expect(uploaded.status).toBe(200);
  const completed = await page.request.post(`/api/v1/uploads/${ticket.id}/complete`, { headers });
  expect(completed.status()).toBe(200);
  return ticket.id;
}
