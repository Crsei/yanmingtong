import { execFileSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { resolve } from 'node:path';
import { expect, type Page, type APIResponse } from '@playwright/test';
import type { components, Session } from '@yanmingtong/api-client';
import { createLead } from './sales-fixture';

type Schema = components['schemas'];
export type PortalRole = Session['role'] | 'designHead' | 'artsHead' | 'otherAcademic' | 'reviewer' | 'dispatchStudent';
export function portalEnv(key: string) {
  const value = process.env[key];
  if (!value) throw new Error(`Use the isolated portal launcher (missing ${key}).`);
  return value;
}
export async function loginPortal(page: Page, role: PortalRole): Promise<Session> {
  const prefix = `E2E_${role.toUpperCase()}_`;
  // The request client below shares this cookie jar. Unmount the previous
  // identity's live application before replacing its session from outside it.
  if (page.url() !== 'about:blank') await page.goto('about:blank');
  // Switching identities is a real logout. A second credential POST with an
  // existing session cookie is itself an authenticated, CSRF-protected write.
  const current = await page.request.get('/api/v1/me');
  if (current.status() === 200) {
    const previous: Session = await current.json();
    expect((await page.request.delete('/api/v1/sessions/current', {headers: portalHeaders(previous)})).status()).toBe(204);
  } else expect(current.status()).toBe(401);
  const response = await page.request.post('/api/v1/sessions', {
    headers: { Origin: portalEnv('WEB_ORIGIN') }, data: {
      identifier: portalEnv(prefix + 'ID'), password: portalEnv(prefix + 'PASSWORD'),
    } satisfies Schema['LoginInput'],
  });
  expect(response.status()).toBe(200);
  const session: Session = await response.json();
  expect(session.role).toBe(['otherAcademic','designHead','artsHead'].includes(role) ? 'academic' : role === 'reviewer' ? 'finance' : role === 'dispatchStudent' ? 'student' : role);
  // Force a fresh app instance: React state/query caches must belong to this identity.
  await page.goto('/home', { waitUntil: 'domcontentloaded' });
  await expect(page.getByRole('navigation', { name: '工作台导航' })).toBeVisible();
  return session;
}
export function portalHeaders(session: Session) {
  return { Origin: portalEnv('WEB_ORIGIN'), 'X-CSRF-Token': session.csrfToken };
}
export async function portalPhoto(page: Page, name: string) {
  await expect(page.locator('input[type=password]:not([name=proofPassword]), iframe')).toHaveCount(0);
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  await page.screenshot({ path: resolve(portalEnv('SCREENSHOT_DIR'), `portal-${name}.png`), animations: 'disabled', mask: [page.locator('input[name=proofPassword]:not(:placeholder-shown)')] });
}
// A valid one-page PDF containing only a synthetic receipt title. No real names,
// trackers, embedded files, remote resources or private fixtures.
export function portalPDF(name: string) {
  const stream = `BT /F1 12 Tf 30 55 Td (Portal: ${name.replace(/[^\w.-]/g, '_')}) Tj ET\n`;
  const objects = ['<< /Type /Catalog /Pages 2 0 R >>', '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 100] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>', `<< /Length ${stream.length} >>\nstream\n${stream}endstream`];
  let doc = '%PDF-1.4\n';
  const offsets = objects.map((object, index) => {
    const offset = doc.length;
    doc += `${index + 1} 0 obj\n${object}\nendobj\n`;
    return `${String(offset).padStart(10, '0')} 00000 n \n`;
  });
  const xref = doc.length;
  doc += `xref\n0 6\n0000000000 65535 f \n${offsets.join('')}trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
  return { name, mimeType: 'application/pdf' as const, buffer: Buffer.from(doc, 'ascii') };
}
export async function result<K extends keyof Schema>(page: Page, method: string, path: string, status: number, act: () => Promise<unknown>): Promise<Schema[K]> {
  const [response] = await Promise.all([page.waitForResponse(r => r.request().method() === method && new URL(r.url()).pathname === `/api/v1${path}`), act()]);
  expect(response.status(), `${method} ${path}`).toBe(status);
  return response.json();
}

export async function privateUpload(page: Page, label: string, filename: string) {
  // Observe the real browser PUT and verified completion, not a UI-only filename.
  const [put, completed] = await Promise.all([
    page.waitForResponse(r => r.request().method() === 'PUT' && new URL(r.url()).pathname.startsWith('/ymt-private/staging/')),
    page.waitForResponse(r => r.request().method() === 'POST' && /^\/api\/v1\/uploads\/[\da-f-]+\/complete$/.test(new URL(r.url()).pathname)),
    page.getByLabel(label, { exact: true }).setInputFiles(portalPDF(filename)),
  ]);
  expect(new URL(put.url()).origin).toBe(portalEnv('WEB_ORIGIN'));
  const sent = await put.request().allHeaders();
  expect(['authorization', 'cookie', 'x-csrf-token'].some(k => k in sent)).toBe(false);
  expect(put.status()).toBe(200);
  expect(completed.status()).toBe(200);
  const file: Schema['FileView'] = await completed.json();
  expect(file.filename).toBe(filename);
  return file;
}

export function bindPortalStudent(studentId: string, binding = portalEnv('E2E_STUDENT_BINDING')) {
  // Operator identity verification, unavailable to the portal UI by design.
  // Values are psql variables quoted by psql, not executable SQL/shell args.
  execFileSync('docker', ['exec', '-i', portalEnv('E2E_PORTAL_PG'), 'psql', '-Xq', '-v', 'ON_ERROR_STOP=1', '-U', 'postgres',
    '-v', `student=${studentId}`, '-v', `binding=${binding}`], {
    input: "CALL stu_bind_account(:'student',:'binding',NULL,'isolated portal identity proof');\n", stdio: ['pipe', 'pipe', 'pipe'],
  });
}
export function grantAdmission(studentId: string, binding: string, action: 'archive' | 'correct') {
  execFileSync('docker', ['exec', '-i', portalEnv('E2E_PORTAL_PG'), 'psql', '-Xq', '-v', 'ON_ERROR_STOP=1', '-U', 'postgres',
    '-v', `student=${studentId}`, '-v', `binding=${binding}`, '-v', `action=${action}`], {
    input: "CALL stu_authorize_admission(:'student',:'binding',:'action','isolated portal admission approval',now(),now()+interval '1 hour');\n",
    stdio: ['pipe','pipe','pipe'],
  });
}
async function body<K extends keyof Schema>(response: APIResponse, status: number): Promise<Schema[K]> {
  expect(response.status()).toBe(status);
  return response.json();
}
// Independent case fixtures use the same private object store and actual signed
// contract/assignment commands. The main acceptance journey signs via the UI.
export async function signedDelivery(page: Page, kind: 'competition' | 'patent' | 'paper' | 'portfolio') {
  const sales = await loginPortal(page, 'sales');
  const headers = portalHeaders(sales);
  const lead = await createLead(page.request, headers, `教学案例-${randomUUID().slice(0, 8)}`, '隔离案例');
  const base = `/api/v1/sales/leads/${lead.id}`;
  const now = new Date();
  const day = now.toISOString().slice(0, 10);
  const deadline = new Date(now.valueOf() + 86400000).toISOString().slice(0, 10);
  const plan = await body<'PlanView'>(await page.request.put(`${base}/plan`, { headers, data: {
    expectedVersion: lead.version, serviceProfile: { majorId: portalEnv('E2E_MAJOR_ID'), serviceStatus: 'active' },
    deliveryItems: [{ content: `案例交付 ${kind}`, target: '提交验收材料', status: 'open', deadline }],
  } satisfies Schema['PlanInput'] }), 200);
  const pdf = portalPDF('case-original.pdf');
  const ticket = await body<'UploadTicket'>(await page.request.post('/api/v1/uploads', {
    headers: { ...headers, 'Idempotency-Key': randomUUID() }, data: { departmentId: sales.departmentId, leadId: lead.id,
      purpose: 'contract_original', filename: pdf.name, contentType: pdf.mimeType, size: pdf.buffer.length,
      sha256: createHash('sha256').update(pdf.buffer).digest('hex') } satisfies Schema['UploadInput'],
  }), 201);
  const target = new URL(ticket.url);
  expect(target.origin).toBe(portalEnv('WEB_ORIGIN'));
  expect(target.pathname.startsWith('/ymt-private/staging/')).toBe(true);
  const upload = await fetch(ticket.url, { method: 'PUT', headers: ticket.headers, redirect: 'error', body: pdf.buffer });
  expect(upload.status).toBe(200);
  expect((await page.request.post(`/api/v1/uploads/${ticket.id}/complete`, { headers })).status()).toBe(200);
  const signed = await body<'SignResult'>(await page.request.post(`${base}/sign`, { headers: { ...headers, 'Idempotency-Key': randomUUID() },
    data: { studentChoice: 'new', expectedVersion: plan.version, matchReason: '独立案例学生身份已核对', signedOn: day,
      currency: 'CNY', amount: '128.75', originalFileId: ticket.id } satisfies Schema['SignInput'],
  }), 201);
  const academic = await loginPortal(page, 'academic');
  const auth = portalHeaders(academic);
  const [delivery] = plan.deliveryItems;
  if (!delivery) throw new Error('Signed plan did not return its delivery.');
  const deliveryId = delivery.id;
  const task = `/api/v1/academic/deliveries/${deliveryId}`;
  const first = await body<'B2Delivery'>(await page.request.get(task), 200);
  const typed = await body<'B2Delivery'>(await page.request.patch(task, { headers: auth, data: { expectedVersion: first.version, kind } }), 200);
  expect((await page.request.put(`${task}/assignments`, { headers: auth, data: { expectedVersion: typed.version,
    teacherBindingId: portalEnv('E2E_TEACHER_BINDING') } })).status()).toBe(200);
  return { deliveryId, studentId: signed.studentId };
}

// Only the UI signing journey needs routing. Restore the isolated fixture's
// department before running any legacy signing scenarios in the same suite.
export async function configureJourneyHeads(page:Page) {
  const sql=(input:string)=>execFileSync('docker',['exec','-i',portalEnv('E2E_PORTAL_PG'),'psql','-XqAt','-v','ON_ERROR_STOP=1','-U','postgres'],{input,encoding:'utf8'}).trim();
  const major=portalEnv('E2E_MAJOR_ID');
  const original=sql(`SELECT quote_literal(name) FROM majors WHERE id='${major}'`);
  const reset=()=>{sql(`DELETE FROM edu_major_heads WHERE department_id=(SELECT id FROM departments WHERE code='E2EA');UPDATE majors SET name=${original} WHERE id='${major}';`);};
  const director=await loginPortal(page,'director');
  const [unit]=await (await page.request.get('/api/v1/system/admin/units')).json();
  const head=(name:string)=>unit.academics.find((b:{name:string})=>b.name===name).id;
  const heads={设计:head('设计验收教务'),理工:head('验收教务'),文科:head('文科验收教务')};
  sql(`UPDATE majors SET name='理工' WHERE id='${major}'`);
  try{
    const res=await page.request.post('/api/v1/system/admin/academicHeads',{headers:portalHeaders(director),data:{data:{department:'E2EA',heads,previous:unit.heads}}});
    expect(res.status()).toBe(204);
    return reset;
  }catch(e){reset();throw e;}
}
