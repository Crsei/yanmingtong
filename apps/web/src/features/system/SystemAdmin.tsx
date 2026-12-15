import { Link } from '@tanstack/react-router';
import type { Session } from '@yanmingtong/api-client';
import { useLayoutEffect, useRef, useState } from 'react';
import { createAdmin, type AdminSection } from '../../../../../backend/cmd/import-data/web/admin.js';
import baseStyles from '../../../../../backend/cmd/import-data/web/style.css?inline';
import formStyles from '../../../../../backend/cmd/import-data/web/admin.css?inline';
import { ApiFailure, explain, type Problem } from '../../lib/api';
import { logout, refreshSession } from '../../lib/session';
import { Failure } from '../../ui/Feedback';
import SystemOverview from './SystemOverview';
import styles from './SystemAdmin.module.css';

const sections = [
  ['overview', '部门概览'], ['people', '员工与权限'], ['units', '部门与专业'], ['rules', '业务规则'], ['audit', '操作日志'],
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

function ManagementForms({ section, session }: { section: AdminSection; session: Session }) {
  const host = useRef<HTMLDivElement>(null);
  const { csrfToken, userId, displayName } = session;
  useLayoutEffect(() => {
    const container = host.current!;
    const shadow = container.shadowRoot ?? container.attachShadow({ mode: 'open' });
    const style = document.createElement('style');
    style.textContent = baseStyles + '\n' + formStyles;
    const root = document.createElement('div');
    root.id = 'admin';
    shadow.replaceChildren(style, root);
    const controller = new AbortController();
    const open = createAdmin({ root, actor: { userId, displayName }, request: adminRequest(csrfToken, controller.signal) });
    open(section);
    return () => {
      controller.abort();
      open(null);
      shadow.replaceChildren();
    };
  }, [section, csrfToken, userId, displayName]);
  return <div ref={host} />;
}

export default function SystemAdmin({ session }: { session: Session }) {
  const [section, setSection] = useState<AdminSection | 'overview'>('overview');
  const [leaving, setLeaving] = useState(false);
  const [error, setError] = useState<unknown>();
  async function leave() {
    setLeaving(true);
    setError(undefined);
    try { await logout(); }
    catch (cause) { setError(cause); setLeaving(false); }
  }
  return <div className="workspace">
    <a className="skip-link" href="#system-main">跳到主要内容</a>
    <header className={`workspace-bar ${styles.header}`}>
      <div className="workspace-brand"><img src="/brand/symbol.png" width="32" height="24" alt="" />研明通</div>
      <div className={styles.identity}>
        <span className="account-name" title={session.displayName}>{session.displayName}</span>
        <span className="identity-role">超级管理员</span>
      </div>
      <div className={styles.actions}>
        <Link className="header-action" to="/home">本部门工作台</Link>
        <Link className="header-action" to="/password">修改密码</Link>
        <button className="header-action" type="button" disabled={leaving} onClick={leave}>{leaving ? '正在退出…' : '退出登录'}</button>
      </div>
    </header>
    <main id="system-main" className="workspace-main" tabIndex={-1}>
      <h1>系统管理</h1>
      {error != null && <Failure error={error} />}
      <nav className={styles.sections} aria-label="系统管理">
        {sections.map(([key, label]) => <button key={key} type="button" aria-pressed={section === key} onClick={() => setSection(key)}>{label}</button>)}
      </nav>
      {section === 'overview' ? <SystemOverview session={session} /> : <ManagementForms section={section} session={session} />}
    </main>
  </div>;
}
