import * as Dialog from '@radix-ui/react-dialog';
import { useQuery } from '@tanstack/react-query';
import { Link, Outlet, useLocation } from '@tanstack/react-router';
import { useState, type ReactNode } from 'react';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { useWorkspace } from '../../lib/workspace';
import { PageLink } from '../../ui/Business';
import { Failure } from '../../ui/Feedback';
import ExportMenu from '../exports/ExportMenu';
import SystemPreviewBar from '../system/SystemPreviewBar';
import { useContractImportAccess } from '../system/useContractImportAccess';
import { menuFor, type Role } from './catalog';
import './workspace.css';

type Entry = { path: string; title: string; icon?: string };

// Only presentation and ordering live here. The catalogue still decides which entries exist.
const labels: Record<string, [string, string]> = {
  '/sales/leads': ['客户跟进', 'LayoutDashboard'], '/sales/contracts': ['签单管理', 'Contact'], '/sales/commissions': ['中介费明细', 'Commission'],
  '/blogger/promotions': ['我的宣发', 'LayoutDashboard'], '/blogger/leads': ['我的获客', 'Contact'],
  '/academic/students': ['入学规划', 'Contact'], '/academic/deliveries': ['交付计划', 'Contact3'],
  '/academic/overview': ['教学跟进', 'Contact4'], '/academic/risks': ['交付提醒', 'Contact2'], '/academic/library': ['资料中心', 'Library'],
  '/advising/students': ['我的专业学生', 'Students'], '/advising/resources': ['资料中心', 'Library'], '/advising/messages': ['消息与资料管理', 'Messages'],
  '/teaching/tasks': ['我的学生', 'Students'], '/teaching/lessons': ['任务中心', 'Assignments'], '/teaching/resources': ['资料中心', 'Library'],
  '/teaching/settlements': ['个人财务中心', 'Wallet'], '/tickets': ['问题协同', 'Messages'],
  '/competitions': ['竞赛成果管理', 'Competition'], '/patents': ['专利成果管理', 'Dossier'], '/students': ['学生360档案', 'Dossier'],
  '/finance/lessons': ['课时核验', 'Verification'], '/finance/settlements': ['月度结算与账本', 'Statements'], '/finance/receipts': ['合同收款', 'Wallet'],
  '/finance/expenses': ['其他支出', 'Commission'], '/finance/patent-fees': ['专利代理费', 'Dossier'],
  '/finance/ledgers': ['财务账本', 'Statements'], '/finance/dividends': ['专项分红', 'Wallet'],
  '/management/lesson-rates': ['教师单价', 'Wallet'],
  '/management/operations': ['部门经营与服务质量', 'Contact5'], '/management/quality': ['服务质量', 'Contact4'], '/management/personnel': ['劳务人员', 'Library'],
};
const landing: Partial<Record<Role, string>> = {
  sales: '/sales/leads', blogger: '/blogger/promotions', advisor: '/advising/students', teacher: '/teaching/tasks',
  director: '/management/operations', finance: '/finance/settlements',
};
const studentTitles: Record<string, string> = {
  '/student': '学生首页', '/student/tasks': '信息及任务', '/student/me': '我的学籍', '/student/materials': '个人材料',
  '/student/admissions': '夏令营与预推免资讯', '/student/applications': '投递与去向', '/student/feed': '消息通知', '/student/resources': '资料库',
};
// The role boards show only frequent destinations. Keep all other permitted
// shortcuts in the workspace selector, including routes with no dedicated board.
const primary: Partial<Record<Role, string[]>> = {
  student: ['/home', '/student/tasks', '/student/admissions', '/student/feed', '/student/resources'],
  sales: ['/sales/leads', '/sales/contracts', '/sales/commissions'],
  blogger: ['/blogger/promotions', '/blogger/leads'],
  academic: ['/home', '/academic/students', '/academic/deliveries', '/academic/deliveries?assignment=missing',
    '/academic/overview', '/academic/risks', '/academic/overview#supervision', '/tickets', '/inbox', '/academic/library'],
  advisor: ['/advising/students', '/advising/resources', '/inbox'],
  teacher: ['/teaching/tasks', '/teaching/lessons', '/teaching/resources', '/teaching/settlements', '/inbox'],
  finance: ['/finance/lessons', '/finance/settlements', '/finance/receipts', '/finance/expenses', '/inbox'],
  director: ['/management/operations', '/management/personnel', '/management/lesson-rates', '/students', '/tickets', '/inbox'],
};
const spaceLabel: Partial<Record<Role, string>> = { sales: '前端', teacher: '老师', director: '负责人' };

export function entriesFor(role: Role, dividends: boolean) {
  const entries: Entry[] = [{ path: '/home', title: role === 'student' ? '我的工作台' : '总工作台', icon: 'LayoutDashboard' }];
  if (role === 'sales') entries.push({ path: '/sales/leads', title: '客户跟进', icon: 'LayoutDashboard' });
  for (const {path, title} of menuFor(role, dividends)) {
    const label = labels[path];
    const financeTitle = role === 'finance' && (path === '/finance/receipts' ? '学生成本与合同收款'
      : path === '/finance/expenses' ? '渠道专利与其他支出' : undefined);
    entries.push({ path, title: financeTitle || label?.[0] || studentTitles[path] || title, icon: label?.[1] });
    if (path === '/academic/deliveries') entries.push({ path: `${path}?assignment=missing`, title: '人员分配', icon: 'Contact1' });
    if (path === '/academic/risks') entries.push({ path: '/academic/overview#supervision', title: '学管监管', icon: 'Contact5' });
  }
  entries.push({ path: '/inbox', title: role === 'student' ? '系统通知' : '消息通知', icon: 'Messages' });
  return entries;
}

function MorePages({ title, children }: { title: string; children: ReactNode }) {
  return <details className="portal-more"
    onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) e.currentTarget.open = false; }}
    onKeyDown={e => {
      if (e.key === 'Escape') {
        e.currentTarget.open = false;
        e.currentTarget.querySelector('summary')?.focus();
      }
    }}>
    <summary aria-label={`更多工作台入口 · ${title}`}><span>{title}</span></summary>
    <div className="more-links" onClick={e => {
      if (e.target instanceof Element && e.target.closest('a')) e.currentTarget.closest('details')!.open = false;
    }}>{children}</div>
  </details>;
}

function FindPage({ entries }: { entries: Entry[] }) {
  const [open, setOpen] = useState(false);
  const [text, setText] = useState('');
  const matches = entries.filter(item => item.title.includes(text.trim()));
  return <Dialog.Root open={open} onOpenChange={value => { setOpen(value); setText(''); }}>
    <Dialog.Trigger className="tool-icon" aria-label="搜索工作台入口"><img alt="" src="/workspace/Search.svg" /></Dialog.Trigger>
    <Dialog.Portal container={document.getElementById('workspace-overlays')}>
      <Dialog.Overlay className="find-overlay" />
      <Dialog.Content className="find-content" aria-describedby={undefined}>
        <div className="panel-heading"><Dialog.Title>搜索工作台入口</Dialog.Title><Dialog.Close className="text-action">关闭</Dialog.Close></div>
        <input type="search" aria-label="搜索入口" placeholder="输入页面名称" value={text} onChange={e => setText(e.target.value)} />
        <ul>{matches.map(item => <li key={item.path} onClick={() => setOpen(false)}><PageLink to={item.path}>{item.title}</PageLink></li>)}</ul>
        {!matches.length && <p role="status">未找到当前身份可用的入口。</p>}
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}

const calendar = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit', weekday: 'long' });
export default function PortalLayout({ signOut, error, identitySwitcher }: { signOut: ReactNode; error: unknown; identitySwitcher: ReactNode }) {
  const {session, api} = useWorkspace();
  const {role, displayName, departmentName} = session;
  const location = useLocation();
  const consoleOpen = location.pathname === '/preview';
  const contractAccess = useContractImportAccess();
  const access = useQuery({ queryKey: ['portal','dividend-access',session.bindingId], enabled: !consoleOpen && !session.systemPreview,
    queryFn: async ({signal}) => dataOrThrow(await api.GET('/me/dividend-access', {signal})) });
  const brand = <><img src="/brand/symbol.png" alt="" width="34" height="25" />研明通</>;
  if (consoleOpen) return <div className="workspace preview-shell">
    <header className="workspace-bar">
      <div className="workspace-brand">{brand}</div>
      <div className="account-tools"><span>全局预览管理员</span>{signOut}</div>
    </header>
    <main className="workspace-main">{error != null && <Failure error={error} />}<Outlet /></main>
  </div>;
  const entries = entriesFor(role, access.isSuccess && access.data);
  if (contractAccess.isSuccess && contractAccess.data) {
    entries.push({ path: '/contract-import', title: '批量导入合同', icon: 'Contact' });
  }
  const learner = role === 'student';
  const path = location.pathname;
  const page = path === '/home' ? landing[role] ?? path : path === '/student' ? '/home' : path;
  const selected = entries.find(item => item.path === page)
    ?? entries.find(item => page.startsWith(`${item.path}/`))
    ?? (path.startsWith('/academic/intakes/') ? entries.find(item => item.path === '/academic/students') : undefined);
  const active = page === '/academic/deliveries' && location.search.assignment === 'missing'
    ? `${page}?assignment=missing` : page === '/academic/overview' && location.hash === 'supervision'
      ? `${page}#supervision` : selected?.path;
  const userRole = roleLabel(role);
  const initials = Array.from(displayName).slice(-2).join('');
  const itemLink = (item: Entry) => <PageLink key={item.path} to={item.path} current={item.path === active}>
    {!learner && item.icon && <img src={`/workspace/${item.icon}.svg`} width="16" height="16" alt="" />}{item.title}
  </PageLink>;
  const menu = entries.filter(item => item.path !== '/student' && (item.path !== '/home' || !landing[role]));
  const order = primary[role];
  const main = order ? menu.filter(item => order.includes(item.path)).sort((a,b) => order.indexOf(a.path) - order.indexOf(b.path)) : menu;
  const more = order ? menu.filter(item => !order.includes(item.path) && item.path !== '/finance/dividends' && item.path !== '/contract-import' && (!learner || item.path !== '/inbox')) : [];
  if (order) main.push(...menu.filter(item => item.path === '/finance/dividends' || item.path === '/contract-import'));
  if (session.systemAdmin || session.departmentAdmin) main.unshift({ path: '/system', title: session.departmentAdmin ? '部门管理' : '系统管理', icon: 'LayoutDashboard' });
  const space = `${spaceLabel[role] ?? userRole}工作空间`;
  const workspaceMenu = more.length ? <MorePages key={path} title={learner ? displayName : more.find(i => i.path === active)?.title ?? space}>
    {more.map(itemLink)}
  </MorePages> : <div className="portal-space">{space}</div>;
  const tools = <div className="portal-tools">
    {!session.systemPreview && (session.previewAdminBindingId
      ? <Link className="preview-return" to="/preview" title={`${departmentName} · ${userRole}（只读）`}>切换预览<span> · 只读</span></Link>
      : <time title="本机日期">{calendar.format(new Date()).replace('星期', ' · 星期')}</time>)}
    {!learner && !session.previewAdminBindingId && <ExportMenu />}
    <FindPage entries={entries} />
    <Link className="tool-icon" to="/inbox" search={{}} aria-label="打开收件箱"><img src="/workspace/Bell.svg" alt="" /></Link>
    {learner ? workspaceMenu : <>
      <span className="portal-avatar" title={displayName}>{initials}</span>
      <span className="portal-context" title={`${departmentName} · ${userRole}`}>{departmentName} · {userRole}</span>
    </>}
    {learner && signOut}
  </div>;
  const retryAccess = access.isError && <button className="header-action" type="button" onClick={() => void access.refetch()}>重新核对专项授权</button>;
  return <>
    {session.systemPreview && <SystemPreviewBar session={session} />}
    <div className={learner ? 'workspace portal-shell student-shell' : 'workspace portal-shell'} data-workspace={role}>
    <a href="#workspace-main" className="skip-link">跳到主要内容</a>
    {learner ? <nav className="student-bar" aria-label="工作台导航">
      <PageLink to="/student" className="workspace-brand">{brand}</PageLink>
      <div className="student-links">{main.map(itemLink)}</div>
      {tools}{retryAccess}
    </nav> : <aside className="portal-rail">
      <nav aria-label="工作台导航">
        {landing[role] ? <Link to="/home" className="workspace-brand" aria-label="研明通工作台首页">{brand}</Link> : <div className="workspace-brand">{brand}</div>}
        {identitySwitcher}
        {workspaceMenu}
        <img className="portal-divider" src="/workspace/Line3.svg" alt="" />
        <div className="portal-menu">{main.map(itemLink)}{retryAccess}</div>
      </nav>
      <div className="portal-actor">
        <span className="portal-avatar" aria-hidden="true">{initials}</span>
        <div><span title={displayName}>{displayName}</span><small>{userRole} · 在线</small></div>
        {signOut}
      </div>
    </aside>}
    <div className="portal-body">
      {!learner && <header className="portal-bar">
        <div className="portal-trail"><Link to="/home">工作空间</Link> <span>/</span> {page === '/home' ? `${userRole}工作台` : entries.find(i => i.path === active)?.title ?? '业务详情'}</div>
        {tools}
      </header>}
      <main id="workspace-main" className="workspace-main" tabIndex={-1}>{error != null && <Failure error={error} />}<Outlet /></main>
    </div>
    <div id="workspace-overlays" />
    </div>
  </>;
}
