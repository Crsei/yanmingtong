import { createRootRoute, createRoute, createRouter, Link, Outlet, useLocation, useNavigate } from '@tanstack/react-router';
import { lazy, Suspense, useEffect, useLayoutEffect, useState } from 'react';
import { Inbox } from './features/inbox/Inbox';
import { Home, WorkspaceShell } from './features/workspace/Workspace';
import { login, refreshSession, startSession, useSession } from './lib/session';
import { useWorkspace, WorkspaceProvider } from './lib/workspace';
import { isSalesId, parseSalesSearch } from './features/sales/model';
import { Failure, Loading } from './ui/Feedback';
import { pages } from './features/portal/catalog';
import { PrivateScreen, PublicScreen } from './features/portal/Screen';
import { useContractImportAccess } from './features/system/useContractImportAccess';
import { salesPreview, workspaceAvailable, workspacePreview } from './features/portal/availability';

const LoginScreen = lazy(() => import('./features/login/LoginScreen').then(({ LoginScreen }) => ({ default: LoginScreen })));
const PasswordScreen = lazy(() => import('./features/password/PasswordScreen'));
const SetupScreen = lazy(() => import('./features/setup/SetupScreen'));
const SystemAdmin = lazy(() => import('./features/system/SystemAdmin'));
const ManagerImport = lazy(() => import('./features/system/ManagerImport'));
const GlobalWorkspace = lazy(() => import('./features/system/GlobalWorkspace'));
const SalesAreaView = lazy(() => import('./features/sales/SalesArea').then(m => ({ default: m.SalesArea })));
const SalesListView = lazy(() => import('./features/sales/SalesLeads').then(m => ({ default: m.SalesLeads })));
const SalesDetailView = lazy(() => import('./features/sales/SalesLeadDetail').then(m => ({ default: m.SalesLeadDetail })));
const PreviewConsole = workspacePreview ? lazy(() => import('./features/portal/PreviewConsole')) : undefined;
type GuestLanding = '/guest/offers' | '/guest/orders' | '/guest/entitlements';
type Landing = '/home' | '/inbox' | '/sales/leads' | '/preview' | '/system' | '/system/workspace' | GuestLanding;
function guestLanding(path: unknown): path is GuestLanding {
  return workspacePreview && (path === '/guest/offers' || path === '/guest/orders' || path === '/guest/entitlements');
}

// A redirect belongs to the route that issued it. While the router replaces
// the URL the old component can render again with the destination's search;
// never turn that second render into a different navigation.
function Replace(props: { to: '/login'; returnTo?: Landing } | { to: Landing | '/password' }) {
  const [target] = useState(props);
  const navigate = useNavigate();
  useLayoutEffect(() => {
    if (target.to === '/login') void navigate({ to: '/login', search: { returnTo: target.returnTo }, replace: true });
    else if (guestLanding(target.to)) void navigate({ href: target.to, replace: true });
    else void navigate({ to: target.to, search: {}, replace: true });
  }, [navigate, target]);
  return null;
}

// A return target is a known app route, never an arbitrary href. Do not carry
// a previous account's cursor, resource ID or arbitrary data across a login.
function loginSearch(raw: Record<string, unknown>): { returnTo?: Landing } {
  const value = raw.returnTo;
  return { returnTo: value === '/inbox' || value === '/home' || value === '/sales/leads' || guestLanding(value) ? value : undefined };
}
function inboxSearch(raw: Record<string, unknown>): { cursor?: string; notice?: string } {
  const id = (value: unknown) => typeof value === 'string' && /^[1-9][0-9]{0,18}$/.test(value) && BigInt(value) <= 9223372036854775807n ? value : undefined;
  return { cursor: id(raw.cursor), notice: id(raw.notice) };
}
function UnknownPage() {
  return <main className="standalone"><h1>找不到此页面</h1><p>请检查地址，或返回自己的工作台。</p><Link to="/home">返回工作台</Link></main>;
}
const root = createRootRoute({ component: Outlet, notFoundComponent: UnknownPage });
const index = createRoute({ getParentRoute: () => root, path: '/', component: () => <Replace to="/login" /> });
const signIn = createRoute({ getParentRoute: () => root, path: 'login', validateSearch: loginSearch, component: LoginRoute });
function LoginRoute() {
  useEffect(startSession, []);
  const auth = useSession();
  const { returnTo } = signIn.useSearch();
  if (auth.state === 'active') {
    if (auth.session.mustChangePassword) return <Replace to="/password" />;
    if (auth.session.systemAdmin) return <Replace to="/system" />;
    if (auth.session.systemPreview) return <Replace to="/system/workspace" />;
    if (PreviewConsole && auth.session.previewAdminBindingId) return <Replace to="/preview" />;
    if (auth.session.role === 'guest' && guestLanding(returnTo)) return <Replace to={returnTo} />;
    const sales = returnTo === '/sales/leads' && auth.session.role === 'sales';
    return <Replace to={sales ? '/sales/leads' : returnTo === '/inbox' ? '/inbox' : '/home'} />;
  }
  return <Suspense fallback={<main className="standalone"><Loading>正在加载登录页…</Loading></main>}>
    {auth.state === 'anonymous' && auth.passwordChanged && <p role="status" className="bg-emerald-50 px-4 py-3 text-center text-sm text-emerald-900">密码已修改，所有设备均已退出。请使用新密码登录。</p>}
    <LoginScreen onLogin={login} />
    {workspacePreview && <a className="public-entry" href="/public">浏览公开资讯，无需登录</a>}
  </Suspense>;
}
const setup = createRoute({ getParentRoute: () => root, path: 'setup', component: SetupRoute });
function SetupRoute() {
  useEffect(startSession, []);
  const auth = useSession();
  if (auth.state === 'active' || auth.state === 'verifying') return <Replace to="/login" />;
  if (auth.state === 'checking') return <Loading>正在检查登录状态…</Loading>;
  if (auth.state === 'unavailable') return <Failure error={auth.error} retry={() => void refreshSession('replace')} />;
  return <Suspense fallback={<Loading>正在打开初始化页面…</Loading>}><SetupScreen /></Suspense>;
}
const password = createRoute({ getParentRoute: () => root, path: 'password', component: () => <ProtectedWorkspace area="password" /> });
const system = createRoute({ getParentRoute: () => root, path: 'system', component: () => <ProtectedWorkspace area="system" /> });
const directory = createRoute({ getParentRoute: () => root, path: 'system/workspace', component: () => <ProtectedWorkspace area="directory" /> });
const privateLayout = createRoute({ getParentRoute: () => root, id: 'workspace', component: () => <ProtectedWorkspace /> });
function ProtectedWorkspace({ area = 'business' }: { area?: 'business' | 'password' | 'system' | 'directory' }) {
  useEffect(startSession, []);
  const auth = useSession();
  const path = useLocation({ select: state => state.pathname });
  if (auth.state === 'checking') return <main className="standalone"><Loading>正在核对登录身份…</Loading></main>;
  if (auth.state === 'unavailable') return <main className="standalone"><h1>暂时无法确认登录身份</h1><Failure error={auth.error} retry={() => void refreshSession('replace')} /><Link to="/login" search={{}}>返回登录</Link></main>;
  if (auth.state !== 'active' && auth.state !== 'verifying') {
    const sales = path === '/sales/leads' || (path.startsWith('/sales/leads/') && isSalesId(path.slice('/sales/leads/'.length)));
    if (guestLanding(path)) return <Replace to="/login" returnTo={path} />;
    if (workspacePreview && path.startsWith('/guest/orders/')) return <Replace to="/login" returnTo="/guest/orders" />;
    return <Replace to="/login" returnTo={sales ? '/sales/leads' : path === '/inbox' ? '/inbox' : '/home'} />;
  }
  const owner = auth.session.previewAdminBindingId;
  const verifying = auth.state === 'verifying';
  // This branch must precede the workspace provider: even mounting it opens
  // the notification stream and loads business capabilities.
  if (auth.session.mustChangePassword && area !== 'password') return <Replace to="/password" />;
  if (area === 'system' || area === 'directory') {
    if (area === 'system' && auth.session.systemPreview) return <Replace to="/system/workspace" />;
    if (!auth.session.systemAdmin && !auth.session.departmentAdmin && !auth.session.systemPreview) return <Replace to="/home" />;
    const View = area === 'system' ? SystemAdmin : GlobalWorkspace;
    return <>
      {verifying && <main className="standalone"><Loading>正在核对管理权限…</Loading></main>}
      <div hidden={verifying} inert={verifying}>
        <Suspense fallback={<main className="standalone"><Loading>正在打开系统管理…</Loading></main>}>
          <View key={auth.session.csrfToken} session={auth.session} />
        </Suspense>
      </div>
    </>;
  }
  if (area === 'password') {
    if (owner && !auth.session.mustChangePassword) return <Replace to="/home" />;
    return <>
      {verifying && <main className="standalone"><Loading>正在核对登录身份…</Loading></main>}
      <div hidden={verifying} inert={verifying}>
        <Suspense fallback={<main className="standalone"><Loading>正在打开密码设置…</Loading></main>}>
          <PasswordScreen key={auth.session.csrfToken} session={auth.session} />
        </Suspense>
      </div>
    </>;
  }
  if (path === '/preview' && (auth.session.systemAdmin || auth.session.departmentAdmin || auth.session.systemPreview)) return <Replace to="/system/workspace" />;
  if (path === '/preview' && (!PreviewConsole || !owner)) return <Replace to="/home" />;
  if (PreviewConsole && !auth.session.systemPreview && owner === auth.session.bindingId && path !== '/preview') return <Replace to="/preview" />;
  return <>
    {verifying && <main className="standalone"><Loading>正在核对登录身份…</Loading></main>}
    <div hidden={verifying} inert={verifying}>
      <WorkspaceProvider key={auth.session.csrfToken} session={auth.session}><WorkspaceShell /></WorkspaceProvider>
    </div>
  </>;
}
const home = createRoute({ getParentRoute: () => privateLayout, path: 'home', component: Home });
const contractImport = createRoute({ getParentRoute: () => privateLayout, path: 'contract-import', component: ContractImportRoute });
function ContractImportRoute() {
  const { session } = useWorkspace();
  const access = useContractImportAccess();
  if (access.isError) return <Failure error={access.error} retry={() => void access.refetch()} />;
  if (access.isLoading) return <Loading>正在核对合同导入权限…</Loading>;
  if (!access.data) return <section className="panel"><h1>当前岗位未获批量导入合同权限</h1>
    <p>请联系超级管理员，在「员工与权限」中为当前岗位开启权限。</p><Link to="/home">返回工作台</Link></section>;
  return <Suspense fallback={<Loading>正在打开合同导入…</Loading>}>
    <ManagerImport csrfToken={session.csrfToken} />
  </Suspense>;
}
const preview = createRoute({ getParentRoute: () => privateLayout, path: 'preview', component: () => PreviewConsole
  ? <Suspense fallback={<Loading>正在打开预览台…</Loading>}><PreviewConsole /></Suspense>
  : <Replace to="/home" /> });
const inbox = createRoute({ getParentRoute: () => privateLayout, path: 'inbox', validateSearch: inboxSearch, component: InboxRoute });
function InboxRoute() { const { cursor, notice } = inbox.useSearch(); return <Inbox cursor={cursor} notice={notice} />; }

const salesLayout = createRoute({ getParentRoute: () => privateLayout, id: 'sales-workspace', component: SalesBoundary });
const salesList = createRoute({ getParentRoute: () => salesLayout, path: 'sales/leads', validateSearch: parseSalesSearch, component: SalesListRoute });
const salesDetail = createRoute({ getParentRoute: () => salesLayout, path: 'sales/leads/$leadId', validateSearch: parseSalesSearch, component: SalesDetailRoute });

function SalesBoundary() {
  const { session } = useWorkspace();
  const available = salesPreview || workspaceAvailable(session);
  if (!available || session.role !== 'sales') return <section className="panel">
    <h1>{!available ? '当前环境未开放销售工作台' : '当前身份无法访问销售获客'}</h1>
    <p>你仍可返回当前身份的工作台。</p><Link to="/home">返回工作台</Link>
  </section>;
  return <Suspense fallback={<Loading>正在打开销售工作区…</Loading>}><SalesAreaView /></Suspense>;
}
function SalesListRoute() {
  const search = salesList.useSearch({ select: parseSalesSearch });
  return <SalesListView search={search} />;
}
function SalesDetailRoute() {
  const { leadId } = salesDetail.useParams();
  const search = salesDetail.useSearch({ select: parseSalesSearch });
  if (!isSalesId(leadId)) return <section className="panel"><h1>无效的客户链接</h1><Link to="/sales/leads" search={search}>返回获客列表</Link></section>;
  return <SalesDetailView key={leadId} id={leadId} search={search} />;
}
// Each workflow is a real router match (including deep reloads). Only explicitly supported links carry a resource selector.
const portalSearch = (raw: Record<string,unknown>) => {
  const clean: Record<string,string> = {};
  for (const key of ['student','studentId','delivery','deliveryId','teacherId','advisorId','departmentId','majorId','contractId','resourceId','sourceId','claimId','payeeId','material','resource','cursor','sourcesAfter','claimsAfter']) {
    if (isSalesId(raw[key])) clean[key] = raw[key];
  }
  const enums: Record<string,readonly string[]> = {scope:['student','teacher','department'], alert:['near','overdue','none'], progress:['ongoing','done'], assignment:['missing'],
    kind:['paper','portfolio','competition','patent','writing','interview','other'], payment:['1']};
  for (const [key,values] of Object.entries(enums)) if (typeof raw[key] === 'string' && values.includes(raw[key])) clean[key] = raw[key];
  for (const key of ['classType','cohort']) if (typeof raw[key] === 'string' && raw[key].length <= 128) clean[key] = raw[key];
  if (typeof raw.month === 'string' && /^\d{4}-(0[1-9]|1[0-2])$/.test(raw.month)) clean.month = raw.month;
  else if (typeof raw.year === 'string' && /^\d{4}$/.test(raw.year)) clean.year = raw.year;
  return clean;
};
const privatePages = pages.filter(page => !page.anonymous).map(page => createRoute({
  getParentRoute: () => privateLayout, path: page.path.slice(1), validateSearch: portalSearch, component: () => <PrivateScreen page={page}/>,
}));
const publicPages = pages.filter(page => page.anonymous).map(page => createRoute({
  getParentRoute: () => root, path: page.path.slice(1), component: () => <PublicScreen page={page}/>,
  validateSearch: (raw: Record<string, unknown>) => ({ kind: page.screen === 'publicAdmissions' && raw.kind === 'pre_admission' ? 'pre_admission' : undefined }),
}));
export const router = createRouter({
  routeTree: root.addChildren([index, signIn, setup, password, system, directory, ...publicPages, privateLayout.addChildren([home, preview, inbox, contractImport, salesLayout.addChildren([salesList, salesDetail]), ...privatePages])]),
  search: { strict: true },
  defaultPreload: false,
  // Decimal cursors may exceed JS integer precision; do not parse query values as JSON.
  parseSearch: raw => Object.fromEntries(new URLSearchParams(raw)),
  stringifySearch: values => {
    const query = new URLSearchParams();
    for (const [key, value] of Object.entries(values)) if (typeof value === 'string') query.set(key, value);
    return query.size ? `?${query}` : '';
  },
});
declare module '@tanstack/react-router' { interface Register { router: typeof router } }
