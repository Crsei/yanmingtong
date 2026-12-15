import * as Dialog from '@radix-ui/react-dialog';
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState, type FormEvent } from 'react';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Notice } from '../../ui/Design';
import { Failure, Loading } from '../../ui/Feedback';
import { clock, directions, LinkMark, sources, webLink } from './records';

type Props = { promotion: boolean; onSaved: (message: string) => void };
const short = { required: true, maxLength: 128 };

function PromotionChoice() {
  const { api, session } = useWorkspace();
  const q = useInfiniteQuery({
    queryKey: ['portal', 'blogger', 'promotion-choices', session.bindingId],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam, signal }) => dataOrThrow(await api.GET('/blogger/promotions', {
      params: { query: { cursor: pageParam, limit: 25 } }, signal,
    })),
    getNextPageParam: last => last.nextCursor,
  });
  return <div className="blogger-wide">
    <label className="biz-field">关联宣发（可选）
      <select name="promotionId" defaultValue="" disabled={q.isPending} aria-busy={q.isFetching}>
        <option value="">不关联</option>
        {q.data?.pages.map(page => page.items.map(r => <option key={r.id} value={r.id}>{r.platform} · {r.account} · {r.url}</option>))}
      </select>
    </label>
    {q.isPending && <Loading>正在读取本人宣发…</Loading>}
    {q.isSuccess && !q.data.pages[0]?.items.length && <p className="biz-note">暂无可关联的宣发，可直接登记获客。</p>}
    {q.isError && <Failure error={q.error} retry={() => void (q.isFetchNextPageError ? q.fetchNextPage() : q.refetch())} />}
    {q.hasNextPage && !q.isError && <button type="button" className="text-action" disabled={q.isFetching} onClick={() => void q.fetchNextPage()}>{q.isFetchingNextPage ? '正在读取…' : '查看更多宣发'}</button>}
  </div>;
}

function ReferralFields() {
  const [priceError, setPriceError] = useState('');
  return <>
    <label>微信名<input name="wechatName" placeholder="请输入微信名" {...short} /></label>
    <label>报班意向<input name="intention" placeholder="选择或输入报班意向" list="blogger-intentions" {...short} /></label>
    <datalist id="blogger-intentions">{['强', '中', '弱', '无'].map(level => <option key={level} value={level} />)}</datalist>
    <label>拉群时间<input name="groupedAt" type="datetime-local" required /></label>
    <label>获客来源<select name="source" required defaultValue=""><option value="" disabled>请选择</option>{sources.map(s => <option key={s}>{s}</option>)}</select></label>
    <label>申请方向<select name="direction" required defaultValue=""><option value="" disabled>请选择</option>{directions.map(d => <option key={d}>{d}</option>)}</select></label>
    <label>客户姓名<input name="customerName" maxLength={128} placeholder="选填" /></label>
    <label>登记单价<input name="unitPrice" inputMode="decimal" required pattern={'[0-9]{1,18}(\\.[0-9]{1,4})?'} placeholder="例如 100.00"
      aria-invalid={!!priceError} aria-describedby={priceError ? 'blogger-price-error' : undefined}
      onInvalid={e => {
        // Keep the inline error visible instead of covering it with a second browser tooltip.
        e.preventDefault();
        const input = e.currentTarget;
        setPriceError(input.validity.valueMissing ? '请填写单价' : '请输入非负金额，最多四位小数。');
        if (input.form?.querySelector('input:invalid, select:invalid') === input) input.focus();
      }}
      onInput={() => setPriceError('')} />
      {priceError && <small role="alert" id="blogger-price-error">{priceError}</small>}
    </label>
    <label>币种<input name="currency" defaultValue="CNY" required pattern="[A-Z]{3}" maxLength={3} /></label>
    <PromotionChoice />
  </>;
}

function PromotionFields() {
  return <>
    <label className="blogger-wide">发布账号<input name="account" placeholder="请输入发布账号" {...short} /></label>
    <label className="blogger-wide">平台<input name="platform" placeholder="请选择或输入发布平台" list="blogger-platforms" {...short} /></label>
    <datalist id="blogger-platforms"><option value="小红书" /></datalist>
    <label className="blogger-wide">发布链接<span className="blogger-link-input"><LinkMark /><input name="url" type="url" required maxLength={2048} placeholder="https://" aria-describedby="blogger-link-help" /></span></label>
    <small className="blogger-wide" id="blogger-link-help">请填写完整的 http:// 或 https:// 链接，保存时自动校验。</small>
    <label className="blogger-wide">备注<textarea name="notes" rows={6} maxLength={2048} placeholder="选填" /></label>
  </>;
}

function Entry({ promotion, onSaved }: Props) {
  const { api, session } = useWorkspace();
  const queries = useQueryClient();
  const posting = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [uncertain, setUncertain] = useState(false);
  function refresh() {
    void queries.invalidateQueries({ queryKey: ['portal', 'blogger'] });
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (posting.current || uncertain) return;
    const form = new FormData(event.currentTarget);
    const val = (key: string) => String(form.get(key) ?? '').trim();
    posting.current = true; setBusy(true); setError('');
    try {
      if (promotion) {
        if (!webLink(val('url'))) { setError('请输入不含账号密码的 HTTP 或 HTTPS 发布链接。'); return; }
        const post = dataOrThrow(await api.POST('/blogger/promotions', { body: {
          platform: val('platform'), account: val('account'), url: val('url'), notes: val('notes') || undefined,
        } }));
        onSaved(`宣发已登记：${post.platform} · ${post.account}`);
      } else {
        const direction = directions.find(d => d === val('direction'));
        const source = sources.find(s => s === val('source'));
        const date = new Date(val('groupedAt'));
        if (!direction || !source || !Number.isFinite(date.getTime())) { setError('请核对拉群时间、申请方向和来源。'); return; }
        const r = dataOrThrow(await api.POST('/blogger/leads', { body: {
          wechatName: val('wechatName'), customerName: val('customerName') || undefined, groupedAt: date.toISOString(),
          direction, intention: val('intention'), source, unitPrice: val('unitPrice'), currency: val('currency'),
          promotionId: val('promotionId') || undefined,
        } }));
        onSaved(`获客已登记：${r.wechatName}`);
      }
      refresh();
    } catch (cause) {
      setError(explain(cause));
      if (!(cause instanceof ApiFailure) || cause.status >= 500) { setUncertain(true); refresh(); }
    } finally { posting.current = false; setBusy(false); }
  }
  return <Dialog.Portal container={document.getElementById('workspace-overlays')}>
    <Dialog.Overlay className="blogger-overlay" />
    <Dialog.Content className={`biz-page blogger-dialog${promotion ? ' blogger-drawer' : ''}`} aria-describedby={undefined}
      onEscapeKeyDown={event => { if (posting.current) event.preventDefault(); }} onInteractOutside={event => event.preventDefault()}>
      <Dialog.Title>{promotion ? '登记宣发' : '登记获客'}
        <small>{busy ? '正在保存…' : promotion ? '已发布内容' : '签单状态由销售端同步'}</small>
      </Dialog.Title>
      <Notice tone="info">{promotion ? `当前博主：${session.displayName}，仅本人记录可见。` : '请填写本次获客的登记单价，可关联已发布的宣发。'}</Notice>
      <form onSubmit={submit} autoComplete="off">
        <fieldset disabled={busy || uncertain} aria-label={promotion ? '登记新的公开宣发' : '登记本人的转介信息'}>
          <div className="biz-fields">{promotion ? <PromotionFields /> : <ReferralFields />}</div>
        </fieldset>
        {error && <p className="error-panel" role="alert">{error}{uncertain && ' 没有收到可确认的回执，请先核对列表，不要重复登记。'}</p>}
        <div className="biz-actions blogger-footer">
          {(!promotion || uncertain) && <Dialog.Close type="button" className="button outline" disabled={busy}>{uncertain ? '返回核对记录' : '取消'}</Dialog.Close>}
          <button type="submit" className="biz-primary" disabled={busy || uncertain}>{promotion ? '保存宣发' : '保存获客'}</button>
        </div>
      </form>
      <Dialog.Close type="button" aria-label="关闭" className="blogger-close" disabled={busy}>×</Dialog.Close>
    </Dialog.Content>
  </Dialog.Portal>;
}

export function Registration({ promotion, onSaved }: Props) {
  const [open, setOpen] = useState(false);
  return <Dialog.Root open={open} onOpenChange={setOpen}>
    <Dialog.Trigger className="biz-primary blogger-add"><span aria-hidden="true">＋</span>{promotion ? '登记宣发' : '登记获客'}</Dialog.Trigger>
    {open && <Entry promotion={promotion} onSaved={message => { setOpen(false); onSaved(message); }} />}
  </Dialog.Root>;
}

export function ReferralDetails({ row }: { row: components['schemas']['Referral'] }) {
  return <Dialog.Root>
    <Dialog.Trigger className="text-action">查看</Dialog.Trigger>
    <Dialog.Portal container={document.getElementById('workspace-overlays')}>
      <Dialog.Overlay className="blogger-overlay" />
      <Dialog.Content className="biz-page blogger-dialog blogger-view" aria-describedby={undefined}>
        <Dialog.Title>查看获客 · {row.signed ? '已签单' : '未签单'}</Dialog.Title>
        <Notice tone={row.signed ? 'warning' : 'info'}>{row.signed ? '已签单记录已锁定，如需修改请联系运营。' : '签单状态由销售端同步。'}</Notice>
        <dl className="blogger-details">
          <div><dt>微信名</dt><dd>{row.wechatName}</dd></div>
          <div><dt>报班意向</dt><dd>{row.intention}</dd></div>
          <div><dt>拉群时间</dt><dd>{clock.format(new Date(row.groupedAt))}</dd></div>
          <div><dt>获客来源</dt><dd>{row.source}</dd></div>
          <div><dt>申请方向</dt><dd>{row.direction}</dd></div>
          <div><dt>是否签单</dt><dd>{row.signed ? '已签单' : '未签单'}</dd></div>
          <div className="blogger-wide"><dt>登记单价</dt><dd>{row.unitPrice} {row.currency}</dd></div>
        </dl>
        <p className="biz-note">客户姓名：{row.customerName || '—'} · {row.promotionId ? '已关联宣发' : '未关联宣发'}</p>
        <Dialog.Close type="button" aria-label="关闭" className="blogger-close">×</Dialog.Close>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}
