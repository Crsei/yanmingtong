import { useId, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { salesKeys } from './model';

type Offer = components['schemas']['ReferralOffer'];
const groupedTime = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' });

function OfferInfo({ offer }: { offer: Offer }) {
  return <div>
    <strong>{offer.wechatName}</strong> · {offer.customerName || '未登记姓名'}
    <p>{offer.direction} · {offer.source} · 报班意愿：{offer.intention}</p>
    <p>拉群时间：<time dateTime={offer.groupedAt}>{groupedTime.format(new Date(offer.groupedAt))}</time></p>
    <p>记录 ID：<span className="mono">{offer.id}</span></p>
  </div>;
}

export function ReferralPicker({ value, onChange, disabled = false }: {
  value: Offer | null; onChange: (v: Offer | null) => void; disabled?: boolean;
}) {
  const { api } = useWorkspace();
  const inputId = useId();
  const [draft, setDraft] = useState('');
  const [q, setQ] = useState('');
  const [cursor, setCursor] = useState<string>();
  const edited = draft.trim() !== q;
  const offers = useQuery({ queryKey: [...salesKeys.offers, q, cursor ?? null], enabled: !value && !edited,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/referrals', {
      params: { query: { q: q || undefined, cursor, limit: 20 } }, signal,
    })),
  });
  function search() {
    setDraft(draft.trim());
    setQ(draft.trim());
    setCursor(undefined);
    if (!edited && !cursor) void offers.refetch();
  }
  return <fieldset className="sales-wide" disabled={disabled}>
    <legend>博主获客候选</legend>
    {value ? <>
      <p role="status">已选择以下获客记录</p><OfferInfo offer={value} />
      <button className="button outline" type="button" onClick={() => onChange(null)}>清除选择</button>
    </> : <>
      <p className="sales-note">仅显示当前部门可认领的记录。同名不代表同一客户，请核对拉群时间和记录 ID 后选择。</p>
      <div className="sales-toolbar">
        <div className="sales-field"><label htmlFor={inputId}>候选姓名或微信名</label>
          <input id={inputId} type="text" maxLength={128} placeholder="输入完整姓名或微信名" value={draft}
            onChange={e => setDraft(e.target.value)} onKeyDown={e => {
              if (e.key === 'Enter') { e.preventDefault(); if (!e.nativeEvent.isComposing) search(); }
            }} />
        </div>
        <button className="button outline" type="button" onClick={search}>查询候选</button>
      </div>
      {edited ? <p className="sales-note">请查询以显示新的候选。</p> : offers.isPending ? <Loading>正在读取候选…</Loading>
        : offers.isError ? <Failure error={offers.error} retry={() => void offers.refetch()} />
        : offers.data.items.length ? <ul className="sales-records">{offers.data.items.map(offer => <li key={offer.id}>
          <OfferInfo offer={offer} />
          <button className="button outline" type="button" aria-label={`选择候选 ${offer.wechatName} ${offer.id}`} onClick={() => onChange(offer)}>选择候选</button>
        </li>)}</ul> : <Empty title={q ? '未找到匹配的候选' : '暂无可认领记录'}>{q ? '请核对姓名或微信名，或清空条件查看全部候选。' : '已认领的记录不会再次出现。'}</Empty>}
      {!edited && (cursor || offers.data?.nextCursor) && <nav className="pager" aria-label="候选分页">
        {cursor && <button className="text-action" type="button" onClick={() => setCursor(undefined)}>返回候选首页</button>}
        {offers.data?.nextCursor && !offers.isError && <button className="text-action" type="button" onClick={() => setCursor(offers.data.nextCursor)}>下一页候选</button>}
      </nav>}
    </>}
  </fieldset>;
}
