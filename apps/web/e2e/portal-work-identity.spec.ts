import { expect, test, type Page } from '@playwright/test';
import type { Session } from '@yanmingtong/api-client';
import { portalEnv, portalHeaders, portalPhoto } from './portal-fixture';
import { createLead } from './sales-fixture';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByRole('textbox', { name: '账号', exact: true }).fill(portalEnv('E2E_STAFF_ID'));
  await page.getByLabel('密码', { exact: true }).focus();
  await page.keyboard.insertText(portalEnv('E2E_STAFF_PASSWORD'));
  await page.getByRole('button', { name: '登录', exact: true }).click();
}
async function me(page: Page): Promise<Session> {
  const response = await page.request.get('/api/v1/me');
  expect(response.status()).toBe(200);
  return response.json();
}
const trigger = (page: Page) => page.getByRole('button', { name: /^切换工作身份/ });
const chooser = (page: Page) => page.getByRole('dialog', { name: '切换工作身份', exact: true });
const job = (page: Page, name: RegExp) => chooser(page).getByRole('button', { name });

async function cancelSwitch(page: Page) {
  await trigger(page).click();
  const confirm = page.waitForEvent('dialog');
  const clicked = job(page, /设计中心.*教务/).click();
  const dialog = await confirm;
  const text = dialog.message();
  await dialog.dismiss();
  await clicked;
  expect(text).toContain('未保存');
  await expect(chooser(page)).toBeHidden();
}

test('员工在两个部门、同部门不同岗位间切换，保护草稿并记住有效身份 @portal', async ({ page, context }) => {
  await signIn(page);
  const choices = page.getByRole('group', { name: '选择登录身份' });
  await expect(choices.getByRole('radio', { name: /设计中心.*学管.*视觉传达/ })).toBeVisible();
  await choices.getByRole('radio', { name: /销售中心.*销售/ }).check();
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await expect(trigger(page)).toBeVisible();
  const sales = await me(page);
  expect(sales.role).toBe('sales');
  const lead = await createLead(page.request, portalHeaders(sales), '销售中心独有的客户', '兼岗验收');
  await page.goto(`/sales/contracts/${lead.id}`);
  const draft = page.getByLabel('层次', { exact: true });
  await draft.fill('未提交的规划');
  await cancelSwitch(page);
  await expect(draft).toHaveValue('未提交的规划');
  const second = await context.newPage();
  await second.goto('/home');
  await cancelSwitch(second);
  await expect(draft).toHaveValue('未提交的规划');
  await trigger(second).click();
  const active = job(second, /销售中心.*销售/);
  await expect(active).toBeDisabled();
  await expect(active).toContainText(/跟进中线索\s*1/);
  await expect(active).toContainText(/未读/);
  await expect(job(second, /设计中心.*销售/)).toContainText(/跟进中线索\s*0/);
  await expect(chooser(second)).not.toContainText(lead.customerName);
  await portalPhoto(second, 'work-identities');
  second.once('dialog', d => d.accept());
  const switched = second.waitForResponse(r => r.url().endsWith('/api/v1/sessions/switch'));
  await job(second, /设计中心.*教务/).click();
  expect((await switched).status()).toBe(204);
  for (const tab of [page, second]) {
    await expect(tab.getByRole('heading', { name: '教务工作台', exact: true })).toBeVisible();
    await expect(tab).toHaveURL(url => url.pathname === '/home');
    await expect(tab.getByRole('link', { name: '客户跟进' })).toHaveCount(0);
    await expect(tab.getByText(lead.customerName)).toHaveCount(0);
  }
  const academic = await me(second);
  expect(academic.departmentName).toBe('设计中心');
  expect(academic.csrfToken !== sales.csrfToken).toBe(true);
  expect((await second.request.get(`/api/v1/sales/leads/${lead.id}`)).status()).toBe(403);
  await page.close();
  await second.setViewportSize({ width: 375, height: 812 });
  await trigger(second).click();
  await expect(job(second, /设计中心.*教务/)).toBeDisabled();
  expect(await second.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await portalPhoto(second, 'work-identities-narrow');
  await job(second, /设计中心.*销售/).click();
  await expect(second.getByRole('navigation', { name: '工作台导航' }).getByRole('link', { name: /客户跟进/ })).toBeVisible();
  const changed = await me(second);
  expect(changed.departmentId).toBe(academic.departmentId);
  expect(changed.role).toBe('sales');
  expect((await second.request.get(`/api/v1/sales/leads/${lead.id}`)).status()).toBe(404);
  await second.getByRole('button', { name: '退出登录' }).click();
  await expect(second).toHaveURL(url => url.pathname === '/login');
  await signIn(second);
  await expect(trigger(second)).toBeVisible();
  expect((await me(second)).bindingId).toBe(changed.bindingId);
});
