import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import { loginPortal, portalEnv, portalHeaders, portalPhoto, result, signedDelivery } from './portal-fixture';

test('@portal 负责人按交付发起问题、筛选并催办教务工单，老师收件、负责人关闭并回看', async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  const { studentId, deliveryId } = await signedDelivery(page, 'paper');
  const suffix = randomUUID().slice(0, 8);
  const academicNote = `请核对论文提纲的修改意见 ${suffix}`;
  const directorNote = `请在下次指导前补充材料说明 ${suffix}`;
  const deadline = new Date(Date.now() + 2 * 86400000).toISOString().slice(0, 10);
  await page.goto(`/tickets?student=${studentId}`);
  const compose = page.getByRole('region', { name: '新建问题' });
  await compose.getByLabel('问题来源').fill('教务');
  await compose.getByLabel('问题说明').fill(academicNote);
  await compose.getByRole('checkbox', { name: /案例交付 paper/ }).check();
  const academic = await result<'B2Ticket'>(page, 'POST', '/tickets', 201, () => compose.getByRole('button', { name: '提交问题' }).click());
  await expect(compose).toContainText('已提交问题');

  await loginPortal(page, 'director');
  await page.goto('/tickets');
  const records = page.getByRole('region', { name: '部门工单记录' });
  const row = (text: string) => records.getByRole('row').filter({ hasText: text });
  const search = records.getByLabel('搜索工单');
  await search.fill(suffix);
  await expect(row(academicNote)).toContainText('处理中');
  await compose.getByLabel('问题来源').fill('家长');
  await compose.getByLabel('关联学生', { exact: true }).selectOption(studentId);
  await compose.getByLabel('处理 DDL').fill(deadline);
  await compose.getByLabel('问题说明').fill(directorNote);
  const submit = compose.getByRole('button', { name: '提交问题' });
  await expect(submit).toBeDisabled();
  await compose.getByRole('checkbox', { name: /案例交付 paper/ }).check();
  await portalPhoto(page, 'director-ticket-compose');
  const own = await result<'B2Ticket'>(page, 'POST', '/tickets', 201, () => submit.click());
  expect(own.deadline).toBe(deadline);
  expect(own.mentions.map(m => [m.deliveryId, m.teacherBindingId])).toEqual([[deliveryId, portalEnv('E2E_TEACHER_BINDING')]]);
  await compose.getByRole('button', { name: '继续发起' }).click();
  await expect(row(directorNote)).toContainText(deadline);
  await page.setViewportSize({ width: 375, height: 812 });
  await row(directorNote).scrollIntoViewIfNeeded();
  await portalPhoto(page, 'director-ticket-narrow');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.setViewportSize({ width: 1440, height: 900 });
  await records.getByLabel('处理期限起').fill(deadline);
  await records.getByLabel('处理期限止').fill(deadline);
  await expect(row(academicNote)).toHaveCount(0);
  await expect(row(directorNote)).toBeVisible();
  await records.getByRole('button', { name: '重置' }).click();
  await search.fill(suffix);
  await records.getByLabel('筛选来源').selectOption('教务');
  await records.getByLabel('交付类型').selectOption('paper');
  await records.getByLabel('处理老师').selectOption(portalEnv('E2E_TEACHER_BINDING'));
  await expect(row(directorNote)).toHaveCount(0);
  await row(academicNote).getByRole('button', { name: '查看' }).click();
  const detail = page.getByRole('dialog');
  const sent = await result<'B2Ticket'>(page, 'POST', `/tickets/${academic.id}/reminders`, 201,
    () => detail.getByRole('button', { name: '催办', exact: true }).click());
  expect(sent.reminders?.[0]?.teacherNames).toEqual([own.mentions[0]?.teacherName]);
  await expect(detail).toContainText('催办了');
  await portalPhoto(page, 'director-ticket-reminder');

  await loginPortal(page, 'teacher');
  await page.goto('/inbox');
  const notice = page.getByLabel('我的收件箱').locator(`a[href="/tickets/${academic.id}"]`).filter({ hasText: /催办/ });
  await notice.click();
  await expect(page.getByRole('main')).toContainText(academicNote);
  await expect(page.getByRole('link', { name: '查看本人任务' })).toHaveAttribute('href', `/teaching/tasks/${deliveryId}`);
  await expect(page.getByRole('button', { name: '关闭工单' })).toHaveCount(0);
  await page.goto(`/tickets/${own.id}`);
  await expect(page.getByRole('main')).toContainText(deadline);

  const director = await loginPortal(page, 'director');
  await page.goto('/tickets');
  await search.fill(suffix);
  await row(academicNote).getByRole('button', { name: '查看' }).click();
  await expect(detail).toContainText('催办了');
  await result<'B2Ticket'>(page, 'POST', `/tickets/${academic.id}/close`, 200,
    () => detail.getByRole('button', { name: '关闭工单' }).click());
  await expect(detail).toContainText('问题已关闭');
  await expect(detail.getByRole('button', { name: '催办', exact: true })).toHaveCount(0);
  await page.keyboard.press('Escape');
  await records.getByRole('button', { name: /^已关闭 / }).click();
  await expect(row(directorNote)).toHaveCount(0);
  await row(academicNote).getByRole('link').click();
  await expect(page.getByRole('main')).toContainText('催办了');
  await expect(page.getByRole('main')).toContainText('问题已关闭');
  await portalPhoto(page, 'director-ticket-history');
  const rejected = await page.request.post(`/api/v1/tickets/${academic.id}/reminders`, {
    headers: { ...portalHeaders(director), 'Idempotency-Key': randomUUID() },
  });
  expect(rejected.status()).toBe(409);
  await loginPortal(page, 'student');
  expect((await page.request.get(`/api/v1/tickets/${own.id}`)).status()).toBe(403);
});
