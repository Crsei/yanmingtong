import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useLocation, useNavigate } from '@tanstack/react-router';
import * as Dialog from '@radix-ui/react-dialog';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Failure, Loading } from '../../ui/Feedback';
import { PageLink } from '../../ui/Business';
import { workspaceAvailable } from '../portal/availability';
import { salesKeys, useSalesTerms, type SalesSearch } from './model';
import { CustomerBackdrop } from './SalesLeads';
import { CustomerEditor } from './CreateSalesLead';
import { LeadBadge } from './Presentation';
import { candidateRead, followRead, inaccessible, leadRead } from './detailReads';
import { CandidateRecords, DetailPager, FollowRecords, ImportedContractFacts } from './DetailRecords';
import { LeadCommandForm, type DetailDraft, type Review } from './LeadCommandForm';
import styles from './SalesLeadDetail.module.css';

const LeadPanels = lazy(() => import('../contracts/LeadPanels'));

function tooLong(value: string) {
  // The API limits Unicode code points, not UTF-16 code units.
  if (value.length <= 2048) return false;
  let count = 0;
  for (const _ of value) if (++count > 2048) return true;
  return false;
}

export function SalesLeadDetail({ id, search }: { id: string; search: SalesSearch }) {
  const [attempt, setAttempt] = useState(0);
  return <OwnedLead key={`${id}:${attempt}`} id={id} search={search} reopen={() => setAttempt(value => value + 1)}/>;
}

function OwnedLead({ id, search, reopen }: { id: string; search: SalesSearch; reopen: () => void }) {
  const { api, session } = useWorkspace();
  const fullWorkspace = workspaceAvailable(session);
  const navigate = useNavigate();
  const { lastLeadLink } = useSalesTerms();
  const [previous] = useState(() => lastLeadLink.current?.id === id ? lastLeadLink.current.items : null);
  const hash = useLocation({ select: location => location.hash });

  const [signing, setSigning] = useState(false);
  const [section, select] = useState<'facts' | 'contract' | 'fees' | 'plan' | 'history'>('facts');
  const body = useRef<HTMLDivElement>(null);
  const client = useQueryClient();
  const detail = useQuery(leadRead(api, id));
  // A cached detail (including a command receipt) does not authorize a new visit.
  const lead = detail.isFetchedAfterMount && !detail.isError ? detail.data : undefined;
  const [historyCursors, setHistoryCursors] = useState<string[]>([]);
  const [candidateCursors, setCandidateCursors] = useState<string[]>([]);
  const [showCandidates, setShowCandidates] = useState(false);
  const [denied, setDenied] = useState<ApiFailure | null>(null);
  const imported = !!lead?.businessDepartment;
  const localReads = !!lead && !imported && !denied;
  const history = useQuery({ ...followRead(api, id, historyCursors.at(-1)), enabled: localReads });
  const candidates = useQuery({ ...candidateRead(api, id, candidateCursors.at(-1)), enabled: localReads && showCandidates });
  const [draft, setDraft] = useState<DetailDraft | null>(null);
  const [review, setReview] = useState<Review | null>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const active = useRef(false);
  const alive = useRef(true);
  const followButton = useRef<HTMLButtonElement>(null);
  const referralButton = useRef<HTMLButtonElement>(null);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);

  const back = <Link className="text-action" to="/sales/leads" search={search}>返回销售获客列表</Link>;
  const accessError = denied || [detail.error, history.error, showCandidates && candidates.error].find(inaccessible);
  if (accessError) return <>{back}<Failure error={accessError} retry={reopen}/></>;
  if (detail.isError) return <>{back}<Failure error={detail.error} retry={() => { void detail.refetch(); }}/></>;
  if (!lead) return <>{back}<Loading>正在获取客户详情…</Loading></>;
  const signed = lead.signed || lead.status === '已签单';
  if (hash==='follow') return <CustomerEditor key={lead.version} lead={lead} close={()=>void navigate({to:'/sales/leads',search})}/>;
  const linkable = !signed && lead.origin === 'sales' && !lead.referralId;

  function jump(target: typeof section) {
    setSigning(false);
    setNotice('');
    select(target);
    body.current?.scrollTo({ top: 0 });
  }
  function openDraft(next: DetailDraft) {
    if (next.kind === 'follow') jump('history');
    setDraft(next); setReview(null); setError(''); setNotice(''); setHistoryCursors([]);
  }
  function closeDraft() {
    const opener = draft?.kind === 'follow' ? followButton : referralButton;
    setDraft(null); setReview(null); setError('');
    requestAnimationFrame(() => opener.current?.focus());
  }
  function relevant(kind: DetailDraft['kind']) {
    const keys = [salesKeys.detail(id), salesKeys.history(id), salesKeys.lists];
    return kind === 'referral' ? [...keys, salesKeys.offers] : keys;
  }
  function cancel(kind: DetailDraft['kind']) {
    return Promise.all(relevant(kind).map(queryKey => client.cancelQueries({ queryKey })));
  }
  function invalidate(kind: DetailDraft['kind']) {
    return Promise.all(relevant(kind).map(queryKey => client.invalidateQueries({ queryKey })));
  }

  async function checkServer(submitted: DetailDraft, message: string) {
    setReview({ message }); setError(''); setHistoryCursors([]);
    try {
      await cancel(submitted.kind);
      if (!alive.current) return;
      void client.invalidateQueries({ queryKey: salesKeys.lists });
      if (submitted.kind === 'referral') void client.invalidateQueries({ queryKey: salesKeys.offers });
      const actual = await client.fetchQuery(leadRead(api, id));
      if (!alive.current) return;
      // Read history AFTER the lead. A newer expectedVersion is safe only if its
      // committed history is visible; a concurrent older snapshot is not evidence.
      await client.cancelQueries({ queryKey: salesKeys.history(id) });
      await client.invalidateQueries({ queryKey: salesKeys.history(id), refetchType: 'none' });
      let page = await client.fetchQuery(followRead(api, id));
      let blocked: string | undefined;
      if (submitted.kind === 'follow' && actual.version > submitted.expectedVersion) {
        const writtenVersion = submitted.expectedVersion + 1;
        for (;;) {
          const row = page.items.find(item => item.version === writtenVersion);
          if (row?.actorId === session.userId && row.status === submitted.status && row.note === submitted.note.trim()) {
            blocked = '服务端已有与本次提交一致的跟进记录，无需重复保存。';
          }
          if (row || !page.nextCursor || !page.items.length || page.items[page.items.length - 1]!.version <= writtenVersion || !alive.current) break;
          page = await client.fetchQuery(followRead(api, id, page.nextCursor));
        }
      }
      if (actual.signed || actual.status === '已签单') blocked = '客户已签单，不能再修改。草稿仅供核对。';
      if (submitted.kind === 'referral' && actual.referralId) {
        blocked = submitted.offer?.id === actual.referralId ? '服务端已关联所选转介，无需再次保存。' : '此客户已关联其他转介，不能覆盖。';
      }
      if (alive.current) setReview({ message, checked: { version: actual.version, status: actual.status }, blocked });
    } catch (cause) {
      if (inaccessible(cause)) setDenied(cause);
      else setReview({ message, failure: `尚未完成核对，不能重新提交。${explain(cause)}` });
    }
  }

  async function withLock(work: () => Promise<void>) {
    if (active.current) return;
    active.current = true; setBusy(true);
    try { await work(); } finally { active.current = false; if (alive.current) setBusy(false); }
  }

  async function save() {
    if (session.systemPreview || !draft || active.current || review || signed || (draft.kind === 'referral' && !linkable)) return;
    const submitted = draft;
    const raw = submitted.kind === 'follow' ? submitted.note : submitted.reason;
    const value = raw.trim();
    if (!value || tooLong(raw)) {
      setError(`${submitted.kind === 'follow' ? '跟进内容' : '确认依据'}不能为空，也不能超过 2048 字。`); return;
    }
    if (submitted.kind === 'referral' && !submitted.offer) { setError('请明确选择一条博主转介记录。'); return; }
    await withLock(async () => {
      setError(''); setNotice('');
      await cancel(submitted.kind);
      if (!alive.current) return;
      try {
        const params = { path: { id } };
        const expectedVersion = submitted.expectedVersion;
        const receipt = submitted.kind === 'follow'
          ? dataOrThrow(await api.POST('/sales/leads/{id}/follow-ups', { params, body: { expectedVersion, status: submitted.status, note: value } }))
          : dataOrThrow(await api.PUT('/sales/leads/{id}/referral', { params, body: { expectedVersion, referralId: submitted.offer!.id, matchReason: value } }));
        await cancel(submitted.kind);
        client.setQueryData(salesKeys.detail(id), receipt);
        if (alive.current) {
          closeDraft(); setHistoryCursors([]);
          setNotice(`${submitted.kind === 'follow' ? '跟进已保存' : '转介已关联'} · 服务器版本 ${receipt.version}。`);
        }
        await invalidate(submitted.kind);
      } catch (cause) {
        if (!alive.current) { await invalidate(submitted.kind); return; }
        if (inaccessible(cause)) { setDenied(cause); return; }
        if (cause instanceof ApiFailure && cause.status === 409) {
          await checkServer(submitted, `版本冲突或记录已变更：${explain(cause)}`);
          if (submitted.kind === 'referral' && cause.problem.code === 'referral_claimed') setDraft({ ...submitted, offer: null });
        } else if (!(cause instanceof ApiFailure) || cause.status >= 500 || cause.status === 408) {
          await checkServer(submitted, '提交结果未确认。请先核对服务端记录，系统不会自动重发。');
        } else setError(explain(cause));
      }
    });
  }

  const form = draft && <LeadCommandForm draft={draft} busy={busy} error={error} review={review} locked={session.systemPreview || signed || (draft.kind === 'referral' && !linkable)}
    onChange={next => { setDraft(next); setError(''); }} onSubmit={() => { void save(); }} onClose={closeDraft}
    onCheck={() => { if (review) void withLock(() => checkServer(draft, review.message)); }}
    onAccept={() => {
      if (!review?.checked || review.blocked || active.current) return;
      setDraft({ ...draft, expectedVersion: review.checked.version }); setReview(null); setError('');
    }}/>;

  const newFollow = !signed && !draft && <button ref={followButton} type="button" className="sales-primary" onClick={() => {
    if (lead.status !== '已签单') openDraft({ kind: 'follow', expectedVersion: lead.version, status: lead.status, note: '' });
  }}><span aria-hidden="true">＋</span>新增跟进</button>;
  return <>
    {previous && <CustomerBackdrop items={previous} search={search}/>}
    <Dialog.Root open onOpenChange={open => { if (!open && !active.current) void navigate({ to: '/sales/leads', search }); }}>
    <Dialog.Portal container={document.getElementById('workspace-overlays')}>
      <Dialog.Overlay className="sales-overlay"/>
      <Dialog.Content className={`sales-page ${styles.drawer}`} aria-describedby={undefined}
        onCloseAutoFocus={e => e.preventDefault()} onInteractOutside={e => { if (busy || draft) e.preventDefault(); }}
        onEscapeKeyDown={e => { if (busy || draft) e.preventDefault(); if (!busy && draft) closeDraft(); }}>
        <header className={styles.top}>
          <div className="sales-dialog-title">
            <Dialog.Title asChild><h1><span>{lead.customerName}</span> · 客户详情</h1></Dialog.Title>
            {signed && !imported ? <span className="badge" data-tone="blue">✓ 已同步教务 · {lead.customerNumber}</span> : <LeadBadge status={lead.status}/>}
            <Dialog.Close asChild><button type="button" disabled={busy} className="sales-close" aria-label="关闭客户详情">×</button></Dialog.Close>
          </div>
          {!imported && <nav aria-label="客户详情分组" className="biz-tabs">
            <button type="button" disabled={!!draft} aria-pressed={section === 'facts'} onClick={() => jump('facts')}>基本信息</button>
            {fullWorkspace && signed && <button type="button" disabled={!!draft} aria-pressed={section === 'contract'} onClick={() => jump('contract')}>合同收款</button>}
            {fullWorkspace && signed && lead.studentId && lead.salesId===session.userId && <button type="button" disabled={!!draft} aria-pressed={section === 'fees'} onClick={() => jump('fees')}>支出</button>}
            {fullWorkspace && <button type="button" disabled={!!draft} aria-pressed={section === 'plan'} onClick={() => jump('plan')}>学生服务初始信息</button>}
            <button type="button" disabled={!!draft} aria-pressed={section === 'history'} onClick={() => jump('history')}>跟进记录</button>
          </nav>}
        </header>
        <div className={styles.body} ref={body}>
    {section === 'facts' && <>
    <CustomerEditor key={lead.version} lead={lead} compact close={()=>void navigate({to:'/sales/leads',search})} onSigningChange={setSigning} onEdit={()=>setNotice('')} onSaved={setNotice}/>
    {imported && <section className="sales-panel">
      <div className="panel-heading"><h2>导入合同</h2><span className="sales-note">原签约归属和财务记录保留</span></div>
      <ImportedContractFacts lead={lead} className="sales-facts"/>
    </section>}
    {fullWorkspace && !imported && signed && lead.studentId && <Suspense fallback={<Loading/>}><LeadPanels lead={lead} section="facts"/></Suspense>}
    {lead.updatedAt && <p className="customer-modified">最近修改　　{lead.updatedBy} · {new Date(lead.updatedAt).toLocaleString('zh-CN',{hour12:false})}</p>}
    </>}
    {section==='history' && <>
    <section className="sales-panel" aria-labelledby="detail-source"><div className="panel-heading"><h2 tabIndex={-1} id="detail-source">来源与转介</h2>
      {linkable && !draft && <button ref={referralButton} className="button outline" type="button" onClick={() => openDraft({ kind: 'referral', offer: null, reason: '', expectedVersion: lead.version })}>补关联博主转介</button>}
    </div><dl className="sales-facts">
      <div><dt>获客来源</dt><dd>{lead.origin === 'blogger' ? '博主转介' : '销售自建'}</dd></div>
      <div><dt>来源渠道</dt><dd>{lead.source}</dd></div>
      <div><dt>转介记录 ID</dt><dd>{lead.referralId || '未关联'}</dd></div>
      {lead.matchReason && <div><dt>确认依据</dt><dd>{lead.matchReason}</dd></div>}
    </dl>{draft?.kind === 'referral' && form}</section>
    <section className="sales-panel" aria-labelledby="detail-students"><div className="panel-heading"><h2 id="detail-students">同名或同网名学生</h2>
      <button className="button outline" type="button" aria-expanded={showCandidates} aria-controls="detail-candidates" onClick={() => setShowCandidates(value => !value)}>{showCandidates ? '收起候选' : '查看候选'}</button>
    </div><p className="sales-note">仅显示本人负责且姓名或网名匹配的学生，供人工核对；不会自动合并或关联。</p>
      <div id="detail-candidates">{showCandidates && (candidates.isError ? <Failure error={candidates.error} retry={() => { void candidates.refetch(); }}/> : !candidates.data ? <Loading>正在查询学生候选…</Loading> : <>
        <CandidateRecords items={candidates.data.items}/><DetailPager label="学生候选" busy={candidates.isFetching} cursors={candidateCursors} setCursors={setCandidateCursors} next={candidates.data.nextCursor}/>
      </>)}</div>
    </section>
    </>}
    {fullWorkspace && section !== 'facts' && section !== 'history' &&
      <Suspense fallback={<Loading/>}><LeadPanels lead={lead} section={section}/></Suspense>}
    {section === 'history' && <section className="sales-panel" aria-labelledby="detail-history"><div className="panel-heading">
      <h2 id="detail-history">跟进记录 {history.data && <span className="badge" data-tone="blue">本页 {history.data.items.length}</span>}</h2>
      {newFollow}
    </div>
      {signed && <p className="sales-note">客户已签单，跟进记录仅供查看。</p>}
      {history.isError ? <Failure error={history.error} retry={() => { void history.refetch(); }}/> : !history.data ? <Loading>正在获取跟进记录…</Loading> : <>
        <FollowRecords records={history.data.items}/><DetailPager label="跟进记录" busy={busy || history.isFetching} cursors={historyCursors} setCursors={setHistoryCursors} next={history.data.nextCursor}/>
      </>}
      {draft?.kind === 'follow' && form}
    </section>}
        </div>
        {notice && <p className={styles.receipt} role="status">{notice}</p>}
        <footer className={styles.footer}>
          {fullWorkspace && !draft && <PageLink className="text-action" to={`/sales/contracts/${id}`}>{imported ? '查看导入合同' : signed ? '查看签单结果' : '签单与初始服务'}</PageLink>}
          <Dialog.Close asChild><button type="button" className="button outline" disabled={busy}>关闭</button></Dialog.Close>
          {section==='facts' && <button className="sales-primary" type="submit" form="customer-editor" disabled={session.systemPreview || !!session.previewAdminBindingId}>{signing && !signed ? '保存并确认签单' : '保存客户信息'}</button>}
          {section==='contract' && lead.signed && <>
            <button type="submit" form="collection-editor" className="button outline" disabled={session.systemPreview}>保存</button>
            <button type="submit" form="collection-editor" value="submit" className="sales-primary" disabled={session.systemPreview}>提交审核</button></>}
        </footer>
      </Dialog.Content>
    </Dialog.Portal>
    </Dialog.Root>
  </>;
}
