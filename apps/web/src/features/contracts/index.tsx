import { useState } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { Failure, Loading } from '../../ui/Feedback';
import { Metrics, Notice } from '../../ui/Design';
import { ImportedContractFacts } from '../sales/DetailRecords';
import { LeadBadge, money } from '../sales/Presentation';
import { salesKeys } from '../sales/model';
import { contractRead, leadRead, planRead, type Schema } from './data';
import { PlanEditor, PlanSummary } from './PlanEditor';
import { Signing } from './Signing';
import { Commissions, ContractBalances, SignedLeadPicker } from './Commissions';
import './contracts.css';

function Receipt({ lead, receipt }: { lead: Schema['Lead']; receipt?: Schema['SignResult'] }) {
  const { api, session } = useWorkspace();
  const student = lead.studentId ?? receipt?.studentId;
  const contract = lead.contractId ?? receipt?.contractId;
  const balances = useQuery({ ...contractRead(api, student ?? ''), enabled: !!student });
  const current = balances.isSuccess ? balances.data.contracts.find(row => row.id === contract) : undefined;
  return <>
    <section className="panel contract-result">
      <header className="contract-receipt" role="status">
        <div className="contract-check" aria-hidden="true">✓</div>
        <div><h2>签单成功{student && '，已关联学生档案'}</h2><p>{lead.customerName} · {lead.project} · {lead.schoolMajor}</p></div>
        <LeadBadge status="已签单"/>
      </header>
      <Metrics items={[
        { label: '合同金额', value: lead.contractAmount ? money(lead.contractAmount, lead.currency) : current ? money(current.receivable, current.currency) : '—' },
        { label: '已收金额', value: current ? money(current.received, current.currency) : '—', tone: 'blue' },
        { label: '未收金额', value: current ? money(current.outstanding, current.currency) : '—' },
      ]}/>
      <div className="contract-result-body">
        <section><h3>签约回执</h3>
          <ul className="contract-outcomes">
            <li><div><strong>客户状态已更新为「已签单」</strong><p>客户编号 {lead.id}</p></div><span>已完成</span></li>
            {student && <li><div><strong>学生档案已关联</strong><p>学生编号 {student}</p></div><PageLink to={`/students/${student}/360`}>查看学生 360</PageLink></li>}
            {contract && <li><div><strong>合同已登记</strong><p>合同编号 {contract}</p></div>{student && <PageLink to={`/sales/commissions/${student}?currency=${lead.currency}`}>查看中介费明细</PageLink>}</li>}
          </ul>
        </section>
        <section><h3>合同与收款</h3>
          <dl className="contract-receipt-info">
            <dt>销售负责人</dt><dd>{lead.salesId === session.userId ? session.displayName : lead.salesId}</dd>
            <dt>签署日期</dt><dd>{lead.signedOn || '—'}</dd>
            <dt>合同到期日</dt><dd>{current?.dueOn || '—'}</dd>
            <dt>合同原件</dt><dd>{lead.originalFileId ? <DownloadFile id={lead.originalFileId}>下载合同原件</DownloadFile> : '—'}</dd>
          </dl>
        </section>
      </div>
      <footer className="biz-actions"><span className="biz-note">已签单客户不重复建档，收款以财务实际登记为准。</span>
        <PageLink className="button outline" to="/sales/leads">返回客户列表</PageLink>
        <PageLink className="biz-primary" to={`/sales/leads/${lead.id}`}>返回客户详情</PageLink></footer>
    </section>
    {student && <QueryState query={balances}>{data => <ContractBalances contracts={data.contracts} current={contract}/>}</QueryState>}
  </>;
}
function Contract({ id }: { id: string }) {
  const { api } = useWorkspace();
  const navigate = useNavigate();
  const modal = useLocation({ select: location => location.hash === 'sign' });
  const cache = useQueryClient();
  const detail = useQuery(leadRead(api, id));
  const lead = detail.isFetchedAfterMount && !detail.isError ? detail.data : undefined;
  const plan = useQuery({ ...planRead(api, id), enabled: !!lead && !lead.businessDepartment });
  const [dirty, setDirty] = useState(false);
  const [locked, lockPlanner] = useState(false);
  const [receipt, setReceipt] = useState<Schema['SignResult']>();
  async function reload() { await Promise.all([detail.refetch(), plan.refetch()]); }
  function signed(result: Schema['SignResult']) {
    setReceipt(result);
    // Handoffs, dossier, lead, inbox and fee views changed together on commit.
    void Promise.all([cache.invalidateQueries({ queryKey: ['portal'] }), cache.invalidateQueries({ queryKey: ['inbox'] }),
      cache.invalidateQueries({ queryKey: salesKeys.lists }), cache.invalidateQueries({ queryKey: salesKeys.detail(id) }), cache.invalidateQueries({ queryKey: salesKeys.history(id) })]);
  }
  if (detail.isError) return <Failure error={detail.error} retry={() => { void detail.refetch(); }}/>;
  if (!lead) return <Loading>正在读取客户…</Loading>;
  if (lead.businessDepartment) return <>
    <div className="page-heading"><PageTitle title="导入合同详情">历史签单记录仅供查看，收款以财务实际登记为准。</PageTitle>
      <PageLink className="button outline" to="/sales/contracts">返回签单管理</PageLink></div>
    <Panel title={lead.customerName} actions={<LeadBadge status={lead.status}/>}>
      <ImportedContractFacts lead={lead} className="biz-facts contract-profile"/>
    </Panel>
  </>;
  if (plan.isError) return <Failure error={plan.error} retry={reload}/>;
  if (!plan.isFetchedAfterMount || !plan.data) return <Loading>正在读取服务规划…</Loading>;
  const planning = plan.data;
  const isSigned = !!receipt || lead.signed || lead.status === '已签单';
  const mismatch = planning.version !== lead.version;
  const conflict = mismatch && <div className="error-panel" role="alert">线索与规划的读取版本不一致，请先同步再继续。<button type="button" className="button outline" onClick={() => void reload()}>重新核对版本</button></div>;
  const editor = <PlanEditor id={id} plan={planning} locked={locked || mismatch} setDirty={setDirty} reload={reload}/>;
  const signing = <Signing lead={lead} blocked={dirty || mismatch} lockPlanner={lockPlanner} reload={reload} onSigned={signed}/>;
  return <>
    <div className="page-heading"><PageTitle title={isSigned ? '签单结果' : '签单与初始服务'}>
      {isSigned ? '查看已签合同、学生档案和财务登记的收款进度。' : '请先保存服务规划，再核对学生身份并签约。'}
    </PageTitle><PageLink className="button outline" to="/sales/contracts">返回签单管理</PageLink></div>
    {isSigned && <Receipt lead={lead} receipt={receipt}/>}
    <Panel title={lead.customerName} actions={isSigned ? <span className="biz-note">客户资料</span> : <PageLink to={`/sales/leads/${id}`}>返回客户详情</PageLink>}>
      <dl className="biz-facts contract-profile">
        <div><dt>客户网名</dt><dd>{lead.nickname || '未填写'}</dd></div><div><dt>登记日期</dt><dd>{lead.date}</dd></div>
        <div><dt>来源</dt><dd>{lead.source}</dd></div><div><dt>项目</dt><dd>{lead.project}</dd></div>
        <div><dt>院校专业</dt><dd>{lead.schoolMajor}</dd></div><div><dt>负责老师</dt><dd>{lead.teacherId || '未指定'}</dd></div>
        <div><dt>跟进状态 · 版本 {lead.version}</dt><dd><LeadBadge status={isSigned ? '已签单' : lead.status}/></dd></div>
        <div><dt>报价金额</dt><dd>{lead.quotedAmount ? money(lead.quotedAmount, lead.currency) : '未填写'}</dd></div>
      </dl>
    </Panel>
    {isSigned ? <Panel title="初始服务与交付规划"><Notice>签约后的服务规划仅供查看。</Notice><PlanSummary plan={planning}/></Panel>
      : modal ? <Dialog.Root open onOpenChange={open => { if (!open && !locked) void navigate({ href: '/sales/contracts' }); }}>
        <Dialog.Portal container={document.getElementById('workspace-overlays')}>
          <Dialog.Overlay className="contract-overlay"/>
          <Dialog.Content className="sales-contracts biz-page contract-modal" aria-describedby={undefined} onInteractOutside={e => e.preventDefault()}>
            <div className="panel-heading"><Dialog.Title>确认签单 · {lead.customerName}</Dialog.Title>
              <Dialog.Close disabled={locked} aria-label="关闭确认签单">×</Dialog.Close></div>
            <Notice>签约将关联学生档案并交接教务。收款由财务登记，销售不重复录入。</Notice>
            {conflict}
            <div className="contract-editors">
              <details><summary>学生服务初始信息 · 交付清单 {planning.deliveryItems.length} 项{dirty && ' · 未保存'}</summary>{editor}</details>
              {signing}
            </div>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
      : <>{conflict}<div className="contract-editors">{editor}{signing}</div></>}
  </>;
}
export default function Screen({ screen, id }: { screen: string; id?: string }) {
  const { session } = useWorkspace();
  if (session.role !== 'sales') return <p role="alert">当前身份无权查看销售合同或中介费。</p>;
  const fees = screen === 'commissions';
  return <div className="biz-page sales-contracts">
    {fees ? <Commissions key={id} id={id}/> : id ? <Contract key={id} id={id}/> : <SignedLeadPicker/>}
  </div>;
}
