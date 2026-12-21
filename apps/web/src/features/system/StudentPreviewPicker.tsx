import { useState } from 'react';
import type { Session } from '@yanmingtong/api-client';
import { enterSystemPreview } from '../../lib/session';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { PageRows, TeachingDialog } from '../teaching/common';
import '../teaching/teaching.css';
import { currentKey, matchesPerson, personLabel, previewInput, targetKey, usePreviewDirectory, type Target } from './previewDirectory';
import styles from './SystemPreviewBar.module.css';

export default function StudentPreviewPicker({ session, close }: { session: Session; close: () => void }) {
  const { departments, loadError, retry } = usePreviewDirectory(session);
  const [search, setSearch] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const term = search.trim().toLowerCase();
  const students = departments?.flatMap(unit => {
    const all = !term || unit.departmentName.toLowerCase().includes(term) || unit.code.toLowerCase().includes(term);
    return unit.targets.filter(person => person.role === 'student' && (all || matchesPerson(person, term)))
      .map(person => ({ unit, person }));
  });
  async function choose(departmentId: string, person: Target) {
    setBusy(true);
    setError(undefined);
    try {
      // Keep the current student page. Session rotation replaces its entire query cache.
      await enterSystemPreview(previewInput(departmentId, 'student', person));
      close();
    } catch (cause) {
      setError(cause);
      setBusy(false);
    }
  }
  return <TeachingDialog title="选择预览学生" onDismiss={() => { if (!busy) close(); }}>
    <div className={styles.picker} aria-busy={busy}>
      <input type="search" aria-label="搜索学生" placeholder="输入学生姓名、学号或部门" value={search} disabled={busy} onChange={e => setSearch(e.target.value)} />
      {error != null && <Failure error={error} />}
      {busy && <Loading>正在切换学生…</Loading>}
      {loadError != null ? <Failure error={loadError} retry={retry} /> : !students ? <Loading>正在读取学生名单…</Loading>
        : !students.length ? <Empty title={term ? '没有匹配的学生' : '暂无可预览的学生'}>{term ? '请核对姓名、学号或部门。' : '请在系统管理的「学生与授课」中核对学生档案。'}</Empty>
        : <PageRows key={term} items={students} size={8} unit="名学生">{rows => rows.map(({ unit, person }) => {
          const key = targetKey(person);
          const active = key === currentKey(session);
          return <button key={key} type="button" className={styles.student} disabled={busy || active} aria-current={active}
            onClick={() => choose(unit.departmentId, person)}>
            <span>{personLabel(person)}<small>{unit.departmentName} · {unit.code}</small></span>
            <strong>{active ? '当前学生' : '查看'}</strong>
          </button>;
        })}</PageRows>}
    </div>
  </TeachingDialog>;
}
