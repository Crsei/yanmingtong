import { useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Panel } from '../../ui/Business';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { CaseEditor, draftFrom, reconcile, saveProgress, type Draft } from './CaseEditor';
import { accessLost, artifact, goals, names, paths, patentTypes, readCase, routes, statuses, type CaseView, type Kind, type Staff } from './model';
import { CaseList } from './CaseList';
import './cases.css';

export default function Screen({ screen, id }: { screen: string; id?: string }) {
  const { session } = useWorkspace();
  if (session.role !== 'academic' && session.role !== 'teacher') return <p role="alert">当前身份不可管理竞赛或专利。</p>;
  if (screen === 'competitions' || screen === 'patents') {
    const kind = screen === 'competitions' ? 'competition' : 'patent';
    return <CaseList key={`${session.bindingId}:${screen}`} role={session.role} kind={kind} preview={view => <CaseFacts view={view} kind={kind} />} />;
  }
  if (id && (screen === 'competition' || screen === 'patent')) return <CaseDetail key={`${session.bindingId}:${screen}:${id}`} role={session.role} kind={screen} id={id}/>;
  return <p role="alert">案件地址无效。</p>;
}

function CaseFacts({ view, kind, action }: { view: CaseView; kind: Kind; action?: ReactNode }) {
  const { session } = useWorkspace();
  const { delivery, record } = view;
  const safe = record?.resultUrl && artifact(record.resultUrl);
  const teacher = session.role === 'teacher';
  const student = record?.studentName || delivery.studentName;
  const classType = record?.classType || delivery.classType;
  return <div className="case-summary">
    <Panel title={delivery.content} actions={<span className="badge" data-tone="blue">{delivery.status || '未登记'}</span>}>
      <div className="case-student">
        {student && <strong>{student}</strong>}
        {(teacher || record) && <span>班型：{classType || (teacher ? '未填写' : '未登记')}</span>}
        <span>负责老师：{delivery.teacherId === session.userId ? session.displayName : delivery.teacherId ?? '未分配'}</span>
      </div>
      {teacher && <p className="biz-note">学生档案编号：{delivery.studentId}</p>}
      <dl className="case-requirements">
        <div><dt>合同交付要求</dt><dd>{delivery.target || '未登记'}</dd></div>
        <div><dt>交付期限</dt><dd>{delivery.deadline || '未设置'} {delivery.alert && <span className="badge" data-tone={delivery.alert === 'overdue' ? 'red' : 'amber'}>{delivery.alert === 'overdue' ? '已逾期' : delivery.alert === 'near' ? '临近期限' : delivery.alert}</span>}</dd></div>
      </dl>
      {record && <dl className="case-attribution">{'authors' in record ?
        <div><dt>作者排序</dt><dd><ol>{record.authors.map((name, i) => <li key={i}>{name}</li>)}</ol></dd></div>
        : <><div><dt>权利人排序</dt><dd><ol>{record.holders.map((name, i) => <li key={i}>{name}</li>)}</ol></dd></div>
          <div><dt>发明人排序</dt><dd><ol>{record.inventors.map((name, i) => <li key={i}>{name}</li>)}</ol></dd></div></>}</dl>}
      <div className="biz-actions">
        {teacher ? <PageLink to={`/teaching/tasks/${delivery.id}`}>查看授课任务</PageLink>
          : <><PageLink to={`/academic/deliveries/${delivery.id}`}>查看交付要求</PageLink>
            {delivery.studentId && <PageLink to={`/students/${delivery.studentId}/360`}>查看学生档案</PageLink>}</>}
        {safe ? <a href={safe} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">打开成果（外部链接）</a>
          : record?.resultUrl ? <span>链接格式不安全，已停止打开</span> : record && <span>成果链接未登记</span>}
      </div>
    </Panel>
    <Panel title={`当前${names[kind]}进度`} actions={record && <span className="case-version">版本 {record.version}</span>}>
      {record ? <>
        <div className="case-meter"><span>完成百分比</span><strong>{record.percent}%</strong>
          <progress aria-label={`${names[kind]}交付进度`} value={record.percent} max={100} /></div>
        <dl className="case-status">{'authors' in record ? <>
          <div><dt>竞赛类型</dt><dd>{record.competitionType}</dd></div>
          <div><dt>报名状态</dt><dd>{record.registration}</dd></div>
          <div><dt>获奖状态</dt><dd>{record.award}</dd></div>
        </> : <>
          <div><dt>专利类型</dt><dd>{patentTypes[record.patentType]}</dd></div>
          <div><dt>办理目标</dt><dd>{goals[record.goal]}</dd></div>
          <div><dt>办理路径</dt><dd>{paths[record.path]}</dd></div>
          <div><dt>办理节点</dt><dd><span className="badge" data-tone={record.status === 'granted' ? 'green' : 'blue'}>{statuses[record.status]}</span></dd></div>
        </>}</dl>
      </> : <Empty title="尚未登记案件进度">交付已确认，首次登记后可向关联学生发送提醒。</Empty>}
      {kind === 'patent' && <p className="biz-note">专利代理费由财务单独核验，办理节点不会更改付款记录。</p>}
      {action}
    </Panel>
  </div>;
}

function EditDialog({ name, busy, cancel, children }: { name: string; busy: boolean; cancel: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return <dialog className="case-dialog" ref={ref} aria-label={`编辑${name}进度`} onCancel={e => { e.preventDefault(); if (!busy) cancel(); }}>
    {children}
  </dialog>;
}

function CaseDetail({ kind, id, role }: { kind: Kind; id: string; role: Staff }) {
  const { api, session } = useWorkspace();
  const client = useQueryClient();
  const q = useQuery({ queryKey: ['portal', 'cases', session.bindingId, role, kind, id], queryFn: ({ signal }) => readCase(api, role, kind, id, signal), gcTime: 0, refetchOnMount: 'always' });
  const [editing, setEditing] = useState<{ base: Draft; draft: Draft } | null>(null);
  const [busy, setBusy] = useState(false), lock = useRef(false);
  const [issue, setIssue] = useState(''), [notice, setNotice] = useState('');
  const [review, setReview] = useState(false), [denied, setDenied] = useState<ApiFailure | null>(null);
  const name = names[kind], view = q.isFetchedAfterMount && !q.isError ? q.data : undefined;
  const versionChanged = !!editing && !!view && editing.draft.expectedVersion !== (view.record?.version ?? 0);
  async function save(body: Parameters<typeof saveProgress>[2]) {
    if (lock.current || !view || review || versionChanged) return;
    lock.current = true; setBusy(true); setIssue(''); setNotice('');
    try {
      const receipt = await saveProgress(api, id, body);
      setEditing(null); setNotice(`${name}进度已保存，版本 ${receipt.version}。`);
      await client.invalidateQueries({ queryKey: ['portal'] });
    } catch (e) {
      if (accessLost(e)) { setDenied(e); setEditing(null); }
      else if (!(e instanceof ApiFailure) || e.status >= 500 || e.problem.code === 'case_changed') {
        setReview(true); setIssue(`${explain(e)} 请核对服务器当前记录；草稿已保留。`); await q.refetch();
      } else setIssue(explain(e));
    } finally { lock.current = false; setBusy(false); }
  }
  function cancel() { setEditing(null); setIssue(''); setReview(false); }
  return <section className="biz-page case-detail"><div className="page-heading">
    <PageTitle title={`${name}详情`}/><PageLink className="text-action" to={routes[kind]}>返回{name}交付</PageLink>
  </div>
    {notice && <p className="case-receipt" role="status">{notice}</p>}
    {denied ? <Failure error={denied}/> : q.isError ? <Failure error={q.error} retry={() => void q.refetch()}/> : !view ? <Loading/> : <>
      <CaseFacts view={view} kind={kind} action={<button className="biz-primary" disabled={busy || q.isFetching} onClick={() => {
        const base = draftFrom(view); setEditing({ base, draft: base }); setIssue(''); setNotice('');
      }}>{view.record ? '修改' : '登记'}{name}进度</button>}/>
      {editing && <EditDialog name={name} busy={busy} cancel={cancel}>
        <header className="case-edit-title">
          <strong>{view.delivery.content}</strong>
          <p>{[view.record?.studentName || view.delivery.studentName, view.record?.classType || view.delivery.classType, view.delivery.deadline && `交付 DDL：${view.delivery.deadline}`].filter(Boolean).join(' / ')}</p>
          {role === 'teacher' && <p>学生档案编号：{view.delivery.studentId}</p>}
        </header>
        {issue && <p role="alert" className="error-panel">{issue}</p>}
        {(versionChanged || review) && <aside className="case-review"><CaseFacts view={view} kind={kind}/><p>请比较上方服务端事实和下方草稿。核对后只保留您改过的字段，未编辑的字段以及既有专利的类型、目标、路径均以当前记录为准。</p>
        <button type="button" className="button outline" disabled={busy || q.isFetching} onClick={() => {
          const current = draftFrom(view);
          setEditing({ base: current, draft: reconcile(editing.base, editing.draft, current) }); setReview(false); setIssue('');
        }}>已核对当前版本，保留草稿</button></aside>}
        <CaseEditor kind={kind} draft={editing.draft} setDraft={draft => setEditing({ base: editing.base, draft })} busy={busy} blocked={versionChanged || review} save={save} cancel={cancel}/>
      </EditDialog>}
      {view.record && <Reminder kind={kind} id={id} student={view.record.studentName} deny={setDenied}/>}
    </>}
  </section>;
}

function Reminder({ kind, id, student, deny }: { kind: Kind; id: string; student: string; deny: (e: ApiFailure) => void }) {
  const { api } = useWorkspace();
  const client = useQueryClient();
  const [body, setBody] = useState(''), [notice, setNotice] = useState(''), [error, setError] = useState('');
  const [busy, setBusy] = useState(false), [unknown, setUnknown] = useState(false), lock = useRef(false);
  async function send(e: FormEvent) {
    e.preventDefault();
    if (!body.trim() || unknown || lock.current) return;
    setBusy(true); lock.current = true; setError(''); setNotice('');
    try {
      const opts = { params: { path: { id } }, body: { body: body.trim() } };
      const receipt = dataOrThrow(kind === 'competition' ? await api.POST('/competitions/{id}/reminders', opts) : await api.POST('/patents/{id}/reminders', opts));
      setBody(''); setNotice(`已登记学生提醒，消息 ${receipt.count} 条。`);
      await client.invalidateQueries({ queryKey: ['inbox'] });
    } catch (cause) {
      if (accessLost(cause)) deny(cause);
      else {
        const uncertain = !(cause instanceof ApiFailure) || cause.status >= 500;
        setError(uncertain ? '发送结果未确认，请先与关联学生核对，避免重复提醒。' : explain(cause)); setUnknown(uncertain);
      }
    } finally { setBusy(false); lock.current = false; }
  }
  return <Panel title="学生提醒"><form className="case-reminder" onSubmit={send}>
    <p>接收人：{student}（本交付关联学生）</p><label className="biz-field">提醒内容<textarea rows={3} maxLength={2048} required disabled={busy} value={body} onChange={e => { setBody(e.target.value); setNotice(''); }}/></label>
    {notice && <p role="status">{notice}</p>}{error && <p role="alert">{error}</p>}
    {unknown && <button type="button" className="button outline" onClick={() => { setUnknown(false); setError(''); }}>已核对，重新准备提醒</button>}
    <button className="biz-primary" disabled={busy || unknown || !body.trim()}>发送学生提醒</button>
  </form></Panel>;
}
