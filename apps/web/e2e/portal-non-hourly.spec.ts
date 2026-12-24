import { randomUUID } from 'node:crypto';
import { expect, test, type Page, type Request } from '@playwright/test';
import { loginPortal, portalPhoto, privateUpload, result } from './portal-fixture';

const records = '/non-hourly-records';
async function openRecords(page: Page, role: 'teacher' | 'finance') {
  await loginPortal(page, role);
  const earlyRequests: string[] = [];
  const observe = (request: Request) => {
    if (new URL(request.url()).pathname === `/api/v1${records}`) earlyRequests.push(request.method());
  };
  page.on('request', observe);
  await page.goto(role === 'teacher' ? '/teaching/lessons' : '/finance/lessons');
  const panel = page.getByRole('region', { name: '非课时记录', exact: true });
  const open = panel.getByRole('button', { name: '展开非课时记录' });
  await expect(open).toBeVisible();
  page.off('request', observe);
  expect(earlyRequests).toEqual([]);
  await result<'NonHourlyPage'>(page, 'GET', records, 200, () => open.click());
  return panel;
}

test('@portal 教师按月登记无学生、无凭证的工资，财务独立核验且不能重复审核', async ({ page }) => {
  test.setTimeout(90_000);
  const teacher = await openRecords(page, 'teacher');
  const form = teacher.getByRole('form', { name: '登记非课时记录' });
  const content = `基础工资-${randomUUID()}`;
  await form.getByLabel('月份或日期').fill('2025-11');
  await form.getByRole('combobox', { name: '类别', exact: true }).selectOption('工资');
  await form.getByLabel('内容').fill(content);
  await form.getByLabel('金额（元）').fill('1280.75');
  const saved = await result<'NonHourlyRecord'>(page, 'POST', records, 201,
    () => form.getByRole('button', { name: '登记非课时记录' }).click());
  expect(saved).toMatchObject({ period: '2025-11', category: '工资', content, state: 'pending', canReview: false });
  expect(Number(saved.amount)).toBe(1280.75);
  for (const optional of ['subject', 'proofUrl', 'proofFileId', 'attendanceFileId']) expect(saved).not.toHaveProperty(optional);
  const row = teacher.getByRole('row').filter({ hasText: content });
  await expect(row).toContainText('待核验');
  await expect(row.getByText('独立核验')).toHaveCount(0);

  const finance = await openRecords(page, 'finance');
  await expect(finance.getByRole('form', { name: '登记非课时记录' })).toHaveCount(0);
  const pending = finance.getByRole('row').filter({ hasText: content });
  await expect(pending).toContainText(saved.reference);
  await expect(pending).toContainText('凭证：未提供');
  await expect(pending).toContainText('参会时间截图：未提供');
  await pending.getByText('独立核验').click();
  await pending.scrollIntoViewIfNeeded();
  await portalPhoto(page, 'non-hourly-review');
  const checked = await result<'NonHourlyRecord'>(page, 'POST', `${records}/${saved.id}/review`, 200,
    () => pending.getByRole('button', { name: '确认核验' }).click());
  expect(checked).toMatchObject({ id: saved.id, state: 'verified', canReview: false });
  await expect(pending).toContainText('已核验');
  await expect(pending.getByText('独立核验')).toHaveCount(0);
  const history = await openRecords(page, 'teacher');
  await expect(history.getByRole('row').filter({ hasText: content })).toContainText('已核验');
});

test('@portal 按日自定义非课时类别，财务查看私有附件并驳回，教师可见原类别与意见', async ({ page }) => {
  test.setTimeout(90_000);
  const teacher = await openRecords(page, 'teacher');
  const form = teacher.getByRole('form', { name: '登记非课时记录' });
  const reference = `consult-${randomUUID()}`;
  const category = '跨专业咨询与答疑';
  await form.getByLabel('月份或日期').fill('2025-11-19');
  await form.getByLabel('学生姓名或项目').fill('项目甲');
  await form.getByRole('combobox', { name: '类别', exact: true }).selectOption('自定义');
  await form.getByLabel('自定义类别').fill(` ${category} `);
  await form.getByLabel('内容').fill('整理申请方案与答疑');
  await form.getByLabel('金额（元）').fill('55.50');
  await form.getByLabel('来源编号').fill(reference);
  const proof = await privateUpload(page, '相关凭证（选填）', 'consult.pdf');
  const capture = await page.screenshot({ type: 'png' });
  await form.getByLabel('参会时间截图（选填）').setInputFiles({ name: 'consult.png', mimeType: 'image/png', buffer: capture });
  await expect(form.getByText('已确认：consult.png')).toBeVisible();
  const saved = await result<'NonHourlyRecord'>(page, 'POST', records, 201,
    () => form.getByRole('button', { name: '登记非课时记录' }).click());
  expect(saved).toMatchObject({ category, reference, period: '2025-11-19', subject: '项目甲', proofFileId: proof.id, state: 'pending' });
  expect(saved.attendanceFileId).toBeTruthy();
  const finance = await openRecords(page, 'finance');
  const row = finance.getByRole('row').filter({ hasText: reference });
  await expect(row).toContainText(category);
  for (const [name, filename] of [['下载相关凭证', 'consult.pdf'], ['下载参会时间截图', 'consult.png']] as const) {
    const [download] = await Promise.all([page.waitForEvent('download'), row.getByRole('link', { name }).click()]);
    expect(download.suggestedFilename()).toBe(filename);
  }
  const reason = '请核对咨询协议中的金额';
  await row.getByText('独立核验').click();
  await row.getByLabel('核验意见').fill(reason);
  const rejected = await result<'NonHourlyRecord'>(page, 'POST', `${records}/${saved.id}/review`, 200,
    () => row.getByRole('button', { name: '驳回记录' }).click());
  expect(rejected).toMatchObject({ id: saved.id, state: 'rejected', reason, canReview: false });
  const history = await openRecords(page, 'teacher');
  const returned = history.getByRole('row').filter({ hasText: reference });
  await expect(returned).toContainText('已驳回');
  await expect(returned).toContainText(category);
  await expect(returned).toContainText(reason);
});
