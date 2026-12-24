import { expect, test, type Page } from '@playwright/test';
import type { Session } from '@yanmingtong/api-client';
import { loginPortal } from './portal-fixture';

// Ordinary roles in the release bundle get identity and notifications only.
// Never fetch the system directory or /me/dividend-access on their behalf.
const privatePaths: Record<Session['role'], string[]> = {
  sales: ['/sales/leads', '/sales/contracts', '/sales/commissions'],
  blogger: ['/blogger/promotions', '/blogger/leads'],
  academic: ['/academic/students', '/academic/deliveries', '/tickets'],
  advisor: ['/advising/students', '/advising/messages'],
  teacher: ['/teaching/tasks', '/teaching/settlements'],
  finance: ['/finance/reviews', '/finance/dividends'],
  director: ['/management/operations', '/finance/expenses', '/tickets'],
  student: ['/student/tasks', '/student/admissions'],
  editor: ['/content/reviews'],
  guest: ['/guest/offers', '/guest/orders', '/guest/orders/00000000-0000-4000-8000-000000000001', '/guest/entitlements'],
};
const publicPaths = ['/public', '/public/admissions', '/public/lectures', '/public/resources', '/public/items/00000000-0000-4000-8000-000000000001'];
const allowed = ['/api/v1/me', '/api/v1/me/notifications', '/api/v1/me/notifications/stream'];

async function publicGate(page: Page) {
  const reads: string[] = [];
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/')) reads.push(path);
  });
  for (const path of publicPaths) {
    await page.goto(path);
    await expect(page.getByRole('heading', { name: '当前环境未开放此工作区' })).toBeVisible();
    await expect(page.getByRole('navigation', { name: '公共目录' })).toHaveCount(0);
  }
  expect(reads).toEqual([]);
}

for (const role of Object.keys(privatePaths) as Session['role'][]) test(`@portal-gate ${role} 默认包只开放身份与通知，直达也不读取业务`, async ({ page }) => {
  const business: string[] = [];
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/') && !allowed.includes(path)) business.push(path);
  });
  const [inbox] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/me/notifications'),
    loginPortal(page, role),
  ]);
  expect(inbox.status()).toBe(200);
  const rail = page.getByRole('navigation', { name: '工作台导航' });
  await expect(rail.locator('a[href="/home"]')).toBeVisible();
  await expect(rail.locator('a[href="/inbox"]')).toBeVisible();
  await expect(rail.locator('a[href="/system"]')).toHaveCount(role === 'director' ? 1 : 0);
  await expect(rail.locator('a:not([href="/home"]):not([href="/inbox"]):not([href="/system"])')).toHaveCount(0);
  for (const path of privatePaths[role]) {
    await page.goto(path);
    const denied = path === '/sales/leads' ? '当前环境未开放销售工作台' : '当前环境未开放此工作区';
    await expect(page.getByRole('heading', { name: denied })).toBeVisible();
    await expect(rail.locator(`a[href="${path}"]`)).toHaveCount(0);
  }
  expect(business).toEqual([]);
  await page.goto('/system/workspace');
  if (role === 'director') {
    await expect(page.getByRole('heading', { name: '部门岗位预览' })).toBeVisible();
    await expect(page.getByRole('combobox', { name: '查看部门' }).locator('option')).toHaveCount(1);
    expect([...new Set(business)]).toEqual(['/api/v1/system/workspace']);
    return;
  }
  await expect(page).toHaveURL(url => url.pathname === '/home');
  await expect(rail).toBeVisible();
  await expect(page.getByRole('link', { name: '全局工作台' })).toHaveCount(0);
  expect(business).toEqual([]);
  if (role === 'guest') await publicGate(await page.context().newPage());
});

test('@portal-gate 匿名访问不展示公开目录，受保护深链只回登录页', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/')) reads.push(path);
  });
  for (const path of ['/content/reviews', '/system/workspace']) {
    reads.length = 0;
    const [identity, setup] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/me'),
      page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/system/bootstrap'),
      page.goto(path),
    ]);
    expect(identity.status()).toBe(401);
    await expect(page).toHaveURL(url => url.pathname === '/login');
    await expect(page.getByRole('button', { name: '登录', exact: true })).toBeVisible();
    await expect(page.locator('a[href="/public"], a[href^="/public/"], a[href^="/system/"]')).toHaveCount(0);
    // Login checks only the public one-bit setup status, never the protected directory.
    expect(await setup.json()).toEqual({ available: false });
    expect([...new Set(reads)].sort()).toEqual(['/api/v1/me', '/api/v1/system/bootstrap']);
  }
  await publicGate(page);
});
