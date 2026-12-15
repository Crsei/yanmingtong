import { createHash, randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalHeaders, portalPhoto } from './portal-fixture';

type S = components['schemas'];

test('@portal 博主私有配图、草稿重登、冲突恢复、登记发布与转介关联', async ({ page }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 375, height: 812 });
  const tag = randomUUID().slice(0, 8);
  const topic = `选题-${tag}`;
  const account = `专栏-${tag}`;
  const script = '研究计划\n<script>这只是稿件中的文字</script>';
  const url = `https://portal-source.invalid/post/${tag}`;
  const drafts = '/api/v1/blogger/promotion-drafts';
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await loginPortal(page, 'blogger');
  await page.goto('/blogger/promotions');
  await button('新建草稿').click();
  await page.getByLabel('选题').fill(topic);
  await page.getByLabel('脚本').fill(script);
  await page.getByLabel('宣发平台').fill('校园专栏');
  await page.getByLabel('发布账号').fill(account);
  await button('添加配图').click();
  const image = await page.getByRole('heading', { name: '编写宣发' }).screenshot({ type: 'png' });
  const [completed] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && /^\/api\/v1\/uploads\/[\da-f-]+\/complete$/.test(new URL(r.url()).pathname)),
    page.getByLabel('选择配图').setInputFiles({ name: 'cover.png', mimeType: 'image/png', buffer: image }),
  ]);
  expect(completed.status()).toBe(200);
  const file: S['FileView'] = await completed.json();
  const [first] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname.startsWith(`${drafts}/`)),
    button('保存草稿').click(),
  ]);
  expect(first.status()).toBe(200);
  const draft: S['PromotionDraft'] = await first.json();
  const path = `${drafts}/${draft.id}`;
  expect(draft).toMatchObject({ topic, script, imageIds: [file.id], version: 1 });
  expect(draft.promotionId).toBeUndefined();
  await expect(page.getByText('草稿已保存 · 第 1 版')).toBeVisible();
  await page.goto('/blogger/leads');
  const choices = page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/blogger/promotions');
  await button('登记获客').click();
  expect((await choices).status()).toBe(200);
  await expect(page.getByRole('option', { name: new RegExp(account) })).toHaveCount(0);
  const session = await loginPortal(page, 'blogger');
  await page.goto('/blogger/promotions');
  const card = page.getByRole('listitem').filter({ hasText: topic });
  await card.getByRole('button', { name: '继续编辑' }).click();
  await expect(page.getByLabel('脚本')).toHaveValue(script);
  const [download, access] = await Promise.all([
    page.waitForEvent('download'),
    page.waitForResponse(r => new URL(r.url()).pathname === `/api/v1/files/${file.id}/access`),
    page.getByRole('link', { name: '下载配图 1' }).click(),
  ]);
  expect(access.status()).toBe(200);
  const stream = await download.createReadStream();
  if (!stream) throw new Error('配图下载没有内容流');
  const digest = createHash('sha256');
  for await (const chunk of stream) digest.update(chunk);
  expect(digest.digest('hex')).toBe(createHash('sha256').update(image).digest('hex'));
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await portalPhoto(page, 'blogger-draft-mobile');

  // A second editor has saved since the browser opened the manuscript.
  const second = await page.request.put(path, { headers: portalHeaders(session), data: {
    topic, script, account, platform: draft.platform, notes: '另一端的更新', imageIds: [file.id], expectedVersion: 1,
  } satisfies S['PromotionDraftInput'] });
  expect(second.status()).toBe(200);
  await page.getByLabel('发布链接').fill(url);
  await button('保存草稿').click();
  await expect(page.getByRole('alert')).toContainText('稿件已更新');
  await expect(page.getByLabel('发布链接')).toHaveValue(url);
  page.once('dialog', dialog => dialog.accept());
  await button('重新载入最新版本').click();
  await expect(page.getByLabel('备注')).toHaveValue('另一端的更新');
  await page.getByLabel('发布链接').fill(url);
  await button('保存草稿').click();
  await expect(page.getByText('草稿已保存 · 第 3 版')).toBeVisible();
  await expect(button('登记发布')).toBeDisabled();
  await page.getByLabel('我确认此链接已在外部平台发布').check();
  const [published] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === `${path}/publish`), button('登记发布').click(),
  ]);
  expect(published.status()).toBe(200);
  const receipt: S['PromotionDraft'] = await published.json();
  expect(receipt.promotionId).toBeTruthy();
  await expect(page.getByText('第 4 版 · 登记发布')).toBeVisible();
  await page.reload();
  await card.getByRole('button', { name: '查看原稿' }).click();
  await expect(page.getByLabel('选题')).toBeDisabled();
  await expect(button('保存草稿')).toHaveCount(0);
  await expect(page.getByRole('link', { name: url })).toBeVisible();
  await page.goto('/blogger/leads');
  await button('登记获客').click();
  await page.getByLabel('微信名').fill(`读者-${tag}`);
  await page.getByLabel('拉群时间').fill('2026-05-01T13:30');
  await page.getByLabel('申请方向').selectOption('设计');
  await page.getByLabel('报班意向').fill('计划咨询');
  await page.getByLabel('获客来源').selectOption('图文');
  await page.getByLabel('登记单价').fill('10.50');
  await page.getByLabel('关联宣发').selectOption(receipt.promotionId!);
  const [created] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/v1/blogger/leads'),
    button('保存获客').click(),
  ]);
  expect(created.status()).toBe(201);
  expect(await created.json()).toMatchObject({ promotionId: receipt.promotionId, wechatName: `读者-${tag}` });
});
