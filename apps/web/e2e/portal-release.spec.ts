import { expect, test, type Page } from '@playwright/test';
import type { Session } from '@yanmingtong/api-client';
import { loginPortal, portalPhoto } from './portal-fixture';

const destinations: Record<Exclude<Session['role'], 'guest'>, string> = {
  sales: '/sales/contracts', blogger: '/blogger/leads', academic: '/academic/deliveries',
  advisor: '/advising/students', teacher: '/teaching/lessons', finance: '/finance/lessons',
  director: '/management/personnel', student: '/student/resources', editor: '/content/reviews',
};
const publicPaths = ['/public', '/public/admissions', '/public/lectures', '/public/resources', '/public/items/00000000-0000-4000-8000-000000000001'];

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

for (const role of Object.keys(destinations) as (keyof typeof destinations)[]) test(`@portal-gate ${role} 正式工作台按岗位开放，跨岗直达被拒绝`, async ({ page }) => {
  const reads: string[] = [];
  page.on('request', request => reads.push(new URL(request.url()).pathname));
  const [access] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/me/dividend-access'),
    loginPortal(page, role),
  ]);
  expect(await access.json()).toBe(role === 'director');
  const rail = page.getByRole('navigation', { name: '工作台导航' });
  const main = page.getByRole('main');
  const destination = destinations[role];
  const denied = role === 'academic' ? '/advising/students' : '/academic/students';
  await expect(rail.locator('a[href="/home"]')).toBeVisible();
  await expect(rail.locator('a[href="/system"]')).toHaveCount(role === 'director' ? 1 : 0);
  await expect(rail.locator(`a[href="${denied}"]`)).toHaveCount(0);
  await expect(rail.locator('a[href="/finance/dividends"]')).toHaveCount(role === 'director' ? 1 : 0);
  if (role === 'academic' || role === 'advisor') {
    await expect(main.getByRole('heading', { level: 1, name: role === 'academic' ? '教务工作台' : '我的专业学生' })).toBeVisible();
    if (role === 'academic') await expect(main.getByRole('region', { name: '临近截止交付' })).toBeVisible();
    await expect(main.getByRole('status').filter({ hasText: '正在' })).toHaveCount(0);
    await expect(rail.getByRole('link', { name: '消息通知' })).toBeVisible();
    await expect(rail.getByRole('link', { name: role === 'academic' ? '入学规划' : '资料中心' })).toBeVisible();
    await portalPhoto(page, `release-${role}`);
  }
  await rail.locator(`a[href="${destination}"]`).click();
  await expect(page).toHaveURL(url => url.pathname === destination);
  await expect(main.getByRole('heading', { level: 1 })).toBeVisible();
  await page.reload();
  await expect(main.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(main.getByRole('status').filter({ hasText: '正在' })).toHaveCount(0);
  await expect(main.getByRole('alert')).toHaveCount(0);
  await page.goto(denied);
  await expect(main.getByRole('heading', { name: '当前身份无法访问此页面' })).toBeVisible();
  expect(reads).not.toContain(role === 'academic' ? '/api/v1/advising/students' : '/api/v1/academic/intakes');
  expect(reads).not.toContain('/api/v1/system/workspace');
  await page.goto('/system/workspace');
  if (role === 'director') {
    await expect(page.getByRole('heading', { name: '部门岗位预览' })).toBeVisible();
    await expect(page.getByRole('combobox', { name: '查看部门' }).locator('option')).toHaveCount(1);
  } else {
    await expect(page).toHaveURL(url => url.pathname === '/home');
    await expect(rail).toBeVisible();
    expect(reads).not.toContain('/api/v1/system/workspace');
  }
});

test('@portal-gate 游客不能通过直达链接打开购买或员工业务', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if (path.startsWith('/api/') && !['/api/v1/me', '/api/v1/me/notifications', '/api/v1/me/notifications/stream'].includes(path)) reads.push(path);
  });
  await loginPortal(page, 'guest');
  for (const path of ['/guest/offers', '/guest/orders', '/guest/orders/00000000-0000-4000-8000-000000000001', '/guest/entitlements', '/academic/students']) {
    await page.goto(path);
    await expect(page.getByRole('heading', { name: '当前环境未开放此工作区' })).toBeVisible();
  }
  expect(reads).toEqual([]);
  await publicGate(await page.context().newPage());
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
