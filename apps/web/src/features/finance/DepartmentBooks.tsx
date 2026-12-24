import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Pager, Panel, QueryState } from '../../ui/Business';
import { amountText } from '../payroll/display';
import { Status } from './Presentation';
import { limit, nextKey, None, size, stateLabel, type Schema } from './shared';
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

function Account({ student, department }: { student: Student; department: string }) {
  const [open, setOpen] = useState(false);
  return <article className={styles.account}>
    <header>
      <strong>{student.name} · {student.code}</strong>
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
    {open && <Lessons department={department} studentId={student.id} />}
  </article>;
}

function Students({ department }: { department: string }) {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [input, setInput] = useState('');
  const [q, setQuery] = useState('');
  // An old page must not reappear from cache after a grant has been revoked.
  const students = useQuery({
    queryKey: ['portal', 'money', session.bindingId, 'shared', department, 'students', q, cursor],
    staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/shared-departments/{id}/students', {
      signal, params: { path: { id: department }, query: { q: q || undefined, cursor, limit } },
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
      {!items.length && <None>该部门没有符合条件的学生。</None>}
      {items.slice(0, size).map(student => <Account key={student.id} student={student} department={department} />)}
      <Pager cursor={cursor} next={nextKey(items, s => s.id)} onChange={setCursor} />
    </>}</QueryState>
  </>;
}

export function DepartmentBooks() {
  const { api, session } = useWorkspace();
  const client = useQueryClient();
  const [selected, setSelected] = useState<string>();
  const enabled = session.role === 'finance' && !session.systemPreview && !session.previewAdminBindingId;
  const queryKey = ['portal', 'money', session.bindingId, 'shared'];
  const grants = useQuery({
    queryKey, enabled, staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/shared-departments', { signal })),
  });
  if (!enabled) return null;
  return <Panel title="跨部门账目 · 只读" actions={<button type="button" className="text-action" disabled={grants.isFetching}
    onClick={() => void client.invalidateQueries({ queryKey })}>刷新授权与账目</button>}>
    <QueryState query={grants}>{({ items }) => {
      if (!items.length) return <p className="biz-note">当前财务岗位未获跨部门只读授权。请联系超级管理员在「员工与权限」中单独授权。</p>;
      const department = selected === undefined && items.length === 1 ? items[0]?.id : items.find(d => d.id === selected)?.id;
      return <>
        <div className={styles.filters}>
          <label className="biz-field">授权业务部门<select value={department ?? ''} onChange={e => setSelected(e.target.value)}>
            <option value="">请选择部门</option>
            {items.map(d => <option key={d.id} value={d.id}>{d.name} · {d.code}</option>)}
          </select></label>
          <span className="biz-note">仅供核对，不含审核、收付款、附件或录屏权限。</span>
        </div>
        {department && <Students key={department} department={department} />}
      </>;
    }}</QueryState>
  </Panel>;
}
