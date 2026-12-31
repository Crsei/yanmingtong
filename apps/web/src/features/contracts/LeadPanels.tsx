import { SignedTerms } from '../contracts/DeliveryTerms';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, Pager, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { money } from '../sales/Presentation';
import type { Lead } from '../sales/model';
import { categories, contractRead, feeRead, planRead } from './data';
import { PlanEditor, PlanSummary } from './PlanEditor';
import { CollectionEditor,CollectionProgress } from './Collections';
import { Progress } from './Commissions';
import './contracts.css';

function Expenses({ lead, student }: { lead: Lead; student: string }) {
  const { api } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const fees = useQuery(feeRead(api, student, lead.currency, cursor));
  return <QueryState query={fees}>{data => <>
    <div className="panel-heading"><div><h2>学生关联支出</h2><strong className="fee-total">{money(data.overall.total, lead.currency)}</strong></div>
      <PageLink className="button outline" to={`/sales/commissions/${student}?currency=${lead.currency}`}>查看中介费明细</PageLink></div>
    {data.sources.items.length ? <div className="table-scroll" tabIndex={0} role="region" aria-label="学生费用来源"><table>
      <thead><tr>{['项目 / 支出对象', '金额', '已支付', '未支付', '结算月份'].map(t => <th key={t} scope="col">{t}</th>)}</tr></thead>
      <tbody>{data.sources.items.map(row => <tr key={row.id}><th scope="row">{categories[row.category]}{row.contractId === lead.contractId && <span className="badge" data-tone="blue">本合同</span>}
        <small>{row.payeeId}</small></th><td>{money(row.total, row.currency)}</td><td>{money(row.paid, row.currency)}</td><td>{money(row.unpaid, row.currency)}</td><td>{row.month}</td></tr>)}</tbody>
    </table></div> : <Empty title="本页无支出记录">暂未返回费用来源单。</Empty>}
    <Pager cursor={cursor} next={data.sources.nextCursor} onChange={setCursor}/>
    <Notice>合计包含此学生所有 {lead.currency} 合同的前端费用。销售只读，支付由财务登记。</Notice>
  </>}</QueryState>;
}

function Balances({ lead, student }: { lead: Lead; student: string }) {
  const { api } = useWorkspace();
  const balances = useQuery(contractRead(api, student));
  return <QueryState query={balances}>{data => {
    const row = data.contracts.find(item => item.id === lead.contractId);
    if (!row) return <p className="sales-note">当前合同暂无收款概况。</p>;
    return <>
      <div className="panel-heading"><h2>合同收款</h2>{row.dueOn && <span className="sales-note">到期日 {row.dueOn}</span>}</div>
      <Progress paid={row.received} total={row.receivable} label="合同收款进度"/>
      <div className="contract-paging"><span>已收 {money(row.received, row.currency)}</span><span>总额 {money(row.receivable, row.currency)}</span></div>
    </>;
  }}</QueryState>;
}

function Service({ lead }: { lead: Lead }) {
  const { api,session } = useWorkspace();
  const plan = useQuery(planRead(api, lead.id));
  return <QueryState query={plan}>{data => !lead.signed
    ? <PlanEditor id={lead.id} plan={data} locked={session.systemPreview || !!session.previewAdminBindingId}
        reload={async()=>{await plan.refetch();}}/>
    : <>
    <Notice>签约后的初始信息仅供查看，后续服务由教务维护。</Notice>
    <div className="panel-heading"><h2>升学与服务信息</h2><span className="sales-note">{lead.customerName} · 版本 {data.version}</span></div>
    <PlanSummary plan={data}/>
    {data.template && <SignedTerms template={data.template}/>}
    {lead.studentId && lead.salesId===session.userId && <PageLink to={`/students/${lead.studentId}/360`}>查看学生 360</PageLink>}
  </>}</QueryState>;
}

export default function LeadPanels({ lead, section }: { lead: Lead; section: 'facts' | 'contract' | 'fees' | 'plan' }) {
  if (section==='contract') return <CollectionEditor lead={lead}/>;
  if (lead.collection && section==='facts') return <CollectionProgress lead={lead}/>;
  return <section className="sales-contracts contract-drawer">
    {section === 'plan' && <Service lead={lead}/>}
    {section === 'fees' && lead.studentId && <Expenses lead={lead} student={lead.studentId}/>}
    {section === 'facts' && lead.studentId && <Balances lead={lead} student={lead.studentId}/>}
  </section>;
}
