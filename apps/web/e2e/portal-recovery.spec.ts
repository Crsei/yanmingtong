import { execFileSync } from 'node:child_process';
import { expect, test, type Route } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalEnv, portalHeaders, signedDelivery } from './portal-fixture';

type Schema = components['schemas'];

// Fault injection only in test-live.sh's disposable container. No response bodies,
// read receipts, credentials or browser state are fabricated by the test.
function injectFault(sql: string, variables: string[] = []) {
  const result = execFileSync('docker', ['exec', '-i', portalEnv('E2E_PORTAL_PG'), 'psql', '-XqAt', '-U', 'postgres',
    '-v', 'ON_ERROR_STOP=1', ...variables.flatMap(value => ['-v', value])], {
    input: sql, encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'],
  });
  expect(result.trim()).toBe('1');
}

test('@portal 列表断网后从服务端重读，过期会话清空内容并允许用另一身份登录', async ({ page }) => {
  const candidates = '/api/v1/editorial/candidates';
  const rail = page.getByRole('navigation', { name: '工作台导航' });
  // Finish the summary before failing just the next directory read.
  const [editor, summary] = await Promise.all([
    loginPortal(page, 'editor'), page.waitForResponse(r => new URL(r.url()).pathname === candidates),
  ]);
  expect(summary.status()).toBe(200);
  await page.route(url => url.pathname === candidates, route => route.abort('connectionreset'), { times: 1 });
  await rail.locator('a[href="/content/reviews"]').click();
  const failure = page.getByRole('main').getByRole('alert');
  await expect(failure).toContainText('检查连接后重试');
  await expect(page.getByRole('button', { name: /^审核候选：/ })).toHaveCount(0);
  const [reply] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === candidates),
    failure.getByRole('button', { name: '重新加载' }).click(),
  ]);
  expect(reply.status()).toBe(200);
  const [candidate]: Schema['B5CCandidate'][] = await reply.json();
  if (!candidate) throw new Error('The isolated editorial seed requires an unpublished candidate.');
  await expect(failure).toHaveCount(0);
  await expect(page.getByRole('button', { name: `审核候选：${candidate.title}`, exact: true })).toBeVisible();

  // Expire just this issuance. The open tab still has the original cookie and UI;
  // a private read must force identity revalidation without a manual page reload.
  injectFault(`UPDATE sessions SET expires_at=statement_timestamp() - interval '1 second'
    WHERE binding_id=:'binding' AND expires_at=:'expiry' RETURNING 1;`,
  [`binding=${editor.bindingId}`, `expiry=${editor.expiresAt}`]);
  const [expired, identity] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === candidates),
    page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/me'),
    page.getByRole('button', { name: '刷新候选' }).click(),
  ]);
  expect(expired.status()).toBe(401);
  expect(identity.status()).toBe(401);
  await expect(page).toHaveURL(url => url.pathname === '/login');
  await expect(page.getByRole('button', { name: '登录', exact: true })).toBeVisible();
  await expect(rail).toHaveCount(0);
  await expect(page.getByText(candidate.title)).toHaveCount(0);
  await loginPortal(page, 'guest');
  await expect(rail.locator('a[href="/guest/offers"]')).toBeVisible();
  await page.goto('/content/reviews');
  await expect(page.getByRole('heading', { name: '当前身份无法访问此页面' })).toBeVisible();
  await expect(page.getByText(candidate.title)).toHaveCount(0);
});

test('@portal 已连接的通知流中断，重连自动补读断线期间变更的已读状态', async ({ page }) => {
  const { deliveryId } = await signedDelivery(page, 'paper');
  const notices = '/api/v1/me/notifications';
  const stream = `${notices}/stream`;
  const [teacher, initialStream] = await Promise.all([
    loginPortal(page, 'teacher'),
    page.waitForResponse(r => new URL(r.url()).pathname === stream),
  ]);
  expect(initialStream.status()).toBe(200);
  const rail = page.getByRole('navigation', { name: '工作台导航' });
  await rail.locator('a[href="/inbox"]').click();
  const assignment = page.locator(`a[href="/teaching/tasks/${deliveryId}"]`).filter({ hasText: '新的授课任务' });
  const row = page.getByRole('row').filter({ has: assignment });
  await expect(row.getByRole('button', { name: '标为已读' })).toBeVisible({ timeout: 20_000 });
  const before = await page.request.get(notices);
  expect(before.status()).toBe(200);
  const inbox: Schema['NotificationPage'] = await before.json();
  const notice = inbox.items.find(item => item.kind === 'edu.teacher.assigned' && item.resourceId === deliveryId);
  if (!notice || notice.readAt) throw new Error('Expected the new assignment to be unread.');

  // Break the dedicated listener, not the HTTP service or a pooled connection.
  // Hold only the browser's next handshake so no change hint can bridge the gap.
  let handshake: Route | undefined;
  await page.route(url => url.pathname === stream, route => { handshake = route; }, { times: 1 });
  injectFault(`SELECT pg_terminate_backend(pid)::int FROM pg_stat_activity
    WHERE datname=current_database() AND state='idle' AND query='LISTEN ymt_inbox_changed';`);
  await expect.poll(() => handshake !== undefined, { timeout: 8_000 }).toBe(true);
  const mark = await page.request.put(`${notices}/${notice.id}/read`, { headers: portalHeaders(teacher) });
  expect(mark.status()).toBe(204);
  await expect(row.getByRole('button', { name: '标为已读' })).toBeVisible();
  // Require the browser's own GET after a new stream opens, well before periodic polling.
  let connected = false;
  const [restored, reread] = await Promise.all([
    page.waitForResponse(r => {
      if (new URL(r.url()).pathname !== stream) return false;
      connected = true;
      return true;
    }, { timeout: 8_000 }),
    page.waitForResponse(r => connected && new URL(r.url()).pathname === notices && r.request().method() === 'GET', { timeout: 8_000 }),
    handshake!.continue(),
  ]);
  expect(restored.status()).toBe(200);
  expect(reread.status()).toBe(200);
  const current: Schema['NotificationPage'] = await reread.json();
  expect(current.items.find(item => item.id === notice.id)?.readAt).toBeTruthy();
  await expect(row.getByText('已读', { exact: true })).toBeVisible();
  await expect(row.getByRole('button', { name: '标为已读' })).toHaveCount(0);
});
