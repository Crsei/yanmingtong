import { useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageTitle, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { kindLabel, localInput, Moment, pageParams, pageSize, PublicationPager, type S } from './view';
import { EditorialSources } from './EditorialSources';
import './editorial.css';

type Candidate = S['B5CCandidate'];
type Review = S['B5CReview'];
type Change = S['B5CChange'];
const batchStates:Record<string,string> = {running:'采集中',failed:'采集失败',unchanged:'内容未变',collected:'已采集'};
const candidateStates = {pending:'待审核',approved:'审核通过',rejected:'已驳回',published:'已发布',withdrawn:'已撤下'};
const batchDetails:Record<string,string> = {
  'lease expired':'处理超时，任务已重新调度',
  'source not allowlisted':'来源不符合安全要求或未列入网络白名单，请联系运营核对',
  'source request failed':'来源请求失败，请检查地址、网络和证书',
  'source status or media type rejected':'来源响应状态或文件格式不符合要求',
  'source encoding or size rejected':'响应须为 UTF-8，大小不超过 1 MiB',
  'source text empty or too large':'正文为空或超过 64 KiB',
  'classifier not configured':'尚未配置获准的分类模型',
  'classifier unavailable':'分类服务暂时不可用',
  'classifier rejected request':'分类请求被拒绝，请联系运营核对服务授权',
  'classifier protocol error':'分类服务响应格式错误',
  'invalid classifier result':'分类结果不符合要求，未生成候选',
};
function Source({url}: {url:string}) {
  return /^https:\/\//i.test(url) ? <a href={url} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">{url}</a> : <span>{url}</span>;
}

export function Editorial() {
  const [tab,setTab] = useState('候选审核');
  return <div className="biz-page editorial-page">
    <PageTitle title="采集与出版审核" eyebrow="内容编辑 / 出版工作台">核对来源、人工审定分类与摘录，再决定是否出版。采集或审核通过都不会自动上架。</PageTitle>
    <nav className="biz-tabs" aria-label="出版工作台">
      {['候选审核','采集批次','来源管理'].map(item=><button key={item} type="button" aria-pressed={tab===item} onClick={()=>setTab(item)}>{item}</button>)}
    </nav>
    {tab==='候选审核' ? <Candidates/> : tab==='采集批次' ? <Batches/> : <EditorialSources/>}
  </div>;
}

function Batches() {
  const {api} = useWorkspace();
  const [cursor,setCursor] = useState<string>();
  const [failed,setFailed] = useState(false);
  const batches = useQuery({queryKey:['portal','publishing','batches',cursor],queryFn:async({signal})=>dataOrThrow(await api.GET('/editorial/batches',{params:{query:pageParams(cursor)},signal}))});
  return <Panel title="采集批次" actions={<div className="biz-actions">
    <label><input type="checkbox" checked={failed} onChange={e=>setFailed(e.target.checked)}/>仅看本页失败</label>
    <button type="button" className="button outline" onClick={()=>void batches.refetch()}>刷新批次</button>
  </div>}>
    <QueryState query={batches}>{rows=>{
      const page=rows.slice(0,pageSize).filter(b=>!failed || b.status==='failed');
      return <>
        {page.length ? <div className="editorial-list">{page.map(b=><article key={b.id} className="editorial-item">
          <div className="editorial-line">
            <span className="badge" data-tone={b.status==='failed'?'red':b.status==='collected'?'green':'blue'}>{Object.hasOwn(batchStates,b.status) ? batchStates[b.status] : `未知批次状态：${b.status}`}</span>
            <Moment value={b.startedAt}/>{b.finishedAt && <>至 <Moment value={b.finishedAt}/></>}
          </div>
          <p><Source url={b.url}/></p>
          {b.detail && <p className={b.status==='failed'?'editorial-failure':undefined}>{Object.hasOwn(batchDetails,b.detail)?batchDetails[b.detail]:b.detail}</p>}
          <details><summary>核对审批与批次编号</summary><p>批准依据：{b.policyRef}</p><p>批次：{b.id} · 来源编号：{b.sourceId}</p></details>
        </article>)}</div> : <Empty title={failed?'本页暂无失败批次':'暂无采集批次'}>这里只显示本部门批准来源的采集记录。</Empty>}
        <PublicationPager rows={rows} idOf={b=>b.id} cursor={cursor} onChange={setCursor}/>
      </>;
    }}</QueryState>
  </Panel>;
}

function Candidates() {
  const {api} = useWorkspace();
  const [cursor,setCursor] = useState<string>();
  const [selected,setSelected] = useState('');
  const candidates = useQuery({queryKey:['portal','publishing','candidates',cursor],queryFn:async({signal})=>dataOrThrow(await api.GET('/editorial/candidates',{params:{query:pageParams(cursor)},signal}))});
  return <Panel title="待核对的候选版本" actions={<button type="button" className="button outline" onClick={()=>void candidates.refetch()}>刷新候选</button>}>
    <QueryState query={candidates}>{rows=>{
      const page=rows.slice(0,pageSize);
      const chosen=page.find(c=>c.id===selected);
      return <>
        {chosen ? <>
          <button type="button" className="text-action" onClick={()=>setSelected('')}>返回候选列表</button>
          <DecisionDesk key={chosen.id} c={chosen}/>
        </> : <>
          {page.length ? <div className="biz-cards editorial-candidates">{page.map(c=><article key={c.id} className="biz-card">
            <div className="editorial-line">
              <span className="badge" data-tone="blue">{kindLabel(c.kind)}</span>
              <span className="badge" data-tone={c.status==='rejected'?'red':c.status==='published'?'green':'amber'}>{candidateStates[c.status]}</span>
              <span>{!c.latest?'历史版本':!c.sourceActive?'来源已停用':`版本 ${c.version}`}</span>
            </div>
            <h3>{c.title}</h3>
            <p>AI 初分：{c.school || '未定院校'} · {c.topic || '未定专业'}</p>
            <p className="biz-note">采集于 <Moment value={c.capturedAt}/></p>
            <button type="button" className="button outline" aria-label={`审核候选：${c.title}`} onClick={()=>setSelected(c.id)}>查看与审核</button>
          </article>)}</div> : <Empty title="暂无候选版本">采集和初分类成功后，候选版本才会进入这里。可前往来源管理登记来源，或查看采集批次。</Empty>}
          <PublicationPager rows={rows} idOf={c=>c.id} cursor={cursor} onChange={setCursor}/>
        </>}
      </>;
    }}</QueryState>
  </Panel>;
}

// UUID cursor order is not chronological. A partial page cannot establish the latest revision.
async function entireChain<T extends {id:string}>(load:(cursor:string|undefined)=>Promise<T[]>) {
  const chain:T[]=[];let cursor:string|undefined;
  for (;;) {const page=await load(cursor);chain.push(...page);if(page.length<100) return chain;cursor=page[page.length-1]!.id;}
}
function DecisionDesk({c}: {c:Candidate}) {
  const {api,session}=useWorkspace();const qc=useQueryClient();
  const canReview=c.latest && c.sourceActive && !session.systemPreview;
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
  return <section className="editorial-desk" aria-label="候选审批">
    <h2>审阅：{c.title}</h2>
    <div className="editorial-summary">
      <h3>{kindLabel(c.kind)} · {candidateStates[c.status]} · 来源版本 {c.version}</h3>
      <p>AI 初分：{c.school || '未定院校'} · {c.topic || '未定专业'}{c.deadline && <> · <Moment value={c.deadline}/></>}</p>
      <p>采集于 <Moment value={c.capturedAt}/> · 分类器：{c.classifier}</p>
      {c.feedUrl && <p>索引：<Source url={c.feedUrl}/></p>}
      <p>来源：<Source url={c.sourceUrl}/></p>
      <p className="biz-note">资源编号：{c.resourceId} · 采集批次：{c.batchId}</p>
    </div>
    <details open><summary>核对候选原文</summary><p className="editorial-body">{c.body}</p></details>
    {!canReview && <p className="biz-note">{session.systemPreview?'预览中不可审核、发布或撤下。':!c.latest?'已有新版或更新待分类，本版不可再审核或发布。':'来源已暂停或审批发生变化，不能审核或发布。'}</p>}
    {receipt && <p role="status">{receipt}</p>}{failure && <p role="alert">{failure}</p>}{check && <p role="alert">结果未确认或版本已变。请核对审核链与出版历史后再操作。</p>}
    <button type="button" className="button outline" disabled={busy || chain.isFetching} onClick={async()=>{const updated=await chain.refetch();if(updated.isSuccess){setCheck(false);setFailure('');setFormVersion(n=>n+1);}}}>重新核对审核与出版记录</button>
    <QueryState query={chain}>{({reviews,history})=>{const unknown=reviews.some(r=>r.decision!=='approve' && r.decision!=='reject') || history.some(h=>h.action!=='publish' && h.action!=='withdraw');return <>
      {unknown && <p role="alert">服务返回未知审核或出版状态；已暂停操作，请联系管理员。</p>}
      {canReview && <ReviewForm key={`review:${formVersion}`} c={c} disabled={busy || check || unknown || chain.isFetching} submit={body=>perform(async()=>{const review=dataOrThrow(await api.POST('/editorial/candidates/{id}/reviews',{params:{path:{id:c.id}},body}));return `审核已记录：第 ${review.sequence} 次 · ${review.id}`;})}/>}
      <h3>候选审核记录</h3>{reviews.length ? reviews.map(r=><details key={r.id}><summary>第 {r.sequence} 次 · {r.decision==='approve'?'通过':r.decision==='reject'?'驳回':`未知决定：${r.decision}`} · {r.title || c.title}</summary><p>审核编号：{r.id} · 审核人：{r.actorId} · <Moment value={r.createdAt}/></p><p>审核理由：{r.reason}</p>{r.decision==='approve' && <><p>{r.school || '未指定院校'} · {r.topic || '未指定专业'}{r.deadline && <> · <Moment value={r.deadline}/></>}</p><p>摘录：{r.preview}</p><p>{r.publicListed?'列入公共目录':'不列入公共目录'} · {r.publicFull?'公开全文与附件':'不公开全文与附件'} · 附件：{r.assetId || '无'}</p></>}</details>):<p>此候选尚无审核记录。</p>}
      {!session.systemPreview && <PublicationForm key={`${formVersion}:${reviews[0]?.id}:${history[0]?.revision}`} latest={canReview?reviews[0]:undefined} current={history[0]} disabled={busy || check || unknown || chain.isFetching} onAction={(review,reason,expectedRevision)=>perform(async()=>{const change=review ? dataOrThrow(await api.POST('/editorial/candidates/{id}/publish',{params:{path:{id:c.id}},body:{reviewId:review.id,reason,expectedRevision}})) : dataOrThrow(await api.POST('/editorial/resources/{id}/withdraw',{params:{path:{id:c.resourceId}},body:{reason,expectedRevision}}));return `出版记录已更新：修订 ${change.revision} · ${change.id}`;})}/>}
      <h3>资源出版历史</h3>{history.length ? <ol>{history.map(h=><li key={h.id}>修订 {h.revision} · {h.action==='publish'?'发布':h.action==='withdraw'?'撤下':`未知操作：${h.action}`} · <Moment value={h.createdAt}/><p>{h.reason} · 审核编号：{h.reviewId}</p></li>)}</ol>:<p>资源尚未出版。</p>}</>;}}</QueryState></section>;
}

function ReviewForm({c,disabled,submit}:{c:Candidate;disabled:boolean;submit:(input:S['B5CReviewInput'])=>Promise<void>}) {
  const [decision,setDecision]=useState<'approve'|'reject'>('approve');const [listed,setListed]=useState(false);
  function send(e:FormEvent<HTMLFormElement>) {e.preventDefault();const d=new FormData(e.currentTarget);const val=(k:string)=>String(d.get(k)??'').trim();const deadline=val('deadline');void submit({decision,reason:val('reason'),title:val('title'),topic:val('topic'),school:val('school'),preview:val('preview'),publicListed:decision==='approve' && listed,publicFull:decision==='approve' && listed && d.has('full'),assetId:val('asset') || undefined,deadline:deadline ? deadline===localInput(c.deadline) ? c.deadline : new Date(deadline).toISOString() : undefined});}
  return <form onSubmit={send}><fieldset className="biz-fields" disabled={disabled}><legend>人工审核</legend><label className="biz-field">审核决定<select value={decision} onChange={e=>{setDecision(e.target.value==='reject'?'reject':'approve');setListed(false);}}><option value="approve">通过</option><option value="reject">驳回</option></select></label>
    <label className="biz-field">审核理由<textarea required name="reason" maxLength={1024}/></label>{decision==='approve' && <>
      <label className="biz-field">最终标题<input name="title" maxLength={250} defaultValue={c.title} required/></label><label className="biz-field">最终专业<input name="topic" maxLength={250} defaultValue={c.topic}/></label><label className="biz-field">最终院校<input name="school" maxLength={250} defaultValue={c.school}/></label>
      <label className="biz-field">讲座开始或报名截止时间（资料可不填）<input name="deadline" type="datetime-local" step="1" required={c.kind!=='material'} defaultValue={localInput(c.deadline)}/></label>
      <label className="biz-field">公开摘录<textarea name="preview" maxLength={2000} required placeholder="另写可公开的摘录，不自动截取原文"/></label>
      <label><input type="checkbox" checked={listed} onChange={e=>setListed(e.target.checked)}/>列入公共目录</label>{listed && (c.kind==='lecture'||c.kind==='material') && <label><input type="checkbox" name="full"/>允许公开全文与附件</label>}<p className="biz-note">仅讲座和资料可授权公开全文。每次重审必须重新决定。</p>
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
