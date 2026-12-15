import { Fragment, useMemo, useState } from 'react';
import { Metrics, Notice } from '../../ui/Design';
import { AcademicDialog } from './AcademicDialog';
import { weeklyRiskLabels } from '../../lib/weekly-risk';
import { PageLink, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { DeliveryLink, Facts, Field, StudentLink, studentPath, useLearning, useSupervision, type S } from './shared';
import { AdvisorEditor } from './Students';

type Week = S['B2Supervision'];
const lists = {
  missingStudents: '未跟进名单', dueStudents: '应跟进名单', followedStudents: '已跟进名单',
  overdueStudents: '逾期交付学生', riskStudents: '风险学生',
} as const;
const percentage = new Intl.NumberFormat('zh-CN', { style: 'percent', maximumFractionDigits: 2 });

// A risk can refer to the latest follow-up before this reporting week.
export function FollowRecords({ studentId, scope }: {
  studentId: string;
  scope: Pick<Week, 'weekStart' | 'weekEndExclusive'> | { followId: string };
}) {
  const q = useLearning(studentId);
  return <QueryState query={q}>{data => {
    const records = data.weekly.filter(w => 'followId' in scope ? w.id === scope.followId
      : w.occurredOn >= scope.weekStart && w.occurredOn < scope.weekEndExclusive);
    return records.length ? records.map(w => <Facts key={w.id} pairs={[
      ['联系日期', w.occurredOn], ['联系结果', w.contactResult], ['学生产出', w.output], ['学生反馈', w.feedback],
      ['教师进度', w.teacherProgress], ['当前问题', w.issue], ['风险等级', weeklyRiskLabels[w.riskLevel]], ['风险说明', w.risk],
    ]} />) : <p>{'followId' in scope ? '当前可见的学习记录中未找到此回访。' : '本周暂无可见的跟进记录。'}</p>;
  }}</QueryState>;
}

type Flags = Record<'followed' | 'missing' | 'risks' | 'overdue', Set<string>>;
type Member = { id: string; name: string; students: Map<string, S['B2StudentRef']>; followed: number; missing: number; risks: number; overdue: number };
const groups = { missing: '未跟进', followed: '已跟进', risks: '风险', overdue: '逾期', all: '全部' } as const;

function WeeklyDrawer({ active, flags, week, overview, close, assign }: {
  active: Member; flags: Flags; week: Week; overview?: S['B2Overview']; close: () => void; assign: (student: S['B2StudentRef']) => void;
}) {
  const [filter, setFilter] = useState<keyof typeof groups>(active.missing ? 'missing' : 'all');
  const [student, setStudent] = useState('');
  const rate = active.followed / active.students.size;
  const tasks = useMemo(() => {
    const index = new Map<string, S['B2OverviewItem'][]>();
    for (const row of overview?.items ?? []) {
      const d = row.delivery;
      if (!active.students.has(d.studentId) || (active.id !== 'department' && d.advisorId !== active.id)) continue;
      const work = index.get(d.studentId);
      if (work) work.push(row); else index.set(d.studentId, [row]);
    }
    return index;
  }, [active, overview]);
  const priority = (id: string) => flags.overdue.has(id) ? 0 : flags.risks.has(id) ? 1 : 2;
  const roster = [...active.students.values()].filter(s => filter === 'all' || flags[filter].has(s.studentId))
    .sort((a,b) => priority(a.studentId) - priority(b.studentId));
  return <AcademicDialog drawer title={`本周跟进明细 · ${active.name}`} pending={false} close={close}>
    <div className="biz-tabs">{(Object.keys(groups) as (keyof typeof groups)[]).map(key =>
      <button type="button" key={key} aria-pressed={filter === key} onClick={() => { setFilter(key); setStudent(''); }}>{groups[key]} {key === 'all' ? active.students.size : active[key]}</button>)}</div>
    <div className="academic-week">
      <div className="academic-rate" style={{background: `conic-gradient(var(--primary) ${rate * 100}%, #edf0f6 0)`}}><strong>{percentage.format(rate)}</strong></div>
      <div><h3>{active.name}</h3><small>{week.weekStart} 至 {week.weekEndExclusive}（不含结束日）</small></div>
      <div className="academic-week-counts"><div><small>本周应跟进</small>{active.students.size} 人</div><div><small>已完成</small>{active.followed} 人</div></div>
    </div>
    <Notice tone={active.missing || active.risks ? 'warning' : 'success'}>本周应跟进 {active.students.size} 人，已跟进 {active.followed} 人，完成率 {percentage.format(rate)}；未跟进 {active.missing} 人，风险学生 {active.risks} 人。</Notice>
    <div className="page-heading"><h3>{groups[filter]}学生</h3><small>{roster.length} 人 · 逾期、风险优先</small></div>
    {roster.length ? <div className="academic-week-list">
      <div className="academic-week-head" aria-hidden="true"><span>学生 / 当前交付</span><span>最近回访</span><span>跟进 / 风险</span><span>操作</span></div>
      {roster.map(s => {
        const id = s.studentId;
        const work = tasks.get(id);
        const latest = work?.reduce((date, row) => row.latestFollowUp && row.latestFollowUp > date ? row.latestFollowUp : date, '');
        return <article key={id}>
          <div><StudentLink id={id}>{s.name}</StudentLink>
            {work?.map(({ delivery: d, alert }) => <small key={d.id}><DeliveryLink id={d.id}>{d.content}</DeliveryLink>{alert === 'near' && ' · 临近 DDL'}</small>)}
          </div>
          <div><span className="academic-mobile">最近回访：</span>{latest || '—'}</div>
          <div>
            {flags.followed.has(id) && <span className="badge" data-tone="green">已跟进</span>}
            {flags.missing.has(id) && <span className="badge" data-tone="amber">未跟进</span>}
            {flags.risks.has(id) && <span className="badge" data-tone="red">风险</span>}
            {flags.overdue.has(id) && <span className="badge" data-tone="red">逾期</span>}
          </div>
          <div className="biz-actions">
            <button type="button" className="text-action" aria-expanded={student === id} onClick={() => setStudent(student === id ? '' : id)}>{student === id ? '收起本周记录' : '查看本周记录'}</button>
            <button type="button" className="text-action" onClick={() => assign(s)}>调整负责人</button>
          </div>
          {student === id && <section className="academic-span"><h3>本周跟进记录 · {s.name}</h3><FollowRecords studentId={id} scope={week} /></section>}
        </article>;
      })}
    </div> : <p>本组暂无学生。</p>}
    <footer className="academic-week-footer"><small>按本周应跟进名单统计 · 规则版本 {week.policyVersion}</small>
      <button className="button outline" type="button" onClick={close}>返回名单</button>
    </footer>
  </AcademicDialog>;
}

function AdvisorSummary({ week, overview, flags }: { week: Week; overview?: S['B2Overview']; flags: Flags }) {
  const [search, setSearch] = useState('');
  const [ascending, setAscending] = useState(true);
  const [selected, setSelected] = useState('');
  const [assign, setAssign] = useState<S['B2StudentRef']>();
  const [completion, setCompletion] = useState('');
  // A department drill-down is still meaningful when no plan has an advisor yet.
  const { members, department } = useMemo(() => {
    const create = (id: string, name: string): Member => ({ id, name, students: new Map(), followed: 0, missing: 0, risks: 0, overdue: 0 });
    const add = (member: Member, s: S['B2StudentRef']) => {
      const id = s.studentId;
      if (member.students.has(id)) return;
      member.students.set(id, s);
      if (flags.followed.has(id)) member.followed++;
      if (flags.missing.has(id)) member.missing++;
      if (flags.risks.has(id)) member.risks++;
      if (flags.overdue.has(id)) member.overdue++;
    };
    const department = create('department', '本部门');
    for (const s of week.dueStudents) add(department, s);
    const members = new Map<string, Member>();
    for (const { delivery: { studentId, advisorId }, advisorName } of overview?.items ?? []) {
      const s = department.students.get(studentId);
      if (!s || !advisorId) continue;
      let member = members.get(advisorId);
      if (!member) {
        member = create(advisorId, advisorName || `学管 ${advisorId.slice(0,8)}`);
        members.set(advisorId, member);
      }
      add(member, s);
    }
    return { members, department };
  }, [week.dueStudents, overview, flags]);
  if (!department.students.size) return null;
  const term = search.trim().toLowerCase();
  const visible = [...members.values()].filter(m => (!completion || (completion === 'all') === (m.followed === m.students.size)) &&
    (m.name.toLowerCase().includes(term) || m.id.includes(term)));
  visible.sort((a,b) => (a.followed / a.students.size - b.followed / b.students.size) * (ascending ? 1 : -1));
  const active = selected === department.id ? department : members.get(selected);
  return <section className="academic-advisors" aria-label="按当前交付学管汇总">
    <div className="biz-toolbar academic-filters">
      {!!members.size && <>
      <Field label="搜索学管姓名或编号"><input type="search" value={search} placeholder="搜索学管姓名 / 编号" onChange={e => setSearch(e.target.value)} /></Field>
      <Field label="完成率范围"><select value={completion} onChange={e => setCompletion(e.target.value)}>
        <option value="">全部完成率</option><option value="partial">完成率不足 100%</option><option value="all">完成率 100%</option>
      </select></Field>
      <Field label="完成率排序"><select value={ascending ? 'asc' : 'desc'} onChange={e => setAscending(e.target.value === 'asc')}>
        <option value="asc">完成率升序 ↑</option><option value="desc">完成率降序 ↓</option>
      </select></Field>
      <button type="button" className="text-action" disabled={!search && !completion && ascending} onClick={() => { setAscending(true); setSearch(''); setCompletion(''); }}>重置</button>
      </>}
      <button type="button" className="text-action" onClick={() => setSelected(department.id)}>本部门跟进详情</button>
    </div>
    {members.size ? <div className="panel">{visible.length ? <div className="table-scroll academic-table"><table>
      <thead><tr><th>交付学管</th><th>应跟进</th><th>已跟进</th><th>未跟进</th><th>完成率</th><th>风险 / 逾期</th><th>操作</th></tr></thead>
      <tbody>{visible.map(m => <tr key={m.id} data-selected={selected === m.id}>
        <td><span className="academic-avatar" aria-hidden="true">{m.name.slice(-2)}</span><strong>{m.name}</strong><small>{m.id.slice(0, 8)}</small></td>
        <td data-label="应跟进">{m.students.size}</td><td data-label="已跟进">{m.followed}</td><td data-label="未跟进">{m.missing}</td>
        <td data-label="完成率"><strong className="academic-progress" data-completed={m.followed === m.students.size}>{percentage.format(m.followed / m.students.size)}</strong></td>
        <td data-label="风险 / 逾期"><span className="badge" data-tone={m.risks ? 'red' : 'blue'}>风险 {m.risks}</span> <span className="badge" data-tone={m.overdue ? 'amber' : 'blue'}>逾期 {m.overdue}</span></td>
        <td><button type="button" className="text-action" onClick={() => setSelected(m.id)}>跟进详情</button></td>
      </tr>)}</tbody>
    </table></div> : <Empty title="没有匹配的学管">请调整学管姓名或编号。</Empty>}
      <p className="biz-note">共 {members.size} 位学管 · 按当前交付学管汇总本周应跟进学生，风险和逾期仅统计名单内学生。多位学管共同负责时分别计入，非历史归属。</p>
    </div> : <p className="biz-note">暂无同规则版本的交付学管可汇总，可查看本部门跟进详情。</p>}
    {active && <WeeklyDrawer active={active} flags={flags} week={week} overview={overview} close={() => setSelected('')} assign={setAssign} />}
    {assign && <AdvisorEditor student={assign} close={() => setAssign(undefined)} />}
  </section>;
}

function Roster({ week, showMissing, overview }: { week: Week; showMissing: boolean; overview?: S['B2Overview'] }) {
  const [selected, setSelected] = useState<keyof typeof lists | undefined>(showMissing ? 'missingStudents' : undefined);
  const flags = useMemo(() => ({
    followed: new Set(week.followedStudents.map(s => s.studentId)),
    missing: new Set(week.missingStudents.map(s => s.studentId)),
    risks: new Set(week.riskStudents.map(s => s.studentId)),
    overdue: new Set(week.overdueStudents.map(s => s.studentId)),
  }), [week]);
  // Only the current delivery projection identifies advisors; weekly activity belongs to the student.
  const advisors = useMemo(() => {
    const names = new Map<string, Set<string>>();
    if (overview?.policyVersion === week.policyVersion) {
      for (const { delivery, advisorName } of overview.items) {
        if (!advisorName) continue;
        const entry = names.get(delivery.studentId);
        if (entry) entry.add(advisorName); else names.set(delivery.studentId, new Set([advisorName]));
      }
    }
    return names;
  }, [overview, week.policyVersion]);
  const [search, setSearch] = useState('');
  const [open, setOpen] = useState('');
  const term = search.trim().toLowerCase();
  const list: S['B2StudentRef'][] = selected ? week[selected] : [];
  const matches = term ? list.filter(s => s.name.toLowerCase().includes(term) || s.studentId.includes(term)
    || [...advisors.get(s.studentId) ?? []].some(name => name.toLowerCase().includes(term))) : list;
  return <>
    {showMissing && <AdvisorSummary week={week} overview={overview?.policyVersion === week.policyVersion ? overview : undefined} flags={flags} />}
    <Panel title="本周学管监管" actions={<PageLink to="/academic/risks">查看风险学生</PageLink>}>
    {selected && <Metrics items={[
      { label: '范围内学生', value: week.students },
      { label: '本周应跟进', value: week.due, tone: 'blue' },
      { label: '本周已跟进', value: week.followed, tone: 'green' },
      { label: '本周未跟进', value: week.missingStudents.length, tone: 'amber' },
      { label: '跟进完成率', value: week.completionRate === null ? '无样本' : percentage.format(week.completionRate) },
    ]} />}
    <div className="biz-tabs">{(Object.keys(lists) as (keyof typeof lists)[]).map(key =>
      <button type="button" key={key} aria-pressed={selected === key} aria-expanded={selected === key}
        onClick={() => { setSelected(selected === key ? undefined : key); setOpen(''); }}>
        {lists[key]}（{week[key].length}）
      </button>)}</div>
    {selected && <>
      <div className="biz-toolbar academic-filters">
        <Field label={`查找${lists[selected]}中的学生`}><input type="search" placeholder="学生 / 学管姓名 / 学生编号" value={search} onChange={e => setSearch(e.target.value)} /></Field>
        <button type="button" className="text-action" disabled={!search} onClick={() => setSearch('')}>重置</button>
        <span className="biz-note" role="status">显示 {matches.length} / {list.length} 人</span>
      </div>
      <p className="biz-note">统计周：{week.weekStart} 至 {week.weekEndExclusive}（不含结束日） · 规则版本 {week.policyVersion}</p>
      {matches.length ? <div className="table-scroll academic-table">
        <table><thead><tr><th>学生</th><th>当前交付学管</th><th>本周跟进</th><th>风险 / 逾期</th><th>操作</th></tr></thead>
        <tbody>{matches.map(({ studentId: id, name }) => <Fragment key={id}>
          <tr>
            <td><StudentLink id={id}>{name}</StudentLink><details><summary>学生编号</summary>{id}</details></td>
            <td data-label="当前交付学管">{[...advisors.get(id) ?? []].join('、') || '—'}</td>
            <td data-label="本周跟进">{flags.followed.has(id) ? <span className="badge" data-tone="green">已跟进</span>
              : flags.missing.has(id) ? <span className="badge" data-tone="amber">未跟进</span> : '—'}</td>
            <td data-label="风险 / 逾期">{flags.risks.has(id) ? <span className="badge" data-tone="red">风险</span> : '—'}
              {flags.overdue.has(id) && <span className="badge" data-tone="amber">逾期</span>}</td>
            <td><div className="biz-actions">
              <button type="button" className="text-action" aria-expanded={open === id} onClick={() => setOpen(open === id ? '' : id)}>
                {open === id ? '收起本周记录' : '查看本周记录'}
              </button>
              <PageLink to={`${studentPath(id)}#advisor`}>更换学管</PageLink>
              <PageLink to={`/students/${encodeURIComponent(id)}/360`}>学生 360 档案</PageLink>
            </div></td>
          </tr>
          {open === id && <tr><td colSpan={5}><FollowRecords studentId={id} scope={week} /></td></tr>}
        </Fragment>)}</tbody></table>
      </div> : <Empty title={list.length ? '没有匹配的学生' : '此名单内没有学生。'}>可切换名单或修改关键词。</Empty>}
    </>}
    </Panel>
  </>;
}

export function Supervision({ showMissing, overview }: { showMissing: boolean; overview?: S['B2Overview'] }) {
  const q = useSupervision();
  return <QueryState query={q}>{week => <Roster week={week} showMissing={showMissing} overview={overview} />}</QueryState>;
}
