import { randomUUID } from 'node:crypto';
import { resolve } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import type { Session } from '@yanmingtong/api-client';
import { portalEnv, portalHeaders, portalPhoto } from './portal-fixture';

async function secret(page: Page, label: string, value: string) {
  const input = page.getByLabel(label, { exact: true });
  await expect(input).toHaveAttribute('type', 'password');
  await input.focus();
  await page.keyboard.insertText(value);
  expect((await input.inputValue()) === value).toBe(true);
}

async function previewWorkspaces(page: Page) {
  const me = async (): Promise<Session> => (await page.request.get('/api/v1/me')).json();
  const root = await me();
  const directory = page.getByRole('heading', { name: '全局工作台', exact: true });
  const department = page.getByRole('combobox', { name: '查看部门', exact: true });
  const search = page.getByRole('searchbox', { name: '搜索角色、姓名或页面' });
  const card = (name: string) => page.getByRole('region', { name, exact: true });
  const bar = page.getByRole('complementary', { name: '全局工作台只读预览' });
  const back = bar.getByRole('link', { name: '切换预览' });
  const admin = page.getByRole('button', { name: '返回系统管理', exact: true });
  const noOverflow = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  const writes: string[] = [];
  page.on('request', req => {
    const path = new URL(req.url()).pathname;
    if (req.method() !== 'GET' && path !== '/api/v1/system/workspace') writes.push(path);
  });
  await page.getByRole('link', { name: '全局工作台' }).click();
  await expect(directory).toBeVisible();
  await expect(department).toHaveValue(root.departmentId);
  await expect(card('销售')).toContainText('暂无可选人员');
  await portalPhoto(page, 'global-directory');
  await page.setViewportSize({ width: 375, height: 812 });
  await search.fill('不存在的岗位');
  await expect(card('销售')).toHaveCount(0);
  await search.fill('教学分部');
  await page.getByRole('button', { name: '教学分部 · BRANCH' }).click();
  await search.clear();
  const branch = await department.inputValue();
  expect(branch).not.toBe(root.departmentId);
  await expect(card('部门负责人')).toContainText('暂无可选人员');
  await noOverflow();
  await portalPhoto(page, 'global-directory-narrow');
  await search.fill('教师');
  await expect(card('课任老师')).toBeVisible();
  await expect(card('销售')).toHaveCount(0);
  await search.fill('授课记录');
  await card('课任老师').getByRole('button', { name: '任务中心', exact: true }).click();
  await expect(page).toHaveURL(url => url.pathname === '/teaching/lessons');
  await expect(bar).toContainText('教学分部 · 课任老师');
  const teacher = await me();
  expect(teacher.systemPreview && teacher.roleOnly && !teacher.systemAdmin).toBe(true);
  expect(teacher.previewAdminBindingId).toBe(root.bindingId);
  expect(teacher.csrfToken !== root.csrfToken).toBe(true);
  expect(teacher.expiresAt).toBe(root.expiresAt);
  expect((await page.request.post('/api/v1/uploads', { headers: portalHeaders(teacher), data: {} })).status()).toBe(403);
  expect((await page.request.get('/api/v1/system/admin/people')).status()).toBe(403);
  await page.reload();
  await expect(bar).toContainText('教学分部 · 课任老师');
  await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible();
  await noOverflow();
  await portalPhoto(page, 'global-teacher-narrow');
  await page.setViewportSize({ width: 1440, height: 900 });

  const roles: [string, Session['role'], string, string][] = [
    ['销售','sales','客户跟进','/sales/leads'], ['博主','blogger','我的宣发','/blogger/promotions'],
    ['教务','academic','人员分配','/academic/deliveries?assignment=missing'],
    ['学管','advisor','我的专业学生','/advising/students'], ['课任老师','teacher','进入工作台','/home'],
    ['财务','finance','月度结算与账本','/finance/settlements'], ['部门负责人','director','部门经营与服务质量','/management/operations'],
    ['学生','student','信息及任务','/student/tasks'], ['内容审核','editor','内部资讯审核','/content/reviews'],
    ['游客','guest','可购权益','/guest/offers'], ['游客','guest','公开讲座','/public/lectures'],
  ];
  for (const [name, role, label, path] of roles) {
    await test.step(`${name} · ${label}`, async () => {
      await back.click();
      await expect(directory).toBeVisible();
      await expect(department).toHaveValue(branch);
      await card(name).getByRole('button', { name: label, exact: label !== '进入工作台' }).click();
      await expect(page).toHaveURL(url => url.pathname + url.search === path);
      await expect(bar).toContainText(`教学分部 · ${name}`);
      await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible();
      await expect(page.getByRole('main').getByRole('status').filter({ hasText: '正在' })).toHaveCount(0);
      await expect(page.getByRole('alert')).toHaveCount(0);
      expect((await me()).role).toBe(role);
      if (role === 'student') await expect(page.getByText('未选择具体学生', { exact: true })).toBeVisible();
      if (role === 'academic') await portalPhoto(page, 'global-academic');
    });
  }
  await page.reload();
  await expect(bar).toContainText('教学分部 · 游客');
  await admin.click();
  await expect(page.getByRole('heading', { name: '系统管理', exact: true })).toBeVisible();
  const original = await me();
  expect(original.systemAdmin && !original.previewAdminBindingId).toBe(true);
  expect(original.bindingId).toBe(root.bindingId);
  expect(original.expiresAt).toBe(root.expiresAt);
  expect(writes).toEqual([]);
}

// The launcher issues a real code on a disposable PTY. Never capture a filled secret field.
test('@portal-admin 空库初始化、分部建号、密码重置、规则发布和普通负责人隔离', async ({ page }) => {
  test.setTimeout(100_000);
  const code = portalEnv('E2E_BOOTSTRAP_CODE');
  const initial = randomUUID(), personal = randomUUID(), staff = randomUUID(), reset = randomUUID();
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const link = (name: string) => page.getByRole('link', { name, exact: true });
  const field = (name: string) => page.getByLabel(name, { exact: true });
  const department = page.getByRole('combobox', { name: '查看部门', exact: true });
  const heading = (name: string) => page.getByRole('heading', { name, exact: true });
  const signIn = async (id: string, password: string) => {
    const account = page.getByRole('textbox', { name: '账号', exact: true });
    await account.fill(id);
    await secret(page, '密码', password);
    await expect(account).toHaveValue(id);
    const [response] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith('/api/v1/sessions') && r.request().method() === 'POST', { timeout: 10_000 }),
      password === initial || password === reset ? button('登录').click() : field('密码').press('Enter'),
    ]);
    expect(response.status()).toBe(200);
    const session: Session = await response.json();
    expect(!!session.systemAdmin).toBe(id === 'HQ-ADMIN');
    expect(session.mustChangePassword).toBe(password === initial || password === reset);
  };
  const rotate = async (password: string, next: string) => {
    await expect(heading('请先修改密码')).toBeVisible();
    await secret(page, '当前密码', password);
    await secret(page, '新密码', next);
    await secret(page, '确认新密码', next);
    await button('确认修改并重新登录').click();
    await expect(page).toHaveURL(url => url.pathname === '/login');
    await expect(page.getByRole('status').filter({ hasText: '密码已修改' })).toBeVisible();
  };
  const dialog = page.getByRole('dialog');
  const save = async (reason: string) => {
    await expect(dialog.getByLabel('经办人')).toHaveValue('首位管理员');
    await expect(dialog.getByLabel('经办人')).not.toBeEditable();
    await dialog.getByLabel('审批依据 / 变更原因').fill(reason);
    const posted = page.waitForResponse(r => r.url().includes('/api/v1/system/admin/') && r.request().method() === 'POST');
    await dialog.getByRole('button', { name: '确认提交' }).click();
    expect((await posted).status()).toBe(204);
    await expect(dialog).toHaveCount(0);
  };
  const noOverflow = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.goto('/login');
  await link('初始化系统').click();
  await expect(button('创建超级管理员')).toBeVisible();
  await page.setViewportSize({ width: 375, height: 812 });
  await page.getByText('如何获取初始化码？').click();
  await expect(page.getByText(/exec http-api \/app\/account bootstrap/)).toBeVisible();
  await noOverflow();
  await page.getByText('如何获取初始化码？').click();
  await page.screenshot({ path: resolve(portalEnv('SCREENSHOT_DIR'), 'setup-empty.png'), fullPage: true });
  await page.setViewportSize({ width: 1440, height: 900 });
  await secret(page, '一次性初始化码', (code.startsWith('A') ? 'B' : 'A') + code.slice(1));
  await field('管理员姓名').fill('首位管理员');
  await field('登录账号').fill('HQ-ADMIN');
  await field('部门代码').fill('HQ');
  await field('部门名称').fill('总部');
  await secret(page, '临时密码', initial);
  await secret(page, '确认临时密码', initial);
  await button('创建超级管理员').click();
  await expect(page.getByText(/初始化码错误或已过期/)).toBeVisible();
  for (const name of ['一次性初始化码', '临时密码', '确认临时密码']) {
    expect((await field(name).inputValue()) === '').toBe(true);
  }
  await secret(page, '一次性初始化码', code);
  await secret(page, '临时密码', initial);
  await secret(page, '确认临时密码', initial);
  await button('创建超级管理员').click();
  await expect(heading('初始化成功')).toBeVisible();
  await page.reload();
  await expect(heading('初始化入口已关闭')).toBeVisible();
  await expect(button('创建超级管理员')).toHaveCount(0);
  await link('返回登录').click();
  await signIn('HQ-ADMIN', initial);
  await expect(heading('请先修改密码')).toBeVisible();
  await page.goto('/system');
  await rotate(initial, personal);
  await signIn('HQ-ADMIN', personal);
  await expect(page).toHaveURL(url => url.pathname === '/system');
  await expect(heading('系统管理')).toBeVisible();
  await expect(department).toHaveValue('HQ');
  await expect(page.getByText(/尚未发布。请在/)).toBeVisible();
  await portalPhoto(page, 'admin-overview');
  await link('修改密码').click();
  await link('取消，返回系统管理').click();
  await button('部门与专业').click();
  await button('新建部门').click();
  await dialog.getByLabel('部门编码').fill('BRANCH');
  await dialog.getByLabel('部门名称').fill('教学分部');
  await save('组织架构核准单');
  await expect(page.getByText('教学分部', { exact: true })).toBeVisible();
  await button('员工与权限').click();
  const summary = (name: string) => page.locator('.admin-person > summary').filter({ hasText: name });
  await summary('首位管理员').click();
  await expect(button('停用账号')).toHaveCount(0);
  await expect(button('重置密码')).toHaveCount(0);
  await button('新增员工').click();
  await dialog.getByLabel('姓名', { exact: true }).fill('分部负责人');
  await dialog.getByLabel('登录标识').fill('BRANCH-DIR');
  await dialog.getByRole('combobox', { name: '所属部门', exact: true }).selectOption('BRANCH');
  await dialog.getByRole('combobox', { name: '岗位', exact: true }).selectOption('director');
  await secret(page, '临时密码', staff);
  await secret(page, '再次输入临时密码', staff);
  await save('新员工入职审批');
  await summary('分部负责人').click();
  await expect(button('添加岗位')).toBeVisible();
  await portalPhoto(page, 'admin-people');
  await button('重置密码').click();
  await secret(page, '临时密码', reset);
  await secret(page, '再次输入临时密码', reset);
  await save('核验身份后重置');
  await button('业务规则').click();
  await page.getByLabel('选择部门').selectOption('BRANCH');
  await button('发布教务统计').click();
  await dialog.getByLabel('批准时间').fill('2024-01-02T10:30');
  await dialog.getByLabel('临期自然日').fill('3');
  await dialog.getByLabel('进行中状态集').fill('open');
  await dialog.getByLabel('已完成状态集').fill('done');
  await save('分部教务核准单');
  await expect(page.getByText('1 版', { exact: true })).toBeVisible();
  await portalPhoto(page, 'admin-rules');
  await button('部门概览').click();
  await department.selectOption('BRANCH');
  await expect(page.getByText(/已发布。可在/)).toBeVisible();
  await page.setViewportSize({ width: 375, height: 812 });
  await noOverflow();
  await portalPhoto(page, 'admin-narrow');
  await page.setViewportSize({ width: 1440, height: 900 });
  await button('操作日志').click();
  await page.getByLabel('操作类别').selectOption('system.');
  await button('查询').click();
  await expect(page.getByText('初始化超级管理员', { exact: true })).toBeVisible();
  const access = page.getByRole('row').filter({ has: page.getByRole('cell', { name: '查看部门概览：BRANCH', exact: true }) }).first();
  await expect(access.getByRole('cell', { name: '首位管理员', exact: true })).toBeVisible();
  await access.getByText('查看部门概览', { exact: true }).click();
  await expect(access.getByText('system.overview', { exact: true })).toBeVisible();
  await portalPhoto(page, 'admin-audit');
  await previewWorkspaces(page);
  await link('本部门工作台').click();
  await link('系统管理').click();
  await expect(heading('系统管理')).toBeVisible();
  await button('退出登录').click();
  await signIn('BRANCH-DIR', reset);
  const employee = randomUUID();
  await rotate(reset, employee);
  await signIn('BRANCH-DIR', employee);
  await expect(page).toHaveURL(url => url.pathname === '/home');
  await page.goto('/system');
  await expect(page).toHaveURL(url => url.pathname === '/home');
  await expect(page.getByRole('navigation', { name: '工作台导航' })).toBeVisible();
  await expect(link('系统管理')).toHaveCount(0);
  expect((await page.request.get('/api/v1/system/admin/people')).status()).toBe(403);
  await page.goto('/system/workspace');
  await expect(page).toHaveURL(url => url.pathname === '/home');
  expect((await page.request.get('/api/v1/system/workspace')).status()).toBe(403);
  await button('退出登录').click();
  await signIn('HQ-ADMIN', personal);
  await link('全局工作台').click();
  await page.getByRole('searchbox', { name: '搜索角色、姓名或页面' }).fill('分部负责人');
  await button('教学分部 · BRANCH').click();
  const person = page.getByRole('combobox', { name: '部门负责人预览身份' });
  await expect(person).not.toHaveValue('');
  const selected = await person.inputValue();
  await button('劳务人员').click();
  await expect(page).toHaveURL(url => url.pathname === '/management/personnel');
  await expect(page.getByRole('complementary', { name: '全局工作台只读预览' })).toContainText('分部负责人');
  const active: Session = await (await page.request.get('/api/v1/me')).json();
  expect(active.bindingId).toBe(selected);
  expect(active.roleOnly).toBe(false);
  await link('切换预览').click();
  await button('返回系统管理').click();
  await expect(heading('系统管理')).toBeVisible();
  await button('操作日志').click();
  await page.getByLabel('操作类别').selectOption('system.');
  await button('查询').click();
  await expect(page.getByText('返回系统管理', { exact: true }).first()).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: '切换只读岗位' }).first()).toContainText('首位管理员');
});
