import { useRouter, useRouterState } from '@tanstack/react-router';
import { useState, type FormEvent } from 'react';
import { useMutation } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Failure } from '../../ui/Feedback';
import { Metrics } from '../../ui/Design';
import { BookNav } from './Presentation';
import { categoryName } from '../payroll/data';
import { amountText } from '../payroll/display';
import './accounts.css';
import { ClaimRows, Grid, kindLabel, limit, nextKey, None, PeriodFields, size, StudentChoices, TeacherChoices, useListCursor, useMoneyQuery, useRefresh, uuidPattern, type Choice, type Period, type Schema } from './shared';

type Scope='department'|'student'|'teacher';
function Balances({totals,students}:{totals:Schema['B4Balance'][];students?:number}) {
  return totals.map(t=><Metrics key={t.currency} items={[
    ...(students===undefined?[]:[{label:'部门学生数量',value:`${students} 人`,note:'所选期间 · 授权范围'}]),
    {label:'应计成本',value:amountText(t.currency,t.accrued),note:'已核验来源'},
    {label:'实付成本',value:amountText(t.currency,t.paid),note:students===undefined?'已支付金额':`未付成本 ${amountText(t.currency,t.unpaid)}`},
    ...(students===undefined?[{label:'未付成本',value:amountText(t.currency,t.unpaid),note:'已核验未付'}]:[]),
    {label:'独立预计成本',value:amountText(t.currency,t.estimated),note:'不计入已核验成本'},
  ]}/>);
}
export function BookForm() {
  const {api}=useWorkspace(); const refresh=useRefresh();const [name,setName]=useState('');
  const create=useMutation({mutationFn:async()=>dataOrThrow(await api.POST('/finance/books',{body:{name:name.trim()}})),onSuccess:()=>{setName('');void refresh();}});
  return <Panel title="增设账本"><form onSubmit={e=>{e.preventDefault();if(!create.isPending&&name.trim())create.mutate();}}><div className="biz-fields"><label className="biz-field">账本名称<input required maxLength={128} value={name} disabled={create.isPending} onChange={e=>{create.reset();setName(e.target.value);}}/></label><button type="submit" className="biz-primary" disabled={create.isPending||!name.trim()||create.isError}>增设账本</button></div></form>{create.data&&<p role="status">已建立账本「{create.data.name}」 · {create.data.id}。请在预算批准件中关联此账本。</p>}{create.isError&&<><Failure error={create.error}/><p>如结果不明，请先与财务核对账本名称；当前没有账本目录查询，不要重复建立。</p></>}</Panel>;
}
function LedgerReport({scope,id,period,name}:{scope:Scope;id:string;period:Period;name?:string}) {
  const [cursor,setCursor]=useListCursor();
  const q=useMoneyQuery(['ledger',scope,id,period,cursor],async(api,signal)=>{
    const opts={signal,params:{path:{id},query:{...period,cursor,limit}}};
    if(scope==='student')return dataOrThrow(await api.GET('/finance/ledgers/students/{id}',opts));
    if(scope==='teacher')return dataOrThrow(await api.GET('/finance/ledgers/teachers/{id}',opts));
    return dataOrThrow(await api.GET('/finance/ledgers/departments/{id}',opts));
  });
  return <QueryState query={q}>{d=>{
    const lesson=d.entries.find(c=>scope==='student'?c.lesson?.studentId===id:c.lesson?.teacherId===id)?.lesson;
    const label=name || (scope==='student'?lesson?.studentName:lesson?.teacherName) || `编号 ${id.slice(0,8)}`;
    const heading=scope==='student'?'学生个人账本 · 成本与应付明细':scope==='teacher'?'老师个人账本':'部门账本';
    return <>
    {'totals' in d && d.totals.length>0 && <Balances totals={d.totals} students={'students' in d?d.students:undefined}/>}
    <Panel title={`${heading} · ${label}`} actions={<span className="biz-note" title={`账本对象编号 ${id}`}>{period.month??period.year??'全部期间'}{'students' in d && ` · 部门学生数 ${d.students} 人`}</span>}>
    {'totals' in d && !d.totals.length && <None>所选范围没有已核验成本或成本预计。</None>}
    {'months' in d&&(d.months.length?<Grid heads={['发生月份','币种','应结','已付','未付']}>{d.months.map(m=><tr key={m.month+m.currency}><th scope="row">{m.month}</th><td>{m.currency}</td><td>{m.accrued}</td><td>{m.paid}</td><td>{m.unpaid}</td></tr>)}</Grid>:<None>没有已核验的月度应结记录。</None>)}
    {'costs' in d&&d.costs.length>0&&<Grid heads={['部门分类成本','类别','币种','应计','实付']}>{d.costs.map(c=><tr key={[c.kind,c.category,c.currency].join(':')}><th scope="row">{kindLabel(c.kind)}</th><td>{categoryName(c.category)}</td><td>{c.currency}</td><td>{c.accrued}</td><td>{c.paid}</td></tr>)}</Grid>}
    {'studentId' in d && d.totals.length>0 && <p className="biz-note">按所选期间统计已核验来源，独立预计成本不计入应付。</p>}
    </Panel>
    <Panel title="已核验来源明细" actions={<span className="biz-note">本页 {Math.min(size,d.entries.length)} 条 · 不含驳回记录</span>}>
      <ClaimRows rows={d.entries.slice(0,size)}/><Pager next={nextKey(d.entries,r=>r.id)} cursor={cursor} onChange={setCursor}/>
    </Panel>
    </>;}}</QueryState>;
}
export function Ledgers() {
  const search=useRouterState({select:s=>s.location.searchStr});
  const [picked,setPicked]=useState<{scope:Scope;choice:Choice}>();
  return <LedgerSelection key={search} search={search} picked={picked} onPick={setPicked}/>;
}
function LedgerSelection({search,picked,onPick}:{search:string;picked?:{scope:Scope;choice:Choice};onPick:(v:{scope:Scope;choice:Choice})=>void}) {
  const {session}=useWorkspace(),router=useRouter();const params=new URLSearchParams(search);
  const rawScope=params.get('scope');const initialScope:Scope=rawScope==='teacher'||rawScope==='student'?rawScope:'department';
  const rawId=params.get('resource')??'';const id=initialScope==='department'?session.departmentId:new RegExp(`^${uuidPattern}$`).test(rawId)?rawId:'';
  const m=params.get('month')??'',y=params.get('year')??'';const period:Period=/^\d{4}-(0[1-9]|1[012])$/.test(m)?{month:m}:/^\d{4}$/.test(y)?{year:y}:{};
  const name=initialScope==='department'?session.departmentName:picked?.scope===initialScope&&picked.choice.id===id?picked.choice.label:undefined;
  const [scope,setScope]=useState<Scope>(initialScope),[chosen,setChosen]=useState<Choice|null>(id&&initialScope!=='department'?{id,label:name??''}:null),[draft,setDraft]=useState<Period>(period);
  const [choosing,setChoosing]=useState(!chosen);
  function select(choice:Choice) {
    setChosen(choice);
    setChoosing(false);
  }
  function apply(e:FormEvent<HTMLFormElement>){
    e.preventDefault();
    const q=new URLSearchParams({scope});
    if(scope!=='department'){
      if(!chosen)return;
      q.set('resource',chosen.id);
      if(chosen.label)onPick({scope,choice:chosen});
    }
    if(draft.month)q.set('month',draft.month);
    if(draft.year)q.set('year',draft.year);
    void router.navigate({href:'/finance/ledgers?'+q});
  }
  return <div className="account-list"><PageTitle title="月度结算与账本">财务账本按发生期间核对已核验来源。预计成本单列，各币种分开归集。</PageTitle>
  <BookNav current={initialScope}/>
  <form className="money-filters" onSubmit={apply} aria-label="选择账本与期间"><div className="biz-toolbar account-filters"><label className="biz-field">账本对象<select value={scope} onChange={e=>{const v=e.target.value;setScope(v==='student'||v==='teacher'?v:'department');setChosen(null);setChoosing(true);}}><option value="department">本部门</option><option value="student">学生个人</option><option value="teacher">老师个人</option></select></label><PeriodFields period={draft} onChange={setDraft}/>
  <button className="biz-primary" disabled={scope!=='department'&&!chosen}>查询账本</button>
  <div className="biz-actions money-tail">
    <PageLink to="/finance/expenses?view=channels">渠道宣发</PageLink>
    <PageLink to="/finance/patent-fees">专利费用</PageLink>
    <PageLink className="biz-primary" to="/finance/expenses">增加账本记录</PageLink>
  </div></div>
  {scope!=='department'&&<details className="account-picker" key={scope} open={choosing} onToggle={e=>setChoosing(e.currentTarget.open)}>
    <summary>{scope==='student'?'选择学员':'选择老师'}{chosen?`：${chosen.label || `编号 ${chosen.id.slice(0,8)}`}`:''}</summary>
    {choosing && (scope==='student'?<StudentChoices onPick={select}/>:<TeacherChoices onPick={select}/>)}
  </details>}
  </form>{id?<LedgerReport key={[initialScope,id,period.month,period.year].join(':')} scope={initialScope} id={id} period={period} name={name}/>:<None>{chosen?'已选中账本对象，点击「查询账本」查看。':'请先从授权记录中选择账本对象。'}</None>}
  <details className="money-book-form"><summary>增设账本</summary><BookForm/></details></div>;
}
