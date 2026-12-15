import { expect, test } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalEnv, portalHeaders, portalPhoto, signedDelivery } from './portal-fixture';

type S = components['schemas'];

test('@portal 教务人工催办丢响应后按原键取回回执，教师只读本次说明，撤销即失权', async ({ page }) => {
  const { deliveryId } = await signedDelivery(page, 'paper');
  const path = `/academic/deliveries/${deliveryId}`;
  const history = `/api/v1${path}/reminders`;
  const note = `请核对初稿并反馈修改进度 ${deliveryId.slice(0, 8)}`;
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/academic/overview');
  await page.getByLabel('学生或交付内容').fill(deliveryId);
  await page.locator(`main a[href="${path}#reminders"]`).click();
  await expect(page.getByText('暂无人工催办', { exact: true })).toBeVisible();
  const text = page.getByRole('textbox', { name: '催办说明', exact: true });
  await text.fill('   ');
  await expect(button('发送催办')).toBeDisabled();
  await text.fill(note);
  await portalPhoto(page, 'academic-reminder');

  // Execute the real command, dropping only its first HTTP response.
  const keys: string[] = [];
  let receiptId: string | undefined;
  await page.route(`**${history}`, async route => {
    const request = route.request();
    if (request.method() !== 'POST') return route.continue();
    keys.push(request.headers()['idempotency-key'] ?? '');
    if (keys.length !== 1) return route.continue();
    const result = await route.fetch();
    expect(result.status()).toBe(201);
    const receipt: S['B2DeliveryReminder'] = await result.json();
    expect(receipt.teacherBindingId).toBe(portalEnv('E2E_TEACHER_BINDING'));
    receiptId = receipt.id;
    await route.abort('connectionreset');
  });
  await button('发送催办').click();
  await expect(button('按原请求重试')).toBeVisible();
  await expect(text).toBeDisabled();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: /提交催办/ })).toBeVisible();
  await expect(page.getByRole('listitem').filter({ hasText: note })).toHaveCount(1);
  const [replay] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === history),
    button('按原请求重试').click(),
  ]);
  expect(replay.status()).toBe(201);
  const saved: S['B2DeliveryReminder'] = await replay.json();
  expect(saved.id).toBe(receiptId);
  expect(keys[0]).toBeTruthy();
  expect(keys).toEqual([keys[0], keys[0]]);
  await expect(page.getByText(/催办已受理/)).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  const item = page.getByRole('listitem').filter({ hasText: note });
  await expect(item).toHaveCount(1);
  await expect(item).toContainText(portalEnv('E2E_TEACHER_BINDING'));
  await item.scrollIntoViewIfNeeded();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await portalPhoto(page, 'academic-reminder-narrow');

  await loginPortal(page, 'otherAcademic');
  expect((await page.request.get(history)).status()).toBe(404);
  await loginPortal(page, 'teacher');
  expect((await page.request.get(history)).status()).toBe(403);
  const message = `/api/v1/academic/delivery-reminders/${receiptId}`;
  await expect.poll(async () => {
    const inbox: S['NotificationPage'] = await (await page.request.get('/api/v1/me/notifications')).json();
    return inbox.items.filter(n => n.kind === 'edu.delivery.reminder' && n.resourceId === receiptId).length;
  }).toBe(1);
  await page.goto('/inbox');
  const [received] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'GET' && new URL(r.url()).pathname === message),
    button('查看交付催办').first().click(),
  ]);
  expect(received.status()).toBe(200);
  expect(await received.json()).toMatchObject({ deliveryId, body: note });
  await expect(page.getByText(note, { exact: true })).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  await portalPhoto(page, 'teacher-inbox-reminder');
  const task = page.getByRole('link', { name: '打开授课任务', exact: true });
  await expect(task).toHaveAttribute('href', `/teaching/tasks/${deliveryId}`);
  await task.click();
  await expect(page).toHaveURL(url => url.pathname === `/teaching/tasks/${deliveryId}`);
  await expect(page.getByRole('main')).toContainText('案例交付 paper');

  const staff = await loginPortal(page, 'academic');
  await page.goto(path);
  await button('人工催办').click();
  await text.fill('不能在撤销后发送的旧草稿');
  await expect(button('发送催办')).toBeEnabled();
  const revoked = await page.request.put(`/api/v1${path}/assignments`, {
    headers: portalHeaders(staff), data: { expectedVersion: saved.deliveryVersion },
  });
  expect(revoked.status()).toBe(200);
  const [response] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === history),
    button('发送催办').click(),
  ]);
  expect(response.status()).toBe(409);
  await expect(page.getByText(/暂无有效指派/)).toBeVisible();
  await expect(button('发送催办')).toHaveCount(0);
  await expect(item).toHaveCount(1);
  await loginPortal(page, 'teacher');
  expect((await page.request.get(message)).status()).toBe(404);
  const inbox: S['NotificationPage'] = await (await page.request.get('/api/v1/me/notifications')).json();
  expect(inbox.items.some(n => n.resourceId === receiptId)).toBe(false);
});
