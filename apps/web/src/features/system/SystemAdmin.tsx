import { Link } from '@tanstack/react-router';
import type { Session } from '@yanmingtong/api-client';
import { useLayoutEffect, useRef, useState } from 'react';
import { createAdmin, type AdminSection } from '../../../../../backend/cmd/import-data/web/admin.js';
import baseStyles from '../../../../../backend/cmd/import-data/web/style.css?inline';
import formStyles from '../../../../../backend/cmd/import-data/web/admin.css?inline';
import { ApiFailure, explain, type Problem } from '../../lib/api';
import { logout, refreshSession } from '../../lib/session';
import { WorkspaceProvider } from '../../lib/workspace';
import ContractRules from './ContractRules';
import DirectEntry from './DirectEntry';
import OfferDesk from './OfferDesk';
import ManagerImport from './ManagerImport';
import { Failure } from '../../ui/Feedback';
import SystemHeader from './SystemHeader';
import SystemOverview from './SystemOverview';
import styles from './SystemAdmin.module.css';

const sections = [
  ['overview', '系统概览'], ['people', '员工与权限'], ['units', '部门与专业'],
  ['entry', '学生与授课'], ['import', '批量导入'], ['rules', '业务规则'], ['offers', '游客商品'], ['audit', '操作日志'],
] as const;

function adminRequest(csrfToken: string, signal: AbortSignal) {
  return async (route: `admin/${string}`, body?: string) => {
    const write = body !== undefined;
    const response = await fetch('/api/v1/system/' + route, {
      method: write ? 'POST' : 'GET', body, signal,
      headers: write ? { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken } : undefined,
      credentials: 'same-origin', mode: 'same-origin', redirect: 'error', cache: 'no-store',
    });
    if (write ? response.status === 204 : response.ok) return response;
    let problem: Problem | undefined;
    if (response.headers.get('content-type')?.includes('application/json')) {
      try { problem = await response.json(); }
      catch (error) { if (!(error instanceof SyntaxError)) throw error; }
    }
    if (!signal.aborted && (response.status === 401 || problem?.code === 'csrf_failed')) void refreshSession('replace');
    if (problem?.message) throw new Error(explain(new ApiFailure(response.status, problem)));
    throw new Error(write ? '未能确认提交结果，请先核对操作日志，不要重复提交。' : '服务暂时无法返回数据，请稍后重试。');
  };
}

type RuleDepartment = { ruleDepartment?: { current: string } };

function ManagementForms({ section, session, ruleDepartment }: RuleDepartment & { section: AdminSection; session: Session }) {
  const host = useRef<HTMLDivElement>(null);
  const { csrfToken, userId, displayName, departmentAdmin } = session;
  useLayoutEffect(() => {
    const container = host.current!;
    const shadow = container.shadowRoot ?? container.attachShadow({ mode: 'open' });
    const style = document.createElement('style');
    style.textContent = baseStyles + '\n' + formStyles;
    const root = document.createElement('div');
    root.id = 'admin';
    shadow.replaceChildren(style, root);
    const controller = new AbortController();
    const open = createAdmin({ root, ruleDepartment, actor: { userId, displayName, departmentAdmin }, request: adminRequest(csrfToken, controller.signal) });
    open(section);
    return () => {
      controller.abort();
      open(null);
      shadow.replaceChildren();
    };
  }, [section, csrfToken, userId, displayName, departmentAdmin, ruleDepartment]);
  return <div ref={host} />;
}

function Registration({ session, section, ruleDepartment }: RuleDepartment & { session: Session; section: 'entry' | 'offers' | 'import' | 'templates' | 'prices' }) {
  const [request, setRequest] = useState<ReturnType<typeof adminRequest>>();
  useLayoutEffect(() => {
    const controller = new AbortController();
    setRequest(() => adminRequest(session.csrfToken, controller.signal));
    return () => controller.abort();
  }, [session.csrfToken]);
  return <WorkspaceProvider session={session} watchNotifications={false}>
    {request && (section === 'entry' ? <DirectEntry request={request} />
      : section === 'import' ? <ManagerImport request={request} csrfToken={session.csrfToken} departmentName={session.departmentAdmin ? session.departmentName : undefined} />
      : section === 'offers' ? <OfferDesk request={request} /> : <ContractRules request={request} ruleDepartment={ruleDepartment} prices={section==='prices'}/>)}
  </WorkspaceProvider>;
}

function Rules({session}:{session:Session}){
  const department=useRef('');
  const [tab,select]=useState<'rules'|'templates'|'prices'>('rules');
  return <>
    <nav className="rule-tabs" aria-label="业务规则设置">
      {([['rules','常规业务规则'],['templates','合同交付规则'],['prices','教师结算']] as const).map(([key,title])=>
        <button type="button" key={key} aria-pressed={tab===key} onClick={()=>select(key)}>{title}</button>)}
    </nav>
    {tab==='rules' ? <ManagementForms ruleDepartment={department} section="rules" session={session}/> : <Registration ruleDepartment={department} session={session} section={tab} key={session.csrfToken} />}
  </>;
}

export default function SystemAdmin({ session }: { session: Session }) {
  const [section, setSection] = useState<typeof sections[number][0]>('overview');
  const title = session.departmentAdmin ? '部门管理' : '系统管理';
  const [leaving, setLeaving] = useState(false);
  const [error, setError] = useState<unknown>();
  async function leave() {
    setLeaving(true);
    setError(undefined);
    try { await logout(); }
    catch (cause) { setError(cause); setLeaving(false); }
  }
  return <div className="workspace">
    <SystemHeader session={session} onLogout={leave} leaving={leaving}>
      <Link className={`header-action ${styles.global}`} to="/system/workspace">{session.departmentAdmin ? '部门岗位预览' : '全局工作台'}</Link>
      <Link className="header-action" to="/home">本部门工作台</Link>
      <Link className="header-action" to="/password">修改密码</Link>
    </SystemHeader>
    <main id="system-main" className="workspace-main" tabIndex={-1}>
      <h1>{title}</h1>
      {error != null && <Failure error={error} />}
      <nav className={styles.sections} aria-label={title}>
        {sections.map(([key, label]) => key === 'offers' && !session.systemAdmin ? null :
          <button key={key} type="button" aria-pressed={section === key} onClick={() => setSection(key)}>{key === 'overview' && session.departmentAdmin ? '部门概览' : label}</button>)}
      </nav>
      {section === 'overview' ? <SystemOverview session={session} />
        : section === 'entry' || section === 'offers' || section === 'import' ? <Registration session={session} section={section} key={session.csrfToken} />
        : section === 'rules' ? <Rules session={session}/> : <ManagementForms section={section} session={session} />}
    </main>
  </div>;
}
