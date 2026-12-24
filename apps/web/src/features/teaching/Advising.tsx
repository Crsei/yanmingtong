import { useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { useRouter } from '@tanstack/react-router';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { isReportableRiskLevel, reportableRiskLevels, weeklyRiskLabels } from '../../lib/weekly-risk';
import { PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Metrics, Notice } from '../../ui/Design';
import { Completion, Deadline, ExternalLink, Facts, PageRows, TeachingDialog, Tickets, deliveryStage, field, kindName, useAppend, useRoster, type Schema } from './common';
import { AdvisingEnrollment, AdvisingPlanActions } from './AdvisingActions';
import { LessonLedger } from './LessonLedger';
import StudentLogin from './StudentLogin';
import './advising.css';

type Plan = Schema['B3Advisee'];
const columns = ['院校 / 目标去向', '负责老师', '当前交付', '教师最新进度', '最近联系', 'DDL 风险'] as const;
const filters = { name: '', scope: '', cohort: '', level: '', risk: '' };
const sectionNames = ['档案', '成果与目标', '交付进度', '跟进记录'] as const;
type Section = typeof sectionNames[number];

const weeklyFields = { contactResult: '联系结果', output: '学生实际产出', feedback: '学生反馈', teacherProgress: '教师最新进度', issue: '当前问题' };
const weeklyKeys = Object.keys(weeklyFields) as (keyof typeof weeklyFields)[];
function riskOf(plan: Plan) {
  if (plan.deliveries.some(d => d.alert === 'overdue')) return 'overdue';
  if (plan.deliveries.some(d => d.alert === 'near')) return 'near';
  return '';
}

function summarize(plans: Plan[]) {
  const students = new Set<string>(), assigned = new Set<string>(), contacted = new Set<string>();
  const alerts = new Map<string, string>();
  for (const plan of plans) {
    const id = plan.studentId;
    students.add(id);
    if (plan.assignedToMe) {
      assigned.add(id);
      if (plan.followUps.length) contacted.add(id);
    }
    const risk = riskOf(plan);
    if (risk && alerts.get(id) !== 'overdue') alerts.set(id, risk);
  }
  let overdue = 0;
  for (const alert of alerts.values()) if (alert === 'overdue') overdue++;
  const rate = assigned.size ? Math.round(contacted.size / assigned.size * 100) : 0;
  return [
    { label: '名下学生', value: assigned.size, note: '本人负责' },
    { label: '可见学生', value: students.size, note: `共 ${plans.length} 份规划` },
    { label: '已登记跟进', value: contacted.size, note: <>名下累计{assigned.size > 0 && <> {rate}%<progress max={100} value={rate} aria-label="名下累计跟进率" /></>}</>, tone: 'blue' as const },
    { label: '风险学生', value: alerts.size, note: `临近 DDL ${alerts.size - overdue} · 逾期 ${overdue}`, tone: 'red' as const },
  ];
}

function RosterHeader() {
  return <div className="page-heading">
    <PageTitle title="我的专业学生">仅显示本专业或本人名下学生 ｜ 同一学生的不同签约规划分行展示</PageTitle>
    <PageLink className="advisor-send-link" to="/advising/messages">发送学生通知</PageLink>
  </div>;
}

function RosterList({ items }: { items: Plan[] }) {
  const metrics = useMemo(() => summarize(items), [items]);
  const [filter, setFilter] = useState(filters);
  const [hidden, setHidden] = useState<string[]>([]);
  const keyword = filter.name.trim().toLowerCase();
  const rows = items.filter(p => (!filter.scope || p.assignedToMe === (filter.scope === 'named'))
    && (!filter.cohort || p.cohort === filter.cohort) && (!filter.level || p.level === filter.level)
    && (!filter.risk || (riskOf(p) || 'none') === filter.risk)
    && (!keyword || [p.name, p.studentId, p.schoolMajor, p.major, p.targetSchool].some(value => value.toLowerCase().includes(keyword))));
  return <>
    <Metrics items={metrics} />
    <AdvisingEnrollment />
    <Notice>本人负责的学生可在「学生详情」中开通登录账号、完善升学档案，也可登记周跟进和发送通知。建档、新增派师分别以当前岗位授权为准。同专业其他学生只读，不能认领、转移或代办。</Notice>
    <section className="panel advisor-list" aria-label="学生与规划">
      <div className="biz-toolbar teach-filter">
        <input type="search" aria-label="学生姓名或入学编号" placeholder="学生 / 编号 / 院校" value={filter.name} onChange={e => setFilter({ ...filter, name: e.target.value })} />
        {(['cohort', 'level'] as const).map(key => <select key={key} aria-label={key === 'cohort' ? '届别' : '层次'} value={filter[key]} onChange={e => setFilter({ ...filter, [key]: e.target.value })}>
          <option value="">{key === 'cohort' ? '全部届别' : '全部层次'}</option>
          {Array.from(new Set(items.map(p => p[key]).filter(Boolean))).map(v => <option key={v}>{v}</option>)}
        </select>)}
        <select aria-label="负责关系" value={filter.scope} onChange={e => setFilter({ ...filter, scope: e.target.value })}>
          <option value="">全部可见</option><option value="named">本人负责</option><option value="major">同专业只读</option>
        </select>
        <select aria-label="DDL 风险" value={filter.risk} onChange={e => setFilter({ ...filter, risk: e.target.value })}>
          <option value="">全部风险</option><option value="near">临近 DDL</option><option value="overdue">已逾期</option><option value="none">无预警</option>
        </select>
        <button type="button" className="text-action" onClick={() => setFilter(filters)}>重置</button>
        <details className="teach-columns"><summary><svg width="13" height="13" viewBox="0 0 12 12" fill="currentColor" aria-hidden="true"><path d="M1 0h4v3H1zm6 0h4v3H7zM1 4.5h4v3H1zm6 0h4v3H7zM1 9h4v3H1zm6 0h4v3H7z"/></svg>列设置</summary><div>
          {columns.map(c => <label key={c}><input type="checkbox" aria-label={`显示${c}列`} checked={!hidden.includes(c)}
            onChange={e => setHidden(e.target.checked ? hidden.filter(v => v !== c) : [...hidden, c])} />{c}</label>)}
        </div></details>
      </div>
      {rows.length ? <PageRows key={JSON.stringify(filter)} items={rows} size={4} unit="份规划">{page =>
        <div className="table-scroll"><table className="teach-roster">
          <thead><tr><th>编号 / 学生</th>{columns.map(c => !hidden.includes(c) && <th key={c}>{c}</th>)}<th>操作</th></tr></thead>
          <tbody>{page.map(p => {
            const url = `/advising/students/${p.studentId}/followups`;
            const risk = riskOf(p), latest = p.followUps[0], progress = p.latestProgress;
            const delivery = p.deliveries.find(d => d.alert === risk) ?? p.deliveries[0];
            return <tr key={p.leadId} data-alert={risk}>
              <td><PageLink className="teach-student" to={url}>{p.name}</PageLink><small><span className="advisor-code" title={p.studentId}>{p.studentId}</span>{p.major && ` · ${p.major}`}</small></td>
              {!hidden.includes(columns[0]) && <td><span className="teach-brief" title={p.schoolMajor}>{p.schoolMajor || '未填写'}</span><small>{p.targetSchool && `→ ${p.targetSchool}`} {p.level}</small></td>}
              {!hidden.includes(columns[1]) && <td><span className="advisor-code" title={delivery?.teacherId}>{delivery?.teacherId || '未分配'}</span><small>{p.assignedToMe ? '本人负责' : '同专业只读'}</small></td>}
              {!hidden.includes(columns[2]) && <td><span className="teach-brief" title={delivery?.content}>{delivery?.content ?? '尚无交付'}</span>{delivery && <small>{delivery.deadline && `${delivery.deadline} · `}共 {p.deliveries.length} 项</small>}</td>}
              {!hidden.includes(columns[3]) && <td>{progress ? <div className="advisor-progress"><span title={progress.serviceProgress}>{progress.serviceProgress}</span><Completion percent={progress.percent} /></div> : '未登记'}</td>}
              {!hidden.includes(columns[4]) && <td>{latest ? <>{latest.occurredOn}<small>{weeklyRiskLabels[latest.riskLevel]}</small></> : '未登记'}</td>}
              {!hidden.includes(columns[5]) && <td>{risk ? <Deadline alert={risk} /> : <span className="badge" data-tone="green">正常</span>}</td>}
              <td><PageLink to={`${url}?section=profile`}>学生详情</PageLink><small><PageLink to={url}>查看规划与周跟进</PageLink></small></td>
            </tr>;
          })}</tbody>
        </table></div>}
      </PageRows> : <Empty title="没有符合条件的学生">可调整筛选，或请教务核对当前分配。</Empty>}
    </section>
  </>;
}

export function Roster() {
  const query = useRoster();
  return <div className="advisor-roster"><RosterHeader /><QueryState query={query}>{({ items }) => <RosterList items={items} />}</QueryState></div>;
}

function Outcomes({ plan }: { plan: Plan }) {
  const outcomes = new Map(plan.outcomes.map(o => [o.deliveryId, o]));
  const deliveries = new Map(plan.deliveries.map(d => [d.id, d]));
  const ids = new Set([...deliveries.keys(), ...outcomes.keys()]);
  if (!ids.size) return <p className="biz-note">尚未登记交付目标和成果。</p>;
  return <div className="table-scroll"><table>
    <thead><tr><th>成果类型</th><th>合同成果目标</th><th>教师最新成果</th><th>完成进度</th></tr></thead>
    <tbody>{Array.from(ids, id => {
      const delivery = deliveries.get(id), outcome = outcomes.get(id);
      return <tr key={id}>
        <td>{kindName(outcome?.kind ?? delivery!.kind)}</td><td>{delivery?.target || '未填写'}</td>
        <td>{outcome ? <>{outcome.status}<small>{outcome.attribution}</small>{outcome.resultUrl && <ExternalLink url={outcome.resultUrl}>查看成果</ExternalLink>}</> : '尚未登记成果'}</td>
        <td>{outcome ? <Completion percent={outcome.percent} /> : '—'}</td>
      </tr>;
    })}</tbody>
  </table></div>;
}

function PlanDetails({ plan, section }: { plan: Plan; section: Section }) {
  const progress = plan.latestProgress;
  if (section === '档案') return <><Panel title="升学档案" actions={<span className="advisor-readonly">{plan.assignedToMe ? '本人负责 · 可完善档案' : '同专业只读'}</span>}>
    <Facts rows={[
      ['入学编号 / 学生', `${plan.studentId} · ${plan.name}`],
      ['院校 / 层次', `${plan.schoolMajor || '未填写'} / ${plan.level || '未填写'}`],
      ['目标 / 去向', `${plan.targetSchool || '未填写'} / ${plan.destination || '未填写'}`],
      ['入学时间 / 届别', `${plan.entryDate || '未填写'} / ${plan.cohort || '未填写'}`],
      ['班型 / 专业', `${plan.classType || '未填写'} / ${plan.major || '未填写'}`],
      ['规划编号', plan.leadId],
    ]} />
  </Panel>{plan.assignedToMe && <AdvisingPlanActions planId={plan.leadId} mode="profile" />}</>;
  if (section === '成果与目标') return <section className="panel advisor-outcomes" aria-label="成果与目标"><Outcomes plan={plan} /></section>;
  return <section className="advisor-deliveries">
    <div className="panel-heading"><h2>当前交付 · {plan.deliveries.length} 项</h2>
      {plan.assignedToMe && <PageLink className="biz-primary" to={`/tickets?student=${plan.studentId}`}>发起协同</PageLink>}
    </div>
    {plan.deliveries.length ? <div className="table-scroll"><table>
      <thead><tr><th>交付内容</th><th>DDL</th><th>状态</th><th>负责老师编号</th><th>交付目标</th></tr></thead>
      <tbody>{plan.deliveries.map(d => <tr key={d.id}>
        <td>{d.content}<small>{kindName(d.kind)}</small></td><td>{d.deadline ?? '未设置'}<Deadline alert={d.alert} /></td>
        <td><span className="badge" data-tone={d.status ? 'blue' : undefined}>{deliveryStage(d.status)}</span></td>
        <td>{d.teacherId ?? '未分配'}</td><td>{d.target || '未填写'}</td>
      </tr>)}</tbody>
    </table></div> : <p className="biz-note">尚未登记交付项目。</p>}
    {plan.assignedToMe && <AdvisingPlanActions planId={plan.leadId} mode="assignment" />}
    <Panel title="教师最新进度" actions={progress && <span className="advisor-readonly">{progress.percent}%</span>}>
      {progress ? <>
        <Facts rows={[['学生可见进度', progress.serviceProgress]]} />
        <Completion percent={progress.percent} />
        <Facts rows={[['内部进度说明', progress.description], ['记录时间', progress.createdAt]]} />
      </> : <p className="biz-note">尚无教学进度。</p>}
    </Panel>
    {plan.assignedToMe && <LessonLedger planId={plan.leadId} />}
  </section>;
}

function StudentDetails({ student, plans }: { student: Plan; plans: Plan[] }) {
  const { api } = useWorkspace();
  const router = useRouter();
  const named = plans.some(p => p.assignedToMe);
  const [section, setSection] = useState<Section>(() => new URLSearchParams(location.search).get('section') === 'profile' ? '档案' : '跟进记录');
  const id = student.studentId;
  const content = useRef<HTMLDivElement>(null);
  const formId = useId();
  const action = useAppend();
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); const form = e.currentTarget; const f = new FormData(form);
    const riskLevel = field(f, 'riskLevel');
    if (!isReportableRiskLevel(riskLevel)) return;
    const body = { occurredOn: field(f, 'occurredOn'), contactResult: field(f, 'contactResult'), output: field(f, 'output'), feedback: field(f, 'feedback'), teacherProgress: field(f, 'teacherProgress'), issue: field(f, 'issue'), riskLevel, risk: field(f, 'risk') };
    void action.run(async () => {
      const r = dataOrThrow(await api.POST('/students/{id}/weekly-follow-ups', { params: { path: { id } }, body }));
      return `已登记周跟进，记录编号：${r.id}`;
    }, () => form.reset());
  }
  return <TeachingDialog title={`${student.name} · 学生详情`} drawer onDismiss={() => void router.navigate({ href: '/advising/students' })}>
    <div className="biz-tabs" role="group" aria-label="学生详情分区">
      {sectionNames.map(name => <button type="button" key={name} aria-pressed={section === name} onClick={() => {
        setSection(name); content.current?.scrollTo(0, 0);
      }}>{name}</button>)}
    </div>
    <div className="teach-drawer-content advisor-detail" ref={content}>
      {!named ? <Notice>同专业只读：不能代为登记联系或发送通知。</Notice>
        : section === '档案' ? <Notice>本人负责的学生可开通账号或重置临时密码。仅可完善本人负责规划的目标院校、班型等资料；姓名、学号及合同归属更正请联系管理员。</Notice>
        : section === '交付进度' && <Notice>获授权后可为本人负责规划新增派师；已有老师、状态及截止日期不变。完整授课历史按规划展示。</Notice>}
      {section !== '跟进记录' && <>
        {section === '档案' && named && <StudentLogin id={id} />}
        {plans.map(p => <div className="advisor-plan" key={p.leadId}>
          {plans.length > 1 && <h3>{p.classType || '学生规划'} · {p.targetSchool || '未设置目标学校'}<small>{p.leadId}</small></h3>}
          <PlanDetails plan={p} section={section} />
        </div>)}
        {section === '档案' && student.tickets.length > 0 && <Panel title="待处理工单">{named ? <Tickets items={student.tickets} /> : <ul>{student.tickets.map(t => <li key={t.id}>{t.content}</li>)}</ul>}</Panel>}
      </>}
      <div hidden={section !== '跟进记录'}>
        <section aria-label="学生周跟进">
          <span className="badge" data-tone="blue">全部记录 {student.followUps.length}</span>
          {student.followUps.length ? <div className="teach-timeline">{student.followUps.map(w => <article key={w.id}>
            <header><h3>{w.contactResult}</h3><time dateTime={w.occurredOn}>{w.occurredOn}</time></header>
            {w.output && <p className="advisor-output">学生实际产出：{w.output}</p>}
            <span className="badge" data-tone={w.riskLevel === 'high' ? 'red' : w.riskLevel === 'none' ? 'green' : 'amber'}>{weeklyRiskLabels[w.riskLevel]}</span>
            {w.risk && <p>{w.risk}</p>}
            <details><summary>查看跟进详情</summary><Facts rows={[['业务周起点', w.weekStart], ...weeklyKeys.map((k): [string,string] => [weeklyFields[k],w[k]]), ['登记人', w.actorId], ['记录编号', w.id]]} /></details>
          </article>)}</div> : <p className="biz-note">尚无周跟进记录。</p>}
        </section>
        {named && <form className="teach-form advisor-weekly" aria-label="新增周跟进" id={formId} onSubmit={submit}>
          <div className="panel-heading"><h3>新增周跟进</h3><span>按实际联系日期登记</span></div>
          <fieldset className="biz-fields" disabled={action.disabled}><legend className="sr-only">每周联系事实</legend>
            <label className="biz-field">跟进日期<input required type="date" name="occurredOn" /></label>
            <label className="biz-field">风险等级<select name="riskLevel" required defaultValue=""><option value="" disabled>请选择风险等级</option>{reportableRiskLevels.map(level => <option key={level} value={level}>{weeklyRiskLabels[level]}</option>)}</select></label>
            {weeklyKeys.map(key => <label className="biz-field" key={key}>{weeklyFields[key]}<textarea required maxLength={2048} name={key} /></label>)}
            <label className="biz-field">风险说明（选填）<textarea name="risk" maxLength={2048} /></label>
          </fieldset>
          <p className="biz-note">业务周按部门规则确定。提交后不可覆盖。</p>
        </form>}
      </div>
    </div>
    <footer className="advisor-footer">
      {named && section === '跟进记录' && action.feedback}
      <div className="teach-submit">
        {named && <><PageLink to={`/students/${id}/360`}>查看学生 360</PageLink><PageLink to={`/tickets?student=${id}`}>创建协同工单</PageLink></>}
        <PageLink className="button outline" to="/advising/students">关闭<span className="sr-only">，返回学管学生名单</span></PageLink>
        {named && section === '跟进记录' && <button disabled={action.disabled} form={formId} className="biz-primary" type="submit">提交周跟进</button>}
      </div>
    </footer>
  </TeachingDialog>;
}

export function Followups({ id }: { id: string }) {
  const query = useRoster();
  return <QueryState query={query}>{({ items }) => {
    const plans = items.filter(p => p.studentId === id);
    const student = plans[0];
    if (!student) return <><PageTitle title="学生周跟进"><PageLink to="/advising/students">返回学管学生名单</PageLink></PageTitle><p className="error-panel" role="alert">学生不在当前可见名单内。</p></>;
    return <div className="advisor-roster"><RosterHeader /><RosterList items={items} /><StudentDetails plans={plans} student={student} /></div>;
  }}</QueryState>;
}
