import { expect, type Page } from '@playwright/test';
import { portalPhoto } from './portal-fixture';

export async function verifyFeeSettings(page: Page) {
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const dialog = page.getByRole('dialog');
  const field = (name: string) => dialog.getByLabel(name, { exact: true });
  const select = (name: string) => dialog.getByRole('combobox', { name, exact: true });
  const submit = async (action: 'policy' | 'commission') => {
    const [response] = await Promise.all([
      page.waitForResponse(r => r.request().method() === 'POST' && r.url().endsWith('/admin/' + action)),
      dialog.getByRole('button', {name: '确认提交'}).click(),
    ]);
    expect(response.status(), response.ok() ? action : await response.text()).toBe(204);
    await expect(dialog).toHaveCount(0);
    await expect(button('批量设置课时费')).toBeVisible();
  };
  await button('发布签约计费').click();
  await expect(select('费用类别')).toHaveValue('sales');
  await expect(select('受益人')).toHaveValue('seller');
  await expect(select('计算基数')).toHaveValue('contract_amount');
  await expect(field('比例')).toHaveValue('0.025');
  await field('比例').fill('0.03');
  await select('来源类型').selectOption('blogger');
  await expect(select('费用类别')).toHaveCount(2);
  await expect(select('计算基数').last()).toHaveValue('referral_unit_price');
  await expect(field('比例').last()).toHaveValue('1');
  await portalPhoto(page,'fee-referral');
  await select('来源类型').selectOption('sales');
  await expect(field('比例')).toHaveValue('0.03');
  await submit('commission');
  const sales = page.locator('.admin-unit summary').filter({hasText:'销售自建 · 1 条计费明细'});
  await sales.click();
  await button('修改签约计费').click();
  await expect(field('比例')).toHaveValue('0.03');
  await select('计费方式').selectOption('waive');
  await expect(field('比例')).toBeHidden();
  await portalPhoto(page,'fee-waiver');
  await submit('commission');
  await expect(page.locator('.admin-unit summary').filter({hasText:'销售自建 · 不计提成'})).toBeVisible();
  const signingFee = page.locator('.admin-unit summary').filter({hasText:'签约费用 / 销售'});
  await expect(signingFee).toHaveCount(1);
  await signingFee.click();
  await button('修改费用标准').click();
  await expect(select('业务类别')).toHaveValue('销售');
  await expect(select('允许跨月')).toHaveValue('是');
  await select('允许部分付款').selectOption('否');
  await submit('policy');
  await signingFee.filter({hasNotText:'已替换'}).click();
  await button('修改费用标准').click();
  await expect(select('允许部分付款')).toHaveValue('否');
  await dialog.getByRole('button',{name:'取消'}).click();

  await button('批量设置课时费').click();
  await expect(select('允许部分付款')).toHaveValue('是');
  await expect(select('允许跨月')).toHaveValue('是');
  await select('课时方向').selectOption('design');
  await field('选择 · 设计 · 作品集').check();
  await field('选择 · 设计 · 论文').check();
  await field('统一单价').fill('180');
  await button('应用到已选').click();
  await expect(field('每课时单价 · 设计 · 论文')).toHaveValue('180');
  await field('每课时单价 · 设计 · 作品集').fill('165');
  await field('审批依据').fill('教学部门核价批复 01');
  await portalPhoto(page,'lesson-batch');
  await submit('policy');
  const rules = page.locator('.admin-unit summary');
  await expect(rules.filter({hasText:'课时费 / 设计 / 论文'})).toHaveCount(1);
  await rules.filter({hasText:'课时费 / 设计 / 作品集'}).click();
  await button('修改费用标准').click();
  await expect(field('每课时单价')).toHaveValue('165');
  await field('每课时单价').fill('185');
  await field('审批依据').fill('教学部门核价批复 02');
  await submit('policy');
  await expect(rules.filter({hasText:'课时费 / 设计 / 作品集'})).toHaveCount(2);
  await rules.filter({hasText:'课时费 / 设计 / 作品集'}).filter({hasNotText:'已替换'}).click();
  await expect(page.getByText('185', {exact:true})).toBeVisible();
}
