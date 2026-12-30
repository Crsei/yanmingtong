import { RecordingPassword } from '../../ui/RecordingPassword';
import { useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, PageTitle, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Completion, Deadline, ExternalLink, Facts, PageRows, TeachingDialog, deliveryStage, kindName, lessonKinds, useOverview, useTask, type Schema } from './common';
import { FilePreview } from './Library';
import { LessonRegistration, lessonUnits } from './LessonRegistration';
import NonHourlyRecords from './NonHourlyRecords';

function LessonHistory({ task }: { task: Schema['B3Task'] }) {
  const { session } = useWorkspace();
  const [screenshot, setScreenshot] = useState('');
  const progress = new Map(task.progress.map(p => [p.id, p]));
  return <><div className="table-scroll teach-history"><table aria-label="授课记录">
    <thead><tr><th>授课日期</th><th>本次课时</th><th>授课内容与进度</th><th>进度</th><th>本人费用</th><th>录屏、附件与截图</th></tr></thead>
    <tbody>{task.lessons.map(l => {
      const linked = progress.get(l.progressId);
      const category = l.entryCategory ?? lessonKinds[l.category] ?? kindName(l.category);
      const source = l.adminEntered ? '管理员代录' : l.teacherId === session.userId ? '本人登记' : '教师登记';
      const quote = l.teacherId === session.userId ? l.quote : undefined;
      return <tr key={l.id}>
        <td><time dateTime={l.occurredOn} title={l.occurredOn}>{l.occurredOn.slice(5)}</time>
          <details><summary>详情</summary><Facts rows={[[ '记录编号', l.id ], [ '授课日期', l.occurredOn ], [ '课程类别', category ], [ '登记来源', source ], [ '开始时间', l.startedAt ?? '未登记' ], [ '结束时间', l.endedAt ?? '未登记' ]]} /></details>
        </td>
        <td>{lessonUnits(l.units)} {quote?.manualHours ? '小时' : '课时'}<small>{l.minutes} 分钟</small></td>
        <td><span>{linked?.description || linked?.serviceProgress || '未记录课程内容'}</span><small>{category} · {source}</small>
          {linked?.serviceProgress && <small>学生可见：{linked.serviceProgress}</small>}
          {l.remark && <small className="teacher-lesson-remark">内部备注：{l.remark}</small>}
        </td>
        <td>{linked ? `${linked.percent}%` : '—'}</td>
        <td>{quote?.amount != null ? <>{quote.amount} {quote.currency}<small>单价 {quote.rate ?? '待核定'} / {quote.manualHours ? '小时' : '课时'}</small></> : quote?.message ?? (l.teacherId === session.userId ? '待核定' : '—')}</td>
        <td>{l.proofFileId && <DownloadFile id={l.proofFileId}>下载课程凭证</DownloadFile>}{l.proofUrl && <ExternalLink url={l.proofUrl}>查看录屏</ExternalLink>}
          {l.hasProofPassword && <RecordingPassword lessonId={l.id} />}
          {!l.proofFileId && !l.proofUrl && <small>录屏或附件：未提供</small>}
          {l.attendanceFileId ? <button type="button" className="text-action" aria-haspopup="dialog" onClick={() => setScreenshot(l.attendanceFileId!)}>查看参会时间截图</button>
            : <small>参会时间截图：未提供</small>}
        </td>
      </tr>;
    })}</tbody>
  </table></div>
    {screenshot && <FilePreview item={{ fileId: screenshot, title: '参会时间截图' }} category="参会时间截图" onDismiss={() => setScreenshot('')} />}
  </>;
}

export function LessonPanels({ task }: { task: Schema['B3Task'] }) {
  const [all, setAll] = useState(false);
  return <section className="panel teacher-records">
    <div className="panel-heading">
      <h2>授课记录与完成进度</h2>
      {!!task.lessons.length && <button className="text-action" type="button" onClick={() => setAll(true)}>全部记录 →</button>}
    </div>
    {task.lessons.length ? <LessonHistory task={task} /> : <p className="biz-note">本任务尚无授课记录。</p>}
    <LessonRegistration task={task} label="新增记录" />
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
          <td>{d.target || '未填写'}</td><td>{d.category || kindName(d.kind)}{d.alert && ` · ${deliveryStage(d.status)}`}</td>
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
        <div className="panel-heading"><h2>{d.studentName} · {d.category || kindName(d.kind)}任务</h2><Deadline alert={d.alert} /></div>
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
    <div className="page-heading"><PageTitle title="学生任务与授课记录">直接登记本次授课，或点击任务名称查看历史记录与材料。</PageTitle>
      <PageLink to="/teaching/tasks">返回我的教学任务</PageLink>
    </div>
    <NonHourlyRecords />
    <QueryState query={query}>{data => <>
      <LessonRegistration assignments={data.assigned} />
      <AssignmentTable data={data} kind={kind} setKind={setKind} onInspect={setId} />
      {id && data.assigned.some(d => d.id === id) && <TaskPreview id={id} onDismiss={() => setId('')} />}
    </>}</QueryState>
  </div>;
}
