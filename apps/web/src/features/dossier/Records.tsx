import { useState, type ReactNode } from 'react';
import type { components } from '@yanmingtong/api-client';
import { useWorkspace } from '../../lib/workspace';
import { weeklyRiskLabels } from '../../lib/weekly-risk';
import { DownloadFile, PageLink, Panel } from '../../ui/Business';
import { DossierDialog } from './DossierDialog';

type S = components['schemas'];
const labels: Record<string, string> = {
  active: '服务进行中',
  paper: '论文', portfolio: '作品集', patent: '专利', competition: '竞赛', writing: '文书', interview: '面试', other: '其他',
  lesson: '授课', fixed: '固定劳务', agency: '代理', expense: '支出', intermediary: '中介费', commission: '前端费用',
  draft: '草稿', submitted: '已提交', returned: '已退回', verified: '已核验', settling: '结算中', settled: '已结算',
};
export function term(value: string) { return labels[value] || value || '未登记'; }
export function Facts({ items }: { items: [string, ReactNode][] }) {
  return <dl className="biz-facts">{items.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value === '' || value == null ? '未登记' : value}</dd></div>)}</dl>;
}
export function When({ value }: { value: string }) {
  return <time dateTime={value}>{value.includes('T') ? new Date(value).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) + '（北京时间）' : value}</time>;
}
function External({ url, children }: { url: string; children: ReactNode }) {
  try {
    const parsed = new URL(url);
    if (['http:', 'https:'].includes(parsed.protocol) && !parsed.username && !parsed.password) return <a href={parsed.href} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">{children}（外部链接）</a>;
  } catch { /* Not an absolute web URL. Never navigate it. */ }
  return <span>链接格式不支持，无法打开</span>;
}

export function Profile({ data, actions }: { data: S['B5PProfile']; actions: ReactNode }) {
  const program = data.programs.length === 1 ? data.programs[0] : undefined;
  const projectFacts: [string, ReactNode][] = data.programs.length > 1
    ? [['入学信息', '各项目的班型、届别与来源见基础资料']]
    : [['班型 / 届别', [program?.classType, program?.cohort].filter(Boolean).join(' / ')],
       ['学生来源', program?.source], program?.targetSchool ? ['目标院校', program.targetSchool] : ['签约院校专业', program?.schoolMajor]];
  return <section className="panel dossier-profile" aria-label="学生基本信息">
    <div className="dossier-identity"><h2>{data.name}</h2>
      <span className="badge" data-tone="green">{program?.serviceStatus ? term(program.serviceStatus) : `${data.programs.length} 个入学项目`}</span>
      <details className="dossier-id"><summary>学生编号：{data.id.slice(0, 8)}…</summary>{data.id}</details>
      {actions}
    </div>
    <Facts items={[
      ['学校', data.school], ['年级 / 专业', [data.grade, data.major].filter(Boolean).join(' / ')],
      ...projectFacts,
    ]} />
  </section>;
}

function Restricted({ id }: { id: string }) {
  const { session } = useWorkspace();
  return <aside className="dossier-restricted" aria-label="档案查阅范围">
    <Panel title="合同与服务" actions={<span className="badge" data-tone="amber">销售 / 部门负责人</span>}>
      <h3>权限受限</h3><p>当前{session.role === 'academic' ? '教务' : '学管'}角色不展示合同金额与收款详情。</p>
      {session.role === 'academic' && <div className="dossier-hint"><PageLink to={`/academic/students/${id}`}>查看与维护入学规划</PageLink>
        <p>增加课程或服务项目，分配老师并设置交付期限。</p></div>}
    </Panel>
    <Panel title="财务情况" actions={<span className="badge" data-tone="amber">仅财务可见</span>}>
      <h3>财务数据已按角色隐藏</h3>
      <p>合同收款　·　教师成本　·　专利费用<br />学生成本　·　结算状态</p>
    </Panel>
  </aside>;
}

export function Programs({ data }: { data: S['B5PProfile'] }) {
  const { session } = useWorkspace();
  const restricted = session.role === 'academic' || session.role === 'advisor';
  return <div className={restricted ? 'dossier-columns' : undefined}>
    <Panel title="入学项目" actions={<span className="badge" data-tone="blue">{data.programs.length} 项</span>}>
      {data.programs.length ? data.programs.map(p => <article className="dossier-entry" key={p.leadId}>
        <h3>{p.schoolMajor || '未登记院校专业'}</h3><Facts items={[
          ['届别', p.cohort], ['班型', p.classType], ['学生来源', p.source],
          ...(session.role === 'director' ? [['目标院校', p.targetSchool], ['服务状态', p.serviceStatus && term(p.serviceStatus)]] satisfies [string, ReactNode][] : []),
          ['项目线索编号', <details className="dossier-id"><summary>{p.leadId.slice(0, 8)}…</summary>{p.leadId}</details>],
        ]} />{session.role === 'sales' && <PageLink to={`/sales/contracts/${p.leadId}`}>查看签单与初始服务</PageLink>}
      </article>) : <p>暂无入学项目。</p>}
    </Panel>
    {restricted && <Restricted id={data.id} />}
  </div>;
}

export function Meter({ percent }: { percent: number }) {
  return <span className="dossier-meter"><progress max={100} value={percent} aria-label="完成进度" />{percent}%</span>;
}

export function taskStatus(task: Pick<S['B5PTask'], 'status' | 'completed'>) {
  if (task.completed) return '已完成';
  return task.status === 'open' ? '进行中' : task.status || '未登记';
}

function Tasks({ items, progress }: { items: S['B5PTask'][]; progress?: Map<string, S['B5PProgress']> }) {
  const { session } = useWorkspace();
  return items.length ? <div>{items.map(t => {
    const latest = progress?.get(t.id);
    return <article className="dossier-entry dossier-delivery" key={t.id}>
      <div className="dossier-task"><span className="badge" data-tone="blue">{term(t.kind)}</span>
        <span>当前阶段：{latest?.description || taskStatus(t)}</span>
        {latest ? <span className="badge" data-tone="blue">完成度：{latest.percent}%</span>
          : <span className="badge" data-tone={t.completed ? 'green' : 'amber'}>{t.completed ? '已完成' : '未完成'}</span>}
      </div>
      <h3>{t.content}</h3><p>交付要求：{t.target || '未登记'}</p>
      <div className="dossier-task-meta">
        <span>截止日期：{t.deadline || '未设置'}</span>
        <details><summary>交付与人员信息</summary>
          <Facts items={[
            ['任务状态', taskStatus(t)], ['完成情况', t.completed ? '已完成' : '未完成'],
            ['授课老师编号', t.teacherId], ['学管编号', t.advisorId], ['交付编号', t.id],
          ]} />
        </details>
        {session.role === 'academic' && <PageLink to={`/academic/deliveries/${t.id}`}>维护服务、分配与截止日期</PageLink>}
      </div>
    </article>;
  })}</div> : <p>暂无交付节点。</p>;
}
function Balances({ contracts, receipts }: { contracts: S['B5PContract'][]; receipts?: boolean }) {
  return contracts.length ? <div className="dossier-balances">{contracts.map(c => <article className="dossier-entry" key={c.id}><h3>合同 · {c.currency}</h3>
    <Facts items={[
      ['应收', `${c.receivable} ${c.currency}`], ['已收', `${c.received} ${c.currency}`], ['待收', `${c.outstanding} ${c.currency}`], ['到期日', c.dueOn],
      ['合同编号', <details className="dossier-id"><summary>{c.id.slice(0, 8)}…</summary>{c.id}</details>],
    ]} />{receipts && <PageLink to={`/finance/receipts/${c.id}`}>查看与登记收款</PageLink>}
  </article>)}</div> : <p>暂无合同收款记录。</p>;
}
export function Contracts({ data, id }: { data: S['B5PContracts']; id: string }) {
  const { session } = useWorkspace();
  return <div className="dossier-columns">
    <Panel title="合同服务节点" actions={<span className="badge" data-tone="blue">交付任务 × {data.tasks.length}</span>}><Tasks items={data.tasks} /></Panel>
    <Panel title="签约与收款" actions={<span className="badge" data-tone="amber">销售 / 部门负责人</span>}>
      <Balances contracts={data.contracts} />
      {session.role === 'sales' && <PageLink to={`/sales/commissions/${id}`}>查看学生前端费用</PageLink>}
    </Panel>
  </div>;
}
export function Services({ data, id }: { data: S['B5PServices']; id: string }) {
  return <div className="dossier-columns">
    <Panel title="履约服务与人员分配" actions={<PageLink to={`/academic/students/${id}`}>增加服务或课程</PageLink>}>
      <Tasks items={data.tasks} />
    </Panel>
    <Restricted id={id} />
  </div>;
}
export function Learning({ data, id }: { data: S['B5PLearning']; id: string }) {
  const { session } = useWorkspace();
  const [sheet, setSheet] = useState<'progress' | 'lessons'>();
  const taskName = new Map(data.tasks.map(t => [t.id, t.content]));
  const latest = new Map<string, S['B5PProgress']>();
  for (const p of data.progress) {
    const previous = latest.get(p.deliveryId);
    if (!previous || Date.parse(previous.createdAt) < Date.parse(p.createdAt)) latest.set(p.deliveryId, p);
  }
  function lessons(items: S['B5PLesson'][]) {
    return <div className="table-scroll dossier-lessons" role="region" aria-label="授课记录列表" tabIndex={0}><table>
      <thead><tr><th>授课日期</th><th>教师编号</th><th>授课任务 / 实际时长与课时</th><th>凭证 / 录屏</th></tr></thead>
      <tbody>{items.map(l => <tr key={l.id}>
        <td><When value={l.occurredOn} /></td>
        <td><details className="dossier-id"><summary>{l.teacherId.slice(0, 8)}…</summary>{l.teacherId}</details></td>
        <td>{taskName.get(l.deliveryId) || l.deliveryId}<small>{l.minutes} 分钟 / {l.units} 课时</small></td><td>
          {l.proofFileId && <DownloadFile id={l.proofFileId}>下载授课凭证</DownloadFile>}
          {l.proofUrl && (session.systemPreview || session.previewAdminBindingId ? <span>录屏（预览中不可打开）</span> : <External url={l.proofUrl}>查看课程录屏</External>)}
          {!l.proofFileId && !l.proofUrl && '—'}
        </td>
      </tr>)}</tbody>
    </table></div>;
  }
  return <>
    <div className="dossier-columns">
      <Panel title="学习服务过程" actions={data.progress.length > 0 && <button className="text-action" onClick={() => setSheet('progress')}>查看全部进度 →</button>}>
        {data.tasks.length ? <ul className="dossier-processes">{data.tasks.map(t => {
          const progress = latest.get(t.id);
          return <li key={t.id} className="dossier-process">
            <strong>{term(t.kind)}</strong>
            <span>{progress?.description || t.content}</span>
            <span>{taskStatus(t)}</span>
            {progress ? <Meter percent={progress.percent} /> : <span>暂无进度登记</span>}
          </li>;
        })}</ul> : <p>暂无交付节点。</p>}
        <nav className="dossier-shortcuts" aria-label="学习记录索引">
          <a href="#dossier-deliveries">交付任务 · {data.tasks.length}</a>
          <a href="#dossier-lessons">授课记录 · {data.lessons.length}</a>
          <a href="#dossier-weekly">周跟进 · {data.weekly.length}</a>
          <a href="#dossier-outcomes">竞赛与专利 · {data.outcomes.length}</a>
          <a href="#dossier-materials">个人材料 · {data.materials.length}</a>
          <a href="#dossier-tickets">工单 · {data.tickets.length}</a>
        </nav>
      </Panel>
      <Restricted id={id} />
    </div>
    <div className="dossier-columns dossier-pair dossier-teaching">
      <div id="dossier-deliveries" tabIndex={-1}>
        <Panel title={`交付任务 × ${data.tasks.length}`} actions={data.progress.length > 0 && <button className="text-action" onClick={() => setSheet('progress')}>查看历史进度 →</button>}>
          <Tasks items={data.tasks} progress={latest} />
        </Panel>
      </div>
      <div id="dossier-lessons" tabIndex={-1}>
        <Panel title="课时与录屏" actions={data.lessons.length > 0 && <button className="text-action" onClick={() => setSheet('lessons')}>全部记录 →</button>}>
          {data.lessons.length ? lessons(data.lessons.slice(0, 3)) : <p>暂无授课或录屏记录。</p>}
        </Panel>
      </div>
    </div>
    {sheet && <DossierDialog title={sheet === 'progress' ? '学习进度' : '授课记录与课时'} onDismiss={() => setSheet(undefined)} drawer>
      {sheet === 'progress' ? data.progress.map(p => <article key={p.id} className="dossier-entry">
        <h3>{taskName.get(p.deliveryId) || p.deliveryId}</h3>
        <Meter percent={p.percent} /><p>{p.description}</p><When value={p.createdAt} /></article>) : lessons(data.lessons)}
    </DossierDialog>}
    <div className="dossier-columns dossier-pair dossier-supplements">
    <div id="dossier-weekly" tabIndex={-1}><Panel title="周跟进" actions={session.role === 'advisor' && <PageLink to={`/advising/students/${id}/followups`}>登记周跟进</PageLink>}>
    {data.weekly.length ? data.weekly.map(w => <article key={w.id} className="biz-card"><h3><When value={w.occurredOn} /></h3><Facts items={[
      ['联系结果', w.contactResult], ['学生产出', w.output], ['学生反馈', w.feedback], ['教师进度', w.teacherProgress], ['当前问题', w.issue], ['风险等级', weeklyRiskLabels[w.riskLevel]], ['风险说明', w.risk],
    ]} /></article>) : <p>暂无周跟进。</p>}
  </Panel></div>
  <div id="dossier-outcomes" tabIndex={-1}><Panel title="竞赛与专利成果">{data.outcomes.length ? data.outcomes.map(o => <article key={o.deliveryId} className="biz-card"><h3>{term(o.kind)} · {taskName.get(o.deliveryId) || o.deliveryId}</h3>
    <Facts items={[
      ['状态', o.detail.status], ['完成进度', o.detail.percent != null ? <Meter percent={o.detail.percent} /> : undefined], ['成果归属', o.detail.attribution],
    ]} />{o.detail.resultUrl && <External url={o.detail.resultUrl}>查看成果</External>}
    {session.role === 'academic' && (o.kind === 'competition' || o.kind === 'patent') && <PageLink to={`/${o.kind === 'competition' ? 'competitions' : 'patents'}/${o.deliveryId}`}>查看与更新项目成果</PageLink>}
  </article>) : <p>暂无已登记的竞赛或专利成果。</p>}</Panel></div>
  <div id="dossier-materials" tabIndex={-1}><Panel title="历史个人材料"><p className="biz-note">仅显示与当前任务关联的材料。原件仅学生本人和对应授课老师可下载。</p>
    {data.materials.length ? data.materials.map(m => <article key={m.id} className="biz-card"><h3>{m.title}</h3><Facts items={[
      ['类型', term(m.category)], ['关联任务', m.deliveryId && (taskName.get(m.deliveryId) || m.deliveryId)], ['登记时间', <When value={m.createdAt} />],
    ]} /></article>) : <p>暂无与当前任务关联的个人材料。</p>}
  </Panel></div>
  <div id="dossier-tickets" tabIndex={-1}><Panel title="工单处理">{data.tickets.length ? data.tickets.map(t => <article key={t.id} className="biz-card"><h3>{t.content}</h3><Facts items={[
    ['创建时间', <When value={t.createdAt} />], ['处理状态', t.closedAt ? '已关闭' : '待处理'], ['关闭时间', t.closedAt && <When value={t.closedAt} />],
  ]} /><PageLink to={`/tickets/${t.id}`}>查看工单</PageLink></article>) : <p>暂无关联工单。</p>}</Panel></div>
  </div></>;
}
export function Finance({ data, id }: { data: S['B5PFinance']; id: string }) {
  return <><div className="dossier-columns dossier-pair"><Panel title="合同收款与到期日"><Balances contracts={data.contracts} receipts /></Panel>
    <Panel title="已核实学生成本" actions={<PageLink to={`/finance/ledgers?scope=student&resource=${id}`}>查看学生个人账本</PageLink>}>
      {data.costs.length ? data.costs.map(c => <article key={c.currency} className="biz-card"><h3>{c.currency}</h3><Facts items={[
        ['已核实成本', c.accrued], ['已支付', c.paid],
      ]} /></article>) : <p>暂无已核实成本。</p>}
    </Panel></div><Panel title="费用申报与结算"><p className="biz-note">以下为逐笔申报。未核实金额不计入上方汇总，各币种分别列示。</p>
      {data.lines.length ? data.lines.map(l => <article key={l.id} className="biz-card"><h3>{term(l.kind)} · {term(l.category)}</h3><Facts items={[
        ['收支方向', l.direction === 'in' ? '收入' : '支出'], ['对方编号', l.payeeId], ['申报金额', `${l.amount} ${l.currency}`],
        ['已付', `${l.paid} ${l.currency}`], ['未付', `${l.outstanding} ${l.currency}`], ['审核状态', term(l.state)], ['结算编号', l.settlementId],
      ]} /><div className="biz-actions">{l.state !== 'draft' && <PageLink to={`/finance/reviews/${l.id}`}>查看费用核验记录</PageLink>}
        {l.settlementId && <PageLink to={`/finance/settlements/${l.settlementId}`}>查看结算与付款明细</PageLink>}</div></article>) : <p>暂无费用申报。</p>}
    </Panel></>;
}
