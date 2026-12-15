import { ApiFailure } from '../../lib/api';
import { weeklyRiskLabels } from '../../lib/weekly-risk';
import { useWorkspace } from '../../lib/workspace';
import { PageLink } from '../../ui/Business';
import { Failure, Loading } from '../../ui/Feedback';
import { deliveryPath, studentPath, useOverview, useSupervision, type S } from './shared';
import './dashboard.css';

type Entry = S['B2OverviewItem'];
type Metric = { title: string; value: number; note: string; path: string; tone?: 'good' | 'warn' | 'muted' };

function deadlineText(day: string, row: Entry) {
  const due = row.delivery.deadline;
  if (!due) return '';
  // Both dates are civil days in the policy timezone. Never use elapsed local hours across DST.
  const days = (Date.parse(due) - Date.parse(day)) / 86_400_000;
  if (row.alert === 'overdue') return days === 0 ? '今日已逾期' : `逾期 ${-days} 天`;
  return days === 0 ? '今日到期' : `剩余 ${days} 天`;
}

function Staff({ row }: { row: Entry }) {
  return <>{row.teacherName ?? '未派教师'} / {row.advisorName ?? '未派学管'} · DDL {row.delivery.deadline?.slice(5)}</>;
}

function Highlights({ overview, week }: { overview: S['B2Overview']; week: S['B2Supervision'] }) {
  const { items, nearDays, businessDate } = overview;
  const near: Entry[] = [];
  const overdue = new Map<string, Entry>();
  let completed = 0;
  for (const row of items) {
    if (row.delivery.completed) completed++;
    if (row.alert === 'near') near.push(row);
    if (row.alert === 'overdue') overdue.set(row.delivery.id, row);
  }
  near.sort((a, b) => (a.delivery.deadline ?? '').localeCompare(b.delivery.deadline ?? ''));
  const window = nearDays ? `未来 ${nearDays} 天` : '今日';
  const metrics: Metric[] = [
    { title: '本部门学生', value: week.students, note: '按学生档案去重', path: '/academic/students' },
    { title: '已完成交付', value: completed, note: `共 ${items.length} 项交付`, path: '/academic/deliveries?progress=done', tone: 'good' },
    { title: '本周待跟进', value: week.missingStudents.length, note: `已跟进 ${week.followed} / 应跟进 ${week.due}`, path: '/academic/overview#supervision' },
    { title: '临近 DDL', value: near.length, note: `${window}交付`, path: '/academic/overview?alert=near', tone: 'muted' },
    { title: '逾期交付', value: overdue.size, note: '逾期自动纳入风险', path: '/academic/overview?alert=overdue', tone: 'warn' },
    { title: '风险学生', value: week.riskStudents.length, note: '逾期交付与回访风险', path: '/academic/risks', tone: 'warn' },
  ];
  const first = near[0];
  return <>
    <div className="academic-stats">{metrics.map(m => <PageLink key={m.path} to={m.path} className="academic-stat">
      <span>{m.title}</span><strong data-tone={m.tone}>{m.value}</strong><small>{m.note}</small>
    </PageLink>)}</div>
    <div className="academic-lists">
      <section aria-label="临近截止交付">
        <div className="panel-heading"><h2>{window}交付 · 当前{near.length}项</h2><PageLink to="/academic/overview?alert=near">交付列表 →</PageLink></div>
        {!near.length && <p>没有临近截止的交付。</p>}
        {near.slice(0, 4).map(row => <PageLink key={row.delivery.id} to={deliveryPath(row.delivery.id)} className="academic-priority">
          <span><strong>{row.studentName} · {row.delivery.content}</strong><small><Staff row={row} /> · {row.delivery.status}</small></span>
          <span className="deadline-badge">{deadlineText(businessDate, row)}</span>
        </PageLink>)}
      </section>
      <section aria-label="风险学生摘要">
        <div className="panel-heading"><h2>风险学生 · {week.riskStudents.length} 人</h2><PageLink to="/academic/risks">风险提醒 →</PageLink></div>
        {!week.riskStudents.length && <p>当前没有需要介入的学生。</p>}
        {week.riskStudents.slice(0, 4).map(student => {
          const reason = student.reasons[0];
          const linked = reason?.deliveryId && overdue.get(reason.deliveryId);
          const row = linked && linked.delivery.studentId === student.studentId && linked.delivery.version === reason?.deliveryVersion ? linked : undefined;
          const risk = reason?.riskLevel ? weeklyRiskLabels[reason.riskLevel] : '待核对';
          return <PageLink key={student.studentId} className="academic-priority" to={row ? deliveryPath(row.delivery.id) : studentPath(student.studentId)}>
            <span><strong>{student.name}{row && ` · ${row.delivery.content}`}</strong><small>{row ? <Staff row={row} /> : `查看学生计划 · ${student.reasons.length} 项风险原因`}</small></span>
            <span className="deadline-badge risk">{row ? deadlineText(businessDate, row) : risk}</span>
          </PageLink>;
        })}
      </section>
    </div>
    <div className="academic-strip today-focus"><img src="/workspace/Info1.svg" alt="" />
      <p>今日优先：{overdue.size > 0 && <>核对 <PageLink to="/academic/overview?alert=overdue">{overdue.size} 项逾期交付</PageLink>。 </>}
        {first && <><PageLink to={deliveryPath(first.delivery.id)}>{first.studentName} · {first.delivery.content}</PageLink> 于 {first.delivery.deadline} 交付。 </>}
        {week.missingStudents.length > 0 && <PageLink to="/academic/overview#supervision">本周还有 {week.missingStudents.length} 名学生待跟进。</PageLink>}
        {!overdue.size && !first && !week.missingStudents.length && (week.riskStudents.length ? <PageLink to="/academic/risks">请核对回访风险。</PageLink> : '暂无临近、逾期交付或待跟进事项。')}
      </p>
    </div>
  </>;
}

export default function AcademicHome() {
  const { session } = useWorkspace();
  const overview = useOverview();
  const supervision = useSupervision();
  const refresh = () => { void overview.refetch(); void supervision.refetch(); };
  const error = overview.error ?? supervision.error;
  const unapproved = error instanceof ApiFailure && error.problem.code === 'academic_policy_unapproved';
  return <div className="academic-home">
    <h1>教务工作台</h1>
    <p className="academic-caption">{session.departmentName}{overview.isSuccess && ` · 业务日 ${overview.data.businessDate}`}{supervision.isSuccess && ` · 本部门学生 ${supervision.data.students} 人`}</p>
    <div className="academic-strip"><img alt="" src="/workspace/Info.svg" />当前权限：仅{session.departmentName}学生与服务；分配后老师与学管自动获得对应学生必要资料权限。</div>
    {unapproved ? <section className="panel policy-notice">
      <h2>本部门尚未发布履约规则</h2>
      <p>临期提醒、风险名单和周跟进统计需按批准的部门规则计算。可以先查看新生交接，核对服务计划。</p>
      <div className="biz-actions"><PageLink to="/academic/students">查看入学规划</PageLink><PageLink to="/academic/library">管理开放资料</PageLink><button className="button outline" onClick={refresh}>重新读取规则</button></div>
    </section> : error ? <Failure error={error} retry={refresh} />
      : !overview.isSuccess || !supervision.isSuccess ? <Loading>正在读取交付与本周监管…</Loading>
      : overview.data.policyVersion !== supervision.data.policyVersion ? <div role="alert" className="error-panel">部门规则已更新。<button className="button outline" onClick={refresh}>重新加载</button></div>
      : <Highlights overview={overview.data} week={supervision.data} />}
  </div>;
}
