import { useState, type FormEvent } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, PageTitle, QueryState } from '../../ui/Business';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { Empty } from '../../ui/Feedback';
import { Completion, Deadline, ExternalLink, Facts, PageRows, TeachingDialog, deliveryStage, field, kindName, lessonKinds, safeUrl, useAppend, useOverview, useTask, type Schema } from './common';
import { FilePreview } from './Library';

// Keep the civil start date and local offset in the submitted RFC3339 timestamp.
// toISOString() would change the business day for classes near local midnight.
function classTime(value: string) {
  const date = new Date(value); const pad = (n: number) => String(n).padStart(2, '0');
  const civil = `${date.getFullYear()}-${pad(date.getMonth()+1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
  if (civil !== value || !Number.isFinite(date.getTime())) return undefined;
  const offset = -date.getTimezoneOffset(); const absolute = Math.abs(offset);
  return { instant: date.getTime(), stamp: `${civil}:00${offset < 0 ? '-' : '+'}${pad(Math.floor(absolute/60))}:${pad(absolute%60)}` };
}
const categoryKeys = Object.keys(lessonKinds) as (keyof typeof lessonKinds)[];
function NewLesson({ task, progress }: { task: Schema['B3Task']; progress: Schema['B3Progress'][] }) {
  const { api } = useWorkspace(); const action = useAppend(); const [warning, setWarning] = useState('');
  const [file, setFile] = useState<Schema['FileView'] | null>(null);
  const [waiting, setWaiting] = useState(false);
  const [open, setOpen] = useState(false);
  const [linkedId, setLinkedId] = useState('');
  const linked = progress.find(p => p.id === linkedId);
  const id = task.delivery.id;
  function close() { setOpen(false); setWarning(''); setFile(null); setWaiting(false); setLinkedId(''); }
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); const f = new FormData(e.currentTarget); setWarning('');
    const startValue = field(f, 'startedAt'); const start = classTime(startValue); const end = classTime(field(f, 'endedAt'));
    const occurredOn = field(f, 'occurredOn'); const units = field(f, 'units'); const progressId = field(f, 'progressId');
    const category = categoryKeys.find(k => k === field(f, 'category')); const inputUrl = field(f, 'proofUrl');
    if (!start || !end || end.instant <= start.instant || (end.instant - start.instant) % 60000 !== 0 || occurredOn !== startValue.slice(0,10)) { setWarning('结束时间须晚于开始时间，且业务日期须与开始时间的本地日期一致。请检查当地时区的有效整分钟时间。'); return; }
    if (!/^\d{1,4}(\.\d{1,4})?$/.test(units) || !/[1-9]/.test(units)) { setWarning('服务课时须为正数，整数和小数部分分别最多四位。'); return; }
    if (!category || !linked || linked.id !== progressId) { setWarning('请选择本人在本任务登记的进度及实际课时类别。'); return; }
    if (waiting) return;
    if ((!file && !inputUrl) || (inputUrl && !safeUrl(inputUrl))) { setWarning('请先完成私有凭证上传，或填写不含用户名和密码的可信 HTTP(S) 录屏链接。'); return; }
    const body: Schema['B3LessonInput'] = { occurredOn, startedAt: start.stamp, endedAt: end.stamp, units, category, progressId, ...(file && { proofFileId: file.id }), ...(inputUrl && { proofUrl: inputUrl }) };
    void action.run(async () => {
      const r = dataOrThrow(await api.POST('/teaching/tasks/{id}/lessons', { params: { path: { id } }, body }));
      return `已登记授课记录，记录编号：${r.id}`;
    }, close);
  }
  return <>
    {!open && action.feedback}
    <footer>
      {!progress.length && <span>请先在本任务登记一条本人的教学进度，再关联本次课程。</span>}
      <button type="button" className="biz-primary" disabled={!progress.length} onClick={() => setOpen(true)}>新增记录</button>
    </footer>
    {open && <TeachingDialog title="新增授课记录" onDismiss={close}>
      <form className="teach-form teacher-editor teacher-lesson-editor" onSubmit={submit}>
        <fieldset className="biz-fields" disabled={action.disabled}>
          <legend className="sr-only">授课时间与课时</legend>
          <label className="biz-field">业务日期<input name="occurredOn" type="date" required /></label>
          <label className="biz-field">服务课时<input type="text" name="units" required inputMode="decimal" maxLength={9} placeholder="如 1.50" /></label>
          <label className="biz-field">开始时间<input name="startedAt" type="datetime-local" required step="60" /></label>
          <label className="biz-field">结束时间<input name="endedAt" type="datetime-local" required step="60" /></label>
        </fieldset>
        <p className="biz-note">{Intl.DateTimeFormat().resolvedOptions().timeZone} · 业务日期须与开始日期一致，课时单独填写。</p>
        <fieldset className="biz-fields" disabled={action.disabled}>
          <legend className="sr-only">课程与成果</legend>
          <label className="biz-field">课时类别<select name="category" required defaultValue=""><option value="" disabled>选择本次实际类别</option>{categoryKeys.map(k => <option key={k} value={k}>{lessonKinds[k]}</option>)}</select></label>
          <label className="biz-field">关联教学进度<select name="progressId" required value={linked?.id ?? ''} onChange={e => setLinkedId(e.target.value)}><option value="" disabled>选择本任务的本人进度</option>{progress.map(p => <option key={p.id} value={p.id}>{p.percent}% · {p.createdAt.slice(0, 10)} · {p.serviceProgress}</option>)}</select></label>
          {linked && <div className="teacher-linked" aria-live="polite"><b>本次授课进展 · 学生可见</b><p>{linked.serviceProgress}</p></div>}
        </fieldset>
        <fieldset disabled={action.disabled} className="teacher-proof">
          <legend>授课凭证 · 至少提供一项</legend>
          <label className="biz-field">外部录屏链接<input name="proofUrl" type="url" maxLength={2048} placeholder="https://" /></label>
          <PrivateUpload label="私有课程凭证" purpose="task_evidence" resourceId={id} onReady={setFile} onPendingChange={setWaiting} disabled={action.disabled} />
        </fieldset>
        <p className="biz-note">仅填写可信链接，外部网站不受平台文件权限控制。提交后不可修改。</p>
        {waiting && <p className="biz-note">所选凭证尚未确认。请完成上传，或移除文件后仅使用录屏链接。</p>}
        <button type="submit" className="biz-primary" disabled={action.disabled || waiting}>登记授课记录</button>
        {warning && <p className="error-panel" role="alert">{warning}</p>}{action.feedback}
      </form>
    </TeachingDialog>}
  </>;
}

function LessonHistory({ task }: { task: Schema['B3Task'] }) {
  const progress = new Map(task.progress.map(p => [p.id, p]));
  return <div className="table-scroll teach-history"><table aria-label="授课记录">
    <thead><tr><th>授课日期</th><th>本次课时</th><th>授课记录 / 完成到哪一步</th><th>进度</th><th>课程录屏</th></tr></thead>
    <tbody>{task.lessons.map(l => {
      const linked = progress.get(l.progressId);
      const category = l.entryCategory ?? lessonKinds[l.category];
      return <tr key={l.id}>
        <td><time dateTime={l.occurredOn} title={l.occurredOn}>{l.occurredOn.slice(5)}</time>
          <details><summary>详情</summary><Facts rows={[[ '记录编号', l.id ], [ '授课日期', l.occurredOn ], [ '课时类别', category ], [ '授课教师', l.teacherId ], [ '关联进度编号', l.progressId ], [ '开始时间', l.startedAt ?? '未登记' ], [ '结束时间', l.endedAt ?? '未登记' ]]} /></details>
        </td>
        <td>{l.units} 课时<small>{l.minutes} 分钟</small></td>
        <td><span>{linked?.serviceProgress ?? '无可见进度'}</span><small>{category}{l.entryCategory && ' · 管理员代录'}</small></td>
        <td>{linked ? `${linked.percent}%` : '—'}</td>
        <td>{l.proofFileId && <DownloadFile id={l.proofFileId}>下载课程凭证</DownloadFile>}{l.proofUrl && <ExternalLink url={l.proofUrl}>查看录屏</ExternalLink>}{!l.proofFileId && !l.proofUrl && '—'}</td>
      </tr>;
    })}</tbody>
  </table></div>;
}

export function LessonPanels({ task }: { task: Schema['B3Task'] }) {
  const { session } = useWorkspace();
  const [all, setAll] = useState(false);
  const ownProgress = task.progress.filter(p => p.teacherId === session.userId);
  return <section className="panel teacher-records">
    <div className="panel-heading">
      <h2>授课记录与完成进度</h2>
      {!!task.lessons.length && <button className="text-action" type="button" onClick={() => setAll(true)}>全部记录 →</button>}
    </div>
    {task.lessons.length ? <LessonHistory task={task} /> : <p className="biz-note">本任务尚无授课记录。</p>}
    <NewLesson task={task} progress={ownProgress} />
    {all && <TeachingDialog title={`授课记录 · 共 ${task.lessons.length} 次`} onDismiss={() => setAll(false)}><LessonHistory task={task} /></TeachingDialog>}
  </section>;
}

export function ProgressHistory({ task }: { task: Schema['B3Task'] }) {
  const [previewId, setPreviewId] = useState('');
  const preview = task.materials.find(m => m.fileId === previewId);
  return <div className="teacher-snapshots">
    <div className="teacher-entries">
      {task.progress.length ? task.progress.map(p => <article key={p.id}>
        <h3><time dateTime={p.createdAt} title={p.createdAt}>{p.createdAt.slice(5, 10)}</time> · {p.percent}% · 内部进度说明</h3>
        <p>{p.description}</p>
        <details><summary>登记信息</summary><Facts rows={[[ '学生可见进度', p.serviceProgress ], [ '登记时间', p.createdAt ], [ '记录编号', p.id ], [ '登记教师', p.teacherId ]]} /></details>
      </article>) : <p className="biz-note">尚未登记教学进度。</p>}
    </div>
    <section>
      <div className="panel-heading"><h2>历史材料</h2><PageLink to="/teaching/resources">教师资料库</PageLink></div>
      {task.materials.length ? <ul className="teach-files">{task.materials.map((m, i) => <li key={`${m.fileId}-${i}`}>
        <div><DownloadFile id={m.fileId}>{m.title}<span aria-hidden="true"> ↓</span></DownloadFile><small>{kindName(m.category)}</small></div>
        <button type="button" className="text-action" aria-label={`预览 ${m.title}`} aria-haspopup="dialog" onClick={() => setPreviewId(m.fileId)}>预览</button>
      </li>)}</ul> : <p className="biz-note">任务下暂无已关联材料。</p>}
    </section>
    {preview && <FilePreview key={preview.fileId} item={preview} category={kindName(preview.category)} onDismiss={() => setPreviewId('')} />}
  </div>;
}

const queues = { pending: '待处理任务', nearDeadline: '临近 DDL', assigned: '全部负责的任务' };
type Queue = keyof typeof queues;
const queueKeys = Object.keys(queues) as Queue[];

export function AssignmentTable({ data, kind, setKind, onInspect }: {
  data: Schema['B3Overview']; kind: string; setKind: (kind: string) => void; onInspect?: (id: string) => void;
}) {
  const [queue, setQueue] = useState<Queue>(data.pending.length ? 'pending' : 'assigned');
  const [keyword, setKeyword] = useState('');
  const [deadline, setDeadline] = useState('');
  function resetFilters() {
    setKind('');
    setKeyword('');
    setDeadline('');
  }
  const types = new Set([...data.categories.map(c => c.kind), ...data.assigned.map(d => d.kind)]);
  const search = keyword.trim().toLowerCase();
  const rows = data[queue].filter(d => (!kind || d.kind === kind)
    && (!deadline || (deadline === 'unset' ? !d.deadline : d.alert === deadline))
    && (!search || [d.studentName, d.studentId, d.content, d.target, d.classType, d.id].some(v => v?.toLowerCase().includes(search))));
  return <section className="panel teacher-list" aria-label="我的教学任务">
    <div role="group" aria-label="任务范围" className="biz-tabs">
      {queueKeys.map(key => <button key={key} type="button" aria-pressed={queue === key} onClick={() => setQueue(key)}>
        {queues[key]} <span>{kind ? data[key].reduce((count, d) => d.kind === kind ? count + 1 : count, 0) : data[key].length}</span>
      </button>)}
    </div>
    <div className="biz-toolbar teacher-filters">
      <label>
        <svg aria-hidden="true" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8"><circle cx="12" cy="8" r="4.5" /><path d="M4 21v-2a8 7 0 0116 0v2" /></svg>
        <input type="search" placeholder="搜索学生 / 任务名称" aria-label="搜索学生或任务名称" value={keyword} onChange={e => setKeyword(e.target.value)} />
      </label>
      <select aria-label="筛选服务类型" value={kind} onChange={e => setKind(e.target.value)}>
        <option value="">类型：全部</option>{Array.from(types).map(k => <option key={k} value={k}>类型：{kindName(k)}</option>)}
      </select>
      <select aria-label="交付日期" value={deadline} onChange={e => setDeadline(e.target.value)}>
        <option value="">交付日期：全部</option><option value="near">临近 DDL</option><option value="overdue">已逾期</option><option value="unset">未设置</option>
      </select>
      {(kind || keyword || deadline) && <button type="button" className="text-action" onClick={resetFilters}>重置</button>}
    </div>
    {rows.length ? <PageRows key={JSON.stringify([queue, kind, keyword, deadline])} items={rows} size={4} unit="项任务">{page =>
      <div className="table-scroll"><table className="teach-tasks">
        <thead><tr><th>学生</th><th>任务名称</th><th>交付目标</th><th>当前阶段</th><th>DDL</th><th>状态</th><th>操作</th></tr></thead>
        <tbody>{page.map(d => <tr key={d.id}>
          <td>{d.studentName || '未填写'}
            {d.studentId && <small title={`档案编号：${d.studentId} · 班型：${d.classType || '未填写'}`}>{d.classType && `${d.classType} · `}{d.studentId}</small>}
          </td>
          <td>{onInspect ? <button type="button" aria-haspopup="dialog" onClick={() => onInspect(d.id)}>{d.content}</button> : <PageLink to={`/teaching/tasks/${d.id}`}>{d.content}</PageLink>}</td>
          <td>{d.target || '未填写'}</td><td>{kindName(d.kind)}{d.alert && ` · ${deliveryStage(d.status)}`}</td>
          <td data-alert={d.alert}>{d.deadline ?? '未设置'}</td>
          <td>{d.alert ? <Deadline alert={d.alert} /> : <span className="badge" data-tone="blue">{deliveryStage(d.status)}</span>}</td>
          <td><PageLink to={`/teaching/tasks/${d.id}`}>学生任务</PageLink></td>
        </tr>)}</tbody>
      </table></div>}
    </PageRows> : !data.assigned.length ? <Empty title="暂无负责的任务">教务分配任务后，可在这里查看学生与交付要求。</Empty>
      : <Empty title={kind || search || deadline ? '没有符合筛选条件的任务' : `暂无${queues[queue]}`}>
        {kind || search || deadline ? '请调整学生、服务类型或交付日期筛选。' : '当前没有需要处理的项目。'}
        <button className="text-action" type="button" onClick={() => { resetFilters(); setQueue('assigned'); }}>查看全部负责的任务 →</button>
      </Empty>}
    {!onInspect && <PageLink className="teacher-register" to="/teaching/lessons">按任务登记课程</PageLink>}
  </section>;
}

function TaskPreview({ id, onDismiss }: { id: string; onDismiss: () => void }) {
  const query = useTask(id);
  return <TeachingDialog drawer title="学生与任务信息" onDismiss={onDismiss}>
    <div className="teach-drawer-content teacher-inspect"><QueryState query={query}>{task => {
      const d = task.delivery;
      const latest = task.progress[0];
      return <>
        <div className="panel-heading"><h2>{d.studentName} · {kindName(d.kind)}任务</h2><Deadline alert={d.alert} /></div>
        <Facts rows={[
          [ '学生 / 专业', `${d.studentId || '未填写'} · ${task.major || '未填写'}` ],
          [ '目标院校', task.targetSchool ], [ '交付内容', d.content ], [ '交付 DDL', d.deadline ?? '未设置' ],
          [ '当前阶段', <div className="teacher-stage">{deliveryStage(d.status)}{latest && <Completion percent={latest.percent} />}</div> ],
          [ '交付要求', d.target ],
        ]} />
        <div className="panel-heading"><h2>历史进度时间线</h2><span>共 {task.progress.length} 次记录</span></div>
        <ProgressHistory task={task} />
        <div className="panel-heading"><h2>授课记录</h2><span>共 {task.lessons.length} 次授课</span></div>
        {task.lessons.length ? <LessonHistory task={task} /> : <p className="biz-note">本任务尚无授课记录。</p>}
      </>;
    }}</QueryState></div>
    <footer className="teach-submit"><span>成果与历史材料仅授权成员可见</span>
      <button type="button" className="button outline" onClick={onDismiss}>收起抽屉</button>
      {query.isSuccess && <PageLink className="biz-primary" to={`/teaching/tasks/${id}`}>更新课程与成果</PageLink>}
    </footer>
  </TeachingDialog>;
}

export function Lessons() {
  const query = useOverview();
  const [id, setId] = useState('');
  const [kind, setKind] = useState('');
  return <div className="teacher-center">
    <div className="page-heading"><PageTitle title="学生任务与授课记录">点击任务名称查看历史材料，进入学生任务登记授课进展。</PageTitle>
      <PageLink to="/teaching/tasks">返回我的教学任务</PageLink>
    </div>
    <QueryState query={query}>{data => <>
      <AssignmentTable data={data} kind={kind} setKind={setKind} onInspect={setId} />
      {id && data.assigned.some(d => d.id === id) && <TaskPreview id={id} onDismiss={() => setId('')} />}
    </>}</QueryState>
  </div>;
}
