import { expect, test, type Page } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalPhoto, privateUpload, result, signedDelivery } from './portal-fixture';

type Schema = components['schemas'];
type Claim = Schema['B4Claim'];
const descriptions = {
  fixed: '教务组固定劳务工资', extra: '招生宣讲现场支持', frontend: '销售签单佣金',
  expense: '教学资料印制', project: '论文专项指导', labor: '讲座答疑',
};
type Kind = keyof typeof descriptions;
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });

async function submit(page: Page, kind: Kind, source: Schema['B4Source']) {
  let draft: Claim;
  if (kind === 'expense') {
    await page.goto('/finance/expenses');
    await button(page, '增加账本记录').click();
    const dialog = page.getByRole('dialog');
    await dialog.getByLabel('选择预算').selectOption(source.id);
    await dialog.getByLabel('实际支出金额').fill('60');
    await dialog.getByLabel('支出说明').fill(descriptions[kind]);
    await privateUpload(page, '支出凭证', 'printing.pdf');
    await portalPhoto(page, 'expense-entry');
    draft = await result<'B4Claim'>(page, 'POST', '/finance/expenses', 201, () => button(page, '建立支出草稿').click());
    await dialog.getByRole('link', { name: '打开费用申请' }).click();
  } else {
    await page.goto('/finance/lessons');
    const row = page.getByRole('article').filter({ hasText: source.id });
    await row.getByRole('button', { name: '填写申报' }).click();
    await row.getByLabel('工作内容').fill(descriptions[kind]);
    await privateUpload(page, '申报凭证', `${kind}-claim.pdf`);
    draft = await result<'B4Claim'>(page, 'POST', '/finance/claims', 201, () => button(page, '生成申报草稿').click());
    await page.getByRole('status').getByRole('link', { name: '查看申报详情' }).click();
  }
  expect(draft).toMatchObject({ kind, sourceId: source.id, payeeId: source.payeeId });
  const claim = await result<'B4Claim'>(page, 'POST', `/finance/claims/${draft.id}/submit`, 200, () => button(page, '提交财务审核').click());
  expect(claim).toMatchObject({ state: 'pending', canReview: false });
  return claim;
}

async function settle(page: Page, label: string, claim: Claim, others: Claim[] = []) {
  await page.goto('/finance/settlements');
  await button(page, label).click();
  await page.getByLabel('结算对象').selectOption(`${claim.payeeId}:${claim.currency}:${claim.direction}`);
  await page.getByLabel('结算月份').fill(claim.occurredOn.slice(0, 7));
  await expect(page.getByRole('row').filter({ hasText: claim.description })).toBeVisible();
  await portalPhoto(page, `book-${claim.kind}`);
  const statement = await result<'B4Settlement'>(page, 'POST', '/finance/settlements', 201, () => button(page, '生成月结单').click());
  const items = [claim, ...others];
  expect(statement.lines.map(c => c.id).sort()).toEqual(items.map(c => c.id).sort());
  await page.locator(`a[href="/finance/settlements/${statement.id}?payment=1"]`).click();
  const payment = page.getByRole('dialog', { name: /确认结算/ });
  for (const item of items) {
    await expect(payment).toContainText(item.description);
    await expect(payment.locator(`a[href="/api/v1/files/${item.evidenceId}/access"]`)).toBeVisible();
  }
  await payment.getByLabel('原始业务流水号').fill(`browser-${statement.id.slice(0, 8)}`);
  await payment.getByLabel('实际付款日期').fill(claim.occurredOn);
  await payment.getByLabel('实付金额').fill(statement.total);
  await privateUpload(page, '实付凭证', `${claim.kind}-payment.pdf`);
  await portalPhoto(page, `payment-${claim.kind}`);
  if (claim.kind === 'fixed') {
    await page.setViewportSize({ width: 375, height: 812 });
    expect(await payment.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
    await portalPhoto(page, 'payment-fixed-narrow');
    await page.setViewportSize({ width: 1440, height: 900 });
  }
  const receipt = await result<'B4Payment'>(page, 'POST', `/finance/settlements/${statement.id}/payments`, 201, () => button(page, '登记实付').click());
  expect(receipt.settlementId).toBe(statement.id);
  await page.reload();
  await expect(page.getByText(receipt.id, { exact: false }).first()).toBeVisible();
  await expect(button(page, '登记实付')).toHaveCount(0);
}

test('@portal 独立复核后按收款对象跨费用归集，核对凭证与个人账本可见范围', async ({ page }) => {
  test.setTimeout(150_000);
  page.setDefaultTimeout(12_000);
  const { studentId } = await signedDelivery(page, 'paper');
  await loginPortal(page, 'finance');
  const res = await page.request.get('/api/v1/finance/claim-sources?limit=100');
  expect(res.status()).toBe(200);
  const sources: Schema['B4Sources'] = await res.json();
  const claims = new Map<Kind, Claim>();
  for (const kind of Object.keys(descriptions) as Kind[]) {
    const source = sources.items.find(s => s.kind === kind && (kind === 'frontend' ? s.studentId === studentId : s.description === descriptions[kind]));
    expect(source, kind).toBeDefined();
    claims.set(kind, await submit(page, kind, source!));
  }
  await loginPortal(page, 'reviewer');
  for (const c of claims.values()) {
    await page.goto(`/finance/reviews/${c.id}`);
    await page.getByLabel('核验金额').fill(c.amount);
    await privateUpload(page, '独立核验凭证', `${c.kind}-review.pdf`);
    const verified = await result<'B4Claim'>(page, 'POST', `/finance/claims/${c.id}/reviews`, 200, () => button(page, '核验通过').click());
    expect(verified.state).toBe('verified');
  }
  await settle(page, '固定劳务人员', claims.get('fixed')!, [claims.get('extra')!]);
  await settle(page, '前端费用', claims.get('frontend')!);
  await settle(page, '其他支出', claims.get('expense')!);
  await settle(page, '全部费用', claims.get('project')!, [claims.get('labor')!]);
  await page.goto('/finance/expenses');
  const expense = page.getByRole('row').filter({ hasText: descriptions.expense });
  await expect(expense).toContainText('部门公共支出');
  await expect(expense.getByRole('link', { name: '结算明细' })).toBeVisible();
  await portalPhoto(page, 'finance-expenses-settled');
  await page.goto('/finance/ledgers');
  await expect(page.getByRole('row').filter({ hasText: descriptions.fixed })).toContainText('已结算');
  await expect(page.getByRole('row').filter({ hasText: descriptions.expense })).toContainText('部门公共支出');
  await portalPhoto(page, 'finance-department-ledger');
  await page.goto('/management/personnel');
  await button(page, '固定劳务人员').click();
  await button(page, '点击查看信息').click();
  const staff = page.getByRole('dialog', { name: /固定劳务$/ });
  await expect(staff).toContainText(descriptions.fixed);
  await expect(staff.locator(`a[href="/api/v1/files/${claims.get('fixed')!.evidenceId}/access"]`)).toBeVisible();
  await portalPhoto(page, 'finance-fixed-details');
  await loginPortal(page, 'teacher');
  await page.goto('/teaching/settlements');
  const main = page.getByRole('main');
  await expect(main).toContainText(descriptions.project);
  await expect(main).toContainText(descriptions.labor);
  await expect(main).not.toContainText(descriptions.fixed);
  await expect(main).not.toContainText(descriptions.expense);
  await main.getByRole('heading', { name: /不按课时结算/ }).evaluate(el => el.scrollIntoView({ block: 'center' }));
  await portalPhoto(page, 'teacher-statement-project');
  await main.getByRole('heading', { name: /其他劳务任务/ }).evaluate(el => el.scrollIntoView({ block: 'start' }));
  await portalPhoto(page, 'teacher-payment-history');
});
