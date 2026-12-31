import { useContext, useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react';
import { Link, useNavigate } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { Metrics } from '../../ui/Design';
import { CustomerEditor } from './CreateSalesLead';
import { SalesArea } from './SalesArea';
import { LeadBadge, money, statusTone, units } from './Presentation';
import { SalesTerms, leadStatuses, salesKeys, useSalesTerms, type Lead, type SalesSearch } from './model';
import './sales.css';

function Heading({ children }: { children?: ReactNode }) {
  return <header className="page-heading"><div className="page-intro">
    <h1 aria-label="销售获客列表">客户跟进</h1><p>从首次咨询到签单，持续跟进每一个升学目标。</p>
  </div>{children}</header>;
}

function CustomerMetrics({ items }: { items: Lead[] }) {
  const now = new Date();
  const month = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`;
  let recent = 0, active = 0, signed = 0, referred = 0, priced = 0;
  const totals = new Map<string, bigint>();
  for (const lead of items) {
    if (lead.date.startsWith(month)) recent++;
    if (lead.origin === 'blogger') referred++;
    if (lead.signed) {
      signed++;
      if (lead.contractAmount) {
        priced++;
        totals.set(lead.currency, (totals.get(lead.currency) ?? 0n) + units(lead.contractAmount));
      }
    } else if (lead.status !== '放弃签单' && lead.status !== '暂缓跟进') active++;
  }
  return <Metrics items={[
    { label: '本月新客', value: recent, note: `本页客户 ${items.length} 人` },
    { label: '进行中', value: active, note: '本页未暂缓或放弃' },
    { label: '已签单', value: signed, note: items.length ? `本页签单率 ${(signed * 100 / items.length).toFixed(1)}%` : '本页暂无客户' },
    { label: '合同总额', value: totals.size ? Array.from(totals, ([code, value]) => <div key={code}>{money(value, code)}</div>) : '—', note: `本页 ${priced} 份已登记金额` },
    { label: '博主获客', value: referred, note: `本页其他来源 ${items.length - referred} 人` },
  ]}/>;
}

function CustomerSwitches({ items, search, board, setBoard, apply }: {
  items: Lead[]; search: SalesSearch; board: boolean; setBoard?: (board: boolean) => void; apply?: (search: SalesSearch) => void;
}) {
  const { origin, status } = search;
  const counts = new Map<string, number>();
  for (const lead of items) {
    const stage = lead.followStatus ?? lead.status;
    counts.set(stage, (counts.get(stage) ?? 0) + 1);
    counts.set(lead.origin, (counts.get(lead.origin) ?? 0) + 1);
  }
  return <>
    <div className="sales-view-controls">
      <div className="biz-tabs" role="group" aria-label="客户来源（本页人数）">{([['', '全部客户'], ['sales', '销售自建'], ['blogger', '博主获客']] as const).map(([value, label]) =>
        <button key={value} type="button" aria-pressed={(origin ?? '') === value} onClick={() => apply?.({ origin: value || undefined, status })}>{label}
          {(!origin || origin === value) && <span>{value ? counts.get(value) ?? 0 : items.length}</span>}</button>)}</div>
      <div className="sales-views" role="group" aria-label="展示方式">
        <button type="button" aria-pressed={!board} onClick={() => setBoard?.(false)}><svg width="11" height="11" viewBox="0 0 12 12" stroke="currentColor" aria-hidden="true"><path d="M1 3h10M1 6h10M1 9h10"/></svg>列表</button>
        <button type="button" aria-pressed={board} onClick={() => setBoard?.(true)}><svg width="11" height="11" viewBox="0 0 12 12" stroke="currentColor" fill="none" aria-hidden="true"><path d="M1 1h10v10H1zM6 1v10M1 6h10"/></svg>看板</button>
      </div>
    </div>
    <div className="sales-stages" role="group" aria-label="快速筛选跟进状态（本页人数）">{leadStatuses.map(value => <button key={value} type="button"
      className="badge" data-tone={statusTone(value)} aria-pressed={status === value} onClick={() => apply?.({ origin, status: status === value ? undefined : value })}>{value}
      {(!status || status === value) && <span> {counts.get(value) ?? 0}</span>}</button>)}</div>
  </>;
}

function CustomerResults({ items, search, board = false, order = '' }: { items: Lead[]; search: SalesSearch; board?: boolean; order?: string }) {
  const { session } = useWorkspace();
  const { lastLeadLink } = useSalesTerms();
  const [selection, select] = useState<string[]>([]);
  const [onlySelected, showSelected] = useState(false);
  const selected = selection.length ? items.filter(lead => selection.includes(lead.id)) : [];
  const filtered = onlySelected && selected.length > 0;
  const visible = filtered && !board ? selected : items;
  const ordered = order ? [...visible].sort((a, b) => order === 'desc' ? b.date.localeCompare(a.date) : a.date.localeCompare(b.date)) : visible;
  function open(event: MouseEvent, id: string) {
    if (!event.defaultPrevented && event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey) {
      lastLeadLink.current = { id, items };
    }
  }
  function customer(lead: Lead) {
    return <Link className="sales-customer" id={`sales-customer-link-${lead.id}`} to="/sales/leads/$leadId" params={{ leadId: lead.id }} search={search}
      onClick={event => open(event, lead.id)}>{lead.customerName}</Link>;
  }
  function actions(lead: Lead) {
    return <div className="sales-row-actions">
      <Link to="/sales/leads/$leadId" params={{ leadId: lead.id }} search={search} onClick={e => open(e, lead.id)}>详情</Link>
      <Link to="/sales/leads/$leadId" params={{ leadId: lead.id }} search={search} hash="follow" onClick={e => open(e, lead.id)}>改状态</Link>
    </div>;
  }
  if (board) return <div className="sales-board" aria-label="本页客户看板" role="region" tabIndex={0}>{leadStatuses.map(status => {
    const rows = ordered.filter(lead => (lead.followStatus ?? lead.status) === status);
    return rows.length > 0 && <section key={status}><h3><LeadBadge status={status}/> {rows.length}</h3>
      {rows.map(lead => <article key={lead.id}>{customer(lead)}<p>{lead.project} · {lead.schoolMajor}</p>
        <p className="sales-note">{lead.date} · {lead.source || '—'}</p>
        {lead.businessDepartment && <p className="sales-note">{lead.businessDepartment} · {lead.contractNumber || lead.contractId}</p>}
        {actions(lead)}</article>)}</section>;
  })}</div>;
  return <>
    <div className="sales-selection">
      <label><input type="checkbox" aria-label="全选本页客户" checked={selected.length === items.length}
        ref={node => { if (node) node.indeterminate = !!selected.length && selected.length < items.length; }}
        onChange={e => { select(e.target.checked ? items.map(lead => lead.id) : []); showSelected(false); }}/>
        已选择 {selected.length} 位客户</label>
      <button type="button" className="button outline" disabled={!selected.length} aria-pressed={filtered} onClick={() => showSelected(!filtered)}>{filtered ? '显示本页全部' : '仅看已选'}</button>
      <button type="button" className="button outline" disabled={!selected.length} onClick={() => { select([]); showSelected(false); }}>清空选择</button>
    </div>
    <div className="table-scroll" role="region" aria-label="客户明细" tabIndex={0}>
    <table className="sales-table"><caption className="sr-only">当前页的销售客户，窄屏可横向滚动</caption>
      <thead><tr>{['选择 / 客户', '登记日期', '销售负责人', '网名', '来源', '项目', '院校 / 专业', '金额', '是否签单', '跟进阶段', '操作'].map(heading => <th scope="col" key={heading}>{heading}</th>)}</tr></thead>
      <tbody>{ordered.map(lead => <tr key={lead.id} data-selected={selection.includes(lead.id)}>
        <th scope="row"><div className="sales-customer-cell"><input type="checkbox" aria-label={`选择客户 ${lead.customerName}`} checked={selection.includes(lead.id)}
          onChange={e => { if (!e.target.checked && selected.length === 1) showSelected(false); select(e.target.checked ? [...selection, lead.id] : selection.filter(id => id !== lead.id)); }}/>{customer(lead)}</div></th>
        <td><time dateTime={lead.date}>{lead.date}</time></td>
        <td>{lead.businessDepartment ? `导入合同 · ${lead.businessDepartment}` : lead.responsibleName || (lead.origin === 'blogger' ? '博主转介' : lead.salesId === session.userId ? `${session.displayName} · 销售` : '销售自建')}</td>
        <td>{lead.nickname || '—'}</td><td>{lead.source || '—'}</td><td>{lead.project}</td><td>{lead.schoolMajor || '—'}</td>
        <td>{lead.signed ? (lead.contractAmount ? money(lead.contractAmount, lead.currency) : '未登记')
          : lead.quotedAmount ? <span title="报价金额">{lead.quotedAmount} {lead.currency}</span> : '—'}</td>
        <td>{lead.signed ? '是' : '否'}{lead.contractNumber && <div className="sales-note">{lead.contractNumber}</div>}</td>
        <td><LeadBadge status={lead.followStatus ?? lead.status}/></td><td>{actions(lead)}</td>
      </tr>)}</tbody>
    </table>
    </div>
  </>;
}

// Only the page already opened by this user is shown beneath a routed drawer.
// It is not an authorization source and is discarded when the list remounts.
export function CustomerBackdrop({ items, search }: { items: Lead[]; search: SalesSearch }) {
  return <div className="biz-page sales-page sales-backdrop" inert><Heading/><CustomerMetrics items={items}/>
    <section className="panel sales-panel"><CustomerSwitches items={items} search={search} board={false}/>
      <div className="sales-toolbar"><span className="sales-locked">{search.origin === 'blogger' ? '博主获客' : search.origin === 'sales' ? '销售自建' : '全部来源'}</span>
        <span className="sales-locked">{search.status || '全部状态'}</span></div>
      <CustomerResults items={items} search={search}/></section></div>;
}

export function SalesLeads({ search }: { search: SalesSearch }) {
  const area = useContext(SalesTerms);
  return area ? <CustomerList search={search}/> : <SalesArea><CustomerList search={search} home/></SalesArea>;
}

function CustomerList({ search, home }: { search: SalesSearch; home?: boolean }) {
  const { api } = useWorkspace();
  const navigate = useNavigate();
  const { term, setTerm, lastLeadLink } = useSalesTerms();
  const [localSearch, setLocalSearch] = useState(search);
  const scope = home ? localSearch : search;
  const [creating,setCreating]=useState(false);
  const [board, setBoard] = useState(false);
  const [order, setOrder] = useState('');
  const returningTo = useRef(lastLeadLink.current?.id);
  const [draft, setDraft] = useState(term);
  const { cursor, status, origin } = scope;
  const query = useQuery({ queryKey: [...salesKeys.lists, { cursor, status, origin, q: term }], staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads', {
      params: { query: { cursor, status, statusScope: status ? 'follow' : undefined, origin, q: term || undefined, limit: 20 } }, signal,
    })),
  });
  useEffect(() => {
    const id = returningTo.current;
    if (!id || query.isPending) return;
    returningTo.current = undefined;
    if (lastLeadLink.current?.id !== id) return;
    lastLeadLink.current = null;
    const link = document.getElementById(`sales-customer-link-${id}`);
    if (link) {
      link.focus({ preventScroll: true });
      link.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
  }, [lastLeadLink, query.isPending]);
  const filtered = !!(term || status || origin);
  async function apply(next: SalesSearch, name = term) {
    if (home) setLocalSearch(next);
    else await navigate({ to: '/sales/leads', search: next });
    setDraft(name); setTerm(name);
  }
  function pageLink(label: string, next?: string) {
    const target = { status, origin, cursor: next };
    return home ? <button type="button" className="button outline" onClick={() => setLocalSearch(target)}>{label}</button>
      : <Link to="/sales/leads" search={target}>{label}</Link>;
  }
  const rows = query.isSuccess ? query.data.items : undefined;
  if (creating) return <CustomerEditor close={()=>setCreating(false)} reviewList={name=>apply({},name)}/>;
  return <div className="biz-page sales-page">
    <Heading><button type="button" className="button sales-primary" aria-label="新增客户" onClick={()=>setCreating(true)}>＋ 新建客户</button></Heading>
    {rows && <CustomerMetrics items={rows}/>}
    <section className="panel sales-panel" aria-label="我的客户">
      <CustomerSwitches items={rows ?? []} search={scope} board={board} setBoard={setBoard} apply={apply}/>
      <form className="sales-toolbar" aria-label="筛选客户" onSubmit={event => { event.preventDefault(); void apply({ status, origin }, draft.trim()); }}>
        <label className="sales-field sales-search"><span className="sr-only">客户姓名或网名</span><input autoComplete="off" type="search" value={draft} maxLength={128}
          onChange={e => setDraft(e.target.value)} placeholder="客户 / 网名 / 手机 / 编号" /></label>
        <label className="sales-field"><span className="sr-only">获客来源</span><select value={origin ?? ''} onChange={e => {
          const next = e.target.value;
          void apply({ status, origin: next === 'blogger' || next === 'sales' ? next : undefined });
        }}><option value="">全部来源</option><option value="sales">销售自建</option><option value="blogger">博主获客</option></select></label>
        <label className="sales-field"><span className="sr-only">本页登记日期排序</span><select value={order} onChange={e => setOrder(e.target.value)}>
          <option value="">登记日期</option><option value="desc">本页最新优先</option><option value="asc">本页最早优先</option></select></label>
        <label className="sales-field"><span className="sr-only">跟进状态</span><select value={status ?? ''} onChange={e => {
          void apply({ origin, status: leadStatuses.find(s => s === e.target.value) });
        }}><option value="">全部状态</option>{leadStatuses.map(s => <option key={s} value={s}>{s}</option>)}</select></label>
        <div className="sales-actions"><button className="button outline" type="submit">查询</button>
          <button className="text-action" aria-label="清空筛选" disabled={!filtered && !draft && !cursor && !order} type="button" onClick={() => { setOrder(''); void apply({}, ''); }}>重置</button></div>
      </form>
      {query.isPending ? <Loading>正在读取客户…</Loading> : query.isError ? <Failure error={query.error} retry={() => void query.refetch()} />
        : query.data.items.length ? <CustomerResults items={query.data.items} search={scope} board={board} order={order}/>
        : cursor ? <Empty title="本页暂无客户">客户记录可能已变动，请返回首页查看。</Empty>
        : filtered ? <Empty title="没有符合筛选条件的客户">请调整姓名、网名或筛选条件后重新查询。</Empty>
        : <Empty title="暂无客户">使用“新增客户”登记自己的第一位客户。</Empty>}
      <nav aria-label="客户分页" className="pager">
        {rows && <span className="sales-note">本页 {rows.length} 条 · 每页最多 20 条</span>}
        {cursor && pageLink('返回首页')}
        {query.isSuccess && query.data.nextCursor && pageLink('下一页', query.data.nextCursor)}
      </nav>
    </section>
  </div>;
}
