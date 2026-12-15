import { useMemo, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { Notice } from '../../ui/Design';
import { AcademicDialog } from './AcademicDialog';
import { Field, kinds, useKey, useSave, type S } from './shared';
import './bulk-deliveries.css';

type Row = S['B2OverviewItem'];
type Teacher = S['B2BulkTeacher'];
type Action = 'assign' | 'deadline';
const limit = 50;

export type BulkSelection = {
  has: (row: Row) => boolean;
  check: (row: Row) => ReactNode;
  group: (rows: Row[]) => ReactNode;
};

// Capture the versions the operator actually selected, not whatever a later
// overview refetch happened to put into the table before confirmation.
export function useBulkDeliveries(all: Row[], filtered: Row[], assigning: boolean) {
  const { session } = useWorkspace();
  const [selected, setSelected] = useState(() => new Map<string, Row>());
  const [pendingOnly, setPendingOnly] = useState(assigning);
  const [only, setOnly] = useState(false);
  const [action, setAction] = useState<Action>();
  const [overflow, setOverflow] = useState(false);
  const preview = !!session.previewAdminBindingId;
  const has = (row: Row) => selected.has(row.delivery.id);
  function clear() {
    setSelected(new Map()); setOnly(false); setOverflow(false);
  }
  if (pendingOnly !== assigning) {
    setPendingOnly(assigning); clear(); setAction(undefined);
  }
  function toggle(rows: Row[], checked: boolean) {
    const next = new Map(selected);
    for (const row of rows) {
      const id = row.delivery.id;
      if (!checked) next.delete(id);
      else if (!next.has(id)) next.set(id, row);
      if (next.size > limit) { setOverflow(true); return; }
    }
    setOverflow(false); setSelected(next);
    if (!next.size) setOnly(false);
  }
  const selection: BulkSelection = {
    has,
    check: row => <input type="checkbox" disabled={preview} aria-label={`选择交付 ${row.studentName} ${row.delivery.content}`}
      checked={has(row)} onChange={e => toggle([row], e.target.checked)} />,
    group: rows => <input type="checkbox" disabled={preview} aria-label={`选择学生 ${rows[0]!.studentName} 的 ${rows.length} 项交付`}
      checked={rows.every(has)} ref={el => { if (el) el.indeterminate = rows.some(has) && !rows.every(has); }} onChange={e => toggle(rows, e.target.checked)} />,
  };
  const chosen = useMemo(() => [...selected.values()], [selected]);
  const students = useMemo(() => new Set(chosen.map(r => r.delivery.studentId)), [chosen]);
  let hidden = selected.size;
  if (hidden && !only) for (const row of filtered) {
    if (has(row)) hidden--;
    if (!hidden) break;
  }
  const toolbar = <>
    <div className="academic-bulk-bar" role="group" aria-label="交付批量操作">
      <strong role="status">{selected.size ? `已选 ${students.size} 位学生 · ${selected.size} 项交付` : `勾选交付后批量操作，每批最多 ${limit} 项`}</strong>
      {!!hidden && !only && <span className="badge" data-tone="amber">含筛选外 {hidden} 项</span>}
      {!only && !assigning && <button type="button" className="text-action" disabled={preview || filtered.length === selected.size - hidden} onClick={() => toggle(filtered, true)}>全选筛选结果</button>}
      {!!selected.size && <>
        <button className="text-action" type="button" aria-pressed={only} onClick={() => setOnly(!only)}>{only ? '查看全部' : '仅看已选'}</button>
        <button className="text-action" type="button" onClick={clear}>清空选择</button>
      </>}
      <div className="biz-actions">
        <button className="button outline" type="button" disabled={!selected.size || preview} onClick={() => setAction('assign')}>批量派师</button>
        <button className="button outline" type="button" disabled={!selected.size || preview} onClick={() => setAction('deadline')}>批量设 DDL</button>
      </div>
    </div>
    {overflow && <p className="error-panel" role="alert">本次选择超过 {limit} 项，已保留原选择。请缩小筛选范围或逐项勾选。</p>}
    {only && <p className="biz-note">正在查看全部已选交付，暂不应用上方筛选条件。</p>}
    {action && <BulkDialog action={action} rows={chosen} all={all} close={reset => { setAction(undefined); if (reset) clear(); }} />}
  </>;
  return { selection, toolbar, only, rows: only ? all.filter(has) : filtered };
}

function BulkDialog({ action, rows, all, close }: { action: Action; rows: Row[]; all: Row[]; close: (reset: boolean) => void }) {
  const { api } = useWorkspace();
  const key = useKey();
  const cache = useQueryClient();
  const assigning = action === 'assign';
  const title = assigning ? '批量派师' : '批量调整交付 DDL';
  const [items] = useState(() => rows.map(({ delivery }) => ({ id: delivery.id, expectedVersion: delivery.version })));
  const [teacher, setTeacher] = useState<Teacher>();
  const [date, setDate] = useState('');
  const [reason, setReason] = useState('');
  const [review, setReview] = useState(false);
  const current = useMemo(() => new Map(all.map(r => [r.delivery.id, r.delivery])), [all]);
  const stale = ({ delivery: d }: Row) => {
    const latest = current.get(d.id);
    return !latest || latest.version !== d.version || latest.teacherBindingId !== d.teacherBindingId;
  };
  const changed = rows.some(stale);
  const other = assigning && rows.some(r => r.delivery.kind === 'other');
  const options = useQuery({ queryKey: [...key, 'bulk-teachers', items], enabled: assigning && !review && !changed && !other,
    retry: false, queryFn: async ({ signal }) => dataOrThrow(await api.POST('/academic/deliveries/bulk-assignment-options', { body: { items }, signal })) });
  const save = useSave(async () => {
    const body = { items, reason: reason.trim() };
    return assigning ? dataOrThrow(await api.POST('/academic/deliveries/bulk-assignments', { body: { ...body, teacherBindingId: teacher!.teacherBindingId } }))
      : dataOrThrow(await api.POST('/academic/deliveries/bulk-deadlines', { body: { ...body, deadline: date } }));
  });
  const dismiss = () => close(save.isSuccess);
  if (save.data) return <AcademicDialog title={`${title}完成`} pending={false} close={dismiss}>
    <p role="status">已更新 {save.data.updated} 项交付，{save.data.unchanged} 项无变化。{assigning ? `新教师：${teacher!.name}。` : `新 DDL：${date}。`}</p>
    <div className="biz-actions"><button type="button" className="biz-primary" onClick={dismiss}>完成</button></div>
  </AcademicDialog>;
  const error = save.isError ? save.error : options.error;
  const failed = error instanceof ApiFailure && [401, 403, 404, 409, 422].includes(error.status);
  const unknown = save.isError && (!(error instanceof ApiFailure) || error.status >= 500);
  const reload = () => { close(true); void cache.invalidateQueries({ queryKey: key }); };
  const candidates = options.data?.items ?? [];
  const ready = assigning ? !!teacher && options.isSuccess && candidates.some(t => t.teacherBindingId === teacher.teacherBindingId && t.name === teacher.name) : !!date;
  const unchanged = ({ delivery: d }: Row) => assigning ? d.teacherBindingId === teacher?.teacherBindingId : d.deadline === date;
  const count = ready ? rows.filter(row => !unchanged(row)).length : 0;
  const blocked = !count || !reason.trim() || changed || failed || save.blocked || other;
  return <AcademicDialog title={review ? `确认${title}` : title} wide pending={save.isPending} close={dismiss}>
    <div className="academic-bulk-dialog">
      <div className="page-heading"><strong>核对交付 · 共 {rows.length} 项</strong>{ready && <span className="badge" data-tone="blue">变更 {count} 项</span>}</div>
      <ol className="academic-bulk-review" aria-label="已选交付明细">
        {rows.map((row, i) => {
          const d = row.delivery;
          return <li key={d.id} data-stale={stale(row)}>
            <div><strong>{i + 1}. {row.studentName} · {kinds[d.kind]}</strong>　{d.content}
              <small>{d.target || '未填目标'} · {d.status || '未填状态'} · 版本 {d.version}</small>
              <details><summary>核对编号</summary>学生：{d.studentId}<br />交付：{d.id}{d.teacherBindingId && <><br />原教师绑定：{d.teacherBindingId}</>}</details>
            </div>
            <div>原教师：{row.teacherName || d.teacherBindingId || '未有效指派'}<br />原 DDL：{d.deadline || '未设置'}</div>
            <div>{stale(row) ? '记录已变化' : ready && (unchanged(row) ? '保持不变' : `→ ${assigning ? teacher!.name : date}`)}</div>
          </li>;
        })}
      </ol>
      {other && <Notice tone="warning">“其他”类交付不能派师。请取消勾选这些交付或先修改服务类别。</Notice>}
      {review ? <div className="academic-bulk-summary">
        <strong>{assigning ? `新教师：${teacher!.name}` : `新 DDL：${date}`}</strong>
        {assigning && <small>教师绑定：{teacher!.teacherBindingId}</small>}
        <p>调整原因：{reason.trim()}</p>
        <Notice tone="warning">{assigning ? '改派后原教师失去对应任务权限，新教师将收到任务通知。' : '按新日期计算截止提醒，保留原备注和历史记录。'}任一项校验未通过，整批不修改。</Notice>
      </div> : <form onSubmit={e => { e.preventDefault(); if (!blocked) setReview(true); }}>
        {assigning ? !other && !changed && !failed && (options.isPending ? <Loading>正在核对教师资格…</Loading> : options.isError ? <Failure error={options.error} retry={() => void options.refetch()} />
          : !candidates.length ? <Empty title="没有符合条件的教师">本部门暂无同时具备全部所选类别及专业资格的有效教师。请按类别或专业分批选择。</Empty>
          : <><Field label="新教师"><select required value={ready ? teacher?.teacherBindingId : ''} onChange={e => setTeacher(candidates.find(t => t.teacherBindingId === e.target.value))}>
            <option value="">请选择教师</option>
            {candidates.map(t => <option value={t.teacherBindingId} key={t.teacherBindingId}>{t.name} · {t.teacherBindingId}</option>)}
          </select></Field><small>仅列出本部门符合全部所选交付类别和专业要求的教师。</small></>)
          : <Field label="新 DDL"><input type="date" required min="0001-01-01" max="9999-12-31" value={date} onChange={e => setDate(e.target.value)} /></Field>}
        <Field label="调整原因"><textarea rows={3} required maxLength={500} value={reason} onChange={e => setReason(e.target.value)} placeholder="请填写变更原因，将逐项记入审计记录" /></Field>
        {ready && !count && <p role="status">所选交付均无需变更。</p>}
        <div className="biz-actions"><button type="button" className="button outline" onClick={dismiss}>取消</button>
          <button className="biz-primary" disabled={blocked}>下一步：核对变更</button></div>
      </form>}
      {(failed || save.isError || (changed && !save.isPending)) && <div className="error-panel" role="alert">
        {error != null && <p>{explain(error)}</p>}
        {unknown ? <p>提交结果未知。请先刷新并核对交付历史，不要重复提交。</p>
          : <p>{changed ? '所选交付已变更或不再可见。' : ''}{assigning && error instanceof ApiFailure && error.status === 404 ? '请检查交付范围及教师的当前专业和类别资格。' : ''}整批未修改，请重新核对。</p>}
        <button type="button" className="button outline" onClick={reload}>刷新并重新选择</button>
      </div>}
      {review && <div className="biz-actions">
        <button type="button" className="button outline" disabled={save.isPending || save.isError} onClick={() => setReview(false)}>返回修改</button>
        <button type="button" className="biz-primary" disabled={blocked || save.isError} onClick={() => save.submit()}>{save.isPending ? '正在提交…' : assigning ? '确认派师' : '确认调整 DDL'}</button>
      </div>}
    </div>
  </AcademicDialog>;
}
