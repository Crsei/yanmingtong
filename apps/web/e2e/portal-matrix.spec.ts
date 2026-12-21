import { expect, test, type Page } from '@playwright/test';
import type { Session } from '@yanmingtong/api-client';
import { loginPortal, portalPhoto, signedDelivery } from './portal-fixture';

type Role = Session['role'];
type Visit = [path: string, api: string, action?: [kind: 'button' | 'link', name: string]];
// Independent expectations: neither an absent menu item nor a role filter in the UI proves API authorization.
const matrix: Record<Role, { entries: Visit[]; denied: [path: string, api: string] }> = {
  sales: {
    entries: [['/sales/leads','/sales/leads'], ['/sales/contracts','/sales/leads'], ['/sales/commissions','/sales/commissions',['button','查询费用']], ['/students','/sales/leads']],
    denied: ['/blogger/promotions','/blogger/promotions'],
  },
  blogger: {
    entries: [['/blogger/promotions','/blogger/promotions',['button','登记宣发']], ['/blogger/leads','/blogger/leads']],
    denied: ['/sales/commissions','/sales/commissions'],
  },
  academic: {
    entries: [
      ['/academic/students','/academic/intakes'], ['/academic/deliveries','/academic/overview'],
      ['/academic/overview','/academic/overview'], ['/academic/risks','/academic/supervision'],
      ['/academic/library','/teaching/library',['button','新增资料']], ['/tickets','/academic/intakes'],
      ['/competitions','/academic/overview'], ['/patents','/academic/overview'], ['/students','/academic/intakes'],
    ],
    denied: ['/finance/contract-intakes','/finance/contract-intakes'],
  },
  advisor: {
    entries: [
      ['/advising/students','/advising/students',['link','发送学生通知']], ['/advising/resources','/teaching/library'],
      ['/advising/messages','/advising/students'], ['/tickets','/advising/students'], ['/students','/advising/students'],
    ],
    denied: ['/teaching/tasks','/teaching/me/overview'],
  },
  teacher: {
    entries: [
      ['/teaching/tasks','/teaching/me/overview',['link','按任务登记课程']], ['/teaching/lessons','/teaching/me/overview'],
      ['/teaching/resources','/teaching/library'], ['/teaching/settlements','/teaching/me/claim-sources'],
      ['/competitions','/teaching/me/overview'], ['/patents','/teaching/me/overview'], ['/tickets','/teaching/me/overview'],
    ],
    denied: ['/advising/students','/advising/students'],
  },
  finance: {
    entries: [
      ['/finance/lessons','/finance/claim-sources'], ['/finance/categories','/finance/claim-sources'],
      ['/finance/reviews','/finance/claims'], ['/finance/settlements','/finance/claims'],
      ['/finance/contract-intakes','/finance/contract-intakes'], ['/finance/receipts','/finance/contract-intakes'],
      ['/finance/ledgers','/finance/ledgers/departments/{departmentId}',['button','查询账本']],
      ['/finance/expenses','/finance/claim-sources'], ['/finance/patent-fees','/finance/claim-sources'],
      ['/management/operations','/management/performance'], ['/management/quality','/management/service-quality'],
      ['/management/personnel','/management/personnel'], ['/students','/finance/contract-intakes'],
    ],
    denied: ['/academic/students','/academic/intakes'],
  },
  director: {
    entries: [
      ['/management/operations','/management/performance',['button','应用筛选']], ['/management/quality','/management/service-quality'],
      ['/management/personnel','/management/personnel'], ['/finance/expenses','/finance/expenses/mine'], ['/students','/students'], ['/tickets','/tickets'],
    ],
    denied: ['/finance/reviews','/finance/claims'],
  },
  student: {
    entries: [
      ['/student','/student/me/dashboard'], ['/student/me','/student/me/dashboard'], ['/student/tasks','/student/me/dashboard'],
      ['/student/materials','/student/me/dashboard'], ['/student/feed','/student/me/dashboard'], ['/student/resources','/teaching/library'],
      ['/student/admissions','/opportunities',['button','筛选资讯']], ['/student/applications','/student/me/admissions'],
    ],
    denied: ['/content/reviews','/editorial/candidates'],
  },
  editor: {
    entries: [['/content/reviews','/editorial/candidates',['button','刷新候选']]],
    denied: ['/guest/entitlements','/guest/entitlements'],
  },
  guest: {
    entries: [['/guest/offers','/guest/offers',['button','刷新商品']], ['/guest/orders','/guest/orders',['button','刷新订单']], ['/guest/entitlements','/guest/entitlements']],
    denied: ['/student/tasks','/student/me/dashboard'],
  },
};

async function loadedPage(page: Page) {
  const main = page.getByRole('main');
  await expect(main.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(main.getByRole('status').filter({ hasText: /正在/ })).toHaveCount(0);
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  const widths = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth] as const);
  expect(widths[0], new URL(page.url()).pathname).toBeLessThanOrEqual(widths[1]);
  return main;
}

for (const role of Object.keys(matrix) as Role[]) test(`@portal ${role} 的桌面与窄屏业务入口、操作和跨职务拒绝`, async ({ page }) => {
  const crashes: string[] = [];
  page.on('pageerror', error => crashes.push(error.message));
  const rail = page.getByRole('navigation', { name: '工作台导航' });
  const { entries, denied: [blockedPage, blockedAPI] } = matrix[role];
  const [session, summary] = await Promise.all([
    loginPortal(page, role),
    page.waitForResponse(r => r.request().method() === 'GET' && /^\/api\/v1\/(?!me(?:\/|$))/.test(new URL(r.url()).pathname)),
  ]);
  // A standalone matrix run has a student account but no verified student link. The full journey binds it.
  const unbound = role === 'student' && new URL(summary.url()).pathname === '/api/v1/student/me/dashboard' && summary.status() === 404;
  expect(summary.status()).toBe(unbound ? 404 : 200);

  for (const [size, width, height] of [['desktop',1440,900], ['narrow',375,800]] as const) {
    await page.setViewportSize({ width, height });
    if (size === 'narrow') await rail.locator('a[href="/home"]').click();
    await expect(page).toHaveURL(url => url.pathname === '/home');
    const home = await loadedPage(page);
    if (unbound) await expect(home.getByRole('alert').first()).toBeVisible();
    else await expect(home.getByRole('alert')).toHaveCount(0);
    await expect(rail.locator(`a[href="${blockedPage}"]`)).toHaveCount(0);
    await portalPhoto(page, `home-${role}-${size}`);

    for (const [path, projection, action] of entries) {
      await test.step(`${size} ${path}`, async () => {
        const api = '/api/v1' + projection.replace('{departmentId}', session.departmentId);
        const entry = rail.locator(`a[href="${path}"]`);
        if (await entry.isHidden()) await rail.getByLabel(/^更多工作台入口/).click();
        const [read] = await Promise.all([
          page.waitForResponse(r => new URL(r.url()).pathname === api && r.request().method() === 'GET'),
          entry.click().then(() => expect(page).toHaveURL(url => url.pathname === path)),
        ]);
        const restricted = unbound && projection !== '/teaching/library';
        expect(read.status(), `${role}: ${api}`).toBe(restricted ? 404 : 200);
        const main = await loadedPage(page);
        if (restricted) await expect(main.getByRole('alert').first()).toBeVisible();
        if (!restricted && ['/sales/contracts', '/student/admissions', '/student/feed', '/academic/deliveries', '/advising/messages', '/finance/lessons'].includes(path)) {
          await portalPhoto(page, `${path.slice(1).replaceAll('/', '-')}-${size}`);
        } else if (!restricted && size === 'desktop') {
          await portalPhoto(page, `${role}-${path.slice(1).replaceAll('/', '-')}`);
        }
        if (action) {
          const control = main.getByRole(action[0], { name: action[1], exact: true });
          // Include scrolling, occlusion and real pointer hit testing, without submitting the form.
          await control.click({ trial: true });
          await expect(control).toBeInViewport();
        }
      });
    }
  }

  if (['teacher', 'advisor', 'director', 'finance', 'academic'].includes(role)) {
    await page.setViewportSize({ width: 1440, height: 900 });
    await rail.locator('a[href="/inbox"]').click();
    await expect(page.getByRole('heading', { name: '重要消息通知' })).toBeVisible();
    if (role === 'teacher' || role === 'advisor') await expect(page.getByLabel('协同工单列表')).toBeVisible();
    await loadedPage(page);
    await portalPhoto(page, `inbox-${role}`);
  }

  const requests: string[] = [];
  page.on('request', r => requests.push(new URL(r.url()).pathname));
  await page.goto(blockedPage);
  await expect(page.getByRole('heading', { name: '当前身份无法访问此页面' })).toBeVisible();
  expect(requests).not.toContain('/api/v1' + blockedAPI);
  const denied = await page.request.get('/api/v1' + blockedAPI);
  expect(denied.status()).toBe(403);
  expect((await denied.json()).code).toBe('forbidden');
  expect(crashes).toEqual([]);
});

test('@portal 只有具名人员有分红入口，普通财务直达也不能读取',async({page})=>{
  const requests:string[]=[];page.on('request',r=>requests.push(new URL(r.url()).pathname));
  const other=await loginPortal(page,'otherAcademic');
  await loginPortal(page,'director');
  const rail=page.getByRole('navigation',{name:'工作台导航'}), entry=rail.locator('a[href="/finance/dividends"]');
  await expect(entry).toBeVisible();
  expect(requests).not.toContain('/api/v1/finance/dividends');
  await entry.click();
  const detail = page.getByRole('link',{name:'查看分红记录'});
  await expect(detail).toBeVisible();
  const scope = page.getByRole('combobox', {name:'授权部门', exact:true});
  await expect(scope.locator('option')).toHaveCount(2);
  await expect(page.getByRole('main')).toContainText('CNY 27.50');
  await expect(page.getByRole('main')).not.toContainText('PORTAL-DIV-001');
  await portalPhoto(page, 'dividend-scope');
  const status = page.getByRole('combobox', {name:'结算状态', exact:true});
  await status.selectOption('settled');
  await expect(page.getByText('当前筛选范围内没有分红记录，请调整筛选条件。')).toBeVisible();
  await status.selectOption('unsettled');
  await expect(detail).toBeVisible();
  const detailPath = await detail.getAttribute('href');
  expect(detailPath).toMatch(/^\/finance\/dividends\/[a-f0-9-]+$/);
  const scoped = await page.request.get('/api/v1/finance/dividends', { params: { departmentId: other.departmentId, limit: 1 } });
  expect(scoped.status()).toBe(200);
  expect(await scoped.json()).toMatchObject({items:[], totals:[]});
  await detail.click();
  await expect(page.getByText('PORTAL-DIV-001',{exact:true})).toBeVisible();
  const [capability]=await Promise.all([page.waitForResponse(r=>new URL(r.url()).pathname==='/api/v1/me/dividend-access'),loginPortal(page,'finance')]);
  expect(await capability.json()).toBe(false); await expect(entry).toHaveCount(0);
  const [denied]=await Promise.all([page.waitForResponse(r=>new URL(r.url()).pathname==='/api/v1/finance/dividends'),page.goto('/finance/dividends')]);
  expect(denied.status()).toBe(403);await expect(page.getByRole('main').getByRole('alert')).toBeVisible();await expect(page.getByText('PORTAL-DIV-001')).toHaveCount(0);
  expect((await page.request.get('/api/v1'+detailPath)).status()).toBe(403);
});

test('@portal 同一份学生档案按当前职务分区，不向浏览器下发隐藏区', async ({page})=>{
  const {studentId}=await signedDelivery(page,'paper');
  const resource=`/api/v1/students/${studentId}/`;
  const reads:string[]=[]; page.on('request',r=>{const p=new URL(r.url()).pathname;if (p.startsWith(resource)) reads.push(p.slice(resource.length));});
  for(const [role,visible,forbidden,selected,projection] of [
    ['sales',['基础资料','合同与服务'],['财务情况','学习过程','升学记录'],'合同与服务','contracts'],
    ['academic',['基础资料','履约服务','学习过程','升学记录'],['合同与服务','财务情况'],'履约服务','services'],
    ['finance',['基础资料','财务情况'],['合同与服务','学习过程','升学记录'],'财务情况','finance'],
    ['director',['档案总览','基础资料','合同与服务'],['财务情况','履约服务','升学记录'],'合同与服务','contracts'],
  ] as const) {
    await loginPortal(page,role); reads.length=0;
    await page.goto(`/students/${studentId}/360`,{waitUntil:'domcontentloaded'});
    const zones=page.getByRole('navigation',{name:'档案分区'});
    for(const name of visible) await expect(zones.getByRole('button',{name,exact:true})).toBeVisible();
    for(const name of forbidden) await expect(zones.getByRole('button',{name,exact:true})).toHaveCount(0);
    const [reply]=await Promise.all([page.waitForResponse(r=>new URL(r.url()).pathname===resource+projection),zones.getByRole('button',{name:selected}).click()]);
    expect(reply.status()).toBe(200);
    expect(new Set(reads)).toEqual(new Set(role === 'director' ? ['profile','overview',projection] : ['profile',projection]));
    await loadedPage(page);
    await portalPhoto(page, `dossier-${role}`);
    const deniedZone = role === 'finance' ? 'contracts' : 'finance';
    expect((await page.request.get(resource+deniedZone)).status()).toBe(403);
    if (role === 'academic') expect((await page.request.get(resource+'contracts')).status()).toBe(403);
    if (role === 'director') expect((await page.request.get(resource+'admissions')).status()).toBe(404);
  }
  for (const role of ['advisor','otherAcademic'] as const) {
    // The new plan has no assigned advisor. Neither a matching major nor another department grants record access.
    await loginPortal(page,role); reads.length=0;
    const [blocked]=await Promise.all([page.waitForResponse(r=>new URL(r.url()).pathname===resource+'profile'),page.goto(`/students/${studentId}/360`)]);
    expect(blocked.status()).toBe(404);
    await expect(page.getByRole('main').getByRole('alert')).toBeVisible();
    await expect(page.getByRole('navigation',{name:'档案分区'})).toHaveCount(0);
    expect(reads).toEqual(['profile']);
    expect((await page.request.get(resource+'learning')).status()).toBe(404);
  }
  await loginPortal(page,'teacher'); reads.length=0; await page.goto(`/students/${studentId}/360`);
  await expect(page.getByRole('heading',{name:'当前身份无法访问此页面'})).toBeVisible(); expect(reads).toEqual([]);
  for (const zone of ['profile','contracts','services','learning','finance','admissions','overview']) {
    expect((await page.request.get(resource+zone)).status(), zone).toBe(403);
  }
  await page.goto('/finance/dividends'); await expect(page.getByRole('alert').first()).toBeVisible();
  expect((await page.request.get('/api/v1/finance/dividends')).status()).toBe(403);
});

test('@portal 博主宣发关联、刷新保存与窄屏表单',async({page})=>{
  await loginPortal(page,'blogger'); await page.setViewportSize({width:375,height:800});
  await page.goto('/blogger/promotions'); await page.getByRole('button',{name:'登记宣发'}).click();
  const account='校园资料核验号';await page.getByLabel('平台',{exact:true}).fill('校园专栏');await page.getByLabel('发布账号').fill(account);
  await page.getByLabel('发布链接').fill('https://example.org/study/lecture');await page.getByLabel('备注').fill('本条为验收环境公告');
  await page.getByRole('button',{name:'保存宣发'}).click(); await expect(page.getByRole('cell',{name:account,exact:true})).toBeVisible();
  await page.reload();await expect(page.getByRole('link',{name:'https://example.org/study/lecture'})).toBeVisible();
  await page.goto('/blogger/leads');await page.getByRole('button',{name:'登记获客'}).click();
  await expect(page.getByRole('option',{name:new RegExp(account)})).toHaveCount(1);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);await portalPhoto(page,'blogger-mobile');
});

test('@portal 匿名用户可由登录页访问公开目录，不能读取任何内部候选', async ({page}) => {
  await page.goto('/login');
  const [catalogue] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/public/opportunities'),
    page.locator('a[href="/public"]').click(),
  ]);
  expect(catalogue.status()).toBe(200);
  await expect(page.getByRole('navigation',{name:'公共目录'})).toBeVisible();
  await expect(page.getByRole('heading',{name:'公开内容与招生资讯'})).toBeVisible();
  await portalPhoto(page, 'public-home');
  await page.getByRole('link',{name:'查看全部预推免资讯'}).click();
  await expect(page.getByLabel('资讯类别')).toHaveValue('pre_admission');
  await page.getByRole('link',{name:'公开首页'}).click();
  await expect(page.getByRole('link',{name:'公开首页'})).toHaveAttribute('aria-current','page');
  await page.getByRole('link',{name:'我的订单'}).click();
  await expect(page).toHaveURL(url=>url.pathname==='/login' && url.searchParams.get('returnTo')==='/guest/orders');
  const traffic: string[] = [];
  page.on('request', r => traffic.push(new URL(r.url()).pathname));
  await page.goto('/content/reviews');
  await expect(page).toHaveURL(url => url.pathname === '/login');
  await expect(page.getByRole('navigation',{name:'工作台导航'})).toHaveCount(0);
  expect(traffic).not.toContain('/api/v1/editorial/candidates');
  expect(traffic).not.toContain('/api/v1/me/notifications/stream');
  expect((await page.request.get('/api/v1/editorial/candidates')).status()).toBe(401);
});

test('@portal 匿名公开页不打开身份接口或通知流；借用有会话浏览器也不发送 Cookie',async({page:privateTab})=>{
  await loginPortal(privateTab,'editor');
  const page=await privateTab.context().newPage();
  const traffic:string[]=[];page.on('request',r=>{const p=new URL(r.url()).pathname;if(p.startsWith('/api/'))traffic.push(p);});
  for(const path of ['/public','/public/admissions','/public/lectures','/public/resources']) {
    const [response]=await Promise.all([page.waitForResponse(r=>new URL(r.url()).pathname==='/api/v1/public/opportunities'),page.goto(path)]);
    expect(response.status()).toBe(200); const header=await response.request().allHeaders();expect(Boolean(header.cookie || header['x-csrf-token'])).toBe(false);
    await expect(page.getByRole('navigation',{name:'公共目录'})).toBeVisible();await expect(page.getByRole('button',{name:'退出登录'})).toHaveCount(0);
  }
  expect(traffic.filter(p=>!p.startsWith('/api/v1/public/'))).toEqual([]);
});
