import { useRouter, useRouterState } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { ApiClient, components } from '@yanmingtong/api-client';
import { useState, type ReactNode } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Empty } from '../../ui/Feedback';
import { DownloadFile, PageLink, Pager, QueryState } from '../../ui/Business';
import { Status } from './Presentation';
import { claimCategory } from '../payroll/data';

export type Schema = components['schemas'];
export const uuidPattern = '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}';
export const moneyPattern = '(?!0+(\\.0+)?$)[0-9]{1,18}(\\.[0-9]{1,4})?';
const cursorPattern=new RegExp(`^${uuidPattern}$`);
export function useListCursor(key='cursor') {
  const router=useRouter();
  const {pathname,searchStr}=useRouterState({select:s=>s.location});
  const params=new URLSearchParams(searchStr), raw=params.get(key);
  return [raw&&cursorPattern.test(raw)?raw:undefined,(cursor:string|undefined)=>{
    if(cursor)params.set(key,cursor);else params.delete(key);
    void router.navigate({href:pathname+(params.size?'?'+params:'')});
  }] as const;
}
export const size = 20;
export const limit = size + 1; // B4 keyset endpoints have no nextCursor; ask for a look-ahead row.
export function nextKey<T>(items: T[], get: (t: T) => string) { return items.length > size ? get(items[size-1]!) : undefined; }
export function useMoneyQuery<T>(key: readonly unknown[], load: (api: ApiClient, signal: AbortSignal) => Promise<T>) {
  const {api, session} = useWorkspace();
  return useQuery({queryKey:['portal','money',session.bindingId,...key],queryFn:({signal})=>load(api,signal),staleTime:0});
}
export function useRefresh() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({queryKey:['portal']});
}
export function Facts({rows}:{rows:readonly (readonly [string,ReactNode])[]}) {
  return <dl className="biz-facts">{rows.map(([label,value])=><div key={label}><dt>{label}</dt><dd>{value ?? '未提供'}</dd></div>)}</dl>;
}
export function Grid({heads,children}:{heads:string[];children:ReactNode}) {
  return <div className="table-scroll"><table><thead><tr>{heads.map(h=><th scope="col" key={h}>{h}</th>)}</tr></thead><tbody>{children}</tbody></table></div>;
}
export function None({children}:{children:ReactNode}) { return <Empty title="暂无记录">{children}</Empty>; }
const kinds:Record<string,string>={lesson:'授课课时',frontend:'前端费用',fixed:'固定劳务',extra:'额外工作',project:'项目费用',labor:'其他劳务',patent:'专利代理费',expense:'其他支出',correction:'冲补差'};
const states:Record<string,string>={draft:'草稿',pending:'待审核',verified:'已核验',rejected:'已驳回',settling:'结算中',settled:'已结算'};
export const kindLabel=(k:string)=>kinds[k]??k;
export const stateLabel=(s:string)=>states[s]??s;
export function ClaimEvidence({id,children}:{id?:string;children:string}) {
  return id ? <DownloadFile id={id}>{children}</DownloadFile> : <>未提供</>;
}
export function ClaimRows({rows}:{rows:Schema['B4Claim'][]}) {
  if (!rows.length) return <None>当前范围内没有费用明细。</None>;
  return <Grid heads={['发生日 / 来源','类别 / 对方','应计','已付','未付','结算状态','最近付款日','核对']}>
    {rows.map(c=><tr key={c.id}>
      <td className="money-copy"><strong>{c.occurredOn}</strong><small className="money-note">{c.description}</small></td>
      <td className="money-copy">{kindLabel(c.kind)} · {claimCategory(c)}
        {c.lesson?<small className="money-note">{c.lesson.teacherName || `老师编号 ${c.lesson.teacherId.slice(0,8)}`} / {c.lesson.studentName || `学员编号 ${c.lesson.studentId.slice(0,8)}`}<br/>{c.units} 课时 × {c.unitRate}</small>:<small className="money-note" title={c.payeeId}>{c.origin?.name || `收款人编号 ${c.payeeId.slice(0,8)}`}</small>}
      </td>
      <td className="money-value">{c.currency} {c.amount}{c.direction==='in'?'（退回）':''}</td><td>{c.paid}</td><td>{c.unpaid}</td>
      <td><Status state={c.state}>{stateLabel(c.state)}</Status></td><td>{c.lastPaymentOn??'—'}</td>
      <td><PageLink to={'/finance/reviews/'+c.id}>查看来源与凭证</PageLink>{c.settlementId && <><br/><PageLink to={'/finance/settlements/'+c.settlementId}>结算明细</PageLink></>}</td>
    </tr>)}
  </Grid>;
}
export function useIntakes(cursor?:string) { return useMoneyQuery(['intakes',cursor],async(api,signal)=>dataOrThrow(await api.GET('/finance/contract-intakes',{signal,params:{query:{limit:size,cursor}}}))); }
export type Choice = {id:string;label:string};
export function StudentChoices({onPick}:{onPick:(c:Choice)=>void}) {
  const [cursor,setCursor]=useState<string>(); const query=useIntakes(cursor);
  return <QueryState query={query}>{d=><><div className="biz-actions">{d.items.map(i=><button key={i.id} type="button" className="button outline" onClick={()=>onPick({id:i.studentId,label:i.customerName})}>{i.customerName} · {i.project} · {i.signedOn}</button>)}</div>{!d.items.length && <None>没有可选择的签约学员。</None>}<Pager cursor={cursor} next={d.nextCursor} onChange={setCursor}/></>}</QueryState>;
}
// Personnel cursors use user ID, while the same person may also be listed as fixed staff.
// Never end a page in the middle of that person's two rows.
export function personPage(rows:Schema['B4Person'][]) {
  const count=rows.length>size&&rows[size-1]?.userId===rows[size]?.userId?size-1:size;
  return {rows:rows.slice(0,count),next:rows.length>size?rows[count-1]?.userId:undefined};
}
export function TeacherChoices({onPick}:{onPick:(c:Choice)=>void}) {
  const [cursor,setCursor]=useState<string>();
  const query=useMoneyQuery(['payees',cursor],async(api,signal)=>dataOrThrow(await api.GET('/management/personnel',{signal,params:{query:{limit,cursor}}})));
  return <QueryState query={query}>{d=>{const page=personPage(d.items), teachers=page.rows.filter(p=>p.kind==='teacher');return <><div className="biz-actions">{teachers.map(p=><button key={p.userId} type="button" className="button outline" title={p.userId} onClick={()=>onPick({id:p.userId,label:p.name})}>{p.name} · 编号 {p.userId.slice(0,8)}</button>)}</div>{!teachers.length && <None>本页核准人员中没有授课老师。</None>}<Pager cursor={cursor} next={page.next} onChange={setCursor}/></>;}}</QueryState>;
}
export type Period={month?:string;year?:string};
export function PeriodFields({period,onChange}:{period:Period;onChange:(p:Period)=>void}) {
  const mode=period.month!==undefined?'month':period.year!==undefined?'year':'all';
  return <><label className="biz-field">统计期间<select value={mode} onChange={e=>onChange(e.target.value==='month'?{month:''}:e.target.value==='year'?{year:''}:{})}><option value="all">全部期间</option><option value="month">按月</option><option value="year">按年</option></select></label>
  {mode==='month'&&<label className="biz-field">月份<input type="month" required value={period.month} onChange={e=>onChange({month:e.target.value})}/></label>}
  {mode==='year'&&<label className="biz-field">年份<input required inputMode="numeric" pattern="[0-9]{4}" maxLength={4} value={period.year} onChange={e=>onChange({year:e.target.value})}/></label>}</>;
}
