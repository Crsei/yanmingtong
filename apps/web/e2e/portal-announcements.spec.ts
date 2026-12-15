import { expect, test, type Page } from '@playwright/test';
import { loginPortal, portalPhoto, privateUpload, result } from './portal-fixture';

async function compose(page: Page, role: 'academic' | 'finance' | 'director') {
  await loginPortal(page, role);
  await page.goto('/inbox');
  await page.getByRole('button', {name: '发布公告'}).click();
  return page.getByRole('form', {name: '新建公告'});
}

test('@portal 教务按岗位通知学管，财务只能通知教师，已发记录按身份隔离', async ({page}) => {
  for (const [role, target, title, body] of [
    ['academic', 'advisor', '本周服务回访安排', '请核对本周回访记录，更新学生进度及需要协同的问题。'],
    ['finance', 'teacher', '月度课时核验提醒', '请各位老师在本月结算前核对本人授课记录，补充缺失的授课凭证。'],
  ] as const) {
    const form = await compose(page, role);
    const audience = form.getByLabel('通知范围', {exact: true});
    if (role === 'finance') await expect(audience.locator('option')).toHaveText(['全体课任老师']);
    await audience.selectOption(target);
    await form.getByLabel('标题').fill(title);
    await form.getByLabel('公告正文').fill(body);
    await form.getByLabel('截止日期').fill('2027-01-15');
    const message = await result<'Announcement'>(page, 'POST', '/announcements', 201, () => form.getByRole('button', {name: '发送公告'}).click());
    expect(message).toMatchObject({targetRole: target, targeted: false, recipientCount: 1, deadline: '2027-01-15'});
    await expect(page.getByLabel('已发公告详情')).toContainText(body);
    if (role === 'finance') await expect(page.getByLabel('发布历史')).not.toContainText('本周服务回访安排');
    await portalPhoto(page, `announcement-${role}`);
  }
});

test('@portal 负责人指定教师发附件，丢失回执后重试不重复投递，标读后发件人可核对', async ({page}) => {
  const title = '教学资料更新及课程安排';
  const body = '请按附件中的课程安排核对近期授课时间，并在周五前确认。';
  const form = await compose(page, 'director');
  await form.getByLabel('标题').fill(title);
  await form.getByLabel('通知范围', {exact: true}).selectOption('');
  await form.getByRole('button', {name: '指定人员'}).click();
  await form.getByLabel('查找接收人').fill('验收教师');
  await form.getByRole('checkbox', {name: /验收教师/}).check();
  await form.getByLabel('公告正文').fill(body);
  const file = await privateUpload(page, '公告附件', 'schedule.pdf');
  await expect(form).toContainText(file.filename);
  const publish = form.getByRole('button', {name: '发送公告'});
  await expect(publish).toBeEnabled();
  // Commit via the actual API, then lose only the response to the browser.
  let committed = '';
  await page.route('**/api/v1/announcements', async route => {
    const response = await route.fetch();
    expect(response.status()).toBe(201);
    committed = (await response.json()).id;
    await route.abort('connectionreset');
  }, {times: 1});
  await publish.click();
  const message = await result<'Announcement'>(page, 'POST', '/announcements', 201, () => form.getByRole('button', {name: '重试原请求'}).click());
  expect(message).toMatchObject({id: committed, targeted: true, recipientCount: 1, readCount: 0, recipients: [{displayName: '验收教师'}]});
  const history = page.getByLabel('发布历史');
  await expect(history.getByRole('button', {name: new RegExp(title)})).toHaveCount(1);
  await expect(history.getByLabel('已发公告详情')).toContainText('已读 0 / 1');
  await portalPhoto(page, 'announcement-director');
  await loginPortal(page, 'teacher');
  await page.goto('/inbox');
  await expect(page.getByRole('button', {name: '发布公告'})).toHaveCount(0);
  const incoming = page.getByRole('region', {name: '通知详情'});
  await page.getByLabel('搜索本页通知').fill('课程安排');
  const notice = page.getByRole('button', {name: title, exact: true});
  await notice.click();
  await expect(incoming).toContainText(body);
  await expect(incoming).not.toContainText('接收名单');
  const [download] = await Promise.all([page.waitForEvent('download'), incoming.getByRole('link', {name: /schedule.pdf/}).click()]);
  expect(download.suggestedFilename()).toBe('schedule.pdf');
  expect(await download.failure()).toBeNull();
  await page.getByRole('row').filter({has: notice}).getByRole('button', {name: '标为已读'}).click();
  await expect(incoming).toContainText('已读');
  await portalPhoto(page, 'announcement-received');
  await loginPortal(page, 'otherAcademic');
  expect((await page.request.get(`/api/v1/announcements/${message.id}`)).status()).toBe(404);
  expect((await page.request.get(`/api/v1/files/${file.id}/access`)).status()).toBe(404);
  await page.setViewportSize({width: 375, height: 812});
  await compose(page, 'director');
  await history.getByLabel('搜索已发公告').fill('课程安排');
  await history.getByRole('button', {name: '查询', exact: true}).click();
  await expect(history.getByLabel('已发公告详情')).toContainText('已读 1 / 1');
  await expect(history).toContainText(title);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await portalPhoto(page, 'announcement-narrow');
  await history.getByLabel('搜索已发公告').fill('不匹配的检索内容');
  await history.getByRole('button', {name: '查询', exact: true}).click();
  await expect(history.getByText('未找到公告')).toBeVisible();
  await expect(history).not.toContainText(body);
});
