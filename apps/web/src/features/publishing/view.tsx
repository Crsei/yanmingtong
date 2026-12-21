import { PageLink, Pager } from '../../ui/Business';
import type { components } from '@yanmingtong/api-client';

export type S = components['schemas'];
export const pageSize = 20;
export const pageParams = (cursor?: string) => ({ cursor, limit: pageSize + 1 });
export function PublicationPager<T>({ rows, idOf, cursor, onChange }: {rows:T[]; idOf:(row:T)=>string; cursor?:string; onChange:(cursor:string|undefined)=>void}) {
  return <Pager cursor={cursor} next={rows.length > pageSize ? idOf(rows[pageSize - 1]!) : undefined} onChange={onChange} />;
}
export function Moment({ value }: { value:string }) {
  return <time dateTime={value}>{new Date(value).toLocaleString('zh-CN', { timeZoneName:'short' })}</time>;
}
export const kinds = { lecture:'讲座', material:'资料', summer_camp:'夏令营', pre_admission:'预推免' };
export function kindLabel(kind:string) {
  return Object.hasOwn(kinds,kind) ? kinds[kind as keyof typeof kinds] : `未知类别：${kind}`;
}
export function localInput(iso?:string) {
  if (!iso) return '';
  const d = new Date(iso);
  return new Date(d.getTime() - d.getTimezoneOffset()*60_000).toISOString().slice(0,19);
}
export function GuestLinks({resourceId}: {resourceId?: string}) {
  return <section className="guest-links">
    <div><h2>游客专属服务</h2><p className="biz-note">使用游客账号登录，查看可购内容、价格和期限。购买仅开放所列资源，不包含学生工作台。</p></div>
    <nav className="biz-actions" aria-label="游客专属服务">
      <PageLink to={resourceId ? `/guest/offers?resourceId=${encodeURIComponent(resourceId)}` : '/guest/offers'}>{resourceId ? '查看相关商品' : '游客商品与购买'}</PageLink>
      <PageLink to="/guest/orders">我的订单</PageLink><PageLink to="/guest/entitlements">我的内容权益</PageLink>
    </nav>
  </section>;
}
