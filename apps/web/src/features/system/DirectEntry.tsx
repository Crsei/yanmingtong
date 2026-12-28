import { useQuery } from '@tanstack/react-query';
import { useRef, useState, type ReactNode } from 'react';
import { DownloadFile } from '../../ui/Business';
import { Empty, Loading } from '../../ui/Feedback';
import { stateLabel } from '../finance/shared';
import { ExternalLink, kindName } from '../teaching/common';
import StudentLogin from '../teaching/StudentLogin';
import NonHourlyRecords from '../teaching/NonHourlyRecords';
import EntryEditor, { type AdminRequest, type Entry, type Lesson, type Plan, type Unit } from './EntryEditor';
import styles from './DirectEntry.module.css';

type Balance = {
  currency: string; contractAmount?: string; received?: string; lessonCost?: string;
  unverifiedLessonCost: string; verifiedCost?: string; estimatedProfit?: string;
};
type Student = {
  id: string; name: string; code: string; salesName?: string; bloggerName?: string; plans: Plan[];
  lessonCount: number; lessonMinutes: number; pendingProofCount: number; unknownLessonCount: number; balances: Balance[];
};
const pageSize = 30;
const tabs = { students: '学生档案', lessons: '授课明细' };
type Tab = keyof typeof tabs;

function Records<T>({ request, route, revision, children }: {
  request: AdminRequest; route: `admin/${string}`; revision?: number; children: (rows: T[]) => ReactNode;
}) {
  const result = useQuery({
    queryKey: ['system', route, revision], gcTime: 0, staleTime: 0,
    queryFn: async (): Promise<T[]> => (await request(route)).json(),
  });
  if (result.isError) return <div className="error-panel" role="alert">
    {result.error instanceof TypeError ? '连接中断，请检查网络后重试。' : result.error.message}
    <button type="button" className="button outline" onClick={() => void result.refetch()}>重新加载</button>
  </div>;
  if (result.isPending) return <Loading />;
  return <>{children(result.data)}</>;
}

function money(currency: string, amount: string) {
  return currency === 'CNY' ? `¥${amount}` : `${currency} ${amount}`;
}

function StudentBalances({ student }: { student: Student }) {
  return <section className={styles.balances} aria-label="累计收支">
    <h3>累计收支</h3>
    {!student.balances.length && <p>暂无合同、收款或已登记金额，暂不计算利润。</p>}
    {student.balances.map(b => {
      const amount = (value: string | undefined, missing: string) => value == null ? missing : money(b.currency, value);
      return <dl key={b.currency} className={styles.amounts} aria-label={b.currency}>
        <div><dt>合同金额</dt><dd>{amount(b.contractAmount, '暂无合同')}</dd></div>
        <div><dt>已收款</dt><dd>{amount(b.received, '暂无收款')}</dd></div>
        <div><dt>登记授课成本</dt><dd>{amount(b.lessonCost, '无登记金额')}</dd></div>
        <div><dt>其中未核验</dt><dd>{b.lessonCost ? amount(b.unverifiedLessonCost, '') : '—'}</dd></div>
        <div><dt>已核验成本</dt><dd>{amount(b.verifiedCost, '暂无核验记录')}</dd></div>
        <div><dt>预计利润</dt><dd>{amount(b.estimatedProfit, b.contractAmount ? '成本待确认' : '暂无合同')}</dd></div>
      </dl>;
    })}
    {student.unknownLessonCount > 0 && <p className={styles.warning}>{student.unknownLessonCount} 次授课尚无登记金额或核验结果，暂不计算利润。</p>}
    <p className={styles.note}>预计利润 = 合同金额 − 已核验成本 − 未核验课时费，按币种分别计算。已核验成本含其他费用及冲补差，不代表已付款。课时费按原金额或登记时预估值统计，核验后只按核验结果扣减。</p>
  </section>;
}

function StudentRow({ student, unit, edit, open }: {
  student: Student; unit: Unit; edit: (entry: Entry) => void; open?: () => void;
}) {
  return <article className={styles.student} aria-label={`${student.name} ${student.code}`}>
    <div>
      <h3>{student.name}</h3><p className={styles.note}>学号 {student.code}</p>
      <p>销售：{student.salesName || '未关联'}</p><p>博主：{student.bloggerName || '未关联'}</p>
      {open && <button type="button" className="button outline" onClick={open}>学生详情</button>}
    </div>
    <div>
      <div className={styles.lessonSummary}>
        <strong>累计授课 {student.lessonCount} 次 · {student.lessonMinutes} 分钟{!open && ` · ${(student.lessonMinutes / 60).toFixed(2)} 小时`}</strong>
        {student.balances.map(b => b.lessonCost && <span key={b.currency}>登记授课成本 {money(b.currency, b.lessonCost)}</span>)}
        {student.unknownLessonCount > 0 && <span>{student.unknownLessonCount} 次金额待确认</span>}
        {student.pendingProofCount > 0 && <span className={styles.note}>代录课次中 {student.pendingProofCount} 次未提供参会截图</span>}
      </div>
      {student.plans.map((plan, index) => {
      const major = unit.majors.find(m => m.code === plan.major)?.name || plan.major || '未指定专业';
      const label = [student.plans.length > 1 && `计划 ${index + 1}`, major, plan.classType, plan.targetSchool].filter(Boolean).join(' · ');
      const target = { studentId: student.id, name: student.name, code: student.code, plan, label };
      return <section key={plan.id} className={styles.plan} aria-label={label}>
        <div>
          <p><strong>{label}</strong> {plan.serviceStatus && <span className="badge">{plan.serviceStatus}</span>}</p>
          <p className={styles.note}>学管：{plan.advisorName || '未指派'}</p>
          {plan.deliveries.length ? <ul>{plan.deliveries.map(task => <li key={task.id}>
            <b>{task.teacherName || '未派师'}</b> · {kindName(task.kind)} · {task.content}
          </li>)}</ul> : <p className={styles.note}>暂无交付任务</p>}
        </div>
        <div className={styles.actions}>
          <button type="button" className="text-action" onClick={() => edit({ action: 'studentProfile', ...target })}>更正档案</button>
          <button type="button" className="button outline" onClick={() => edit({ action: 'assignment', ...target })}>指派教师</button>
          <button type="button" className={styles.primary} onClick={() => edit({ action: 'lesson', ...target })}>登记授课</button>
        </div>
      </section>;
    })}{!student.plans.length && <p className={styles.note}>暂无服务计划，无法指派教师或登记授课。</p>}</div>
  </article>;
}

const dateTime = new Intl.DateTimeFormat('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
function LessonRow({ lesson: l, edit }: { lesson: Lesson; edit: (entry: Entry) => void }) {
  return <article className={styles.lesson} aria-label={`${l.studentName} ${l.occurredOn}`}>
    <div>
      <h3>{l.studentName} · {l.category}</h3>
      <p>授课教师：{l.teacherName}</p>
      <p className={styles.note}>授课日期：{l.occurredOn}</p>
      <p className={styles.note}>{l.legacy ? '历史授课' : l.quote ? '教师登记' : l.imported ? '表格导入' : '管理员代录'}{l.correctedFrom && ' · 已更正'}</p>
      {l.startedAt && <p className={styles.note}>{dateTime.format(new Date(l.startedAt))}{l.endedAt && ` 至 ${dateTime.format(new Date(l.endedAt))}`}</p>}
    </div>
    <div>
      <p className={styles.content}>{l.content}</p>
      <div className={styles.actions}>
        {l.proofUrl && <ExternalLink url={l.proofUrl}>查看录屏</ExternalLink>}
        {l.proofFileId && <DownloadFile id={l.proofFileId}>下载授课附件</DownloadFile>}
        {l.attendanceFileId && <DownloadFile id={l.attendanceFileId}>下载参会时间截图</DownloadFile>}
        {!l.legacy && !l.proofUrl && !l.proofFileId && !l.quote && <span className={styles.note}>授课证明未提供</span>}
        {l.attendancePending && <>
          <span className={styles.note}>参会截图未提供</span>
          {l.imported && !l.claimed && <button type="button" className="button outline" onClick={() => edit({ action: 'lessonAttendance', original: l })}>补传参会截图</button>}
        </>}
      </div>
    </div>
    <div className={styles.total}>
      {l.minutes == null ? <>
        <strong>待补时长 · 暂不结算</strong>
        <button type="button" className={styles.primary} onClick={() => edit({ action: 'lessonDuration', original: l })}>补录时长</button>
      </> : <>
        <strong>{l.units} 课时 · {l.minutes} 分钟</strong>
        <p className={styles.note}>实际时长 {(l.minutes / 60).toFixed(2)} 小时</p>
      </>}
      <p>{l.quote ? l.quote.amount ? `登记时预估 ${l.quote.currency} ${l.quote.amount}` : '登记时未核价' : l.fee ? `原课时费 ¥${l.fee}` : '未登记金额'}</p>
      {l.hourlyRate && <p className={styles.note}>时薪 ¥{l.hourlyRate} / 60 分钟</p>}
      {l.minutes == null ? null : l.claimState ? <p>申报{l.claimAmount && l.claimCurrency && ` ${money(l.claimCurrency, l.claimAmount)}`} · {stateLabel(l.claimState)}</p>
        : l.imported && l.fee && /[1-9]/.test(l.fee)
          ? <p className={styles.note}>财务待审核</p>
          : <p className={styles.note}>未申报</p>}
      {!l.claimed && !l.legacy && (l.teacherId
        ? <button type="button" className="text-action" onClick={() => edit({ action: 'lessonCorrection', original: l })}>更正课次</button>
        : <p className={styles.note}>原派师已变更，课次只读</p>)}
    </div>
  </article>;
}

function Department({ request, unit }: { request: AdminRequest; unit: Unit }) {
  const [tab, setTab] = useState<Tab>('students');
  const [keyword, setKeyword] = useState('');
  const [q, setQuery] = useState('');
  const [listOffset, setListOffset] = useState(0);
  const [detail, setDetail] = useState<{ id: string; offset: number }>();
  const offset = detail?.offset ?? listOffset;
  const [revision, refresh] = useState(0);
  const [entry, edit] = useState<Entry>();
  const [receipt, setReceipt] = useState('');
  const results = useRef<HTMLDivElement>(null);
  const params = new URLSearchParams({ department: unit.code, offset: String(offset) });
  if (detail) params.set('studentId', detail.id);
  else if (q) params.set('q', q);
  function search(next: Tab, text: string, message = '') {
    setTab(next); setListOffset(0); setKeyword(text); setQuery(text); setReceipt(message);
    refresh(n => n + 1);
  }
  function focusResults() {
    results.current?.scrollIntoView({ block: 'start' });
    results.current?.focus({ preventScroll: true });
  }
  function showDetail(id?: string) {
    setDetail(id ? { id, offset: 0 } : undefined);
    setReceipt(''); focusResults();
  }
  function page(next: number) {
    if (detail) setDetail({ id: detail.id, offset: next });
    else setListOffset(next);
    setReceipt(''); focusResults();
  }
  function list<T>(rows: T[], render: (row: T) => ReactNode) {
    return <>
      {rows.length ? rows.map((row, index) => index < pageSize && render(row)) : detail
        ? <Empty title="暂无授课记录">可在上方服务计划中登记授课，或通过「批量导入」导入课次。</Empty>
        : <Empty title={q ? '没有符合条件的记录' : `暂无${tabs[tab]}`}>
        {q ? '请更换关键词或重置搜索。' : tab === 'students' ? '点击「添加学生」即可建档，无需先签合同。' : '在「学生档案」中选择学生和服务计划，点击「登记授课」。'}
      </Empty>}
      {(offset > 0 || rows.length > pageSize) && <nav className={styles.pager} aria-label="记录分页">
        <button type="button" className="button outline" disabled={!offset} onClick={() => page(offset - pageSize)}>上一页</button>
        第 {offset / pageSize + 1} 页
        <button type="button" className="button outline" disabled={rows.length <= pageSize} onClick={() => page(offset + pageSize)}>下一页</button>
      </nav>}
    </>;
  }
  return <>
    {!detail && <div className={styles.toolbar}>
      <div className={styles.tabs} role="group" aria-label="记录类型">
        <button type="button" aria-pressed={tab === 'students'} onClick={() => search('students', '')}>学生档案</button>
        <button type="button" aria-pressed={tab === 'lessons'} onClick={() => search('lessons', '')}>授课明细</button>
      </div>
      <form className={styles.search} role="search" onSubmit={e => { e.preventDefault(); search(tab, keyword.trim()); }}>
        <input type="search" aria-label={`搜索${tabs[tab]}`} maxLength={120} value={keyword} onChange={e => setKeyword(e.target.value)}
          placeholder={tab === 'students' ? '学生姓名或学号' : '学生或教师姓名'} />
        <button type="submit" className="button outline">搜索</button>
        {(keyword || q) && <button type="button" className="text-action" onClick={() => search(tab, '')}>重置</button>}
      </form>
      <button type="button" className={styles.primary} onClick={() => edit({ action: 'student' })}>添加学生</button>
    </div>}
    <div ref={results} tabIndex={-1} className={styles.results} role={detail ? 'region' : undefined} aria-label={detail && '学生详情'}>
      {detail && <div className={styles.detailHeading}>
        <h2>学生详情</h2>
        <button type="button" className="button outline" onClick={() => showDetail()}>返回学生档案</button>
      </div>}
      {receipt && <p className={styles.success} role="status">{receipt} 可前往「操作日志」核对。</p>}
      {detail && <>
        <Records<Student> revision={revision} request={request} route={`admin/students?department=${unit.code}&studentId=${detail.id}`}>{([student]) =>
          student ? <>
            <StudentRow student={student} unit={unit} edit={edit} />
            <StudentLogin key={student.id} id={student.id} />
            <StudentBalances student={student} />
          </> : <Empty title="找不到该生的档案">请返回学生档案重新选择。</Empty>
        }</Records>
        <h3>授课记录</h3>
      </>}
      {tab === 'students' && !detail
        ? <Records<Student> revision={revision} request={request} route={`admin/students?${params}`}>{rows => list(rows, s =>
          <StudentRow key={s.id} student={s} unit={unit} edit={edit} open={() => showDetail(s.id)} />)}</Records>
        : <Records<Lesson> revision={revision} request={request} route={`admin/lessons?${params}`}>{rows => list(rows, l => <LessonRow key={l.id} lesson={l} edit={edit} />)}</Records>}
    </div>
    {!detail && <NonHourlyRecords department={unit.code} request={request} />}
    {entry && <EntryEditor request={request} unit={unit} entry={entry} close={() => edit(undefined)} saved={(name, message) => {
      edit(undefined);
      if (detail || entry.action === 'lessonAttendance' || entry.action === 'lessonDuration') {
        if (detail && (entry.action === 'lesson' || entry.action === 'lessonCorrection')) setDetail({ id: detail.id, offset: 0 });
        setReceipt(message); refresh(n => n + 1);
      } else search(entry.action === 'lesson' || entry.action === 'lessonCorrection' ? 'lessons' : 'students', name, message);
      focusResults();
    }} />}
  </>;
}

export default function DirectEntry({ request }: { request: AdminRequest }) {
  const [department, setDepartment] = useState('');
  return <section aria-label="学生与授课" className={styles.root}>
    <Records<Unit> request={request} route="admin/units">{units => {
      if (!units.length) return <Empty title="暂无部门">请先到「部门与专业」新建业务部门。</Empty>;
      const unit = units.length === 1 ? units[0] : units.find(d => d.code === department);
      return <>
        <div className={styles.scope}>
          <label>业务部门<select value={unit?.code ?? ''} onChange={e => setDepartment(e.target.value)}>
            {!unit && <option value="">请选择业务部门</option>}
            {units.map(d => <option key={d.id} value={d.code}>{d.name} · {d.code}</option>)}
          </select></label>
          <p className={styles.note}>{units.length === 1 ? '如需其他部门，请先到「部门与专业」新建业务部门。' : '直接录入正式档案和授课记录。费用由财务独立审核，不会自动付款。'}</p>
        </div>
        {unit ? <Department key={unit.id} unit={unit} request={request} /> : <Empty title="请选择学生的服务部门">选定后可建档、指派教师或登记授课，销售与博主可以来自其他部门。</Empty>}
      </>;
    }}</Records>
  </section>;
}
