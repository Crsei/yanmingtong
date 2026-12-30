import { expect, test, type Locator } from '@playwright/test';
import { loginPortal, portalPhoto, result, signedDelivery } from './portal-fixture';

// A fitting document alone cannot detect a clipped dialog or a horizontally displaced panel.
async function fitsViewport(surface: Locator) {
  await expect(surface).toBeVisible();
  const dimensions = await surface.evaluate(element => {
    const bounds = element.getBoundingClientRect();
    return {
      document: document.documentElement.scrollWidth - window.innerWidth,
      content: element.scrollWidth - element.clientWidth,
      left: bounds.left, right: bounds.right - window.innerWidth,
    };
  });
  expect(dimensions.document).toBeLessThanOrEqual(0);
  expect(dimensions.content).toBeLessThanOrEqual(0);
  expect(dimensions.left).toBeGreaterThanOrEqual(0);
  expect(dimensions.right).toBeLessThanOrEqual(0);
}

test('@portal 公开目录键盘入口、时间校验、筛选无结果与断线重读', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 });
  const path = '/api/v1/public/opportunities';
  const reads: string[] = [];
  page.on('request', request => {
    const url = new URL(request.url());
    if (url.pathname.startsWith('/api/')) reads.push(url.pathname);
  });
  await page.route(url => url.pathname === path, route => route.abort('connectionreset'), { times: 1 });
  await page.goto('/public/admissions');
  const main = page.getByRole('main');
  await expect(main.getByRole('alert')).toContainText('检查连接后重试');
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: '跳到主要内容' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(main).toBeFocused();
  await expect(main.getByRole('link', { name: '招生资讯预览' })).toHaveAttribute('aria-current', 'page');
  const [retried] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === path),
    main.getByRole('button', { name: '重新加载' }).click(),
  ]);
  expect(retried.status()).toBe(200);
  await expect(main.getByRole('alert')).toHaveCount(0);
  const from = main.getByLabel('开始时间（含）');
  const until = main.getByLabel('结束时间（不含）');
  await from.fill('2026-09-01T09:00');
  await until.fill('2026-09-01T09:00');
  const filter = main.getByRole('button', { name: '筛选内容' });
  await filter.click();
  await expect(until).toBeFocused();
  await expect(until).toHaveAccessibleDescription('结束时间必须晚于开始时间。');
  expect(reads).toEqual([path, path]);
  await until.fill('2026-09-01T10:00');
  await main.getByLabel('资讯类别').selectOption('pre_admission');
  const school = main.getByLabel('院校');
  await school.fill('仅用于隔离验收的无匹配院校');
  const [filtered] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === path), filter.click(),
  ]);
  expect(filtered.status()).toBe(200);
  expect(new URL(filtered.url()).searchParams.get('kind')).toBe('pre_admission');
  expect(await filtered.json()).toEqual([]);
  await expect(main.getByText('没有符合筛选条件的公开内容')).toBeVisible();
  await fitsViewport(main);
  await portalPhoto(page, 'public-filter-empty-narrow');
  const [reset] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === path),
    main.getByRole('button', { name: '重置筛选' }).click(),
  ]);
  expect(reset.status()).toBe(200);
  expect(new URL(reset.url()).search).toBe(new URL(retried.url()).search);
  await expect(school).toHaveValue('');
  await expect(from).toHaveValue('');
  await expect(until).toHaveValue('');
  await expect(main.getByLabel('资讯类别')).toHaveValue('summer_camp');
  await expect(main.getByText('没有符合筛选条件的公开内容')).toHaveCount(0);
  expect(reads.every(read => read === path)).toBe(true);
});

test('@portal 博主登记获客：关联列表失败不丢草稿，单价错误可定位并纠正', async ({ page }) => {
  await loginPortal(page, 'blogger');
  await page.setViewportSize({ width: 320, height: 520 });
  await page.goto('/blogger/leads');
  const opener = page.getByRole('button', { name: '登记获客', exact: true });
  await expect(opener).toBeVisible();
  const promotions = '/api/v1/blogger/promotions';
  await page.route(url => url.pathname === promotions, route => route.abort('connectionreset'), { times: 1 });
  const writes: string[] = [];
  page.on('request', request => { if (request.method() === 'POST') writes.push(new URL(request.url()).pathname); });
  await opener.click();
  const dialog = page.getByRole('dialog', { name: /^登记获客/ });
  await expect(dialog.getByRole('alert')).toContainText('检查连接后重试');
  await dialog.getByLabel('微信名').fill('隔离验收用户');
  await dialog.getByLabel('报班意向').fill('论文');
  await dialog.getByLabel('拉群时间').fill('2026-10-20T14:30');
  await dialog.getByLabel('申请方向').selectOption('设计');
  await dialog.getByLabel('获客来源').selectOption('图文');
  const retry = dialog.getByRole('button', { name: '重新加载' });
  await retry.focus();
  await expect(retry).toBeInViewport();
  const [choices] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === promotions),
    retry.click().then(() => expect(dialog.getByRole('alert')).toHaveCount(0)),
  ]);
  expect(choices.status()).toBe(200);
  await expect(dialog.getByLabel('微信名')).toHaveValue('隔离验收用户');
  const save = dialog.getByRole('button', { name: '保存获客' });
  await save.click();
  const price = dialog.getByLabel(/登记单价/);
  await expect(price).toBeFocused();
  await expect(price).toHaveAccessibleDescription('请填写单价');
  await fitsViewport(dialog);
  await portalPhoto(page, 'blogger-required-price-narrow');
  await price.fill('1.00001');
  await save.click();
  await expect(price).toHaveAccessibleDescription('请输入非负金额，最多四位小数。');
  await price.fill('0.0001');
  await expect(price).toHaveAttribute('aria-invalid', 'false');
  await expect(dialog.getByRole('alert')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(opener).toBeFocused();
  expect(writes).not.toContain('/api/v1/blogger/leads');
});

test('@portal 教师任务筛选、局部失败恢复、历史空态及窄屏授课凭证纠错', async ({ page }) => {
  const { deliveryId } = await signedDelivery(page, 'portfolio');
  await loginPortal(page, 'teacher');
  await page.setViewportSize({ width: 320, height: 568 });
  await page.goto('/teaching/tasks');
  const main = page.getByRole('main');
  const list = main.getByRole('region', { name: '我的教学任务' });
  const category = main.getByRole('button', { name: '查看作品集任务' });
  await category.click();
  await expect(category).toHaveAttribute('aria-pressed', 'true');
  await expect(list.getByLabel('筛选服务类型')).toHaveValue('portfolio');
  const search = list.getByRole('searchbox', { name: '搜索学生或任务名称' });
  await search.fill('仅用于隔离验收的无匹配任务');
  await expect(list.getByText('没有符合筛选条件的任务')).toBeVisible();
  await list.getByRole('button', { name: '查看全部负责的任务 →' }).click();
  await expect(search).toHaveValue('');
  await expect(category).toHaveAttribute('aria-pressed', 'false');
  await expect(list.getByRole('button', { name: /^全部负责的任务/ })).toHaveAttribute('aria-pressed', 'true');
  await search.fill(deliveryId);
  await expect(list.getByRole('link', { name: '学生任务', exact: true })).toHaveAttribute('href', `/teaching/tasks/${deliveryId}`);
  await fitsViewport(main);
  await portalPhoto(page, 'teacher-queue-narrow');

  // A cold page must not mistake an unavailable overview for a verified total of one.
  const overview = '/api/v1/teaching/me/overview';
  await page.route(url => url.pathname === overview, route => route.abort('connectionreset'), { times: 1 });
  await page.goto(`/teaching/tasks/${deliveryId}`);
  await expect(main.getByText(/无法核对同一学生的其他任务/)).toBeVisible();
  await expect(main.getByRole('heading', { name: '当前交付任务' })).toBeVisible();
  const history = main.getByRole('button', { name: '查看历史进度 →' });
  await history.click();
  const snapshots = page.getByRole('dialog', { name: '历史进度' });
  await expect(snapshots).toContainText('尚未登记教学进度');
  await expect(snapshots).toContainText('任务下暂无已关联材料');
  await fitsViewport(snapshots);
  await portalPhoto(page, 'teacher-history-empty-narrow');
  await page.keyboard.press('Escape');
  await expect(history).toBeFocused();
  const [recovered] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === overview),
    main.getByRole('alert').getByRole('button', { name: '重新加载' }).click(),
  ]);
  expect(recovered.status()).toBe(200);
  await expect(main.getByRole('heading', { name: '交付任务 × 1' })).toBeVisible();
  const add = main.getByRole('button', { name: '新增记录', exact: true });
  await expect(add).toBeEnabled();
  await add.click();
  const lesson = page.getByRole('dialog', { name: '新增授课记录' });
  await expect(lesson.getByLabel('授课任务')).toHaveValue(deliveryId);
  await expect(lesson.getByLabel('关联教学进度')).toHaveCount(0);
  const day = new Date().toISOString().slice(0, 10);
  await lesson.getByLabel('授课日期').fill(day);
  await lesson.getByLabel('上课分钟').fill('90');
  await expect(lesson.getByLabel('实际课时')).toHaveValue('');
  await lesson.getByLabel('实际课时').fill('1.25');
  await lesson.getByLabel('课程内容').fill('作品目录与选题指导');
  await lesson.getByLabel('学生可见进度', { exact: true }).fill('请确认作品目录');
  await lesson.getByLabel('完成百分比').fill('0');
  await lesson.getByLabel('内部备注').fill('需内部复核目录版本');
  const quote = await result<'B3LessonQuote'>(page, 'GET', `/teaching/tasks/${deliveryId}/lesson-quote`, 200,
    () => lesson.getByLabel('课程类别').selectOption('作品集'));
  expect(Number(quote.units)).toBe(1.25);
  await expect(lesson.getByLabel('实际课时')).toHaveValue('1.25');
  await expect(lesson.getByLabel('课程类别').locator('option')).toHaveText([
    '选择本次实际类别', '作品集', '夏令营预推免', '论文', '专利', '竞赛', '绩点辅导', '聊单咨询', '试听课', '讲座课', '南网', '实习', '英语课', '报销', '奖金', '工资', '其他', '设计软件', '自定义',
  ]);
  await lesson.getByLabel('外部录屏链接').fill('https://example.invalid/lesson');
  await lesson.getByLabel('录屏密码').fill('sample-code');
  const proof = lesson.getByLabel('私有课程凭证');
  await proof.setInputFiles({ name: 'invalid.txt', mimeType: 'text/plain', buffer: Buffer.from('invalid') });
  const submit = lesson.getByRole('button', { name: '登记授课记录' });
  await expect(lesson.getByRole('alert')).toContainText('请选择非空');
  await expect(submit).toBeDisabled();
  await fitsViewport(lesson);
  await portalPhoto(page, 'teacher-proof-error-narrow');
  await lesson.getByRole('button', { name: '移除所选文件' }).click();
  await expect(proof).toHaveValue('');
  await expect(lesson.getByRole('alert')).toHaveCount(0);
  await expect(lesson.getByLabel('课程内容')).toHaveValue('作品目录与选题指导');
  await expect(submit).toBeDisabled();
  await expect(lesson.getByLabel('参会时间截图', { exact: true })).toHaveAttribute('required', '');
  const screenshot = await page.screenshot({ type: 'png' });
  const [put, completed] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname.startsWith('/ymt-private/staging/')),
    page.waitForResponse(r => r.request().method() === 'POST' && /^\/api\/v1\/uploads\/[\da-f-]+\/complete$/.test(new URL(r.url()).pathname)),
    lesson.getByLabel('参会时间截图', { exact: true }).setInputFiles({ name: 'attendance.png', mimeType: 'image/png', buffer: screenshot }),
  ]);
  expect(put.status()).toBe(200);
  expect(completed.status()).toBe(200);
  const attendance = await completed.json();
  expect(attendance).toMatchObject({ filename: 'attendance.png', contentType: 'image/png' });
  await page.setViewportSize({ width: 568, height: 320 });
  await fitsViewport(lesson);
  await submit.click({ trial: true });
  await expect(submit).toBeInViewport();
  const [request] = await Promise.all([
    page.waitForRequest(r => r.method() === 'POST' && new URL(r.url()).pathname === `/api/v1/teaching/tasks/${deliveryId}/lessons`),
    result<'B3Receipt'>(page, 'POST', `/teaching/tasks/${deliveryId}/lessons`, 201, () => submit.click()),
  ]);
  expect(request.postDataJSON()).toMatchObject({
    occurredOn: day, minutes: 90, actualHours: '1.25', proofPassword: 'sample-code', category: '作品集', content: '作品目录与选题指导',
    serviceProgress: '请确认作品目录', percent: 0, attendanceFileId: attendance.id, remark: '需内部复核目录版本',
  });
  expect(request.postDataJSON()).not.toHaveProperty('progressId');
  expect(request.postDataJSON()).not.toHaveProperty('units');
  expect(request.postDataJSON()).not.toHaveProperty('endedAt');
  expect(request.postDataJSON()).not.toHaveProperty('startedAt');
  await expect(lesson).toHaveCount(0);
  await expect(main.getByRole('table', { name: '授课记录', exact: true })).toContainText('本人登记');
  await expect(main.getByRole('table', { name: '授课记录', exact: true })).toContainText('1.25 小时');
  await main.getByRole('button', { name: '查看录屏密码' }).click();
  await expect(main.getByText('sample-code')).toBeVisible();
  await main.getByRole('button', { name: '隐藏录屏密码' }).click();
  await expect(main.getByText('sample-code')).toHaveCount(0);
  await expect(main.getByRole('table', { name: '授课记录', exact: true })).toContainText('内部备注：需内部复核目录版本');
  await main.getByRole('button', { name: '查看参会时间截图', exact: true }).click();
  const image = page.getByRole('dialog', { name: '资料预览 · 参会时间截图' });
  await expect(image.getByRole('img')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(main.getByRole('link', { name: '前往个人财务中心申报 →' })).toHaveAttribute('href', '/teaching/settlements');
  await main.getByRole('button', { name: '调整进度' }).click();
  const edit = page.getByRole('dialog', { name: '学生成果情况调整' });
  await edit.getByLabel('完成百分比').fill('0');
  await expect(edit.getByRole('progressbar')).toHaveAttribute('value', '0');
  await edit.getByLabel('内部进度说明').fill('内部核对作品集选题');
  await edit.getByLabel('学生可见进度').fill('请确认作品目录');
  await fitsViewport(edit);
  await result<'B3Receipt'>(page, 'POST', `/teaching/tasks/${deliveryId}/progress`, 201,
    () => edit.getByRole('button', { name: '登记教学进度' }).click());
  await expect(main.getByText('完成度：0%')).toBeVisible();
  await expect(main.getByRole('table', { name: '授课记录', exact: true })).not.toContainText('内部核对作品集选题');
  await fitsViewport(main);
});

test('@portal 教师跨日授课独立登记上课分钟和实际课时，必填截图、选填录屏', async ({ page }) => {
  const { deliveryId } = await signedDelivery(page, 'paper');
  await loginPortal(page, 'teacher');
  await page.goto(`/teaching/tasks/${deliveryId}`);
  await page.getByRole('button', { name: '新增记录', exact: true }).click();
  const lesson = page.getByRole('dialog', { name: '新增授课记录' });
  await expect(lesson.getByLabel('授课任务')).toHaveValue(deliveryId);
  await expect(lesson).toContainText('非课时记录');
  const day = new Date().toISOString().slice(0, 10);
  await lesson.getByLabel('授课日期').fill(day);
  await lesson.getByLabel('课程内容').fill('讨论文献引用规范');
  await lesson.getByLabel('开始时间').fill('23:30');
  await lesson.getByLabel('结束时间').fill('00:30');
  await expect(lesson.getByLabel('上课分钟')).toHaveValue('60');
  await lesson.getByLabel('上课分钟').fill('45');
  await lesson.getByLabel('实际课时').fill('1.2');
  const screenshot = await page.screenshot({ type: 'png' });
  await lesson.getByLabel('参会时间截图', { exact: true }).setInputFiles({ name: 'attendance.png', mimeType: 'image/png', buffer: screenshot });
  await expect(lesson.getByText('已确认：attendance.png')).toBeVisible();
  await expect(lesson.getByLabel('结束时间')).toHaveValue('00:30');
  const submit = lesson.getByRole('button', { name: '登记授课记录' });
  await lesson.getByLabel('课程类别').selectOption('工资');
  await expect(lesson.getByRole('alert')).toContainText('非课时记录');
  await expect(submit).toBeDisabled();
  await lesson.getByLabel('课程类别').selectOption('自定义');
  const custom = lesson.getByLabel('自定义类别');
  await custom.fill('   ');
  await submit.click();
  await expect(custom).toBeFocused();
  await custom.fill('文'.repeat(33));
  await expect(lesson.getByRole('alert')).toContainText('1–32');
  await submit.click();
  await expect(custom).toBeFocused();
  const category = '文献研读 · 入门';
  const quote = await result<'B3LessonQuote'>(page, 'GET', `/teaching/tasks/${deliveryId}/lesson-quote`, 200,
    () => custom.fill(`  ${category}  `));
  expect(Number(quote.units)).toBe(1.2);
  const url = lesson.getByLabel('外部录屏链接');
  await url.fill('https://user:password@example.invalid/lesson');
  await submit.click();
  await expect(lesson.getByRole('alert')).toContainText('不含用户名和密码');
  await url.clear();
  const [request] = await Promise.all([
    page.waitForRequest(r => r.method() === 'POST' && new URL(r.url()).pathname === `/api/v1/teaching/tasks/${deliveryId}/lessons`),
    result<'B3Receipt'>(page, 'POST', `/teaching/tasks/${deliveryId}/lessons`, 201, () => submit.click()),
  ]);
  const { startedAt, endedAt, ...other } = request.postDataJSON();
  expect(Date.parse(endedAt) - Date.parse(startedAt)).toBe(60 * 60_000);
  expect(other).toEqual({ occurredOn: day, minutes: 45, actualHours: '1.2', attendanceFileId: expect.any(String), category, content: '讨论文献引用规范' });
  await expect(lesson).toHaveCount(0);
  await page.reload();
  const history = page.getByRole('table', { name: '授课记录', exact: true });
  const row = history.getByRole('row').filter({ hasText: category });
  await expect(row).toContainText('讨论文献引用规范');
  await row.getByText('详情', { exact: true }).click();
  await expect(row).toContainText('结束时间');
  await expect(row).toContainText('45 分钟');
  await expect(row).toContainText('1.20 小时');
  await expect(row).toContainText('未提供');
});
