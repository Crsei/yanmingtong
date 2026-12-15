import { useCallback, useRef, useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { Pager, Panel, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { PrivateUpload } from '../../ui/PrivateUpload';
import type { Schema } from './data';

type Attempt = { key: string; body: Schema['SignInput']; fingerprint: string };
export function Signing({ lead, blocked, lockPlanner, reload, onSigned }: {
  lead: Schema['Lead']; blocked: boolean; lockPlanner: (locked: boolean) => void; reload: () => Promise<void>; onSigned: (receipt: Schema['SignResult']) => void;
}) {
  const { api } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const candidates = useQuery({ queryKey: ['portal', 'sign-candidates', lead.id, cursor], staleTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads/{id}/candidates', { params: { path: { id: lead.id }, query: { cursor, limit: 20 } }, signal })),
  });
  const [choice, choose] = useState('');
  const [reason, setReason] = useState('');
  const [baseVersion,setBaseVersion] = useState<number>();
  const [file, setFile] = useState<Schema['FileView'] | null>(null);
  const onFile = useCallback((next: Schema['FileView'] | null) => {
    setFile(next); if (next) setBaseVersion(v => v ?? lead.version);
  }, [lead.version]);
  const [amount, setAmount] = useState('');
  const [date, setDate] = useState('');
  const [busy, setBusy] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [review, setReview] = useState(false);
  const [error, setError] = useState('');
  const attempt = useRef<Attempt | null>(null);
  const active = useRef(false);
  const changed = baseVersion !== undefined && baseVersion !== lead.version && !uncertain;
  const frozen = busy || uncertain || review || changed || blocked;

  async function submit(e?: FormEvent) {
    e?.preventDefault();
    if (active.current || blocked || review || changed) return;
    let current = attempt.current;
    if (!uncertain) {
      if (!candidates.isSuccess || !choice || !file || !reason.trim() || !amount || !date) return;
      if (!/^[0-9]{1,18}(\.[0-9]{1,4})?$/.test(amount) || !/[1-9]/.test(amount)) { setError('实签金额必须为正数，最多 18 位整数、4 位小数。'); return; }
      if (choice !== 'new' && !candidates.data.items.some(row => row.studentId === choice)) { setError('请重新核对本页候选学生。'); return; }
      const body: Schema['SignInput'] = { expectedVersion: baseVersion ?? lead.version, originalFileId: file.id, amount, currency: lead.currency, signedOn: date,
        matchReason: reason.trim(), ...(choice === 'new' ? { studentChoice: 'new' } : { studentChoice: 'existing', studentId: choice }) };
      const fingerprint = JSON.stringify(body);
      if (!current || current.fingerprint !== fingerprint) current = { key: crypto.randomUUID(), body, fingerprint };
      attempt.current = current;
    }
    if (!current) return;
    active.current = true; setBusy(true); lockPlanner(true); setError('');
    let keepLocked = false;
    try {
      const receipt = dataOrThrow(await api.POST('/sales/leads/{id}/sign', {
        params: { path: { id: lead.id }, header: { 'Idempotency-Key': current.key } }, body: current.body,
      }));
      keepLocked = true; setUncertain(false); onSigned(receipt);
    } catch (err) {
      setError(explain(err));
      if (!(err instanceof ApiFailure) || err.status >= 500) {
        keepLocked = true; setUncertain(true);
      } else {
        setUncertain(false);
        if (['version_conflict', 'already_signed', 'idempotency_conflict'].includes(err.problem.code)) {
          setReview(true); keepLocked = true; await reload();
        } else if ([401, 403, 404].includes(err.status)) { await reload(); await candidates.refetch(); }
      }
    } finally { active.current = false; setBusy(false); lockPlanner(keepLocked); }
  }
  return <Panel title="签署合同">
    <Notice>请核对合同原件、实签金额和签署日期。签约后销售不能改写。</Notice>
    <PrivateUpload purpose="contract_original" resourceId={lead.id} onReady={onFile} label="合同原件" disabled={frozen}/>
    <form onSubmit={submit} onChange={()=>setBaseVersion(v => v ?? lead.version)}><fieldset className="contract-form" disabled={frozen}><legend>人工核对学生身份</legend>
      <QueryState query={candidates}>{page => <><p>客户：{lead.customerName} · 网名：{lead.nickname || '未填写'}。同名不是关联依据，请明确选择。</p>
        {page.items.map(row => <label className="biz-card" key={row.studentId}><input type="radio" name="sign-student" value={row.studentId} checked={choice === row.studentId} onChange={() => choose(row.studentId)}/>
          关联已有学生：{row.customerName}{row.nickname && `（${row.nickname}）`} · {row.studentId}</label>)}
        {!page.items.length && <p>本页没有姓名或网名匹配的候选学生。</p>}
        <Pager cursor={cursor} next={page.nextCursor} onChange={next => { choose(''); setCursor(next); }}/>
        <label className="biz-card"><input type="radio" name="sign-student" value="new" checked={choice === 'new'} onChange={() => choose('new')}/>新建独立学生档案</label>
      </>}</QueryState>
      <div className="biz-fields"><label className="biz-field contract-reason">身份核对依据<textarea required rows={2} maxLength={2048} placeholder="说明如何确认学生身份" value={reason} onChange={e => setReason(e.target.value)}/></label>
      <label className="biz-field">实签金额（{lead.currency}）<input required inputMode="decimal" placeholder="填写合同约定金额" pattern="[0-9]{1,18}(\.[0-9]{1,4})?" value={amount} onChange={e => setAmount(e.target.value)}/></label>
      <label className="biz-field">签署日期<input required type="date" value={date} onChange={e => setDate(e.target.value)}/></label></div>
      <div className="biz-actions"><button type="submit" className="biz-primary" disabled={!candidates.isSuccess || !file || !choice || !reason.trim() || !amount || !date}>确认签约</button></div>
    </fieldset></form>
    {blocked && <p role="status">请先保存或放弃规划修改，并核对最新版本。</p>}
    {error && <p role="alert" className="error-panel">{error}</p>}
    {uncertain && <div role="alert"><p>签约结果尚未确认。不会更换交易键；按原请求重试可取回已提交的签约回执。</p><button className="button outline" type="button" disabled={busy} onClick={() => void submit()}>按原请求重试</button></div>}
    {(review || changed) && <div><p>请核对重新读取的客户与规划（当前版本 {lead.version}），不要重复签约。</p>
      <button type="button" className="button outline" disabled={busy || blocked} onClick={() => { setBaseVersion(lead.version); setReview(false); setError(''); lockPlanner(false); }}>已核对最新记录</button></div>}
  </Panel>;
}
