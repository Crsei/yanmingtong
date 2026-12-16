import { useEffect, useRef, useState, type FormEvent, type InputHTMLAttributes } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { leadStatuses, salesKeys, type SalesSearch } from './model';
import { LeadBadge } from './Presentation';
import { ReferralPicker } from './ReferralPicker';

type LeadInput = components['schemas']['LeadInput'];
type Offer = components['schemas']['ReferralOffer'];
type Props = { search: SalesSearch; onCreated: (id: string) => Promise<void>; reviewList: (name: string) => Promise<void> };
const labels = {
  customerName: '客户姓名', nickname: '客户网名', date: '日期', source: '来源', project: '项目', schoolMajor: '院校专业',
  teacherId: '教学负责老师 ID', quotedAmount: '报价金额', currency: '币种', referralId: '博主获客候选', matchReason: '确认依据',
} satisfies Record<keyof LeadInput, string>;

function Field({ name, ...props }: { name: keyof LeadInput } & InputHTMLAttributes<HTMLInputElement>) {
  return <label className="sales-field"><span>{labels[name]}</span><input name={name} maxLength={128} {...props} /></label>;
}

function CreateForm({ search, onCreated, reviewList, close }: Props & { close: () => void }) {
  const { api, session } = useWorkspace();
  const cache = useQueryClient();
  const [mode, setMode] = useState<'sales' | 'blogger'>('sales');
  const [offer, setOffer] = useState<Offer | null>(null);
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const lock = useRef(false);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  const [error, setError] = useState('');
  const [uncertainName, setUncertainName] = useState('');
  const [createdId, setCreatedId] = useState('');
  const errorBox = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (error) errorBox.current?.focus(); }, [error]);
  const blocked = busy || !!uncertainName || !!createdId;
  function selectOffer(next: Offer | null) { setOffer(next); setReason(''); }
  const invalidateReads = () => Promise.all([salesKeys.lists, salesKeys.offers].map(queryKey => cache.invalidateQueries({ queryKey })));

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (session.systemPreview || lock.current || blocked) return;
    const data = new FormData(event.currentTarget);
    const text = (name: keyof LeadInput) => String(data.get(name) ?? '').trim();
    for (const name of ['customerName', 'date', 'source', 'project', 'schoolMajor', 'currency'] as const) {
      if (!text(name)) { setError(`请填写${labels[name]}，不能只包含空格。`); return; }
    }
    if (mode === 'blogger' && (!offer || !reason.trim())) {
      setError('认领前请先选择一条候选记录，并填写确认依据。'); return;
    }
    const body: LeadInput = {
      customerName: text('customerName'), nickname: text('nickname') || undefined, date: text('date'),
      source: text('source'), project: text('project'), schoolMajor: text('schoolMajor'), teacherId: text('teacherId') || undefined,
      quotedAmount: text('quotedAmount') || undefined, currency: text('currency'),
      ...(mode === 'blogger' && offer ? { referralId: offer.id, matchReason: reason.trim() } : {}),
    };
    lock.current = true; setBusy(true); setError('');
    try {
      await Promise.all([salesKeys.lists, salesKeys.offers].map(queryKey => cache.cancelQueries({ queryKey })));
      if (!mounted.current) return;
      // Creation is not idempotent: send once; a lost response must not replay this command.
      const lead = dataOrThrow(await api.POST('/sales/leads', { body }));
      if (mounted.current) setCreatedId(lead.id);
      await Promise.all([salesKeys.lists, salesKeys.offers].map(queryKey => cache.cancelQueries({ queryKey })));
      if (mounted.current) cache.setQueryData(salesKeys.detail(lead.id), lead);
      await invalidateReads();
      if (mounted.current) {
        try { await onCreated(lead.id); }
        catch { setError('客户已保存，但未能打开详情。请使用下方链接查看。'); }
      }
    } catch (cause) {
      if (!mounted.current) return;
      if (!(cause instanceof ApiFailure) || cause.status >= 500 || cause.status === 408) {
        setUncertainName(body.customerName);
        setError('未能确认保存结果。请先按客户姓名核对列表，如果已经创建，不要再次提交。');
        await invalidateReads();
      } else if (cause.status === 409 || (cause.status === 404 && mode === 'blogger')) {
        selectOffer(null);
        setError(`${explain(cause)}。请重新查询并选择可认领候选，核对老师 ID 后再保存。`);
        await cache.invalidateQueries({ queryKey: salesKeys.offers });
      } else if (cause.status === 422) {
        const fields = Object.entries(cause.problem.fields ?? {}).map(([key, message]) => `${Object.hasOwn(labels, key) ? labels[key as keyof LeadInput] : '表单字段'}：${message}`);
        setError(`${explain(cause)}。${fields.join('；')} 请修正表单后再保存。`);
      } else {
        setError(cause.status === 404 ? `${explain(cause)}。请核对教学负责老师 ID，未指定老师可留空。` : explain(cause));
      }
    } finally { lock.current = false; if (mounted.current) setBusy(false); }
  }
  async function review() {
    if (lock.current) return;
    lock.current = true; setBusy(true);
    try {
      await invalidateReads();
      if (!mounted.current) return;
      await reviewList(uncertainName);
      if (mounted.current) close();
    } catch { if (mounted.current) setError('暂时无法打开列表核对结果。请稍后再查询，不要重复提交。'); }
    finally { lock.current = false; if (mounted.current) setBusy(false); }
  }
  return <Dialog.Portal container={document.getElementById('workspace-overlays')}>
    <Dialog.Overlay className="sales-overlay" />
    <Dialog.Content className="sales-dialog" onEscapeKeyDown={e => { if (lock.current) e.preventDefault(); }}
    onInteractOutside={e => { if (lock.current) e.preventDefault(); }}>
    <div className="sales-dialog-title"><Dialog.Title>新增客户</Dialog.Title>
      <Dialog.Close asChild><button className="sales-close" type="button" disabled={busy} aria-label="关闭新增客户">×</button></Dialog.Close></div>
    <Dialog.Description>{session.systemPreview ? '只读预览，可查看登记表单，不能保存客户。' : '先登记客户资料，保存后可在客户详情中更新跟进阶段。'}</Dialog.Description>
    <div className="sales-create-layout">
    <form autoComplete="off" onSubmit={submit}>
      <fieldset disabled={blocked} className="sales-fields">
        <legend>客户资料</legend>
        <Field name="customerName" placeholder="填写客户姓名" required />
        <Field name="nickname" placeholder="可选" />
        <Field name="date" type="date" min="0001-01-01" max="9999-12-31" required />
        <label className="sales-field"><span>创建方式</span><select value={mode} onChange={e => {
          setMode(e.target.value === 'blogger' ? 'blogger' : 'sales'); selectOffer(null); setError('');
        }}><option value="sales">销售自建</option><option value="blogger">认领博主获客</option></select></label>
        <div className="sales-field"><span>接待销售</span><div className="sales-locked">{session.displayName}（当前本人）</div></div>
        <Field name="source" placeholder="填写实际获客渠道" required />
        <Field name="project" placeholder="填写咨询项目" required /><Field name="schoolMajor" placeholder="填写院校及专业" required />
        <Field name="teacherId" placeholder="可选，填写当前部门老师的 ID" pattern="(?!00000000-0000-0000-0000-000000000000)[0-9A-Fa-f]{8}(?:-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}" title="请填写有效的老师 UUID，未指定可留空。" />
        <Field name="quotedAmount" inputMode="decimal" placeholder="可选，最多四位小数" pattern={'(0|[1-9][0-9]{0,17})(\\.[0-9]{1,4})?'} title="请输入非负金额，整数最多十八位且不带多余前导零，小数最多四位。" />
        <Field name="currency" defaultValue="CNY" required pattern="[A-Z]{3}" maxLength={3} title="请输入三个大写英文字母，例如 CNY。" />
        <div className="sales-field"><span>初始跟进状态</span><div><LeadBadge status="待接待"/></div></div>
        <p className="sales-note sales-wide">报价不等于合同金额；未提供报价请留空，零元请填写 0。</p>
        {mode === 'blogger' && <><ReferralPicker value={offer} onChange={selectOffer} disabled={blocked} />
          <label className="sales-field sales-wide"><span>确认依据</span><textarea name="matchReason" required maxLength={2048} rows={2}
            value={reason} onChange={e => setReason(e.target.value)} placeholder="说明如何确认所选记录属于该客户" /></label></>}
      </fieldset>
      {error && <p tabIndex={-1} ref={errorBox} className="sales-inline-error" role="alert">{error}</p>}
      <div className="sales-actions">
        <Dialog.Close asChild><button type="button" disabled={busy} className="button outline">取消</button></Dialog.Close>
        {createdId ? <Link className="button sales-primary" to="/sales/leads/$leadId" params={{ leadId: createdId }} search={search}>打开已保存客户</Link>
          : uncertainName ? <button type="button" className="button sales-primary" disabled={busy} onClick={review}>按姓名核对列表</button>
          : <button type="submit" className="button sales-primary" disabled={session.systemPreview || busy}>{busy ? '正在保存…' : '保存客户'}</button>}
      </div>
    </form>
    <aside className="sales-stage-guide"><h3>完整跟进阶段</h3>
      <ol>{leadStatuses.map(status => <li key={status} aria-current={status === '待接待' ? 'step' : undefined}>{status}</li>)}</ol>
      <p className="sales-note">新客户从待接待开始。签单需核对学生身份和合同，不能直接修改为已签单。</p>
    </aside>
    </div>
    </Dialog.Content>
  </Dialog.Portal>;
}

export function CreateSalesLead(props: Props) {
  const [open, setOpen] = useState(false);
  return <Dialog.Root open={open} onOpenChange={setOpen}>
    <Dialog.Trigger asChild><button type="button" aria-label="新增客户" className="button sales-primary"><span aria-hidden="true">＋</span>新建客户</button></Dialog.Trigger>
    {open && <CreateForm {...props} close={() => setOpen(false)} />}
  </Dialog.Root>;
}
