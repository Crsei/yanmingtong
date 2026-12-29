import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Pager, Panel, QueryState } from '../../ui/Business';
import { amountText } from '../payroll/display';
import { Status } from './Presentation';
import { Grid, limit, nextKey, None, size, stateLabel, type Schema } from './shared';
import styles from './DepartmentBooks.module.css';

type Student = Schema['B4SharedStudents']['items'][number];

function Lessons({ department, studentId }: { department: string; studentId: string }) {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const lessons = useQuery({
    queryKey: ['portal', 'money', session.bindingId, 'shared', department, 'lessons', studentId, cursor],
    staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/shared-departments/{id}/lessons', {
      signal, params: { path: { id: department }, query: { studentId, cursor, limit } },
    })),
  });
  return <QueryState query={lessons}>{({ items }) => <>
    {!items.length && <None>没有可查看的授课记录。</None>}
    {items.slice(0, size).map(l => <div className={styles.lesson} key={l.id}>
      <div><time>{l.occurredOn}</time><br />{l.teacherName}</div>
      <div>{l.course}<br />{l.minutes} 分钟</div>
      <div><small>原课费 / 报价</small>{l.originalCurrency && l.originalFee ? amountText(l.originalCurrency, l.originalFee) : '未记录'}</div>
      <div><small>费用单金额</small>{l.claimCurrency && l.claimAmount ? amountText(l.claimCurrency, l.claimAmount) : '—'}</div>
      <div>{l.claimState ? <Status state={l.claimState}>{stateLabel(l.claimState)}</Status>
        : l.awaitingReview ? <Status state="pending">待核对 · 未建单</Status> : '未建单'}
        {l.missingRecording && <small className="money-note">授课证明未提供</small>}
        {l.missingProof && <small className="money-note">参会截图未提供</small>}
      </div>
    </div>)}
    <Pager cursor={cursor} next={nextKey(items, l => l.id)} onChange={setCursor} />
  </>}</QueryState>;
}

function Account({ student, departmentName }: { student: Student; departmentName: string }) {
  const [open, setOpen] = useState(false);
  return <article className={styles.account}>
    <header>
      <strong>{student.name} · {student.code}</strong>
      <span>{departmentName}</span>
      <span>{student.lessonCount} 课次 · {student.minutes} 分钟</span>
      {student.missingProofCount > 0 && <span className="biz-note">参会截图未提供 {student.missingProofCount} 课次</span>}
      {student.lessonCount > 0 && <button type="button" className="text-action" aria-expanded={open}
        onClick={() => setOpen(!open)}>{open ? '收起课次' : '查看课次'}</button>}
    </header>
    {student.balances.length === 0 && <p className="biz-note">暂无合同或已知金额的费用。</p>}
    {student.balances.map(b => {
      const money = (amount: string) => amountText(b.currency, amount);
      const noContract = /^0(?:\.0+)?$/.test(b.contractAmount);
      return <dl className={styles.balance} key={b.currency}>
        <div><dt>合同金额 · {b.currency}</dt><dd>{noContract ? '无同币种合同' : money(b.contractAmount)}</dd></div>
        <div><dt>已收款</dt><dd>{money(b.received)}</dd></div>
        <div><dt>课次原始成本</dt><dd>{money(b.lessonCost)}</dd></div>
        <div><dt>已核验成本</dt><dd>{money(b.verifiedCost)}</dd></div>
        <div><dt>未核验课费</dt><dd>{money(b.unverifiedLessonCost)}</dd></div>
        <div><dt>预计利润</dt><dd>{b.estimatedProfit ? money(b.estimatedProfit) : noContract ? '—' : '成本不全'}</dd></div>
      </dl>;
    })}
    {open && <Lessons department={student.departmentId} studentId={student.id} />}
  </article>;
}

type Scope = { department: string; names: Map<string, string> };

function Students({ department, names }: Scope) {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [input, setInput] = useState('');
  const [q, setQuery] = useState('');
  const students = useQuery({
    queryKey: ['portal', 'money', session.bindingId, 'shared', department, 'students', q, cursor],
    staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/shared-departments/{id}/students', {
      signal, params: { path: { id: department || 'all' }, query: { q: q || undefined, cursor, limit } },
    })),
  });
  return <>
    <form className={styles.filters} onSubmit={e => {
      e.preventDefault();
      const term = input.trim();
      if (term === q && !cursor) void students.refetch();
      setQuery(term); setCursor(undefined);
    }}>
      <label className="biz-field">学生姓名或编号<input type="search" maxLength={128} value={input} onChange={e => setInput(e.target.value)} /></label>
      <button type="submit" className="biz-primary">查询学生</button>
    </form>
    <p className="biz-note">预计利润按币种计算：合同金额 − 已核验成本 − 未核验课费。原始成本不重复扣除，核验不代表已付款。</p>
    <QueryState query={students}>{({ items }) => <>
      {!items.length && <None>当前范围没有符合条件的学生。</None>}
      {items.slice(0, size).map(student => <Account key={student.id} student={student} departmentName={names.get(student.departmentId)!} />)}
      <Pager cursor={cursor} next={nextKey(items, s => s.id)} onChange={setCursor} />
    </>}</QueryState>
  </>;
}

const sections = {
  students: '学生与课时', contracts: '签约合同', receipts: '收款流水', nonHourly: '非课时费用',
  claims: '费用单', settlements: '月结单', payments: '实付流水', budgets: '预算与义务', forecasts: '预计成本',
};
type Section = keyof typeof sections;

function Entries({ department, names, section }: Scope & { section: Exclude<Section, 'students'> }) {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const query = useQuery({
    queryKey: ['portal', 'money', session.bindingId, 'shared', department, section, cursor],
    staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/company-entries', {
      signal, params: { query: { departmentId: department || undefined, section, cursor, limit } },
    })),
  });
  const contract = section === 'contracts';
  const balances = contract || section === 'claims' || section === 'settlements';
  const heads = ['部门 / 期间', '对象 / 明细', contract ? '合同应收' : section === 'budgets' ? '预算上限' : '金额'];
  if (balances) heads.push(contract ? '已收 / 未收' : '已付 / 余额');
  heads.push(contract ? '余款到期日 / 合同编号' : '状态 / 关联编号');
  return <QueryState query={query}>{({ items }) => <>
    {!items.length ? <None>当前范围暂无{sections[section]}。</None> : <Grid heads={heads}>
      {items.slice(0, size).map(row => <tr key={row.id}>
        <td>{names.get(row.departmentId)}<br />{row.period}</td>
        <td className="money-copy">{row.party}<br />{row.detail}</td>
        <td className="money-value">{amountText(row.currency, row.amount)}</td>
        {balances && <td>{amountText(row.currency, row.applied!)}<br />{amountText(row.currency, row.remaining!)}</td>}
        <td className={styles.reference}>{row.state && <span>{row.state === 'verify' ? '已核验' : row.state === 'reject' ? '已驳回' : stateLabel(row.state)}</span>}
          {row.reference && <small>{row.reference}</small>}{!row.state && !row.reference && '—'}</td>
      </tr>)}
    </Grid>}
    <Pager cursor={cursor} next={nextKey(items, row => row.id)} onChange={setCursor} />
  </>}</QueryState>;
}

function Summary({ data }: { data: Schema['B4SharedDepartments'] }) {
  return <>
    {data.totals.map(b => {
      const money = (amount: string) => amountText(b.currency, amount);
      return <dl key={b.currency} className={styles.balance}>
        <div><dt>合同应收 · {b.currency}</dt><dd>{money(b.receivable)}</dd></div>
        <div><dt>累计实收</dt><dd>{money(b.received)}</dd></div>
        <div><dt>合同未收</dt><dd>{money(b.outstanding)}</dd></div>
        <div><dt>已核验净成本</dt><dd>{money(b.accrued)}</dd></div>
        <div><dt>净实付 / 未付</dt><dd>{money(b.paid)} / {money(b.unpaid)}</dd></div>
        <div><dt>预计利润</dt><dd>{b.estimatedProfit ? money(b.estimatedProfit) : '—'}</dd></div>
        <div><dt>原始课费</dt><dd>{money(b.lessonCost)}</dd></div>
        <div><dt>未核验课费</dt><dd>{money(b.unverified)}</dd></div>
        <div><dt>非课时登记 · 未驳回</dt><dd>{money(b.nonHourly)}</dd></div>
      </dl>;
    })}
    {!data.totals.length && <p className="biz-note">暂无合同或已登记金额，可在下方查看学生和课次。</p>}
    <p className="biz-note">预计利润 = 合同应收 − 已核验净成本 − 未核验课费。无合同或课费不全时不估算。非课时登记单列，不等于实付。</p>
  </>;
}

export function DepartmentBooks({ initial }: { initial?: Section }) {
  const { api, session } = useWorkspace();
  const client = useQueryClient();
  const [department, setDepartment] = useState('');
  const [section, setSection] = useState(initial);
  const enabled = (session.role === 'finance' || session.role === 'director') &&
    !session.systemAdmin && !session.systemPreview && !session.previewAdminBindingId;
  const queryKey = ['portal', 'money', session.bindingId, 'shared'];
  const summary = useQuery({
    queryKey: [...queryKey, department, 'summary'], enabled, staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/shared-departments', {
      signal, params: { query: { departmentId: department || undefined } },
    })),
  });
  if (!enabled || (summary.isSuccess && !summary.data.items.length)) return null;
  return <QueryState query={summary}>{data => {
    const names = new Map(data.items.map(d => [d.id, `${d.name} · ${d.code}`]));
    return <Panel title="全公司财务账目 · 只读" actions={<button type="button" className="text-action" disabled={summary.isFetching}
      onClick={() => void client.invalidateQueries({ queryKey })}>刷新账目</button>}>
      <div className={styles.filters}>
        <label className="biz-field">财务查看范围<select value={department} onChange={e => setDepartment(e.target.value)}>
          <option value="">全部部门</option>
          {data.items.map(d => <option key={d.id} value={d.id}>{names.get(d.id)}</option>)}
        </select></label>
        <strong>{data.students} 名学生 · {data.lessons} 课次</strong>
        <span className="biz-note">全部期间 · 仅筛选此账目，不改变本部门办理范围</span>
      </div>
      <Summary data={data} />
      <div className={styles.sections} role="group" aria-label="查看财务明细">
        {(Object.keys(sections) as Section[]).map(key => <button type="button" key={key}
          aria-pressed={section === key} onClick={() => setSection(section === key ? undefined : key)}>{sections[key]}</button>)}
      </div>
      {section && (section === 'students' ? <Students key={department} department={department} names={names} />
        : <Entries key={department + section} department={department} names={names} section={section} />)}
    </Panel>;
  }}</QueryState>;
}
