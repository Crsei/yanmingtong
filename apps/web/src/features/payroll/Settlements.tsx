import { useRef, useState, type FormEvent } from 'react';
import { useLocation } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { DownloadFile, PageLink, Pager, Panel, QueryState } from '../../ui/Business';
import { Empty, Failure } from '../../ui/Feedback';
import { Metrics, Notice } from '../../ui/Design';
import { ClaimEvidence, Grid } from '../finance/shared';
import { minor, MoneyDialog, Status } from '../finance/Presentation';
import { AllocationList, Evidence, Field, PostingResult } from './ClaimView';
import { amountText, approved, payeeLabel, studentLabel, unitsText } from './display';
import { categoryName, claimCategory, claimPath, directionName, kindName, moneyPattern, settlementPath, useClaims, usePosting, useSettlement, type Claim, type FileView, type Payment, type PaymentInput, type Settlement } from './data';

function monthGroup(c: Claim) { return `${c.payeeId}:${c.currency}:${c.direction}`; }
const sections = [['lesson','授课老师'],['fixed','固定劳务人员'],['frontend','前端费用'],['expense','其他支出'],['','全部费用']] as const;
const bookLabels: Record<string,string> = {lesson:'教师个人账本',fixed:'固定劳务人员个人账本',frontend:'前端费用个人账本',expense:'其他支出'};

function usePayeeNames(claims?:Claim[]) {
  const {api,session}=useWorkspace();
  // Match only exact IDs on the authorized personnel page. Unlisted recipients
  // remain identified by number; the expense description is not a person's name.
  return useQuery({
    queryKey:['portal','money',session.bindingId,'settlement-payees'],
    enabled:claims?.some(c=>approved(c) && (c.kind==='fixed' || c.kind==='extra' || (c.kind==='lesson' && !c.lesson?.teacherName))) ?? false,
    queryFn:async({signal})=>{
      const people=dataOrThrow(await api.GET('/management/personnel',{signal,params:{query:{limit:100}}}));
      return new Map(people.items.map(p=>[p.userId,p.name]));
    },
  });
}

function PageBalance({rows}:{rows:Claim[]}) {
  const totals=new Map<string,{currency:string;direction:Claim['direction'];amount:bigint;paid:bigint;unpaid:bigint}>();
  for(const c of rows) {
    const key=`${c.currency}:${c.direction}`;
    const total=totals.get(key) ?? {currency:c.currency,direction:c.direction,amount:0n,paid:0n,unpaid:0n};
    total.amount+=minor(c.amount);
    total.paid+=minor(c.paid);
    total.unpaid+=minor(c.unpaid);
    totals.set(key,total);
  }
  return <div className="pay-subtotals">{Array.from(totals,([key,t])=><div key={key}>
    <span>本页{directionName(t.direction)} · {t.currency}</span><span>应结 <strong>{amountText(t.currency,t.amount)}</strong></span>
    <span>已结 {amountText(t.currency,t.paid)}</span><span>未结 <strong>{amountText(t.currency,t.unpaid)}</strong></span>
  </div>)}</div>;
}

function Basis({claim:c}:{claim:Claim}) {
  if(c.lesson) return <>{unitsText(c.units)} 课时 × {c.unitRate}<small className="money-note">{c.lesson.minutes} 分钟</small></>;
  if(!c.origin) return <>—</>;
  return <>{c.origin.basis}{c.kind==='frontend' && ` / ${c.origin.rate}`}</>;
}

export function Settlements() {
  const {api,session} = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [group, setGroup] = useState('');
  const [kind,setKind] = useState('');
  const [keyword,setKeyword] = useState('');
  const [category,setCategory] = useState('');
  const [stage,setStage] = useState('');
  const [period,setPeriod] = useState('');
  const [month, setMonth] = useState('');
  const [created, setCreated] = useState<Settlement | null>(null);
  const monthInput = useRef<HTMLInputElement>(null);
  const q = useClaims(false, cursor, period || undefined);
  const people=usePayeeNames(q.data?.items);
  const payee=(c:Claim)=>people.data?.get(c.payeeId) || payeeLabel(c);
  const action = usePosting();
  function create(e: FormEvent, rows: Claim[]) {
    e.preventDefault();
    const chosen = rows.find(c=>c.state==='verified' && !c.settlementId && monthGroup(c)===group);
    if (!chosen || !month || action.uncertain || action.busy) return;
    const {currency, payeeId, direction} = chosen;
    void action.post(async () => dataOrThrow(await api.POST('/finance/settlements', {body:{month,currency,payeeId,direction}})), s=>{setCreated(s); setGroup('');});
  }
  const locked = action.busy || action.uncertain;
  return <>
    <nav className="biz-tabs pay-kinds" aria-label="月度结算与账本">
      <div role="group" aria-label="筛选本页结算类型" className="biz-tabs">{sections.map(([key,label])=>
        <button key={key} type="button" disabled={locked} aria-pressed={kind===key} onClick={()=>{setKind(key);setGroup('');setCategory('');}}>{label}</button>)}</div>
      <PageLink to="/finance/ledgers">部门账本</PageLink>
      <PageLink to="/finance/ledgers?scope=teacher">老师个人账本</PageLink>
      <PageLink to="/finance/ledgers?scope=student">学生个人账本</PageLink>
      <PageLink to="/finance/expenses">其他支出登记</PageLink>
      <PageLink to="/finance/patent-fees">专利代理费</PageLink>
    </nav>
    <div className="pay-filters">
      <span className="pay-dept" title={session.departmentName}>部门：{session.departmentName}</span>
      <Field label="发生月份"><input type="month" value={period} disabled={locked} onChange={e=>{setPeriod(e.target.value);setCursor(undefined);setGroup('');setCategory('');}}/></Field>
      <Field label="结算状态"><select value={stage} onChange={e=>{setStage(e.target.value);setGroup('');}}>
        <option value="">全部</option><option value="verified">待归集</option><option value="settling">待结算</option><option value="settled">已结算</option>
      </select></Field>
      {kind==='frontend' && <Field label="渠道"><select value={category} onChange={e=>{setCategory(e.target.value);setGroup('');}}>
        <option value="">全部</option>
        {Array.from(new Set(q.data?.items.filter(c=>c.kind===kind).map(c=>c.category)),v=><option key={v} value={v}>{categoryName(v)}</option>)}
      </select></Field>}
      <input aria-label="搜索本页费用" type="search" value={keyword} placeholder="姓名、收款标识、学生或内容" onChange={e=>{setKeyword(e.target.value);setGroup('');}}/>
      {(period || keyword || category || group || stage || cursor) && <button type="button" disabled={locked} className="text-action" onClick={()=>{setPeriod('');setKeyword('');setGroup('');setCategory('');setStage('');setCursor(undefined);}}>重置筛选</button>}
    </div>
    {people.isError && <Failure error={people.error} retry={()=>void people.refetch()}/>}
    {created && <Panel title="已生成月结单"><div className="page-heading"><span role="status">{created.month} · {created.lines.length} 条费用 · {amountText(created.currency,created.total)}</span><PageLink to={`${settlementPath(created.id)}?payment=1`}>查看月结单</PageLink></div></Panel>}
    <QueryState query={q}>{p => {
      const term=keyword.trim();
      const rows=p.items.filter(c=>approved(c) && (!kind || c.kind===kind) && (!stage || c.state===stage) && (!category || c.category===category) &&
        (!term || payee(c).includes(term) || c.payeeId.includes(term) || c.studentId?.includes(term) || c.lesson?.studentName?.includes(term) || c.description.includes(term) || c.origin?.name.includes(term)));
      const groups=new Map<string,Claim>();
      for (const c of rows) {
        const key=monthGroup(c);
        if (!groups.has(key) || c.lesson?.teacherName) groups.set(key,c);
      }
      const selected=groups.get(group);
      const visible=selected ? rows.filter(c=>monthGroup(c)===group) : rows;
      const eligible=visible.filter(c=>c.state==='verified' && !c.settlementId);
      const teacher=kind==='lesson', fixed=kind==='fixed', frontend=kind==='frontend', expense=kind==='expense';
      const heads=[fixed?'部门 / 人员':expense?'日期 / 对方':'月份 / 学生',frontend?'项目 / 班型':expense?'支出说明':'内容',frontend?'计提基数 / 费率':fixed||expense?'批准额度':teacher?'课时 / 单价':'核算依据',frontend?'应结前端费':'应结','已结','未结','确认','报账文件','时间'];
      return <>
        {groups.size>0 && <div className="biz-tabs pay-recipients" role="group" aria-label="本页收款对象">
          <button type="button" aria-pressed={!selected} onClick={()=>setGroup('')}>全部</button>
          {Array.from(groups,([key,c])=><button key={key} type="button" aria-pressed={group===key} title={`${c.payeeId} · ${c.currency} · ${directionName(c.direction)}`} onClick={()=>setGroup(key)}>
            {payee(c)}{(c.currency!=='CNY' || c.direction==='in') && ` · ${c.currency} ${directionName(c.direction)}`}
          </button>)}
        </div>}
        <section className="panel pay-book">
          <div className="panel-heading"><h2>{bookLabels[kind]??'月度结算明细'}{selected && ` · ${payee(selected)}`}</h2>
            <span className="biz-note">本页已核验 {visible.length} 条 · 可归集 {eligible.length} 条</span>
          </div>
          <Grid heads={heads}>
            {!visible.length && <tr><td colSpan={heads.length} className="pay-no-match"><Empty title="本页没有匹配的已核验费用">请调整发生月份、对象或切换记录页。</Empty></td></tr>}
            {visible.map(c=><tr key={c.id} data-selected={!!selected && !c.settlementId && c.occurredOn.startsWith(month) && !!month}>
              <th scope="row" className="money-copy"><PageLink to={claimPath(false,c.id)}>{fixed?session.departmentName:expense?c.occurredOn:c.occurredOn.slice(0,7)}</PageLink>
                <small className="money-note">{fixed || expense || !c.studentId?payee(c):studentLabel(c)}</small></th>
              <td className="money-copy">{c.description}<small className="money-note">{kindName(c.kind)} · {claimCategory(c)}{!selected && !fixed && !expense && c.studentId && ` · ${payee(c)}`}</small></td>
              <td><Basis claim={c}/></td>
              <td>{amountText(c.currency,c.amount)}{c.direction==='in' && '（退回）'}</td><td>{c.paid}</td><td>{c.unpaid}</td>
              <td>{c.settlementId ? <PageLink to={settlementPath(c.settlementId)}>{c.state==='settled'?'已结算':'查看月结单'}</PageLink>
                : <button type="button" className="text-action" disabled={locked} onClick={()=>{
                  setGroup(monthGroup(c));
                  setMonth(c.occurredOn.slice(0,7));
                  monthInput.current?.focus();
                }}>选择归集</button>}</td>
              <td><ClaimEvidence id={c.evidenceId}>查看报账凭证</ClaimEvidence></td>
              <td><time dateTime={c.lastPaymentOn??c.occurredOn}>{c.lastPaymentOn??c.occurredOn}</time><small className="money-note">{c.lastPaymentOn?'最近付款':'发生日'}</small></td>
            </tr>)}
          </Grid>
          {visible.length>0 && <PageBalance rows={visible}/>}
          <Pager cursor={cursor} next={p.next} onChange={v=>{setGroup('');setCategory('');setCursor(v);}}/>
          <div className="biz-actions">
            <PageLink to="/finance/reviews">查看财务核验 →</PageLink>
            {teacher && <PageLink to={`/finance/ledgers?scope=teacher${selected?`&resource=${encodeURIComponent(selected.payeeId)}`:''}${period?`&month=${period}`:''}`}>教师账本 →</PageLink>}
            {kind==='expense' && <PageLink to="/finance/expenses">登记其他支出 →</PageLink>}
          </div>
        </section>
        <Panel title="归集已核验费用">
          <form className="biz-toolbar" onSubmit={e=>create(e,eligible)}>
            <label className="biz-field money-wide">结算对象<select required value={selected?group:''} onChange={e=>setGroup(e.target.value)} disabled={locked}>
              <option value="">选择本页已核验的收款对象与币种</option>
              {Array.from(groups,([key,c])=><option key={key} value={key}>{payee(c)} · {c.currency} · {directionName(c.direction)} · {c.description} · 编号 {c.payeeId}</option>)}
            </select></label>
            <Field label="结算月份"><input ref={monthInput} type="month" required value={month} onChange={e=>setMonth(e.target.value)} disabled={locked}/></Field>
            <button className="biz-primary" disabled={!selected || !eligible.length || !month || locked}>生成月结单</button>
          </form>
          <Notice>{!eligible.length && '本页所选范围没有未入单的已核验费用。'}列表仅用于查找结算对象。系统按结算月份与跨月政策，归集同部门、收款对象、币种和方向的费用，不限于当前类型或列表页。</Notice>
          <PostingResult action={action}/>
        </Panel>
      </>;
    }}</QueryState>
  </>;
}

function PaymentLine({claim:c}:{claim:Claim}) {
  const proof=c.reviews.find(r=>r.revision===c.revision && r.decision==='verify')?.evidenceId;
  return <article className="pay-line">
    <div className="page-heading"><strong>{kindName(c.kind)} · {claimCategory(c)}</strong><time dateTime={c.occurredOn}>{c.occurredOn}</time></div>
    <div>{c.description}</div>
    {c.studentId && <div>{studentLabel(c)}</div>}
    {c.lesson && <div>{c.lesson.minutes} 分钟 · {unitsText(c.units)} 课时 × {amountText(c.currency,c.unitRate)}</div>}
    {c.origin && <div>{c.kind==='frontend'?`计提基数 / 费率：${c.origin.basis} / ${c.origin.rate}`:`批准额度：${c.currency} ${c.origin.basis}`}</div>}
    <div className="pay-proofs">
      {c.evidenceId ? <DownloadFile id={c.evidenceId}>查看申报凭证</DownloadFile> : '申报凭证未提供'}
      {proof && <DownloadFile id={proof}>查看核验凭证</DownloadFile>}
      <span>未付 {amountText(c.currency,c.unpaid)}</span>
    </div>
  </article>;
}

function PaymentForm({statement: s,recipient}: {statement: Settlement;recipient:string}) {
  const {api,session} = useWorkspace();
  const search = useLocation({select:location=>location.searchStr});
  const [open,setOpen] = useState(()=>new URLSearchParams(search).get('payment')==='1');
  const [key, setKey] = useState('');
  const [amount,setAmount] = useState('');
  const [paidOn,setPaidOn] = useState('');
  const [file,setFile] = useState<FileView | null>(null);
  const [receipt,setReceipt] = useState<Payment | null>(null);
  const [locked, setLocked] = useState<PaymentInput | null>(null);
  const [verifiedRead,setVerifiedRead] = useState(false);
  const [validation,setValidation] = useState('');
  const [uploadKey,setUploadKey] = useState(0);
  // A transport failure must retain the *original* key, proof, date and amount.
  const submitted = useRef(new Map<string,PaymentInput>());
  const action = usePosting();
  const disabled = action.busy || action.uncertain || !!locked || !!receipt;
  const outstanding = minor(s.unpaid);
  const payable = outstanding>0n && s.payeeId!==session.userId;
  async function send(body: PaymentInput) {
    setValidation(''); setLocked(body); setVerifiedRead(false);
    await action.post(async () => dataOrThrow(await api.POST('/finance/settlements/{id}/payments',{params:{path:{id:s.id}},body})), p=>{setReceipt(p); setLocked(null);});
  }
  function submit(e: FormEvent) {
    e.preventDefault();
    if (!payable || disabled || !file) return;
    const units = /^\d{1,18}(\.\d{1,4})?$/.test(amount) ? minor(amount) : 0n;
    if (units<=0n || units>outstanding) {setValidation('实付金额必须大于零且不超过该单未付金额。'); return;}
    const body = {key:key.trim(),amount,paidOn,evidenceId:file.id};
    if (!body.key) {setValidation('请输入原始业务流水号。'); return;}
    const previous = submitted.current.get(body.key);
    if (previous && (previous.amount!==body.amount || previous.evidenceId!==body.evidenceId || previous.paidOn!==body.paidOn)) {setValidation('不可用同一业务流水号修改金额、日期或凭证。请核对原始业务。'); return;}
    submitted.current.set(body.key,body);
    void send(body);
  }
  function newPayment() {
    setLocked(null); setReceipt(null); setVerifiedRead(false); setFile(null); setPaidOn(''); setAmount(''); setKey(''); setValidation(''); setUploadKey(v=>v+1);
  }
  const title = `${s.month} · 确认结算`;
  const canOpen = payable || !!locked || !!receipt;
  return <Panel title={title} actions={<Status state={outstanding===0n?'settled':'settling'}>{outstanding===0n?'已结算':'实付登记'}</Status>}>
    {s.payeeId===session.userId && <Notice tone="warning">不能登记付给自己的款项。</Notice>}
    {outstanding===0n && <Notice tone="success">结算完成：已付 {s.currency} {s.paid}，该单未付金额为零。</Notice>}
    {canOpen && <><div className="page-heading"><span>收款人：{recipient}</span>
      <button type="button" className="biz-primary" aria-haspopup="dialog" onClick={()=>setOpen(true)}>
        {receipt?'查看实付回执':locked?'核对付款结果':`确认结算 · ${amountText(s.currency,s.unpaid)}`}
      </button></div>
    {open && <MoneyDialog layout="compact" title={title} locked={action.busy} close={()=>{setOpen(false);setFile(null);}}>
    {(payable || !!locked) && !receipt && <form className="pay-payment" onSubmit={submit}>
      <div className="page-heading pay-parties"><strong>{recipient}</strong><span>{s.lines.length} 条已核验费用 · {directionName(s.direction)}</span></div>
      <div className="pay-lines">{s.lines.map(c=><PaymentLine key={c.id} claim={c}/>)}</div>
      <div className="page-heading pay-due"><span>本次可结算</span><strong>{amountText(s.currency,s.unpaid)}</strong></div>
      <Field label="原始业务流水号"><input required maxLength={128} value={key} onChange={e=>setKey(e.target.value)} disabled={disabled} placeholder="同一笔实际付款始终使用同一流水号"/></Field>
      <div className="biz-fields">
        <Field label="实际付款日期"><input type="date" required value={paidOn} onChange={e=>setPaidOn(e.target.value)} disabled={disabled}/></Field>
        <Field label="实付金额"><input required inputMode="decimal" pattern={moneyPattern} value={amount} onChange={e=>setAmount(e.target.value)} disabled={disabled} placeholder={s.currency}/></Field>
      </div>
      <Evidence key={uploadKey} label="实付凭证" set={setFile} disabled={disabled}/>
      <div className="page-heading"><p className="biz-note">收款人编号：{s.payeeId}<br/>仅登记已发生的{directionName(s.direction)}，不发起银行交易。部分支付与跨月分摊以批准政策为准。</p>
        <button className="biz-primary" disabled={disabled || !file || !payable}>登记实付</button>
      </div>
    </form>}
    {validation && <p role="alert">{validation}</p>}{action.error && <p role="alert" className="error-panel">{action.error}</p>}
    {locked && !receipt && !action.busy && (action.uncertain ? <button type="button" className="button outline" onClick={async ()=>{if (await action.reconcile()) setVerifiedRead(true);}}>回读月结单与分摊</button> : verifiedRead ? <><p>请对照上方分摊。若仍需取回登记回执，只能原样重发原业务流水号 {locked.key}。</p><button type="button" className="button outline" onClick={()=>void send(locked)}>按原流水号取回回执</button></> : <button type="button" className="button outline" onClick={async ()=>{if (await action.reconcile()) newPayment();}}>核对月结单后重新填写</button>)}
    {receipt && <div role="status">
      <h3>实付登记回执</h3>
      <dl className="pay-facts"><dt>付款记录</dt><dd>{receipt.id}</dd><dt>业务流水号</dt><dd>{key}</dd><dt>实付</dt><dd>{receipt.paidOn} · {amountText(s.currency,receipt.amount)}</dd><dt>凭证</dt><dd><DownloadFile id={receipt.evidenceId}>查看实付凭证</DownloadFile></dd></dl>
      <Notice tone="success">已登记 {amountText(s.currency,receipt.amount)}。{s.lines.some(c=>c.allocations.some(a=>a.paymentId===receipt.id)) && `本单已付 ${amountText(s.currency,s.paid)}，未付 ${amountText(s.currency,s.unpaid)}。`}</Notice>
      {payable && <button type="button" className="button outline" disabled={action.busy} onClick={newPayment}>登记另一笔实际付款</button>}
    </div>}
    </MoneyDialog>}</>}
  </Panel>;
}
export function SettlementDetail({id}: {id:string}) {
  const q = useSettlement(id);
  const people=usePayeeNames(q.data?.lines);
  return <><PageLink to="/finance/settlements">返回月度结算</PageLink>
    {people.isError && <Failure error={people.error} retry={()=>void people.refetch()}/>}
    <QueryState query={q}>{s=>{
      const teacher=s.lines.find(c=>c.lesson?.teacherId===s.payeeId && c.lesson.teacherName)?.lesson?.teacherName;
      const recipient=teacher || people.data?.get(s.payeeId) || `收款人编号 ${s.payeeId.slice(0,8)}`;
      return <>
      <Metrics items={[
        {label:'应付总额',value:`${s.currency} ${s.total}`,note:`${s.month} · ${directionName(s.direction)}月结单`},
        {label:'已付',value:`${s.currency} ${s.paid}`,tone:'green'},
        {label:'未付',value:`${s.currency} ${s.unpaid}`,tone:'amber'},
      ]}/>
      <Panel title="归集明细与逐笔分摊">
        <p className="biz-note">单号：{s.id} · 收款对象：{recipient} · 收款人编号：{s.payeeId}</p>
        <Grid heads={['日期 / 内容','类别','核算依据','应付','已付','未付','报账文件','操作']}>{s.lines.map(c=>
          <tr key={c.id}><th className="money-copy" scope="row">{c.occurredOn}<small className="money-note">{c.description}</small></th>
            <td>{kindName(c.kind)} · {claimCategory(c)}</td><td><Basis claim={c}/></td>
            <td>{c.amount}</td><td>{c.paid}</td><td>{c.unpaid}</td><td><ClaimEvidence id={c.evidenceId}>查看报账凭证</ClaimEvidence></td>
            <td><PageLink to={claimPath(false,c.id)}>查看核验详情</PageLink></td>
          </tr>)}</Grid>
        {s.lines.filter(c=>c.allocations.length).map(c=><div key={c.id}><h3 className="money-subhead">{c.description} · 实付分摊</h3><AllocationList claim={c}/></div>)}
      </Panel>
      <PaymentForm key={s.id} statement={s} recipient={recipient}/>
    </>;}}</QueryState>
  </>;
}
