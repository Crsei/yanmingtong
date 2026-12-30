import { useState } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { useQuery } from '@tanstack/react-query';
import { useLocation } from '@tanstack/react-router';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Metrics } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { LeadBadge, money, units } from '../sales/Presentation';
import { leadStatuses, salesKeys, type LeadStatus } from '../sales/model';
import { categories, contractRead, type Schema } from './data';

export function SignedLeadPicker() {
  const { api, session } = useWorkspace();
  const [input, setInput] = useState('');
  const [q, setQuery] = useState('');
  const [cursor, setCursor] = useState<string>();
  const [status, setStatus] = useState<LeadStatus>();
  const [showFilters, setShowFilters] = useState(false);
  const [choosing, choose] = useState(false);
  const leads = useQuery({ queryKey: [...salesKeys.lists, 'contracts', { q, cursor, status }], staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads', { params: { query: { status, q: q || undefined, cursor, limit: 20 } }, signal })),
  });
  function changeStatus(next?: LeadStatus) { setStatus(next); setCursor(undefined); }
  const toolbar = <form className="biz-toolbar" onSubmit={e => { e.preventDefault(); setQuery(input.trim()); setCursor(undefined); }}>
      <label className="biz-field"><span className="sr-only">客户姓名或网名</span><input type="search" autoComplete="off" placeholder="客户 / 网名 / 合同编号" value={input} maxLength={128} onChange={e => setInput(e.target.value)}/></label>
      <label className="biz-field"><span className="sr-only">跟进状态</span><select value={status || ''} onChange={e => changeStatus(leadStatuses.find(s => s === e.target.value))}>
        <option value="">全部状态</option>{leadStatuses.map(s => !(choosing && s === '已签单') && <option key={s}>{s}</option>)}</select></label>
      <button className="button outline" type="submit">查询客户</button>
      <button className="text-action" type="button" onClick={() => { setQuery(''); setInput(''); changeStatus(); }}>重置</button>
    </form>;
  const pager = <Pager cursor={cursor} next={leads.data?.nextCursor} onChange={setCursor}/>;
  return <>
    <div className="page-heading"><PageTitle title="签单管理">核对本人接待的客户、登记签单或查看签约回执。</PageTitle>
      <Dialog.Root open={choosing} onOpenChange={open => { choose(open); if (open) { setShowFilters(true); changeStatus(); } }}>
        <Dialog.Trigger asChild><button type="button" className="biz-primary">新建签单</button></Dialog.Trigger>
        <Dialog.Portal container={document.getElementById('workspace-overlays')}>
          <Dialog.Overlay className="contract-overlay"/>
          <Dialog.Content className="sales-contracts biz-page contract-modal">
            <div className="panel-heading"><Dialog.Title>新建签单</Dialog.Title><Dialog.Close aria-label="关闭选择客户">×</Dialog.Close></div>
            <Dialog.Description className="biz-note">选择尚未签约的客户，再核对合同与学生身份。</Dialog.Description>
            {toolbar}
            <QueryState query={leads}>{page => <>
              {page.items.some(row => !row.signed) ? <ul className="contract-choices">{page.items.map(row => !row.signed &&
                <li key={row.id}><PageLink to={`/sales/contracts/${row.id}#sign`}><span>{row.customerName} · {row.project}<small>{row.nickname} · {row.date} · {row.schoolMajor}</small></span><LeadBadge status={row.status}/></PageLink></li>)}</ul>
                : <Empty title="本页暂无待签单客户">可以调整条件、翻页或先登记新客户。</Empty>}{pager}
            </>}</QueryState>
            <PageLink to="/sales/leads">前往客户跟进</PageLink>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
    <section className="panel contract-customer-list">
      <div className="panel-heading"><h2>{status ? `${status}客户` : '签单客户'}</h2>
        <button type="button" className="text-action" aria-expanded={showFilters} onClick={() => setShowFilters(!showFilters)}>{showFilters ? '收起筛选' : q || status ? '调整筛选' : '筛选客户'}</button></div>
      {showFilters && !choosing && <>
        <div className="biz-tabs" role="group" aria-label="签单阶段">
          {([undefined, '合同修改敲定', '逼单', '已签单'] as const).map(s => <button type="button" key={s ?? 'all'} aria-pressed={status === s} onClick={() => changeStatus(s)}>{s || '全部客户'}</button>)}
        </div>{toolbar}</>}
      <QueryState query={leads}>{page => <>{page.items.length ? <div className="table-scroll" role="region" tabIndex={0} aria-label="签单客户">
        <table><thead><tr>{['客户', '项目', '合同额', '销售', '签单状态', '操作', '客户详情'].map(t => <th scope="col" key={t}>{t}</th>)}</tr></thead>
          <tbody>{page.items.map(lead => <tr key={lead.id}><th scope="row">{lead.customerName}
            {lead.contractNumber && <small>{lead.contractNumber}</small>}</th><td>{lead.project}
            {lead.businessDepartment && <small>{lead.businessDepartment} · {lead.signedOn}</small>}</td>
            <td>{lead.contractAmount ? money(lead.contractAmount, lead.currency) : lead.quotedAmount ? `报价 ${money(lead.quotedAmount, lead.currency)}` : '—'}</td>
            <td>{lead.responsibleName || (lead.salesId === session.userId ? session.displayName : lead.salesId)}</td><td><LeadBadge status={lead.status}/></td>
            <td><PageLink to={`/sales/contracts/${lead.id}${lead.signed ? '' : '#sign'}`}>{lead.businessDepartment ? '查看导入合同' : lead.signed ? '签单详情' : '确认签单 / 修改'}</PageLink></td>
            <td><PageLink to={`/sales/leads/${lead.id}`}>查看</PageLink></td>
          </tr>)}</tbody>
        </table></div> : <Empty title="没有匹配的客户">请调整查询条件，或在客户跟进中登记新客户。</Empty>}
        <div className="contract-paging"><span className="biz-note">本页 {page.items.length} 条 · 每页最多 20 条</span>{pager}</div></>}</QueryState>
    </section>
  </>;
}

type Group = Schema['FeeGroupName'];
const groups = { personnel: '人员', blogger: '博主', consulting: '销售咨询费', operations: '运营' } satisfies Record<Group, string>;

function progress(paid: string, total: string) {
  const amount = units(total);
  if (!amount) return null;
  return Number(units(paid) * 1000n / amount) / 10;
}
export function Progress({ paid, total, label }: { paid: string; total: string; label: string }) {
  const pct = progress(paid, total);
  if (pct === null) return <>—</>;
  return <div className="contract-progress" data-tone={pct >= 90 ? 'green' : pct >= 50 ? 'amber' : 'red'}>
    <span>{pct}%</span><progress value={pct} max={100} aria-label={label}/>
  </div>;
}
function FeeRow({ title, totals, currency, open }: { title: string; totals: Schema['FeeTotals']; currency: string; open: () => void }) {
  return <tr><th scope="row"><button type="button" className="text-action" onClick={open}>{title}</button></th><td>{money(totals.total, currency)}</td><td>{money(totals.paid, currency)}</td>
    <td className={units(totals.unpaid) ? 'contract-due' : undefined}>{money(totals.unpaid, currency)}</td>
    <td><Progress paid={totals.paid} total={totals.total} label={`${title}支付进度`}/></td></tr>;
}
const payments = { unpaid: '未支付', partial: '部分支付', paid: '已付清' };
type Filters = {
  currency?: string;
  year?: string;
  month?: string;
  q?: string;
  group?: Group;
  category?: Schema['FeeSource']['category'];
  payment?: keyof typeof payments;
  payeeId?: string;
};
type Overview = Schema['CommissionOverview'];

function SourceTable({ items, student }: { items: Schema['CommissionSource'][]; student?: string }) {
  return <div className="table-scroll commission-sources" role="region" tabIndex={0} aria-label="费用来源单"><table>
    <thead><tr>{['结算对象', '关联客户', '费用类别', '总额', '已付', '未付', '结算月份', '支付状态', '查看'].map(t => <th scope="col" key={t}>{t}</th>)}</tr></thead>
    <tbody>{items.map(({ source: s, payeeName, customerName }) => {
      const due = units(s.unpaid);
      const state = !units(s.total) ? '无需支付' : !due ? payments.paid : units(s.paid) ? payments.partial : payments.unpaid;
      return <tr key={s.id}>
        <th scope="row">{payeeName}<small>{groups[s.group]}</small></th>
        <td><PageLink to={student ? `/students/${student}/360` : `/sales/commissions/${s.studentId}?currency=${s.currency}`}>{customerName}</PageLink>
          <small>{s.studentId.slice(0, 8)}</small></td>
        <td>{categories[s.category]}</td><td>{money(s.total, s.currency)}</td><td>{money(s.paid, s.currency)}</td>
        <td className={due ? 'contract-due' : 'contract-cleared'}>{money(s.unpaid, s.currency)}</td>
        <td>{s.month}</td><td><span className="badge" data-tone={due ? 'amber' : 'green'}>{state}</span></td>
        <td><details className="fee-source"><summary>明细</summary>
          <Progress paid={s.paid} total={s.total} label={`${customerName}支付进度`}/>
          <dl><dt>受益人 ID</dt><dd>{s.payeeId}</dd><dt>合同编号</dt><dd>{s.contractId}</dd>
          <dt>来源单号</dt><dd>{s.id}</dd><dt>规则版本</dt><dd>{s.ruleVersion}</dd></dl></details></td>
      </tr>;
    })}</tbody>
  </table></div>;
}

function PayeeTable({ data, currency, open }: { data: Overview; currency: string; open: (id: string) => void }) {
  return <div className="table-scroll commission-groups" role="region" tabIndex={0} aria-label="结算对象汇总"><table>
    <thead><tr>{['结算对象', '关联学生数', '总额', '已付', '未付', '支付进度'].map(t => <th scope="col" key={t}>{t}</th>)}</tr></thead>
    <tbody>{data.payees.items.map(({ payeeId, payeeName, studentCount, totals }) => <tr key={payeeId}>
      <th scope="row"><button type="button" className="text-action" onClick={() => open(payeeId)}>{payeeName}</button><small title={payeeId}>{payeeId.slice(0, 8)}</small></th>
      <td>{studentCount}</td><td>{money(totals.total, currency)}</td><td>{money(totals.paid, currency)}</td>
      <td className={units(totals.unpaid) ? 'contract-due' : 'contract-cleared'}>{money(totals.unpaid, currency)}</td>
      <td><Progress paid={totals.paid} total={totals.total} label={`${payeeName}支付进度`}/></td>
    </tr>)}</tbody>
  </table></div>;
}

function Fees({ id }: { id?: string }) {
  const { api } = useWorkspace();
  const search = useLocation({ select: location => location.searchStr });
  const [filters, setFilters] = useState<Filters>(() => {
    const code = new URLSearchParams(search).get('currency');
    return code && /^[A-Z]{3}$/.test(code) ? { currency: code } : {};
  });
  const [input, setInput] = useState('');
  const [cursor, setCursor] = useState<string>();
  const [sources, showSources] = useState(false);
  const { q, group, year, month, payment, category, payeeId } = filters;
  const detail = sources || !!payeeId || !!(id && group);
  const query = { ...filters, studentId: id, limit: 10, cursor: detail ? cursor : undefined, payeeCursor: detail ? undefined : cursor };
  const report = useQuery({
    queryKey: ['portal', 'commissions', query],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/commissions', { params: { query }, signal })),
  });
  function change(update: Filters) {
    setCursor(undefined);
    setFilters({ ...filters, ...update });
  }
  function reset() {
    setInput(''); setFilters({}); setCursor(undefined); showSources(false);
  }
  function changeGroup(group?: Group) {
    change({ group }); showSources(false);
  }
  return <QueryState query={report}>{data => {
    const currency = data.currency;
    const page = detail ? data.sources : data.payees;
    const title = group ? groups[group] : '前端整体';
    const summary = !detail && !group && !!data.sourceCount && currency && <div className="table-scroll commission-groups" role="region" tabIndex={0} aria-label="分组费用统计"><table>
      <thead><tr>{['结算分组', '总额', '已付', '未付', '支付进度'].map(t => <th scope="col" key={t}>{t}</th>)}</tr></thead>
      <tbody>{data.groups.map(row => <FeeRow key={row.group} title={groups[row.group]} totals={row} currency={currency} open={() => changeGroup(row.group)}/>)}</tbody>
    </table></div>;
    return <div className="commission-report">
      {currency && <Metrics items={[
        { label: '中介费总额', value: money(data.overall.total, currency), note: `${title} · ${currency} · ${data.studentCount} 位学生` },
        { label: '已支付', value: money(data.overall.paid, currency), note: '财务实际支付分摊' },
        { label: '未支付', value: money(data.overall.unpaid, currency), tone: 'red', note: `共 ${data.sourceCount} 条费用来源单` },
      ]}/>}
      <section className="panel" aria-label="前端费用总单">
        <div className="biz-tabs" role="group" aria-label="费用分组">
          <button type="button" aria-pressed={!group} onClick={() => changeGroup()}>整体</button>
          {data.groups.map(row => <button type="button" key={row.group} aria-pressed={group === row.group} onClick={() => changeGroup(row.group)}>{groups[row.group]}</button>)}
        </div>
        <form className="biz-toolbar" onSubmit={e => { e.preventDefault(); change({ q: input.trim() || undefined }); }}>
          <label className="biz-field"><span className="sr-only">搜索结算对象或关联客户</span>
            <input type="search" autoComplete="off" placeholder="结算对象 / 关联客户 / 单号" value={input} maxLength={128} onChange={e => setInput(e.target.value)}/></label>
          <label className="biz-field"><span className="sr-only">结算币种</span>
            <select value={currency || ''} onChange={e => change({ currency: e.target.value, year: undefined, month: undefined })}>
              {!currency && <option value="">暂无币种</option>}
              {currency && !data.currencies.includes(currency) && <option>{currency}</option>}
              {data.currencies.map(code => <option key={code}>{code}</option>)}
            </select></label>
          <label className="biz-field"><span className="sr-only">结算年度</span>
            <select value={year || ''} onChange={e => change({ year: e.target.value || undefined, month: undefined })}>
              <option value="">全部年度</option>{data.years.map(y => <option key={y} value={y}>{y} 年度</option>)}
            </select></label>
          <label className="biz-field"><span className="sr-only">结算月份</span>
            <select value={month || ''} disabled={!year} onChange={e => change({ month: e.target.value || undefined })}>
              <option value="">{year ? '全部月份' : '先选年度'}</option>
              {year && Array.from({length: 12}, (_, i) => <option key={i} value={`${year}-${String(i + 1).padStart(2, '0')}`}>{i + 1} 月</option>)}
            </select></label>
          <label className="biz-field"><span className="sr-only">费用类别</span>
            <select value={category || ''} onChange={e => change({ category: (e.target.value || undefined) as Filters['category'] })}>
              <option value="">全部费用类别</option>{Object.entries(categories).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select></label>
          <label className="biz-field"><span className="sr-only">支付状态</span>
            <select value={payment || ''} onChange={e => change({ payment: (e.target.value || undefined) as Filters['payment'] })}>
              <option value="">全部支付状态</option>{Object.entries(payments).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select></label>
          <button className="button outline" type="submit">查询费用</button>
          <button className="text-action" type="button" onClick={reset}>重置</button>
        </form>
        {q && <p className="biz-note">关键词：{q}</p>}
        {payeeId && <div className="contract-paging"><span>结算对象：{data.payees.items[0]?.payeeName} · {payeeId}</span>
          <button className="text-action" type="button" onClick={() => change({ payeeId: undefined })}>返回全部结算对象</button></div>}
        {currency && <div className="contract-paging">
          <h2>{detail ? '费用来源单' : id ? '分组费用统计' : '结算对象汇总'}</h2>
          {!payeeId && !(id && group) && <button type="button" className="button outline" onClick={() => { showSources(!detail); setCursor(undefined); }}>
            {detail ? '返回汇总' : '查看全部来源明细'}
          </button>}
        </div>}
        {!data.currencies.length ? <Empty title="暂无可汇总的费用">导入历史合同不会自动生成费用来源单。</Empty>
          : !currency || !page.items.length ? <Empty title="没有匹配的费用来源单">请调整筛选条件或返回首页。</Empty>
          : detail ? <SourceTable items={data.sources.items} student={id}/>
          : id ? summary : <PayeeTable data={data} currency={currency} open={payeeId => change({ payeeId })}/>}
        {(detail || !id) && <div className="contract-paging">
          <span className="biz-note">{detail ? `共 ${data.sourceCount} 条 · 点击关联客户查看${id ? '学生 360' : '学生明细'}` : '选择结算对象查看关联客户及来源单'}</span>
          <Pager cursor={cursor} next={page.nextCursor} onChange={setCursor}/>
        </div>}
      </section>
      {!id && summary && <Panel title="分组费用统计">{summary}</Panel>}
      {currency && <div className="fee-summary">
        <Panel title={`${title}支付进度`}><Progress paid={data.overall.paid} total={data.overall.total} label={`${title}支付进度`}/>
          <div className="contract-paging"><span>已付 {money(data.overall.paid, currency)}</span><span>总额 {money(data.overall.total, currency)}</span></div></Panel>
        <Panel title="结算说明"><p className="biz-note">按签单年月与合同币种汇总全部匹配的来源单，支付状态按单筛选。销售仅可查看，支付与收款由财务登记。</p></Panel>
      </div>}
    </div>;
  }}</QueryState>;
}

export function ContractBalances({ contracts, current }: { contracts: Schema['B5PContract'][]; current?: string }) {
  return <Panel title="合同收款概况">{contracts.length ? <div className="table-scroll" role="region" tabIndex={0} aria-label="收款明细"><table><thead><tr>{['合同编号', '币种', '应收', '已收', '待收', '收款进度', '到期日'].map(t => <th key={t}>{t}</th>)}</tr></thead>
    <tbody>{contracts.map(c => <tr key={c.id}><th scope="row">{c.id}{c.id === current && <small>本合同</small>}</th><td>{c.currency}</td><td>{money(c.receivable,c.currency)}</td><td>{money(c.received,c.currency)}</td>
      <td className={units(c.outstanding) ? 'contract-due' : undefined}>{money(c.outstanding,c.currency)}</td><td><Progress paid={c.received} total={c.receivable} label="合同收款进度"/></td><td>{c.dueOn || '未设置'}</td></tr>)}</tbody></table></div>
    : <Empty title="尚无合同收款记录">当前学生档案未返回合同余额。</Empty>}<p className="biz-note">来自财务已登记的实际收款；逐笔收款流水和凭证仅对财务开放。</p></Panel>;
}
export function Commissions({ id }: { id?: string }) {
  if (id) return <StudentFees id={id}/>;
  return <>
    <div className="page-heading"><PageTitle title="中介费总览">本部门本人签单的全部客户 · 按币种独立结算</PageTitle></div>
    <Fees/>
  </>;
}
function StudentFees({ id }: { id: string }) {
  const { api } = useWorkspace();
  const contracts = useQuery(contractRead(api, id));
  const profile = useQuery({ queryKey: ['portal', 'commission-profile', id], staleTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/students/{id}/profile', { params: { path: { id } }, signal })),
  });
  return <QueryState query={profile}>{student => <>
    <div className="page-heading"><PageTitle title="学生中介费明细"><strong>{student.name}</strong> · 学生编号：{id}</PageTitle>
      <div className="biz-actions"><PageLink to="/sales/commissions">返回中介费总览</PageLink><PageLink to={`/students/${id}/360`}>查看学生 360</PageLink></div></div>
    <Fees id={id}/>
    <QueryState query={contracts}>{data => <ContractBalances contracts={data.contracts}/>}</QueryState>
  </>}</QueryState>;
}
