import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageTitle, Panel, PageLink, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { ProtectedReader } from './ProtectedReader';
import { StripePayment } from './StripePayment';
import { Moment, pageParams, pageSize, PublicationPager, type S } from './view';

type Offer=S['B5COffer'];type Grant=S['B5CEntitlement'];
function validPrice(amount:number,currency:string) {return Number.isSafeInteger(amount) && amount>0 && /^[a-z]{3}$/.test(currency);}
function Purchase({offer,previousOrder}: {offer:Offer;previousOrder?:string}) {
  const {api}=useWorkspace();const lock=useRef(false);const [busy,setBusy]=useState(false);const [error,setError]=useState('');const [blocked,setBlocked]=useState(false);
  const [order,setOrder]=useState<S['B5COrder']>();const [pay,setPay]=useState(false);
  const valid=validPrice(offer.amount,offer.currency);
  async function create() {
    if(lock.current || order || blocked || !valid) return;
    lock.current=true;setBusy(true);setError('');
    try {
      // Stable after a lost response, page reload, or binding rotation. The server scopes
      // keys to the active binding. A renewal is a distinct intent for one expired grant.
      const key=previousOrder ? `renew:${previousOrder}:${offer.id}` : `first:${offer.id}`;
      const result=dataOrThrow(await api.POST('/guest/orders',{params:{header:{'Idempotency-Key':key}},body:{offerId:offer.id},cache:'no-store'}));
      if(result.offerId!==offer.id || result.currency!==offer.currency || result.amount!==offer.amount || !/^pk_test_\S+$/.test(result.publishableKey) || !/^pi_\S+_secret_\S+$/.test(result.clientSecret)) {
        setBlocked(true);setError(`订单 ${result.id} 未进入支付。请核对报价与测试渠道配置；工作台预览不接收真实付款。`);return;
      }
      setOrder(result);
    } catch(e) {
      if(e instanceof ApiFailure && e.status===409){setBlocked(true);setError('订单需要对账，请联系运营核对当前购买意图；不可另建订单替代。');}
      else if(e instanceof ApiFailure && [401,403,404,422].includes(e.status)){setBlocked(true);setError(`无法为当前身份和商品创建订单（${e.status}）。请刷新并核对商品。`);}
      else setError('渠道未就绪或建单结果未确认。不会开放内容；再次创建将核对同一购买意图，不另起渠道单。');
    } finally {lock.current=false;setBusy(false);}
  }
  return <div>{!valid && <p role="alert">报价无效，已暂停购买。</p>}{error && <p role="alert">{error}</p>}{!order && <button type="button" className="biz-primary" disabled={!valid || busy || blocked} onClick={()=>void create()}>{busy?'正在核对订单…':previousOrder?'创建续购订单':'创建订单'}</button>}
    {order && <section aria-label="渠道订单"><h4>订单已建立，权益待服务端确认</h4><p>订单编号：{order.id} · {order.amount} {order.currency.toUpperCase()}（渠道最小单位）</p>
      {pay ? <StripePayment order={order}/> : <button type="button" className="button outline" onClick={()=>setPay(true)}>打开安全支付表单</button>}</section>}</div>;
}
function OfferCard({offer,previousOrder}:{offer:Offer;previousOrder?:string}) {
  return <article className="biz-card"><h3>{offer.title}</h3><p>商品：{offer.product} · 报价版本 {offer.version}</p><p>价格：{offer.amount} {offer.currency.toUpperCase()}（渠道最小单位） · 有效时长：{offer.durationSeconds} 秒</p><details><summary>查看本版覆盖的资源</summary><ul>{offer.resources.map(id=><li key={id}>{id}</li>)}</ul></details><Purchase offer={offer} previousOrder={previousOrder}/></article>;
}
export function GuestOffers() {
  const {api}=useWorkspace();const [cursor,setCursor]=useState<string>();
  const q=useQuery({queryKey:['portal','guest','offers',cursor],staleTime:0,queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/offers',{params:{query:pageParams(cursor)},signal,cache:'no-store'}))});
  return <div className="biz-page"><PageTitle title="游客商品" eyebrow="游客 / 内容购买">查看已获准销售的报价、版本、访问范围和期限。建单或渠道返回不会直接授予权益。</PageTitle><PageLink to="/guest/entitlements">我的内容权益</PageLink>
    <Panel title="当前可购商品" actions={<button type="button" className="button outline" onClick={()=>void q.refetch()}>刷新商品</button>}><QueryState query={q}>{rows=><>{rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(offer=><OfferCard key={offer.id} offer={offer}/>)}</div>:<Empty title="暂无可购商品">当前没有已启用且覆盖资源仍在出版的报价。</Empty>}<PublicationPager rows={rows} idOf={v=>v.id} cursor={cursor} onChange={setCursor}/></>}</QueryState></Panel></div>;
}
function Renewal({grant}:{grant:Grant}) {
  const {api}=useWorkspace();
  const q=useQuery({queryKey:['portal','guest','renewal',grant.offerId],staleTime:0,gcTime:0,queryFn:async({signal})=>{
    let cursor:string|undefined;
    for(;;){const rows=dataOrThrow(await api.GET('/guest/offers',{params:{query:{cursor,limit:100}},signal,cache:'no-store'}));const match=rows.find(o=>o.id===grant.offerId);if(match) return match;if(rows.length<100) return null;cursor=rows[rows.length-1]!.id;}
  }});
  return <QueryState query={q}>{offer=>offer ? <OfferCard offer={offer} previousOrder={grant.orderId}/> : <p>原报价已不可购。<PageLink to="/guest/offers">查看当前商品</PageLink></p>}</QueryState>;
}
function EntitlementCard({grant}:{grant:Grant}) {
  const [now,setNow]=useState(()=>Date.now());const [renew,setRenew]=useState(false);
  const starts=Date.parse(grant.startsAt),ends=Date.parse(grant.endsAt);
  const datesValid=Number.isFinite(starts) && Number.isFinite(ends) && ends>starts && typeof grant.revoked==='boolean';
  const label=!datesValid?'权益状态未知':grant.revoked?'已撤权':now<starts?'尚未生效':now>=ends?'已过期':'有效期内';
  useEffect(()=>{
    let timer:number|undefined;
    function update(){
      const time=Date.now();setNow(time);
      const next=time<starts ? starts : ends;
      if(datesValid && next>time) timer=window.setTimeout(update,Math.min(next-time+1,2_147_000_000));
    }
    update();
    return ()=>window.clearTimeout(timer);
  },[datesValid,starts,ends]);
  return <article className="biz-card"><h3>{label}</h3><p>订单编号：{grant.orderId}</p><p>报价编号：{grant.offerId}</p>{!datesValid ? <p role="alert">服务返回的权益期限或状态无效，已关闭阅读。</p>:<p>权益期限：<Moment value={grant.startsAt}/> 至 <Moment value={grant.endsAt}/>（不含）</p>}
    <h4>覆盖资源</h4><ul>{grant.resources.map(id=><li key={id}><p>资源：{id}</p>{label==='有效期内' && <ProtectedReader id={id} readLabel="阅读权益内容" downloadLabel="下载权益附件"/>}</li>)}</ul>
    {label==='已过期' && (renew ? <Renewal grant={grant}/> : <button type="button" className="button outline" onClick={()=>setRenew(true)}>核对续购报价</button>)}</article>;
}
export function Entitlements() {
  const {api}=useWorkspace();const [cursor,setCursor]=useState<string>();
  const q=useQuery({queryKey:['portal','guest','entitlements',cursor],staleTime:0,gcTime:0,refetchOnWindowFocus:'always',refetchInterval:15_000,queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/entitlements',{params:{query:pageParams(cursor)},signal,cache:'no-store'}))});
  return <div className="biz-page"><PageTitle title="我的内容权益" eyebrow="游客 / 权益中心">仅列出服务端已确认归属于当前身份的权益。退款或撤权、到期、内容撤下均可能停止访问。</PageTitle><PageLink to="/guest/offers">游客商品与购买</PageLink><Panel title="订单权益" actions={<button type="button" className="button outline" onClick={()=>void q.refetch()} disabled={q.isFetching}>刷新权益</button>}><QueryState query={q}>{rows=><>{rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(grant=><EntitlementCard key={grant.orderId} grant={grant}/>)}</div>:<Empty title="暂无已确认权益">如已向渠道付款，请刷新或联系运营核对，不要重复付款。</Empty>}<PublicationPager rows={rows} idOf={v=>v.orderId} cursor={cursor} onChange={setCursor}/></>}</QueryState></Panel></div>;
}
