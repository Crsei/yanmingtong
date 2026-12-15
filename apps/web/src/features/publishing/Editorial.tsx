import { useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageTitle, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { localInput, Moment, pageParams, pageSize, PublicationPager, type S } from './view';

type Candidate = S['B5CCandidate'];
type Review = S['B5CReview'];
type Change = S['B5CChange'];
const batchStates:Record<string,string> = {running:'采集中',failed:'采集失败',unchanged:'内容未变',collected:'已采集'};
function Source({url}: {url:string}) {
  return /^https?:\/\//i.test(url) ? <a href={url} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">{url}</a> : <span>{url}</span>;
}
export function Editorial() {
  const {api} = useWorkspace();
  const [batchCursor,setBatchCursor] = useState<string>();const [cursor,setCursor] = useState<string>();const [selected,setSelected] = useState('');
  const batches = useQuery({queryKey:['portal','publishing','batches',batchCursor],queryFn:async({signal})=>dataOrThrow(await api.GET('/editorial/batches',{params:{query:pageParams(batchCursor)},signal}))});
  const candidates = useQuery({queryKey:['portal','publishing','candidates',cursor],queryFn:async({signal})=>dataOrThrow(await api.GET('/editorial/candidates',{params:{query:pageParams(cursor)},signal}))});
  return <div className="biz-page"><PageTitle title="采集与出版审核" eyebrow="内容编辑 / 出版工作台">核对来源、人工审定分类与摘录，再决定是否出版。采集或审核通过都不会自动上架。</PageTitle>
    <Panel title="采集批次" actions={<button type="button" className="button outline" onClick={()=>void batches.refetch()}>刷新批次</button>}><QueryState query={batches}>{rows=><>{rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(b=><article key={b.id} className="biz-card"><h3>{Object.hasOwn(batchStates,b.status) ? batchStates[b.status] : <span role="alert">未知批次状态：{b.status}</span>}</h3><p>开始：<Moment value={b.startedAt}/>{b.finishedAt && <> · 结束：<Moment value={b.finishedAt}/></>}</p><p>来源：<Source url={b.url}/></p><p>批准依据：{b.policyRef}</p><p>批次：{b.id} · 来源编号：{b.sourceId}</p>{b.detail && <p>处理说明：{b.detail}</p>}</article>)}</div> : <Empty title="暂无采集批次">这里只显示本部门批准来源的采集记录。</Empty>}<PublicationPager rows={rows} idOf={b=>b.id} cursor={batchCursor} onChange={setBatchCursor}/></>}</QueryState></Panel>
    <Panel title="待核对的候选版本" actions={<button type="button" className="button outline" onClick={()=>void candidates.refetch()}>刷新候选</button>}><QueryState query={candidates}>{rows=>{const chosen=rows.slice(0,pageSize).find(c=>c.id===selected);return <>{rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(c=><article key={c.id} className="biz-card"><h3>{c.title}</h3><p>{c.school || '未定院校'} · {c.topic || '未定专业'} · 来源版本 {c.version}</p><button type="button" className="button outline" aria-pressed={selected===c.id} onClick={()=>setSelected(c.id)}>审核候选：{c.title}</button></article>)}</div>:<Empty title="暂无候选版本">采集和初分类成功后，候选版本才会进入这里。</Empty>}<PublicationPager rows={rows} idOf={c=>c.id} cursor={cursor} onChange={v=>{setCursor(v);setSelected('');}}/>{chosen && <DecisionDesk key={chosen.id} c={chosen}/>}</>;}}</QueryState></Panel></div>;
}

// UUID cursor order is not chronological. A partial page cannot establish the latest revision.
async function entireChain<T extends {id:string}>(load:(cursor:string|undefined)=>Promise<T[]>) {
  const chain:T[]=[];let cursor:string|undefined;
  for (;;) {const page=await load(cursor);chain.push(...page);if(page.length<100) return chain;cursor=page[page.length-1]!.id;}
}
function DecisionDesk({c}: {c:Candidate}) {
  const {api}=useWorkspace();const qc=useQueryClient();
  const [receipt,setReceipt]=useState('');const [failure,setFailure]=useState('');const [busy,setBusy]=useState(false);const [check,setCheck]=useState(false);const [formVersion,setFormVersion]=useState(0);
  const chain=useQuery({queryKey:['portal','publishing','chain',c.id,c.resourceId],staleTime:0,queryFn:async({signal})=>{
    const [reviews,history]=await Promise.all([
      entireChain(async cursor=>dataOrThrow(await api.GET('/editorial/candidates/{id}/reviews',{params:{path:{id:c.id},query:{cursor,limit:100}},signal}))),
      entireChain(async cursor=>dataOrThrow(await api.GET('/editorial/resources/{id}/history',{params:{path:{id:c.resourceId},query:{cursor,limit:100}},signal}))),
    ]);return {reviews:reviews.sort((a,b)=>b.sequence-a.sequence),history:history.sort((a,b)=>b.revision-a.revision)};
  }});
  async function perform(fn:()=>Promise<string>) {
    if(busy || check) return;
    setBusy(true);setReceipt('');setFailure('');
    try {setReceipt(await fn());setFormVersion(n=>n+1);await qc.invalidateQueries({queryKey:['portal']});}
    catch(e){setFailure(explain(e));if(!(e instanceof ApiFailure) || e.status>=500 || e.status===409) setCheck(true);}
    finally{setBusy(false);}
  }
  return <section aria-label="候选审批"><h2>审阅：{c.title}</h2><p>来源版本 {c.version} · 采集于 <Moment value={c.capturedAt}/> · 分类器：{c.classifier}</p><p>来源：<Source url={c.sourceUrl}/></p><p>资源编号：{c.resourceId} · 采集批次：{c.batchId}</p>
    <details><summary>核对候选原文</summary><p style={{whiteSpace:'pre-wrap',overflowWrap:'anywhere'}}>{c.body}</p></details>
    {receipt && <p role="status">{receipt}</p>}{failure && <p role="alert">{failure}</p>}{check && <p role="alert">结果未确认或版本已变。请核对审核链与出版历史后再操作。</p>}
    <button type="button" className="button outline" disabled={busy || chain.isFetching} onClick={async()=>{const updated=await chain.refetch();if(updated.isSuccess){setCheck(false);setFailure('');setFormVersion(n=>n+1);}}}>重新核对审核与出版记录</button>
    <QueryState query={chain}>{({reviews,history})=>{const unknown=reviews.some(r=>r.decision!=='approve' && r.decision!=='reject') || history.some(h=>h.action!=='publish' && h.action!=='withdraw');return <>
      {unknown && <p role="alert">服务返回未知审核或出版状态；已暂停操作，请联系管理员。</p>}
      <ReviewForm key={`review:${formVersion}`} c={c} disabled={busy || check || unknown || chain.isFetching} submit={body=>perform(async()=>{const review=dataOrThrow(await api.POST('/editorial/candidates/{id}/reviews',{params:{path:{id:c.id}},body}));return `审核已记录：第 ${review.sequence} 次 · ${review.id}`;})}/>
      <h3>候选审核记录</h3>{reviews.length ? reviews.map(r=><details key={r.id}><summary>第 {r.sequence} 次 · {r.decision==='approve'?'通过':r.decision==='reject'?'驳回':`未知决定：${r.decision}`} · {r.title || c.title}</summary><p>审核编号：{r.id} · 审核人：{r.actorId} · <Moment value={r.createdAt}/></p><p>审核理由：{r.reason}</p>{r.decision==='approve' && <><p>{r.school || '未指定院校'} · {r.topic || '未指定专业'}{r.deadline && <> · <Moment value={r.deadline}/></>}</p><p>摘录：{r.preview}</p><p>{r.publicListed?'列入公共目录':'不列入公共目录'} · {r.publicFull?'公开全文与附件':'不公开全文与附件'} · 附件：{r.assetId || '无'}</p></>}</details>):<p>此候选尚无审核记录。</p>}
      <PublicationForm key={`${formVersion}:${reviews[0]?.id}:${history[0]?.revision}`} latest={reviews[0]} current={history[0]} disabled={busy || check || unknown || chain.isFetching} onAction={(review,reason,expectedRevision)=>perform(async()=>{const change=review ? dataOrThrow(await api.POST('/editorial/candidates/{id}/publish',{params:{path:{id:c.id}},body:{reviewId:review.id,reason,expectedRevision}})) : dataOrThrow(await api.POST('/editorial/resources/{id}/withdraw',{params:{path:{id:c.resourceId}},body:{reason,expectedRevision}}));return `出版记录已更新：修订 ${change.revision} · ${change.id}`;})}/>
      <h3>资源出版历史</h3>{history.length ? <ol>{history.map(h=><li key={h.id}>修订 {h.revision} · {h.action==='publish'?'发布':h.action==='withdraw'?'撤下':`未知操作：${h.action}`} · <Moment value={h.createdAt}/><p>{h.reason} · 审核编号：{h.reviewId}</p></li>)}</ol>:<p>资源尚未出版。</p>}</>;}}</QueryState></section>;
}

function ReviewForm({c,disabled,submit}:{c:Candidate;disabled:boolean;submit:(input:S['B5CReviewInput'])=>Promise<void>}) {
  const [decision,setDecision]=useState<'approve'|'reject'>('approve');const [listed,setListed]=useState(false);
  function send(e:FormEvent<HTMLFormElement>) {e.preventDefault();const d=new FormData(e.currentTarget);const val=(k:string)=>String(d.get(k)??'').trim();const deadline=val('deadline');void submit({decision,reason:val('reason'),title:val('title'),topic:val('topic'),school:val('school'),preview:val('preview'),publicListed:decision==='approve' && listed,publicFull:decision==='approve' && listed && d.has('full'),assetId:val('asset') || undefined,deadline:deadline ? deadline===localInput(c.deadline) ? c.deadline : new Date(deadline).toISOString() : undefined});}
  return <form onSubmit={send}><fieldset className="biz-fields" disabled={disabled}><legend>人工审核</legend><label className="biz-field">审核决定<select value={decision} onChange={e=>{setDecision(e.target.value==='reject'?'reject':'approve');setListed(false);}}><option value="approve">通过</option><option value="reject">驳回</option></select></label>
    <label className="biz-field">审核理由<textarea required name="reason" maxLength={1024}/></label>{decision==='approve' && <>
      <label className="biz-field">最终标题<input name="title" maxLength={250} defaultValue={c.title} required/></label><label className="biz-field">最终专业<input name="topic" maxLength={250} defaultValue={c.topic}/></label><label className="biz-field">最终院校<input name="school" maxLength={250} defaultValue={c.school}/></label>
      <label className="biz-field">讲座开始或报名截止时间（资料可不填）<input name="deadline" type="datetime-local" step="1" defaultValue={localInput(c.deadline)}/></label>
      <label className="biz-field">公开摘录<textarea name="preview" maxLength={2000} required placeholder="另写可公开的摘录，不自动截取原文"/></label>
      <label><input type="checkbox" checked={listed} onChange={e=>setListed(e.target.checked)}/>列入公共目录</label>{listed && <label><input type="checkbox" name="full"/>允许公开全文与附件</label>}<p className="biz-note">仅讲座和资料可授权公开全文。每次重审必须重新决定。</p>
      <label className="biz-field">已核准附件编号（选填）<input name="asset" pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"/></label><p className="biz-note">使用运营提供的同部门不可变附件 UUID，不接受文件链接。</p></>}
    <button className="biz-primary">提交审核</button></fieldset></form>;
}
function PublicationForm({latest,current,disabled,onAction}:{latest?:Review;current?:Change;disabled:boolean;onAction:(review:Review|undefined,reason:string,expectedRevision:number)=>Promise<void>}) {
  const [chosen,setChosen]=useState('');const [reason,setReason]=useState('');const revision=current?.revision ?? 0;
  const approved=latest?.decision==='approve' && !(current?.action==='publish' && current.reviewId===latest.id) ? latest : undefined;
  function send(e:FormEvent<HTMLFormElement>){e.preventDefault();const button=(e.nativeEvent as SubmitEvent).submitter;if(!(button instanceof HTMLButtonElement)) return;
    if(button.value==='publish' && approved && chosen===approved.id) void onAction(approved,reason.trim(),revision);
    else if(button.value==='withdraw' && current?.action==='publish') void onAction(undefined,reason.trim(),revision);
  }
  return <form onSubmit={send}><fieldset className="biz-fields" disabled={disabled}><legend>出版控制</legend><p>当前资源修订：{revision} · {current?.action==='publish'?'已出版':current?.action==='withdraw'?'已撤下':current?'未知状态':'尚未出版'}</p>
    <label className="biz-field">选择通过的审核版本<select value={chosen} onChange={e=>setChosen(e.target.value)}><option value="">请选择本候选最新通过的审核</option>{approved && <option value={approved.id}>第 {approved.sequence} 次 · {approved.title} · {approved.id}</option>}</select></label>
    <label className="biz-field">出版操作理由<textarea value={reason} onChange={e=>setReason(e.target.value)} required maxLength={1024}/></label>
    <div className="biz-actions"><button className="biz-primary" value="publish" disabled={!approved || !chosen || !reason.trim()}>发布所选版本</button><button className="button outline" value="withdraw" disabled={current?.action!=='publish' || !reason.trim()}>撤下当前出版版本</button></div></fieldset></form>;
}
