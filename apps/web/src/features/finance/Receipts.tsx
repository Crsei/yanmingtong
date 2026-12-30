import { SignedTerms } from '../contracts/DeliveryTerms';
import { useMutation, type UseQueryResult } from '@tanstack/react-query';
import { useRef, useState, type FormEvent } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Failure } from '../../ui/Feedback';
import { Metrics, Notice } from '../../ui/Design';
import { minor, MoneyDialog, Status, subtotal } from './Presentation';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { amountText } from '../payroll/display';
import './accounts.css';
import { DepartmentBooks } from './DepartmentBooks';
import { Facts, Grid, kindLabel, limit, moneyPattern, nextKey, None, size, useIntakes, useListCursor, useMoneyQuery, useRefresh, type Schema } from './shared';

const statuses={pending:'待收款',partial:'部分收款',received:'已收齐'};
type Contract = Schema['FinanceIntake'];

function PaymentProgress({balance}:{balance:Schema['B4ReceiptList']}) {
  const total = minor(balance.receivable);
  if (!total) return null;
  const percent = Number(minor(balance.received)*10000n/total)/100;
  return <div className="money-progress" data-complete={minor(balance.outstanding)===0n}>
    <progress aria-label="合同收款进度" max={100} value={percent}/>
    <strong>{percent}%</strong>
  </div>;
}

function useStudentBook(id:string) {
  return useMoneyQuery(['ledger','student',id,{},undefined],async(api,signal)=>
    dataOrThrow(await api.GET('/finance/ledgers/students/{id}',{signal,params:{path:{id},query:{limit}}})));
}

// The intake list only carries a payment status. Load the two authoritative
// projections for the selected row, not two extra requests per table row.
function ContractSummary({contract,detail,close}:{contract:Contract;detail:boolean;close:()=>void}) {
  const {contractId,studentId,currency} = contract;
  const receipts = useMoneyQuery(['receipts',contractId,undefined],async(api,signal)=>
    dataOrThrow(await api.GET('/finance/contracts/{id}/receipts',{signal,params:{path:{id:contractId},query:{limit}}})));
  const book = useStudentBook(studentId);
  const costs = book.data?.totals;
  const balance = receipts.data;
  return <>
    <Metrics items={[
      {label:`${contract.customerName} · ${contract.project}`,value:amountText(currency,contract.amount),note:`合同应收 · ${contract.signedOn} 签约`},
      {label:'累计已收 / 未收',value:balance?amountText(balance.currency,balance.received):'—',note:balance?`未收 ${amountText(balance.currency,balance.outstanding)} · ${statuses[contract.receiptStatus]}`:statuses[contract.receiptStatus]},
      {label:'预计总成本',value:costs?.length?costs.map(c=><div key={c.currency}>{amountText(c.currency,c.estimated)}</div>):'—',note:'学生全部期间，不等于应付'},
      {label:'已归集成本 / 已付',value:costs?.length?costs.map(c=><div key={c.currency}>{amountText(c.currency,c.accrued)}</div>):'—',
        note:costs?.length?costs.map(c=><div key={c.currency}>已付 {amountText(c.currency,c.paid)} · 未付 {amountText(c.currency,c.unpaid)}</div>):'学生全部已核验来源'},
    ]}/>
    {book.isError&&<Failure error={book.error} retry={()=>void book.refetch()}/>}
    {receipts.isError&&<Failure error={receipts.error} retry={()=>void receipts.refetch()}/>}
    {detail&&<CostDetails contract={contract} book={book} balance={balance} close={close}/>}
  </>;
}
function CostDetails({contract,book,balance,close}:{contract:Contract;book:UseQueryResult<Schema['B4StudentBook']>;balance?:Schema['B4ReceiptList'];close:()=>void}) {
  return <MoneyDialog title={`${contract.customerName} · 成本与应付明细`} close={close}>
    <div className="account-costs">
      <div className="account-summary">
        <span>{contract.project} · {contract.signedOn} 签约</span>
        <span>合同应收 {amountText(contract.currency,contract.amount)}</span>
        {balance && <PaymentProgress balance={balance}/>}
      </div>
    <QueryState query={book}>{d=><>
      <p className="biz-note">学生全部期间 · 仅列已核验费用，按币种汇总。预计成本不计入应付。</p>
      <Grid heads={['项目 / 对方','应付','已付','未结','最近付款日 / 分摊']}>
        {!d.entries.length && <tr><td className="account-empty" colSpan={5}>暂无已核验的费用明细。</td></tr>}
        {d.entries.slice(0,size).map(c=><tr key={c.id}>
          <th scope="row" className="money-copy">
            <PageLink to={'/finance/reviews/'+c.id}>{kindLabel(c.kind)} / {c.lesson?.teacherName||c.origin?.patentName||c.origin?.name||c.category}</PageLink>
            <small className="money-note">{c.description}</small>
            {c.kind==='frontend'&&c.origin&&<small className="money-note">计提基数 {c.origin.basis} · 费率 {c.origin.rate}</small>}
          </th>
          <td className="money-value">{amountText(c.currency,c.amount)}{c.direction==='in'?'（退回）':''}</td>
          <td>{c.paid}</td><td>{c.unpaid}</td>
          <td>{c.lastPaymentOn?<><time dateTime={c.lastPaymentOn}>{c.lastPaymentOn}</time>
            {c.allocations.filter(a=>a.paidOn===c.lastPaymentOn).map(a=><small className="money-note" key={a.paymentId}>
              <DownloadFile id={a.evidenceId}>实付凭证 · {amountText(c.currency,a.amount)}</DownloadFile>
            </small>)}</>:'尚未付款'}</td>
        </tr>)}
      </Grid>
      {d.totals.map(t=><div key={t.currency} className="money-total"><strong>{t.currency}</strong><span>预计成本 {t.estimated}</span><span>应付 {t.accrued}</span><span>已付 {t.paid}</span><span>未结 {t.unpaid}</span></div>)}
      <div className="biz-actions">
        <PageLink to={'/finance/ledgers?scope=student&resource='+contract.studentId}>{d.entries.length>size?'查看其余明细 · ':''}打开学生个人账本</PageLink>
        <PageLink to={'/finance/receipts/'+contract.contractId}>核对合同收款与凭证 →</PageLink>
      </div>
    </>}</QueryState>
    </div>
  </MoneyDialog>;
}

export function Intakes({receipts=false}:{receipts?:boolean}) {
  const [cursor,setCursor]=useListCursor(); const query=useIntakes(cursor);
  const [keyword,setKeyword]=useState(''), [month,setMonth]=useState(''), [status,setStatus]=useState('');
  const [source,setSource]=useState('');
  const [selected,setSelected] = useState<string>();
  const [detail,setDetail] = useState<string>();
  return <div className="account-list"><PageTitle title={receipts?'学生成本与合同收款':'合同收款交接'}>销售签单自动同步档案，按合同核对收款状态、到账凭证与学生成本。</PageTitle>
    <DepartmentBooks initial="contracts"/>
    <QueryState query={query}>{d=>{
      const rows=d.items.filter(i=>(!source || source===i.source) && (!status || i.receiptStatus===status) && i.signedOn.startsWith(month)
        && [i.customerName,i.nickname,i.project,i.schoolMajor,i.contractNumber].some(v=>v?.includes(keyword.trim())));
      const totals=new Map<string,bigint>();
      if(!receipts)for(const row of rows)totals.set(row.currency,(totals.get(row.currency)??0n)+minor(row.amount));
      const current = rows.find(r=>r.id===selected)??rows[0];
      return <>
        {receipts ? current&&<ContractSummary contract={current} detail={current.id===detail} close={()=>setDetail(undefined)}/> : <Metrics items={[
          {label:'本页签约合同',value:`${rows.length} 份`,note:'按当前筛选统计'},
          {label:'本页合同应收',value:totals.size?Array.from(totals,([currency,v])=><div key={currency}>{subtotal(currency,v)}</div>):'—',note:'实签金额 · 分币种'},
          {label:'本页未收齐',value:`${rows.filter(i=>i.receiptStatus!=='received').length} 份`,note:'待收款及部分收款',tone:'amber'},
        ]}/>}
        <div className="biz-toolbar account-filters" role="search" aria-label="筛选本页合同">
          <label className="biz-field">来源<select value={source} onChange={e=>setSource(e.target.value)}><option value="">全部来源</option>{Array.from(new Set(d.items.map(i=>i.source).filter(Boolean)),v=><option key={v} value={v}>{v}</option>)}</select></label>
          <label className="biz-field money-wide">学生姓名 / 项目<input type="search" placeholder="合同编号、姓名、网名、院校专业或项目" value={keyword} onChange={e=>setKeyword(e.target.value)}/></label>
          <label className="biz-field">签约月份<input type="month" value={month} onChange={e=>setMonth(e.target.value)}/></label>
          <label className="biz-field">收款状态<select value={status} onChange={e=>setStatus(e.target.value)}><option value="">全部状态</option>{Object.entries(statuses).map(([key,label])=><option key={key} value={key}>{label}</option>)}</select></label>
          <button type="button" className="text-action" onClick={()=>{setSource('');setStatus('');setMonth('');setKeyword('');}}>重置筛选</button>
        </div>
        <Panel title={receipts?'合同收款与学生成本台账':'本部门签约合同'} actions={<>
          {receipts&&current&&<span className="money-selection">已选中 {current.customerName} · {current.project}　选择学生姓名切换上方汇总</span>}
          <PageLink to="/finance/ledgers?scope=student">学生个人账本</PageLink>
        </>}>
          {rows.length?<Grid heads={['签约学员','来源','项目','合同应收 / 签约日','收款状态','合同文件','学员成本','操作']}>{rows.map(i=><tr key={i.id} data-selected={receipts&&current?.id===i.id}>
            <th scope="row" className="money-copy">{receipts?<button type="button" className="text-action" onClick={()=>setSelected(i.id)} aria-pressed={current?.id===i.id}>{i.customerName}</button>:<PageLink to={'/finance/contract-intakes/'+i.id}>{i.customerName}</PageLink>}<small className="money-note">{i.schoolMajor}</small></th>
            <td className="money-copy">{i.source || '—'}</td><td className="money-copy">{i.project}<small className="money-note">{i.contractNumber}</small></td>
            <td className="money-value">{amountText(i.currency,i.amount)}<small className="money-note"><time dateTime={i.signedOn}>{i.signedOn}</time></small></td>
            <td><Status state={i.receiptStatus}>{statuses[i.receiptStatus]}</Status></td>
            <td><DownloadFile id={i.originalFileRef}>下载合同原件</DownloadFile></td>
            <td>{receipts?<button className="text-action" type="button" onClick={()=>{setSelected(i.id);setDetail(i.id);}}>成本与应付明细</button>:<PageLink to={'/finance/ledgers?scope=student&resource='+i.studentId}>成本与应付明细</PageLink>}</td>
            <td><PageLink to={'/finance/receipts/'+i.contractId}>查看合同收款</PageLink>{receipts&&<><br/><PageLink to={'/finance/contract-intakes/'+i.id}>合同交接</PageLink></>}</td>
          </tr>)}</Grid>:<None>{d.items.length?'本页没有符合条件的合同。':'暂未收到签约收款交接单。'}</None>}
          <Pager cursor={cursor} next={d.nextCursor} onChange={value=>{setSource('');setSelected(undefined);setCursor(value);}}/>
        </Panel>
      </>;
    }}</QueryState>
  </div>;
}
export function Intake({id}:{id:string}) {
  const q=useMoneyQuery(['intake',id],async(api,signal)=>dataOrThrow(await api.GET('/finance/contract-intakes/{id}',{signal,params:{path:{id}}})));
  return <><PageTitle eyebrow="合同交接" title="收款交接详情"><PageLink to="/finance/contract-intakes">返回交接列表</PageLink></PageTitle><QueryState query={q}>{i=><Panel title={i.customerName+' · '+i.project} actions={<PageLink to={'/finance/receipts/'+i.contractId}>查看合同收款</PageLink>}><Facts rows={[
    ['合同编号',i.contractNumber ?? i.contractId],['签约日',i.signedOn],['合同应收',`${i.currency} ${i.amount}`],['收款状态',<Status state={i.receiptStatus}>{statuses[i.receiptStatus]}</Status>],['合同原件',<DownloadFile id={i.originalFileRef}>下载合同原件</DownloadFile>],['学员档案',<PageLink to={'/students/'+i.studentId+'/360'}>{i.customerName}的学生档案</PageLink>],['学员成本',<PageLink to={'/finance/ledgers?scope=student&resource='+i.studentId}>查看学生个人账本</PageLink>],['网名',i.nickname],['来源',i.source],['院校与专业',i.schoolMajor],['销售标识',i.salesId],['老师标识',i.teacherId]
  ]}/>
    {i.collection && <section><h3>销售提交的收款信息 · 待财务核对</h3>
      <Facts rows={[[ '收款账户', i.collection.accountType],['收款公司',i.collection.company],['私户补充',i.collection.privateNote||'无'],
        ['收款凭证',<DownloadFile id={i.collection.evidenceId}>{i.evidenceName||'查看收款凭证'}</DownloadFile>]]}/>
      <Grid heads={['收款时间 / 待收日期','销售填报金额','状态']}>{i.collection.installments.map((r,n)=><tr key={n}><td>{r.time.replace('T',' ')}</td><td>{i.currency} {r.amount}</td><td>{r.received?'已收':'待收款'}</td></tr>)}</Grid>
      <p>核实到账后请在合同收款中登记，已入账款项请勿重复登记。</p>
    </section>}
    {i.template && <SignedTerms template={i.template}/>}
  </Panel>}</QueryState></>;
}
function ReceiptForm({contractId,balance,reload}:{contractId:string;balance?:Schema['B4ReceiptList'];reload:()=>Promise<boolean>}) {
  const {api,session}=useWorkspace(); const refresh=useRefresh(); const [evidence,setEvidence]=useState<Schema['FileView']|null>(null);
  const [generation,setGeneration]=useState(0); const [rechecking,setRechecking]=useState(false); const [locked,setLocked]=useState(false);
  const attempt=useRef<{signature:string;key:string}|null>(null);
  const mutation=useMutation({mutationFn:async(body:Schema['B4ReceiptInput'])=>dataOrThrow(await api.POST('/finance/contracts/{id}/receipts',{params:{path:{id:contractId}},body})),onSuccess:()=>{void refresh();},onError:()=>{setLocked(true);}});
  function submit(e:FormEvent<HTMLFormElement>) {
    e.preventDefault(); if(!evidence||locked||mutation.isPending||mutation.isSuccess)return;
    const d=new FormData(e.currentTarget);const val=(key:string)=>String(d.get(key)??'').trim();const accountType=val('accountType'); if(accountType!=='public'&&accountType!=='private')return;
    const payload:Omit<Schema['B4ReceiptInput'],'key'>={amount:val('amount'),receivedOn:val('receivedOn'),...(val('dueOn')?{dueOn:val('dueOn')} :{}),company:val('company'),accountType,evidenceId:evidence.id};
    const signature=JSON.stringify(payload);
    if(attempt.current?.signature!==signature)attempt.current={signature,key:attempt.current?crypto.randomUUID():val('retryKey')||crypto.randomUUID()};
    mutation.mutate({...payload,key:attempt.current.key});
  }
  if(!balance)return null;
  if(mutation.data) {const r=mutation.data;return <Panel title="收款登记回执"><p role="status">已登记 {r.currency} {r.amount}。收款编号：{r.id}</p><Facts rows={[["合同累计实收",r.received],["合同未收",r.outstanding],["实际收款日",r.receivedOn],["所属公司",r.company]]}/><button className="button outline" onClick={()=>{attempt.current=null;setEvidence(null);setGeneration(v=>v+1);mutation.reset();}}>返回收款登记</button></Panel>;}
  const settled=/^0+(\.0+)?$/.test(balance.outstanding);
  return <Panel title="登记实际收款"><Notice tone="info">仅登记已到账款项，不发起转账。未收齐时须填余款到期日；登记后金额和凭证不能在此覆盖。</Notice>
    {settled && <p role="status">合同已收齐。</p>}
    {(!settled||mutation.isError)&&<form onSubmit={submit} key={generation}><fieldset disabled={mutation.isPending||locked} className="biz-fields"><legend>到账信息</legend>
      <label className="biz-field">实收金额<input required name="amount" inputMode="decimal" pattern={moneyPattern} title="输入正数，最多四位小数"/></label>
      <label className="biz-field">实际收款日<input required type="date" name="receivedOn"/></label><label className="biz-field">余款到期日<input type="date" name="dueOn"/></label>
      <label className="biz-field">款项存放地<select required name="accountType" defaultValue=""><option disabled value="">请选择</option><option value="public">公户</option><option value="private">私户</option></select></label><label className="biz-field">所属公司<input required name="company" maxLength={128}/></label>
      <details><summary>已有登记业务键</summary><p>首次登记可留空，由系统生成。恢复同一笔未确认的登记时，可提供原键；金额、日期、存放地和已确认凭证必须一致。</p><label className="biz-field">登记业务键<input name="retryKey" maxLength={128} readOnly={!!attempt.current} defaultValue={attempt.current?.key}/></label></details>
      <PrivateUpload key={generation} purpose="finance_evidence" resourceId={session.userId} onReady={setEvidence} label="收款凭证" disabled={mutation.isPending||locked}/>
      <button className="biz-primary" disabled={!evidence||settled} type="submit">{mutation.isPending?'正在登记…':'登记收款'}</button></fieldset></form>}
    {mutation.isError&&<><Failure error={mutation.error}/><p>本次登记业务键：{mutation.variables?.key}。请先重新读取余额和记录。若已登记，不要另建同一笔；核对后可使用原键和原凭证查询登记结果。</p>{locked?<button type="button" className="button outline" disabled={rechecking} onClick={async()=>{setRechecking(true);try{if(await reload())setLocked(false);}finally{setRechecking(false);}}}>重新核对余额与记录</button>:<button type="button" className="button outline" onClick={()=>{if(mutation.variables)mutation.mutate(mutation.variables);}}>按原业务键重取回执</button>}</>}
  </Panel>;
}
export function Receipts({id}:{id:string}) {
  const [cursor,setCursor]=useListCursor();
  const q=useMoneyQuery(['receipts',id,cursor],async(api,signal)=>dataOrThrow(await api.GET('/finance/contracts/{id}/receipts',{signal,params:{path:{id},query:{cursor,limit}}})));
  return <><PageTitle title="合同收款"><PageLink to="/finance/receipts">返回合同选择</PageLink></PageTitle><QueryState query={q}>{d=><>
    <Metrics items={[
      {label:'合同应收',value:`${d.currency} ${d.receivable}`,note:'按签约合同统计'},
      {label:'累计实收',value:`${d.currency} ${d.received}`,note:'已登记到账金额',tone:'green'},
      {label:'未收余额',value:`${d.currency} ${d.outstanding}`,note:d.dueOn?`余款到期日 ${d.dueOn}`:'未提供余款到期日',tone:'amber'},
    ]}/>
    <div className="money-payment"><span className="biz-note">合同编号：{d.contractId}</span><PaymentProgress balance={d}/></div>
    <div className="account-list"><Panel title="实际到账记录" actions={<span className="biz-note">本页 {Math.min(d.items.length,size)} 笔 · {d.currency}</span>}>
      {d.items.length?<Grid heads={['实际收款日','实收金额','款项存放地','所属公司','余款到期日','收款凭证']}>{d.items.slice(0,size).map(r=><tr key={r.id}>
        <th scope="row"><time dateTime={r.receivedOn}>{r.receivedOn}</time></th><td className="money-value">{r.currency} {r.amount}</td>
        <td>{r.accountType==='public'?'公户':'私户'}</td><td className="money-copy">{r.company}</td><td>{r.dueOn??'未提供'}</td>
        <td><DownloadFile id={r.evidenceId}>下载收款凭证</DownloadFile><details><summary>收款编号</summary>{r.id}</details></td>
      </tr>)}</Grid>:<None>本页没有收款记录。</None>}
      <Pager next={nextKey(d.items,r=>r.id)} cursor={cursor} onChange={setCursor}/>
    </Panel></div>
    </>}</QueryState><ReceiptForm key={id} contractId={id} balance={q.isSuccess?q.data:undefined} reload={async()=>!(await q.refetch()).isError}/></>;
}
