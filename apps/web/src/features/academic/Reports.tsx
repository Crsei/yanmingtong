import { useMemo, useState } from 'react';
import { useLocation, useRouter } from '@tanstack/react-router';
import { PageLink, PageTitle, QueryState } from '../../ui/Business';
import { Empty, Failure } from '../../ui/Feedback';
import { weeklyRiskLabels } from '../../lib/weekly-risk';
import { Notice } from '../../ui/Design';
import { Assignments, DeliveryBoard, DeliveryTable, DeliveryTimeline } from './DeliveryViews';
import { useBulkDeliveries } from './BulkDeliveries';
import { DeliveryLink, Field, StudentLink, kinds, studentPath, useBrowse, useOverview, useSupervision, type S } from './shared';
import { DeliveryActions } from './DeliveryActions';
import { ReportOverlay } from './Delivery';
import { FollowRecords, Supervision } from './Supervision';

type Delivery = S['B2Delivery'];
type OverviewItem = S['B2OverviewItem'];

function deliveryMatches(d: Delivery, term: string) {
  return d.id.includes(term) || d.content.toLowerCase().includes(term) || d.target.toLowerCase().includes(term)
    || d.teacherBindingId?.includes(term) || d.teacherId?.includes(term);
}

function PolicyDetails({ policy }: { policy: S['B2Policy'] }) {
  return <details className="biz-note">
    <summary>部门履约规则 · 版本 {policy.version} · {policy.timezone}</summary>
    <p>进行中：{policy.open.join('、')}。已完成：{policy.completed.join('、')}。</p>
    <p>距离截止日 {policy.nearDays} 天内提醒，{policy.overdueOnDeadline ? '截止当日' : '截止次日'}起逾期并列入风险名单。每个阶段按当前规则、期限版本和接收身份各提醒一次，通知任课教师、负责学管和本部门教务。</p>
    <p>每周{'一二三四五六日'[policy.weekStart - 1]}起算，{policy.dueStatuses.length ? `服务状态为 ${policy.dueStatuses.join('、')} 的学生` : '所有学生'}纳入周跟进。同一学生的多份计划只计一人。</p>
  </details>;
}

const views = { list: '列表', timeline: 'DDL 时间轴', board: '看板' };
function DeliveryRows({ data, detailed }: { data: S['B2Overview']; detailed: boolean }) {
  const { items: rows, businessDate, policyVersion } = data;
  const [view, setView] = useState<keyof typeof views>('list');
  const [order, setOrder] = useState('');
  const router = useRouter();
  const { filters: { kind, alert, progress, assignment }, change } = useBrowse();
  const [search, setSearch] = useState('');
  const [binding, setBinding] = useState('');
  const teacher = assignment === 'missing' ? 'unassigned' : binding;
  const assigning = !detailed && assignment === 'missing';
  const [status, setStatus] = useState('');
  const term = search.trim().toLowerCase();
  const { teachers, statuses } = useMemo(() => {
    const teachers = new Map<string,string>();
    const statuses = new Set<string>();
    for (const { delivery: d, teacherName } of rows) {
      if (d.teacherBindingId) teachers.set(d.teacherBindingId, teacherName ? `${teacherName} · ${d.teacherBindingId.slice(0,8)}` : d.teacherBindingId);
      statuses.add(d.status);
    }
    return { teachers, statuses };
  }, [rows]);
  const filtered = rows.filter(({ delivery: d, studentName, teacherName, advisorName, alert: flag }) =>
    (!kind || d.kind === kind) && (!alert || (flag ?? 'none') === alert)
    && (!progress || (progress === 'done') === d.completed)
    && (!teacher || (d.teacherBindingId ?? 'unassigned') === teacher)
    && (!status || `status:${d.status}` === status)
    && (!term || studentName.toLowerCase().includes(term) || teacherName?.toLowerCase().includes(term)
      || advisorName?.toLowerCase().includes(term) || d.studentId.includes(term) || deliveryMatches(d, term)));
  if (order) filtered.sort(({ delivery: a }, { delivery: b }) => {
    if (!a.deadline || !b.deadline) return Number(!a.deadline) - Number(!b.deadline);
    return a.deadline.localeCompare(b.deadline) * (order === 'asc' ? 1 : -1);
  });
  const bulk = useBulkDeliveries(rows, filtered, assigning);
  const shown = detailed || view === 'list' || assigning ? bulk.rows : filtered;
  let nearCount = 0, overdueCount = 0;
  if (detailed) for (const row of shown) {
    if (row.alert === 'near') nearCount++;
    if (row.alert === 'overdue') overdueCount++;
  }
  function reset() {
    setSearch(''); setBinding(''); setStatus(''); setOrder('');
    if (kind || alert || progress || assignment) void router.navigate({ href: detailed ? '/academic/overview' : assigning ? '/academic/deliveries?assignment=missing' : '/academic/deliveries' });
  }
  const controls = <div className="biz-toolbar academic-filters">
      <Field label="学生或交付内容"><input type="search" placeholder="学生 / 老师 / 交付内容" value={search} onChange={e => setSearch(e.target.value)} /></Field>
      <Field label="服务类别"><select value={kind} onChange={e => change('kind',e.target.value)}>
        <option value="">全部类别</option>{Object.entries(kinds).map(([k,v]) => <option key={k} value={k}>{v}</option>)}
      </select></Field>
      <Field label="负责教师"><select value={teacher} onChange={e => {
        const value = e.target.value;
        setBinding(value === 'unassigned' ? '' : value);
        if (assignment || value === 'unassigned') change('assignment', value === 'unassigned' ? 'missing' : undefined);
      }}>
        <option value="">全部教师</option><option value="unassigned">未有效指派</option>
        {[...teachers].map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        {teacher && teacher !== 'unassigned' && !teachers.has(teacher) && <option value={teacher}>原绑定已不在列表</option>}
      </select></Field>
      <Field label="教学进度"><select value={progress} onChange={e => change('progress',e.target.value)}>
        <option value="">全部进度</option><option value="ongoing">未完成</option><option value="done">已完成</option>
      </select></Field>
      <Field label="交付状态"><select value={status} onChange={e => setStatus(e.target.value)}>
        <option value="">全部状态</option>{[...statuses].map(s => <option key={s} value={`status:${s}`}>{s || '未填状态'}</option>)}
        {status && !statuses.has(status.slice('status:'.length)) && <option value={status}>原状态已不在列表</option>}
      </select></Field>
      <Field label="截止提醒"><select value={alert} onChange={e => change('alert',e.target.value)}>
        <option value="">全部提醒状态</option><option value="near">临近 DDL</option><option value="overdue">逾期</option><option value="none">未标记临期或逾期</option>
      </select></Field>
      <Field label="交付顺序"><select value={order} onChange={e => setOrder(e.target.value)}>
        <option value="">默认顺序</option><option value="asc">DDL 升序</option><option value="desc">DDL 降序</option>
      </select></Field>
      <button type="button" className="text-action" onClick={reset} disabled={!search && !kind && (!teacher || assigning) && !status && !progress && !alert && !order}>重置筛选</button>
    </div>;
  if (assigning) return <Assignments rows={bulk.only ? shown.filter(r => !r.delivery.teacherBindingId) : shown} all={rows}
    selection={bulk.selection} toolbar={bulk.toolbar} controls={controls} filtered={!!(search || kind || status || progress || alert || order)} />;
  return <>
    {!detailed && <div className="page-heading">
      <div className="biz-tabs" aria-label="交付类别">
        <button type="button" aria-pressed={!kind} onClick={() => change('kind')}>整体学生情况</button>
        {Object.entries(kinds).map(([k, label]) => (kind === k || rows.some(row => row.delivery.kind === k)) &&
          <button type="button" key={k} aria-pressed={kind === k} onClick={() => change('kind', k)}>{label}</button>)}
      </div>
      <div className="biz-tabs" aria-label="交付视图">{(Object.keys(views) as (keyof typeof views)[]).map(key =>
        <button key={key} type="button" aria-pressed={view === key} onClick={() => setView(key)}>{views[key]}</button>)}</div>
    </div>}
    {controls}
    <div className="page-heading academic-count"><span role="status">显示 {shown.length} / {rows.length} 项交付
      {detailed && `　·　临近 DDL ${nearCount} 项　·　逾期 ${overdueCount} 项`}</span>
      <span>业务日 {businessDate} · 规则版本 {policyVersion}</span>
    </div>
    {(detailed || view === 'list') && bulk.toolbar}
    {shown.length ?
      detailed || view === 'list' ? <DeliveryTable rows={shown} selection={bulk.selection} detailed={detailed} ordered={!!order} key={JSON.stringify([kind, alert, progress, teacher, status, term, order, bulk.only])} />
      : view === 'board' ? <DeliveryBoard rows={filtered} /> : <DeliveryTimeline rows={filtered} today={businessDate} />
      : <Empty title={rows.length ? '没有匹配的交付' : '暂无交付'}>
      {rows.length ? '调整筛选条件后重试。' : '从学生履约计划新增服务。'}
    </Empty>}
  </>;
}

export function Deliveries({overview = false}: {overview?: boolean}) {
  const q = useOverview();
  const hash = useLocation({ select: location => location.hash });
  const { filters } = useBrowse();
  const supervising = overview && hash === 'supervision';
  const assigning = !overview && filters.assignment === 'missing';
  return <>
    <div className="page-heading">
      <PageTitle title={supervising ? '学管监管' : overview ? '教学跟进总览' : assigning ? '人员分配' : '交付计划'}>
        {supervising ? '按部门履约规则查看本周跟进名单与学生回访。' : overview ? '核对最近授课、学管回访与交付期限。' : assigning ? '选择学生与交付项目，按服务类别分配教师。' : '查看学生交付目标、进度、DDL 与服务人员。'}
      </PageTitle>
      <div className="biz-actions"><PageLink to="/academic/students">从学生查看计划</PageLink>
        {overview || assigning ? <PageLink to="/academic/deliveries">交付与分配</PageLink> : <PageLink to="/academic/deliveries?assignment=missing">待分配</PageLink>}
        {!overview || supervising ? <PageLink to="/academic/overview">教学跟进总览</PageLink> : <PageLink to="/academic/overview#supervision">学管监管</PageLink>}
        {!overview && <PageLink to="/academic/risks">查看风险学生</PageLink>}
      </div>
    </div>
    {q.isSuccess && <PolicyDetails policy={q.data.policy} />}
    {assigning && <Notice tone="info">选择学生时仅列出未有效指派的交付。指派后教师获得对应任务权限；取消指派后收回。学管按履约计划分配。</Notice>}
    {!supervising && <section className={assigning ? 'academic-allocation' : 'panel academic-report'} aria-label={overview ? '教学跟进明细' : '部门交付项目'}>
      <QueryState query={q}>{v => <DeliveryRows data={v} detailed={overview} />}</QueryState>
    </section>}
    {overview && <div id="supervision">
      <Supervision key={String(supervising)} showMissing={supervising} overview={q.isSuccess ? q.data : undefined} />
      {supervising && q.isError && <Failure error={q.error} retry={() => void q.refetch()} />}
    </div>}
    <ReportOverlay rows={q.isSuccess ? q.data.items : undefined} />
  </>;
}

type Reason = S['B2RiskReason'];
type DeliveryIndex = ReadonlyMap<string, OverviewItem>;

// Supervision and overview are independent reads. Never attribute an old risk to a new assignment.
function riskDelivery(studentId: string, reason: Reason, index: DeliveryIndex) {
  const row = reason.deliveryId && index.get(reason.deliveryId);
  return row && row.delivery.studentId === studentId && row.delivery.version === reason.deliveryVersion ? row : undefined;
}

function RiskCard({ s, index, today }: { s: S['B2RiskStudent']; index: DeliveryIndex; today?: string }) {
  const [open, setOpen] = useState<string>();
  return <article className="academic-risk">
    <header><h3><StudentLink id={s.studentId}>{s.name}</StudentLink></h3>
      <details><summary>学生编号</summary>{s.studentId}</details>
    </header>
    <ul>{s.reasons.map(r => {
      if (r.kind === 'overdue') {
        const row = riskDelivery(s.studentId, r, index);
        return <li key={r.deliveryId} data-alert="overdue">
          <div><strong>{row ? row.delivery.content : `交付编号：${r.deliveryId}`}</strong>
            {row && <small>{kinds[row.delivery.kind]}</small>}</div>
          <div><span className="academic-mobile">DDL：</span>{r.deadline || '—'}<small>版本 {r.deliveryVersion}</small></div>
          <div><span className="badge" data-tone="red">{row && today && r.deadline && today > r.deadline ? `逾期 ${(Date.parse(today) - Date.parse(r.deadline)) / 86400000} 天` : '逾期交付'}</span>{row && <small>{row.delivery.status || '未填状态'}</small>}</div>
          <div><span className="academic-mobile">老师：</span>{row ? row.teacherName || row.delivery.teacherBindingId || '未有效指派' : '—'}</div>
          <div><span className="academic-mobile">学管：</span>{row?.advisorName || '—'}</div>
          {r.deliveryId && <div className="academic-risk-actions"><DeliveryLink id={r.deliveryId}>查看交付</DeliveryLink><DeliveryActions id={r.deliveryId} report="risk" /></div>}
        </li>;
      }
      const id = r.followUpId;
      return <li key={id}>
        <div className="academic-risk-note">回访风险：{r.riskLevel && weeklyRiskLabels[r.riskLevel]}{r.detail && ` · ${r.detail}`}</div>
        {id && <><button className="text-action" type="button" aria-expanded={open === id} onClick={() => setOpen(open === id ? undefined : id)}>{open === id ? '收起回访' : '查看回访'}</button>
          {open === id && <div className="academic-span"><FollowRecords studentId={s.studentId} scope={{ followId: id }} /></div>}</>}
      </li>;
    })}</ul>
    <div className="biz-actions"><PageLink to={`/tickets?student=${encodeURIComponent(s.studentId)}`}>学生协同工单</PageLink><PageLink to={`${studentPath(s.studentId)}#advisor`}>更换学管</PageLink></div>
  </article>;
}

function RiskList({ data }: { data: S['B2Supervision'] }) {
  const overview = useOverview();
  const [search, setSearch] = useState('');
  const [reason, setReason] = useState('');
  const [kind, setKind] = useState('');
  const [teacher, setTeacher] = useState('');
  const [advisor, setAdvisor] = useState('');
  const term = search.trim().toLowerCase();
  const current = overview.isSuccess && overview.data.policyVersion === data.policyVersion ? overview.data : undefined;
  const { index, teachers, advisors, near, next } = useMemo(() => {
    const index = new Map<string, OverviewItem>();
    const teachers = new Map<string, string>();
    const advisors = new Map<string, string>();
    let near = 0;
    let next: OverviewItem | undefined;
    if (current) for (const row of current.items) {
      const d = row.delivery;
      if (d.completed) continue;
      index.set(d.id, row);
      if (row.alert === 'near') {
        near++;
        if (d.deadline && (!next?.delivery.deadline || d.deadline < next.delivery.deadline)) next = row;
      }
    }
    for (const s of data.riskStudents) for (const r of s.reasons) {
      const row = riskDelivery(s.studentId, r, index);
      if (row?.delivery.teacherBindingId) teachers.set(row.delivery.teacherBindingId, row.teacherName || row.delivery.teacherBindingId);
      if (row?.delivery.advisorId) advisors.set(row.delivery.advisorId, row.advisorName || row.delivery.advisorId);
    }
    return { index, teachers, advisors, near, next };
  }, [current, data.riskStudents]);
  const matches = data.riskStudents.filter(s => s.reasons.some(r => {
    if (reason && r.kind !== reason && r.riskLevel !== reason) return false;
    const row = riskDelivery(s.studentId, r, index);
    if ((kind && kind !== row?.delivery.kind) || (teacher && teacher !== row?.delivery.teacherBindingId) || (advisor && advisor !== row?.delivery.advisorId)) return false;
    if (!term || s.name.toLowerCase().includes(term) || s.studentId.includes(term) || r.detail?.toLowerCase().includes(term) || r.deliveryId?.includes(term)) return true;
    return row && (deliveryMatches(row.delivery, term) || row.teacherName?.toLowerCase().includes(term) || row.advisorName?.toLowerCase().includes(term));
  }));
  return <><div className="biz-tabs">
    <PageLink to="/academic/overview?alert=near">临近 DDL {current && near}</PageLink>
    <PageLink to="/academic/risks" current>逾期 · 风险学生 {data.riskStudents.length}</PageLink>
    <PageLink to="/academic/overview?alert=overdue">全部逾期交付</PageLink>
  </div>
    {overview.isError && <><p>交付补充信息暂不可用。可按学生及风险原因查找。</p><Failure error={overview.error} retry={() => void overview.refetch()} /></>}
    <div className="biz-toolbar academic-filters">
      <Field label="查找风险学生"><input type="search" placeholder="学生 / 老师 / 交付内容 / 风险" value={search} onChange={e => setSearch(e.target.value)} /></Field>
      <Field label="风险原因"><select value={reason} onChange={e => setReason(e.target.value)}>
        <option value="">全部原因</option><option value="overdue">逾期交付</option><option value="follow_up">全部回访风险</option>
        {Object.entries(weeklyRiskLabels).map(([key, label]) => key !== 'none' && <option key={key} value={key}>{label}</option>)}
      </select></Field>
      <Field label="交付类型"><select value={kind} onChange={e => setKind(e.target.value)}>
        <option value="">全部交付类型</option>{Object.entries(kinds).map(([k,v]) => <option key={k} value={k}>{v}</option>)}
      </select></Field>
      <Field label="负责老师"><select value={teacher} onChange={e => setTeacher(e.target.value)}>
        <option value="">全部老师</option>{[...teachers].map(([id,n]) => <option key={id} value={id}>{n}</option>)}
        {teacher && !teachers.has(teacher) && <option value={teacher}>原指派不可见</option>}
      </select></Field>
      <Field label="负责学管"><select value={advisor} onChange={e => setAdvisor(e.target.value)}>
        <option value="">全部学管</option>{[...advisors].map(([id,n]) => <option key={id} value={id}>{n}</option>)}
        {advisor && !advisors.has(advisor) && <option value={advisor}>原学管不可见</option>}
      </select></Field>
      <button type="button" className="text-action" disabled={!reason && !search && !kind && !teacher && !advisor} onClick={() => { setSearch(''); setReason(''); setKind(''); setTeacher(''); setAdvisor(''); }}>重置筛选</button>
    </div>
    <div className="page-heading academic-count"><span role="status">匹配 {matches.length} 人，展示每位学生的所有风险</span>
      <span>规则版本 {data.policyVersion} · 逾期交付学生 {data.overdueStudents.length} 人</span></div>
    {matches.length ? <div className="academic-risks">
      <div className="academic-risk-head" aria-hidden="true"><span>学生</span><span>交付内容</span><span>DDL</span><span>风险 / 状态</span><span>老师</span><span>学管</span><span>交付操作</span><span>学生操作</span></div>
      {matches.map(s => <RiskCard key={s.studentId} s={s} index={index} today={current?.businessDate} />)}
    </div>
      : data.riskStudents.length ? <Empty title="没有匹配的风险学生">请调整搜索或风险原因。</Empty> : <Empty title="当前无风险学生">当前范围内无逾期或最近回访标记的风险。</Empty>}
    {current && <PolicyDetails policy={current.policy} />}
    <Notice tone="warning">调整 DDL 后，可在交付历史中核对变更。人工催办仅通知当前受配教师。</Notice>
    <div className="academic-risk-summary">
      <section><div className="panel-heading"><h3>下一批临近交付</h3><PageLink to="/academic/overview?alert=near">交付列表 →</PageLink></div>
        {next ? <p>{next.studentName} · {next.delivery.content} · {next.delivery.deadline} <span className="badge" data-tone="amber">临近 DDL</span></p>
          : current ? '暂无临近交付' : '暂未取得同版本的交付记录'}</section>
      <section><div className="panel-heading"><h3>跟进监管</h3><PageLink to="/academic/overview#supervision">本周名单 →</PageLink></div>
        <p>本周应跟进 {data.due} 人 · 已跟进 {data.followed} 人 · 未跟进 {data.missingStudents.length} 人</p></section>
    </div>
    <ReportOverlay rows={current?.items} />
  </>;
}

export function Risks() {
  const q = useSupervision();
  return <>
    <div className="page-heading"><PageTitle title="交付提醒">本部门风险名单 · 逾期交付与最近回访风险</PageTitle>
      <PageLink to="/academic/overview">教学跟进总览</PageLink></div>
    <section className="panel academic-risk-panel" aria-label="风险学生"><QueryState query={q}>{data => <RiskList data={data} />}</QueryState></section>
  </>;
}
