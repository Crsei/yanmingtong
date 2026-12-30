import { randomUUID } from 'node:crypto';
import { expect, test, type Locator, type Page } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { createLead, evidence, loginAPI, loginForm, observeSalesReads, openStatuses, readLead, referral, salesApi, salesPath, type Lead } from './sales-fixture';

const label = (page: Page | Locator, name: string) => page.getByLabel(new RegExp(`^${name}`));
const button = (page: Page | Locator, name: string) => page.getByRole('button', { name, exact: true });
const link = (page: Page, name: string) => page.getByRole('link', { name, exact: true });
const nameFor = (prefix: string) => `${prefix}-${randomUUID().slice(0, 6)}`;
async function fillCustomer(form: Locator, customer: string, nick: string, amount: string) {
  for (const [field, value] of Object.entries({ 客户姓名: customer, '微信名 / 网名': nick, 登记日期: '2026-09-08', 来源: '验收咨询会', 项目: '作品集咨询', 院校专业: '视觉传达', 意向金额: amount })) {
    await label(form, field).fill(value);
  }
}
async function query(page: Page, term: string) {
  await label(page, '客户姓名或网名').fill(term);
  await button(page, '查询').click();
}
async function options(select: Locator, expected: string[]) {
  const values = await select.locator('option').evaluateAll(nodes => nodes.map(node => (node as HTMLOptionElement).value).filter(Boolean));
  expect(values.sort()).toEqual([...expected].sort());
}
async function assertPrivateURL(page: Page, secrets: string[]) {
  const address = new URL(page.url());
  expect([...address.searchParams.keys()].every(key => ['status', 'origin', 'cursor'].includes(key))).toBe(true);
  expect(secrets.some(secret => decodeURIComponent(address.href).includes(secret))).toBe(false);
}

// Every test can run independently against the fresh services created by test-live.sh.
test.describe('@sales real sales workspace', () => {
  test('login → workspace → self-created customer, zero quote and persistent follow-up', async ({ page }) => {
    await page.goto('/login');
    await loginForm(page, 'OWNER');
    await expect(page).toHaveURL(url => url.pathname === '/home');
    await page.getByRole('navigation', { name: '工作台导航' }).getByRole('link', { name: '销售获客', exact: true }).click();
    await expect(page.getByRole('heading', { name: '销售获客列表', exact: true })).toBeVisible();
    await options(label(page, '跟进状态'), [...openStatuses, '已签单']);
    await button(page, '新增客户').click();
    const form = page.locator('#customer-editor');
    const customer = nameFor('验收客户'), nick = nameFor('云舟');
    await fillCustomer(form, customer, nick, '0.00');
    const created = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === salesApi);
    await button(form, '保存').click();
    const response = await created;
    expect(response.status()).toBe(201);
    const lead: Lead = await response.json();
    expect(lead).toMatchObject({ customerName: customer, nickname: nick, origin: 'sales', status: '待接待', currency: 'CNY' });
    expect(lead.quotedAmount).toMatch(/^0(?:\.0+)?$/);
    await link(page, customer).click();
    await expect(page).toHaveURL(url => url.pathname === `${salesPath}/${lead.id}`);
    await expect(page.getByText(customer, { exact: true }).first()).toBeVisible();
    const details = button(page, '基本信息');
    await expect(details).toBeVisible();
    await evidence(page, 'sales-detail', () => details.scrollIntoViewIfNeeded());

    await button(page, '跟进记录').click();
    await button(page, '新增跟进').click();
    const select = label(page, '跟进状态');
    await options(select, openStatuses);
    await select.selectOption('一咨');
    const note = '已核对作品集方向，下次沟通准备申请材料。';
    await label(page, '跟进内容').fill(note);
    await evidence(page, 'sales-follow-up', () => label(page, '跟进内容').scrollIntoViewIfNeeded());
    await button(page, '保存跟进').click();
    await expect(page.getByText(note, { exact: true })).toBeVisible();
    await page.reload();
    await button(page, '跟进记录').click();
    await expect(page.getByText(note, { exact: true })).toBeVisible();
    await button(page, '关闭').click();
    const row = page.getByRole('row').filter({ has: link(page, customer) });
    await expect(row).toContainText('一咨');
    await expect(row).toContainText(/0(?:\.0+)?\s*CNY/);
    await evidence(page, 'sales-list', () => link(page, customer).scrollIntoViewIfNeeded());
  });

  test('whole-collection search, status and origin find a lead beyond page one; back restores scope', async ({ page, request }) => {
    const seller = await loginAPI(page.request, 'PEER');
    const blogger = await loginAPI(request, 'BLOGGER');
    const group = nameFor('分页验收');
    const seeded: Lead[] = [];
    for (let i = 1; i <= 23; i++) seeded.push(await createLead(page.request, seller, `${group}-${i}`, `${group}网名${i}`));
    const first = await page.request.get(salesApi, { params: { limit: 20 } });
    expect(first.status()).toBe(200);
    const { items, nextCursor }: components['schemas']['LeadPage'] = await first.json();
    expect(items).toHaveLength(20);
    expect(nextCursor).toBeTruthy();
    const target = seeded.find(lead => !items.some(row => row.id === lead.id));
    if (!target?.nickname) throw new Error('Missing isolated second-page customer');
    const offer = await referral(request, blogger, target.customerName, target.nickname);
    const linked = await page.request.put(`${salesApi}/${target.id}/referral`, { headers: seller, data: { expectedVersion: target.version, referralId: offer.id, matchReason: '客户已核对转介网名' } });
    expect(linked.status()).toBe(200);
    const updated: Lead = await linked.json();
    const followed = await page.request.post(`${salesApi}/${target.id}/follow-ups`, { headers: seller, data: { expectedVersion: updated.version, status: '逼单', note: '已沟通时间表' } });
    expect(followed.status()).toBe(200);

    await page.goto(salesPath);
    await query(page, group);
    await expect(link(page, '下一页')).toBeVisible();
    const result = link(page, target.customerName);
    await expect(result).toHaveCount(0);
    await link(page, '下一页').click();
    await expect(result).toBeVisible();
    expect(new URL(page.url()).searchParams.get('cursor')).toBeTruthy();
    const paged = page.url();
    await result.click();
    await expect(page).toHaveURL(url => url.pathname === `${salesPath}/${target.id}`);
    await assertPrivateURL(page, [group]);
    await button(page, '关闭').click();
    await expect(page).toHaveURL(paged);
    await expect(label(page, '客户姓名或网名')).toHaveValue(group);
    await expect(result).toBeVisible();
    await expect(result).toBeFocused();
    await link(page, '返回首页').click();
    await expect(link(page, '下一页')).toBeVisible();
    await expect(result).toHaveCount(0);

    // Each individual filter must reach the whole server collection, not just the 20 rendered rows.
    await query(page, target.nickname);
    await expect(result).toBeVisible();
    await assertPrivateURL(page, [group, target.nickname]);
    await query(page, '');
    await expect(link(page, '下一页')).toBeVisible();
    await expect(result).toHaveCount(0);
    const status = label(page, '跟进状态'), origin = label(page, '获客来源');
    await status.selectOption('逼单');
    await expect(result).toBeVisible();
    await status.selectOption('');
    await expect(link(page, '下一页')).toBeVisible();
    await expect(result).toHaveCount(0);
    await origin.selectOption('blogger');
    await expect(result).toBeVisible();
    await status.selectOption('逼单');
    await query(page, target.nickname);
    await expect(result).toBeVisible();
    await expect(page).toHaveURL(url => url.searchParams.get('status') === '逼单' && url.searchParams.get('origin') === 'blogger');
    const scoped = page.url();
    expect(new URL(scoped).searchParams.get('status')).toBe('逼单');
    expect(new URL(scoped).searchParams.get('origin')).toBe('blogger');
    await result.click();
    await assertPrivateURL(page, [group, target.nickname]);
    await button(page, '关闭').click();
    await expect(page).toHaveURL(scoped);
    await expect(status).toHaveValue('逼单');
    await expect(origin).toHaveValue('blogger');
    await expect(label(page, '客户姓名或网名')).toHaveValue(target.nickname);
    await expect(result).toBeVisible();
  });

  test('foreground recheck preserves draft, stale follow-up requires manual review and explicit resubmission', async ({ page, context }) => {
    const headers = await loginAPI(page.request, 'OWNER');
    const lead = await createLead(page.request, headers, nameFor('并发验收'), '浮舟');
    await page.goto(`${salesPath}/${lead.id}`);
    await button(page, '跟进记录').click();
    await button(page, '新增跟进').click();
    const note = '保留未提交的草稿，核对后再发送。';
    const input = label(page, '跟进内容'), save = button(page, '保存跟进');
    await label(page, '跟进状态').selectOption('方案沟通第一轮');
    await input.fill(note);
    const sibling = await context.newPage();
    await sibling.goto('/home');
    await expect(button(sibling, '退出登录')).toBeVisible();
    await page.bringToFront();
    await expect(input).toHaveValue(note);
    const competing = await sibling.request.post(`${salesApi}/${lead.id}/follow-ups`, { headers, data: { expectedVersion: lead.version, status: '一咨', note: '另一窗口已确认初步意向。' } });
    expect(competing.status()).toBe(200);
    const writePath = `${salesApi}/${lead.id}/follow-ups`;
    const conflict = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === writePath);
    await save.click();
    expect((await conflict).status()).toBe(409);
    await expect(page.getByText(/版本冲突/).first()).toBeVisible();
    await expect(input).toHaveValue(note);
    await expect(label(page, '跟进状态')).toHaveValue('方案沟通第一轮');
    await expect(save).toBeDisabled();
    await button(page, '已核对，使用当前版本').click();
    const before = await readLead(page.request, lead.id);
    expect(before.status).toBe('一咨');
    await save.click();
    await expect(page.getByText(note, { exact: true })).toBeVisible();
    await page.reload();
    await button(page, '跟进记录').click();
    await expect(page.getByText('另一窗口已确认初步意向。', { exact: true })).toBeVisible();
    await expect(page.getByText(note, { exact: true })).toHaveCount(1);
    expect((await readLead(page.request, lead.id)).status).toBe('方案沟通第一轮');
  });

  test('lost follow-up response reconciles the committed version without resending the note', async ({ page }) => {
    const headers = await loginAPI(page.request, 'OWNER');
    const lead = await createLead(page.request, headers, nameFor('断线回读'), '飞云');
    await page.goto(`${salesPath}/${lead.id}`);
    await button(page, '跟进记录').click();
    await button(page, '新增跟进').click();
    const note = '已发出作品集安排，请以服务端记录为准。';
    await label(page, '跟进内容').fill(note);
    const path = `${salesApi}/${lead.id}/follow-ups`;
    let writes = 0;
    // Forward the write to Go, discard only its HTTP response, then allow all real reads.
    await page.route(`**${path}`, async route => {
      if (route.request().method() !== 'POST') { await route.continue(); return; }
      writes++;
      const receipt = await route.fetch();
      expect(receipt.status()).toBe(200);
      await route.abort('connectionreset');
    });
    await button(page, '保存跟进').click();
    await expect(page.getByText('服务端已有与本次提交一致的跟进记录，无需重复保存。')).toBeVisible();
    await expect(button(page, '已核对，使用当前版本')).toHaveCount(0);
    await button(page, '关闭草稿').click();
    await page.reload();
    await button(page, '跟进记录').click();
    await expect(page.getByText(note, { exact: true })).toHaveCount(1);
    expect((await readLead(page.request, lead.id)).version).toBe(lead.version + 1);
    expect(writes).toBe(1);
  });

  test('link one of two same-name referrals only by explicit choice and documented reason', async ({ page, request }) => {
    const headers = await loginAPI(page.request, 'OWNER');
    const blogger = await loginAPI(request, 'BLOGGER');
    const customer = nameFor('转介验收');
    const lead = await createLead(page.request, headers, customer, '原登记网名');
    const other = await referral(request, blogger, customer, '同名北岸');
    const chosen = await referral(request, blogger, customer, '同名南岸');
    await page.goto(`${salesPath}/${lead.id}`);
    await button(page, '跟进记录').click();
    await button(page, '补关联博主转介').click();
    await label(page, '候选姓名或微信名').fill(customer);
    await button(page, '查询候选').click();
    const choose = (offer: typeof chosen) => button(page, `选择候选 ${offer.wechatName} ${offer.id}`);
    await expect(choose(other)).toBeVisible();
    await expect(choose(chosen)).toBeVisible();
    expect((await readLead(page.request, lead.id)).referralId).toBeUndefined();
    await choose(chosen).click();
    // The live editor must not silently supply a reason or commit on selection.
    await button(page, '保存关联').click();
    expect((await readLead(page.request, lead.id)).referralId).toBeUndefined();
    const reason = '已与客户核对群聊及同名南岸的转介日期。';
    await label(page, '确认依据').fill(reason);
    await button(page, '保存关联').click();
    await expect(page.getByText(/转介已关联/).first()).toBeVisible();
    await page.reload();
    await button(page, '跟进记录').click();
    await expect(page.getByText(reason, { exact: true })).toBeVisible();
    expect(await readLead(page.request, lead.id)).toMatchObject({ origin: 'blogger', referralId: chosen.id, matchReason: reason });
    const offers = await page.request.get('/api/v1/sales/referrals', { params: { q: customer } });
    expect(offers.status()).toBe(200);
    const remaining: components['schemas']['ReferralOfferPage'] = await offers.json();
    expect(remaining.items.map(offer => offer.id)).toEqual([other.id]);

    // The remaining offer can be explicitly claimed while creating another customer;
    // a matching name alone must not merge the two customer records.
    await button(page, '关闭').click();
    await button(page, '新增客户').click();
    const form = page.locator('#customer-editor');
    await form.locator('summary').click();
    await label(form, '创建方式').selectOption('blogger');
    await fillCustomer(form, customer, other.wechatName, '987.1201');
    await label(form, '候选姓名或微信名').fill(customer);
    await button(form, '查询候选').click();
    await expect(choose(other)).toBeVisible();
    await expect(choose(chosen)).toHaveCount(0);
    await choose(other).click();
    const otherReason = '客户已单独确认北岸网名，与同名客户无关。';
    await label(form, '确认依据').fill(otherReason);
    const receipt = page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === salesApi);
    await button(form, '保存').click();
    const created = await receipt;
    expect(created.status()).toBe(201);
    const separate: Lead = await created.json();
    expect(separate.id).not.toBe(lead.id);
    await page.getByRole('row').filter({hasText:other.wechatName}).getByText('详情').click();
    await expect(page).toHaveURL(url => url.pathname === `${salesPath}/${separate.id}`);
    await expect(label(page,'意向金额')).toHaveValue('987.1201');
    expect(await readLead(page.request, separate.id)).toMatchObject({ origin: 'blogger', referralId: other.id, matchReason: otherReason });
  });

  test('same-department salesperson cannot read a colleague’s detail; logout removes an abandoned draft', async ({ page, context }) => {
    const owner = await loginAPI(page.request, 'OWNER');
    const lead = await createLead(page.request, owner, nameFor('专属验收'), '测试网名');
    await page.goto(`${salesPath}/${lead.id}`);
    await button(page, '跟进记录').click();
    await button(page, '新增跟进').click();
    const draft = '另一身份不应看到这份尚未提交的跟进。';
    await label(page, '跟进内容').fill(draft);
    const otherTab = await context.newPage();
    await otherTab.goto('/home');
    await button(otherTab, '退出登录').click();
    await expect(otherTab).toHaveURL(url => url.pathname === '/login');
    await page.bringToFront();
    await expect(page).toHaveURL(url => url.pathname === '/login');
    await loginForm(page, 'PEER');
    await expect(button(page, '退出登录')).toBeVisible();
    const denied = page.waitForResponse(r => r.request().method() === 'GET' && new URL(r.url()).pathname === `${salesApi}/${lead.id}`);
    await page.goto(`${salesPath}/${lead.id}`);
    expect([403, 404]).toContain((await denied).status());
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page.getByText(lead.customerName, { exact: true })).toHaveCount(0);
    await expect(label(page, '跟进内容')).toHaveCount(0);
    await expect(button(page, '新增跟进')).toHaveCount(0);
    await button(page, '退出登录').click();
    await expect(page).toHaveURL(url => url.pathname === '/login');
    const [login] = await Promise.all([page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/v1/sessions'), loginForm(page, 'OWNER')]);
    expect(login.status()).toBe(200);
    await expect(button(page, '退出登录')).toBeVisible();
    await page.goto(`${salesPath}/${lead.id}`);
    await button(page, '跟进记录').click();
    await button(page, '新增跟进').click();
    await expect(label(page, '跟进内容')).toHaveValue('');
  });

  test('other-department non-sales identity cannot open direct customer routes or fetch sales data', async ({ page, request }) => {
    const owner = await loginAPI(request, 'OWNER');
    const lead = await createLead(request, owner, nameFor('隔离验收'), '保密网名');
    const reads = observeSalesReads(page);
    await page.goto(`${salesPath}/${lead.id}?q=private`);
    await expect(page).toHaveURL(url => url.pathname === '/login' && url.searchParams.get('returnTo') === salesPath && !url.href.includes(lead.id) && !url.href.includes('private'));
    await loginForm(page, 'OTHER');
    await expect(page).toHaveURL(url => url.pathname === '/home');
    await expect(link(page, '销售获客')).toHaveCount(0);
    await page.goto(`${salesPath}/${lead.id}`);
    await expect(page.getByRole('heading', { name: '当前身份无法访问销售获客' })).toBeVisible();
    await expect(page.getByText(lead.customerName, { exact: true })).toHaveCount(0);
    expect(reads).toEqual([]);
    expect((await page.request.get(`${salesApi}/${lead.id}`)).status()).toBe(403);
  });
});

test('@sales 改状态同时移交负责人，原销售失去该客户的访问权', async ({ page, request }) => {
  const owner = await loginAPI(page.request, 'OWNER');
  await loginAPI(request, 'PEER');
  const lead = await createLead(page.request, owner, nameFor('移交客户'), '原网名');
  await page.goto(`${salesPath}/${lead.id}#follow`);
  const editor = page.locator('#customer-editor');
  await editor.locator('[name=responsibleId]').selectOption({ label: '验收销售乙' });
  await editor.locator('[name=source]').fill('线下活动');
  await editor.locator('[name=project]').fill('研究计划');
  await editor.locator('[name=schoolMajor]').fill('本科 / 法学');
  await editor.locator('[name=nickname]').fill('新网名');
  await editor.locator('[name=quotedAmount]').fill('3456.78');
  await editor.locator('[name=date]').fill('2026-12-01');
  await editor.locator('[name=note]').fill('确认移交');
  await button(page, '方案沟通第二轮').click();
  const saved = page.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname === `${salesApi}/${lead.id}`);
  await button(editor, '保存').click();
  expect((await saved).status()).toBe(200);
  await expect(page).toHaveURL(url => url.pathname === salesPath);
  expect((await page.request.get(`${salesApi}/${lead.id}`)).status()).toBe(404);
  expect(await readLead(request, lead.id)).toMatchObject({
    responsibleName: '验收销售乙', source: '线下活动', project: '研究计划', schoolMajor: '本科 / 法学', nickname: '新网名',
    quotedAmount: '3456.78', date: '2026-12-01', note: '确认移交', status: '方案沟通第二轮',
  });
});
