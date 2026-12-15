import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Loading } from '../../ui/Feedback';
import { Facts, Grid, limit, nextKey, None, size, uuidPattern } from './shared';

// These two endpoints perform an independent subject-grant check and log each access.
// Never populate them from reports, prefetch them on the landing page, or display cached rows while reauthorizing.
const privateRead={gcTime:0,staleTime:0,refetchOnMount:'always',refetchOnWindowFocus:'always',retry:false} as const;
export function Dividends() {
  const {api,session}=useWorkspace();const [departmentId,setDepartmentId]=useState(''),[input,setInput]=useState(''),[cursor,setCursor]=useState<string>();
  const q=useQuery({...privateRead,queryKey:['portal','dividend-register',session.bindingId,departmentId,cursor],queryFn:async({signal})=>dataOrThrow(await api.GET('/finance/dividends',{signal,params:{query:{departmentId:departmentId||undefined,cursor,limit}}}))});
  return <><PageTitle eyebrow="独立授权" title="具名分红台账">仅核准的具名人员可读取授权范围内的分红。财务或部门负责人身份不自动获权。</PageTitle>
  {q.isFetching?<Loading>正在核对分红授权…</Loading>:<QueryState query={q}>{d=><><Panel title="授权部门范围"><form onSubmit={e=>{e.preventDefault();setDepartmentId(input.trim());setCursor(undefined);}}><label className="biz-field">限定部门 ID<input pattern={uuidPattern} value={input} placeholder="留空查看全部授权部门" onChange={e=>setInput(e.target.value)}/></label><button className="button outline" type="submit">筛选分红记录</button></form></Panel>
  <Panel title="全量分红小计">{d.totals.length?<Facts rows={d.totals.map(t=>[t.currency,t.amount] as const)}/>:<None>授权筛选范围内没有分红金额。</None>}</Panel>
  <Panel title="分红记录">{d.items.length?<Grid heads={['部门标识','币种','分红金额','结算状态','结算日期','详情']}>{d.items.slice(0,size).map(r=><tr key={r.id}><td>{r.departmentId}</td><td>{r.currency}</td><td>{r.amount}</td><td>{r.settledOn?'已结算':'未结算'}</td><td>{r.settledOn??'—'}</td><td><PageLink to={'/finance/dividends/'+r.id}>查看分红记录</PageLink></td></tr>)}</Grid>:<None>本页没有已开放的分红记录。</None>}<Pager cursor={cursor} next={nextKey(d.items,r=>r.id)} onChange={setCursor}/></Panel></>}</QueryState>}</>;
}
export function Dividend({id}:{id:string}) {
  const {api,session}=useWorkspace();
  const q=useQuery({...privateRead,queryKey:['portal','dividend-detail',session.bindingId,id],queryFn:async({signal})=>dataOrThrow(await api.GET('/finance/dividends/{id}',{signal,params:{path:{id}}}))});
  return <><PageTitle eyebrow="独立授权" title="分红记录详情"><PageLink to="/finance/dividends">返回具名分红台账</PageLink></PageTitle><Panel title="结算记录">{q.isFetching?<Loading>正在核对本笔分红授权…</Loading>:<QueryState query={q}>{r=><><Facts rows={[["记录编号",r.id],["部门标识",r.departmentId],["分红金额",`${r.currency} ${r.amount}`],["结算状态",r.settledOn?'已结算':'未结算'],["结算日期",r.settledOn??'—'],["线下凭证档号",r.evidenceRef]]}/><p className="biz-note">档号只用于线下查档，不是附件下载凭据。</p></>}</QueryState>}</Panel></>;
}
