import { useState, type FormEvent } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { Failure, Loading } from '../../ui/Feedback';
import { Deadline, Facts, TeachingDialog, Tickets, deliveryStage, field, kindName, useAppend, useOverview, useTask, type Schema } from './common';
import { AssignmentTable, LessonPanels, ProgressHistory } from './Lessons';
import { LessonRegistration } from './LessonRegistration';
import './teacher.css';

function AssignmentList({ data }: { data: Schema['B3Overview'] }) {
  const [kind, setKind] = useState('');
  const pending = new Map<string, number>();
  for (const item of data.pending) pending.set(item.kind, (pending.get(item.kind) ?? 0) + 1);
  const categories = new Map(data.categories.map(c => [c.kind, c.students]));
  // Overview counts cover the standard types; assignments can introduce more.
  const extra = new Map<string, Set<string>>();
  for (const d of data.assigned) {
    if (categories.has(d.kind)) continue;
    let students = extra.get(d.kind);
    if (!students) { students = new Set(); extra.set(d.kind, students); }
    if (d.studentId) students.add(d.studentId);
  }
  for (const [type, students] of extra) categories.set(type, students.size);
  const overdue = data.nearDeadline.filter(d => d.alert === 'overdue').length;
  const risks = kind ? data.nearDeadline.filter(d => d.kind === kind) : data.nearDeadline;
  return <>
    <LessonRegistration assignments={data.assigned} />
    <div className="teacher-metrics">
      <div><b>{String(data.pending.length).padStart(2, '0')}</b><span>待处理任务<small>共负责 {data.assigned.length} 项任务</small></span></div>
      <div><b>{String(data.nearDeadline.length).padStart(2, '0')}</b><span>临近 DDL<small>含已逾期 {overdue} 项</small></span></div>
      <PageLink to="/tickets"><b>{String(data.mentions.length).padStart(2, '0')}</b><span>@我的问题<small>来自教务与学管的协作</small></span></PageLink>
    </div>
    <div role="group" aria-label="负责学生人数" className="teach-categories">
      {Array.from(categories, ([type, count]) => <button type="button" key={type}
        aria-pressed={kind === type} aria-label={`查看${kindName(type)}任务`}
        onClick={() => setKind(kind === type ? '' : type)}>
        <strong>{kindName(type)}</strong><span><b>{count}</b> 位学生</span>
        <small>待处理任务 {pending.get(type) ?? 0} 项</small>
      </button>)}
    </div>
    {!!risks.length && <Notice tone="warning">
      <div className="teach-alerts"><strong>风险摘要（教务 / 学管 @我的问题 · {data.mentions.length} 条）</strong>
        <div>{risks.slice(0, 2).map(d => <PageLink key={d.id} to={`/teaching/tasks/${d.id}`}>
          · {d.studentName} · {d.content} {d.alert === 'overdue' ? '已逾期' : '临近截止'}（{d.deadline}）
        </PageLink>)}</div>
      </div>
    </Notice>}
    <div className="teach-dashboard">
      <AssignmentTable data={data} kind={kind} setKind={setKind} />
      <Panel title="@我的问题" actions={<PageLink to="/tickets">全部工单 →</PageLink>}><Tickets items={data.mentions} /></Panel>
    </div>
  </>;
}

export function Tasks() {
  const query = useOverview();
  const { session } = useWorkspace();
  return <div className="teacher-home">
    <PageTitle title={`${session.displayName}，今天的教学安排已就绪。`}>{session.departmentName} ｜ 仅显示本人名下学生，按服务类型分别统计人数</PageTitle>
    <QueryState query={query}>{data => <AssignmentList data={data} />}</QueryState>
  </div>;
}

const progressHints: Record<string, string> = {
  paper: '记录当前章节、完成字数及修改意见',
  portfolio: '记录作品集版本、已完成页数与修改要求',
  patent: '记录申请阶段、申报材料与办理进展',
  competition: '记录赛事名称、备赛阶段与作品提交情况',
  writing: '记录文书类型、当前版本与修订内容',
  interview: '记录面试轮次、训练表现与改进建议',
};

function ProgressFields({ task, disabled }: { task: Schema['B3Task']; disabled: boolean }) {
  const { delivery: d, progress } = task;
  const [percent, setPercent] = useState(String(progress[0]?.percent ?? ''));
  const valid = percent !== '' && Number.isInteger(Number(percent)) && Number(percent) >= 0 && Number(percent) <= 100;
  return <>
    <div className="teacher-percent">
      <span>{d.category || kindName(d.kind)} · 任务完成百分比</span><b>{valid ? `${percent}%` : '—'}</b>
      <progress max={100} value={valid ? Number(percent) : 0} aria-label="完成进度" />
    </div>
    <fieldset disabled={disabled}><legend className="sr-only">任务完成情况</legend>
      <label className="biz-field">完成百分比（%）<input name="percent" type="number" required min="0" max="100" step="1" value={percent} onChange={e => setPercent(e.target.value)} /></label>
      <label className="biz-field">内部进度说明<textarea name="description" required maxLength={2048} placeholder={progressHints[d.kind] ?? '记录本次指导内容、完成情况和待解决问题'} /></label>
      <label className="biz-field">学生可见进度<textarea name="serviceProgress" required maxLength={2048} placeholder="向学生说明本次完成情况，请勿包含内部说明" /></label>
    </fieldset>
    <p className="biz-note">每次更新会追加一条记录，不覆盖历史进度。</p>
    <button className="biz-primary" type="submit" disabled={disabled}>登记教学进度</button>
  </>;
}

function TaskProgress({ task }: { task: Schema['B3Task'] }) {
  const { delivery: d, progress } = task;
  const latest = progress[0];
  const overview = useOverview();
  const others = d.studentId && overview.isSuccess ? overview.data.assigned.filter(item => item.studentId === d.studentId && item.id !== d.id) : [];
  const [dialog, setDialog] = useState<'history' | 'edit'>();
  const { api, session } = useWorkspace();
  const action = useAppend();
  const canEdit = session.role === 'teacher' && !session.systemPreview && d.teacherId === session.userId;
  const close = () => setDialog(undefined);
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!canEdit) return;
    const f = new FormData(e.currentTarget);
    const body = { percent: Number(field(f, 'percent')), description: field(f, 'description'), serviceProgress: field(f, 'serviceProgress') };
    void action.run(async () => {
      const r = dataOrThrow(await api.POST('/teaching/tasks/{id}/progress', { params: { path: { id: d.id } }, body }));
      return `已登记教学进度，记录编号：${r.id}`;
    }, close);
  }
  return <section className="panel teacher-records">
    <div className="panel-heading">
      <h2>{overview.isSuccess ? `交付任务 × ${others.length + 1}` : '当前交付任务'}</h2>
      <button type="button" className="text-action" onClick={() => setDialog('history')}>查看历史进度 →</button>
    </div>
    <div className="teacher-scroll">
      <article className="teacher-assignment">
        <div>
          <b>{d.category || kindName(d.kind)}</b><span>当前阶段：{deliveryStage(d.status)}</span>
          {latest && <b>完成度：{latest.percent}%</b>}
          <button className="text-action" type="button" onClick={() => setDialog('history')}>查看附件</button>
        </div>
        <h3>· {d.content}</h3>
        <p>交付要求：{d.target || '未填写'}</p>
        {latest ? <dl>
          <dt>内部进度说明</dt><dd>{latest.description}</dd>
          <dt>学生可见进度</dt><dd>{latest.serviceProgress}</dd>
        </dl> : <p className="biz-note">尚未登记教学进度。</p>}
        <details><summary>任务与负责老师</summary><Facts rows={[[ '任务编号', d.id ], [ '负责老师', d.teacherId ?? '未分配' ]]} /></details>
      </article>
      {overview.isPending && <Loading>正在读取同一学生的其他任务…</Loading>}
      {overview.isError && <div>
        <p className="biz-note">无法核对同一学生的其他任务，当前仅展示本次交付。</p>
        <Failure error={overview.error} retry={() => void overview.refetch()} />
      </div>}
      {others.map(other => <article className="teacher-assignment" key={other.id}>
        <div><b>{other.category || kindName(other.kind)}</b><span>当前阶段：{deliveryStage(other.status)}</span><Deadline alert={other.alert} />
          <PageLink to={`/teaching/tasks/${other.id}`}>切换任务 →</PageLink>
        </div>
        <h3>· {other.content}</h3><p>交付要求：{other.target || '未填写'}</p>
      </article>)}
    </div>
    {dialog !== 'edit' && action.feedback}
    <footer>
      {d.kind === 'competition' && <PageLink to={`/competitions/${d.id}`}>查看竞赛进展</PageLink>}
      {d.kind === 'patent' && <PageLink to={`/patents/${d.id}`}>查看专利进展</PageLink>}
      <button type="button" className="biz-primary" disabled={!canEdit} onClick={() => setDialog('edit')}>调整进度</button>
    </footer>
    {dialog === 'history' && <TeachingDialog title="历史进度" onDismiss={close}><ProgressHistory task={task} /></TeachingDialog>}
    {dialog === 'edit' && <TeachingDialog title="学生成果情况调整" onDismiss={close}>
      <form className="teach-form teacher-editor teacher-progress-editor" onSubmit={submit}>
        <ProgressFields task={task} disabled={action.disabled || !canEdit} />
        {action.feedback}
      </form>
    </TeachingDialog>}
  </section>;
}

export function Task({ id }: { id: string }) {
  const query = useTask(id);
  return <div className="teacher-detail">
    <div className="page-heading"><PageTitle title="学生任务与授课记录">查看交付目标与历史材料，记录每一次授课进展。</PageTitle>
      <PageLink to="/teaching/tasks">返回我的教学任务</PageLink>
    </div>
    <QueryState query={query}>{task => {
      const d = task.delivery;
      return <>
        <section className="panel teacher-student">
          <div className="panel-heading">
            <h2>{d.studentName || '未填写姓名'}</h2>
            <strong>{d.category || kindName(d.kind)} · {deliveryStage(d.status)}</strong>
            <span>学生 ID：{d.studentId || '未填写'} · 班型：{d.classType || '未填写'}</span>
            <span>交付 DDL：{d.deadline ?? '未设置'} <Deadline alert={d.alert} /></span>
          </div>
          <Facts rows={[[ '学生专业', task.major ], [ '学生目标院校', task.targetSchool ], [ '交付内容', d.content ]]} />
        </section>
        <div className="teach-split">
          <TaskProgress task={task} />
          <LessonPanels task={task} />
        </div>
      </>;
    }}</QueryState>
  </div>;
}
