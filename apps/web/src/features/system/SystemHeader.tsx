import type { Session } from '@yanmingtong/api-client';
import type { ReactNode } from 'react';
import { roleLabel } from '../../lib/roles';
import styles from './SystemAdmin.module.css';

interface Props {
  session: Session;
  children: ReactNode;
  leaving: boolean;
  onLogout: () => void;
  pending?: boolean;
}

export default function SystemHeader({ session, children, leaving, onLogout, pending }: Props) {
  return <>
    <a className="skip-link" href="#system-main">跳到主要内容</a>
    <header className={`workspace-bar ${styles.header}`}>
      <div className="workspace-brand"><img src="/brand/symbol.png" width="32" height="24" alt="" />研明通</div>
      <div className={styles.identity}>
        <span className="account-name" title={session.displayName}>{session.displayName}</span>
        <span className="identity-role">{session.systemPreview ? `${roleLabel(session.role)} · 只读` : session.departmentAdmin ? `${session.departmentName} · 负责人` : '超级管理员'}</span>
      </div>
      <div className={styles.actions} inert={pending || leaving}>
        {children}
        <button className="header-action" type="button" disabled={leaving} onClick={onLogout}>{leaving ? '正在退出…' : '退出登录'}</button>
      </div>
    </header>
  </>;
}
