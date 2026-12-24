import { Link, useNavigate } from '@tanstack/react-router';
import type { Session } from '@yanmingtong/api-client';
import { lazy, Suspense, useState } from 'react';
import { roleLabel } from '../../lib/roles';
import { leaveSystemPreview } from '../../lib/session';
import { Failure } from '../../ui/Feedback';
import styles from './SystemPreviewBar.module.css';

const StudentPreviewPicker = lazy(() => import('./StudentPreviewPicker'));

export default function SystemPreviewBar({ session }: { session: Session }) {
  const navigate = useNavigate();
  const [leaving, setLeaving] = useState(false);
  const [choosing, setChoosing] = useState(false);
  const [error, setError] = useState<unknown>();
  const scope = `${session.departmentName} · ${roleLabel(session.role)} · ${session.displayName}`;
  async function leave() {
    setLeaving(true);
    setError(undefined);
    try {
      await leaveSystemPreview();
      await navigate({ to: '/system', replace: true });
    } catch (cause) {
      setLeaving(false);
      setError(cause);
    }
  }
  return <aside aria-label={session.departmentPreview ? '本部门只读预览' : '全局工作台只读预览'} className={styles.bar}>
    <div className={styles.scope}>
      <strong>只读预览</strong>
      <span title={scope}>{scope}</span>
      {session.role === 'student' && <button type="button" disabled={leaving} onClick={() => setChoosing(true)}>切换学生</button>}
      <Link to="/system/workspace">切换预览</Link>
      <button type="button" disabled={leaving} onClick={leave}>{session.departmentPreview ? '返回部门管理' : '返回系统管理'}</button>
    </div>
    {choosing && <Suspense fallback={null}><StudentPreviewPicker session={session} close={() => setChoosing(false)} /></Suspense>}
    {error != null && <Failure error={error} />}
  </aside>;
}
