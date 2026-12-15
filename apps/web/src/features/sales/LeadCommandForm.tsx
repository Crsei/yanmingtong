import type { components } from '@yanmingtong/api-client';
import { openStatuses, type OpenStatus } from './model';
import { ReferralPicker } from './ReferralPicker';
import styles from './SalesLeadDetail.module.css';

type Versioned = { expectedVersion: number };
export type DetailDraft = Versioned & (
  | { kind: 'follow'; status: OpenStatus; note: string }
  | { kind: 'referral'; offer: components['schemas']['ReferralOffer'] | null; reason: string }
);

export type Review = { message: string; checked?: { version: number; status: string }; blocked?: string; failure?: string };

export function LeadCommandForm({ draft, onChange, review, busy, locked, error, onSubmit, onCheck, onAccept, onClose }: {
  draft: DetailDraft; onChange: (draft: DetailDraft) => void; review: Review | null; busy: boolean; locked: boolean; error: string;
  onSubmit: () => void; onCheck: () => void; onAccept: () => void; onClose: () => void;
}) {
  const follow = draft.kind === 'follow';
  const disabled = busy || !!review || locked;
  return <form className={styles.form} aria-label={follow ? '新增跟进' : '补关联博主转介'} onSubmit={event => { event.preventDefault(); onSubmit(); }}>
    <h3>{follow ? '本次跟进' : '补关联博主转介'}</h3>
    <p className="sales-note">本次操作基于版本 {draft.expectedVersion}。保存前请核对{follow ? '跟进状态和内容' : '转介记录及确认依据'}。</p>
    {draft.kind === 'follow' ? <div className="sales-fields">
      <label className="sales-field" htmlFor="detail-status">跟进状态<select id="detail-status" value={draft.status} disabled={disabled} autoFocus
        onChange={e => { const status = openStatuses.find(value => value === e.target.value); if (status) onChange({ ...draft, status }); }}>
        {openStatuses.map(value => <option key={value} value={value}>{value}</option>)}
      </select></label>
      <div className="sales-stage-options sales-wide" role="group" aria-label="选择跟进阶段">
        {openStatuses.map(status => <button key={status} type="button" disabled={disabled} aria-pressed={status === draft.status}
          onClick={() => onChange({ ...draft, status })}>{status}</button>)}
      </div>
      <label className="sales-field sales-wide" htmlFor="detail-note">跟进内容<textarea id="detail-note" rows={4} required value={draft.note} disabled={disabled} placeholder="记录本次沟通及下一步安排"
        aria-describedby="detail-note-limit" onChange={e => onChange({ ...draft, note: e.target.value })}/></label>
      <small id="detail-note-limit" className="sales-note">最多 2048 字。仅记录本次沟通及下一步安排。</small>
    </div> : <>
      <ReferralPicker value={draft.offer} onChange={offer => onChange({ ...draft, offer })} disabled={disabled}/>
      <label className="sales-field" htmlFor="detail-reason">确认依据<textarea id="detail-reason" rows={3} required disabled={disabled} value={draft.reason}
        onChange={e => onChange({ ...draft, reason: e.target.value })}/></label>
    </>}
    {error && <p className="sales-inline-error" role="alert">{error}</p>}
    {review && <div className={styles.review} role="alert">
      <strong>{review.message}</strong>
      {review.checked && <p>服务器当前版本 {review.checked.version} · 状态：{review.checked.status}。请核对最新客户信息和跟进记录。</p>}
      {review.blocked && <p>{review.blocked}</p>}
      {review.failure && <p>{review.failure}</p>}
      {busy && <p>正在核对服务端记录…</p>}
      {!busy && !review.checked && <button className="button outline" type="button" onClick={onCheck}>重新核对服务端记录</button>}
      {!busy && !locked && review.checked && !review.blocked && <button className="button outline" type="button" onClick={onAccept}>已核对，使用当前版本</button>}
    </div>}
    <div className="sales-actions">
      {!locked && <button className="sales-primary" disabled={disabled} type="submit">{follow ? '保存跟进' : '保存关联'}</button>}
      <button className="button outline" disabled={busy} type="button" onClick={onClose}>{locked || review?.blocked ? '关闭草稿' : '取消'}</button>
    </div>
  </form>;
}
