import { useState, type FormEvent, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, Pager, QueryState } from '../../ui/Business';
import { PrivateUpload } from '../../ui/PrivateUpload';
import type { AdminRequest } from '../system/EntryEditor';
import { ExternalLink, field, safeUrl, useAppend, type Schema } from './common';
import { LessonCategory } from './LessonCategory';
import styles from './NonHourlyRecords.module.css';

type Props = { department?: string; request?: AdminRequest };
type Staff = { id: string; name: string; identifier: string; department: string; role: Schema['Role']; major: string };
type RecordItem = Schema['NonHourlyRecord'];
const states = { pending: '待核验', verified: '已核验', rejected: '已驳回' };

function Entry({ department, staff, save, disabled }: {
  department?: string; staff?: Staff[]; save: (body: Schema['NonHourlyInput']) => void; disabled: boolean;
}) {
  const { session } = useWorkspace();
  const [category, setCategory] = useState('');
  const [proofFileId, setProof] = useState<string>();
  const [attendanceFileId, setAttendance] = useState<string>();
  const [proofPending, setProofPending] = useState(false);
  const [attendancePending, setAttendancePending] = useState(false);
  const [error, setError] = useState('');
  const uploading = proofPending || attendancePending;
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (disabled || uploading || !category) return;
    const data = new FormData(e.currentTarget);
    const content = field(data, 'content');
    const proofUrl = field(data, 'proofUrl');
    if (!content) { setError('内容不能只包含空白。'); return; }
    if (proofUrl && !safeUrl(proofUrl)) { setError('请使用不含用户名和密码的 HTTP(S) 链接。'); return; }
    setError('');
    save({
      department, employeeId: department ? field(data, 'employeeId') : undefined,
      period: field(data, 'period'), subject: field(data, 'subject') || undefined, content, category,
      amount: field(data, 'amount'), reference: field(data, 'reference') || undefined,
      proofUrl: proofUrl || undefined, proofFileId, attendanceFileId,
    });
  }
  if (staff && !staff.length) return <p className="biz-note">本部门暂无可选的在职员工。</p>;
  return <form aria-label="登记非课时记录" onSubmit={submit} autoComplete="off">
    <fieldset className={styles.entry} disabled={disabled}>
      {staff && <label className="biz-field">所属员工<select name="employeeId" required defaultValue="">
        <option value="">请选择本部门员工</option>
        {staff.map(person => <option key={person.id} value={person.id}>
          {person.name} · {roleLabel(person.role)}{person.major && ` / ${person.major}`} · {person.identifier}
        </option>)}
      </select></label>}
      <label className="biz-field">月份或日期<input name="period" required maxLength={10} pattern="[0-9]{4}-[0-9]{2}(-[0-9]{2})?" placeholder="YYYY-MM 或 YYYY-MM-DD" title="如 2026-03 或 2026-03-15" /></label>
      <label className="biz-field">学生姓名或项目（选填）<input name="subject" maxLength={128} /></label>
      <LessonCategory value={category} onChange={setCategory} label="类别" />
      <label className="biz-field">金额（元）<input name="amount" required inputMode="decimal" pattern="(?!0+(\.0+)?$)[0-9]{1,10}(\.[0-9]{1,2})?" title="请输入正数，整数最多 10 位，小数最多 2 位" /></label>
      <label className="biz-field">来源编号（选填）<input name="reference" maxLength={80} /></label>
      <label className={`biz-field ${styles.wide}`}>内容<textarea name="content" rows={2} required maxLength={2048} /></label>
      <label className={`biz-field ${styles.wide}`}>录屏或网盘链接（选填）<input name="proofUrl" type="url" maxLength={2048} placeholder="https://" /></label>
      <div className={styles.attachments}>
        <PrivateUpload label="相关凭证（选填）" purpose="finance_evidence" resourceId={session.userId} disabled={disabled}
          onReady={file => setProof(file?.id)} onPendingChange={setProofPending} />
        <PrivateUpload label="参会时间截图（选填）" purpose="finance_evidence" resourceId={session.userId} imageOnly disabled={disabled}
          onReady={file => setAttendance(file?.id)} onPendingChange={setAttendancePending} />
      </div>
      {error && <p className={`error-panel ${styles.wide}`} role="alert">{error}</p>}
      <div className={styles.actions}>
        <button type="submit" className={`button ${styles.primary}`} disabled={uploading || !category}>登记非课时记录</button>
        {uploading && <span role="status">请完成上传或移除未确认的文件。</span>}
      </div>
    </fieldset>
  </form>;
}

function StaffEntry({ department, request, children }: Required<Props> & { children: (staff: Staff[]) => ReactNode }) {
  const query = useQuery({
    queryKey: ['system', 'recordStaff', department], staleTime: 0, gcTime: 0,
    queryFn: async (): Promise<Staff[]> => (await request(`admin/recordStaff?department=${encodeURIComponent(department)}`)).json(),
  });
  return <QueryState query={query}>{children}</QueryState>;
}

function Review({ item }: { item: RecordItem }) {
  const { api } = useWorkspace();
  const [reason, setReason] = useState('');
  const action = useAppend();
  function review(decision: Schema['NonHourlyReviewInput']['decision']) {
    void action.run(async () => {
      const saved = dataOrThrow(await api.POST('/non-hourly-records/{id}/review', {
        params: { path: { id: item.id } }, body: { decision, reason: reason.trim() || undefined },
      }));
      return `${saved.reference} ${states[saved.state]}，未入账或付款。`;
    }, () => setReason(''));
  }
  return <details className={styles.review}>
    <summary>独立核验</summary>
    <label className="biz-field">核验意见（选填）<textarea rows={2} maxLength={2048} disabled={action.disabled} value={reason} onChange={e => setReason(e.target.value)} /></label>
    <div className={styles.actions}>
      <button type="button" className="biz-primary" disabled={action.disabled} onClick={() => review('verify')}>确认核验</button>
      <button type="button" className="button outline" disabled={action.disabled} onClick={() => review('reject')}>驳回记录</button>
    </div>
    {action.feedback}
  </details>;
}

function Records({ department, request }: Props) {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [draft, setDraft] = useState(0);
  const action = useAppend();
  const finance = !department && session.role === 'finance';
  const query = useQuery({
    queryKey: ['portal', 'non-hourly-records', department, cursor],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/non-hourly-records', { params: { query: { department, cursor, limit: 25 } }, signal })),
  });
  function save(body: Schema['NonHourlyInput']) {
    void action.run(async () => {
      const saved = dataOrThrow(await api.POST('/non-hourly-records', { body }));
      return `已登记 ${saved.reference}，等待财务独立核验。`;
    }, () => { setDraft(n => n + 1); setCursor(undefined); });
  }
  const entry = (staff?: Staff[]) => <Entry key={draft} department={department} staff={staff} save={save} disabled={action.disabled} />;
  return <>
    <p className={styles.note}>{finance ? `${session.departmentName} · 请核对员工、期间、内容和金额。` : '无需学生档案或教学任务，不创建学生或课次。'}核验不自动入账或付款。</p>
    {department && request ? <StaffEntry department={department} request={request}>{entry}</StaffEntry> : !finance && entry()}
    {action.feedback}
    <div className={styles.heading}><h3>{finance || department ? '本部门非课时记录' : '我的非课时记录'}</h3>
      <button type="button" className="text-action" disabled={query.isFetching} onClick={() => void query.refetch()}>刷新非课时记录</button>
    </div>
    <QueryState query={query}>{page => <>
      {page.items.length ? <div className="table-scroll"><table className={styles.table} aria-label="非课时记录明细">
        <thead><tr><th>月份或日期 / 编号</th><th>员工 / 对象</th><th>内容 / 类别</th><th>金额（元）</th><th>凭证 / 截图</th><th>核验状态</th></tr></thead>
        <tbody>{page.items.map(item => <tr key={item.id}>
          <td>{item.period}<small>{item.reference}</small></td>
          <td>{item.employeeName}{item.subject && <small>{item.subject}</small>}</td>
          <td className={styles.content}>{item.content}<small>{item.category}</small></td>
          <td>{item.amount}</td>
          <td>{item.proofUrl && <ExternalLink url={item.proofUrl}>查看链接</ExternalLink>}
            {item.proofFileId && <DownloadFile id={item.proofFileId}>下载相关凭证</DownloadFile>}
            {!item.proofUrl && !item.proofFileId && <small>凭证：未提供</small>}
            {item.attendanceFileId ? <DownloadFile id={item.attendanceFileId}>下载参会时间截图</DownloadFile> : <small>参会时间截图：未提供</small>}
          </td>
          <td><span className="badge" data-tone={item.state === 'pending' ? 'amber' : item.state === 'verified' ? 'green' : 'red'}>{states[item.state]}</span>
            {item.reason && <small>核验意见：{item.reason}</small>}
            {finance && item.state === 'pending' && (item.canReview ? <Review item={item} /> : <small>请由其他财务核验</small>)}
          </td>
        </tr>)}</tbody>
      </table></div> : <p className="biz-note">暂无非课时记录。</p>}
      <Pager cursor={cursor} next={page.nextCursor} onChange={setCursor} />
    </>}</QueryState>
  </>;
}

export default function NonHourlyRecords({ department, request }: Props) {
  const { session } = useWorkspace();
  const [open, setOpen] = useState(false);
  if (session.systemPreview || session.previewAdminBindingId) return null;
  if (department !== undefined || request) {
    if (!department || !request || !(session.systemAdmin || session.departmentAdmin)) return null;
  } else if (session.role !== 'teacher' && session.role !== 'finance') return null;
  return <section className={`panel ${styles.root}`} aria-label="非课时记录">
    <div className={styles.heading}>
      <div><h2>非课时记录</h2><p className={styles.note}>咨询、工资、奖金、报销等无时长项目，可按月或按日登记。</p></div>
      <button type="button" className="button outline" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? '收起' : '展开'}非课时记录</button>
    </div>
    {open && <Records key={department} department={department} request={request} />}
  </section>;
}
