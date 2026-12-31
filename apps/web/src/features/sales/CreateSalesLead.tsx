import { useRef, useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { leadStatuses, salesKeys, type Lead, type LeadStatus } from './model';
import { LeadBadge } from './Presentation';
import { ReferralPicker } from './ReferralPicker';

type Schema = components['schemas'];
export function useSalesChoices() {
  const { api } = useWorkspace();
  return useQuery({
    queryKey: ['sales', 'choices'],
    staleTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/choices', { signal })),
  });
}
export function localDate() {
  const d = new Date();
  return [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-');
}
type Props = {
  lead?: Lead;
  compact?: boolean;
  close: () => void;
  reviewList?: (name: string) => Promise<void>;
  onSaved?: (message: string) => void;
  onSigningChange?: (signing: boolean) => void;
  onEdit?: () => void;
};

export function CustomerEditor({ lead, compact, close, reviewList, onSaved, onSigningChange, onEdit }: Props) {
  const { api, session } = useWorkspace();
  const navigate = useNavigate();
  const cache = useQueryClient();
  const choices = useSalesChoices();
  const [mode, setMode] = useState('sales');
  const [offer, setOffer] = useState<Schema['ReferralOffer'] | null>(null);
  const [status, setStatus] = useState<LeadStatus>(lead?.followStatus ?? lead?.status ?? '待接待');
  const signed = !!lead?.signed;
  function chooseStatus(next: LeadStatus) {
    setStatus(next);
    onSigningChange?.(!signed && next === '已签单');
  }
  const [owner, setOwner] = useState(lead?.responsibleId || session.userId);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [uncertain, setUncertain] = useState('');
  const lock = useRef(false);
  const sign = !signed && status === '已签单';
  const blocked = busy || !!uncertain || session.systemPreview || !!session.previewAdminBindingId;
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (blocked || lock.current) return;
    if (sign && owner !== session.userId) {
      setError('请先选择其他跟进阶段并保存移交，再由新负责人确认签单。');
      return;
    }
    const data = new FormData(e.currentTarget);
    const text = (k: string) => String(data.get(k) ?? '').trim();
    if (mode === 'blogger' && (!offer || !text('matchReason'))) {
      setError('请选择博主转介记录并填写确认依据。');
      return;
    }
    const profile: Schema['LeadInput'] = {
      customerName: text('customerName'),
      nickname: text('nickname') || undefined,
      phone: text('phone') || undefined,
      date: text('date'),
      source: text('source'),
      project: text('project'),
      schoolMajor: text('schoolMajor'),
      currency: lead?.currency || text('currency') || 'CNY',
      quotedAmount: text('quotedAmount').replaceAll(',', '') || undefined,
      responsibleId: owner,
      note: text('note') || undefined,
      teacherId: lead?.teacherId || text('teacherId') || undefined,
      initialStatus: lead || status === '已签单' ? undefined : status,
      ...(mode === 'blogger' && offer ? { referralId: offer.id, matchReason: text('matchReason') } : {}),
    };
    if (!profile.customerName || !profile.source || !profile.project) {
      setError('请填写客户姓名、来源和项目。');
      return;
    }
    lock.current = true;
    setBusy(true);
    setError('');
    try {
      const saved = lead
        ? dataOrThrow(
            await api.PUT('/sales/leads/{id}', {
              params: { path: { id: lead.id } },
              body: { expectedVersion: lead.version, profile, followStatus: sign ? undefined : status },
            }),
          )
        : dataOrThrow(await api.POST('/sales/leads', { body: profile }));
      const transferred = saved.salesId !== session.userId && saved.responsibleId !== session.userId;
      await cache.cancelQueries({ queryKey: salesKeys.detail(saved.id) });
      if (!transferred) cache.setQueryData(salesKeys.detail(saved.id), saved);
      await Promise.all(
        [salesKeys.lists, salesKeys.offers, salesKeys.history(saved.id), ['portal']].map((queryKey) => cache.invalidateQueries({ queryKey })),
      );
      if (transferred) {
        close();
        cache.removeQueries({ queryKey: salesKeys.detail(saved.id) });
      } else if (sign) await navigate({ href: '/sales/contracts/' + saved.id + '#sign' });
      else if (compact) onSaved?.('客户信息已保存');
      else close();
    } catch (cause) {
      if (!(cause instanceof ApiFailure) || cause.status >= 500 || cause.status === 408) {
        setUncertain(profile.customerName);
        setError('未能确认保存结果，请先核对客户列表，不要重复提交。');
        void cache.invalidateQueries({ queryKey: salesKeys.lists });
      } else {
        setError(cause.status === 409 ? '资料、负责人或转介已变更，请重新打开核对后再保存。' : explain(cause));
      }
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }
  const ownerField = lead?.businessDepartment ? (
    <label className="sales-field">
      <span>原签约销售</span>
      <input readOnly value={lead.responsibleName || session.displayName} />
    </label>
  ) : (
    <label className="sales-field">
      <span>销售负责人</span>
      <select required name="responsibleId" value={owner} onChange={(e) => setOwner(e.target.value)}>
        {!choices.data?.sales.some((s) => s.id === owner) && <option value={owner}>{lead?.responsibleName || session.displayName}</option>}
        {choices.data?.sales.map((s) => (
          <option key={s.id} value={s.id}>
            {s.name}
            {s.id === session.userId ? '（本人）' : ''}
          </option>
        ))}
      </select>
    </label>
  );
  const form = (
    <form autoComplete="off" onChange={onEdit} onSubmit={save} id="customer-editor">
      {!compact && (
        <header>
          <h2>{lead?.customerName || '新客户'} · 客户资料</h2>
          <small>客户编号　{lead?.customerNumber || '保存后生成'}</small>
        </header>
      )}
      {compact && lead && (
        <div className="customer-tags">
          <LeadBadge status={status} />
          {lead.schoolMajor && <span>{lead.schoolMajor}</span>}
          {lead.signed && <small>已签单 · 调整跟进阶段保留原合同和收款记录</small>}
        </div>
      )}
      {(session.systemPreview || session.previewAdminBindingId) && <p className="sales-note">当前为只读预览，请使用销售岗位登录后编辑客户。</p>}
      <fieldset disabled={blocked} className="sales-fields">
        <label className="sales-field">
          <span>客户姓名</span>
          <input name="customerName" required defaultValue={lead?.customerName} maxLength={128} />
        </label>
        {compact && (
          <label className="sales-field">
            <span>客户编号</span>
            <input readOnly value={lead?.customerNumber ?? lead?.id} />
          </label>
        )}
        <label className="sales-field">
          <span>微信名 / 网名</span>
          <input name="nickname" defaultValue={lead?.nickname} maxLength={128} />
        </label>
        <label className="sales-field">
          <span>手机号</span>
          <input type="tel" name="phone" defaultValue={lead?.phone} placeholder="选填" maxLength={32} />
        </label>
        {compact && ownerField}
        <label className="sales-field">
          <span>来源</span>
          <input name="source" required maxLength={128} defaultValue={lead?.source} />
        </label>
        {!compact && ownerField}
        <label className="sales-field">
          <span>登记日期</span>
          <input name="date" type="date" required defaultValue={lead?.date ?? localDate()} />
        </label>
        <label className="sales-field">
          <span>项目</span>
          <input name="project" required maxLength={128} defaultValue={lead?.project} />
        </label>
        <label className="sales-field">
          <span>院校专业</span>
          <input name="schoolMajor" defaultValue={lead?.schoolMajor} maxLength={128} />
        </label>
        <label className="sales-field">
          <span>意向金额（{lead?.currency && lead.currency !== 'CNY' ? lead.currency : '元'}）</span>
          <input name="quotedAmount" inputMode="decimal" defaultValue={lead?.quotedAmount} placeholder="选填，最多四位小数" maxLength={30} />
        </label>
        <label className={compact ? 'sales-field' : 'sales-field sales-wide'}>
          <span>跟进阶段</span>
          <select name="followStatus" aria-label="跟进阶段" required value={status} onChange={(e) => chooseStatus(e.target.value as LeadStatus)}>
            {leadStatuses.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
        </label>
        <label className="sales-field sales-wide">
          <span>跟进备注</span>
          <textarea rows={3} name="note" defaultValue={lead?.note} maxLength={2048} />
        </label>
        {!lead && (
          <details className="sales-wide">
            <summary>创建方式、博主转介与其他选项</summary>
            <div className="sales-fields">
              <label className="sales-field">
                <span>创建方式</span>
                <select
                  value={mode}
                  onChange={(e) => {
                    setMode(e.target.value);
                    setOffer(null);
                  }}
                >
                  <option value="sales">销售自建</option>
                  <option value="blogger">认领博主获客</option>
                </select>
              </label>
              <label className="sales-field">
                <span>币种</span>
                <input name="currency" defaultValue="CNY" pattern="[A-Z]{3}" maxLength={3} />
              </label>
              <label className="sales-field">
                <span>意向教师 ID</span>
                <input name="teacherId" placeholder="可选" maxLength={36} />
              </label>
              {mode === 'blogger' && (
                <>
                  <ReferralPicker value={offer} onChange={setOffer} disabled={blocked} />
                  <label className="sales-field sales-wide" key={offer?.id}>
                    确认依据
                    <textarea required name="matchReason" maxLength={2048} />
                  </label>
                </>
              )}
            </div>
          </details>
        )}
      </fieldset>
      {compact && sign && <p className="sales-note">保存后进入签单确认，完成签约才会更新为已签单。</p>}
      {choices.isError && (
        <p role="alert">
          负责人列表加载失败。
          <button type="button" onClick={() => void choices.refetch()}>
            重试
          </button>
        </p>
      )}
      {owner !== session.userId && !lead?.signed && <p className="sales-note">保存后将客户移交给所选销售，由新负责人继续跟进与签单。</p>}
      {error && (
        <p className="sales-inline-error" role="alert">
          {error}
        </p>
      )}
      {uncertain && (
        <button
          type="button"
          className="text-action"
          onClick={() => {
            void reviewList?.(uncertain);
            close();
          }}
        >
          核对客户列表
        </button>
      )}
      {!compact && (
        <footer className="sales-actions">
          <small>{session.systemPreview ? '只读预览，不能保存。' : '取消不保存，保存后返回客户跟进。'}</small>
          <button type="button" className="button outline" onClick={close} disabled={busy}>
            取消
          </button>
          <button type="submit" className="sales-primary" disabled={blocked}>
            {busy ? '正在保存…' : sign && owner === session.userId ? '保存并确认签单' : '保存'}
          </button>
        </footer>
      )}
    </form>
  );
  if (compact) return form;
  return (
    <div className="biz-page sales-page customer-edit-page">
      <header className="page-heading">
        <div className="page-intro">
          <h1>新建客户与改状态</h1>
          <p>完善客户资料，保存本次跟进阶段与沟通记录。</p>
        </div>
        <span className="badge" data-tone="blue">
          客户跟进 / 新建客户 · 改状态
        </span>
      </header>
      <div className="sales-create-layout">
        {form}
        <aside className="sales-stage-guide">
          <h3>完整跟进阶段</h3>
          <ol>
            {leadStatuses.map((s) => (
              <li key={s} aria-current={status === s ? 'step' : undefined}>
                <button type="button" disabled={blocked} aria-pressed={status === s} onClick={() => chooseStatus(s)}>
                  {s}
                </button>
              </li>
            ))}
          </ol>
          <p className="sales-note">
            {signed
              ? '本次只更新客户资料和跟进阶段。原合同、收款和学生档案关联保持不变。'
              : sign
                ? '请在下一步核对合同、收款和交付内容，确认签单后才会建档。'
                : '当前选择「' + status + '」。本次只保存客户资料与跟进阶段，不提交审批。'}
          </p>
        </aside>
      </div>
    </div>
  );
}
