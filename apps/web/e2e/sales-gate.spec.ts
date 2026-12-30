import { expect, test } from '@playwright/test';
import { createLead, loginAPI, salesPath } from './sales-fixture';

// Run only against dist (normal production mode), never the sales-preview bundle.
test('@sales-gate 销售从正式工作台进入本人客户列表和详情', async ({ page }) => {
  const owner = await loginAPI(page.request, 'OWNER');
  const lead = await createLead(page.request, owner, '生产门禁验收客户', '仅隔离验收');
  await page.goto('/home');
  await page.getByRole('navigation', { name: '工作台导航' }).getByRole('link', { name: '客户跟进' }).click();
  await expect(page).toHaveURL(url => url.pathname === salesPath);
  await page.getByRole('link', { name: lead.customerName, exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === `${salesPath}/${lead.id}`);
  await page.reload();
  const detail = page.getByRole('dialog', { name: `${lead.customerName} · 客户详情` });
  await expect(detail.getByRole('button', { name: '基本信息', exact: true, pressed: true })).toBeVisible();
  await expect(detail.getByRole('button', { name: '学生服务初始信息' })).toBeVisible();
});
