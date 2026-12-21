import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useLocation, useRouter } from '@tanstack/react-router';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageTitle, Panel, PageLink, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Coverage, Price, validOffer, matchesOrder } from './Rights';
import { Moment, pageParams, pageSize, PublicationPager, type S } from './view';

type Offer = S['B5COffer'];
type Grant = S['B5CEntitlement'];

function Purchase({offer}: {offer:Offer}) {
  const {api, session} = useWorkspace();
  const router = useRouter();
  const lock = useRef(false);
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState('');
  const [blocked,setBlocked] = useState(false);
  const previous = offer.latestOrderId;
  if (previous && !offer.renewable) return <PageLink to={`/guest/orders/${previous}`}>查看已有订单与支付结果</PageLink>;
  if (!validOffer(offer)) return <p role="alert">报价无效，已暂停购买。</p>;
  if (session.systemPreview || session.previewAdminBindingId) return <p className="biz-note">只读预览中不可购买。</p>;

  async function create() {
    if (lock.current || blocked) return;
    lock.current = true;
    setBusy(true);
    setError('');
    try {
      // Binding-scoped and stable after a lost response; an expired grant has one renewal intent.
      const key = previous ? `renew:${previous}:${offer.id}` : `first:${offer.id}`;
      const result = dataOrThrow(await api.POST('/guest/orders', {
        params:{header:{'Idempotency-Key':key}}, body:{offerId:offer.id}, cache:'no-store',
      }));
      if (!matchesOrder(result,offer.id,offer)) {
        setBlocked(true);
        setError('订单与报价或支付渠道不符，未进入支付。请从我的订单核对。');
        return;
      }
      // The route carries only the order ID. A reload can resume the same intent via authenticated POST.
      await router.navigate({href:`/guest/orders/${result.id}`});
    } catch (e) {
      if (e instanceof ApiFailure && e.status === 409) {
        setBlocked(true);
        setError('当前订单不可重复支付，请查看我的订单或联系运营对账。');
      } else if (e instanceof ApiFailure && [401,403,404,422].includes(e.status)) {
        setBlocked(true);
        setError(`无法为当前身份和商品创建订单（${e.status}）。请刷新并核对商品。`);
      } else {
        setError('支付渠道未就绪或建单结果未确认。请查看我的订单，重试只核对同一笔订单，不会开通权益。');
      }
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }
  return <div>
    {error && <p role="alert">{error} <PageLink to="/guest/orders">查看我的订单</PageLink></p>}
    <button type="button" className="biz-primary" disabled={busy || blocked} onClick={()=>void create()}>
      {busy ? '正在核对订单…' : previous ? '创建续购订单' : '创建订单'}
    </button>
  </div>;
}

function OfferCard({offer}:{offer:Offer}) {
  return <article className="biz-card guest-card">
    <h3>{offer.title}</h3>
    <Price quote={offer}/>
    <p className="biz-note">商品：{offer.product} · 报价版本 {offer.version}</p>
    <Coverage items={offer.items}/>
    <Purchase key={offer.latestOrderId} offer={offer}/>
  </article>;
}

export function GuestOffers() {
  const resourceId = useLocation({select:s => s.search.resourceId});
  return <Offers key={resourceId} resourceId={resourceId}/>;
}
function Offers({resourceId}:{resourceId?:string}) {
  const {api} = useWorkspace();
  const [cursor,setCursor] = useState<string>();
  const q = useQuery({
    queryKey:['portal','guest','offers',resourceId,cursor],staleTime:0,gcTime:0,
    queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/offers',{
      params:{query:{...pageParams(cursor),resourceId}},signal,cache:'no-store',
    })),
  });
  return <div className="biz-page guest-page">
    <PageTitle title="游客商品" eyebrow="游客 / 内容购买">单次购买，按核验通过的支付时间起算，不自动续费。仅限当前游客身份访问所列内容和已有附件，不包含学生服务。任何已核实的退款都会撤销该订单的全部权益。</PageTitle>
    <div className="biz-actions"><PageLink to="/public">公开首页</PageLink><PageLink to="/guest/orders">我的订单</PageLink><PageLink to="/guest/entitlements">我的内容权益</PageLink></div>
    {resourceId && <div className="biz-actions"><PageLink to={`/public/items/${resourceId}`}>返回公开预览</PageLink><PageLink to="/guest/offers">查看全部商品</PageLink></div>}
    <Panel title={resourceId ? '覆盖此内容的商品' : '当前可购商品'} actions={<button type="button" className="button outline" disabled={q.isFetching} onClick={()=>void q.refetch()}>刷新商品</button>}>
      <QueryState query={q}>{rows=><>
        {rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(offer=><OfferCard key={offer.id} offer={offer}/>)}</div>
          : <Empty title="暂无可购商品">{resourceId ? '当前没有覆盖此内容的有效报价。' : '当前没有已启用且覆盖资源仍在出版的报价。'}</Empty>}
        <PublicationPager rows={rows} idOf={v=>v.id} cursor={cursor} onChange={setCursor}/>
      </>}</QueryState>
    </Panel>
  </div>;
}

function Renewal({grant}:{grant:Grant}) {
  const {api}=useWorkspace();
  const q=useQuery({
    queryKey:['portal','guest','renewal',grant.offerId],staleTime:0,gcTime:0,
    queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/offers',{params:{query:{offerId:grant.offerId}},signal,cache:'no-store'})),
  });
  return <QueryState query={q}>{([offer])=>offer ? <OfferCard offer={offer}/> : <p>原报价已不可购。<PageLink to="/guest/offers">查看当前商品</PageLink></p>}</QueryState>;
}

function EntitlementCard({grant}:{grant:Grant}) {
  const [now,setNow]=useState(()=>Date.now());
  const [renew,setRenew]=useState(false);
  const starts=Date.parse(grant.startsAt),ends=Date.parse(grant.endsAt);
  const valid=Number.isFinite(starts) && Number.isFinite(ends) && ends>starts;
  const label=!valid?'权益状态未知':grant.revoked?'已撤权':now<starts?'尚未生效':now>=ends?'已过期':grant.accessible?'有效期内':'当前环境不可用';
  useEffect(()=>{
    let timer:number|undefined;
    function update(){
      const time=Date.now();setNow(time);
      const next=time<starts ? starts : ends;
      if(valid && next>time) timer=window.setTimeout(update,Math.min(next-time+1,2_147_000_000));
    }
    update();
    return ()=>window.clearTimeout(timer);
  },[valid,starts,ends]);
  return <article className="biz-card guest-card">
    <h3>{grant.title}</h3><span className="guest-state" data-active={label==='有效期内'}>{label}</span>
    <PageLink to={`/guest/orders/${grant.orderId}`}>订单编号：{grant.orderId}</PageLink>
    {!valid ? <p role="alert">服务返回的权益期限无效，已关闭阅读。</p> : <p>权益期限：<Moment value={grant.startsAt}/> 至 <Moment value={grant.endsAt}/>（不含）</p>}
    <Coverage items={grant.items} readable={label==='有效期内'}/>
    {grant.revoked && <p>此订单已退款或撤权，不再提供阅读或下载。如有疑问，请提供订单编号联系运营核对。</p>}
    {label==='已过期' && (renew ? <Renewal grant={grant}/> : <button type="button" className="button outline" onClick={()=>setRenew(true)}>核对续购报价</button>)}
  </article>;
}

export function Entitlements() {
  const {api}=useWorkspace();
  const [cursor,setCursor]=useState<string>();
  const q=useQuery({
    queryKey:['portal','guest','entitlements',cursor],staleTime:0,gcTime:0,refetchOnWindowFocus:'always',refetchInterval:15_000,
    queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/entitlements',{params:{query:pageParams(cursor)},signal,cache:'no-store'})),
  });
  return <div className="biz-page guest-page">
    <PageTitle title="我的内容权益" eyebrow="游客 / 权益中心">仅列出服务端已确认归属于当前身份的权益。退款或撤权、到期、内容撤下均可能停止访问。</PageTitle>
    <div className="biz-actions"><PageLink to="/guest/offers">游客商品与购买</PageLink><PageLink to="/guest/orders">查看订单与支付结果</PageLink></div>
    <Panel title="订单权益" actions={<button type="button" className="button outline" onClick={()=>void q.refetch()} disabled={q.isFetching}>刷新权益</button>}>
      <QueryState query={q}>{rows=><>
        {rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(grant=><EntitlementCard key={grant.orderId} grant={grant}/>)}</div>
          : <Empty title="暂无已确认权益">如已向渠道付款，请刷新或联系运营核对，不要重复付款。</Empty>}
        <PublicationPager rows={rows} idOf={v=>v.orderId} cursor={cursor} onChange={setCursor}/>
      </>}</QueryState>
    </Panel>
  </div>;
}
