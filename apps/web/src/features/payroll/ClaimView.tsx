import { RecordingPassword } from '../../ui/RecordingPassword';
import { useId, useState, type FormEvent, type ReactNode } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, Panel, QueryState } from '../../ui/Business';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { Empty } from '../../ui/Feedback';
import { MoneyDialog, Status } from '../finance/Presentation';
import { Metrics, Notice } from '../../ui/Design';
import { amountText, payeeLabel, studentLabel, timeSpan, unitsText } from './display';
import { ClaimEvidence } from '../finance/shared';
import { categoryName, claimCategory, claimPath, directionName, kindName, moneyPattern, settlementPath, stateName, unitsPattern, useClaim, usePosting, type Claim, type FileView, type PostingStatus, type Source } from './data';

export function Field({ label, children }: {label: string; children: ReactNode}) {
  return <label className="biz-field"><span>{label}</span>{children}</label>;
}
export function PostingResult({ action }: { action: PostingStatus }) {
  return <>{action.error && <p role="alert" className="error-panel">{action.error}</p>}{action.uncertain && <button type="button" className="button outline" disabled={action.busy} onClick={() => void action.reconcile()}>重新核对业务记录</button>}</>;
}
export function Evidence({ label, set, disabled, onPendingChange }: { label: string; set: (file: FileView | null) => void; disabled: boolean; onPendingChange?: (pending: boolean) => void }) {
  const { session } = useWorkspace();
  return <PrivateUpload label={label} purpose="finance_evidence" resourceId={session.userId} onReady={set} disabled={disabled} onPendingChange={onPendingChange} />;
}
function ProofLink({url}: {url: string}) {
  try {
    const link = new URL(url);
    if (['https:', 'http:'].includes(link.protocol) && !link.username && !link.password) return <a href={link.href} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">打开授课证明链接</a>;
  } catch { /* Keep unsafe links inert. */ }
  return <span>证明链接格式不受支持</span>;
}
function LessonEvidence({claim}: {claim: Claim | Source}) {
  const { session } = useWorkspace();
  const l = claim.lesson;
  if (!l) return null;
  const submitted = 'revision' in claim && claim.state !== 'draft';
  const canOpenAttendance = submitted && !(session.role === 'teacher' && claim.revisions[0]?.imported);
  return <>
    <dt>授课证明</dt><dd>{!l.hasProof ? '未提供' : submitted ? <>
      {l.proofFileId && <DownloadFile id={l.proofFileId}>下载授课文件</DownloadFile>} {l.proofUrl && <ProofLink url={l.proofUrl}/>}
      {l.hasProofPassword && <RecordingPassword lessonId={claim.sourceId} />}
    </> : '已提供，提交后可在授权范围内查看'}</dd>
    <dt>参会截图</dt><dd>{!l.hasAttendance ? '未提供' : canOpenAttendance && l.attendanceFileId
      ? <DownloadFile id={l.attendanceFileId}>查看独立参会截图</DownloadFile> : '已提供'}</dd>
  </>;
}
export function LessonFacts({claim}: {claim: Claim | Source}) {
  const l = claim.lesson;
  if (!l) return null;
  return <div className="biz-card"><strong>授课记录 · {claimCategory(claim)}</strong><dl className="biz-facts">
    <dt>授课时段</dt><dd title={l.startedAt && l.endedAt ? `${l.startedAt} 至 ${l.endedAt}` : undefined}>{claim.occurredOn} · {timeSpan(l)}</dd><dt>上课分钟</dt><dd>{l.minutes} 分钟</dd><dt>{l.manualHours ? '实际课时' : '原始课时'}</dt><dd>{l.recordedUnits}{l.manualHours && ' 小时'}</dd>
    {'unitRate' in claim && <><dt>申报课时 / 批准单价</dt><dd>{claim.units} {l.manualHours ? '小时' : '课时'} · {claim.unitRate} {claim.currency}{l.manualHours ? ' / 小时' : l.minutesPerUnit && ` / ${l.minutesPerUnit} 分钟`}；{l.manualHours ? '金额按申报小时和核准时薪计算。' : '金额按批准政策计算，不按显示课时反算。'}</dd></>}<dt>教学进度</dt><dd>{l.progress}% · {l.content}</dd>
    <dt>交付 / 进度记录</dt><dd>{l.deliveryId} / {l.progressId}</dd><dt>老师 / 学员</dt><dd>{l.teacherName || `老师编号 ${l.teacherId.slice(0,8)}`} / {studentLabel(claim)}</dd>
    {l.quote && <><dt>当前核价依据</dt><dd>{l.quote.amount ? `${l.manualHours ? `${l.recordedUnits} 小时` : `${l.minutes} 分钟 ÷ ${l.quote.minutesPerUnit} 分钟`} × ${l.quote.rate} ${l.quote.currency}；按政策取舍金额 ${l.quote.amount} ${l.quote.currency} · ${l.quote.version}` : l.quote.message}</dd></>}
    {'revision' in claim && claim.state !== 'draft' && <><dt>原表单类别</dt><dd>{claimCategory(claim)}</dd><dt>授课备注</dt><dd>{l.teacherNote || '未填写'}</dd></>}
    <LessonEvidence claim={claim}/>
  </dl></div>;
}
export function AllocationList({ claim }: {claim: Claim}) {
  const {session} = useWorkspace();
  if (!claim.allocations.length) return <p>尚无实付分摊。</p>;
  return <ul className="money-records">{claim.allocations.map(a => <li key={a.paymentId}>
    <div className="page-heading"><strong>{a.paidOn} · {a.amount} {claim.currency}</strong>{session.role === 'finance' && <DownloadFile id={a.evidenceId}>查看实付凭证</DownloadFile>}</div>
    <small className="money-note">付款记录 {a.paymentId}</small>
  </li>)}</ul>;
}
export function ClaimFacts({ claim: c, teacher }: {claim: Claim; teacher: boolean}) {
  const o = c.origin;
  const imported = c.revisions[0]?.imported;
  return <>
    <Metrics items={[
      {label:`申报金额 · ${directionName(c.direction)}`,value:`${c.currency} ${c.amount}`,note:`第 ${c.revision} 版`},
      {label:'已付',value:`${c.currency} ${c.paid}`,tone:'green'},
      {label:'未付',value:`${c.currency} ${c.unpaid}`,tone:'amber'},
    ]}/>
    <Panel title="申报明细" actions={<Status state={c.state}>{stateName(c.state)}</Status>}><dl className="biz-facts"><dt>申报编号</dt><dd>{c.id}</dd>
    <dt>发生日期</dt><dd>{c.occurredOn}</dd><dt>类型 / 类别</dt><dd>{kindName(c.kind)} / {claimCategory(c)}</dd>
    <dt>工作内容</dt><dd>{c.description}</dd><dt>收款对象</dt><dd>{payeeLabel(c)}<small className="money-note">编号：{c.payeeId}</small></dd>{c.studentId && <><dt>关联学员</dt><dd>{studentLabel(c)}<small className="money-note">编号：{c.studentId}</small></dd></>}
    <dt>核准政策版本</dt><dd>{c.policyVersion}</dd><dt>来源编号</dt><dd>{c.sourceId}</dd><dt>申报凭证</dt><dd>{imported && c.evidenceId && (teacher || c.revision === 1)
      ? c.revision === 1 ? '导入授课记录及参会截图' : '财务已提供修订凭证'
      : <ClaimEvidence id={c.evidenceId}>查看申报凭证</ClaimEvidence>}</dd>
    {c.settlementId && <><dt>所属月结单</dt><dd>{teacher ? c.settlementId : <PageLink to={settlementPath(c.settlementId)}>{c.settlementId}</PageLink>}</dd></>}</dl>
    <LessonFacts claim={c}/>{o && <dl className="biz-facts"><dt>原始费用</dt><dd>{o.name} · {categoryName(o.group)}</dd><dt>来源依据</dt><dd>{o.reference}</dd>
      <dt>{c.kind === 'frontend' ? '计提基数 / 费率' : '批准额度'}</dt><dd>{o.basis} {c.currency}{c.kind === 'frontend' && ` / ${o.rate}`}</dd>
      {o.patentId && <><dt>专利档案</dt><dd>{o.patentName} · {o.patentType} · {o.patentId}</dd></>}{o.bookId && <><dt>账本</dt><dd>{o.bookId}</dd></>}{o.originalClaimId && <><dt>冲补原申请</dt><dd><PageLink to={claimPath(teacher, o.originalClaimId)}>{o.originalClaimId}</PageLink></dd></>}
    </dl>}</Panel>
    {imported && c.state === 'rejected' && <Notice tone="warning">请由财务在{teacher ? '导入课时待处理' : <PageLink to="/finance/lessons">导入课时待处理</PageLink>}中补充材料，无需教师重新申报。</Notice>}
    {c.canReview && <Panel title={`独立核验 · 第 ${c.revision} 版`}><ReviewForm key={`${c.id}:${c.revision}`} claim={c}/></Panel>}
    {(c.canSubmit || c.canResubmit) && <ClaimActions key={`${c.id}:${c.revision}:${c.state}`} claim={c}/>}
    <div className="money-columns">
      <Panel title="修订与核验记录"><ol className="money-records">{c.revisions.map(r => <li key={r.revision}><strong>第 {r.revision} 版</strong> · {r.createdAt} · {r.amount} {c.currency}{c.kind === 'lesson' && ` · ${r.units} 课时`}<p>{r.description} · {!r.evidenceId ? '本版凭证未提供' : teacher && r.imported ? '本版凭证已提供' : <DownloadFile id={r.evidenceId}>查看本版凭证</DownloadFile>}</p></li>)}</ol>
        {c.reviews.length ? <ol className="money-records">{c.reviews.map(r => <li key={r.revision}><strong>第 {r.revision} 版 · {r.decision === 'verify' ? '已核验' : r.decision === 'reject' ? '已驳回' : r.decision}</strong> · {r.reviewedAt}<p>审核人：{r.reviewerId}</p>{r.reason && <p>驳回原因：{r.reason}</p>}{!teacher && r.evidenceId && <DownloadFile id={r.evidenceId}>查看核验凭证</DownloadFile>}</li>)}</ol> : <p>尚无财务审核记录。</p>}
      </Panel>
      <Panel title="历史发放与分摊"><AllocationList claim={c}/></Panel>
    </div>
  </>;
}
function ClaimActions({ claim: c }: {claim: Claim}) {
  const { api } = useWorkspace();
  const action = usePosting();
  const [file, setFile] = useState<FileView | null>(null);
  const [text, setText] = useState(c.description);
  const [units, setUnits] = useState(c.units);
  const [receipt, setReceipt] = useState<Claim | null>(null);
  const [confirmed, setConfirmed] = useState(false);
  const disabled = action.busy || action.uncertain || !!receipt;
  const params = {path: {id: c.id}};
  function submit(e: FormEvent) {
    e.preventDefault();
    if (disabled || !c.canSubmit || (c.lesson && !confirmed)) return;
    void action.post(async () => dataOrThrow(await api.POST('/finance/claims/{id}/submit', { params, body: {revision: c.revision} })), setReceipt);
  }
  function correct(e: FormEvent) {
    e.preventDefault();
    if (disabled || !c.canResubmit || !file || !text.trim()) return;
    void action.post(async () => dataOrThrow(await api.POST('/finance/claims/{id}/resubmit', {params, body: {revision: c.revision, evidenceId: file.id, description: text.trim(), ...(c.kind === 'lesson' && units ? { units } : {})}})), setReceipt);
  }
  return <Panel title={`处理第 ${c.revision} 版`}>
    {c.canSubmit && <form onSubmit={submit}>
      <p>提交后，当前版本将交由同部门独立财务核验；金额按生成草稿时的核准依据保留。</p>
      {c.lesson && <label><input type="checkbox" required checked={confirmed} onChange={e=>setConfirmed(e.target.checked)} disabled={disabled}/> 我已核对并确认申报 {c.amount} {c.currency}（上课 {c.lesson.minutes} 分钟{c.lesson.manualHours && `，申报 ${c.units} 小时`}）</label>}
      <div className="biz-actions"><button className="biz-primary" disabled={disabled || (!!c.lesson && !confirmed)}>{c.lesson ? '确认并提交财务审核' : '提交财务审核'}</button></div>
    </form>}
    {c.canResubmit && <form className="biz-fields" onSubmit={correct}><p>原驳回版本保留。请对照驳回原因补充材料；提交后直接进入财务审核。</p><Field label="修订说明"><textarea required maxLength={2048} value={text} onChange={e=>setText(e.target.value)} disabled={disabled}/></Field>
      {c.kind === 'lesson' && <Field label="修订课时"><input inputMode="decimal" pattern={unitsPattern} value={units} onChange={e=>setUnits(e.target.value)} disabled={disabled}/></Field>}<Evidence label="修订凭证" set={setFile} disabled={disabled}/><button className="biz-primary" disabled={disabled || !file || !text.trim()}>提交修订</button></form>}
    {receipt && <p role="status">服务端已确认：{stateName(receipt.state)} · 第 {receipt.revision} 版</p>}<PostingResult action={action}/></Panel>;
}
export function ReviewForm({claim:c, close}: {claim: Claim; close?:()=>void}) {
  const {api} = useWorkspace();
  const action = usePosting();
  const verifyId = useId();
  const [file, setFile] = useState<FileView | null>(null);
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');
  const [receipt, setReceipt] = useState<Claim | null>(null);
  const disabled = action.busy || action.uncertain || !!receipt;
  function review(e: FormEvent, decision: 'verify'|'reject') {
    e.preventDefault();
    if (disabled || !c.canReview || (decision === 'verify' ? !file || !amount : !reason.trim())) return;
    const body = decision === 'reject' ? {revision: c.revision, decision, reason: reason.trim()} : {revision: c.revision, decision, amount, evidenceId: file!.id};
    void action.post(async () => dataOrThrow(await api.POST('/finance/claims/{id}/reviews', {params:{path:{id:c.id}}, body})), setReceipt);
  }
  const l = c.lesson;
  const result = receipt ?? c;
  const reviewRecord = result.reviews.find(r=>r.revision===c.revision);
  const contents = <div className="pay-verify">
    {l && <div className="page-heading pay-parties"><strong>{studentLabel(c)} / {payeeLabel(c)}</strong><span>第 {c.revision} 版</span></div>}
    <dl className="pay-facts">
      <dt>核算内容</dt><dd>{c.description} · {categoryName(c.category)}</dd>
      {close && l && c.state !== 'draft' && <><dt>原表单类别</dt><dd>{claimCategory(c)}</dd><dt>授课备注</dt><dd>{l.teacherNote || '未填写'}</dd></>}
      {l && <><dt>授课时间</dt><dd title={l.startedAt && l.endedAt ? `${l.startedAt} 至 ${l.endedAt}` : undefined}>{timeSpan(l)} · {l.minutes} 分钟</dd>
        <dt>时长确认</dt><dd>原始 {unitsText(l.recordedUnits)} {l.manualHours ? '小时' : '课时'} · 申报 {unitsText(c.units)} {l.manualHours ? '小时' : '课时'}</dd>
        <dt>核算依据</dt><dd>批准单价 {amountText(c.currency,c.unitRate)}{l.manualHours ? ' / 小时' : l.minutesPerUnit && ` / ${l.minutesPerUnit} 分钟`}；{l.manualHours ? '按申报小时核算，不超过手填实际课时。' : '按实际分钟及批准上限核算，不按显示课时反算。'}<strong className="pay-balance">{amountText(c.currency,c.amount)}</strong></dd></>}
      {!l && <><dt>申请金额</dt><dd>{amountText(c.currency,c.amount)}</dd></>}
      {close && <>
        {(!c.evidenceId || c.evidenceId !== l?.attendanceFileId) && <><dt>申报凭证</dt><dd><ClaimEvidence id={c.evidenceId}>查看申报凭证</ClaimEvidence></dd></>}
        <LessonEvidence claim={c}/>
      </>}
    </dl>
    {c.revision>1 && <details className="pay-revisions"><summary>过往核验记录</summary>
      {c.reviews.filter(r=>r.revision<c.revision).map(r=><p key={r.revision}>第 {r.revision} 版 · {r.reviewedAt.slice(0,10)} · {r.decision==='reject'?`驳回：${r.reason}`:'已核验'}</p>)}
    </details>}
    {c.canReview && !receipt && <>
      <form id={verifyId} onSubmit={e=>review(e,'verify')}>
        <Field label="核验金额"><input required inputMode="decimal" pattern={moneyPattern} value={amount} placeholder={`请输入核对后的精确金额（${c.currency}）`} onChange={e=>setAmount(e.target.value)} disabled={disabled}/></Field>
        <Evidence label="独立核验凭证" set={setFile} disabled={disabled}/>
      </form>
      <form onSubmit={e=>review(e,'reject')}>
        <Field label="驳回原因"><textarea rows={3} required maxLength={2048} value={reason} placeholder="驳回时必填，原因随记录退回申报人修订" onChange={e=>setReason(e.target.value)} disabled={disabled}/></Field>
        <div className="biz-actions">
          <button type="submit" className="biz-primary money-reject" disabled={disabled || !reason.trim()}>驳回申报</button>
          <button type="submit" form={verifyId} className="biz-primary" disabled={disabled || !file || !amount}>核验通过</button>
        </div>
      </form>
    </>}
    {reviewRecord && <Notice tone={reviewRecord.decision==='reject'?'warning':'success'}>
      {reviewRecord.reviewedAt.slice(0,10)} · {reviewRecord.decision==='verify'?'已核验':'已驳回'} · {reviewRecord.reason || amountText(result.currency,result.amount)}
      {reviewRecord.evidenceId && <>　<DownloadFile id={reviewRecord.evidenceId}>查看核验凭证</DownloadFile></>}
    </Notice>}
    <PostingResult action={action}/>
    {close && <div className="page-heading"><PageLink to={claimPath(false,c.id)}>查看核验详情</PageLink>
      {result.settlementId ? <PageLink to={settlementPath(result.settlementId)}>查看月结单</PageLink> : <Status state={result.state}>{stateName(result.state)}</Status>}</div>}
  </div>;
  return close ? <MoneyDialog layout="compact" title={`${c.occurredOn} · 核验详情与确认`} locked={action.busy} close={close}>{contents}</MoneyDialog> : contents;
}

export function ClaimDetail({ teacher, id }: {teacher: boolean; id: string}) {
  const q = useClaim(teacher, id);
  return <><PageLink to={teacher ? '/teaching/settlements' : '/finance/reviews'}>返回申报列表</PageLink><QueryState query={q}>{c => c ? <ClaimFacts claim={c} teacher={teacher}/> : <Empty title="无法查看这笔申报">当前身份的授权记录中没有这笔申报。</Empty>}</QueryState></>;
}
