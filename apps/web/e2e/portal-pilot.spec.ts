import { randomUUID } from 'node:crypto';
import { open } from 'node:fs/promises';
import { resolve } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { loginPortal, portalEnv, portalHeaders, portalPhoto, signedDelivery } from './portal-fixture';

async function secret(page: Page, label: string, value: string) {
  const field = page.getByLabel(label, { exact: true });
  await expect(field).toHaveAttribute('type', 'password');
  await field.focus();
  await page.keyboard.insertText(value);
}

test('@portal 新员工直接访问业务地址也要先换密，确认失配不能提交', async ({ page }) => {
  const identifier = portalEnv('E2E_PILOT_ID');
  const initial = portalEnv('E2E_PILOT_PASSWORD');
  const personal = randomUUID();
  const signIn = async (password: string) => {
    await page.getByRole('textbox', { name: '账号', exact: true }).fill(identifier);
    await secret(page, '密码', password);
    await page.getByRole('button', { name: '登录', exact: true }).click();
  };
  await page.goto('/login');
  await signIn(initial);
  await expect(page.getByRole('heading', { name: '请先修改密码' })).toBeVisible();
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto('/sales/leads');
  await expect(page).toHaveURL(url => url.pathname === '/password');
  await expect(page.getByRole('navigation')).toHaveCount(0);
  await expect(page.locator('input[type=password]')).toHaveCount(3);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: resolve(portalEnv('SCREENSHOT_DIR'), 'portal-password-gate.png') });
  await secret(page, '当前密码', initial);
  await secret(page, '新密码', personal);
  await secret(page, '确认新密码', 'mismatch');
  const submit = page.getByRole('button', { name: '确认修改并重新登录' });
  await submit.click();
  await expect(page.getByRole('alert')).toContainText('不一致');
  await page.getByLabel('确认新密码', { exact: true }).fill('');
  await secret(page, '确认新密码', personal);
  await submit.click();
  await expect(page).toHaveURL(url => url.pathname === '/login');
  expect((await page.request.get('/api/v1/me')).status()).toBe(401);
  await signIn(personal);
  await page.getByRole('link', { name: '修改密码' }).click();
  await expect(page.getByRole('heading', { name: '修改密码', exact: true })).toBeVisible();
  await page.getByRole('link', { name: '取消，返回工作台' }).click();
  await expect(page.getByRole('navigation', { name: '工作台导航' })).toBeVisible();
});

test('@portal 教务跨筛选批量派师、窄屏改期，财务下载五类工作簿', async ({page}) => {
  const delivery = [await signedDelivery(page, 'paper'), await signedDelivery(page, 'portfolio')];
  const session = await loginPortal(page, 'academic');
  const api = (id: string) => `/api/v1/academic/deliveries/${id}`;
  for (const {deliveryId} of delivery) {
    const {version} = await (await page.request.get(api(deliveryId))).json();
    const unassign = await page.request.put(api(deliveryId) + '/assignments', {headers:portalHeaders(session),data:{expectedVersion:version}});
    expect(unassign.status()).toBe(200);
  }
  const pick = async () => {
    await page.goto('/academic/deliveries');
    for (const {deliveryId} of delivery) {
      await page.getByLabel('学生或交付内容').fill(deliveryId);
      await page.getByRole('checkbox', {name:/^选择交付 /}).check();
    }
    await expect(page.getByText('含筛选外 1 项')).toBeVisible();
    await page.getByRole('button', {name:'仅看已选'}).click();
    await expect(page.getByRole('checkbox', {name:/^选择交付 /, checked:true})).toHaveCount(2);
  };
  const dialog = page.getByRole('dialog');
  const confirm = async (reason: string, title: string) => {
    await dialog.getByLabel('调整原因').fill(reason);
    await dialog.getByRole('button', {name:'下一步：核对变更'}).click();
    await expect(dialog).toContainText(reason);
    await dialog.getByRole('button', {name:title,exact:true}).click();
    await expect(dialog).toContainText('已更新 2 项交付');
    await dialog.getByRole('button', {name:'完成',exact:true}).click();
  };
  await pick();
  await page.getByRole('button',{name:'批量派师'}).click();
  await dialog.getByLabel('新教师').selectOption(portalEnv('E2E_TEACHER_BINDING'));
  await portalPhoto(page,'bulk-assign');
  await confirm('核对论文与作品集资格','确认派师');
  await page.setViewportSize({width:360,height:740});
  await pick();
  await page.getByRole('button',{name:'批量设 DDL'}).click();
  await dialog.getByLabel('新 DDL').fill('2035-09-10');
  expect(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true);
  await portalPhoto(page,'bulk-deadline-narrow');
  await confirm('统一交稿日','确认调整 DDL');
  for (const {deliveryId} of delivery) {
    expect(await (await page.request.get(api(deliveryId))).json()).toMatchObject({deadline:'2035-09-10',teacherBindingId:portalEnv('E2E_TEACHER_BINDING')});
  }
  await loginPortal(page,'finance');
  await page.getByRole('button',{name:'导出 Excel'}).click();
  for (const kind of ['学生名单','合同','收款','课时','财务报表']) {
    await dialog.getByLabel('导出内容').selectOption({label:kind});
    if (kind==='合同') await portalPhoto(page,'export-narrow');
    const [file,response]=await Promise.all([
      page.waitForEvent('download'),
      page.waitForResponse(r=>new URL(r.url()).pathname==='/api/v1/exports/workbook'),
      dialog.getByRole('button',{name:'下载 Excel 工作簿'}).click(),
    ]);
    expect(response.status()).toBe(200);
    expect(file.suggestedFilename()).toContain(`研明通-${kind}-`);
    expect(await file.failure()).toBeNull();
    // Blob responses can have no CDP body. Verify the bytes the user actually downloaded.
    const saved = await open(await file.path(), 'r');
    try {
      const { buffer } = await saved.read(Buffer.alloc(4));
      expect(buffer.toString('hex')).toBe('504b0304');
    } finally {
      await saved.close();
    }
  }
});
