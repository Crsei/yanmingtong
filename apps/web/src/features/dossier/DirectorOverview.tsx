import { useState } from 'react';
import type { components } from '@yanmingtong/api-client';
import { Panel } from '../../ui/Business';
import { patentTypes, statuses } from '../cases/model';
import { DossierDialog } from './DossierDialog';
import { Facts, Meter, taskStatus, term, When } from './Records';
import { LessonLedger } from '../teaching/LessonLedger';

type S = components['schemas'];
type Overview = S['B5POverview'];
const patentStages: Readonly<Record<string, string>> = statuses;

// Keep all decimal places supplied by finance, even outside JS's safe integer range.
function money(value: string) {
  const [whole = '', fraction = ''] = value.split('.');
  return `${whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')}.${fraction.padEnd(2, '0')}`;
}

function cost(value?: S['B5PCostSummary'], label = '应付') {
  return value ? `${label} ${money(value.accrued)} / 已付 ${money(value.paid)}` : '暂无已核实记录';
}

function Summary({ totals, programs }: { totals: Overview['totals']; programs: S['B5PProgram'][] }) {
  const classes = Array.from(new Set(programs.map(p => p.classType).filter(Boolean)));
  return <Panel title="合同与服务" actions={<span className="badge" data-tone="amber">部门负责人 · 只读</span>}>
    {classes.length > 0 && <h3 className="dossier-classes">{classes.join('、')}</h3>}
    <h3>授权财务摘要</h3>
    {totals.length ? totals.map(({ currency, contracts, lessons, patents, costs }) =>
      <article className="dossier-currency" key={currency} aria-label={`${currency} 财务摘要`}>
        <h4>{currency}</h4>
        <Facts items={[
          ['合同 / 收款', contracts ? `应收 ${money(contracts.receivable)} / 已收 ${money(contracts.received)} · 未收 ${money(contracts.outstanding)}` : '暂无合同'],
          ['教师课时成本', cost(lessons)], ['专利成本', cost(patents)],
          ['全部成本', cost(costs, '归集')],
          ['结算情况', costs ? `未付 ${money(costs.unpaid)}${costs.settling != null ? ` · 其中结算中 ${money(costs.settling)}` : ''}` : '暂无结算依据'],
        ]} />
      </article>) : <p>暂无合同收款或已核实成本记录。</p>}
    <p className="biz-note">仅汇总本部门该学生的收支，按原币种列示。成本已扣除冲回，不提供个人报酬明细、收款账户或付款凭证。</p>
  </Panel>;
}

export function DirectorOverview({ data, programs }: { data: Overview; programs: S['B5PProgram'][] }) {
  const [history, setHistory] = useState(false);
  const [lessonPlan, setLessonPlan] = useState('');
  const names = new Map(data.tasks.map(t => [t.id, t.content]));
  // Server order is (created_at, id), so ties resolve the same way as service quality reports.
  const latest = new Map<string, S['B5PProgress']>();
  for (const item of data.progress) latest.set(item.deliveryId, item);
  return <>
    <div className="dossier-columns dossier-overview">
      <Panel title="学习服务过程" actions={data.progress.length > 0 && <button type="button" className="text-action" onClick={() => setHistory(true)}>查看全部进度 →</button>}>
        {data.tasks.length ? <ul className="dossier-processes">{data.tasks.map(task => {
          const stage = latest.get(task.id);
          const percent = stage?.percent ?? task.casePercent;
          const milestone = task.patentType && task.caseStatus
            ? `${patentTypes[task.patentType]} · ${patentStages[task.caseStatus]}` : task.caseStatus;
          return <li className="dossier-process" key={task.id}>
            <strong>{term(task.kind)}</strong>
            <div>{task.content}<small>{milestone || stage?.description || taskStatus(task)}</small>
              {milestone && stage && <small>{stage.description}</small>}</div>
            <span>{task.teacherName || '未分配'}</span>
            {percent != null ? <Meter percent={percent} /> : <span>暂无进度登记</span>}
          </li>;
        })}</ul> : <p>暂无交付任务。</p>}
        <nav className="dossier-shortcuts" aria-label="学习记录索引">
          <a href="#dossier-deliveries">交付任务 · {data.tasks.length}</a>
          <a href="#dossier-lessons">授课记录 · {data.lessons.length}</a>
          <a href="#dossier-weekly">学管周跟进 · {data.weekly.length}</a>
        </nav>
      </Panel>
      <Summary totals={data.totals} programs={programs} />
    </div>
    <div className="dossier-columns dossier-pair">
      <div id="dossier-lessons" tabIndex={-1}><Panel title="授课记录">
        {data.lessons.length ? <p>已登记 {data.lessons.length} 次授课 · {data.lessons.reduce((total, lesson) => total + lesson.minutes, 0)} 分钟</p> : <p>暂无授课记录。</p>}
        {programs.length > 0 && <label className="biz-field"><span>按服务计划查看完整课次</span>
          <select value={lessonPlan} onChange={event => setLessonPlan(event.target.value)}>
            <option value="">选择服务计划</option>
            {programs.map((program, index) => <option value={program.leadId} key={program.leadId}>计划 {index + 1} · {program.schoolMajor || program.classType || '服务计划'} · {program.cohort || '未填届别'}</option>)}
          </select>
        </label>}
        {lessonPlan && <LessonLedger planId={lessonPlan} />}
      </Panel></div>
      <div id="dossier-weekly" tabIndex={-1}><Panel title="学管周跟进">
        {data.weekly.length ? data.weekly.map(w => <article className="dossier-entry" key={w.id}>
          <h3><When value={w.occurredOn} /></h3>
          <Facts items={[['联系结果', w.contactResult], ['学生产出', w.output], ['学生反馈', w.feedback], ['教师进度', w.teacherProgress]]} />
        </article>) : <p>暂无周跟进记录。</p>}
      </Panel></div>
    </div>
    <div id="dossier-deliveries" tabIndex={-1} className="dossier-overview-tasks"><Panel title="交付任务">
      {data.tasks.length ? data.tasks.map(t => <article className="dossier-entry" key={t.id}>
        <h3>{term(t.kind)} · {t.content}</h3>
        <Facts items={[['交付要求', t.target], ['授课老师', t.teacherName || '未分配'], ['截止日期', t.deadline || '未设置'], ['任务状态', taskStatus(t)]]} />
      </article>) : <p>暂无交付任务。</p>}
    </Panel></div>
    {history && <DossierDialog title="学习进度" drawer onDismiss={() => setHistory(false)}>
      {data.progress.map(p => <article className="dossier-entry" key={p.id}>
        <h3>{names.get(p.deliveryId)}</h3><Meter percent={p.percent} /><p>{p.description}</p><When value={p.createdAt} />
      </article>)}
    </DossierDialog>}
  </>;
}
