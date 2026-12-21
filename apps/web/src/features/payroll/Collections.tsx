import { useState, type FormEvent } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Grid } from '../finance/shared';
import { Evidence, Field, LessonFacts, PostingResult } from './ClaimView';
import { ReviewRows, TeacherStatements } from './StatementTables';
import { payeeLabel, studentLabel } from './display';
import { categoryName, claimPath, draftable, kindName, states, useClaims, usePosting, useSources, type Claim, type FileView, type Source } from './data';

function Draft({ source: s, teacher, accepted, close }: {source: Source; teacher: boolean; accepted: (c: Claim) => void; close: () => void}) {
  const { api } = useWorkspace();
  const [description, setDescription] = useState('');
  const [file, setFile] = useState<FileView | null>(null);
  const action = usePosting();
  const busy = action.busy || action.uncertain;
  function submit(e: FormEvent) {
    e.preventDefault();
    if (busy || !file || !description.trim() || !draftable(s.kind)) return;
    const body = { kind: s.kind, sourceId: s.id, evidenceId: file.id, description: description.trim() };
    void action.post(async () => dataOrThrow(await api.POST(teacher ? '/teaching/me/claims' : '/finance/claims', { body })), accepted);
  }
  return <form className="biz-fields pay-rate-form" onSubmit={submit}><h3>从此来源申报 · {kindName(s.kind)}</h3><p>人员、类别及费用由来源和已批准政策确定，不在此处手填单价或项目金额。</p>
    <Field label="工作内容"><textarea required maxLength={2048} value={description} onChange={e=>setDescription(e.target.value)} disabled={busy}/></Field>
    {s.lesson?.quote && <p>{s.lesson.quote.amount ? `按实际 ${s.lesson.minutes} 分钟和核准单价，预计 ${s.lesson.quote.amount} ${s.lesson.quote.currency}。生成草稿后请核对服务端精确金额，再确认提交。` : s.lesson.quote.message}</p>}
    <Evidence label="申报凭证" set={setFile} disabled={busy}/><div className="biz-actions"><button className="biz-primary" disabled={busy || !file || !description.trim() || (s.kind === 'lesson' && !s.lesson?.quote?.amount)}>生成申报草稿</button><button type="button" className="button outline" disabled={action.busy} onClick={close}>取消填写</button></div><PostingResult action={action}/></form>;
}
export function Sources({teacher}: {teacher: boolean}) {
  const [cursor, setCursor] = useState<string>();
  const [selected, setSelected] = useState('');
  const [created, setCreated] = useState<Claim | null>(null);
  const query = useSources(teacher, cursor);
  return <Panel title={teacher ? '可申报的授课、项目与劳务' : '部门待申报来源'}>
    {created && <p role="status">草稿已生成：{created.description} · {created.amount} {created.currency}　<PageLink to={claimPath(teacher, created.id)}>查看申报详情</PageLink></p>}
    <QueryState query={query}>{p => <>{p.items.length ? p.items.map(s => <article className="money-source" key={`${s.kind}:${s.id}`}>
      <div className="page-heading">
        <div><strong>{kindName(s.kind)} · {categoryName(s.category)}{s.lesson && ` · ${studentLabel(s)}`}</strong><small className="money-note">{s.occurredOn} · {s.description}</small></div>
        <strong>{s.lesson?.quote?.amount ? `${s.lesson.quote.amount} ${s.lesson.quote.currency}` : `${s.lesson?.quote?.units ?? s.basis} ${s.kind === 'lesson' ? '课时' : s.currency ?? ''}`}</strong>
        {s.kind === 'expense' && !teacher ? <PageLink to="/finance/expenses">登记预算支出</PageLink> : draftable(s.kind) && selected!==s.id && <button type="button" className="button outline" onClick={()=>{setSelected(s.id);setCreated(null);}}>填写申报</button>}
      </div>
      <details><summary>查看来源与依据</summary>
        <dl className="biz-facts"><div><dt>来源编号</dt><dd>{s.id}</dd></div><div><dt>收款对象</dt><dd>{payeeLabel(s)}<small className="money-note">编号：{s.payeeId}</small></dd></div>{s.studentId && <div><dt>关联学员编号</dt><dd>{s.studentId}</dd></div>}</dl>
        {s.lesson && <LessonFacts claim={s}/>}
      </details>
      {draftable(s.kind) && selected===s.id && <Draft key={s.id} teacher={teacher} source={s} accepted={c=>{setCreated(c); setSelected('');}} close={()=>setSelected('')}/>}
    </article>) : <Empty title="没有可申报来源">当前授权范围内未返回未申报的业务记录；不能手工生成费用来源。</Empty>}
    <Pager cursor={cursor} next={p.next} onChange={v=>{setSelected(''); setCursor(v);}}/></>}</QueryState></Panel>;
}
export function ClaimCollection({teacher, lessonsOnly = false, title}: {teacher: boolean; lessonsOnly?: boolean; title?: string}) {
  const {session} = useWorkspace();
  const [month, setMonth] = useState('');
  const [cursor, setCursor] = useState<string>();
  const [filter, setFilter] = useState('');
  const [category,setCategory] = useState('');
  const [keyword,setKeyword] = useState('');
  const query = useClaims(teacher, cursor, month);
  const page = query.data?.items;
  const categories = new Set(page?.filter(c=>!lessonsOnly || c.kind==='lesson').map(c=>c.category));
  const filters = <div className="pay-filters" role="group" aria-label={lessonsOnly?'已申报的授课记录':teacher?'我的申报与发放记录':'部门申报队列'}>
    {lessonsOnly && <span className="pay-dept" title={session.departmentName}>部门：{session.departmentName}</span>}
    <Field label="类别"><select aria-label="本页类别" value={category} onChange={e=>setCategory(e.target.value)}><option value="">全部</option>{Array.from(categories,v=><option key={v} value={v}>{categoryName(v)}</option>)}</select></Field>
    <Field label="月份"><input aria-label="发生月份" type="month" value={month} onChange={e=>{setMonth(e.target.value); setCursor(undefined);setCategory('');}}/></Field>
    <Field label="状态"><select aria-label="本页状态" value={filter} onChange={e=>setFilter(e.target.value)}><option value="">全部</option>{Object.entries(states).map(([value,name])=><option key={value} value={value}>{name}</option>)}{teacher && <option value="paid">已有发放记录</option>}</select></Field>
    {lessonsOnly && <input type="search" value={keyword} aria-label="搜索本页授课记录" placeholder="搜索学生、老师或授课内容" onChange={e=>setKeyword(e.target.value)}/>}
    {(category || month || filter || cursor || keyword) && <button className="text-action" type="button" onClick={()=>{setFilter('');setCategory('');setMonth('');setKeyword('');setCursor(undefined);}}>重置筛选</button>}
  </div>;
  const content = <QueryState query={query}>{p => {
    const term=keyword.trim();
    const rows=p.items.filter(c=>(!lessonsOnly || c.kind==='lesson') && (!category || c.category===category)
      && (!filter || (filter==='paid' ? c.allocations.length>0 : c.state===filter))
      && (!term || c.lesson?.studentName?.includes(term) || c.lesson?.teacherName?.includes(term) || c.description.includes(term) || c.lesson?.content.includes(term)));
    return <>
      {teacher ? <TeacherStatements rows={rows} month={month} showSections={!category && !filter}/> : <ReviewRows rows={rows} items={p.items} lessonsOnly={lessonsOnly}/>}
      <Pager cursor={cursor} next={p.next} onChange={v=>{setCategory('');setCursor(v);}}/>
    </>;
  }}</QueryState>;
  return teacher ? <>
    <div className="page-heading pay-heading"><PageTitle title={title!}>查看{month || '个人'}财务结算与历史财务发放记录</PageTitle>{filters}</div>
    {content}
  </> : <section className="panel pay-review">{filters}{content}</section>;
}
function CategoryList({rows}: {rows: (Claim|Source)[]}) {
  const groups = new Map<string, {kind: string; category: string; versions: Set<string>}>();
  for (const r of rows) {
    const key = `${r.kind}:${r.category}`;
    const group = groups.get(key) ?? {kind:r.kind,category:r.category,versions:new Set<string>()};
    if ('policyVersion' in r) group.versions.add(r.policyVersion);
    groups.set(key, group);
  }
  return groups.size ? <Grid heads={['费用类别','类型','类别代码','已使用政策版本']}>{Array.from(groups, ([key,g])=><tr key={key}><th scope="row">{categoryName(g.category)}</th><td>{kindName(g.kind)}</td><td>{g.category}</td><td>{Array.from(g.versions).join('、') || '—'}</td></tr>)}</Grid> : <Empty title="本页暂无费用类别">未返回可用于列示类别的授权记录。</Empty>;
}
export function Categories() {
  const {session} = useWorkspace();
  const [s, setS] = useState<string>();
  const [c, setC] = useState<string>();
  const sources = useSources(false, s);
  const claims = useClaims(false, c);
  return <><p className="biz-note">当前部门 {session.departmentId}。以下仅列出本部门来源或申报实际使用的类别，并非已发布政策的完整目录。费率、类别与生效版本须依批准件由独立运维发布。</p>
    <Panel title="授课类别许可范围"><p>以下是系统支持的类别组合，不表示当前部门已批准某类课时费。</p><dl className="biz-facts"><dt>所有授课方向</dt><dd>论文、专利、竞赛、其他</dd><dt>设计方向可另设</dt><dd>作品集、设计软件课</dd><dt>理工或经管方向可另设</dt><dd>绩点课</dd></dl></Panel>
    <Panel title="待申报来源中的类别"><QueryState query={sources}>{p=><><CategoryList rows={p.items}/><Pager cursor={s} next={p.next} onChange={setS}/></>}</QueryState></Panel>
    <Panel title="申报使用的类别与政策"><QueryState query={claims}>{p=><><CategoryList rows={p.items}/><Pager cursor={c} next={p.next} onChange={setC}/></>}</QueryState></Panel></>;
}
