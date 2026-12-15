import { expect, test } from '@playwright/test';
import { createLead, loginAPI, observeSalesReads, salesPath } from './sales-fixture';

// Run only against dist (normal production mode), never the sales-preview bundle.
test('@sales-gate production keeps the workspace closed even for the owning salesperson', async ({ page }) => {
  const owner = await loginAPI(page.request, 'OWNER');
  const lead = await createLead(page.request, owner, '生产门禁验收客户', '仅隔离验收');
  const reads = observeSalesReads(page);
  await page.goto('/home');
  await expect(page.getByRole('navigation', { name: '工作台导航' })).toBeVisible();
  await expect(page.getByRole('link', { name: '销售获客', exact: true })).toHaveCount(0);
  for (const path of [salesPath, `${salesPath}/${lead.id}`]) {
    await page.goto(path);
    await expect(page.getByRole('heading', { name: '当前环境未开放销售工作台', exact: true })).toBeVisible();
    await expect(page.getByText(lead.customerName, { exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /新增客户|新增跟进/ })).toHaveCount(0);
  }
  expect(reads).toEqual([]);
});
