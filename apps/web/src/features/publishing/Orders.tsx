import { useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Coverage, matchesOrder, Price } from './Rights';
import { StripePayment } from './StripePayment';
import { Moment, pageParams, pageSize, PublicationPager, type S } from './view';

type Order = S['B5CGuestOrder'];
const outcomes: Record<Order['status'], [string,string]> = {
  pending: ['待支付或待确认','尚未收到有效的支付通知。如已付款，请等待核验，不要重复付款。'],
  processing: ['支付处理中','渠道正在处理付款，请稍后刷新。核验完成前不会开通权益。'],
  failed: ['支付失败','本次付款未成功，未开通权益。请核对卡片信息，使用原订单重试。'],
  canceled: ['支付已取消','渠道已取消此订单，无法继续支付。如需再次购买，请联系运营核对。'],
  paid: ['支付成功','已核实付款并开通权益。请在有效期内阅读或下载仍在出版的内容。'],
  scheduled: ['已付款，权益尚未生效','请在生效后刷新权益。'],
  expired: ['权益已过期','原订单的阅读与下载权限已结束。可在权益中心核对续购报价。'],
  revoked: ['权益已撤销','此订单已退款或撤权，不再提供阅读与下载。请提供订单编号联系运营核对。'],
  unavailable: ['已付款，当前环境不可用','此订单不属于当前支付环境，无法在此访问。如有疑问，请联系运营核对。'],
};

function OrderFacts({order}:{order:Order}) {
  return <>
    <Price quote={order}/>
    <p className="biz-note">订单编号：{order.id}<br/>下单时间：<Moment value={order.createdAt}/></p>
    {order.startsAt && order.endsAt && <p>权益期限：<Moment value={order.startsAt}/> 至 <Moment value={order.endsAt}/>（不含）</p>}
  </>;
}

export function GuestOrders() {
  const {api} = useWorkspace();
  const [cursor,setCursor] = useState<string>();
  const q = useQuery({
    queryKey:['portal','guest','orders',cursor],staleTime:0,gcTime:0,
    queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/orders',{params:{query:pageParams(cursor)},signal,cache:'no-store'})),
  });
  return <div className="biz-page guest-page">
    <PageTitle title="我的订单" eyebrow="游客 / 购买记录">按下单时间从新到旧排列。支付结果和权益以服务端核验为准。</PageTitle>
    <div className="biz-actions"><PageLink to="/guest/offers">游客商品与购买</PageLink><PageLink to="/guest/entitlements">我的内容权益</PageLink></div>
    <Panel title="全部订单" actions={<button type="button" className="button outline" disabled={q.isFetching} onClick={()=>void q.refetch()}>刷新订单</button>}>
      <QueryState query={q}>{rows=><>
        {rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(order=><article className="biz-card guest-card" key={order.id}>
          <h3>{order.title}</h3><span className="guest-state" data-active={order.status==='paid'}>{outcomes[order.status][0]}</span>
          <OrderFacts order={order}/>
          <PageLink to={`/guest/orders/${order.id}`}>{order.canResume?'继续支付或查看结果':'查看订单详情'}</PageLink>
        </article>)}</div> : <Empty title="暂无订单">当前游客身份还没有下单记录。</Empty>}
        <PublicationPager rows={rows} idOf={v=>v.id} cursor={cursor} onChange={setCursor}/>
      </>}</QueryState>
    </Panel>
  </div>;
}

function Resume({order,refresh}:{order:Order;refresh:()=>void}) {
  const {api,session} = useWorkspace();
  const [checkout,setCheckout] = useState<S['B5COrder']>();
  const [error,setError] = useState('');
  const [busy,setBusy] = useState(false);
  const lock = useRef(false);
  if (session.systemPreview || session.previewAdminBindingId) return <p className="biz-note">只读预览中不可支付。</p>;
  if (!order.canResume) return <p className="biz-note">此订单暂不可支付。请核对商品和渠道状态，或联系运营对账。</p>;
  async function resume() {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError('');
    try {
      const result = dataOrThrow(await api.POST('/guest/orders/{id}/resume',{params:{path:{id:order.id}},cache:'no-store'}));
      if (order.id !== result.id || !matchesOrder(result,order.offerId,order)) {
        setError('订单与报价或支付渠道不符，已关闭支付。请联系运营核对。');
        return;
      }
      setCheckout(result);
    } catch(e) {
      setError(e instanceof ApiFailure && e.status===409 ? '订单已变更或需对账，不能继续支付。' : explain(e));
      refresh();
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }
  if (checkout) return <StripePayment order={checkout} refresh={refresh}/>;
  return <div>{error && <p role="alert">{error}</p>}
    <button type="button" className="biz-primary" disabled={busy} onClick={()=>void resume()}>{busy ? '正在核对原订单…' : '打开安全支付表单'}</button>
  </div>;
}

export function OrderResult({id}:{id:string}) {
  const {api} = useWorkspace();
  const q = useQuery<Order>({
    queryKey:['portal','guest','order',id],staleTime:0,gcTime:0,refetchOnWindowFocus:'always',
    refetchInterval:query=>{
      const state=query.state.data?.status;
      if (query.state.error || !state) return false;
      if (state==='pending' || state==='processing') return 5000;
      return state==='scheduled' || state==='paid' || state==='failed' ? 15000 : false;
    },
    queryFn:async({signal})=>dataOrThrow(await api.GET('/guest/orders/{id}',{params:{path:{id}},signal,cache:'no-store'})),
  });
  const refresh = ()=>void q.refetch();
  return <div className="biz-page guest-page">
    <PageTitle title="支付结果" eyebrow="游客 / 订单详情">本页仅显示服务端核验结果。支付窗口关闭或跳转不代表付款成功。</PageTitle>
    <div className="biz-actions"><PageLink to="/guest/orders">返回我的订单</PageLink><PageLink to="/guest/entitlements">查看我的内容权益</PageLink><PageLink to="/guest/offers">返回商品</PageLink></div>
    <QueryState query={q}>{order=><Panel title={order.title} actions={<button className="button outline" type="button" disabled={q.isFetching} onClick={refresh}>刷新支付结果</button>}>
      <section role="status" className="guest-outcome" data-state={order.status}>
        <h3>{outcomes[order.status][0]}</h3><p>{outcomes[order.status][1]}</p>
      </section>
      <OrderFacts order={order}/>
      <Coverage items={order.items}/>
      {(order.status==='pending' || order.status==='failed') && <Resume key={order.status} order={order} refresh={refresh}/>}
      {order.status==='paid' && <PageLink className="biz-primary" to="/guest/entitlements">前往权益中心阅读</PageLink>}
    </Panel>}</QueryState>
  </div>;
}
