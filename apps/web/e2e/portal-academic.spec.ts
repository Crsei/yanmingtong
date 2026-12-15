import { expect, test } from '@playwright/test';
import { loginPortal, portalEnv, portalPhoto, signedDelivery } from './portal-fixture';

test.describe('@portal 教务履约与监管', () => {
  test('按交付查找、更新期限并从风险名单进入同一交付', async ({ page }) => {
    const { studentId, deliveryId } = await signedDelivery(page, 'paper');
    const path = `/academic/deliveries/${deliveryId}`;
    const delivery = page.locator(`main a[href="${path}"]`);
    const search = page.getByLabel('学生或交付内容');
    await page.goto('/academic/deliveries?progress=ongoing');
    await expect(page.getByLabel('教学进度')).toHaveValue('ongoing');
    await search.fill(studentId);
    await page.getByLabel('负责教师').selectOption('unassigned');
    await expect(page.getByText('没有匹配的交付')).toBeVisible();
    await page.getByLabel('负责教师').selectOption(portalEnv('E2E_TEACHER_BINDING'));
    await page.getByLabel('交付状态').selectOption({ label: 'open' });
    await expect(delivery).toBeVisible();
    expect(page.url()).not.toContain(studentId);
    await page.getByRole('button', { name: '论文', exact: true }).click();
    await expect(page.getByLabel('服务类别')).toHaveValue('paper');
    await page.getByRole('checkbox', { name: /^选择学生 / }).check();
    await page.getByRole('button', { name: '仅看已选' }).click();
    await expect(delivery).toBeVisible();
    await portalPhoto(page, 'delivery-selected');
    await page.locator(`main a[href="${path}#deadline"]`).click();
    await expect(page.getByRole('dialog', { name: '修改交付' })).toContainText('交付内容');
    await expect(page.getByRole('dialog').getByRole('textbox', { name: '交付内容' })).toHaveValue('案例交付 paper');
    await portalPhoto(page, 'delivery-panel');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(search).toHaveValue(studentId);
    await expect(page.getByRole('checkbox', { name: /^选择学生 / })).toBeChecked();
    await page.getByRole('button', { name: '看板', exact: true }).click();
    await expect(page.getByRole('article').locator(`a[href="${path}"]`)).toBeVisible();
    await portalPhoto(page, 'delivery-board');
    await page.getByRole('button', { name: 'DDL 时间轴' }).click();
    await expect(page.getByLabel('时间轴起始日期')).toBeVisible();
    await expect(delivery).toBeVisible();
    await portalPhoto(page, 'delivery-timeline');
    await page.goto('/academic/overview?alert=near');
    await search.fill(deliveryId);
    await expect(delivery).toBeVisible();
    await expect(page.locator(`main a[href="${path}#assign"]`)).toBeVisible();
    await page.locator(`main a[href="${path}#deadline"]`).press('Enter');
    const deadline = page.getByRole('dialog', { name: '调整交付 DDL' });
    await deadline.getByLabel('交付 DDL').fill('2000-01-01');
    await portalPhoto(page, 'academic-deadline');
    const [updated] = await Promise.all([
      page.waitForResponse(r => r.request().method() === 'PATCH' && new URL(r.url()).pathname === `/api/v1${path}`),
      deadline.getByRole('button', { name: '保存交付' }).click(),
    ]);
    expect(updated.status()).toBe(200);
    await page.setViewportSize({ width: 360, height: 760 });
    await page.goto('/academic/overview?alert=near');
    await search.fill(deliveryId);
    await expect(page.getByText('没有匹配的交付')).toBeVisible();
    await page.goto('/academic/overview?alert=overdue');
    await search.fill(deliveryId);
    await expect(delivery).toBeVisible();
    await expect(page.getByText('2000-01-01', { exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.getByRole('link', { name: '查看风险学生' }).click();
    await page.getByLabel('查找风险学生').fill(studentId);
    await page.getByLabel('风险原因').selectOption('follow_up');
    await expect(page.getByText('没有匹配的风险学生')).toBeVisible();
    await page.getByLabel('风险原因').selectOption('overdue');
    await expect(delivery).toBeVisible();
    await page.getByRole('link', { name: '查看催办' }).click();
    await expect(page).toHaveURL(url => url.pathname === path && url.hash === '#reminders');
    await expect(page.getByRole('dialog', { name: /提交催办/ })).toContainText('2000-01-01');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('heading', { name: '交付详情' })).toBeVisible();
  });

  test('交付类别筛选与服务人员名册不混用，窄屏保留调整入口', async ({ page }) => {
    const { deliveryId } = await signedDelivery(page, 'portfolio');
    const contest = await signedDelivery(page, 'competition');
    const path = `/academic/deliveries/${deliveryId}`;
    await page.goto('/academic/deliveries?kind=portfolio');
    await expect(page.getByLabel('服务类别')).toHaveValue('portfolio');
    await expect(page.locator(`main a[href="${path}"]`)).toBeVisible();
    await expect(page.locator(`main a[href="/academic/deliveries/${contest.deliveryId}"]`)).toHaveCount(0);
    await portalPhoto(page, 'delivery-portfolio');
    await page.goto('/academic/deliveries?assignment=missing');
    await page.getByRole('button', { name: '查看服务人员' }).click();
    await page.getByRole('button', { name: '竞赛', exact: true }).click();
    const visible = page.locator(`main a[href="/academic/deliveries/${contest.deliveryId}"]`);
    await expect(visible).toBeVisible();
    await expect(page.locator(`main a[href="${path}"]`)).toHaveCount(0);
    await portalPhoto(page, 'academic-assigned-competition');
    await page.setViewportSize({ width: 375, height: 812 });
    await expect(visible).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.locator(`main a[href="/academic/deliveries/${contest.deliveryId}#deadline"]`).press('Enter');
    const adjust = page.getByRole('dialog', { name: '调整交付 DDL' });
    await expect(adjust).toContainText('案例交付 competition');
    await expect(adjust.getByRole('button', { name: '保存交付' })).toBeDisabled();
    await portalPhoto(page, 'academic-deadline-narrow');
    await page.keyboard.press('Escape');
    await expect(visible).toBeVisible();
  });

  test('本周名单按学生查看跟进，学管改派拒绝教师绑定并保留计划历史', async ({ page }) => {
    const { studentId } = await signedDelivery(page, 'paper');
    const path = `/academic/students/${studentId}`;
    await page.goto('/academic/overview');
    await page.getByRole('button', { name: /^未跟进名单/ }).click();
    await page.getByLabel('查找未跟进名单中的学生').fill(studentId);
    await page.getByRole('button', { name: '查看本周记录' }).click();
    await expect(page.getByText('本周暂无可见的跟进记录。')).toBeVisible();
    await portalPhoto(page, 'academic-weekly');
    await page.locator(`main a[href="${path}#advisor"]`).first().click();
    const binding = page.getByLabel('学管绑定编号', { exact: true });
    const save = page.getByRole('button', { name: '保存学管分配' });
    await expect(save).toBeDisabled();
    await portalPhoto(page, 'academic-change-advisor');
    async function assign(id: string) {
      await binding.fill(id);
      await expect(binding).toHaveValue(id);
      await expect(save).toBeEnabled();
      const [reply] = await Promise.all([
        page.waitForResponse(r => r.request().method() === 'PATCH' && new URL(r.url()).pathname === `/api/v1${path}/plan`),
        save.click(),
      ]);
      return reply.status();
    }
    expect(await assign(portalEnv('E2E_TEACHER_BINDING'))).toBe(404);
    await expect(page.getByRole('main').getByRole('alert')).toBeVisible();
    const advisor = portalEnv('E2E_ADVISOR_BINDING');
    expect(await assign(advisor)).toBe(200);
    await page.getByRole('button', { name: '完成', exact: true }).click();
    await page.reload();
    await expect(page.getByLabel('学管绑定编号', { exact: true })).toHaveValue(advisor);
    await page.getByRole('button', { name: '取消', exact: true }).click();
    await page.getByRole('button', { name: '计划历史' }).click();
    await expect(page.locator('main details summary').first()).toContainText('版本');
    await loginPortal(page, 'otherAcademic');
    const [denied] = await Promise.all([
      page.waitForResponse(r => new URL(r.url()).pathname === `/api/v1${path}/plans`),
      page.goto(`${path}#advisor`),
    ]);
    expect(denied.status()).toBe(404);
    await expect(page.getByRole('main').getByRole('alert').first()).toBeVisible();
    await expect(binding).toHaveCount(0);
    await expect(page.getByRole('main')).not.toContainText(advisor);
  });
});
