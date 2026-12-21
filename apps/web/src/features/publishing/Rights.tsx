import { PageLink } from '../../ui/Business';
import { ProtectedReader } from './ProtectedReader';
import { kindLabel, type S } from './view';

type Quote = Pick<S['B5COffer'],'amount'|'currency'|'durationSeconds'>;
export function validOffer(quote:Quote) {
  return Number.isSafeInteger(quote.amount) && quote.amount>0 && /^[a-z]{3}$/.test(quote.currency)
    && Number.isSafeInteger(quote.durationSeconds) && quote.durationSeconds>0;
}

export function matchesOrder(order:S['B5COrder'],offerId:string,quote:Quote) {
  return validOffer(quote) && order.offerId===offerId && order.currency===quote.currency && order.amount===quote.amount
    && /^pk_(test|live)_\S+$/.test(order.publishableKey) && /^pi_\S+_secret_\S+$/.test(order.clientSecret);
}

function period(seconds:number) {
  const days=Math.floor(seconds/86400),hours=Math.floor(seconds/3600)%24,minutes=Math.floor(seconds/60)%60;
  return [days && `${days} 天`,hours && `${hours} 小时`,minutes && `${minutes} 分钟`,seconds%60 && `${seconds%60} 秒`].filter(Boolean).join(' ');
}

export function Price({quote}:{quote:Quote}) {
  if (!validOffer(quote)) return <p role="alert">无法核对金额或期限。</p>;
  const currency = quote.currency.toUpperCase();
  const format = new Intl.NumberFormat('zh-CN',{style:'currency',currency,currencyDisplay:'code'});
  // Stripe retains two decimal places on the wire for legacy ISK and UGX charges.
  const digits = currency==='ISK' || currency==='UGX' ? 2 : format.resolvedOptions().maximumFractionDigits;
  if (digits === undefined) return <p>{quote.amount} {currency}（渠道最小单位） · 有效期 {period(quote.durationSeconds)}</p>;
  return <p className="guest-price"><strong>{format.format(quote.amount / 10 ** digits)}</strong> · 有效期 {period(quote.durationSeconds)}</p>;
}

export function Coverage({items,readable=false}:{items:S['B5CGuestResource'][]; readable?:boolean}) {
  return <section className="guest-coverage">
    <h4>覆盖资源 · {items.length} 项</h4>
    <ul>{items.map(item=><li key={item.id}>
      {item.kind && <span>{kindLabel(item.kind)} · </span>}
      {item.listed ? <PageLink to={`/public/items/${item.id}`}>{item.title}</PageLink>
        : item.title || `${item.available ? '非公开资源' : '内容已撤下'} · ${item.id}`}
      {readable && item.available && <ProtectedReader id={item.id} readLabel="阅读权益内容" downloadLabel="下载权益附件"/>}
    </li>)}</ul>
  </section>;
}
