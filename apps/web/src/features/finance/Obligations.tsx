import { useMutation } from '@tanstack/react-query';
import { useRouterState } from '@tanstack/react-router';
import { useState, type FormEvent } from 'react';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { Failure } from '../../ui/Feedback';
import { ClaimEvidence, Facts, Grid, limit, moneyPattern, nextKey, None, size, stateLabel, useListCursor, useMoneyQuery, useRefresh, uuidPattern, type Schema } from './shared';
import { OwnExpenses } from './OwnExpenses';
import { MoneyDialog, Status } from './Presentation';
import { Notice } from '../../ui/Design';
import { categoryName } from '../payroll/data';
import { amountText, approved, payeeLabel, studentLabel } from '../payroll/display';
import './accounts.css';

type Kind='expense'|'patent';
function SourcePicker({kind,onSelect}:{kind:Kind;onSelect:(s:Schema['B4Source']|undefined)=>void}) {
  const [cursor,setCursor]=useListCursor('sourcesAfter');
  const q=useMoneyQuery(['claim-sources',cursor],async(api,signal)=>dataOrThrow(await api.GET('/finance/claim-sources',{signal,params:{query:{limit,cursor}}})));
  return <Panel title={kind==='patent'?'未申报的专利代理义务':'已批准且未申报的支出预算'}><QueryState query={q}>{d=>{const rows=d.items.slice(0,size).filter(s=>s.kind===kind);
    const next=nextKey(d.items,s=>s.id);
    return <>{rows.length?<label className="biz-field">{kind==='patent'?'选择代理费来源':'选择预算'}<select value="" onChange={e=>onSelect(rows.find(x=>x.id===e.target.value))}><option value="">请选择</option>{rows.map(s=><option key={s.id} value={s.id}>{s.description} · {categoryName(s.category)} · {s.occurredOn} · {s.currency} {s.basis}</option>)}</select></label>:<None>本批授权来源没有{kind==='expense'?'其他支出预算':'专利代理费'}。{next?'可继续查看下一批。':'请核对批准事项与申报记录。'}</None>}<Pager cursor={cursor} next={next} onChange={setCursor}/></>;
  }}</QueryState></Panel>;
}
function Channels() {
  const [month,setMonth] = useState(() => {
    const now = new Date();
    return `${now.getFullYear()}-${String(now.getMonth()+1).padStart(2,'0')}`;
  });
  const [category,setCategory] = useState('');
  return <>
    <div className="biz-toolbar account-filters">
      <label className="biz-field">结算月份<input type="month" value={month} onChange={e=>setMonth(e.target.value)}/></label>
      <label className="biz-field">合作类别<select value={category} onChange={e=>setCategory(e.target.value)}>
        <option value="">渠道与博主</option><option value="channel">渠道</option><option value="blogger">博主</option>
      </select></label>
      <PageLink className="money-tail" to="/finance/categories">核对费用来源</PageLink>
    </div>
    {month ? <ChannelRows key={month} month={month} category={category}/> : <None>请选择结算月份。</None>}
  </>;
}
function ChannelRows({month,category}:{month:string;category:string}) {
  const [cursor,setCursor] = useState<string>();
  const q = useMoneyQuery(['fee-sources',month,cursor],async(api,signal)=>
    dataOrThrow(await api.GET('/finance/fee-sources',{signal,params:{query:{month,cursor,limit:size}}})));
  return <Panel title="渠道宣发 · 博主合作" actions={<span className="biz-note">{month} / 按结算月</span>}>
    <QueryState query={q}>{d=>{
      const rows = d.items.filter(r=>(r.category==='channel'||r.category==='blogger')&&(!category||r.category===category));
      return <>
        {rows.length ? <Grid heads={['合作类别 / 收款人','关联合同','规则版本','费用','已付','未付','学生归属']}>
          {rows.map(r=><tr key={r.id}>
            <th scope="row">{r.category==='channel'?'渠道':'博主'}<small className="money-note" title={r.payeeId}>收款人编号 {r.payeeId.slice(0,8)}</small></th>
            <td><PageLink to={'/finance/receipts/'+r.contractId}>合同收款</PageLink><small className="money-note" title={r.contractId}>编号 {r.contractId.slice(0,8)}</small></td>
            <td>{r.ruleVersion}</td><td className="money-value">{amountText(r.currency,r.total)}</td><td>{r.paid}</td><td>{r.unpaid}</td>
            <td><PageLink to={'/finance/ledgers?scope=student&resource='+r.studentId+'&month='+month}>学生个人账本</PageLink></td>
          </tr>)}
        </Grid> : <None>本页费用来源中没有符合条件的渠道或博主合作。</None>}
        <Pager cursor={cursor} next={d.nextCursor} onChange={setCursor}/>
      </>;
    }}</QueryState>
    <p className="biz-note">按本部门费用来源逐页筛选。未付款不计入现金支出，实际发放以结算记录为准。</p>
  </Panel>;
}
function Registered({kind,add}:{kind:Kind;add:()=>void}) {
  const [cursor,setCursor]=useListCursor('claimsAfter');
  const [month,setMonth]=useState(''), [keyword,setKeyword]=useState(''), [state,setState]=useState('');
  const [book,setBook]=useState('');
  const {session}=useWorkspace();
  const q=useMoneyQuery(['claims',cursor,month],async(api,signal)=>dataOrThrow(await api.GET('/finance/claims',{signal,params:{query:{cursor,limit,month:month||undefined}}})));
  const patent = kind==='patent';
  const heads=['发生日',patent?'专利类型 / 名称':'类别 / 对方',patent?'学员 / 代理收款人':'支出说明','费用','已付 / 未付',patent?'缴纳情况':'核验 / 结算','材料与凭证'];
  return <>
    <div className="biz-toolbar account-filters" role="search" aria-label="筛选本页费用">
      <label className="biz-field money-wide">搜索本页<input type="search" placeholder={patent?'专利名称、学员 ID 或说明':'类别、收款人或支出说明'} value={keyword} onChange={e=>setKeyword(e.target.value)}/></label>
      <label className="biz-field">发生月份<input type="month" value={month} onChange={e=>{setBook('');setCursor(undefined);setMonth(e.target.value);}}/></label>
      <label className="biz-field">状态<select value={state} onChange={e=>setState(e.target.value)}>
        <option value="">全部状态</option>{['draft','pending','verified','settling','settled','rejected'].map(s=><option value={s} key={s}>{stateLabel(s)}</option>)}
      </select></label>
      <button type="button" className="text-action" onClick={()=>{setCursor(undefined);setBook('');setState('');setMonth('');setKeyword('');}}>重置</button>
      <button type="button" className="biz-primary money-tail" aria-haspopup="dialog" onClick={add}>{patent?'＋ 登记代理费':'增加账本记录'}</button>
    </div>
    <Panel title={patent?'专利费用 · 代理费与缴纳情况':'其他支出 · 部门账本'} actions={<span className="biz-note">{session.departmentName} · {month || '全部期间'}</span>}>
    <QueryState query={q}>{d=>{
      const page=d.items.slice(0,size).filter(c=>c.kind===kind);
      const books=new Set<string>();
      if(!patent)for(const c of page)if(c.origin?.bookId)books.add(c.origin.bookId);
      const term=keyword.trim();
      const rows=page.filter(c=>(!book||book===c.origin?.bookId) && (!state||state===c.state)
        && (!term || [c.category,categoryName(c.category),c.origin?.patentName,c.origin?.name,c.payeeId,c.studentId,c.description].some(value=>value?.includes(term))));
      return <>
        {!patent&&<div className="biz-tabs money-names" role="group" aria-label="本页账本">
          <button type="button" aria-pressed={!book} onClick={()=>setBook('')}>全部账本</button>
          {Array.from(books,id=><button type="button" key={id} title={id} aria-pressed={book===id} onClick={()=>setBook(id)}>账本 {id.slice(0,8)}</button>)}
          <PageLink to="/finance/ledgers">＋ 增设账本</PageLink>
        </div>}
        <Grid heads={heads}>
          {!rows.length && <tr><td colSpan={heads.length} className="account-empty"><None>{page.length?'本页没有匹配记录，请调整类别、月份或状态。':`本批申请暂无${patent?'专利代理费':'其他支出'}，可从已批准来源登记。`}</None></td></tr>}
          {rows.map(c=><tr key={c.id}>
            <th scope="row"><PageLink to={'/finance/reviews/'+c.id}><time dateTime={c.occurredOn}>{c.occurredOn}</time></PageLink></th>
            <td className="money-copy">{patent?c.origin?.patentName||c.description:categoryName(c.category)}
              <small className="money-note" title={c.payeeId}>{patent?c.origin?.patentType||categoryName(c.category):c.origin?.name||payeeLabel(c)}</small>
            </td>
            <td className="money-copy">{patent?<>{c.studentId?<PageLink to={'/students/'+c.studentId+'/360'}>{studentLabel(c)}</PageLink>:'未关联学员'}<small className="money-note" title={c.payeeId}>{payeeLabel(c)}</small></>:c.description}</td>
            <td className="money-value">{amountText(c.currency,c.amount)}{c.direction==='in'?'（退回）':''}</td>
            <td>{approved(c)?`${c.paid} / ${c.unpaid}`:'—'}</td>
            <td><Status state={c.state}>{stateLabel(c.state)}</Status>
              {c.lastPaymentOn&&<small className="money-note">最近付款 {c.lastPaymentOn}</small>}</td>
            <td><PageLink to={'/finance/reviews/'+c.id}>{patent?'查看代理费来源与凭证':'查看来源与凭证'}</PageLink>
              {c.settlementId&&<><br/><PageLink to={'/finance/settlements/'+c.settlementId}>结算明细</PageLink></>}
              <details><summary>批准来源与材料</summary>
                <p>{c.origin?.reference||`来源编号 ${c.sourceId}`}</p>
                <p>收款人编号：{c.payeeId}</p>
                {patent&&<p>{c.origin?.patentId} · {c.description}</p>}
                <p><ClaimEvidence id={c.evidenceId}>查看申报凭证</ClaimEvidence></p>
                {c.allocations.map(a=><p key={a.paymentId}>{a.paidOn} · {c.currency} {a.amount}　<DownloadFile id={a.evidenceId}>查看实付凭证</DownloadFile></p>)}
              </details>
            </td>
          </tr>)}
        </Grid>
        <Pager cursor={cursor} next={nextKey(d.items,c=>c.id)} onChange={c=>{setBook('');setCursor(c);}}/>
      </>;
    }}</QueryState>
  </Panel></>;
}
function Draft({kind,source,onLock,onDone}:{kind:Kind;source?:Schema['B4Source'];onLock:(v:boolean)=>void;onDone:()=>void}) {
  const {api,session}=useWorkspace();const director=session.role==='director';const refresh=useRefresh();
  const [evidence,setEvidence]=useState<Schema['FileView']|null>(null),[amount,setAmount]=useState(''),[description,setDescription]=useState(''),[budget,setBudget]=useState('');
  const create=useMutation({mutationFn:async()=>{
    if(!evidence)throw new Error('需要已确认的凭证');
    const common={evidenceId:evidence.id,description:description.trim()};
    return kind==='expense'?dataOrThrow(await api.POST('/finance/expenses',{body:{...common,budgetId:director?budget.trim():source!.id,amount}})):dataOrThrow(await api.POST('/finance/claims',{body:{...common,kind:'patent',sourceId:source!.id}}));
  },onMutate:()=>onLock(true),onSettled:(_,error)=>{
    onLock(false);
    if(!error||!(error instanceof ApiFailure)||error.status>=500)void refresh();
  }});
  const receipt=create.data;
  if(receipt)return <Panel title="申请回执"><p role="status">{director?'草稿已建立，请在上方本人支出申请中继续办理。':'已建立草稿，请继续送审。'}</p><Facts rows={[["申请编号",receipt.id],["修订号",receipt.revision],["状态",stateLabel(receipt.state)],["来源标识",receipt.sourceId],["核定金额",`${receipt.currency} ${receipt.amount}`]]}/><div className="biz-actions">{!director&&<PageLink to={'/finance/reviews/'+receipt.id}>打开费用申请</PageLink>}<button className="button outline" onClick={onDone}>登记下一笔</button></div></Panel>;
  function submit(e:FormEvent<HTMLFormElement>) {e.preventDefault();if(evidence&&(source||director&&budget.trim())&&!create.isPending)create.mutate();}
  const unknown=create.isError&&(!(create.error instanceof ApiFailure)||create.error.status>=500);
  return <Panel title={kind==='expense'?'支出申请':'专利代理费申请'}>
  {source&&<>
    <strong>{source.description}</strong>
    <Facts rows={[["发生日",source.occurredOn],["费用类别",categoryName(source.category)],["预算金额",`${source.currency??''} ${source.basis}`],["关联学员",studentLabel(source)],["收款人标识",source.payeeId],["来源编号",source.id]]}/>
  </>}
  {director&&<Notice tone="info">使用同部门财务批准件中的预算 ID。负责人不能浏览财务预算目录；本页不授权新增预算或修改额度。</Notice>}
  <PrivateUpload purpose="finance_evidence" resourceId={session.userId} label={kind==='expense'?'支出凭证':'代理费凭证'} onReady={setEvidence} disabled={create.isPending||unknown}/>
  <form onSubmit={submit}><fieldset disabled={create.isPending||unknown} className="biz-fields"><legend>登记信息</legend>
    {director&&<label className="biz-field">批准预算 ID<input required pattern={uuidPattern} value={budget} onChange={e=>setBudget(e.target.value)}/></label>}
    {kind==='expense'&&<label className="biz-field">实际支出金额<input required inputMode="decimal" pattern={moneyPattern} value={amount} onChange={e=>setAmount(e.target.value)}/></label>}
    <label className="biz-field">{kind==='expense'?'支出说明':'代理服务说明'}<textarea required maxLength={2048} value={description} onChange={e=>setDescription(e.target.value)}/></label><button className="biz-primary" disabled={!evidence||!description.trim()||!source&&!director}>{kind==='expense'?'建立支出草稿':'建立代理费草稿'}</button>
  </fieldset></form>{create.isError&&<><Failure error={create.error}/><p>{unknown?(director?'登记结果尚不确定。请刷新页面并在本人支出申请中核对，勿重复登记。':'登记结果尚不确定。请先从授权申请或联系财务核对，勿重复登记。'):'请核对来源是否已申报、金额、当前政策与批准件。'}</p></>}
  </Panel>;
}
export function Obligations({kind}:{kind:Kind}) {
  const {session}=useWorkspace();const [source,setSource]=useState<Schema['B4Source']>();const [generation,setGeneration]=useState(0);
  const [frozen,setFrozen]=useState(false);
  const [adding,setAdding]=useState(false);
  const channelView=useRouterState({select:s=>new URLSearchParams(s.location.searchStr).get('view')==='channels'});
  function done() {
    setSource(undefined); setGeneration(v=>v+1); setFrozen(false); setAdding(false);
  }
  if(session.role==='director') return <>
    <PageTitle title="其他支出登记">逐笔关联批准预算与实际凭证，经独立核验后进入应计账本。</PageTitle>
    <OwnExpenses/>
    <Draft key={generation} kind="expense" onLock={setFrozen} onDone={done}/>
    <PageLink to="/management/operations">返回部门经营</PageLink>
  </>;
  const channels=kind==='expense'&&channelView;
  return <div className="account-list">
    <PageTitle title="渠道专利与其他支出">三类支出统一管理，原始凭证只登记一次，按归属进入学生与部门账本。</PageTitle>
    <nav className="biz-tabs" aria-label="支出类别">
      <PageLink to="/finance/expenses?view=channels" current={channels}>渠道宣发</PageLink>
      <PageLink to="/finance/patent-fees" current={kind==='patent'}>专利代理费</PageLink>
      <PageLink to="/finance/expenses" current={kind==='expense'&&!channels}>其他支出</PageLink>
      <PageLink to="/finance/ledgers">财务账本与增设账本</PageLink>
      <PageLink to="/finance/reviews">费用核验</PageLink>
    </nav>
    {channels ? <Channels/> : <>
      <Registered kind={kind} add={()=>setAdding(true)}/>
      {!adding && <SourcePicker kind={kind} onSelect={s=>{setSource(s);setAdding(!!s);}}/>}
      {adding&&<MoneyDialog layout="compact" title={kind==='expense'?'其他支出 · 增加账本记录':'专利缴费登记'} close={done} locked={frozen}>
        {source ? <Draft key={source.id} kind={kind} source={source} onLock={setFrozen} onDone={done}/> :
          <SourcePicker kind={kind} onSelect={setSource}/>}
      </MoneyDialog>}
    </>}
  </div>;
}
