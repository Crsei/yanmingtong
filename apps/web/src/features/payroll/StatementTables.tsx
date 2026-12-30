import { useState } from 'react';
import { PageLink, Panel } from '../../ui/Business';
import { Metrics, Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { ClaimEvidence, Grid } from '../finance/shared';
import { minor, Status } from '../finance/Presentation';
import { ReviewForm } from './ClaimView';
import { amountText, approved, payeeLabel, studentLabel, timeSpan, unitsText } from './display';
import { categoryName, claimCategory, claimPath, directionName, kindName, stateName, type Claim } from './data';

function TeacherTotals({rows}:{rows:Claim[]}) {
  const totals = new Map<string,{currency:string;direction:Claim['direction'];verified:bigint;pending:bigint;adjust:number}>();
  for (const c of rows) {
    const key = `${c.currency}:${c.direction}`;
    const group = totals.get(key) ?? {currency:c.currency,direction:c.direction,verified:0n,pending:0n,adjust:0};
    if (c.state==='pending') group.pending += minor(c.amount);
    else if (approved(c)) group.verified += minor(c.amount);
    else if (c.state==='rejected' && c.kind==='lesson') group.adjust++;
    totals.set(key,group);
  }
  return <>{Array.from(totals,([key,t])=><Metrics key={key} items={[
    {label:`本页${t.direction==='in'?'退回':'申报'}总额`,value:amountText(t.currency,t.verified+t.pending),note:'包含已通过与待审批项目',tone:'primary'},
    {label:'财务审批已通过',value:amountText(t.currency,t.verified),note:'课时、项目及其他劳务'},
    {label:'待审批金额',value:amountText(t.currency,t.pending),note:'提交材料后等待财务确认'},
    {label:'待调整课时',value:`${String(t.adjust).padStart(2,'0')} 项`,note:'审批未通过，请核对课时'},
  ]}/>)}</>;
}
function TeacherRows({rows,lesson}:{rows:Claim[];lesson?:boolean}) {
  return <Grid heads={lesson?['关联学生 / 交付','申报课时','课时单价','金额','财务审批情况','操作']:['项目 / 交付内容','学生','结算方式','金额','财务审批情况','操作']}>
    {rows.map(c=><tr key={c.id}>
      <th scope="row" className="money-copy">{lesson?`${studentLabel(c)} · ${claimCategory(c)}`:c.description}<small className="money-note">{c.occurredOn} · 第 {c.revision} 版</small></th>
      <td>{lesson?<>{unitsText(c.units)} {c.lesson?.manualHours ? '小时' : '课时'}{c.lesson && <small className="money-note">{c.lesson.minutes} 分钟</small>}</>:studentLabel(c)}</td>
      <td>{lesson?amountText(c.currency,c.unitRate):kindName(c.kind)}</td>
      <td>{amountText(c.currency,c.amount)}{c.direction==='in' && '（退回）'}{c.allocations.length>0 && <small className="money-note">已付 {c.paid} / 未付 {c.unpaid}</small>}</td>
      <td><Status state={c.state}>{c.state==='rejected' && lesson?'未通过 · 调整课时':approved(c)?'已核验':stateName(c.state)}</Status>{c.settlementId && <small className="money-note">{stateName(c.state)}</small>}</td>
      <td><PageLink to={claimPath(true,c.id)}>{c.canResubmit && lesson?'调整课时 →':'查看申报详情'}</PageLink></td>
    </tr>)}
  </Grid>;
}
function ApprovalBreakdown({rows}:{rows:Claim[]}) {
  const groups = new Map<string,Map<string,bigint>>();
  for (const c of rows) {
    const state = approved(c) ? 'verified' : c.state;
    const group = groups.get(state) ?? new Map<string,bigint>();
    const key = `${kindName(c.kind)}${c.direction==='in'?'退回':''} ${c.currency}`;
    group.set(key,(group.get(key)??0n)+minor(c.amount));
    groups.set(state,group);
  }
  return <Panel title="财务审批情况">{Array.from(groups,([state,items])=>
    <div key={state} className="money-stat" data-tone={state==='rejected'?'amber':undefined}>
      <strong>{state==='verified'?'已通过 · 已核验':stateName(state)}</strong>
      <span>{Array.from(items,([label,total])=>amountText(label,total)).join(' · ')}</span>
      {state==='rejected' && <span>请核对驳回原因，修订后重新提交。</span>}
    </div>
  )}</Panel>;
}
function PaymentHistory({rows}:{rows:Claim[]}) {
  const [expanded,setExpanded]=useState(false);
  const groups=new Map<string,{month:string;currency:string;direction:Claim['direction'];total:bigint;items:{claim:Claim;date:string;amount:string;id:string}[]}>();
  for(const c of rows) for(const a of c.allocations) {
    const month=a.paidOn.slice(0,7);
    const key=`${month}:${c.currency}:${c.direction}`;
    let g=groups.get(key);
    if(!g) {
      g={month,currency:c.currency,direction:c.direction,total:0n,items:[]};
      groups.set(key,g);
    }
    g.total+=minor(a.amount);
    g.items.push({claim:c,date:a.paidOn,amount:a.amount,id:a.paymentId});
  }
  const months=Array.from(groups.values()).sort((a,b)=>b.month.localeCompare(a.month));
  return <Panel title="历史财务发放记录" actions={months.length>3 && <button type="button" className="text-action" aria-expanded={expanded} onClick={()=>setExpanded(!expanded)}>{expanded?'收起记录':'全部记录 →'}</button>}>
    {months.length?<ul className="money-records pay-history">{(expanded?months:months.slice(0,3)).map(g=>
      <li key={`${g.month}:${g.currency}:${g.direction}`}>
        <div className="page-heading"><strong>{g.month.slice(0,4)} 年 {g.month.slice(5)} 月</strong><strong>{amountText(g.currency,g.total)}</strong></div>
        {g.items.sort((a,b)=>b.date.localeCompare(a.date)).map(({claim,date,amount,id})=><div className="page-heading" key={claim.id+id}>
          <span className="biz-note"><time dateTime={date}>{date.slice(5)}</time> {g.direction==='in'?'退回':'发放'} · {claim.description}{g.items.length>1 && ` · ${amountText(g.currency,amount)}`}</span>
          <PageLink to={claimPath(true,claim.id)}>查看明细 →</PageLink>
        </div>)}
      </li>)}</ul>:<p className="pay-empty">本页申报尚无实付分摊。发放后可按月份查看明细。</p>}
  </Panel>;
}

export function TeacherStatements({rows,month,showSections}:{rows:Claim[];month:string;showSections:boolean}) {
  const period = month ? `${month} · ` : '';
  if (!rows.length) return <>
    <Metrics items={[
      {label:'本页申报总额',value:'—',note:'含已通过和待审批项目',tone:'primary'},
      {label:'财务审批已通过',value:'—',note:'课时、项目及其他劳务'},
      {label:'待审批金额',value:'—',note:'已提交，等待财务确认'},
      {label:'待调整课时',value:'0 项',note:'已驳回的课时申报'},
    ]}/>
    <Panel title={`${period}财务结算单 · 课时登记`} actions={<PageLink to="/teaching/lessons">查看关联授课进度 →</PageLink>}>
      <Empty title="本页无匹配记录">可调整发生月份、类别、状态或查看其他页。</Empty>
    </Panel>
  </>;
  const lessons=rows.filter(c=>c.kind==='lesson');
  const projects=rows.filter(c=>c.kind==='project');
  const others=rows.filter(c=>c.kind!=='lesson' && c.kind!=='project');
  const returned=lessons.filter(c=>c.state==='rejected');
  return <>
    <TeacherTotals rows={rows}/>
    {lessons.length>0 && <Panel title={`${period}财务结算单 · 课时登记`} actions={<PageLink to="/teaching/lessons">查看关联授课进度 →</PageLink>}>
      <p className="biz-note">课时登记自动关联授课进度，审批通过后计入已通过金额。</p>
      <TeacherRows rows={lessons} lesson/>
      {returned.length>0 && <Notice tone="warning">{returned.map(c=><div key={c.id}>
        <strong>需调整：{c.description}</strong> · {c.reviews.find(r=>r.revision===c.revision)?.reason} <PageLink to={claimPath(true,c.id)}>{c.canResubmit?'调整课时':'查看驳回原因'}</PageLink>
        <div>本条 {amountText(c.currency,c.amount)} 暂不计入结算总额。</div>
      </div>)}</Notice>}
    </Panel>}
    {(showSections || projects.length>0) && <Panel title="不按课时结算 · 单个项目" actions={<PageLink to="/teaching/tasks">查看交付任务 →</PageLink>}>
      {projects.length?<TeacherRows rows={projects}/>:<p className="pay-empty">本页暂无单个项目申报。</p>}
    </Panel>}
    {(showSections || others.length>0) && <Panel title={`${period}其他劳务任务`} actions={<a href="#pay-sources">可申报来源 →</a>}>
      {!others.length && <p className="pay-empty">本页暂无其他劳务申报。</p>}
      {others.map(c=><article key={c.id} className="pay-labor">
      <div className="page-heading"><div><strong>{c.description}</strong><small className="money-note">{c.occurredOn} · {kindName(c.kind)} / {categoryName(c.category)}</small></div>
        <div><strong>{c.direction==='in'?'退回':'劳务工资'}　{amountText(c.currency,c.amount)}</strong><div>财务审批：<Status state={c.state}>{stateName(c.state)}</Status></div></div></div>
      <div className="pay-files">附件 <ClaimEvidence id={c.evidenceId}>申报凭证</ClaimEvidence><PageLink to={claimPath(true,c.id)}>查看申报详情</PageLink></div>
    </article>)}</Panel>}
    <div className="money-columns">
      <ApprovalBreakdown rows={rows}/>
      <PaymentHistory rows={rows}/>
    </div>
    <Panel title="结算说明"><p>本页申报总额 = 已通过金额 + 待审批金额。退回调整的项目不计入。</p>
      <p className="biz-note">已核验不代表已付款，实际发放以付款分摊为准。</p>
      <Notice><strong>统计范围</strong><div>仅统计本页筛选结果，按币种区分发放与退回。申报按发生月份筛选，历史记录按实际付款月份汇总。</div></Notice>
    </Panel>
  </>;
}

function LessonSummary({rows}:{rows:Claim[]}) {
  let minutes = 0;
  const totals = new Map<string,bigint>();
  for (const c of rows) {
    if (!approved(c)) continue;
    minutes += c.lesson?.minutes ?? 0;
    const key = `${directionName(c.direction)} ${c.currency}`;
    totals.set(key,(totals.get(key)??0n)+minor(c.amount));
  }
  return <> · 已核验 {minutes} 分钟 {Array.from(totals,([label,total])=>amountText(label,total)).join(' / ')}</>;
}
export function ReviewRows({rows,items,lessonsOnly}:{rows:Claim[];items:Claim[];lessonsOnly:boolean}) {
  const [selected,select] = useState('');
  const current = selected && items.find(c=>c.id===selected);
  return <>
    <div className="panel-heading"><h2>{lessonsOnly?'统一授课报账记录':'部门申报队列'}</h2>
      <span className="biz-note">本页 {rows.length} 条记录{lessonsOnly && <LessonSummary rows={rows}/>}</span>
    </div>
    {rows.length ? <Grid heads={lessonsOnly?['序号 / 日期','学生 / 老师','内容 / 类别','授课时间段','上课分钟','申报课时','单价','课时费','核验 / 结算','点击核验']:['发生日 / 版本','收款对象','内容 / 类别','方向','金额','核验 / 结算','操作']}>
      {rows.map((c,index)=>{
        const l = c.lesson;
        return <tr key={c.id} data-selected={c.id===selected}>
          <th scope="row"><PageLink to={claimPath(false,c.id)}>{lessonsOnly ? <time dateTime={c.occurredOn} title={c.occurredOn}>{String(index+1).padStart(2,'0')} · {c.occurredOn.slice(5)}</time> : c.occurredOn}</PageLink>{!lessonsOnly && <small className="money-note">第 {c.revision} 版</small>}</th>
          <td className="money-copy" title={c.payeeId}>{l?`${studentLabel(c)} / ${payeeLabel(c)}`:payeeLabel(c)}</td>
          <td className="money-copy">{c.description}<small className="money-note">{!lessonsOnly && `${kindName(c.kind)} · `}{claimCategory(c)}</small>
            {l && !l.hasProof && <small className="money-note">授课证明未提供</small>}
            {l && !l.hasAttendance && <small className="money-note">参会截图未提供</small>}
          </td>
          {lessonsOnly ? <><td>{l ? <span title={l.startedAt && l.endedAt ? `${l.startedAt} — ${l.endedAt}` : undefined}>{timeSpan(l)}</span> : '—'}</td><td>{l?.minutes??'—'}</td><td>{unitsText(c.units)}{l?.manualHours && ' 小时'}</td><td>{c.unitRate}{l?.manualHours && ' / 小时'}</td></> : <td>{directionName(c.direction)}</td>}
          <td>{amountText(c.currency,c.amount)}{lessonsOnly && c.direction==='in' && '（退回）'}</td>
          <td><Status state={c.state}>{stateName(c.state)}</Status>{approved(c) && <small className="money-note">{c.settlementId?'已核验 · 已归集':'待归集'}</small>}</td>
          <td>{lessonsOnly ? <button type="button" className="biz-primary" aria-haspopup="dialog" onClick={()=>select(c.id)}>详情确认</button> : <PageLink className={c.canReview?'money-link':undefined} to={claimPath(false,c.id)}>查看核验详情</PageLink>}</td>
        </tr>;
      })}
    </Grid> : <Empty title="本页无匹配记录">可调整发生月份、类别、状态或查看其他页。</Empty>}
    {current && <ReviewForm key={`${current.id}:${current.revision}`} claim={current} close={()=>select('')}/>}
  </>;
}
