import { useId, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useLocation } from '@tanstack/react-router';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { Empty } from '../../ui/Feedback';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { DeliveryLink, Facts, Field, StudentLink, ids, kinds, useBaseVersion, useBrowse, useIntakes, useKey, usePlanningOptions, useSave, uuid, type S } from './shared';
import { ServiceEditor } from './Delivery';
import { DeliveryActions } from './DeliveryActions';
import { Notice } from '../../ui/Design';
import { AcademicDialog } from './AcademicDialog';
import { LessonLedger } from '../teaching/LessonLedger';

const textFields = { level: '层次', targetSchool: '目标学校', destination: '最终去向', cohort: '届别', classType: '班型', serviceStatus: '服务状态' } as const;
const textKeys = Object.keys(textFields) as (keyof typeof textFields)[];
const intakeFilters = { cohort: '届别', level: '层次', majorName: '专业', serviceStatus: '服务状态', salesName: '销售负责人' };
const intakeKeys = Object.keys(intakeFilters) as (keyof typeof intakeFilters)[];
function intakeValue(item: S['AcademicIntake'], key: keyof typeof intakeFilters) {
  return key === 'salesName' ? item.salesName : item.serviceProfile[key];
}
export function Students() {
  const { filters, change } = useBrowse();
  const cursor = filters.cursor || undefined;
  const q = useIntakes(cursor);
  const [search, setSearch] = useState('');
  const [selected, setSelected] = useState<Partial<Record<keyof typeof intakeFilters, string>>>({});
  const term = search.trim().toLowerCase();
  const active = intakeKeys.some(key => selected[key]);
  return <>
    <div className="page-heading"><PageTitle title="入学规划" eyebrow="新生交接">查看签约交接与直接建档的学生，按履约计划调整服务与分配</PageTitle>
      <PageLink to="/academic/deliveries">查看交付计划</PageLink></div>
    <QueryState query={q}>{page => {
      const matches = page.items.filter(v =>
        intakeKeys.every(k => !selected[k] || selected[k] === intakeValue(v, k))
        && (!term || [v.customerName, v.studentId, v.id, v.serviceProfile.majorName, v.customerNumber, v.salesName, ...textKeys.map(k => v.serviceProfile[k])].some(value => value?.toLowerCase().includes(term))
          || v.deliveryItems.some(d => d.content.toLowerCase().includes(term))));
      return <>
        <div className="panel biz-toolbar academic-filters">
          <Field label="在本页查找学生或交接资料"><input type="search" value={search} placeholder="学生 / 编号 / 院校 / 交付" onChange={e => setSearch(e.target.value)} /></Field>
          {intakeKeys.map(key => {
            const values = new Set(page.items.map(item => intakeValue(item, key)).filter(Boolean));
            const value = selected[key] ?? '';
            return <Field label={intakeFilters[key]} key={key}>
              <select value={value} onChange={e => setSelected({ ...selected, [key]: e.target.value })}>
                <option value="">全部{intakeFilters[key]}</option>
                {value && !values.has(value) && <option value={value}>{value}（本页无）</option>}
                {[...values].map(v => <option value={v} key={v}>{v}</option>)}
              </select>
            </Field>;
          })}
          <button className="text-action" type="button" disabled={!search && !active} onClick={() => { setSearch(''); setSelected({}); }}>重置筛选</button>
          {search && <button type="button" className="text-action" onClick={() => setSearch('')}>清空搜索</button>}
        </div>
        <Panel title="新生入学规划" actions={<span role="status" className="badge" data-tone="blue">本页 {matches.length} / {page.items.length} 份交接单</span>}>
          {matches.length ? <div className="academic-intakes">
            <div className="academic-intake-head" aria-hidden="true"><span>编号</span><span>学生</span><span>层次</span><span>目标学校</span><span>届别</span><span>班型</span><span>专业</span><span>销售负责人</span><span>服务状态</span><span>交付</span><span>操作</span></div>
            {matches.map(v => <article key={v.id}>
              <details><summary>{v.customerNumber || v.studentId.slice(0, 8)}</summary><p>学生编号：{v.studentId}</p><p>交接单号：{v.id}</p></details>
              <h3>{v.customerName}{v.direct && <small className="badge" data-tone="blue">直接建档</small>}</h3>
              {(['level','targetSchool','cohort','classType'] as const).map(k => <span key={k}><span className="academic-mobile">{textFields[k]}：</span>{v.serviceProfile[k] || '—'}</span>)}
              {(['majorName', 'salesName'] as const).map(k => {
                const id = intakeValue(v, k);
                return <div key={k}><span className="academic-mobile">{intakeFilters[k]}：</span>
                  {id || '—'}
                </div>;
              })}
              <span><span className="academic-mobile">交接时服务状态：</span><span className="badge" data-tone={['在服','active'].includes(v.serviceProfile.serviceStatus ?? '') ? 'green' : 'blue'}>{v.serviceProfile.serviceStatus || '未填写'}</span></span>
              <span><span className="academic-mobile">交付：</span>{v.deliveryItems.length} 项</span>
              <div className="biz-actions"><PageLink to={`/academic/intakes/${encodeURIComponent(v.id)}`}>交接详情</PageLink><StudentLink id={v.studentId}>学生履约计划</StudentLink></div>
            </article>)}
          </div> : term || cursor || active ? <Empty title="本页没有匹配的交接单">请调整筛选条件或翻页继续查找。</Empty> : <Empty title="暂无新生交接">销售签约或管理员直接建档后，本部门的交接单将出现在这里。</Empty>}
          <footer className="academic-intake-footer">
            <span>本页 {matches.length} 份交接单</span>
            <Pager cursor={cursor} next={page.nextCursor} onChange={v => change('cursor', v)} />
          </footer>
        </Panel>
        <Notice tone="success">同一学生的多份交接单分别保留，筛选仅作用于本页。当前分配请查看学生履约计划。</Notice>
      </>;
    }}</QueryState>
  </>;
}
export function Intake({id}:{id:string}) {
  const {api} = useWorkspace(); const q = useQuery({ queryKey: [...useKey(),'intake',id], queryFn: async ({signal}) => dataOrThrow(await api.GET('/academic/intakes/{id}', { params: ids(id), signal })) });
  return <div className="academic-sheet">
    <div className="page-heading"><PageTitle title="新生交接详情" eyebrow="入学规划" /><PageLink to="/academic/students">返回新生交接</PageLink></div>
    <QueryState query={q}>{v => <Panel title={v.customerName} actions={<StudentLink id={v.studentId}>学生履约计划</StudentLink>}>
      <Notice tone="info">来源：{v.direct ? '直接建档' : '销售签约'}。教务只接收学生信息和服务安排，不接收款项明细或签约原件。当前分配以学生履约计划为准。</Notice>
      <h3 className="academic-group">入学信息</h3>
      <Facts pairs={[...textKeys.map(k => [textFields[k],v.serviceProfile[k]] as const),['入学日期',v.serviceProfile.entryDate],['专业',v.serviceProfile.majorName || v.serviceProfile.majorId],['学生档案 ID',v.studentId]]} />
      <h3 className="academic-group">销售交接</h3>
      <Facts pairs={[['客户编号',v.customerNumber],['销售负责人',v.salesName],['项目',v.project],['院校专业',v.schoolMajor],['微信名 / 网名',v.nickname],['手机号',v.phone],['跟进备注',v.note]]} />
      <h3 className="academic-group">交接交付项目 <span className="badge" data-tone="blue">{v.deliveryItems.length} 项</span></h3>
      {v.deliveryItems.length ? <div className="table-scroll academic-table"><table className="intake-deliverables">
        <thead><tr><th>类目</th><th>具体服务</th><th>验收标准</th><th>交付时间</th><th>状态</th><th>备注</th><th>授课教师</th></tr></thead>
        <tbody>{v.deliveryItems.map(d => <tr key={d.id}><td data-label="类目">{d.category || '—'}</td><td data-label="具体服务"><DeliveryLink id={d.id}>{d.content}</DeliveryLink></td>
          <td data-label="验收标准">{d.target || '—'}</td><td data-label="DDL">{d.deadline || '未设 DDL'}</td>
          <td data-label="状态">{d.status==='open'?'进行中':d.status==='done'?'已完成':d.status || '未填写'}</td><td data-label="备注">{d.notes || '—'}</td><td data-label="授课教师">{d.teacherName || '待分配'}　<PageLink to={`/academic/deliveries/${d.id}#assign`}>教师分配</PageLink></td></tr>)}</tbody>
      </table></div> : <Empty title="未登记交付项目">可前往学生履约计划新增服务。</Empty>}
      <p className="biz-note">交接单号：{v.id}</p>
    </Panel>}</QueryState>
  </div>;
}
type Plan = S['B2Plan'];
function PlanFacts({plan}:{plan:Plan}) {
  return <Facts pairs={[["计划编号",plan.leadId],["版本",plan.version],...textKeys.map(k => [textFields[k],plan[k]] as const),["入学日期",plan.entryDate],["专业编号",plan.majorId],["学管绑定编号",plan.advisorBindingId ?? '未指派']]} />;
}
type PlanContext = { plan: Plan; plans: Plan[]; studentName?: string; tasks?: S['B5PTask'][] };

function PlanEdit({plan,plans,studentName,tasks,advisorOnly,close}:PlanContext & {advisorOnly:boolean;close:()=>void}) {
  const {api} = useWorkspace(); const [original] = useState(plan); const [draft,setDraft] = useState(plan); const base = useBaseVersion(plan.version);
  const list = useId(); const patch: S['B2PlanPatch'] = {leadId:plan.leadId,expectedVersion:base.base};
  const options = usePlanningOptions();
  const due = options.data?.policy?.dueStatuses;
  const advisors = options.data?.advisors.filter(a => !a.majorId || a.majorId === draft.majorId);
  const advisor = advisors?.find(a => a.id === draft.advisorBindingId);
  const major = options.data?.majors.find(m => m.id === draft.majorId);
  for (const k of textKeys) if (draft[k] !== original[k]) patch[k] = draft[k];
  if ((draft.entryDate ?? '') !== (original.entryDate ?? '')) { if (draft.entryDate) patch.entryDate = draft.entryDate; else patch.clearEntryDate = true; }
  if ((draft.majorId ?? '') !== (original.majorId ?? '')) { if (draft.majorId) patch.majorId = draft.majorId; else patch.clearMajor = true; }
  if ((draft.advisorBindingId ?? '') !== (original.advisorBindingId ?? '')) { if (draft.advisorBindingId) patch.advisorBindingId = draft.advisorBindingId; else patch.clearAdvisor = true; }
  const save = useSave(async () => dataOrThrow(await api.PATCH('/academic/students/{id}/plan',{ params:ids(plan.studentId), body:patch })));
  const [taskKind, setTaskKind] = useState('');
  if (save.data) {
    const receipt = <div role="status"><p>计划已保存 · 版本 {save.data.version}</p><button className="button outline" onClick={close}>完成</button></div>;
    return advisorOnly ? <AcademicDialog title="学管分配已更新" pending={false} close={close}>{receipt}</AcademicDialog> : receipt;
  }
  const assignments = advisorOnly ? ['advisorBindingId'] as const : ['majorId','advisorBindingId'] as const;
  return <AcademicDialog title={[advisorOnly ? '更换负责学管' : '入学规划详情',studentName].filter(Boolean).join(' · ')} pending={save.isPending} close={close} wide={!advisorOnly}>
    {advisorOnly ? <>
      <span className="academic-context-tag">变更确认 · 请核对交接范围</span>
      <Notice tone="warning">仅修改本份计划，清空编号将撤销原学管分配。请确认交接后再保存。</Notice>
      <div className="academic-pair"><span>学生范围</span><strong>{studentName || plan.studentId} · {plan.classType || '服务计划'} · {plan.cohort || '未填届别'}</strong></div>
      <div className="academic-pair"><span>计划编号</span><div>{plan.leadId} · 版本 {plan.version}</div></div>
      <div className="academic-pair"><span>当前学管绑定</span><div>{plan.advisorBindingId || '未指派'}</div></div>
    </> : <Notice tone="info">{plan.classType || '服务计划'} · {plan.cohort || '未填届别'} · 版本 {plan.version}。这里只更新入学及履约安排，收款由财务办理。</Notice>}
    {base.stale && <PlanFacts plan={plan} />}
    <form onSubmit={save.submit} className={advisorOnly ? 'academic-advisor-edit' : 'academic-plan-edit'}>
    <h3 className="academic-group">{advisorOnly ? '新负责学管' : '入学信息'}</h3>
    <div className="biz-fields">
      {!advisorOnly && <>{textKeys.map(k => <Field key={k} label={textFields[k]}><input maxLength={4096} value={draft[k]} list={k === 'serviceStatus' ? `${list}-service` : undefined} onChange={e => setDraft({...draft,[k]:e.target.value})} /></Field>)}
        <datalist id={`${list}-service`}>{[...new Set([...(due ?? []), ...plans.map(p => p.serviceStatus)].filter(Boolean))].map(v => <option key={v} value={v} />)}</datalist>
        <Field label="入学日期"><input type="date" value={draft.entryDate ?? ''} onChange={e => setDraft({...draft,entryDate:e.target.value})} /></Field></>}
      {assignments.map(k => <Field key={k} label={k === 'advisorBindingId' ? '学管绑定编号' : '专业编号'}>
        <input aria-label={k === 'advisorBindingId' ? '学管绑定编号' : '专业编号'} value={draft[k] ?? ''} list={`${list}-${k}`} pattern={uuid} placeholder={k === 'advisorBindingId' ? '按姓名选择学管或输入绑定编号' : '按名称选择专业或输入编号'} onChange={e => setDraft({...draft,[k]:e.target.value.trim()})} />
        <datalist id={`${list}-${k}`}>{k === 'advisorBindingId'
          ? advisors?.map(a => <option key={a.id} value={a.id}>{a.name} · {a.majorId ? '本专业' : '全部门'}</option>)
          : options.data?.majors.map(m => <option key={m.id} value={m.id}>{m.name} · {m.code}</option>)}</datalist>
        {draft[k] && options.isSuccess && <small>{k === 'advisorBindingId' ? advisor?.name ?? '请核对学管的专业范围及在岗状态' : major?.name ?? '未匹配本部门专业'}</small>}
      </Field>)}
    </div>
    <QueryState query={options}>{({ policy }) => <>
      <p className="biz-note">候选学管限本部门且符合所选专业。清空学管绑定将撤销本计划的分配。</p>
      {!advisorOnly && <p className="biz-note">{!policy ? '本部门尚未发布跟进规则，保存规划不代表已纳入周跟进。'
        : !policy.dueStatuses.length ? '本部门所有服务状态均纳入周跟进。'
        : `周跟进范围：${policy.dueStatuses.join('、')}。${policy.dueStatuses.includes(draft.serviceStatus) ? '本计划在范围内。' : '本计划不在范围内，其他计划单独判断。'}`}</p>}
    </>}</QueryState>
    {advisorOnly && <div className="academic-advisor-diff" aria-live="polite">
      <div><small>原学管绑定</small>{plan.advisorBindingId || '未指派'}</div>
      <span aria-hidden="true">→</span>
      <div><small>新学管绑定</small>{draft.advisorBindingId || '未指派'}</div>
    </div>}
    {!advisorOnly && !!tasks?.length && <>
      <h3 className="academic-group">学生当前交付物 · 只读</h3>
      <p className="biz-note">含该学生所有服务计划。编辑或追加服务请先保存计划，再单独办理。</p>
      <div className="academic-chips" role="group" aria-label="按类别查看交付物">
        <button type="button" aria-pressed={!taskKind} onClick={() => setTaskKind('')}>全部</button>
        {[...new Set(tasks.map(t => t.kind))].map(k => <button type="button" key={k} aria-pressed={taskKind === k} onClick={() => setTaskKind(k)}>{kinds[k as keyof typeof kinds] ?? k}</button>)}
      </div>
      <div className="academic-plan-tasks">
        <div className="academic-plan-columns"><span>类别</span><span>交付内容 / 目标</span><span>交付时间</span><span>授课教师 / 状态</span></div>
        {tasks.filter(t => !taskKind || taskKind === t.kind).map(t => <div key={t.id}>
          <span className="badge" data-tone="blue">{kinds[t.kind as keyof typeof kinds] ?? t.kind}</span>
          <span>{t.content}<small>{t.target}</small></span><span>{t.deadline || '未设 DDL'}</span>
          <span>{t.teacherId ? `教师 ${t.teacherId.slice(0, 8)}` : '未指派'}<small>{t.status || (t.completed ? '已完成' : '未完成')}</small></span>
        </div>)}
      </div>
    </>}
    {base.guard}{save.notice}<div className="biz-actions"><button type="button" className="button outline" disabled={save.isPending} onClick={close}>取消</button><button className="biz-primary" disabled={save.blocked || base.stale || Object.keys(patch).length <= 2}>{advisorOnly ? '保存学管分配' : '保存计划'}</button></div>
    </form>
  </AcademicDialog>;
}
function PlanPanel({plan,plans,studentName,tasks,assign}:PlanContext & {assign:boolean}) {
  const {api} = useWorkspace();
  const [mode,setMode] = useState<'edit'|'advisor'|'history'|'create'|'lessons'|null>(assign ? 'advisor' : null);
  const q = useQuery({queryKey:[...useKey(),'planHistory',plan.leadId],enabled:mode === 'history',queryFn:async ({signal})=> dataOrThrow(await api.GET('/academic/plans/{id}/history',{params:ids(plan.leadId),signal}))});
  return <Panel title={`${plan.classType || '服务计划'} · ${plan.cohort || '未填届别'}`}>
    <PlanFacts plan={plan} />
    {!mode && <div className="biz-actions">
      <button className="button outline" onClick={() => setMode('edit')}>编辑计划</button>
      <button className="button outline" onClick={() => setMode('advisor')}>更换学管</button>
      <button className="button outline" onClick={() => setMode('history')}>计划历史</button>
      <button className="button outline" onClick={() => setMode('lessons')}>完整课次</button>
      <button className="biz-primary" onClick={() => setMode('create')}>新增服务</button>
    </div>}
    {(mode === 'edit' || mode === 'advisor') && <PlanEdit plan={plan} plans={plans} studentName={studentName} tasks={tasks} advisorOnly={mode === 'advisor'} close={() => setMode(null)} />}
    {mode === 'create' && <ServiceEditor studentId={plan.studentId} studentName={studentName} leadId={plan.leadId} close={() => setMode(null)} />}
    {mode === 'lessons' && <><LessonLedger planId={plan.leadId} /><button className="button outline" onClick={() => setMode(null)}>收起课次</button></>}
    {mode === 'history' && <><h3>计划历史</h3><QueryState query={q}>{r => r.items.length ? r.items.map(p => <details key={p.version}><summary>版本 {p.version} · {p.targetSchool || '未填目标学校'}</summary><PlanFacts plan={p} /></details>) : <Empty title="暂无计划历史">本计划尚无可见的修订记录。</Empty>}</QueryState><button className="button outline" onClick={() => setMode(null)}>收起历史</button></>}
  </Panel>;
}
function usePlans(id: string) {
  const {api} = useWorkspace();
  return useQuery({queryKey:[...useKey(),'plans',id],queryFn:async ({signal})=>dataOrThrow(await api.GET('/academic/students/{id}/plans',{params:ids(id),signal}))});
}

export function AdvisorEditor({ student, close }: { student: S['B2StudentRef']; close: () => void }) {
  const q = usePlans(student.studentId);
  const [lead, setLead] = useState('');
  const plans = q.isSuccess ? q.data.items : [];
  const plan = lead ? plans.find(p => p.leadId === lead) : plans.length === 1 ? plans[0] : undefined;
  if (plan) return <PlanEdit key={plan.leadId} plan={plan} plans={plans} studentName={student.name} advisorOnly close={close} />;
  return <AcademicDialog title={`更换负责学管 · ${student.name}`} pending={false} close={close}>
    <QueryState query={q}>{({ items }) => items.length ? <>
      <p className="biz-note">请选择要调整的服务计划。不同计划的学管须单独确认。</p>
      <div className="academic-choices">{items.map(p => <button key={p.leadId} type="button" onClick={() => setLead(p.leadId)}>
        <strong>{p.classType || '服务计划'} · {p.cohort || '未填届别'}</strong><small>计划 {p.leadId}</small><small>学管绑定：{p.advisorBindingId || '未指派'}</small>
      </button>)}</div>
    </> : <Empty title="尚无服务计划">暂无可调整的服务计划。</Empty>}</QueryState>
  </AcademicDialog>;
}

export function Student({id}:{id:string}) {
  const {api}=useWorkspace(); const key=useKey(); const q = usePlans(id);
  const profile = useQuery({queryKey:[...key,'profile',id],queryFn:async ({signal})=>dataOrThrow(await api.GET('/students/{id}/profile',{params:ids(id),signal}))});
  const services = useQuery({queryKey:[...key,'services',id],queryFn:async ({signal})=>dataOrThrow(await api.GET('/students/{id}/services',{params:ids(id),signal}))});
  const assign = useLocation({select: location => location.hash === 'advisor'});
  const [kind, setKind] = useState('');
  return <><PageTitle title="学生履约计划" eyebrow="新生入学">
    <div className="biz-actions"><PageLink to="/academic/students">返回新生交接</PageLink><PageLink to="/academic/overview">教学跟进总览</PageLink></div>
  </PageTitle>
  <QueryState query={profile}>{p => <Panel title={p.name}>
    <Facts pairs={[["学生编号",p.id],["院校",p.school],["年级",p.grade],["专业",p.major]]} />
    <div className="biz-actions"><PageLink to={`/students/${encodeURIComponent(id)}/360`}>学生 360 档案</PageLink><PageLink to={`/tickets?student=${encodeURIComponent(id)}`}>学生协同工单</PageLink></div>
  </Panel>}</QueryState>
  <QueryState query={q}>{r => r.items.length ? <div id="advisor">
    {assign && r.items.length > 1 && <p className="biz-note">该学生有多份服务计划。请核对计划编号，在相应计划中选择“更换学管”。</p>}
    {r.items.map(p => <PlanPanel plan={p} plans={r.items} key={p.leadId} assign={assign && r.items.length === 1}
      studentName={profile.isSuccess ? profile.data.name : undefined} tasks={services.isSuccess ? services.data.tasks : undefined} />)}
  </div> : <Empty title="尚无服务计划">签约计划将按记录分别显示。</Empty>}</QueryState>
  <Panel title="当前交付项目"><QueryState query={services}>{r => r.tasks.length ? <>
    <div className="academic-chips" aria-label="筛选交付物">
      <button type="button" aria-pressed={!kind} onClick={() => setKind('')}>全部</button>
      {[...new Set(r.tasks.map(t => t.kind))].map(k => <button type="button" key={k} aria-pressed={kind === k} onClick={() => setKind(k)}>{kinds[k as keyof typeof kinds] ?? k}</button>)}
    </div>
    <div className="table-scroll academic-table">
    <table><thead><tr><th>交付内容</th><th>验收标准</th><th>交付状态</th><th>DDL</th><th>操作</th></tr></thead>
      <tbody>{r.tasks.filter(t => !kind || t.kind === kind).map(t => <tr key={t.id}>
        <td><DeliveryLink id={t.id}>{t.content}</DeliveryLink></td><td data-label="验收标准">{t.target || '—'}</td>
        <td data-label="状态"><span className="badge" data-tone={t.completed ? 'green' : 'blue'}>{t.status || '未登记状态'}</span></td>
        <td data-label="DDL">{t.deadline || '未设 DDL'}</td><td><DeliveryActions id={t.id} /></td>
      </tr>)}</tbody>
    </table>
  </div></> : <Empty title="尚无交付">可为上方计划新增服务。</Empty>}</QueryState></Panel></>;
}
