import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { expect, test, type Page } from '@playwright/test';
import { loginPortal, portalEnv, portalPDF, portalPhoto } from './portal-fixture';

async function upload(page:Page,label:string,name:string) {
  const [put,complete]=await Promise.all([
    page.waitForResponse(r=>r.request().method()==='PUT' && new URL(r.url()).pathname.startsWith('/ymt-private/staging/')),
    page.waitForResponse(r=>r.request().method()==='POST' && /^\/api\/v1\/uploads\/[\da-f-]+\/complete$/.test(new URL(r.url()).pathname)),
    page.getByLabel(label,{exact:true}).setInputFiles(portalPDF(name)),
  ]);
  expect(put.status()).toBe(200); expect(complete.status()).toBe(200);
  await expect(page.getByText(`已确认：${name}`)).toBeVisible();
}

test('@portal 负责人支出刷新恢复及驳回后补件',async({page})=>{
  test.setTimeout(120_000);
  const director=await loginPortal(page,'director');
  const key=randomUUID();
  // An operator publishes a unique approved budget in this launcher's disposable DB.
  const budget=execFileSync('docker',['exec','-i',portalEnv('E2E_PORTAL_PG'),'psql','-XqAt','-v','ON_ERROR_STOP=1','-U','postgres','-v',`dept=${director.departmentId}`,'-v',`payee=${director.userId}`,'-v',`key=${key}`],{input:`
INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,currency,digits,rounding,allow_partial,allow_cross_month)
VALUES (:'dept','expense',:'key','engineering','browser','isolated browser approval','2022-01-01','2035-01-01','CNY',2,'half_up',false,false);
INSERT INTO fin_payees(department_id,user_id,kind,approval_ref) VALUES (:'dept',:'payee','vendor','isolated browser approval') ON CONFLICT DO NOTHING;
WITH book AS (INSERT INTO fin_books(department_id,name) VALUES (:'dept',:'key') RETURNING id)
INSERT INTO fin_budgets(department_id,kind,category,payee_id,book_id,direction,occurred_on,currency,ceiling,external_key,approval_ref,detail)
SELECT :'dept','expense',:'key',:'payee',id,'out','2022-06-19','CNY',20,:'key','isolated browser approval','browser expense' FROM book RETURNING id;
`,encoding:'utf8'}).trim();
  await page.goto('/finance/expenses');
  await upload(page,'支出凭证','expense-original.pdf');
  await page.getByLabel('批准预算 ID').fill(budget);
  await page.getByLabel('实际支出金额').fill('19');
  await page.getByLabel('支出说明').fill('原始申请说明');
  const [created]=await Promise.all([page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/api/v1/finance/expenses'),page.getByRole('button',{name:'建立支出草稿'}).click()]);
  expect(created.status()).toBe(201); const claim=await created.json();
  await page.reload();
  let item=page.getByRole('region',{name:`支出申请 ${claim.id}`});
  await expect(item).toContainText('草稿');
  const [submitted]=await Promise.all([page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===`/api/v1/finance/claims/${claim.id}/submit`),item.getByRole('button',{name:'提交财务审核'}).click()]);
  expect(submitted.status()).toBe(200); await expect(item).toContainText('待审核');
  await loginPortal(page,'finance'); await page.goto(`/finance/reviews/${claim.id}`);
  await page.getByLabel('驳回原因').fill('请补充清晰凭证');
  const [rejected]=await Promise.all([page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===`/api/v1/finance/claims/${claim.id}/reviews`),page.getByRole('button',{name:'驳回申报'}).click()]);
  expect(rejected.status()).toBe(200);
  await loginPortal(page,'director'); await page.goto('/finance/expenses');
  item=page.getByRole('region',{name:`支出申请 ${claim.id}`});
  await expect(item).toContainText('请补充清晰凭证');
  await portalPhoto(page,'director-returned-expense');
  await upload(page,'补充支出凭证','expense-corrected.pdf');
  await item.getByLabel('补充说明').fill('已补充清晰凭证');
  const [resent]=await Promise.all([page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===`/api/v1/finance/claims/${claim.id}/resubmit`),item.getByRole('button',{name:'补件并重新送审'}).click()]);
  expect(resent.status()).toBe(200); expect(await resent.json()).toMatchObject({id:claim.id,state:'pending',revision:2});
  await expect(item).toContainText('待审核');
});
