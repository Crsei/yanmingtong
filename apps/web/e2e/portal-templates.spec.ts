import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalHeaders, portalPhoto, portalEnv, privateUpload, result, configureJourneyHeads } from './portal-fixture';

type Schema = components['schemas'];
test('@portal 三份合同的计价、销售改价、按交付物派师、项目核价和签后版本隔离', async ({ page }) => {
  test.setTimeout(180000);
  page.setDefaultTimeout(25000);
  page.on('pageerror', (e) => console.error(e.message));
  const reset = await configureJourneyHeads(page);
  const sql = (input: string) =>
    execFileSync('docker', ['exec', '-i', portalEnv('E2E_PORTAL_PG'), 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1', '-U', 'postgres'], {
      input,
      encoding: 'utf8',
    }).trim();
  const get = async (path: string) => {
    const r = await page.request.get('/api/v1' + path);
    expect(r.status(), path).toBe(200);
    return r.json();
  };
  const btn = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const dialog = page.getByRole('dialog');
  const admin = async (name: string, button: string) => {
    const [r] = await Promise.all([page.waitForResponse((r) => r.url().endsWith('/admin/' + name)), btn(button).click()]);
    expect(r.status(), r.status() === 204 ? name : await r.text()).toBe(204);
  };
  try {
    await page.setViewportSize({ width: 1440, height: 960 });
    const sales = await loginPortal(page, 'sales');
    const headers = portalHeaders(sales);
    const choices: Schema['SalesChoices'] = await get('/sales/choices');
    const acceptance = '按约定技术主题交付可编辑 Word 初稿，提供摘要与权利要求书。';
    const trackData = [
      ['设计', '40000', 10],
      ['文科', '79800', 13],
      ['理工', '3000', 1],
    ] as const;
    const ids = new Map<string, string>();
    let scienceLead = '',
      contractId = '';
    for (const [track, amount, count] of trackData) {
      const template = choices.templates.find((t) => t.track === track)!;
      const created = await page.request.post('/api/v1/sales/leads', {
        headers,
        data: {
          customerName: track + '模板学员',
          nickname: track + '交付验收',
          date: '2026-09-08',
          source: '验收展会',
          project: template.name,
          schoolMajor: { 设计: '视觉传达', 文科: '法学', 理工: '机械工程' }[track],
          currency: 'CNY',
          quotedAmount: amount,
        } satisfies Schema['LeadInput'],
      });
      expect(created.status()).toBe(201);
      const lead: Schema['Lead'] = await created.json();
      const path = '/sales/leads/' + lead.id;
      await page.goto('/sales/contracts/' + lead.id);
      await page.getByRole('link', { name: '确认签单', exact: true }).click();
      await field('交付规则模板').selectOption(template.id);
      await expect(dialog.getByLabel('合同金额')).toHaveValue(amount);
      await dialog.getByLabel('班型').fill('定制班');
      await expect(dialog.getByRole('button', { name: '确认签单', exact: true })).toBeEnabled();
      const original = await privateUpload(page, '合同原件', 'template.pdf');
      await expect(dialog.getByText('已确认：template.pdf')).toBeVisible();
      const evidence = await privateUpload(page, '收款凭证', 'payment.pdf');
      await field('第1笔收款时间').fill('2026-12-30T15:00');
      await field('第1笔金额').fill(track === '理工' ? '3250' : amount);
      await field('收款公司').fill('研明通教育科技有限公司');
      await field('统一交付日期').fill('2027-10-10');
      await btn('填入空白日期（' + count + '）').click();
      if (track === '理工') {
        scienceLead = lead.id;
        const mismatch = await page.request.post('/api/v1' + path + '/sign', {
          headers: { ...headers, 'Idempotency-Key': randomUUID() },
          data: {
            template: {
              ...template,
              terms: {
                ...template.terms,
                items: template.terms.items.map((i) => ({ ...i, tasks: i.tasks.map((t) => ({ ...t, deadline: '2027-10-10' })) })),
              },
            },
            expectedVersion: lead.version,
            studentChoice: 'new',
            matchReason: '确认独立档案',
            signedOn: '2026-12-30',
            currency: 'CNY',
            amount: '3250',
            originalFileId: original.id,
            collection: {
              accountType: '公户',
              company: '测试',
              evidenceId: evidence.id,
              installments: [{ time: '2026-12-30T15:00', amount: '3250', received: true }],
            },
            plan: {
              expectedVersion: lead.version,
              serviceProfile: { majorId: portalEnv('E2E_MAJOR_ID'), classType: '测试' },
              deliveryItems: [],
            },
          } satisfies Schema['SignInput'],
        });
        expect(mismatch.status()).toBe(422);
        expect(await mismatch.text()).toContain('分项合计');
        await field('第1项合同价').fill('3250');
        await expect(dialog.getByLabel('合同金额')).toHaveValue('3250');
        await dialog.getByRole('textbox', { name: '验收标准' }).fill(acceptance);
        await btn('退费规则').click();
        await dialog.getByRole('textbox', { name: '中途终止条件与扣费依据' }).fill('按实际撰写进度协商结算，保留阶段成果。');
        await btn('交付与定价').click();
        await page.setViewportSize({ width: 375, height: 812 });
        expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
        await page.setViewportSize({ width: 1440, height: 960 });
      }
      if (track === '设计') {
        await expect(field('第3项赠送')).toBeChecked();
        await dialog.getByRole('button', { name: /专利软著辅导/ }).click();
        await field('交付类目').fill('软著申请');
      }
      await dialog.evaluate((el) => {
        (document.activeElement as HTMLElement)?.blur();
        el.scrollTop = 0;
      });
      await portalPhoto(page, 'template-' + track);
      const signed = await result<'SignResult'>(page, 'POST', path + '/sign', 201, () =>
        dialog.getByRole('button', { name: '确认签单', exact: true }).click(),
      );
      await expect(page.getByText('合同交付明细')).toBeVisible();
      if (track === '理工') contractId = signed.contractId;
      const plan: Schema['PlanView'] = await get(path + '/plan');
      expect(plan.deliveryItems).toHaveLength(count);
      expect(plan.template?.track).toBe(track);
      expect(plan.deliveryItems.every((d) => d.deadline === '2027-10-10')).toBe(true);
      if (track === '设计') expect(plan.deliveryItems[6]!.category).toBe('软著申请');
      if (track === '文科') expect(plan.template!.terms.refund.tiers.map((t) => t.percent)).toEqual(['5', '10', '20']);
      ids.set(track, plan.deliveryItems[0]!.id);
    }
    await loginPortal(page, 'finance');
    const entry = (await get('/finance/contract-intakes')).items.find((r: Schema['FinanceIntake']) => r.contractId === contractId);
    const finance = await get('/finance/contract-intakes/' + entry.id);
    expect(finance.template.terms.items[0].amount).toBe('3250');
    const academic = await loginPortal(page, 'academic');
    const id = ids.get('理工')!;
    const path = '/academic/deliveries/' + id;
    const list = await get('/academic/intakes');
    const intake = list.items.find((r: Schema['AcademicIntake']) => r.customerName === '理工模板学员');
    expect(JSON.stringify(list)).not.toMatch(/设计模板学员|文科模板学员|refund|amount/);
    expect(intake.deliveryItems[0].target).toContain(acceptance);
    await page.goto('/academic/intakes/' + intake.id);
    await expect(page.getByText(acceptance, { exact: false })).toBeVisible();
    await page.setViewportSize({ width: 1440, height: 1110 });
    await portalPhoto(page, 'rule-intake');
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.getByText('教师分配', { exact: true }).click();
    const binding = portalEnv('E2E_TEACHER_BINDING');
    await dialog.getByRole('combobox', { name: '授课教师' }).selectOption(binding);
    const assigned = await result<'B2Delivery'>(page, 'PUT', path + '/assignments', 200, () => btn('指派老师').click());
    expect(assigned.kind).toBe('patent');
    await page.goto('about:blank');
    const complete = await page.request.patch('/api/v1' + path, {
      headers: portalHeaders(academic),
      data: { expectedVersion: assigned.version, status: 'done' },
    });
    expect(complete.status(), await complete.text()).toBe(200);
    await loginPortal(page, 'teacher');
    const task = await get('/teaching/tasks/' + id);
    expect(task.delivery).toMatchObject({ projectOnly: true, templatePriced: true, category: '专利' });
    const quote = await page.request.get(
      '/api/v1/teaching/tasks/' + id + '/lesson-quote?occurredOn=2026-12-30&category=专利&minutes=60&actualHours=1',
    );
    expect(quote.status()).toBe(409);
    expect((await quote.json()).code).toBe('project_not_lesson');
    expect(task.delivery.target).toContain(acceptance);
    expect(JSON.stringify(task)).not.toMatch(/refund|amount/);
    const director = await loginPortal(page, 'director');
    sql(
      "INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,digits,rounding,allow_partial,allow_cross_month) SELECT id,'project','patent','engineering','template','template test',CURRENT_DATE-31,CURRENT_DATE+31,'CNY',2,'half_up',true,false FROM departments WHERE code='E2EA';",
    );
    await page.goto('/system');
    await btn('业务规则').click();
    await btn('合同交付规则').click();
    await page.getByRole('button', { name: /理工 · 发明专利初稿交付/ }).click();
    await expect(field('第1项合同价')).toHaveValue('3000');
    await field('第1项合同价').fill('3600');
    await admin('deliveryTemplate', '发布新版本');
    await expect(page.getByRole('button', { name: /理工 · 发明专利初稿交付/ })).toContainText('V2');
    await page.getByRole('button', { name: /文科 · 法学专项/ }).click();
    await btn('退费规则').click();
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.setViewportSize({ width: 1440, height: 1380 });
    await portalPhoto(page, 'rule-refund');
    await page.setViewportSize({ width: 1440, height: 960 });
    // A stale publication cannot silently overwrite the new departmental version.
    const stale = await page.request.post('/api/v1/system/admin/deliveryTemplate', {
      headers: portalHeaders(director),
      data: { data: { department: 'E2EA', template: choices.templates.find((t) => t.track === '理工') } },
    });
    expect(stale.status()).toBe(409);
    const wrongBinding = await page.request.post('/api/v1/system/admin/deliveryPrice', {
      headers: portalHeaders(director),
      data: {
        data: {
          department: 'E2EA',
          id,
          binding: randomUUID(),
          version: assigned.version + 1,
          revision: 0,
          method: 'project',
          price: '850',
          approval: '与实际派师不符',
        },
      },
    });
    expect(wrongBinding.status()).toBe(409);
    await btn('教师结算').click();
    const row = page.locator('details.rule-price').filter({ hasText: '理工模板学员' });
    await row.locator('summary').click();
    await expect(row).toContainText('项目待核价');
    await expect(row.getByRole('combobox', { name: '结算方式' })).toBeDisabled();
    await expect(row.getByLabel('教师项目结算价（元）')).toHaveValue('');
    await row.getByLabel('教师项目结算价（元）').fill('850');
    await row.getByLabel('核价依据').fill('教研审批单 012');
    await admin('deliveryPrice', '保存教师结算');
    await expect(row.locator('summary')).toContainText('¥850');
    const projectPolicy = row.getByRole('combobox', { name: '项目费政策' });
    await expect(projectPolicy.locator('option:checked')).toHaveText('专利 · Vtemplate');
    await expect(projectPolicy.locator('option')).toHaveCount(2);
    const wrongPolicy = sql(
      "SELECT p.id FROM fin_policies p JOIN departments d ON d.id=p.department_id WHERE d.code='E2EA' AND p.kind='project' AND p.category='paper' LIMIT 1",
    );
    const mismatched = await page.request.post('/api/v1/system/admin/deliveryBudget', {
      headers: portalHeaders(director),
      data: {
        data: {
          department: 'E2EA',
          binding,
          id,
          version: assigned.version + 1,
          revision: 1,
          policyId: wrongPolicy,
          occurredOn: new Date().toISOString().slice(0, 10),
        },
      },
    });
    expect(mismatched.status()).toBe(422);
    await portalPhoto(page, 'rule-teacher');
    await admin('deliveryBudget', '登记预算 ¥850');
    await expect(row).toContainText('已登记预算');
    expect(sql(`SELECT count(*) FROM fin_budgets WHERE external_key='delivery:${id}' AND ceiling=850`)).toBe('1');
    const forbidden = await page.request.post('/api/v1/system/admin/deliveryPrice', {
      headers: portalHeaders(director),
      data: {
        data: {
          department: 'E2EA',
          binding,
          id,
          version: assigned.version + 1,
          revision: 1,
          method: 'project',
          price: '950',
          approval: '重复核价',
        },
      },
    });
    expect(forbidden.status()).toBe(409);
    await loginPortal(page, 'teacher');
    const sources: Schema['B4Sources'] = await get('/teaching/me/claim-sources?limit=100');
    const project = sources.items.find((s) => s.kind === 'project' && s.description === '中文发明专利初稿');
    expect(Number(project?.basis)).toBe(850);
    await loginPortal(page, 'sales');
    const snapshot = (await get('/sales/leads/' + scienceLead + '/plan')).template;
    expect(snapshot.version).toBe(1);
    expect(snapshot.terms.items[0].amount).toBe('3250');
    expect(snapshot.terms.refund.termination).toContain('阶段成果');
    expect(JSON.stringify(snapshot)).not.toContain('教研审批单');
    expect((await get('/sales/choices')).templates.find((t: Schema['DeliveryTemplate']) => t.track === '理工').terms.items[0].amount).toBe(
      '3600',
    );
  } finally {
    reset();
  }
});
