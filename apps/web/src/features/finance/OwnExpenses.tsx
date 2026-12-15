import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Pager, Panel, QueryState } from '../../ui/Business';
import { Failure } from '../../ui/Feedback';
import { Notice } from '../../ui/Design';
import { Status } from './Presentation';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { Facts, limit, nextKey, None, size, stateLabel, useListCursor, useMoneyQuery, type Schema } from './shared';

type Claim = Schema['B4Claim'];

function ExpenseItem({claim, reload}:{claim:Claim;reload:()=>Promise<void>}) {
  const {api,session}=useWorkspace();
  const [evidence,setEvidence]=useState<Schema['FileView']|null>(null);
  const [description,setDescription]=useState(claim.description);
  const [uncertain,setUncertain]=useState(false);
  const action=useMutation({mutationFn:async()=>{
    // Submit the version the applicant saw. The server checks ownership, state
    // and revision together under lock; a preflight read would not prevent races.
    if(claim.canSubmit) return dataOrThrow(await api.POST('/finance/claims/{id}/submit',{params:{path:{id:claim.id}},body:{revision:claim.revision}}));
    if(claim.canResubmit && evidence) return dataOrThrow(await api.POST('/finance/claims/{id}/resubmit',{params:{path:{id:claim.id}},body:{revision:claim.revision,evidenceId:evidence.id,description:description.trim()}}));
    throw new Error('当前申请不可继续办理。');
  },onMutate:()=>setUncertain(true),onSettled:async()=>{
    try { await reload(); setUncertain(false); } catch { /* Require a successful read before another write. */ }
  }});
  async function recover() { try { await reload(); setUncertain(false); } catch { /* Keep the action locked. */ } }
  const rejection=claim.reviews.filter(r=>r.decision==='reject').at(-1);
  function submit(e:FormEvent) { e.preventDefault(); if(evidence&&description.trim()&&!uncertain) action.mutate(); }
  return <section className="money-source" aria-label={`支出申请 ${claim.id}`}>
    <div className="page-heading"><strong>{claim.occurredOn} · {claim.description}</strong><Status state={claim.state}>{stateLabel(claim.state)}</Status></div>
    <Facts rows={[["申请编号",claim.id],["预算 ID",claim.sourceId],["修订号",claim.revision],["金额",`${claim.currency} ${claim.amount}`]]}/>
    {rejection&&<Notice tone="warning">第 {rejection.revision} 版驳回理由：{rejection.reason}</Notice>}
    {claim.canSubmit&&<button className="biz-primary" disabled={uncertain||action.isPending} onClick={()=>action.mutate()}>提交财务审核</button>}
    {claim.canResubmit&&<form className="biz-fields" onSubmit={submit}>
      <PrivateUpload purpose="finance_evidence" resourceId={session.userId} label="补充支出凭证" onReady={setEvidence} disabled={uncertain||action.isPending}/>
      <label className="biz-field">补充说明<textarea required maxLength={2048} value={description} onChange={e=>setDescription(e.target.value)}/></label>
      <button className="biz-primary" disabled={!evidence||!description.trim()||uncertain||action.isPending}>补件并重新送审</button>
    </form>}
    {action.isError&&<Failure error={action.error}/>}
    {uncertain&&!action.isPending&&<p role="alert">结果尚未确认，必须先重新读取服务器状态。 <button type="button" onClick={()=>void recover()}>重新读取</button></p>}
  </section>;
}

export function OwnExpenses() {
  const [cursor,setCursor]=useListCursor('ownExpensesAfter');
  const q=useMoneyQuery(['own-expenses',cursor],async(api,signal)=>dataOrThrow(await api.GET('/finance/expenses/mine',{signal,params:{query:{cursor,limit}}})));
  const reload=async()=>{await q.refetch({throwOnError:true});};
  return <Panel title="我的支出申请"><p className="biz-note">这里只显示当前身份创建的支出申请。刷新或重新登录后可继续办理；结果不确定时先核对状态，勿重复登记。</p>
    <QueryState query={q}>{d=><>{d.items.length?d.items.slice(0,size).map(c=><ExpenseItem key={`${c.id}:${c.revision}:${c.state}`} claim={c} reload={reload}/>):<None>当前页没有本人支出申请。</None>}<Pager cursor={cursor} next={nextKey(d.items,c=>c.id)} onChange={setCursor}/></>}</QueryState>
  </Panel>;
}
