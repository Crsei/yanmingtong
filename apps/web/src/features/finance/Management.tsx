import { useRouter, useRouterState } from '@tanstack/react-router';
import { useState, type FormEvent, type ReactNode } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Metrics, Notice } from '../../ui/Design';
import { MoneyDialog, Status } from './Presentation';
import { ClaimEvidence, Facts, Grid, kindLabel, limit, nextKey, None, PeriodFields, personPage, size, stateLabel, useListCursor, useMoneyQuery, uuidPattern, type Period, type Schema } from './shared';
import { claimCategory } from '../payroll/data';
import { DepartmentBooks } from './DepartmentBooks';

const titles = {operations: '部门经营', quality: '服务质量', personnel: '劳务人员'};
type Report = keyof typeof titles;
type Filter = Period & {departmentId?:string; majorId?:string; advisorId?:string; teacherId?:string; classType?:string; cohort?:string};
const idPattern = new RegExp(`^${uuidPattern}$`);
function activeFilters(search:string) {
  const q = new URLSearchParams(search);
  const f: Filter = {};
  for (const k of ['departmentId','majorId','advisorId','teacherId'] as const) {
    const v = q.get(k);
    if (v && idPattern.test(v)) f[k] = v;
  }
  for (const k of ['classType','cohort'] as const) {
    const v = q.get(k)?.trim();
    if (v && v.length <= 128) f[k] = v;
  }
  const m = q.get('month') ?? '', y = q.get('year') ?? '';
  if (/^\d{4}-(0[1-9]|1[012])$/.test(m)) f.month = m;
  else if (/^\d{4}$/.test(y)) f.year = y;
  return f;
}
function reportUrl(report:Report,filter:Filter) {
  const qs = new URLSearchParams();
  for (const [k,v] of Object.entries(filter)) if (v) qs.set(k,v);
  return '/management/'+report+(qs.size?'?'+qs.toString():'');
}
const dimensions = ['departmentId','majorId','advisorId','teacherId','classType','cohort'] as const;
function useDirectory(filter:Filter,cursor?:string) {
  return useMoneyQuery(['personnel',filter,cursor],async(api,signal)=>
    dataOrThrow(await api.GET('/management/personnel',{signal,params:{query:{...filter,cursor,limit}}})));
}
function TeacherPicker({filter,pick}:{filter:Filter;pick:(person:Person)=>void}) {
  const [cursor,setCursor]=useState<string>();
  const q=useDirectory({...filter,teacherId:undefined},cursor);
  return <div className="management-picker">
    <p className="biz-note">授课老师 · 按已应用的其他条件查找</p>
    <QueryState query={q}>{d=>{
      const page=personPage(d.items);
      const teachers=page.rows.filter(p=>p.kind==='teacher');
      return <>
        {teachers.length?<div className="biz-actions">{teachers.map(p=>
          <button key={p.userId} type="button" className="button outline" title={p.userId} onClick={()=>pick(p)}>{p.name}</button>
        )}</div>:<None>本页核准人员中没有授课老师。</None>}
        <Pager cursor={cursor} next={page.next} onChange={setCursor}/>
      </>;
    }}</QueryState>
  </div>;
}
function ReportTitle({report,filter,children}:{report:Report;filter:Filter;children?:ReactNode}) {
  const {session}=useWorkspace();
  return <div className="management-title">
    <PageTitle title={report==='operations'?'部门经营与服务质量':report==='personnel'?'劳务人员信息':titles[report]}>
      {session.role==='finance'?'财务':'部门负责人'} · {session.departmentName} · {filter.month??filter.year??'全部期间'} · 仅统计授权范围与筛选条件的交集
    </PageTitle>
    <div className="management-actions">
      {children}
      <nav aria-label="相关管理报表">
        {(['operations','quality','personnel'] as const).map(r=><PageLink key={r} current={r===report} to={reportUrl(r,filter)}>{titles[r]}</PageLink>)}
      </nav>
    </div>
  </div>;
}
function Filters({report,filter,children}:{report:Report;filter:Filter;children?:ReactNode}) {
  const router = useRouter();
  const {session} = useWorkspace();
  const personnel=report==='personnel';
  const [expanded,setExpanded]=useState(!personnel);
  const [period,setPeriod] = useState<Period>(filter.month ? {month:filter.month} : filter.year ? {year:filter.year} : {});
  const [teacher,setTeacher] = useState(filter.teacherId ?? ''), [picker,setPicker] = useState(false);
  const [teacherName,setTeacherName]=useState('');
  const count=dimensions.filter(key=>filter[key]).length;
  function apply(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const f: Filter = {...period};
    for (const k of dimensions) f[k] = String(data.get(k) ?? '').trim();
    void router.navigate({href:reportUrl(report,f)});
  }
  const range=<PeriodFields period={period} onChange={setPeriod}/>;
  const clear=<PageLink to={'/management/'+report}>清除筛选</PageLink>;
  const submit=<button className="biz-primary" type="submit">应用筛选</button>;
  return <form className="money-range" aria-label="筛选范围" onSubmit={apply} onInvalidCapture={()=>setExpanded(true)}>
    {personnel?<div className="management-actions">
      {range}{children}
      <button className="text-action" type="button" aria-expanded={expanded} onClick={()=>setExpanded(!expanded)}>
        {expanded?'收起筛选':'更多筛选'}{count>0&&` (${count})`}
      </button>
      {submit}{clear}
    </div>:<ReportTitle report={report} filter={filter}>{range}{clear}</ReportTitle>}
    <div hidden={!expanded}>
      <div className="money-dimensions">
        <label className="biz-field">部门<select defaultValue={filter.departmentId ?? ''} name="departmentId">
          <option value="">当前授权范围</option><option value={session.departmentId}>{session.departmentName}</option>
          {filter.departmentId && filter.departmentId!==session.departmentId && <option value={filter.departmentId}>指定部门</option>}
        </select></label>
        <label className="biz-field">专业<input name="majorId" aria-label="专业 ID" title="输入专业 ID" defaultValue={filter.majorId} pattern={uuidPattern} placeholder="全部"/></label>
        <label className="biz-field">学管<input name="advisorId" aria-label="学管 ID" title="输入学管 ID" defaultValue={filter.advisorId} pattern={uuidPattern} placeholder="全部"/></label>
        <div className="biz-field management-teacher">
          <label>老师<input name="teacherId" aria-label="老师 ID" title="输入老师 ID 或从名录选择" value={teacher} onChange={e=>{setTeacher(e.target.value);setTeacherName('');}} pattern={uuidPattern} placeholder="全部"/>
            {idPattern.test(teacher)&&<span title={teacher}>{teacherName||'已选老师'}</span>}
          </label>
          <button aria-label="从名录选择老师" title="从名录选择老师" type="button" onClick={()=>setPicker(!picker)} aria-expanded={picker}/>
        </div>
        <label className="biz-field">班型<input name="classType" defaultValue={filter.classType} maxLength={128} placeholder="全部"/></label>
        <label className="biz-field">届别<input name="cohort" defaultValue={filter.cohort} maxLength={128} placeholder="全部"/></label>
        {!personnel&&submit}
      </div>
      {picker && <TeacherPicker filter={filter} pick={p=>{setTeacher(p.userId);setTeacherName(p.name);setPicker(false);}}/>}
    </div>
  </form>;
}
// Keep the original decimal scale even for amounts beyond Number's precision.
function amount(currency:string,value:string) {
  const [whole='',fraction]=value.split('.');
  return (currency==='CNY'?'¥':`${currency} `)+whole.replace(/\B(?=(\d{3})+(?!\d))/g,',')+(fraction===undefined?'':'.'+fraction);
}
function Operations({filter}:{filter:Filter}) {
  const {session} = useWorkspace();
  const [cursor,setCursor] = useListCursor();
  const q = useMoneyQuery(['operations',filter,cursor],async(api,signal)=>dataOrThrow(await api.GET('/management/performance',{signal,params:{query:{...filter,cursor,limit}}})));
  return <>
    <QueryState query={q}>{d=>(d.currencies.length ? d.currencies : [undefined]).map(c=><Metrics key={c?.currency??'empty'} items={[
      {label:'学生数',value:`${d.students} 人`,note:`本筛选 · ${filter.cohort??filter.month??filter.year??'全部期间'}`},
      {label:'合同总额',value:c?amount(c.currency,c.receivable):'—',note:c?`未收款 ${amount(c.currency,c.outstanding)}`:'暂无合同金额'},
      {label:'合同已收',value:c?amount(c.currency,c.received):'—',note:'期内实际收款'},
      {label:'已归集成本',value:c?amount(c.currency,c.accrued):'—',note:c?`预计成本 ${amount(c.currency,c.estimated)}`:'暂无成本金额'},
      {label:'成本现金支出',value:c?amount(c.currency,c.paid):'—',note:'期内实际付款'},
      {label:'现金结余',value:c?amount(c.currency,c.cashBalance):'—',note:'实收减实付'},
    ]}/>)}</QueryState>
    <Quality filter={filter}/>
    {q.isSuccess&&<Costs d={q.data} cursor={cursor} onChange={setCursor} finance={session.role==='finance'}/>}
  </>;
}
function Costs({d,cursor,onChange,finance}:{d:Schema['B4Performance'];cursor:string|undefined;onChange:(value:string|undefined)=>void;finance:boolean}) {
  const [term,setTerm]=useState(''), [kind,setKind]=useState('');
  const page=d.entries.slice(0,size);
  const rows=page.filter(r=>(!kind||kind===r.kind)&&[r.category,r.description,r.studentId].some(v=>v?.includes(term.trim())));
  return <>
    <Panel title="经营汇总" actions={<div className="biz-actions">{finance && <PageLink to="/finance/receipts">进入合同收款台账</PageLink>}<PageLink to="/finance/expenses">增加支出明细</PageLink></div>}>
      {d.currencies.length ? <Grid heads={['币种','合同应收','期内实收','合同未收','应计成本','期内实付','预计成本','现金结余']}>{d.currencies.map(c=><tr key={c.currency}><th scope="row">{c.currency}</th><td>{c.receivable}</td><td>{c.received}</td><td>{c.outstanding}</td><td>{c.accrued}</td><td>{c.paid}</td><td>{c.estimated}</td><td className="money-value">{c.cashBalance}</td></tr>)}</Grid> : <None>当前范围没有合同或成本金额。</None>}
      <details className="biz-note"><summary>统计口径与归属期间</summary>应收按签约日、应计成本按发生日、现金按实际收付日，包含补录。选月或年时，计划维度取期末历史版本；不选期间时任务按当前指派，授课及费用始终按事实老师归属。预计成本、来源累计实付和合同未收为当前账面值。币种之间不相加，分红不计入经营数据。</details>
    </Panel>
    <Panel title="应计成本来源">
      <div className="biz-toolbar">
        <label className="biz-field money-wide">搜索本页<input type="search" placeholder="学员 ID、类别或支出说明" value={term} onChange={e=>setTerm(e.target.value)}/></label>
        <label className="biz-field">来源类别<select value={kind} onChange={e=>setKind(e.target.value)}>
          <option value="">全部来源</option>{Array.from(new Set(page.map(r=>r.kind)),k=><option value={k} key={k}>{kindLabel(k)}</option>)}
        </select></label>
        <button className="text-action" type="button" onClick={()=>{setTerm('');setKind('');}}>重置</button>
      </div>
      {rows.length ? <Grid heads={['发生日','来源类别','支出说明','应计金额','来源累计实付','结算状态','操作']}>
        {rows.map(r=><tr key={r.id}><td>{r.occurredOn}</td><td>{kindLabel(r.kind)} · {r.category}</td><td className="money-copy">{r.description}</td><td>{r.currency} {r.accrued}</td><td>{r.currency} {r.paid}</td><td><Status state={r.state}>{stateLabel(r.state)}</Status></td><td><details><summary>来源明细</summary><Facts rows={[["来源申请编号",r.id],["关联学员",r.studentId?<PageLink to={'/students/'+r.studentId+'/360'}>打开学员档案</PageLink>:'部门公共成本']]}/>{finance&&<PageLink to={'/finance/reviews/'+r.id}>核验明细与凭证</PageLink>}</details></td></tr>)}
      </Grid> : <None>本页没有符合筛选条件的已核验成本。</None>}
      <Pager cursor={cursor} next={nextKey(d.entries,r=>r.id)} onChange={onChange}/>
    </Panel>
  </>;
}
function Progress({label,value}:{label:string;value:string}) {
  return <div className="money-progress"><progress aria-label={label} value={Number(value)} max={100}/><strong>{value}%</strong></div>;
}
type QualityData = Schema['B4Quality'];
type Person = Schema['B4Person'];
function QualityReport({filter,children}:{filter:Filter;children:(data:QualityData)=>ReactNode}) {
  const q=useMoneyQuery(['quality',filter],async(api,signal)=>dataOrThrow(await api.GET('/management/service-quality',{signal,params:{query:filter}})));
  return <QueryState query={q}>{children}</QueryState>;
}
function advisorScope(filter:Filter) {
  return filter.advisorId?'指定学管':'全部授权学管';
}
function TeacherName({filter}:{filter:Filter}) {
  const q=useDirectory(filter);
  return <QueryState query={q}>{d=>d.items.find(p=>p.kind==='teacher'&&p.userId===filter.teacherId)?.name??'指定老师'}</QueryState>;
}
function Followup({data,filter,close}:{data:QualityData;filter:Filter;close:()=>void}) {
  const [tab,setTab] = useState('missing');
  const {followupEligible,followedStudents,followupPercent,riskStudents,overdueTasks} = data;
  const missing=followupEligible-followedStudents;
  const percent=followupPercent===undefined?'无样本':`${followupPercent}%`;
  return <MoneyDialog title="学管 · 周跟进明细" layout="drawer" close={close}>
    <div className="biz-tabs" role="group" aria-label="周跟进指标">
      {Object.entries({missing:`未跟进 ${missing}`,done:`已跟进 ${followedStudents}`,risk:`风险 ${riskStudents}`}).map(([id,label])=>
        <button key={id} type="button" aria-pressed={tab===id} onClick={()=>setTab(id)}>{label}</button>)}
    </div>
    <div className="money-week">
      <strong aria-label={`周跟进完成率 ${percent}`} style={{background:`conic-gradient(#2563ff ${followupPercent??0}%, #e8e7ed 0)`}}><span>{percent}</span></strong>
      <div><b>{advisorScope(filter)}</b><span className="badge" data-tone="blue">周跟进完成率</span>
        <small className="money-note">统计周期：{filter.month??filter.year??'当前'} · {filter.month||filter.year?'期末所在周':'本周'}</small>
      </div>
      <div className="money-tail">应跟进<strong>{followupEligible} 人</strong></div>
      <div>已完成<strong>{followedStudents} 人</strong></div>
    </div>
    <div className="management-week-details" aria-live="polite">
      <Notice tone={tab==='done'?'info':'warning'}>
        {tab==='missing'?`应跟进 ${followupEligible} 人，已完成 ${followedStudents} 人，尚有 ${missing} 人未跟进。`:tab==='done'?`已跟进 ${followedStudents} 人，按学生去重。`:
          `筛选范围中有 ${riskStudents} 名风险学生、${overdueTasks} 项逾期任务。风险人数并非未跟进人数的子集。`}
      </Notice>
      <h3>{tab==='missing'?'未跟进学生':tab==='done'?'已跟进学生':'风险与逾期'}</h3>
      {tab==='risk'?<Grid heads={['学管范围','学生数','风险学生','逾期任务']}>
        <tr><th scope="row">{advisorScope(filter)}</th><td>{data.students} 人</td><td><span className="badge" data-tone={riskStudents?'red':'green'}>风险 {riskStudents}</span></td>
          <td><span className="badge" data-tone={overdueTasks?'amber':'green'}>逾期 {overdueTasks}</span></td></tr>
      </Grid>:<Grid heads={['学管范围','应跟进',tab==='missing'?'未跟进':'已跟进','周跟进完成率']}>
        <tr><th scope="row">{advisorScope(filter)}</th><td>{followupEligible} 人</td><td>{tab==='missing'?missing:followedStudents} 人</td>
          <td>{followupPercent===undefined?'无样本，不计算':<Progress label="周跟进完成率" value={followupPercent}/>}</td></tr>
      </Grid>}
      <p className="biz-note">仅提供授权范围内的汇总，不展示风险名单、沟通内容或监管记录。</p>
    </div>
  </MoneyDialog>;
}
function Quality({filter}:{filter:Filter}) {
  const [followup,setFollowup]=useState(false);
  const [workload,setWorkload]=useState(false);
  const interval = filter.month??filter.year??'全部期间';
  return <QualityReport filter={filter}>{d=><div className="management-quality">
    <Panel title="学生进度与风险" actions={<span className="biz-note">{interval} · 授权范围汇总</span>}>
      <Grid heads={['学生数','班型','平均任务进度','逾期任务','风险学生','期末成果数']}>
        <tr><th scope="row">{d.students} 人</th>
          <td className="money-copy">{filter.classType??'全部班型'}</td>
          <td><Progress label="平均任务进度" value={d.averageProgress}/></td>
          <td><span className="badge" data-tone={d.overdueTasks?'amber':'green'}>{d.overdueTasks} 项</span></td>
          <td><span className="badge" data-tone={d.riskStudents?'red':'green'}>{d.riskStudents} 人</span></td>
          <td>{d.outcomes} 项</td>
        </tr>
      </Grid>
      <details className="management-rules" open>
        <summary>服务质量指标 · 统计口径</summary>
        <dl>
          <div><dt>平均任务进度</dt><dd>按筛选范围内的任务计算。选月或年时，任务、状态、截止日及成果取部门时区期末版本，当期未结束则截至现在。</dd></div>
          <div><dt>逾期与风险</dt><dd>逾期按任务计数。最近跟进有明确风险等级或存在逾期的学生，按人去重；不展示个人沟通内容或风险名单。</dd></div>
          <div><dt>授课与跟进</dt><dd>授课按业务日期和实际授课老师统计，包含补录。周跟进按期末所在周统计，期末未批准规则时不以今天的规则倒算。</dd></div>
        </dl>
      </details>
    </Panel>
    <Panel title="教师工作量" actions={<span className="biz-note">累计授课 {d.lessonMinutes} 分钟</span>}>
      <p className="management-follow-summary">{advisorScope(filter)} · 应跟进 {d.followupEligible} 人 / 已完成 {d.followedStudents} 人 · {d.followupPercent===undefined?'无样本，不计算':`完成率 ${d.followupPercent}%`}</p>
      <Grid heads={['教师范围','服务学生','授课总时长','统计期间','查看']}>
        <tr><th scope="row">{filter.teacherId?<TeacherName filter={filter}/>:'全部授权教师'}</th><td>{d.students} 人</td>
          <td>{d.lessonMinutes} 分钟</td><td>{interval}</td>
          <td><button type="button" className="text-action" onClick={()=>setWorkload(true)}>查看全部</button></td>
        </tr>
      </Grid>
      <div className="management-footer">按事实老师归属，不按当前指派回填历史授课。<PageLink to={reportUrl('personnel',filter)}>查看劳务人员</PageLink></div>
    </Panel>
    <Panel title="学管完成率" actions={<span className="biz-note">{filter.month||filter.year?'期末所在周':'本周'} · 周跟进完成率</span>}>
      <Grid heads={['学管范围','专业','应跟进','已跟进','未跟进','完成率','风险 / 逾期','操作']}>
        <tr><th scope="row">{advisorScope(filter)}</th><td>{filter.majorId?'指定专业':'全部专业'}</td><td>{d.followupEligible}</td><td>{d.followedStudents}</td>
          <td>{d.followupEligible-d.followedStudents}</td>
          <td>{d.followupPercent===undefined?'无样本，不计算':<Progress label="周跟进完成率" value={d.followupPercent}/>}</td>
          <td><span className="badge" data-tone={d.riskStudents?'red':'green'}>风险 {d.riskStudents}</span> <span className="badge" data-tone={d.overdueTasks?'amber':'green'}>逾期 {d.overdueTasks}</span></td>
          <td><button type="button" className="text-action" onClick={()=>setFollowup(true)}>跟进详情</button></td>
        </tr>
      </Grid>
      <div className="management-footer">共 {d.students} 名学生 · 应跟进人数按部门规则统计，完成数按学生去重。</div>
    </Panel>
    {followup&&<Followup data={d} filter={filter} close={()=>setFollowup(false)}/>}
    {workload&&<MoneyDialog title="教师工作量" layout="drawer" close={()=>setWorkload(false)}>
      <p className="biz-note">{interval} · 按实际授课教师归属，累计授课 {d.lessonMinutes} 分钟</p>
      <PersonnelList filter={filter} workload={d}/>
    </MoneyDialog>}
  </div>}</QualityReport>;
}

function canShowBook(filter:Filter,departmentId:string) {
  return !filter.advisorId&&!filter.classType&&!filter.cohort&&!filter.majorId
    && (!filter.departmentId||filter.departmentId===departmentId);
}
function FixedPayments({person,filter}:{person:Person;filter:Filter}) {
  const {session}=useWorkspace();
  const [cursor,setCursor]=useState<string>();
  const {month,year}=filter;
  const id=session.departmentId;
  const q=useMoneyQuery(['ledger','department',id,{month,year},cursor],async(api,signal)=>
    dataOrThrow(await api.GET('/finance/ledgers/departments/{id}',{signal,params:{path:{id},query:{month,year,cursor,limit}}})));
  return <QueryState query={q}>{d=>{
    const rows=d.entries.slice(0,size).filter(c=>c.kind==='fixed'&&c.payeeId===person.userId)
      .sort((a,b)=>b.occurredOn.localeCompare(a.occurredOn));
    return <>
      <p className="biz-note">部门已核验账本 · 按页筛选固定工资，页内按发生日倒序。</p>
      {rows.length?<Grid heads={['发生日 / 工作内容','应结','已付','未付','结算状态','报账文件']}>
        {rows.map(r=><tr key={r.id}><th scope="row" className="money-copy">{r.occurredOn}<small className="money-note">{r.description}</small></th><td>{amount(r.currency,r.amount)}</td>
          <td>{amount(r.currency,r.paid)}</td><td>{amount(r.currency,r.unpaid)}</td><td><Status state={r.state}>{stateLabel(r.state)}</Status></td><td><ClaimEvidence id={r.evidenceId}>查看附件</ClaimEvidence></td></tr>)}
      </Grid>:<None>本页没有该人员的固定工资记录。</None>}
      <Pager cursor={cursor} next={nextKey(d.entries,r=>r.id)} onChange={setCursor}/>
    </>;
  }}</QueryState>;
}
function PersonDetails({person,filter,close}:{person:Person;filter:Filter;close:()=>void}) {
  const {session} = useWorkspace();
  const teacherFilter = {...filter,teacherId:person.userId};
  const identity=<div className="management-identity">
    <Facts rows={[['所属部门',session.departmentName],['名录类别',person.kind==='teacher'?'授课老师':'固定劳务人员'],['统计期间',filter.month??filter.year??'全部期间']]}/>
    <details><summary>人员标识</summary>{person.userId}</details>
  </div>;
  if(person.kind!=='teacher') return <MoneyDialog title={`${person.name} · 固定劳务`} layout="compact" close={close}>
    {identity}
    <section className="management-fixed">
      <h3>固定工资</h3>
      {session.role==='finance'&&canShowBook(filter,session.departmentId)&&!filter.teacherId?
        <FixedPayments person={person} filter={filter}/>:<p className="biz-note">当前管理范围不展示个人薪资及报账附件。</p>}
    </section>
  </MoneyDialog>;
  return <MoneyDialog title={`${person.name} · 授课老师`} layout="drawer" close={close}>
    {identity}
    <TeacherMetrics filter={teacherFilter}/>
    {session.role==='finance'&&canShowBook(filter,session.departmentId)&&<TeacherLedger id={person.userId} filter={teacherFilter} workload/>}
    <div className="biz-actions"><PageLink to={reportUrl('quality',teacherFilter)}>该老师的服务质量</PageLink><PageLink to={reportUrl('operations',teacherFilter)}>查看经营汇总</PageLink>
      {session.role==='finance' && <PageLink to={teacherBookUrl(person.userId,filter)}>老师个人账本</PageLink>}
    </div>
  </MoneyDialog>;
}
function teacherBookUrl(id:string,filter:Filter) {
  const params=new URLSearchParams({scope:'teacher',resource:id});
  if(filter.month)params.set('month',filter.month);
  if(filter.year)params.set('year',filter.year);
  return '/finance/ledgers?'+params;
}
function TeacherMetrics({filter}:{filter:Filter}) {
  return <QualityReport filter={filter}>{d=><Metrics items={[
      {label:'服务学生',value:`${d.students} 人`,note:filter.month??filter.year??'当前筛选范围',tone:'primary'},
      {label:'逾期任务 / 风险学生',value:`${d.overdueTasks} / ${d.riskStudents}`,note:'期末状态',tone:d.overdueTasks||d.riskStudents?'red':'green'},
      {label:'授课工作量',value:`${d.lessonMinutes} 分钟`,note:'按实际授课教师统计'},
      {label:'平均任务进度',value:`${d.averageProgress}%`,note:'当前范围'},
      {label:'周跟进完成率',value:d.followupPercent===undefined?'无样本':`${d.followupPercent}%`,note:`应跟进 ${d.followupEligible} 人 · 已跟进 ${d.followedStudents} 人`},
      {label:'期末成果数',value:`${d.outcomes} 项`,note:'期末已记录成果'},
    ]}/>}</QualityReport>;
}
function TeacherLedger({id,filter,workload=false}:{id:string;filter:Filter;workload?:boolean}) {
  const [cursor,setCursor]=useState<string>();
  const {month,year}=filter;
  const q=useMoneyQuery(['ledger','teacher',id,{month,year},cursor],async(api,signal)=>
    dataOrThrow(await api.GET('/finance/ledgers/teachers/{id}',{signal,params:{path:{id},query:{month,year,limit,cursor}}})));
  return <QueryState query={q}>{d=><>
    {workload?<VerifiedLessons rows={d.entries.slice(0,size)}/> : d.entries.length?<Grid heads={['日期 / 学生','内容','时长 / 单价','应结','已结','未结','确认','报账文件','最近付款日']}>
      {d.entries.slice(0,size).sort((a,b)=>b.occurredOn.localeCompare(a.occurredOn)).map(c=>
        <tr key={c.id}>
          <th scope="row">{c.occurredOn}<small className="money-note">{c.lesson?.studentName??c.studentId}</small></th>
          <td className="money-copy">{c.lesson?.content??c.description}{c.lesson && <small className="money-note">{claimCategory(c)}</small>}</td><td>{c.lesson?`${c.units} × ${c.unitRate}`:'—'}</td>
          <td>{c.currency} {c.amount}{c.direction==='in'?'（退回）':''}</td><td>{c.paid}</td><td>{c.unpaid}</td>
          <td><Status state={c.state}>{stateLabel(c.state)}</Status></td>
          <td><ClaimEvidence id={c.evidenceId}>查看附件</ClaimEvidence></td><td>{c.lastPaymentOn??'—'}</td>
        </tr>)}
    </Grid>:<None>该老师在所选期间没有已核验的来源记录。</None>}
    <Pager cursor={cursor} next={nextKey(d.entries,r=>r.id)} onChange={setCursor}/>
  </>}</QueryState>;
}
function VerifiedLessons({rows}:{rows:Schema['B4Claim'][]}) {
  if(!rows.some(c=>c.lesson))return <p className="biz-note">本页教师账本没有已核验的授课来源。</p>;
  return <>
    <h3 className="money-subhead">已核验授课 · 本页教师账本</h3>
    <Grid heads={['学生','服务内容','发生日','授课进度','附件']}>
      {rows.map(c=>c.lesson&&<tr key={c.id}>
        <th scope="row">{c.lesson.studentName??c.lesson.studentId}</th><td>{c.lesson.content}<small className="money-note">{claimCategory(c)}</small></td><td>{c.occurredOn}</td>
        <td><Progress label="授课进度" value={String(c.lesson.progress)}/></td>
        <td><ClaimEvidence id={c.evidenceId}>报账附件</ClaimEvidence></td>
      </tr>)}
    </Grid>
  </>;
}
function TeacherService({person,filter,workload}:{person:Person;filter:Filter;workload?:QualityData}) {
  function summary(d:QualityData) {
    return <Grid heads={['授课老师','服务学生','授课时长','平均任务进度','期末成果数']}>
      <tr data-selected="true"><th scope="row">{person.name}</th><td>{d.students} 人</td><td>{d.lessonMinutes} 分钟</td>
        <td><Progress label="平均任务进度" value={d.averageProgress}/></td><td>{d.outcomes} 项</td></tr>
    </Grid>;
  }
  if(workload&&filter.teacherId===person.userId)return summary(workload);
  return <QualityReport filter={{...filter,teacherId:person.userId}}>{summary}</QualityReport>;
}
function PersonnelList({filter,kind='teacher',workload}:{filter:Filter;kind?:string;workload?:QualityData}) {
  const {session}=useWorkspace();
  const [cursor,setCursor]=useListCursor(workload?'workloadAfter':'cursor');
  const [selected,setSelected]=useState<Person>();
  const [active,setActive]=useState<string>();
  const [name,setName]=useState('');
  const q=useDirectory(filter,cursor);
  // A ledger is scoped to one person and period, not to student dimensions.
  const canReadLedger=session.role==='finance'&&canShowBook(filter,session.departmentId);
  const search=<label className="biz-field management-search">姓名<input type="search" aria-label="搜索本页姓名" placeholder="搜索名字" value={name} onChange={e=>setName(e.target.value)}/></label>;
  return <>
    {workload?<div className="management-actions">{search}</div>:<Filters report="personnel" filter={filter}>{search}</Filters>}
    <QueryState query={q}>{d=>{
      const page=personPage(d.items);
      const rows=page.rows.filter(p=>(!kind||kind===p.kind)&&p.name.includes(name.trim())&&(!filter.teacherId||p.userId===filter.teacherId));
      const current=rows.find(p=>p.userId===active)??rows[0];
      return <>
        {current&&kind&&<>
          <div className="biz-tabs money-names" role="group" aria-label="选择人员">
            {rows.map(p=><button key={p.userId} type="button" aria-pressed={current.userId===p.userId} onClick={()=>setActive(p.userId)}>{p.name}</button>)}
          </div>
          <div className="management-person">
            <strong>{kind==='teacher'?'教师':'固定劳务人员'} · {current.name}</strong>
            <button type="button" className="money-link" onClick={()=>setSelected(current)}>点击查看信息</button>
            {canReadLedger&&kind==='teacher'&&<PageLink className="money-tail" to={teacherBookUrl(current.userId,filter)}>老师个人账本</PageLink>}
          </div>
        </>}
        {!current?<None>本页没有匹配的劳务人员，有下一页时可继续查看。
          {filter.teacherId&&kind==='fixed'&&<PageLink to={reportUrl('personnel',{...filter,teacherId:undefined})}>清除老师筛选</PageLink>}
        </None>:kind==='teacher'?<>
          {(!canReadLedger||workload)&&<TeacherService person={current} filter={filter} workload={workload}/>}
          {canReadLedger&&<TeacherLedger key={current.userId} id={current.userId} filter={filter} workload={!!workload}/>}
        </>:kind==='fixed'&&canReadLedger&&!filter.teacherId?<FixedPayments key={current.userId} person={current} filter={filter}/>:
          <Grid heads={['姓名','所属部门','人员类别','统计期间','查看']}>{rows.map(p=><tr key={p.userId+p.kind} data-selected={kind!==''&&current===p}>
            <th scope="row">{p.name}</th><td>{session.departmentName}</td><td><span className="badge" data-tone={p.kind==='teacher'?'blue':'green'}>{p.kind==='teacher'?'授课老师':'固定劳务'}</span></td>
            <td>{filter.month??filter.year??'全部期间'}</td><td><button type="button" className="text-action" onClick={()=>setSelected(p)}>查看全部</button></td>
          </tr>)}</Grid>}
        {(cursor||page.next)&&<div className="money-directory-pager">人员名录<Pager cursor={cursor} next={page.next} onChange={setCursor}/></div>}
      </>;
    }}</QueryState>
    {selected&&<PersonDetails person={selected} filter={filter} close={()=>setSelected(undefined)}/>}
  </>;
}
function Personnel({filter}:{filter:Filter}) {
  const [kind,setKind]=useState('teacher');
  return <section aria-label="核准劳务名录" className="panel money-personnel">
    <div className="biz-tabs management-kinds" role="group" aria-label="本页人员类别">
      {Object.entries({teacher:'授课老师信息',fixed:'固定劳务人员','':'全部人员'}).map(([key,label])=>
        <button type="button" key={key} aria-pressed={key===kind} onClick={()=>setKind(key)}>{label}</button>)}
    </div>
    <PersonnelList key={reportUrl('personnel',filter)} filter={filter} kind={kind}/>
  </section>;
}
export function Management({report}:{report:Report}) {
  const search = useRouterState({select:s=>s.location.searchStr});
  const filter = activeFilters(search);
  return <div className="management">
    {report==='personnel'?<>
      <ReportTitle report={report} filter={filter}/>
      <Personnel filter={filter}/>
    </>:<>
      {report==='operations' && <DepartmentBooks/>}
      <Filters key={search} report={report} filter={filter}/>
      {report==='operations'?<Operations filter={filter}/>:<Quality filter={filter}/>}
    </>}
  </div>;
}
