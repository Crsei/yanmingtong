import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, Pager, QueryState } from '../../ui/Business';
import { Metrics, Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { money } from '../sales/Presentation';
import type { Lead } from '../sales/model';
import { categories, contractRead, feeRead, planRead } from './data';
import { PlanSummary } from './PlanEditor';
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

function Balances({ lead, student, compact }: { lead: Lead; student: string; compact: boolean }) {
  const { api } = useWorkspace();
  const balances = useQuery(contractRead(api, student));
  return <QueryState query={balances}>{data => {
    const row = data.contracts.find(item => item.id === lead.contractId);
    if (!row) return <p className="sales-note">当前合同暂无收款概况。</p>;
    return <>{!compact && <Metrics items={[
      { label: '合同总额', value: money(row.receivable, row.currency) },
      { label: '已收金额', value: money(row.received, row.currency) },
      { label: '未收金额', value: money(row.outstanding, row.currency) },
    ]}/>}
      <div className="panel-heading"><h2>合同收款</h2>{row.dueOn && <span className="sales-note">到期日 {row.dueOn}</span>}</div>
      <Progress paid={row.received} total={row.receivable} label="合同收款进度"/>
      <div className="contract-paging"><span>已收 {money(row.received, row.currency)}</span><span>总额 {money(row.receivable, row.currency)}</span></div>
    </>;
  }}</QueryState>;
}

function Service({ lead }: { lead: Lead }) {
  const { api } = useWorkspace();
  const plan = useQuery(planRead(api, lead.id));
  return <QueryState query={plan}>{data => <>
    <Notice>{lead.signed ? '签约后的初始信息仅供查看，后续服务由教务维护。' : '在签单与初始服务中填写和保存服务规划。'}</Notice>
    <div className="panel-heading"><h2>升学与服务信息</h2><span className="sales-note">{lead.customerName} · 版本 {data.version}</span></div>
    <PlanSummary plan={data}/>
    {lead.studentId && <PageLink to={`/students/${lead.studentId}/360`}>查看学生 360</PageLink>}
  </>}</QueryState>;
}

export default function LeadPanels({ lead, section }: { lead: Lead; section: 'facts' | 'contract' | 'fees' | 'plan' }) {
  return <section className="sales-contracts contract-drawer">
    {section === 'plan' && <Service lead={lead}/>}
    {section === 'fees' && lead.studentId && <Expenses lead={lead} student={lead.studentId}/>}
    {(section === 'facts' || section === 'contract') && lead.studentId && <Balances lead={lead} student={lead.studentId} compact={section === 'facts'}/>}
    {section === 'contract' && <>
      <div className="panel-heading"><h2>合同与收款凭证</h2><span className="sales-note">{lead.signedOn && `签署于 ${lead.signedOn}`}</span></div>
      <div className="contract-document"><div><strong>{lead.customerName} · {lead.project}</strong><p className="sales-note">合同编号：{lead.contractId || '未返回'}</p></div>
        {lead.originalFileId ? <DownloadFile id={lead.originalFileId}>下载合同原件</DownloadFile> : '无可用原件'}</div>
      <Notice>收款金额以财务实际登记为准。逐笔收款记录与收款凭证仅对财务开放。</Notice>
    </>}
  </section>;
}
