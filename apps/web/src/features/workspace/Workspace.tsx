import { Link, Outlet } from '@tanstack/react-router';
import { lazy, Suspense, useState } from 'react';
import { logout } from '../../lib/session';
import { useWorkspace } from '../../lib/workspace';
import { roleLabel } from '../../lib/roles';
import { Failure, Loading } from '../../ui/Feedback';
import { RecentNotices } from '../inbox/Inbox';
import { salesPreview } from '../sales/availability';
import { workspaceAvailable } from '../portal/availability';
import styles from '../password/PasswordActions.module.css';
import WorkIdentitySwitcher from './WorkIdentitySwitcher';

const PortalLayout = lazy(() => import('../portal/PortalLayout'));
const HomeSignals = lazy(() => import('../portal/HomeSignals'));

export function WorkspaceShell() {
  const { session } = useWorkspace();
  const [leaving, setLeaving] = useState(false);
  const [error, setError] = useState<unknown>();
  async function leave() {
    setLeaving(true); setError(undefined);
    try { await logout(); }
    catch (cause) { setError(cause); setLeaving(false); }
  }
  const exit = <button type="button" className="header-action" onClick={leave} disabled={leaving}>{leaving ? '正在退出…' : '退出登录'}</button>;
  const signOut = session.previewAdminBindingId ? exit : <span className={styles.actions}>
    <Link className="header-action" to="/password">修改密码</Link>
    {exit}
  </span>;
  const identitySwitcher = session.canSwitchIdentity && !session.systemAdmin && !session.systemPreview && !session.previewAdminBindingId
    && session.role !== 'student' && session.role !== 'guest' ? <WorkIdentitySwitcher /> : null;
  if (workspaceAvailable(session)) return <Suspense fallback={<Loading>正在打开工作台…</Loading>}>
    <PortalLayout signOut={signOut} error={error} identitySwitcher={identitySwitcher} />
  </Suspense>;
  return <div className="workspace">
    <a href="#workspace-main" className="skip-link">跳到主要内容</a>
    <header className="workspace-bar">
      <Link to="/home" className="workspace-brand" aria-label="研明通工作台首页"><img src="/brand/symbol.png" alt="" width="32" height="24" /><span>研明通 <span className="product-subtitle">| 教学管理系统</span></span></Link>
      <div className="account-tools"><span className="account-name" title={session.displayName}>{session.displayName}</span><span className="identity-role">{roleLabel(session.role)}</span>{signOut}</div>
    </header>
    <div className="workspace-body">
      <aside className="rail">{identitySwitcher}<p className="rail-label">工作区</p><nav aria-label="工作台导航">
        {(session.systemAdmin || session.departmentAdmin) && <Link to="/system">{session.departmentAdmin ? '部门管理' : '系统管理'}</Link>}
        <Link to="/home" activeProps={{ 'aria-current': 'page' }}>我的工作台</Link>
        {salesPreview && session.role === 'sales' && <Link to="/sales/leads" search={{}} activeProps={{ 'aria-current': 'page' }} activeOptions={{ includeSearch: false }}>销售获客</Link>}
        <Link to="/inbox" search={{}} activeProps={{ 'aria-current': 'page' }} activeOptions={{ includeSearch: false }}>消息通知</Link>
      </nav></aside>
      <main className="workspace-main" id="workspace-main" tabIndex={-1}>{error != null && <Failure error={error} />}<Outlet /></main>
    </div>
    <div id="workspace-overlays" />
  </div>;
}

export function Home() {
  const { session } = useWorkspace();
  if (workspaceAvailable(session)) return <Suspense fallback={<Loading>正在读取工作摘要…</Loading>}><HomeSignals /></Suspense>;
  return <>
    <div className="page-intro"><p className="eyebrow">我的工作台</p><h1>{roleLabel(session.role)}工作台</h1><p>欢迎回来，{session.displayName}。</p></div>
    <section className="panel identity-card" aria-labelledby="identity-heading">
      <div><h2 id="identity-heading">当前登录身份</h2><p>当前工作台仅展示此身份有权访问的内容。</p></div>
      <dl className="identity-facts">
        <div><dt>账号名称</dt><dd>{session.displayName}</dd></div>
        <div><dt>角色</dt><dd>{roleLabel(session.role)}</dd></div>
        <div><dt>所属部门</dt><dd>{session.departmentName}</dd></div>
        {(session.majorName || session.majorCode) && <div><dt>专业</dt><dd>{session.majorName}{session.majorCode && `（${session.majorCode}）`}</dd></div>}
      </dl>
    </section>
    <section className="panel" aria-labelledby="recent-heading"><div className="panel-heading"><h2 id="recent-heading">最近通知</h2><Link to="/inbox" search={{}}>查看全部通知</Link></div><RecentNotices /></section>
  </>;
}
