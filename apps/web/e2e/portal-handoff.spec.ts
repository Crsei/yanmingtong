import { execFileSync } from 'node:child_process';
import { expect, test } from '@playwright/test';
import { loginPortal, portalHeaders, portalPhoto, portalEnv, privateUpload, result } from './portal-fixture';

test('@portal 客户资料、合同分期、专业交接与逐项派师', async ({ page }) => {
  test.setTimeout(165_000);
  page.setDefaultTimeout(25000);
  page.on('pageerror', (e) => console.error(e.message));
  const sql = (input: string) =>
    execFileSync('docker', ['exec', '-i', portalEnv('E2E_PORTAL_PG'), 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1', '-U', 'postgres'], {
      input,
      encoding: 'utf8',
    }).trim();
  const major = portalEnv('E2E_MAJOR_ID');
  const dept = "(SELECT id FROM departments WHERE code='E2EA')";
  const original = sql(`SELECT quote_literal(name) FROM majors WHERE id='${major}'`);
  const btn = (name: string) => page.getByRole('button', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const student = '林一诺';
  const signPath = '/sales/contracts/';
  const next = '2027-10-10';
  const secondDeadline = '2027-11-18';
  try {
    sql(`UPDATE majors SET name='理工' WHERE id='${major}'`);
    await loginPortal(page, 'director');
    await page.goto('/system');
    await btn('部门与专业').click();
    await btn('设置教务负责人').click();
    for (const [name, person] of [
      ['设计', '设计验收教务'],
      ['理工', '验收教务'],
      ['文科', '文科验收教务'],
    ] as const) {
      const id = sql(`SELECT b.id FROM role_bindings b JOIN users u ON u.id=b.user_id WHERE b.role='academic' AND u.display_name='${person}'`);
      await page.getByLabel(name + '教务负责人').selectOption(id);
    }
    const [admin] = await Promise.all([page.waitForResponse((r) => r.url().endsWith('/admin/academicHeads')), btn('确认提交').click()]);
    expect(admin.status()).toBe(204);
    await expect(page.getByText(/理工教务：验收教务/)).toBeVisible();
    await portalPhoto(page, 'heads');
    const sales = await loginPortal(page, 'sales');
    await page.goto('/sales/leads');
    await btn('新增客户').click();
    for (const [name, value] of Object.entries({
      customerName: student,
      nickname: '一诺同学',
      phone: '13800002701',
      source: '小红书 · 图文',
      project: '论文精修',
      schoolMajor: '本科院校 / 软件工程',
      quotedAmount: '48000.00',
      note: '核对签约资料',
    })) {
      await page.locator('#customer-editor [name=' + name + ']').fill(value);
    }
    await btn('一咨').click();
    const lead = await result<'Lead'>(page, 'POST', '/sales/leads', 201, () => btn('保存').click());
    expect(lead.status).toBe('一咨');
    const row = page.getByRole('row').filter({ hasText: student });
    await row.getByText('改状态').click();
    await btn('逼单').click();
    await page.locator('textarea[name=note]').fill('本周完成签约，继续跟进付款安排。');
    await portalPhoto(page, 'edit');
    const path = '/sales/leads/' + lead.id;
    const edited = await result<'Lead'>(page, 'PUT', path, 200, () => btn('保存').click());
    expect(edited.status).toBe('逼单');
    await row.getByText('详情').click();
    const editor = page.locator('#customer-editor');
    const follow = editor.getByRole('combobox', { name: '跟进阶段' });
    await expect(follow).toHaveValue('逼单');
    for (const [name, value] of Object.entries({
      phone: '13800002702',
      date: '2026-10-20',
      source: '公开课',
      project: '论文与科研指导',
      schoolMajor: '本科 / 计算机',
      quotedAmount: '48000',
      note: '本周完成签约，核对付款安排。',
    }))
      await editor.locator('[name=' + name + ']').fill(value);
    await follow.selectOption('合同修改敲定');
    await portalPhoto(page, 'edit-details');
    const updated = await result<'Lead'>(page, 'PUT', path, 200, () => btn('保存客户信息').click());
    expect(updated).toMatchObject({
      phone: '13800002702',
      date: '2026-10-20',
      source: '公开课',
      status: '合同修改敲定',
      followStatus: '合同修改敲定',
      project: '论文与科研指导',
      schoolMajor: '本科 / 计算机',
      quotedAmount: '48000',
    });
    await expect(page.getByText('客户信息已保存')).toBeVisible();
    await page.reload();
    await expect(follow).toHaveValue('合同修改敲定');
    await expect(editor.locator('[name=note]')).toHaveValue('本周完成签约，核对付款安排。');
    await btn('学生服务初始信息').click();
    await page.getByLabel('目标学校', { exact: true }).fill('同济大学');
    await result<'PlanView'>(page, 'PUT', path + '/plan', 200, () => btn('保存服务规划').click());
    await page.reload();
    await btn('学生服务初始信息').click();
    await expect(page.getByLabel('目标学校', { exact: true })).toHaveValue('同济大学');
    const stale = await page.request.put('/api/v1' + path, {
      headers: portalHeaders(sales),
      data: {
        expectedVersion: lead.version,
        profile: { customerName: '旧版本', source: '电话', project: '申请', currency: 'CNY', date: lead.date },
      },
    });
    expect(stale.status()).toBe(409);
    await page.goto('/sales/contracts');
    await row.getByText('确认签单 / 修改').click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    await dialog.getByLabel('班型').fill('精品班');
    await field('专业').selectOption(major);
    await privateUpload(page, '合同原件', 'service.pdf');
    const evidence = await privateUpload(page, '收款凭证', 'payment.pdf');
    await dialog.getByText('预览', { exact: true }).last().click();
    await expect(dialog.locator('iframe')).toHaveAttribute('src', /^blob:/);
    await dialog.getByText('收起预览').click();
    await field('第1笔收款时间').fill('2026-10-20T15:00');
    await field('第1笔金额').fill('30000');
    await btn('＋ 添加收款 / 待收款').click();
    await field('第2笔收款时间').fill('2026-11-10T18:00');
    await expect(field('第2笔金额')).toHaveValue('18000');
    await field('收款公司').fill('研明通教育科技有限公司');
    const categories = dialog.locator('.sign-categories > div:first-of-type');
    const papers = dialog.getByRole('group', { name: /^论文服务 / });
    await categories.getByText('论文', { exact: true }).click();
    await dialog.getByLabel('具体服务名称').fill('EI论文');
    await dialog.getByLabel('交付时间').fill(next);
    await btn('＋ 添加服务内容').click();
    await papers.nth(1).getByLabel('具体服务名称').fill('临时服务');
    await btn('＋ 添加服务内容').click();
    await papers.nth(2).getByLabel('具体服务名称').fill('中文核心论文');
    await btn('删除第 2 项服务').click();
    await expect(papers).toHaveCount(2);
    await expect(papers.nth(1).getByLabel('具体服务名称')).toHaveValue('中文核心论文');
    await categories.getByText('竞赛', { exact: true }).click();
    await dialog.getByLabel('具体服务名称').fill('竞赛指导');
    await dialog.getByLabel('交付时间').fill(next);
    await btn('新增类目').click();
    await field('自定义类目').fill('科研辅导');
    await btn('添加类目').click();
    await dialog.getByLabel('具体服务名称').fill('科研选题辅导');
    await dialog.getByLabel('交付时间').fill(next);
    // The second paper is incomplete and is not on screen. Submission must
    // select that category without losing either service or issuing a sign.
    await dialog.getByRole('button', { name: '确认签单', exact: true }).click();
    await expect(dialog.getByRole('alert')).toContainText('请补齐「论文」');
    await expect(papers.first().getByLabel('交付时间')).toHaveValue(next);
    await papers.nth(1).getByLabel('交付时间').fill(secondDeadline);
    await expect(dialog.locator('.sign-selected').getByText(/论文 · 2 ✓/)).toHaveCount(1);
    await expect(dialog.locator('.sign-categories small')).toContainText('论文、竞赛、科研辅导 · 共 4 项服务');
    await page.setViewportSize({ width: 375, height: 812 });
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    await page.setViewportSize({ width: 1440, height: 1080 });
    await dialog.locator('.sign-add-service').scrollIntoViewIfNeeded();
    await portalPhoto(page, 'sign-multiple-services');
    await dialog.evaluate((el) => {
      (document.activeElement as HTMLElement)?.blur();
      el.scrollTop = 0;
    });
    await portalPhoto(page, 'sign');
    const signed = await result<'SignResult'>(page, 'POST', path + '/sign', 201, () =>
      dialog.getByRole('button', { name: '确认签单', exact: true }).click(),
    );
    await expect(page.getByText('签单成功，学生档案已自动同步')).toBeVisible();
    await expect(page.getByText('¥18,000.00')).toBeVisible();
    await portalPhoto(page, 'signed');
    await page.getByText('返回客户列表').click();
    await row.getByText('详情').click();
    await expect(page.getByText('62.5%')).toBeVisible();
    await expect(page.locator('#customer-editor [name=phone]')).toHaveValue('13800002702');
    await portalPhoto(page, 'profile');
    await editor.locator('[name=nickname]').fill('小诺');
    await follow.selectOption('暂缓跟进');
    const postSign = await result<'Lead'>(page, 'PUT', path, 200, () => btn('保存客户信息').click());
    expect(postSign).toMatchObject({
      signed: true,
      status: '已签单',
      followStatus: '暂缓跟进',
      contractId: signed.contractId,
      studentId: signed.studentId,
    });
    await btn('关闭').click();
    await row.getByText('改状态').click();
    await expect(follow).toHaveValue('暂缓跟进');
    await expect(editor.locator('[name=nickname]')).toHaveValue('小诺');
    await editor.locator('[name=note]').fill('签单后确认付款安排。');
    await btn('一咨').click();
    await portalPhoto(page, 'signed-edit');
    const afterEdit = await result<'Lead'>(page, 'PUT', path, 200, () => btn('保存').click());
    expect(afterEdit).toMatchObject({
      signed: true,
      status: '已签单',
      followStatus: '一咨',
      contractId: signed.contractId,
      contractAmount: '48000',
    });
    await expect(page).toHaveURL(url => url.pathname === '/sales/leads' && !url.hash);
    await page.reload();
    await page.getByRole('combobox', { name:'跟进状态', exact: true }).selectOption('一咨');
    await expect(page).toHaveURL(url => url.searchParams.get('status') === '一咨');
    await expect(row).toContainText('一咨');
    await row.getByText('详情').click();
    await expect(follow).toHaveValue('一咨');
    await expect(editor.locator('[name=note]')).toHaveValue('签单后确认付款安排。');
    await btn('合同收款').click();
    await expect(field('第2笔金额')).toHaveValue('18000');
    await portalPhoto(page, 'payments');
    await page.getByText('更换收款凭证').click();
    const replacement = await privateUpload(page, '上传收款凭证', 'payment-complete.pdf');
    await btn('第2笔更改已收').click();
    const draft = await result<'Lead'>(page, 'PUT', path + '/collection', 200, () => btn('保存').click());
    expect(draft.submittedAt).toBeUndefined();
    const sent = await result<'Lead'>(page, 'PUT', path + '/collection', 200, () => btn('提交审核').click());
    expect(sent.submittedAt).toBeTruthy();
    await page.reload();
    await btn('合同收款').click();
    await expect(btn('第2笔更改待收')).toBeVisible();
    await loginPortal(page, 'finance');
    const finance = (await (await page.request.get('/api/v1/finance/contract-intakes')).json()).items.find(
      (i: { contractId: string }) => i.contractId === signed.contractId,
    );
    expect(finance.collection.installments[1].received).toBe(true);
    expect((await page.request.get('/api/v1/files/' + evidence.id + '/access')).status()).toBe(404);
    expect((await page.request.get('/api/v1/files/' + replacement.id + '/access')).status()).toBe(200);
    await loginPortal(page, 'academic');
    await page.goto('/academic/students');
    const card = page.getByRole('article').filter({ hasText: student });
    await expect(card).toContainText('理工');
    const intake = await result<'AcademicIntake'>(
      page,
      'GET',
      '/academic/intakes/' + (await card.getByText('交接详情').getAttribute('href'))!.split('/').pop(),
      200,
      () => card.getByText('交接详情').click(),
    );
    expect(intake).toMatchObject({ phone: '13800002702', nickname: '小诺', customerNumber: lead.customerNumber, studentId: signed.studentId });
    expect(intake.deliveryItems.map((d) => [d.category, d.content, d.deadline])).toEqual([
      ['论文', 'EI论文', next],
      ['论文', '中文核心论文', secondDeadline],
      ['竞赛', '竞赛指导', next],
      ['科研辅导', '科研选题辅导', next],
    ]);
    expect(new Set(intake.deliveryItems.map((d) => d.id)).size).toBe(4);
    await expect
      .poll(() =>
        sql(
          `SELECT string_agg(u.display_name,',') FROM inbox_notifications n JOIN users u ON u.id=n.recipient_id WHERE n.kind='academic.intake' AND n.resource_id='${intake.id}'`,
        ),
      )
      .toBe('验收教务');
    await portalPhoto(page, 'academic-intake');
    expect(JSON.stringify(intake)).not.toContain(evidence.id);
    const delivery = intake.deliveryItems[0]!.id;
    await page.getByText('教师分配', { exact: true }).first().click();
    const binding = portalEnv('E2E_TEACHER_BINDING');
    await page.getByRole('dialog').getByRole('combobox', { name: '授课教师' }).selectOption(binding);
    await portalPhoto(page, 'assign');
    const assigned = await result<'B2Delivery'>(page, 'PUT', '/academic/deliveries/' + delivery + '/assignments', 200, () =>
      btn('指派老师').click(),
    );
    expect(assigned).toMatchObject({ kind: 'paper', teacherBindingId: binding, content: 'EI论文', deadline: next });
    for (const who of ['designHead', 'artsHead'] as const) {
      const other = await loginPortal(page, who);
      for (const route of ['/academic/intakes', '/academic/overview', '/academic/supervision']) {
        const response = await page.request.get('/api/v1' + route);
        expect(response.status()).toBe(200);
        expect(await response.text()).not.toContain(student);
      }
      for (const route of [
        '/academic/intakes/' + intake.id,
        '/students/' + signed.studentId + '/profile',
        '/academic/students/' + signed.studentId + '/plans',
        '/academic/deliveries/' + delivery,
      ]) {
        expect((await page.request.get('/api/v1' + route)).status(), route).toBe(404);
      }
      const attempt = await page.request.put('/api/v1/academic/deliveries/' + delivery + '/assignments', {
        headers: portalHeaders(other),
        data: { expectedVersion: assigned.version },
      });
      expect(attempt.status()).toBe(404);
    }
    await loginPortal(page, 'teacher');
    expect((await page.request.get('/api/v1/teaching/tasks/' + delivery)).status()).toBe(200);
    expect((await page.request.get('/api/v1/academic/deliveries/' + delivery)).status()).toBe(200);
    expect((await page.request.get('/api/v1/academic/deliveries/' + intake.deliveryItems[1]!.id)).status()).toBe(404);
    await loginPortal(page, 'sales');
    await page.goto(signPath + lead.id);
    await expect(page.getByText(/3 项交付待派师/)).toBeVisible();
  } catch (err) {
    if (!page.isClosed()) await portalPhoto(page, 'handoff-failure');
    throw err;
  } finally {
    sql(`DELETE FROM edu_major_heads WHERE department_id=${dept}; UPDATE majors SET name=${original} WHERE id='${major}';`);
  }
});
