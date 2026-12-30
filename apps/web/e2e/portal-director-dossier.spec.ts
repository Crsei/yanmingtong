import { expect, test } from '@playwright/test';
import type { components, Session } from '@yanmingtong/api-client';
import { loginPortal, portalEnv, portalHeaders, portalPhoto, privateUpload, result, signedDelivery } from './portal-fixture';

type Schema = components['schemas'];

test('@portal 负责人按姓名查看同一学生的学习、跟进、收款和核实成本，不下发私有记录', async ({ page }) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  const { studentId, deliveryId } = await signedDelivery(page, 'paper');
  const student = `/students/${studentId}`;
  const task = `/teaching/tasks/${deliveryId}`;
  const day = new Date().toISOString().slice(0, 10);
  const current = await page.request.get('/api/v1/me');
  expect(current.status()).toBe(200);
  const academic: Session = await current.json();
  expect(academic.role).toBe('academic');
  const profile = await page.request.get(`/api/v1${student}/profile`);
  expect(profile.status()).toBe(200);
  const { name }: Schema['B5PProfile'] = await profile.json();
  const plans = await page.request.get(`/api/v1/academic${student}/plans`);
  expect(plans.status()).toBe(200);
  const { items: [plan] }: Schema['B2PlanList'] = await plans.json();
  if (!plan) throw new Error('签约后没有入学计划');
  expect((await page.request.patch(`/api/v1/academic${student}/plan`, { headers: portalHeaders(academic), data: {
    leadId: plan.leadId, expectedVersion: plan.version, advisorBindingId: portalEnv('E2E_ADVISOR_BINDING'),
    targetSchool: '同济大学', cohort: '2027 届', classType: '论文指导班',
  } satisfies Schema['B2PlanPatch'] })).status()).toBe(200);

  const advisor = await loginPortal(page, 'advisor');
  expect((await page.request.post(`/api/v1${student}/weekly-follow-ups`, { headers: portalHeaders(advisor), data: {
    occurredOn: day, contactResult: '已电话回访', output: '完成文献清单', feedback: '已收到修改意见',
    teacherProgress: '确认论文选题', issue: '内部问题描述', riskLevel: 'low', risk: '内部风险说明',
  } satisfies Schema['B3WeeklyInput'] })).status()).toBe(201);

  const teacher = await loginPortal(page, 'teacher');
  const headers = portalHeaders(teacher);
  const internal = `仅供教学核验-${deliveryId.slice(0, 8)}`;
  const lessonContent = '论文初稿指导与修改';
  let attendanceId = '';
  for (const [percent, serviceProgress] of [[20, '确认指导方向'], [65, '初稿修改中']] as const) {
    const progress = await page.request.post(`/api/v1${task}/progress`, { headers, data: {
      percent, serviceProgress, description: internal,
    } satisfies Schema['B3ProgressInput'] });
    expect(progress.status()).toBe(201);
    if (percent === 65) {
      await page.goto(task);
      await page.getByRole('button', { name: '新增记录', exact: true }).click();
      const lesson = page.getByRole('dialog', { name: '新增授课记录' });
      await expect(lesson.getByLabel('授课任务')).toHaveValue(deliveryId);
      const screenshot = await page.screenshot({ type: 'png' });
      const [put, completed] = await Promise.all([
        page.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname.startsWith('/ymt-private/staging/')),
        page.waitForResponse(r => r.request().method() === 'POST' && /^\/api\/v1\/uploads\/[\da-f-]+\/complete$/.test(new URL(r.url()).pathname)),
        lesson.getByLabel('参会时间截图', { exact: true }).setInputFiles({ name: 'dossier-attendance.png', mimeType: 'image/png', buffer: screenshot }),
      ]);
      expect(put.status()).toBe(200);
      expect(completed.status()).toBe(200);
      const attendance: Schema['FileView'] = await completed.json();
      expect(attendance.contentType).toBe('image/png');
      attendanceId = attendance.id;
      await page.keyboard.press('Escape');
      expect((await page.request.post(`/api/v1${task}/lessons`, { headers, data: {
        occurredOn: day, startedAt: `${day}T09:00:00+08:00`, minutes: 60, actualHours: '1', category: '论文',
        content: lessonContent, serviceProgress, percent, attendanceFileId: attendance.id,
        remark: internal, proofUrl: 'https://example.invalid/private-lesson-proof',
      } satisfies Schema['B3LessonInput'] })).status()).toBe(201);
    }
  }
  await page.goto('/teaching/settlements');
  const source = page.getByRole('article').filter({ hasText: lessonContent }).filter({ hasText: studentId });
  await source.getByRole('button', { name: '填写申报' }).click();
  await source.getByLabel('工作内容').fill('仅供财务核验的课时明细');
  await privateUpload(page, '申报凭证', 'dossier-lesson.pdf');
  const claim = await result<'B4Claim'>(page, 'POST', '/teaching/me/claims', 201, () => source.getByRole('button', { name: '生成申报草稿' }).click());
  expect(claim.studentId).toBe(studentId);
  expect(claim.amount).toMatch(/^80(?:\.0+)?$/);
  const claimPath = `/finance/claims/${claim.id}`;
  expect((await page.request.post(`/api/v1${claimPath}/submit`, { headers, data: { revision: claim.revision } })).status()).toBe(200);

  const finance = await loginPortal(page, 'finance');
  const financial = await page.request.get(`/api/v1${student}/finance`);
  expect(financial.status()).toBe(200);
  const { contracts: [contract] }: Schema['B5PFinance'] = await financial.json();
  if (!contract) throw new Error('财务档案没有签约合同');
  await page.goto(`/finance/receipts/${contract.id}`);
  await page.getByLabel('实收金额').fill('48.75');
  await page.getByLabel('实际收款日').fill(day);
  await page.getByLabel('余款到期日').fill(day);
  await page.getByLabel('款项存放地').selectOption('private');
  await page.getByLabel('所属公司').fill('仅财务可见的收款专户');
  const proof = await privateUpload(page, '收款凭证', 'dossier-receipt.pdf');
  const receipt = await result<'B4Receipt'>(page, 'POST', `/finance/contracts/${contract.id}/receipts`, 201, () => page.getByRole('button', { name: '登记收款' }).click());
  expect(receipt.outstanding).toMatch(/^80(?:\.0+)?$/);
  await page.goto(`/finance/reviews/${claim.id}`);
  await page.getByLabel('核验金额').fill(claim.amount);
  await privateUpload(page, '独立核验凭证', 'dossier-approved.pdf');
  await result<'B4Claim'>(page, 'POST', `${claimPath}/reviews`, 200, () => page.getByRole('button', { name: '核验通过' }).click());
  const created = await page.request.post('/api/v1/finance/settlements', { headers: portalHeaders(finance), data: {
    month: claim.occurredOn.slice(0, 7), currency: claim.currency, payeeId: claim.payeeId, direction: claim.direction,
  } satisfies Schema['B4SettlementInput'] });
  expect(created.status()).toBe(201);
  const statement: Schema['B4Settlement'] = await created.json();
  expect(statement.lines.map(l => l.id)).toEqual([claim.id]);
  await page.goto(`/finance/settlements/${statement.id}?payment=1`);
  const payment = page.getByRole('dialog', { name: /确认结算/ });
  await expect(payment).toContainText(claim.description);
  await payment.getByLabel('原始业务流水号').fill(`dossier-${statement.id}`);
  await payment.getByLabel('实际付款日期').fill(day);
  await payment.getByLabel('实付金额').fill('30.00');
  await privateUpload(page, '实付凭证', 'dossier-paid.pdf');
  const paid = await result<'B4Payment'>(page, 'POST', `/finance/settlements/${statement.id}/payments`, 201, () => payment.getByRole('button', { name: '登记实付' }).click());

  await loginPortal(page, 'director');
  await result<'B5PDirectorPage'>(page, 'GET', '/students', 200, () => page.goto('/students'));
  await page.getByRole('searchbox', { name: '搜索本部门学生' }).fill(name);
  const directory = await result<'B5PDirectorPage'>(page, 'GET', '/students', 200, () => page.getByRole('button', { name: '查询学生' }).click());
  expect(directory.items.map(item => item.id)).toEqual([studentId]);
  const row = page.getByRole('row').filter({ hasText: name });
  await expect(row).toContainText('论文指导班');
  const overview = await result<'B5POverview'>(page, 'GET', `${student}/overview`, 200, () => row.getByRole('link', { name: '查看档案' }).click());
  await expect(page).toHaveURL(url => url.pathname === `${student}/360`);
  const body = JSON.stringify(overview);
  for (const hidden of [internal, '内部风险说明', '内部问题描述', 'private-lesson-proof', '仅供财务核验', receipt.company,
    proof.id, attendanceId, paid.evidenceId, claim.evidenceId, claim.payeeId, claim.id, statement.id, 'proofUrl', 'unitRate', 'accountType']) {
    expect(body).not.toContain(hidden);
  }
  const main = page.getByRole('main');
  await expect(main.getByRole('heading', { name: '学习服务过程' })).toBeInViewport();
  await expect(main.getByRole('region', { name: '学生基本信息' })).toContainText('同济大学');
  const summary = main.getByRole('article', { name: 'CNY 财务摘要' });
  await expect(summary).toBeInViewport();
  await expect(summary).toContainText('应收 128.75 / 已收 48.75 · 未收 80.00');
  await expect(summary).toContainText('应付 80.00 / 已付 30.00');
  await expect(summary).toContainText('未付 50.00 · 其中结算中 50.00');
  await expect(summary).toContainText('暂无已核实记录');
  await expect(main).toContainText('初稿修改中');
  await expect(main).toContainText('65%');
  await expect(main).toContainText('60 分钟');
  await expect(main).toContainText('完成文献清单');
  await expect(main.locator('a[href^="/finance/"], a[href*="/files/"]')).toHaveCount(0);
  await expect(main.getByRole('button', { name: /下载|上传|登记|更新进度|升学记录/ })).toHaveCount(0);
  await portalPhoto(page, 'director-dossier');
  await main.getByRole('button', { name: /查看全部进度/ }).click();
  const dialog = page.getByRole('dialog', { name: '学习进度' });
  await expect(dialog).toContainText('确认指导方向');
  await expect(dialog).toContainText('初稿修改中');
  await page.keyboard.press('Escape');
  await page.setViewportSize({ width: 375, height: 812 });
  await expect(summary).toBeVisible();
  await summary.scrollIntoViewIfNeeded();
  await portalPhoto(page, 'director-dossier-narrow');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  for (const path of [`${student}/finance`, `${student}/learning`, `/finance/ledgers/students/${studentId}`, `/finance/settlements/${statement.id}`]) {
    expect((await page.request.get(`/api/v1${path}`)).status()).toBe(403);
  }
  expect([403, 404]).toContain((await page.request.get(`/api/v1/files/${proof.id}/access`)).status());
});
