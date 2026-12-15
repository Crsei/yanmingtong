import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalHeaders } from './portal-fixture';
import { createLead } from './sales-fixture';

test('服务规划按稳定条目重排，遇到其他编辑不会覆盖新版本 @portal', async ({ page }) => {
  const headers = portalHeaders(await loginPortal(page, 'sales'));
  const lead = await createLead(page.request, headers, `交付核对-${randomUUID().slice(0, 8)}`, '规划验收');
  const apiPath = `/api/v1/sales/leads/${lead.id}/plan`;
  const initial = await page.request.put(apiPath, { headers, data: {
    expectedVersion: lead.version, serviceProfile: { level: '本科' }, deliveryItems: [
      { content: '同名交付', target: '第一项' }, { content: '同名交付', target: '第二项' },
    ],
  } satisfies components['schemas']['PlanInput'] });
  expect(initial.status()).toBe(200);
  const before: components['schemas']['PlanView'] = await initial.json();
  await page.goto(`/sales/contracts/${lead.id}`);
  const row = (n: number) => page.getByRole('group', { name: `交付 ${n}`, exact: true });
  await row(2).getByRole('button', { name: '上移' }).click();
  await row(1).getByLabel('交付目标', { exact: true }).fill('修订后的第二项');
  const put = page.waitForResponse(r => r.request().method() === 'PUT' && r.url().endsWith(apiPath));
  await page.getByRole('button', { name: '保存服务规划' }).click();
  const saved = await put;
  expect(saved.status()).toBe(200);
  const after: components['schemas']['PlanView'] = await saved.json();
  expect(after.deliveryItems.map(d => d.id)).toEqual(before.deliveryItems.map(d => d.id).reverse());
  expect(after.deliveryItems.map(d => d.target)).toEqual(['修订后的第二项', '第一项']);

  const level = page.getByLabel('层次', { exact: true });
  await level.fill('本地尚未保存');
  const concurrent = await page.request.put(apiPath, { headers, data: {
    expectedVersion: after.version, serviceProfile: { level: '另一窗口已保存' }, deliveryItems: after.deliveryItems,
  } satisfies components['schemas']['PlanInput'] });
  expect(concurrent.status()).toBe(200);
  await page.getByRole('button', { name: '保存服务规划' }).click();
  const adopt = page.getByRole('button', { name: '采用服务端规划并重新编辑' });
  await expect(adopt).toBeEnabled();
  await expect(level).toHaveValue('本地尚未保存');
  await expect(page.getByRole('button', { name: '保存服务规划' })).toBeDisabled();
  await adopt.click();
  await expect(level).toHaveValue('另一窗口已保存');
  await expect(row(1).getByLabel('交付目标', { exact: true })).toHaveValue('修订后的第二项');
});
