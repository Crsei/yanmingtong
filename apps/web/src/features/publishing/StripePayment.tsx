import { useEffect, useRef, useState, type FormEvent } from 'react';
import { PageLink } from '../../ui/Business';
import type { S } from './view';

// Only these Stripe.js operations are used. Never collect payment details in application inputs.
type Card = {mount:(host:HTMLElement)=>void; destroy:()=>void; on:(event:'ready'|'loaderror',callback:()=>void)=>void};
type StripeClient = { elements:()=>{create:(type:'card')=>Card}; confirmCardPayment:(secret:string, options:{payment_method:{card:Card}})=>Promise<{error?:{type?:string}; paymentIntent?:{status:string}}> };
type Factory = (publishableKey:string, settings:{locale:'zh'})=>StripeClient;
let sdk:Promise<Factory>|undefined;
function officialStripe() {
  if (sdk) return sdk;
  sdk = new Promise<Factory>((resolve,reject)=>{
    const script=document.createElement('script');script.src='https://js.stripe.com/v3/';script.async=true;script.referrerPolicy='no-referrer';
    function failed(){window.clearTimeout(timeout);script.remove();script.onload=null;script.onerror=null;sdk=undefined;reject(new Error('支付组件不可用'));}
    const timeout=window.setTimeout(failed,20_000);
    script.onerror=failed;script.onload=()=>{const factory=(window as Window & {Stripe?:Factory}).Stripe;if(!factory){failed();return;}window.clearTimeout(timeout);resolve(factory);};document.head.append(script);
  });return sdk;
}
export function StripePayment({order,refresh}: {order:S['B5COrder'];refresh:()=>void}) {
  const host=useRef<HTMLDivElement>(null);const client=useRef<StripeClient|null>(null);const card=useRef<Card|null>(null);const alive=useRef(false);const submitting=useRef(false);
  const [attempt,setAttempt]=useState(0);const [ready,setReady]=useState(false);const [busy,setBusy]=useState(false);const [error,setError]=useState('');const [submitted,setSubmitted]=useState(false);
  useEffect(()=>{
    let active=true;alive.current=true;setReady(false);setError('');
    const timeout=window.setTimeout(()=>{if(active) setError('支付表单未能就绪，未提交付款。');},25_000);
    void officialStripe().then(create=>{if(!active || !host.current) return;
      const channel=create(order.publishableKey,{locale:'zh'});const field=channel.elements().create('card');client.current=channel;card.current=field;
      field.on('ready',()=>{if(active){window.clearTimeout(timeout);setError('');setReady(true);}});
      field.on('loaderror',()=>{if(active){window.clearTimeout(timeout);setReady(false);setError('安全支付表单加载失败。');}});field.mount(host.current);
    }).catch(()=>{if(active){window.clearTimeout(timeout);setError('无法连接官方支付组件，未提交付款。');}});
    return ()=>{active=false;alive.current=false;window.clearTimeout(timeout);card.current?.destroy();card.current=null;client.current=null;};
  },[order,attempt]);
  async function pay(e:FormEvent) {
    e.preventDefault();if(!ready || submitting.current || submitted || !client.current || !card.current) return;
    submitting.current=true;setBusy(true);setError('');
    try {
      const result=await client.current.confirmCardPayment(order.clientSecret,{payment_method:{card:card.current}});
      if(!alive.current) return;
      if(result.error?.type==='card_error' || result.error?.type==='validation_error') setError('渠道未接受本次卡片付款。请核对卡片信息后使用同一订单重试。');
      else if(result.error || !result.paymentIntent || !['succeeded','processing','requires_capture'].includes(result.paymentIntent.status)) {setSubmitted(true);setError('付款结果未确认。请核对内容权益或联系运营对账，不要重复付款。');}
      else setSubmitted(true);
    } catch {if(alive.current){setSubmitted(true);setError('未收到确定的渠道结果。请先核对权益，不要重复付款。');}}
    finally {submitting.current=false;if(alive.current) {setBusy(false);refresh();}}
  }
  const live = order.publishableKey.startsWith('pk_live_');
  return <form onSubmit={pay} aria-label="Stripe 安全支付">
    <p>{live ? '正式支付 · 提交将实际扣款，请确认订单金额、币种及有效期。' : '测试渠道 · 仅使用 Stripe 测试卡，不输入真实卡号。'}</p>
    <div aria-label="Stripe 托管卡片信息" ref={host}/>
    {!ready && !error && <p role="status">正在加载官方卡片表单…</p>}{error && <p role="alert">{error}</p>}
    {!ready && error && !submitted && <button type="button" className="button outline" onClick={()=>setAttempt(n=>n+1)}>重新加载支付表单</button>}
    {!submitted && <button className="biz-primary" disabled={!ready || busy}>{busy?'正在提交渠道…':live?'确认付款':'向测试渠道提交付款'}</button>}
    {submitted && <p role="status">正在核对结果，页面会自动刷新。请勿重复付款。<PageLink to="/guest/entitlements">查看我的内容权益</PageLink></p>}</form>;
}
