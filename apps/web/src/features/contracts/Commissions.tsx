import { useState } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Metrics, Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { LeadBadge, money, units } from '../sales/Presentation';
import { leadStatuses, salesKeys, type LeadStatus } from '../sales/model';
import { categories, contractRead, feeRead, type Schema } from './data';

export function SignedLeadPicker({ forFees }: { forFees: boolean }) {
  const { api, session } = useWorkspace();
  const [input, setInput] = useState('');
  const [q, setQuery] = useState('');
  const [cursor, setCursor] = useState<string>();
  const [status, setStatus] = useState<LeadStatus | undefined>(forFees ? '已签单' : undefined);
  const [selected, select] = useState('');
  const [showFilters, setShowFilters] = useState(false);
  const [choosing, choose] = useState(false);
  const leads = useQuery({ queryKey: [...salesKeys.lists, 'contracts', { q, cursor, status }], staleTime: 0, gcTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads', { params: { query: { status, q: q || undefined, cursor, limit: 20 } }, signal })),
  });
  function changeStatus(next?: LeadStatus) { setStatus(next); setCursor(undefined); }
  const toolbar = <form className="biz-toolbar" onSubmit={e => { e.preventDefault(); setQuery(input.trim()); setCursor(undefined); select(''); }}>
      <label className="biz-field"><span className="sr-only">客户姓名或网名</span><input type="search" autoComplete="off" placeholder="搜索客户 / 网名" value={input} maxLength={128} onChange={e => setInput(e.target.value)}/></label>
      {!forFees && <label className="biz-field"><span className="sr-only">跟进状态</span><select value={status || ''} onChange={e => changeStatus(leadStatuses.find(s => s === e.target.value))}>
        <option value="">全部状态</option>{leadStatuses.map(s => !(choosing && s === '已签单') && <option key={s}>{s}</option>)}</select></label>}
      <button className="button outline" type="submit">查询客户</button>
      <button className="text-action" type="button" onClick={() => { setQuery(''); setInput(''); select(''); changeStatus(forFees ? '已签单' : undefined); }}>重置</button>
    </form>;
  const pager = <Pager cursor={cursor} next={leads.data?.nextCursor} onChange={next => { setCursor(next); select(''); }}/>;
  if (forFees) {
    const customers = leads.isSuccess ? leads.data.items : [];
    const current = customers.find(row => row.id === selected) ?? customers.find(row => row.studentId);
    return <>
      <div className="page-heading commission-picker">
        <PageTitle title="中介费总览">按已签客户的学生档案与合同币种汇总</PageTitle>
        <div>{toolbar}<div className="biz-actions">
          {!!customers.length && <label className="biz-field"><span className="sr-only">已签客户与结算币种</span>
            <select value={current?.id ?? ''} onChange={e => select(e.target.value)}>{customers.map(row =>
              <option key={row.id} value={row.id} disabled={!row.studentId}>{row.customerName} · {row.project} · {row.currency} · {row.id.slice(0,8)}</option>)}</select></label>}
          {current?.studentId && <PageLink to={`/sales/commissions/${current.studentId}`}>学生明细</PageLink>}{pager}
        </div></div>
      </div>
      <QueryState query={leads}>{() => current?.studentId ?
        <Fees key={current.id} id={current.studentId} currency={current.currency} studentName={current.customerName}/>
        : <Empty title="没有匹配的已签客户">请调整查询条件，或选择其他已关联学生的签单客户。</Empty>}</QueryState>
    </>;
  }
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
          <tbody>{page.items.map(lead => <tr key={lead.id}><th scope="row">{lead.customerName}</th><td>{lead.project}</td>
            <td>{lead.contractAmount ? money(lead.contractAmount, lead.currency) : lead.quotedAmount ? `报价 ${money(lead.quotedAmount, lead.currency)}` : '—'}</td>
            <td>{lead.salesId === session.userId ? session.displayName : lead.salesId}</td><td><LeadBadge status={lead.status}/></td>
            <td><PageLink to={`/sales/contracts/${lead.id}${lead.signed ? '' : '#sign'}`}>{lead.signed ? '查看签约回执' : '确认签单 / 修改'}</PageLink></td>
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
function paymentState(source: Schema['FeeSource']) {
  if (!units(source.unpaid)) return '已付清';
  return units(source.paid) ? '部分支付' : '未支付';
}
function Fees({ id, currency, studentName }: { id: string; currency: string; studentName: string }) {
  const { api } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [group, setGroup] = useState<Group>();
  const [keyword, setKeyword] = useState('');
  const [payment, setPayment] = useState('');
  const [month, setMonth] = useState('');
  const [showSources, setShowSources] = useState(false);
  const statement = useQuery(feeRead(api, id, currency, cursor));
  function changeGroup(next?: Group) { setGroup(next); setCursor(undefined); reset(); }
  function reset() { setKeyword(''); setPayment(''); setMonth(''); setShowSources(false); }
  return <QueryState query={statement}>{data => {
    const totals = group ? data.groups.find(row => row.group === group) : data.overall;
    const title = group ? groups[group] : '前端整体';
    const q = keyword.trim().toLowerCase();
    const items = data.sources.items.filter(s => (!group || group === s.group) && (!payment || payment === paymentState(s)) && (!month || month === s.month)
      && (!q || [s.payeeId, s.contractId, s.id, categories[s.category], studentName].some(value => value.toLowerCase().includes(q))));
    const overview = !group && !q && !payment && !month && !cursor;
    return <div className="commission-report">
      {!group && <Metrics items={[
        { label: '中介费总额', value: money(data.overall.total, currency), note: `全部分组 · ${currency}` },
        { label: '已支付', value: money(data.overall.paid, currency), note: '实际支付分摊' },
        { label: '未支付', value: money(data.overall.unpaid, currency), tone: 'red', note: '全部待结金额' },
      ]}/>}
      <section className="panel" aria-label="前端费用总单">
        <div className="biz-tabs" role="group" aria-label="费用分组">
          <button type="button" aria-pressed={!group} onClick={() => changeGroup()}>整体</button>
          {data.groups.map(row => <button type="button" key={row.group} aria-pressed={group === row.group} onClick={() => changeGroup(row.group)}>{groups[row.group]}</button>)}
        </div>
        <div className="biz-toolbar">
          <label className="biz-field"><span className="sr-only">搜索来源单</span><input type="search" placeholder="受益人 ID / 单号 / 类别" value={keyword} maxLength={128} onChange={e => setKeyword(e.target.value)}/></label>
          <label className="biz-field"><span className="sr-only">结算月份</span><input type="month" value={month} onChange={e => setMonth(e.target.value)}/></label>
          <label className="biz-field"><span className="sr-only">支付状态</span><select value={payment} onChange={e => setPayment(e.target.value)}><option value="">全部支付状态</option>
            <option>已付清</option><option>部分支付</option><option>未支付</option></select></label>
          <button className="text-action" type="button" onClick={() => { setCursor(undefined); reset(); }}>重置</button>
          <span className="biz-note">仅筛选本页来源单</span>
        </div>
        {overview && <div className="table-scroll commission-groups" role="region" tabIndex={0} aria-label="分组费用统计"><table><thead><tr>{['结算分组', '总额', '已付', '未付', '支付进度'].map(t => <th key={t}>{t}</th>)}</tr></thead><tbody>
          {data.groups.map(row => <FeeRow key={row.group} title={groups[row.group]} totals={row} currency={currency} open={() => changeGroup(row.group)}/>)}</tbody></table></div>}
        {overview && <div className="contract-paging">
          <span className="biz-note">共 {data.groups.length} 个分组 · 选择分组查看来源单</span>
          <button type="button" className="button outline" aria-expanded={showSources} onClick={() => setShowSources(value => !value)}>{showSources ? '收起来源明细' : '查看全部来源明细'}</button>
        </div>}
        {(!overview || showSources) && <>
        {items.length ? <div className="table-scroll commission-sources" role="region" tabIndex={0} aria-label="费用来源单"><table><thead><tr>{[group === 'blogger' ? '博主编号' : '结算对象', '费用类别', '总额', '已付', '未付', '关联客户', '结算月份', '支付状态', '查看'].map(t => <th key={t}>{t}</th>)}</tr></thead>
          <tbody>{items.map(s => <tr key={s.id}><th scope="row"><span className="payee-id" title={s.payeeId}>{s.payeeId}</span></th><td>{categories[s.category]}</td>
            <td>{money(s.total, s.currency)}</td><td>{money(s.paid, s.currency)}</td><td className={units(s.unpaid) ? 'contract-due' : 'contract-cleared'}>{money(s.unpaid, s.currency)}</td>
            <td><PageLink to={`/students/${id}/360`}>{studentName}</PageLink></td><td>{s.month}</td>
            <td><span className="badge" data-tone={units(s.unpaid) ? 'amber' : 'green'}>{paymentState(s)}</span></td>
            <td><details className="fee-source"><summary>明细</summary><dl><dt>分组</dt><dd>{groups[s.group]}</dd><dt>受益人 ID</dt><dd>{s.payeeId}</dd><dt>合同编号</dt><dd>{s.contractId}</dd>
              <dt>来源单号</dt><dd>{s.id}</dd><dt>规则版本</dt><dd>{s.ruleVersion}</dd></dl></details></td></tr>)}</tbody></table></div>
          : <Empty title="本页没有匹配的费用来源单">请调整筛选条件或翻页查看其他记录。</Empty>}
        <div className="contract-paging"><span className="biz-note">本页匹配 {items.length} / {data.sources.items.length} 条</span><Pager cursor={cursor} next={data.sources.nextCursor} onChange={setCursor}/></div>
        </>}
      </section>
      {group ? <div className="fee-summary">
        {totals && <Panel title={`${title}费用汇总`}><Progress paid={totals.paid} total={totals.total} label={`${title}支付进度`}/>
          <div className="contract-paging"><span>已付 {money(totals.paid, currency)}</span><span>总额 {money(totals.total, currency)}</span></div></Panel>}
        <Panel title="登记支付说明"><p className="biz-note">按当前学生和结算币种汇总，金额来自财务实际分摊。销售仅可查看，支付与收款由财务登记。</p></Panel>
      </div> : <Notice>支付进度来自财务实际分摊，销售仅可查看。来源单筛选不改变汇总金额。</Notice>}
    </div>;
  }}</QueryState>;
}

export function ContractBalances({ contracts, current }: { contracts: Schema['B5PContract'][]; current?: string }) {
  return <Panel title="合同收款概况">{contracts.length ? <div className="table-scroll" role="region" tabIndex={0} aria-label="收款明细"><table><thead><tr>{['合同编号', '币种', '应收', '已收', '待收', '收款进度', '到期日'].map(t => <th key={t}>{t}</th>)}</tr></thead>
    <tbody>{contracts.map(c => <tr key={c.id}><th scope="row">{c.id}{c.id === current && <small>本合同</small>}</th><td>{c.currency}</td><td>{money(c.receivable,c.currency)}</td><td>{money(c.received,c.currency)}</td>
      <td className={units(c.outstanding) ? 'contract-due' : undefined}>{money(c.outstanding,c.currency)}</td><td><Progress paid={c.received} total={c.receivable} label="合同收款进度"/></td><td>{c.dueOn || '未设置'}</td></tr>)}</tbody></table></div>
    : <Empty title="尚无合同收款记录">当前学生档案未返回合同余额。</Empty>}<p className="biz-note">来自财务已登记的实际收款；逐笔收款流水和凭证仅对财务开放。</p></Panel>;
}
export function Commissions({ id }: { id: string }) {
  const { api } = useWorkspace();
  const contracts = useQuery(contractRead(api, id));
  const profile = useQuery({ queryKey: ['portal', 'commission-profile', id], staleTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/students/{id}/profile', { params: { path: { id } }, signal })),
  });
  const [selection, setSelection] = useState('');
  return <QueryState query={profile}>{student => <QueryState query={contracts}>{data => {
    const currencies = [...new Set(data.contracts.map(c => c.currency))];
    const currency = currencies.includes(selection) ? selection : currencies[0];
    return <><div className="page-heading"><PageTitle title="中介费总览"><strong>{student.name}</strong> · 学生编号：{id}</PageTitle>
      <div className="biz-actions"><PageLink to="/sales/commissions">更换已签客户</PageLink><PageLink to={`/students/${id}/360`}>查看学生 360</PageLink>
        {!!currency && <label className="biz-field"><span className="sr-only">结算币种</span><select value={currency} onChange={e => setSelection(e.target.value)}>{currencies.map(code => <option key={code}>{code}</option>)}</select></label>}</div></div>
      {currency ? <Fees key={currency} id={id} currency={currency} studentName={student.name}/> : <Notice>尚无可供结算的合同币种。</Notice>}
      <ContractBalances contracts={data.contracts}/></>;
  }}</QueryState>}</QueryState>;
}
