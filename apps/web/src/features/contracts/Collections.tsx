import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow, explain } from '../../lib/api';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { DownloadFile } from '../../ui/Business';
import { money, units } from '../sales/Presentation';
import { salesKeys, type Lead } from '../sales/model';
import { Progress } from './Commissions';
import { contractRead, type Schema } from './data';

export type Collection = Schema['SalesCollection'];
export const amountPattern = /^(0|[1-9]\d{0,17})(\.\d{1,4})?$/;
export function decimal(value: bigint) {
  return (
    String(value / 10000n) +
    (value % 10000n
      ? '.' +
        String(value % 10000n)
          .padStart(4, '0')
          .replace(/0+$/, '')
      : '')
  );
}
export function totals(total: string, data: Collection) {
  const amount = amountPattern.test(total) ? units(total) : 0n;
  let paid = 0n,
    scheduled = 0n;
  for (const row of data.installments) {
    if (!amountPattern.test(row.amount)) continue;
    scheduled += units(row.amount);
    if (row.received) paid += units(row.amount);
  }
  return { amount, paid, remaining: amount > paid ? amount - paid : 0n, scheduled };
}

export function Preview({ id }: { id: string }) {
  const { api, session } = useWorkspace();
  const [url, setUrl] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      request.current?.abort();
      if (url) URL.revokeObjectURL(url);
    },
    [url, id],
  );
  async function open() {
    if (url) {
      setUrl('');
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError('');
    try {
      const res = await api.GET('/files/{id}/access', {
        params: { path: { id } },
        parseAs: 'blob',
        signal: controller.signal,
        cache: 'no-store',
      });
      if (!res.data || !['image/jpeg', 'image/png', 'application/pdf'].includes(res.data.type)) throw Error();
      controller.signal.throwIfAborted();
      setUrl(URL.createObjectURL(res.data));
    } catch {
      if (!controller.signal.aborted) setError('无法预览，请核对文件权限。');
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <button type="button" className="text-action" disabled={session.systemPreview || busy} onClick={open}>
        {url ? '收起预览' : '预览'}
      </button>
      {url && <iframe className="collection-preview" title="凭证预览" src={url} />}
      {error && <small role="alert">{error}</small>}
    </>
  );
}

export function Payments({
  value,
  change,
  total,
  currency,
  compact = false,
}: {
  value: Collection;
  change: (next: Collection) => void;
  total: string;
  currency: string;
  compact?: boolean;
}) {
  const { amount, paid, remaining, scheduled } = totals(total, value);
  const rows = value.installments;
  function edit(i: number, patch: Partial<Collection['installments'][number]>) {
    change({ ...value, installments: rows.map((row, j) => (i === j ? { ...row, ...patch } : row)) });
  }
  const accounts = (
    <div className="sign-grid">
      <label>
        收款账户类型
        <select
          value={value.accountType}
          onChange={(e) => change({ ...value, accountType: e.target.value as Collection['accountType'], privateNote: undefined })}
        >
          <option value="公户">公户</option>
          <option value="私户">私户</option>
        </select>
      </label>
      <label>
        收款公司
        <input
          required
          maxLength={128}
          placeholder="填写款项去处公司"
          value={value.company}
          onChange={(e) => change({ ...value, company: e.target.value })}
        />
      </label>
      {(compact || value.accountType === '私户') && (
        <label className="sales-wide">
          私户补充
          <input
            maxLength={2048}
            required
            disabled={value.accountType === '公户'}
            placeholder={value.accountType === '公户' ? '无 · 全部款项进入公司公户' : '填写实际收款人及款项去处'}
            value={value.privateNote ?? ''}
            onChange={(e) => change({ ...value, privateNote: e.target.value })}
          />
        </label>
      )}
    </div>
  );
  return (
    <>
      {compact && accounts}
      <div className="payment-schedule">
        <div className="payment-columns">
          <span>收款时间 / 待收日期</span>
          <span>金额（{currency === 'CNY' ? '元' : currency}）</span>
          <span>状态</span>
        </div>
        {rows.map((row, i) => (
          <div className="payment-columns" key={i}>
            <input
              aria-label={`第${i + 1}笔收款时间`}
              type="datetime-local"
              required
              value={row.time}
              onChange={(e) => edit(i, { time: e.target.value })}
            />
            <input
              aria-label={`第${i + 1}笔金额`}
              inputMode="decimal"
              required
              pattern={amountPattern.source}
              placeholder="0.00"
              value={row.amount}
              onChange={(e) => edit(i, { amount: e.target.value.replaceAll(',', '') })}
            />
            <button
              className="payment-state"
              type="button"
              aria-label={`第${i + 1}笔${row.received ? '更改待收' : '更改已收'}`}
              data-paid={row.received}
              onClick={() => edit(i, { received: !row.received })}
            >
              {row.received ? '已收' : '待收款'} ⇄
            </button>
            <button
              type="button"
              disabled={rows.length === 1}
              aria-label={`移除第${i + 1}笔`}
              onClick={() => change({ ...value, installments: rows.filter((_, j) => i !== j) })}
            >
              ×
            </button>
          </div>
        ))}
        <button
          type="button"
          className="text-action"
          disabled={rows.length >= 100}
          onClick={() =>
            change({
              ...value,
              installments: [...rows, { time: '', amount: amount > scheduled ? decimal(amount - scheduled) : '', received: false }],
            })
          }
        >
          ＋ 添加收款 / 待收款
        </button>
      </div>
      <div className="collection-summary">
        未收 {money(remaining, currency)}　·　合同总额 {money(amount, currency)}　·　已收 {money(paid, currency)}
      </div>
      {scheduled !== amount && <small className="sales-note">各笔合计 {money(scheduled, currency)}，需与合同总额一致。</small>}
      {!compact && accounts}
    </>
  );
}

export function CollectionProgress({ lead }: { lead: Lead }) {
  const { paid, amount } = totals(lead.contractAmount!, lead.collection!);
  return (
    <section className="sales-contracts collection-progress">
      <h3>合同收款</h3>
      <Progress paid={decimal(paid)} total={decimal(amount)} label="合同收款进度" />
      <div className="contract-paging">
        <span>已收 {money(paid, lead.currency)}</span>
        <span>总额 {money(amount, lead.currency)}</span>
      </div>
    </section>
  );
}

export function CollectionEditor({ lead }: { lead: Lead }) {
  const { api, session } = useWorkspace();
  const cache = useQueryClient();
  const balance = useQuery({ ...contractRead(api, lead.studentId ?? ''), enabled: !!lead.studentId && lead.salesId === session.userId });
  const actual = balance.data?.contracts.find((v) => v.id === lead.contractId);
  const [value, change] = useState<Collection>(
    lead.collection ?? {
      evidenceId: '',
      accountType: '公户',
      company: '',
      installments: [{ time: '', amount: lead.contractAmount ?? '', received: false }],
    },
  );
  const [replacement, setReplacement] = useState<Schema['FileView'] | null>(null);
  const [uploading, setUploading] = useState(false);
  const [version, setVersion] = useState(lead.version);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const { paid, remaining, amount, scheduled } = totals(lead.contractAmount!, value);
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (session.systemPreview || busy) return;
    const evidenceId = replacement?.id || lead.collection?.evidenceId;
    if (!evidenceId || uploading) {
      setError('请先完成收款凭证上传。');
      return;
    }
    if (amount !== scheduled) {
      setError('已收和待收之和必须等于合同总额。');
      return;
    }
    const submit = (e.nativeEvent as SubmitEvent).submitter?.getAttribute('value') === 'submit';
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const saved = dataOrThrow(
        await api.PUT('/sales/leads/{id}/collection', {
          params: { path: { id: lead.id } },
          body: { expectedVersion: version, collection: { ...value, evidenceId }, submit },
        }),
      );
      setVersion(saved.version);
      cache.setQueryData(salesKeys.detail(lead.id), saved);
      await Promise.all([salesKeys.lists, ['portal']].map((queryKey) => cache.invalidateQueries({ queryKey })));
      setNotice(submit ? '已提交财务审核' : '收款信息已保存，暂未提交审核');
    } catch (cause) {
      setError(explain(cause));
    } finally {
      setBusy(false);
    }
  }
  return (
    <form id="collection-editor" className="sales-contracts" onSubmit={save}>
      <div className="collection-metrics">
        {(
          [
            ['合同总额', amount],
            ['已收金额', paid],
            ['未收金额', remaining],
          ] as const
        ).map(([k, v]) => (
          <div key={k}>
            {k}
            <strong>{money(v, lead.currency)}</strong>
          </div>
        ))}
      </div>
      <div className="panel-heading">
        <h2>合同与收款凭证</h2>
        <small>{lead.submittedAt ? '已提交财务 · ' + lead.submittedAt.slice(0, 10) : '草稿'}</small>
      </div>
      {[
        { id: lead.originalFileId, name: lead.originalName, type: '合同原件' },
        { id: replacement?.id || lead.collection?.evidenceId, name: replacement?.filename || lead.evidenceName, type: '收款凭证' },
      ].map(
        (f) =>
          f.id && (
            <div key={f.id} className="evidence-row">
              <b>{f.name?.split('.').at(-1)?.toUpperCase()}</b>
              <div>
                <DownloadFile id={f.id}>{f.name || f.type}</DownloadFile>
                <small>
                  {f.type} · {lead.signedOn}
                </small>
              </div>
              <Preview id={f.id} />
            </div>
          ),
      )}
      <details className="replace-evidence" open={!lead.collection || undefined}>
        <summary>{lead.collection ? '更换收款凭证' : '补录收款凭证'}</summary>
        <PrivateUpload
          purpose="sales_receipt"
          label="上传收款凭证"
          resourceId={lead.id}
          onReady={setReplacement}
          onPendingChange={setUploading}
          disabled={busy || session.systemPreview}
        />
      </details>
      <fieldset disabled={busy || session.systemPreview}>
        <Payments
          compact
          value={value}
          change={(next) => {
            change(next);
            setNotice('');
          }}
          total={lead.contractAmount!}
          currency={lead.currency}
        />
      </fieldset>
      {actual && (
        <p className="sales-note">
          财务已入账 {money(actual.received, lead.currency)} · 未收 {money(actual.outstanding, lead.currency)}
        </p>
      )}
      <p className="sales-note">销售填报的收款由财务核对后登记入账。保存草稿会撤回当前提交。</p>
      {notice && <p role="status">{notice}</p>}
      {error && <p role="alert">{error}</p>}
    </form>
  );
}
