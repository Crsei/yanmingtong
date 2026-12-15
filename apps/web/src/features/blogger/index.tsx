import { useMemo, useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { PageTitle, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { Drafts } from './Drafts';
import { ReferralDetails, Registration } from './Registration';
import { clock, directions, recordPage, RecordPages, SignedBadge, sources, useReferrals } from './records';
import './blogger.css';

const initial = { search: '', direction: '', intention: '', source: '', signed: '' };

function Leads() {
  const [page, setPage] = useState(0);
  const [filters, setFilters] = useState(initial);
  const leads = useReferrals();
  const intentions = useMemo(() => {
    const values = new Set<string>();
    for (const lead of leads.data ?? []) values.add(lead.intention);
    return values;
  }, [leads.data]);
  function filter(change: Partial<typeof initial>) {
    setFilters({ ...filters, ...change });
    setPage(0);
  }
  return <section className="panel blogger-records blogger-leads" aria-label="我的转介">
    <QueryState query={leads}>{items => {
      const keyword = filters.search.trim().toLowerCase();
      const rows = !keyword && !filters.direction && !filters.intention && !filters.source && !filters.signed ? items : items.filter(r =>
        (!keyword || r.wechatName.toLowerCase().includes(keyword) || r.customerName?.toLowerCase().includes(keyword)) &&
        (!filters.direction || r.direction === filters.direction) && (!filters.intention || r.intention === filters.intention) &&
        (!filters.source || r.source === filters.source) && (!filters.signed || String(r.signed) === filters.signed));
      const { page: current, visible } = recordPage(rows, page);
      return <>
        <div className="biz-toolbar blogger-filters">
          <input type="search" aria-label="搜索客户" placeholder="搜索微信名 / 姓名" value={filters.search} onChange={e => filter({ search: e.target.value })} />
          <select aria-label="方向筛选" value={filters.direction} onChange={e => filter({ direction: e.target.value })}>
            <option value="">全部方向</option>{directions.map(d => <option key={d}>{d}</option>)}
          </select>
          <select aria-label="意向筛选" value={filters.intention} onChange={e => filter({ intention: e.target.value })}>
            <option value="">全部意向</option>{Array.from(intentions, v => <option key={v}>{v}</option>)}
          </select>
          <select aria-label="来源筛选" value={filters.source} onChange={e => filter({ source: e.target.value })}>
            <option value="">全部来源</option>{sources.map(s => <option key={s}>{s}</option>)}
          </select>
          <select aria-label="签单状态筛选" value={filters.signed} onChange={e => filter({ signed: e.target.value })}>
            <option value="">签单状态</option><option value="true">已签单</option><option value="false">未签单</option>
          </select>
          <button type="button" className="text-action" onClick={() => filter(initial)}>重置</button>
        </div>
        {!items.length ? <Empty title="暂无获客">只展示你在当前部门登记的转介，不展示销售的合同或报价。</Empty>
          : !rows.length ? <p className="biz-note">没有匹配的获客，请调整筛选条件。</p>
          : <div className="table-scroll"><table aria-label="博主获客">
            <thead><tr>{['微信名', '方向', '意向', '来源', '是否签单（销售端同步）', '拉群时间', '单价', '操作'].map(t => <th key={t} scope="col">{t}</th>)}</tr></thead>
            <tbody>{visible.map(r => <tr key={r.id}>
              <th scope="row">{r.wechatName}{r.customerName && <small>{r.customerName}</small>}</th>
              <td>{r.direction}</td><td>{r.intention}</td><td>{r.source}</td>
              <td><SignedBadge signed={r.signed} /></td>
              <td><time dateTime={r.groupedAt}>{clock.format(new Date(r.groupedAt))}</time></td>
              <td>{r.unitPrice} {r.currency}</td><td><ReferralDetails row={r} /></td>
            </tr>)}</tbody>
          </table></div>}
        <RecordPages count={rows.length} page={current} onChange={setPage} />
      </>;
    }}</QueryState>
    <p className="blogger-rule"><span className="badge" data-tone="blue">签单规则</span>登记后可由销售认领，签单状态按销售端的合同记录同步。</p>
  </section>;
}

export default function Blogger({ screen }: { screen: string; id?: string }) {
  const { session } = useWorkspace();
  const promotion = screen === 'promotions';
  const [receipt, setReceipt] = useState({ message: '', revision: 0 });
  return <div className="biz-page blogger-page">
    <div className="page-heading">
      <PageTitle title={promotion ? '我的宣发' : '我的获客'}>{session.departmentName} · 仅显示本人记录</PageTitle>
      <Registration promotion={promotion} onSaved={message => setReceipt(prev => ({ message, revision: prev.revision + 1 }))} />
    </div>
    <Notice tone="info">{promotion ? `当前仅显示${session.displayName}本人的宣发与稿件，其他博主的记录不可见。` : '签单状态由销售端同步，登记单价不代表合同金额。仅显示本人获客，禁止跨账号查看。'}</Notice>
    {receipt.message && <p role="status" className="blogger-receipt">{receipt.message}</p>}
    {promotion ? <Drafts key={receipt.revision} /> : <Leads key={receipt.revision} />}
  </div>;
}
