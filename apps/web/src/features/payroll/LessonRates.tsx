import { useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, Pager, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Field, PostingResult } from './ClaimView';
import { categoryName, usePosting } from './data';

type Rate = components['schemas']['B4LessonRate'];
type Options = components['schemas']['B4LessonRateOptions'];
const ratePattern = '[0-9]{1,18}(\\.[0-9]{1,8})?';
const stateLabel = { pending: '待独立审核', approve: '已核准', reject: '已驳回' };

function Propose({ options, close }: { options: Options; close: () => void }) {
  const { api } = useWorkspace();
  const action = usePosting();
  const [teacherId, setTeacher] = useState('');
  const [policyId, setPolicy] = useState('');
  const [version, setVersion] = useState('');
  const [validFrom, setFrom] = useState('');
  const [validUntil, setUntil] = useState('');
  const [rate, setRate] = useState('');
  const [approvalRef, setApproval] = useState('');
  const [receipt, setReceipt] = useState<Rate>();
  const policy = options.policies.find(p => p.id === policyId);
  const disabled = action.busy || action.uncertain || !!receipt;
  function submit(e: FormEvent) {
    e.preventDefault();
    if (disabled || !policy || !teacherId) return;
    void action.post(async () => dataOrThrow(await api.POST('/finance/lesson-rates', { body: { teacherId, policyId, version: version.trim(), validFrom, validUntil, rate, approvalRef: approvalRef.trim() } })), setReceipt);
  }
  return <form className="biz-fields pay-rate-form" onSubmit={submit}>
    <p>仅对当前部门、所选教师及政策类别生效。提出后须由另一位非收款人的财务核准；生效日包含、截止日不包含，核准后不能修改。</p>
    <Field label="收款教师"><select required value={teacherId} onChange={e => setTeacher(e.target.value)} disabled={disabled}><option value="">请选择教师</option>{options.teachers.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}</select></Field>
    <Field label="部门课时政策"><select required value={policyId} onChange={e => { const p = options.policies.find(x => x.id === e.target.value); setPolicy(e.target.value); setFrom(p?.validFrom ?? ''); setUntil(p?.validUntil ?? ''); }} disabled={disabled}><option value="">请选择已批准政策</option>{options.policies.map(p => <option key={p.id} value={p.id}>{categoryName(p.category)} · {p.version} · {p.validFrom} 至 {p.validUntil}</option>)}</select></Field>
    {policy && <p>部门单价 {policy.rate} {policy.currency} / {policy.minutesPerUnit} 分钟；政策审批依据：{policy.approvalRef}。个人单价沿用该政策的课时分钟、币种和金额取舍规则。</p>}
    <Field label="核价版本"><input required maxLength={120} value={version} onChange={e => setVersion(e.target.value)} disabled={disabled}/></Field>
    <Field label={`个人单价${policy ? `（${policy.currency} / ${policy.minutesPerUnit} 分钟）` : ''}`}><input required inputMode="decimal" pattern={ratePattern} value={rate} onChange={e => setRate(e.target.value)} disabled={disabled}/></Field>
    <Field label="生效日（含）"><input required type="date" min={policy?.validFrom} max={policy?.validUntil} value={validFrom} onChange={e => setFrom(e.target.value)} disabled={disabled}/></Field>
    <Field label="截止日（不含）"><input required type="date" min={validFrom || policy?.validFrom} max={policy?.validUntil} value={validUntil} onChange={e => setUntil(e.target.value)} disabled={disabled}/></Field>
    <Field label="审批依据"><textarea required maxLength={256} value={approvalRef} onChange={e => setApproval(e.target.value)} placeholder="填写已批准的核价依据、审批单号或协议条款" disabled={disabled}/></Field>
    <div className="biz-actions"><button className="biz-primary" disabled={disabled || !teacherId || !policy}>提出核价申请</button><button type="button" className="button outline" disabled={action.busy} onClick={close}>关闭</button></div>
    {receipt && <p role="status">核价申请已登记，待另一位财务独立审核；尚未生效。</p>}<PostingResult action={action}/>
  </form>;
}
function Review({ rate: r }: { rate: Rate }) {
  const { api } = useWorkspace();
  const action = usePosting();
  const [reason, setReason] = useState('');
  const [receipt, setReceipt] = useState<Rate>();
  const disabled = action.busy || action.uncertain || !!receipt;
  function submit(e: FormEvent, decision: 'approve' | 'reject') {
    e.preventDefault();
    if (disabled || !reason.trim()) return;
    void action.post(async () => dataOrThrow(await api.POST('/finance/lesson-rates/{id}/reviews', { params: { path: { id: r.id } }, body: { decision, reason: reason.trim() } })), setReceipt);
  }
  return <form className="biz-fields pay-rate-form" onSubmit={e => submit(e, 'approve')}>
    <Field label="审核依据 / 意见"><textarea required maxLength={2048} value={reason} onChange={e => setReason(e.target.value)} disabled={disabled}/></Field>
    <p>请核对教师、类别、单价和日期。不能与已核准个人单价重叠，也不能改变已有申报的金额依据。</p>
    <div className="biz-actions"><button className="biz-primary" disabled={disabled || !reason.trim()}>核准个人单价</button><button type="button" className="button outline" disabled={disabled || !reason.trim()} onClick={e => submit(e, 'reject')}>驳回</button></div>
    {receipt && <p role="status">服务端已确认：{stateLabel[receipt.state]}</p>}<PostingResult action={action}/>
  </form>;
}
export function LessonRates() {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [creating, setCreating] = useState(false);
  const preview = session.systemPreview || session.previewAdminBindingId;
  const options = useQuery({ queryKey: ['portal', 'payroll', 'lesson-rate-options'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/lesson-rate-options', { signal })) });
  const rates = useQuery({ queryKey: ['portal', 'payroll', 'lesson-rates', cursor], queryFn: async ({ signal }) => {
    const rows = dataOrThrow(await api.GET('/finance/lesson-rates', { params: { query: { limit: 26, cursor } }, signal })).items;
    return { items: rows.slice(0, 25), next: rows.length > 25 ? rows[24]!.id : undefined };
  } });
  return <Panel title="教师个人单价核准" actions={!preview && <button type="button" className="button outline" onClick={() => setCreating(v => !v)}>{creating ? '收起申请' : '提出个人核价'}</button>}>
    <p>当前部门：{session.departmentName}。业务日优先采用已核准个人单价，未配置时采用唯一有效的部门课时政策；无费率仍可登记授课，待核价后申报。 <PageLink to="/finance/categories">查看授课类别与政策版本</PageLink></p>
    <QueryState query={options}>{o => <>{creating && (o.teachers.length && o.policies.length ? <Propose options={o} close={() => setCreating(false)}/> : <Empty title="暂不能提出核价">须先由获授权人员配置教师收款关系和部门课时政策。</Empty>)}
      <details><summary>查看部门已批准课时政策</summary>{o.policies.length ? <ul className="money-records">{o.policies.map(p => <li key={p.id}><strong>{categoryName(p.category)} · {p.version}</strong><p>{p.rate} {p.currency} / {p.minutesPerUnit} 分钟 · {p.validFrom}（含）至 {p.validUntil}（不含）</p><p>审批依据：{p.approvalRef}</p></li>)}</ul> : <p>尚无部门课时政策。</p>}</details>
    </>}</QueryState>
    <QueryState query={rates}>{page => <>{page.items.length ? <ul className="money-records">{page.items.map(r => <li key={r.id}>
      <div className="page-heading"><strong>{r.teacherName} · {categoryName(r.category)} · {r.rate} {r.currency} / {r.minutesPerUnit} 分钟</strong><span>{stateLabel[r.state]}</span></div>
      <p>{r.validFrom}（含）至 {r.validUntil}（不含） · 个人版本 {r.version} · 部门政策 {r.policyVersion}</p><p>审批依据：{r.approvalRef}</p>
      {r.reason && <p>审核意见：{r.reason} · {r.reviewedAt?.slice(0, 10)}</p>}
      {!preview && r.canReview ? <details><summary>独立审核此单价</summary><Review rate={r}/></details> : r.state === 'pending' && <p>请由另一位非收款人的财务独立审核。</p>}
    </li>)}</ul> : <Empty title="暂无个人核价记录">尚未配置个人单价的教师仍按唯一有效的部门费率核算。</Empty>}<Pager cursor={cursor} next={page.next} onChange={setCursor}/></>}</QueryState>
  </Panel>;
}
