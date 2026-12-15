import { resolve } from 'node:path';
import { expect, type APIRequestContext, type Page } from '@playwright/test';
import type { components, Session } from '@yanmingtong/api-client';

export type Lead = components['schemas']['Lead'];
type Actor = 'OWNER' | 'PEER' | 'BLOGGER' | 'OTHER';
const roles = { OWNER: 'sales', PEER: 'sales', BLOGGER: 'blogger', OTHER: 'academic' } as const;
export const salesApi = '/api/v1/sales/leads';
export const salesPath = '/sales/leads';
export const openStatuses = ['待接待', '一咨', '试听课进行中', '方案沟通第一轮', '方案沟通第二轮', '方案沟通第三轮', '合同修改敲定', '逼单', '暂缓跟进', '放弃签单'];

function required(key: string) {
  const value = process.env[key];
  if (!value) throw new Error(`Missing ${key}; use the disposable sales launcher.`);
  return value;
}

// APIRequestContext is either a single test's isolated cookie jar or the one shared by page.request.
// No ambient storageState, user profile, session token or persistent fixture file is used.
export async function loginAPI(request: APIRequestContext, actor: Actor) {
  const response = await request.post('/api/v1/sessions', {
    headers: { Origin: required('WEB_ORIGIN') },
    data: { identifier: required(`E2E_${actor}_ID`), password: required(`E2E_${actor}_PASSWORD`) },
  });
  expect(response.status()).toBe(200);
  const session: Session = await response.json();
  expect(session.role).toBe(roles[actor]);
  return { Origin: required('WEB_ORIGIN'), 'X-CSRF-Token': session.csrfToken };
}
export async function loginForm(page: Page, actor: Actor) {
  await page.getByRole('textbox', { name: '账号', exact: true }).fill(required(`E2E_${actor}_ID`));
  const password = page.getByLabel('密码', { exact: true });
  await expect(password).toHaveAttribute('type', 'password');
  await password.focus();
  await page.keyboard.insertText(required(`E2E_${actor}_PASSWORD`));
  await page.getByRole('button', { name: '登录', exact: true }).click();
}

export async function createLead(request: APIRequestContext, headers: Record<string, string>, customerName: string, nickname: string) {
  const data = { customerName, nickname, date: '2026-09-08', source: '验收展会', project: '设计咨询', schoolMajor: '视觉传达', currency: 'CNY', quotedAmount: '128.75' } satisfies components['schemas']['LeadInput'];
  const response = await request.post(salesApi, { headers, data });
  expect(response.status()).toBe(201);
  return await response.json() as Lead;
}
export async function referral(request: APIRequestContext, headers: Record<string, string>, customerName: string, wechatName: string) {
  const data = { customerName, wechatName, groupedAt: '2026-09-08T08:00:00Z', direction: '设计', intention: '咨询作品集', source: '图文', unitPrice: '25.50', currency: 'CNY' } satisfies components['schemas']['ReferralInput'];
  const response = await request.post('/api/v1/blogger/leads', { headers, data });
  expect(response.status()).toBe(201);
  return await response.json() as components['schemas']['Referral'];
}
export async function readLead(request: APIRequestContext, id: string) {
  const response = await request.get(`${salesApi}/${id}`);
  expect(response.status()).toBe(200);
  return await response.json() as Lead;
}

export async function evidence(page: Page, name: 'sales-list' | 'sales-detail' | 'sales-follow-up', focus: () => Promise<void>) {
  // Only reachable for a logged-in fixture, after the real page/editor's content has settled.
  for (const size of [{ width: 1440, height: 900 }, { width: 375, height: 812 }]) {
    await page.setViewportSize(size);
    await focus();
    await expect(page).toHaveURL(url => url.pathname === salesPath || url.pathname.startsWith(`${salesPath}/`));
    await expect(page.locator('input[type=password]')).toHaveCount(0);
    await page.evaluate(() => document.fonts.ready.then(() => undefined));
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    if (size.width !== 375 || name === 'sales-list') {
      const filename = size.width === 375 ? 'sales-narrow.png' : `${name}.png`;
      await page.screenshot({ path: resolve(required('SCREENSHOT_DIR'), filename), animations: 'disabled' });
    }
  }
  await page.setViewportSize({ width: 1440, height: 900 });
}

export function observeSalesReads(page: Page) {
  const paths: string[] = [];
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if (request.method() === 'GET' && path.startsWith('/api/v1/sales/')) paths.push(path);
  });
  return paths;
}
