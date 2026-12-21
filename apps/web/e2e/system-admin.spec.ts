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

async function directEntry(page: Page, advisorPassword: string) {
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const dialog = (name: string) => page.getByRole('dialog', { name, exact: true });
  const save = async (title: string, action: string) => {
    const modal = dialog(title);
    await expect(modal.getByLabel('经办人')).toHaveValue('首位管理员');
    await expect(modal.getByLabel(/审批依据|变更原因/)).toHaveCount(0);
    const result = page.waitForResponse(r => r.url().endsWith('/system/admin/' + action) && r.request().method() === 'POST');
    await modal.getByRole('button', { name: '确认提交' }).click();
    expect((await result).status()).toBe(204);
    await expect(modal).toHaveCount(0);
  };
  const employee = dialog('新增员工');
  const dept = employee.getByRole('combobox', { name: '所属部门', exact: true });
  await button('员工与权限').click();
  for (const [name, identifier, scope, role] of [
    ['测试教师', 'T-1', 'DESIGN', 'teacher'], ['测试学管', 'A-1', 'DESIGN', 'advisor'],
    ['测试销售', 'S-1', 'SALES', 'sales'], ['测试博主', 'B-1', 'SALES', 'blogger'],
  ] as const) {
    await button('新增员工').click();
    await employee.getByLabel('姓名', { exact: true }).fill(name);
    await employee.getByLabel('登录标识').fill(identifier);
    await employee.getByRole('combobox', { name: '岗位', exact: true }).selectOption(role);
    const pw = role === 'advisor' ? advisorPassword : randomUUID();
    await secret(page, '临时密码', pw);
    await secret(page, '再次输入临时密码', pw);
    if (role === 'teacher') {
      await expect(dept.locator('option')).toHaveText(['请选择部门', '总部 · ADMIN']);
      await employee.getByLabel('公司职务（可选）').fill('论文指导');
      await employee.getByLabel('论文', { exact: true }).check();
      await employee.getByLabel('作品集', { exact: true }).check();
      await employee.getByRole('button', { name: '新建部门' }).click();
      await dialog('新建部门').getByRole('button', { name: '取消' }).click();
      await expect(dept).toHaveValue('');
    }
    if (role === 'teacher' || role === 'sales') {
      await employee.getByRole('button', { name: '新建部门' }).click();
      const unit = dialog('新建部门');
      await unit.getByLabel('部门编码').fill(scope.toLowerCase());
      await unit.getByLabel('部门名称').fill(role === 'teacher' ? '设计部' : '销售部');
      await save('新建部门', 'unit');
      await expect(dept).toHaveValue(scope);
      await expect(employee.getByLabel('姓名', { exact: true })).toHaveValue(name);
      expect(await employee.getByLabel('临时密码', { exact: true }).inputValue() === pw).toBe(true);
    } else await dept.selectOption(scope);
    if (role === 'teacher') {
      await employee.getByRole('button', { name: '新增专业' }).click();
      await dialog('新建专业').getByLabel('专业编码').fill('ART');
      await dialog('新建专业').getByLabel('专业名称').fill('设计艺术');
      await save('新建专业', 'unit');
      await expect(employee.getByLabel('授权范围')).toHaveValue('ART');
      await expect(employee.getByLabel('论文', { exact: true })).toBeChecked();
    }
    if (role === 'advisor') {
      await expect(employee.getByLabel('学生建档')).not.toBeChecked();
      await expect(employee.getByLabel('新增派师')).not.toBeChecked();
      await employee.getByLabel('学生建档').check();
    }
    await save('新增员工', 'create');
    const person = page.locator('.admin-person > summary').filter({ hasText: name });
    await expect(person).toBeVisible();
    if (role === 'teacher') {
      await expect(person).toContainText('论文指导');
      await person.click();
      await expect(button('论文 · 已授予')).toBeVisible();
      await portalPhoto(page, 'staff-qualifications');
    } else if (role === 'advisor') {
      await person.click();
      await expect(button('学生建档 · 已授予')).toBeVisible();
      await button('新增派师 · 未授予').click();
      await save('授予新增派师', 'advisorAccess');
      await person.click();
      await expect(button('新增派师 · 已授予')).toBeVisible();
      await portalPhoto(page, 'advisor-grants');
    }
  }
  await button('学生与授课').click();
  const scope = page.getByLabel('业务部门');
  await scope.selectOption('DESIGN');
  await expect(page.getByText('暂无学生档案', { exact: true })).toBeVisible();
  await button('添加学生').click();
  const student = dialog('添加学生');
  await student.getByLabel('学生姓名').fill('测试学员');
  await student.getByLabel('学号').fill('D-01');
  await student.getByRole('combobox', { name: '专业', exact: true }).selectOption('ART');
  for (const who of ['学管', '销售', '博主']) await student.getByRole('combobox', { name: who, exact: true }).selectOption({ index: 1 });
  await portalPhoto(page, 'add-student');
  await save('添加学生', 'student');
  const row = page.getByRole('article', { name: /测试学员/ });
  for (const name of ['测试学管', '测试博主', '测试销售']) await expect(row).toContainText(name);
  await row.getByRole('button', { name: '更正档案' }).click();
  await dialog('更正学生档案').getByLabel('班型').fill('论文精修班');
  await save('更正学生档案', 'studentProfile');
  await expect(row).toContainText('论文精修班');
  await row.getByRole('button', { name: '指派教师' }).click();
  const assign = dialog('指派教师');
  await assign.getByLabel('授课教师').selectOption({ index: 1 });
  await assign.getByLabel('交付类别').selectOption('paper');
  await assign.getByLabel('交付内容').fill('论文辅导');
  await save('指派教师', 'assignment');
  await expect(row).toContainText('测试教师');
  await portalPhoto(page, 'student-roster');
  await row.getByRole('button', { name: '登记授课' }).click();
  const lesson = dialog('登记授课');
  await lesson.getByLabel('授课教师').selectOption({ index: 1 });
  await lesson.getByLabel('课时类别').selectOption('论文');
  await lesson.getByLabel('关联交付任务').selectOption({ index: 1 });
  await lesson.getByLabel('授课内容').fill('论文基础课');
  await lesson.getByLabel('授课日期').fill('2026-11-03');
  await lesson.getByLabel('授课时长（分钟）').fill('47');
  await lesson.getByLabel('时薪（元）').fill('200');
  await expect(lesson).toContainText('0.78 课时');
  await expect(lesson).toContainText('¥156.67');
  await lesson.getByLabel('录屏链接').fill('https://example.invalid/test-lesson');
  await expect(lesson.getByRole('button', { name: '确认提交' })).toBeDisabled();
  await portalPhoto(page, 'lesson-form');
  const image = await lesson.getByText('0.78 课时').screenshot();
  await lesson.getByLabel('参会时间截图').setInputFiles({ name: 'attendance.png', mimeType: 'image/png', buffer: image });
  await expect(lesson.getByText('已确认：attendance.png')).toBeVisible();
  await save('登记授课', 'lesson');
  await expect(row).toContainText('0.78 课时 · 47 分钟');
  await expect(row).toContainText('课时费 ¥156.67');
  const download = page.waitForEvent('download');
  await row.getByRole('link', { name: '下载参会时间截图' }).click();
  expect((await download).suggestedFilename()).toBe('attendance.png');
  await page.setViewportSize({ width: 375, height: 812 });
  await expect(row).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await portalPhoto(page, 'lesson-narrow');
  await scope.selectOption('SALES');
  await expect(page.getByText('暂无学生档案', { exact: true })).toBeVisible();
  await scope.selectOption('DESIGN');
  await expect(row).toContainText('论文辅导');
  await button('授课明细').click();
  await expect(row).toContainText('¥156.67');
  await page.setViewportSize({ width: 1440, height: 900 });
  await portalPhoto(page, 'lesson-history');
  await row.getByRole('button', { name: '更正课次' }).click();
  const fix = dialog('更正授课记录');
  await expect(fix.getByLabel('授课时长（分钟）')).toHaveValue('47');
  await fix.getByLabel('授课时长（分钟）').fill('59');
  await fix.getByLabel('参会时间截图').setInputFiles({ name: 'rechecked.png', mimeType: 'image/png', buffer: image });
  await expect(fix.getByText('已确认：rechecked.png')).toBeVisible();
  await save('更正授课记录', 'lessonCorrection');
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('0.98 课时 · 59 分钟');
  await expect(row).toContainText('课时费 ¥196.67');
}

async function importExample(page: Page) {
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const heading = (name: string) => page.getByRole('heading', { name, exact: true });
  const download = async (name: string) => {
    const file = page.waitForEvent('download');
    await page.getByRole('link', { name, exact: true }).click();
    const download = await file;
    const target = test.info().outputPath(download.suggestedFilename());
    await download.saveAs(target);
    return target;
  };
  const workbook = page.getByLabel('Excel 工作簿', { exact: true });
  await button('批量导入').click();
  await portalPhoto(page, 'import-start');
  await workbook.setInputFiles(await download('下载 Excel 模板'));
  await button('开始预检').click();
  await expect(page.getByRole('alert')).toContainText('第 5 行');
  const example = await download('下载示例');
  await workbook.setInputFiles(example);
  await button('开始预检').click();
  await expect(page.getByRole('alert')).toContainText('01.png');
  await expect(button('确认导入')).toBeDisabled();
  await page.setViewportSize({ width: 375, height: 812 });
  await expect(page.getByRole('alert')).toContainText('04.png');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await portalPhoto(page, 'import-issues-narrow');
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole('radio', { name: '仅导入名单' }).check();
  await button('开始预检').click();
  await expect(heading('预检通过')).toBeVisible();
  await expect(page.getByLabel('逐行预览')).toContainText('示例学生甲');
  await expect(page.getByLabel('各表统计')).not.toContainText('授课');
  await portalPhoto(page, 'import-preview');
  await button('确认导入').click();
  await expect(heading('导入成功')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole('status')).toContainText('新增 21 条');
  await button('继续导入').click();
  await workbook.setInputFiles(example);
  const images = [];
  for (const [i, label] of ['下载 Excel 模板', '下载示例', '全部数据', '仅导入名单'].entries()) {
    images.push({ name: `0${i+1}.png`, mimeType: 'image/png', buffer: await page.getByText(label, { exact: true }).screenshot() });
  }
  await page.getByLabel('授课附件', { exact: true }).setInputFiles(images);
  await button('开始预检').click();
  await expect(heading('预检通过')).toBeVisible();
  await expect(page.getByLabel('各表统计')).toContainText('授课');
  await expect(page.getByText(/待新增 4 条，跳过 21 条/)).toBeVisible();
  await button('移除 04.png').click();
  await expect(button('确认导入')).toBeDisabled();
  await page.getByLabel('授课附件', { exact: true }).setInputFiles(images);
  await button('开始预检').click();
  await expect(heading('预检通过')).toBeVisible();
  await button('确认导入').click();
  await expect(heading('导入成功')).toBeVisible();
  await expect(page.getByRole('status')).toContainText('新增 4 条，跳过 21 条');
  await portalPhoto(page, 'import-success');
}
// The launcher issues a real code on a disposable PTY. Never capture a filled secret field.
test('@portal-admin 空库初始化、分部建号、密码重置、规则发布和普通负责人隔离', async ({ page }) => {
  test.setTimeout(140_000);
  page.setDefaultTimeout(12_000);
  const advisorPassword = randomUUID();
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
    expect(session.mustChangePassword).toBe(password === initial || password === reset || password === advisorPassword);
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
  const save = async () => {
    await expect(dialog.getByLabel('经办人')).toHaveValue('首位管理员');
    await expect(dialog.getByLabel('经办人')).not.toBeEditable();
    await expect(dialog.getByLabel(/审批依据|变更原因/)).toHaveCount(0);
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
  await field('部门代码').fill('ADMIN');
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
  await expect(department).toHaveValue('ADMIN');
  await expect(page.getByText(/尚未发布。请在/)).toBeVisible();
  await portalPhoto(page, 'admin-overview');
  await link('修改密码').click();
  await link('取消，返回系统管理').click();
  await test.step('仅有 ADMIN 时在员工表单建部门，跨部门建档、关联教师和上传授课证明', () => directEntry(page, advisorPassword));
  await button('部门与专业').click();
  await button('新建部门').click();
  await dialog.getByLabel('部门编码').fill('BRANCH');
  await dialog.getByLabel('部门名称').fill('教学分部');
  await save();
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
  await save();
  await summary('分部负责人').click();
  await expect(button('添加岗位')).toBeVisible();
  await portalPhoto(page, 'admin-people');
  await button('重置密码').click();
  await secret(page, '临时密码', reset);
  await secret(page, '再次输入临时密码', reset);
  await save();
  await button('业务规则').click();
  await page.getByLabel('选择部门').selectOption('BRANCH');
  await button('发布教务统计').click();
  await dialog.getByLabel('批准时间').fill('2024-01-02T10:30');
  await dialog.getByLabel('临期自然日').fill('3');
  await dialog.getByLabel('进行中状态集').fill('open');
  await dialog.getByLabel('已完成状态集').fill('done');
  await save();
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
  await test.step('下载模板，缺凭证先导名单，再补交课次', () => importExample(page));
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
  await test.step('获授权学管本人建档、完善资料、派师和查看更正后的课次', async () => {
    await button('退出登录').click();
    await signIn('A-1', advisorPassword);
    const password = randomUUID();
    await rotate(advisorPassword, password);
    await signIn('A-1', password);
    await expect(page).toHaveURL(url => url.pathname === '/home');
    await page.goto('/advising/students');
    await page.getByText('新增学生档案', { exact: true }).click();
    const form = page.getByRole('form', { name: '新增学生档案' });
    await form.getByLabel('学生姓名').fill('本人新增学生');
    await form.getByLabel('所属专业').selectOption('ART');
    await portalPhoto(page, 'advisor-enroll');
    await button('确认建档').click();
    const student = page.getByRole('row').filter({ hasText: '本人新增学生' });
    await student.getByRole('link', { name: '学生详情' }).click();
    await page.getByText('完善升学档案', { exact: true }).click();
    const profile = page.getByRole('form', { name: '完善升学档案' });
    await profile.getByLabel('目标院校').fill('核对后目标院校');
    await button('保存升学档案').click();
    await expect(dialog.getByText('核对后目标院校 / 未填写', { exact: true })).toBeVisible();
    await button('交付进度').click();
    await page.getByText('新增派师', { exact: true }).click();
    const assign = page.getByRole('form', { name: '新增派师' });
    await assign.getByLabel('交付类别').selectOption('paper');
    await assign.getByLabel('负责老师').selectOption({ label: '测试教师' });
    await assign.getByLabel('交付内容').fill('新生论文指导');
    await portalPhoto(page, 'advisor-assign');
    await button('确认新增派师').click();
    await expect(dialog.getByRole('row').filter({ hasText: '新生论文指导' })).toBeVisible();
    await page.keyboard.press('Escape');
    await page.getByRole('row').filter({ hasText: '测试学员' }).getByRole('link', { name: '学生详情' }).click();
    await button('交付进度').click();
    const history = page.getByRole('region', { name: '课次历史' });
    await expect(history).toContainText('59 分钟');
    await expect(history).not.toContainText('47 分钟');
    await expect(history).not.toContainText('196.67');
    await history.scrollIntoViewIfNeeded();
    await portalPhoto(page, 'advisor-lesson-history');
  });
});
