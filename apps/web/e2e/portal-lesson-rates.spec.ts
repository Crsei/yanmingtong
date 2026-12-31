import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import { loginPortal, portalHeaders, portalPhoto, result, signedDelivery } from './portal-fixture';

test('@portal 非本人复核教师专属单价，教师只读报价且仅在生效日内使用', async ({ page }) => {
  test.setTimeout(90_000);
  page.setDefaultTimeout(12_000);
  const { deliveryId, studentId } = await signedDelivery(page, 'paper');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const version = `隔离课时核准-${randomUUID().slice(0, 8)}`;
  // Keep today untouched for the existing signing-to-settlement scenario.
  const start = new Date(Date.now() - 14 * 86400000).toISOString().slice(0, 10);
  const end = new Date(Date.now() - 13 * 86400000).toISOString().slice(0, 10);
  await loginPortal(page, 'finance');
  await page.goto('/finance/categories');
  const catalogue = page.getByRole('group', { name: '部门授课政策筛选' });
  await catalogue.getByLabel('课时方向').selectOption('engineering');
  await catalogue.getByLabel('授课类别').selectOption('paper');
  await expect(page.getByRole('row').filter({ hasText: 'portal synthetic department' })).toContainText('每 60 分钟');
  await portalPhoto(page, 'finance-category-history');
  await catalogue.getByLabel('授课日期').fill('2000-01-01');
  await expect(page.getByText('没有匹配的政策')).toBeVisible();
  await loginPortal(page, 'director');
  await page.goto('/home');
  await page.getByRole('link', { name: '教师单价', exact: true }).click();
  await button('设置教师单价').click();
  await page.getByLabel('收款教师').selectOption({ index: 1 });
  await page.getByLabel('部门课时政策').selectOption({ index: 1 });
  await page.getByLabel('核价版本').fill(version);
  await page.getByLabel(/^个人单价/).fill('200');
  await page.getByLabel('生效日（含）').fill(start);
  await page.getByLabel('截止日（不含）').fill(end);
  await page.getByLabel('审批依据').fill('本次课时单价核准单');
  await portalPhoto(page, 'director-teacher-rate');
  const proposal = await result<'B4LessonRate'>(page, 'POST', '/finance/lesson-rates', 201, () => button('提出核价申请').click());
  expect(proposal.canReview).toBe(false);
  await loginPortal(page, 'reviewer');
  await page.goto('/finance/lessons');
  const review = page.getByRole('listitem').filter({ hasText: version });
  await review.getByText('独立审核此单价').click();
  await review.getByLabel('审核依据 / 意见').fill('独立核对教师、类别和约定生效期间');
  const approved = await result<'B4LessonRate'>(page, 'POST', `/finance/lesson-rates/${proposal.id}/reviews`, 200, () =>
    button('核准个人单价').click(),
  );
  expect(approved.state).toBe('approve');
  await loginPortal(page, 'teacher');
  await page.goto('/teaching/lessons');
  await button('登记授课').click();
  const form = page.getByRole('dialog', { name: '新增授课记录' });
  await form.getByLabel('本人学生').selectOption(studentId);
  await form.getByLabel('授课任务').selectOption(deliveryId);
  await form.getByLabel('授课日期').fill(start);
  await form.getByLabel('上课分钟').fill('47');
  await expect(form.getByLabel('实际课时')).toHaveValue('');
  await form.getByLabel('实际课时').fill('1.25');
  await form.getByLabel('课程类别').selectOption('论文');
  await form.getByLabel('课程内容').fill('论文基础课');
  await expect(form.getByLabel('本人费用')).toHaveText('250.00 CNY');
  await form.getByLabel('上课分钟').fill('90');
  await expect(form.getByLabel('实际课时')).toHaveValue('1.25');
  await expect(form.getByLabel('本人费用')).toContainText('250.00 CNY');
  await expect(form.getByLabel('教师单价')).toContainText('200');
  await expect(form.getByRole('region', { name: '本次授课费用预估' }).locator('input')).toHaveCount(1);
  await portalPhoto(page, 'teacher-personal-quote');
  await form.getByLabel('参会时间截图', { exact: true }).evaluate((el) => el.scrollIntoView({ block: 'center' }));
  await portalPhoto(page, 'teacher-recording-and-attendance');
  await form.getByLabel('授课日期').fill(end);
  await expect(form.getByLabel('本人费用')).toHaveText('100.00 CNY');
});

test('@portal 教务派师后负责人按交付物核价，财务复核不影响同一老师的其他学生', async ({ page }) => {
  test.setTimeout(130000);
  page.setDefaultTimeout(15000);
  const first = await signedDelivery(page, 'paper');
  const second = await signedDelivery(page, 'paper');
  const head = await loginPortal(page, 'director');
  const btn = (name: string) => page.getByRole('button', { name, exact: true });
  const denied = await page.request.post('/api/v1/system/admin/policy', {
    headers: portalHeaders(head),
    data: { data: { department: 'E2EA', sheet: '费用标准', fields: {} } },
  });
  expect(denied.status()).toBe(403);
  await page.goto('/system');
  await btn('业务规则').click();
  await btn('修改教务统计').click();
  const policy = page.getByRole('dialog', {name:'修改教务统计'});
  await expect(policy.getByLabel('进行中状态集')).toHaveValue('open');
  await expect(policy.getByLabel('已完成状态集')).toHaveValue('done');
  await expect(policy.getByLabel('到期当日算逾期')).toHaveValue('否');
  await policy.getByRole('button', {name:'取消'}).click();
  await expect(btn('发布费用标准')).toHaveCount(0);
  await btn('教师结算').click();
  const res = await page.request.get('/api/v1/system/admin/deliveryPrices?department=E2EA');
  expect(res.status()).toBe(200);
  const row = (await res.json()).find((r: { id: string }) => r.id === first.deliveryId);
  expect(row.hourly[0].rate).toBe('80');
  const entry = page.locator('.rule-price').filter({ hasText: row.code });
  await entry.locator('summary').click();
  await expect(entry).toContainText('80 CNY / 60 分钟');
  await entry.getByLabel('教师专属单价').fill('180');
  const start = new Date(Date.now() - 86400000).toISOString().slice(0, 10);
  await entry.getByLabel('生效日（含）').fill(start);
  await entry.getByLabel('核价依据').fill('论文交付核价 01');
  await portalPhoto(page, 'pricing-director');
  const [proposed] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/admin/deliveryPrice')),
    entry.getByText('提交财务复核').click(),
  ]);
  expect(proposed.status(), proposed.status() === 204 ? 'ok' : await proposed.text()).toBe(204);
  await expect(entry.locator('summary')).toContainText('待财务复核');
  const quote = async (id: string) => {
    const res = await page.request.get(
      '/api/v1/teaching/tasks/' + id + '/lesson-quote?occurredOn=' + start + '&category=论文&minutes=60&actualHours=1.5',
    );
    expect(res.status()).toBe(200);
    return Number((await res.json()).amount);
  };
  await loginPortal(page, 'teacher');
  expect(await quote(first.deliveryId)).toBe(120);
  await loginPortal(page, 'reviewer');
  await page.goto('/finance/lessons');
  const rate = page.getByRole('listitem').filter({ hasText: '论文交付核价 01' });
  await expect(rate).toContainText(first.deliveryId);
  await rate.getByText('独立审核此单价').click();
  await rate.getByLabel('审核依据 / 意见').fill('已核对本次交付和教师');
  const [reviewed] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/reviews')),
    rate.getByText('核准个人单价', { exact: true }).click(),
  ]);
  expect(reviewed.status(), await reviewed.text()).toBe(200);
  expect(await reviewed.json()).toMatchObject({ deliveryId: first.deliveryId, state: 'approve', rate: '180', validFrom: start });
  await expect(rate.getByText('已核准', { exact: true })).toBeVisible();
  await loginPortal(page, 'teacher');
  expect(await quote(first.deliveryId)).toBe(270);
  expect(await quote(second.deliveryId)).toBe(120);
  await page.goto('/teaching/lessons');
  await btn('登记授课').click();
  const form = page.getByRole('dialog', { name: '新增授课记录' });
  await form.getByLabel('本人学生').selectOption(first.studentId);
  await form.getByLabel('授课任务').selectOption(first.deliveryId);
  await form.getByLabel('授课日期').fill(start);
  await form.getByLabel('开始时间').fill('09:00');
  await form.getByLabel('上课分钟').fill('60');
  await form.getByLabel('实际课时').fill('1.5');
  await form.getByLabel('课程类别').selectOption('论文');
  await form.getByLabel('课程内容').fill('交付物课时计价回读');
  await expect(form.getByLabel('本人费用')).toContainText('270.00');
  await form
    .getByLabel('参会时间截图', { exact: true })
    .setInputFiles({ name: 'attendance.png', mimeType: 'image/png', buffer: await page.screenshot() });
  await expect(form.getByText('已确认：attendance.png')).toBeVisible();
  await result<'B3Receipt'>(page, 'POST', '/teaching/tasks/' + first.deliveryId + '/lessons', 201, () => btn('登记授课记录').click());
  await page.goto('/teaching/settlements');
  const source = page.getByRole('article').filter({ hasText: '交付物课时计价回读' });
  await source.getByText('填写申报', { exact: true }).click();
  await source.getByLabel('工作内容').fill('核对本次专属价');
  const draft = await result<'B4Claim'>(page, 'POST', '/teaching/me/claims', 201, () =>
    source.getByText('生成申报草稿', { exact: true }).click(),
  );
  expect(Number(draft.amount)).toBe(270);
  expect(draft.lesson?.deliveryId).toBe(first.deliveryId);
});
