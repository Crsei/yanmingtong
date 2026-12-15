import { expect, test } from '@playwright/test';
import type { components } from '@yanmingtong/api-client';
import { loginPortal, portalEnv, portalPDF, portalPhoto } from './portal-fixture';

test('@portal 教务开放一次资料，获准教师能读原件，其他职务及撤权后不能读', async ({page}) => {
  const title = '仅向本次授课教师开放的讲义';
  await loginPortal(page, 'academic'); await page.goto('/academic/library');
  await page.getByRole('button', {name:'新增资料'}).click();
  await page.getByLabel('资料标题').fill(title); await page.getByLabel('资料分类').selectOption('text');
  const pdf = portalPDF('authorized-handout.pdf');
  const [confirmation]=await Promise.all([page.waitForResponse(r=>r.request().method()==='POST' && /^\/api\/v1\/uploads\/[\da-f-]+\/complete$/.test(new URL(r.url()).pathname)),page.getByLabel(/^资料文件/).setInputFiles(pdf)]);
  expect(confirmation.status()).toBe(200); const file: components['schemas']['FileView']=await confirmation.json();
  const [created] = await Promise.all([page.waitForResponse(r=>r.request().method()==='POST' && new URL(r.url()).pathname==='/api/v1/academic/library'),page.getByRole('button',{name:'加入资料库'}).click()]);
  expect(created.status()).toBe(201); const material: components['schemas']['B3Receipt'] = await created.json();
  const access=`/api/v1/files/${file.id}/access`;
  const selectAudience=()=>page.getByRole('article').filter({has:page.getByRole('heading',{name:title,exact:true})});
  const replace=async()=>{
    const card=selectAudience(); await card.getByLabel('我已核对完整名单，确认替换原开放范围').check();
    const [response]=await Promise.all([page.waitForResponse(r=>r.request().method()==='PUT' && new URL(r.url()).pathname===`/api/v1/academic/library/${material.id}/audience`),card.getByRole('button',{name:'替换开放范围'}).click()]);
    expect(response.status()).toBe(200);
  };
  await page.getByRole('status').getByRole('button',{name:'设置开放范围'}).click();
  await selectAudience().getByLabel('教师绑定编号').fill(portalEnv('E2E_TEACHER_BINDING'));
  await selectAudience().getByRole('button',{name:'添加老师'}).click();
  await portalPhoto(page, 'academic-audience');
  await replace();
  await loginPortal(page,'teacher'); await page.goto('/teaching/resources');
  await expect(selectAudience().getByRole('link',{name:'下载资料'})).toBeVisible();
  await portalPhoto(page, 'teacher-library');
  const bytes=await page.request.get(access); expect(bytes.status()).toBe(200); expect((await bytes.body()).equals(pdf.buffer)).toBe(true);
  await loginPortal(page,'advisor'); await page.goto('/advising/resources');
  await expect(page.getByText('暂无已开放资料',{exact:true})).toBeVisible(); expect([403,404]).toContain((await page.request.get(access)).status());
  await loginPortal(page,'academic'); await page.goto('/academic/library');
  await selectAudience().getByRole('button',{name:'设置开放范围'}).click(); await replace();
  await loginPortal(page,'teacher'); await page.goto('/teaching/resources');
  await expect(page.getByText('暂无已开放资料',{exact:true})).toBeVisible(); expect([403,404]).toContain((await page.request.get(access)).status());
});
