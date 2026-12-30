import { useId, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useLocation, useRouter } from '@tanstack/react-router';
import { DeadlineHistory, DeliveryReminders } from './DeliveryReminders';
import { AcademicDialog } from './AcademicDialog';
import { Notice } from '../../ui/Design';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { Empty, Failure } from '../../ui/Feedback';
import { PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { DeliveryLink, Facts, Field, StudentLink, ids, kinds, useBaseVersion, useKey, useOverview, usePlanningOptions, useSave, uuid, type S } from './shared';

type Delivery = S['B2Delivery'];
export function TeacherField({ value, change, kind, required = false }: { value: string; change: (v: string) => void; kind: Delivery['kind']; required?: boolean }) {
  const list = useId(); const q = useOverview();
  const teachers = new Map<string, { name: string; active: number }>();
  if (q.isSuccess) for (const { delivery: d, teacherName } of q.data.items) {
    if (!d.teacherBindingId || d.kind !== kind) continue;
    const teacher = teachers.get(d.teacherBindingId) ?? { name: teacherName ?? '已指派教师', active: 0 };
    if (!d.completed) teacher.active++;
    teachers.set(d.teacherBindingId, teacher);
  }
  return <div className="academic-span">
    <Field label="教师绑定编号"><input required={required} value={value} onChange={e => change(e.target.value.trim())} list={list} pattern={uuid} placeholder="选择已见绑定或输入授权 UUID" /></Field>
    <datalist id={list}>{[...teachers].map(([id,t]) => <option key={id} value={id}>{t.name}</option>)}</datalist>
    {teachers.size > 0 && <div className="academic-choices">{[...teachers].map(([id,t]) =>
      <button key={id} type="button" onClick={() => change(id)} aria-pressed={value === id}>
        <span className="badge" data-tone="blue">{value === id ? '已选' : `${t.active} 项未完成`}</span>
        <strong>{t.name}</strong><small>{id}</small>
      </button>)}</div>}
    <p className="biz-note">候选来自本部门同类交付，不是完整师资名册。新教师须提供有效的角色绑定编号，不是用户编号。教师类别和专业资格在提交时核验。</p>
    {q.isError && <Failure error={q.error} retry={() => void q.refetch()} />}
  </div>;
}
export function DeliveryFacts({ d }: { d: Delivery }) {
  return <>
    <Facts pairs={[['服务类别', d.category || kinds[d.kind]], ['版本', d.version], ['交付 DDL', d.deadline || '未设 DDL'], ['交付内容', d.content], ['交付目标', d.target], ['备注', d.notes]]} />
    <h3 className="academic-group">服务人员与进度</h3>
    <Facts pairs={[['教师绑定编号', d.teacherBindingId ?? '无有效指派'], ['负责学管用户编号', d.advisorId], ['交付状态', <><span className="badge" data-tone={d.completed ? 'green' : 'blue'}>{d.status || '未填状态'}</span> · {d.completed ? '已完成' : '未完成'}</>]]} />
  </>;
}
export function ServiceEditor({ studentId, leadId, delivery, close, adjust = false, studentName }: {
  studentId: string; leadId: string; delivery?: Delivery; close: () => void; adjust?: boolean; studentName?: string;
}) {
  const { api } = useWorkspace(); const [original] = useState(delivery); const version = useBaseVersion(delivery?.version ?? 0);
  const [kind, setKind] = useState<Delivery['kind']>(original?.kind ?? 'other'); const [content,setContent] = useState(original?.content ?? ''); const [target,setTarget] = useState(original?.target ?? '');
  const [status,setStatus] = useState(original?.status ?? ''); const [date,setDate] = useState(original?.deadline ?? ''); const [notes,setNotes] = useState(original?.notes ?? ''); const [teacher,setTeacher] = useState('');
  const options = usePlanningOptions();
  const policy = options.data?.policy;
  const approved = policy && (policy.open.includes(status) || policy.completed.includes(status));
  const patch: S['B2DeliveryPatch'] = { expectedVersion: version.base };
  if (kind !== original?.kind) patch.kind = kind; if (content !== original?.content) patch.content = content.trim(); if (target !== original?.target) patch.target = target.trim(); if (status !== original?.status) patch.status = status.trim(); if (notes !== original?.notes) patch.notes = notes;
  if (date !== (original?.deadline ?? '')) { if (date) patch.deadline = date; else patch.clearDeadline = true; }
  const save = useSave(async () => delivery ? dataOrThrow(await api.PATCH('/academic/deliveries/{id}', { params: ids(delivery.id), body: patch })) : dataOrThrow(await api.POST('/academic/students/{id}/services', { params: ids(studentId), body: { leadId, kind, content: content.trim(), target: target.trim(), status: status.trim(), deadline: date || undefined, notes, teacherBindingId: teacher || undefined } })));
  if (save.data) return <AcademicDialog title={delivery ? '交付已更新' : '交付已创建'} pending={false} close={close}>
    <p role="status"><DeliveryLink id={save.data.id}>{save.data.content}</DeliveryLink> · DDL {save.data.deadline || '未设置'} · 版本 {save.data.version}</p>
    <div className="biz-actions"><button className="biz-primary" onClick={close}>完成</button></div>
  </AcademicDialog>;
  return <AcademicDialog title={adjust ? '调整交付 DDL' : delivery ? '修改交付' : '新增服务'} close={close} pending={save.isPending} wide={!delivery}>
    {adjust && delivery && <aside className="academic-deadline-context">
      <strong>{studentName || `学生 ${studentId.slice(0, 8)}`}</strong>
      <p>{delivery.content} · {delivery.status || '未填状态'}</p>
      <DeadlineHistory id={delivery.id} />
    </aside>}
    {original && !adjust && <p className="biz-note">{studentName && `${studentName} · `}原 DDL {original.deadline || '未设置'} · 版本 {version.base}</p>}
    {adjust && original && <>
      <span className="academic-context-tag">教务调整 · 版本 {version.base}</span>
      <div className="academic-pair"><span>关联交付</span><strong>{original.content}</strong></div>
      <div className="academic-pair"><span>原 DDL</span><time dateTime={original.deadline}>{original.deadline || '未设置'}</time></div>
    </>}
    {version.stale && delivery && <DeliveryFacts d={delivery} />}
    <form onSubmit={save.submit} className="academic-service" data-mode={adjust ? 'adjust' : delivery ? 'edit' : 'create'}>
      {!delivery && <>
        <h3 className="academic-group">交付物{studentName && ` · ${studentName}`}</h3>
        <div className="academic-chips" role="group" aria-label="服务类别">{Object.entries(kinds).map(([k,label]) =>
          <button type="button" key={k} aria-pressed={kind === k} onClick={() => { if (kind !== k) { setKind(k as Delivery['kind']); setTeacher(''); } }}>{label}</button>)}</div>
        {kind === 'other' && <p className="biz-note">在交付内容中填写具体服务名称。按其他类授课资格派师。</p>}
      </>}
      <div className="academic-service-fields">
        {!adjust && <>
          <Field label="交付内容"><textarea rows={1} required maxLength={2048} placeholder={!delivery ? '具体服务名称' : undefined} value={content} onChange={e => setContent(e.target.value)} /></Field>
          <Field label="交付目标"><textarea rows={1} required={!delivery || target !== original?.target} maxLength={2048} value={target} onChange={e => setTarget(e.target.value)} /></Field>
          <div className="biz-fields">
            {delivery && <Field label="服务类别"><select value={kind} onChange={e => setKind(e.target.value as Delivery['kind'])}>{Object.entries(kinds).map(([k,v]) => <option key={k} value={k}>{v}</option>)}</select></Field>}
            <Field label="交付状态"><select required value={status} disabled={!policy} onChange={e => setStatus(e.target.value)}>
              <option value="">选择已批准的交付状态</option>
              {status && !approved && <option disabled value={status}>{status} · 待核对</option>}
              <optgroup label="进行中">{policy?.open.map(s => <option key={s}>{s}</option>)}</optgroup>
              <optgroup label="已完成">{policy?.completed.map(s => <option key={s}>{s}</option>)}</optgroup>
            </select></Field>
          </div>
        </>}
        <Field label="交付 DDL"><input type="date" value={date} onChange={e => setDate(e.target.value)} /></Field>
        <div className="academic-span"><Field label="备注"><textarea rows={4} placeholder="可记录调整原因及后续安排" maxLength={4096} value={notes} onChange={e => setNotes(e.target.value)} /></Field></div>
      </div>
      {!delivery && <TeacherField value={teacher} change={setTeacher} kind={kind} />}
    <QueryState query={options}>{({policy: p}) => !p ? <Notice tone="warning">本部门尚未发布履约规则。请联系管理员发布后再保存交付。</Notice>
      : status && !approved ? <Notice tone="warning">{adjust ? '当前状态已不适用，请先在「修改交付」中更新状态。' : '原状态不在本部门当前规则内，请重新选择。'}</Notice>
      : <p className="biz-note">{p.completed.includes(status) ? '完成后不再自动提醒。' : `进行中的交付提前 ${p.nearDays} 天提醒，${p.overdueOnDeadline ? '截止当日' : '截止次日'}起计为逾期。`}
        {delivery && '清空日期将移除 DDL。'}{adjust ? '调整原因将随备注留存在交付历史。' : delivery && '更换服务类别前请核对已指派教师的资格。'}</p>}</QueryState>
    {version.guard}{save.notice}<div className="biz-actions">
      <button type="button" disabled={save.isPending} className="button outline" onClick={close}>取消</button>
      <button className="biz-primary" disabled={save.blocked || version.stale || !options.isSuccess || !approved || (!adjust && (!content.trim() || ((!delivery || target !== original?.target) && !target.trim()))) || (!!delivery && Object.keys(patch).length < 2)}>{delivery ? '保存交付' : '创建服务'}</button>
    </div></form>
  </AcademicDialog>;
}
function Assign({ d, close }: { d: Delivery; close: () => void }) {
  const { api } = useWorkspace(); const [teacher,setTeacher] = useState(''); const [revoke,setRevoke] = useState(false); const version = useBaseVersion(d.version);
  const options=useQuery({queryKey:[...useKey(),'eligible-teachers',d.id,d.version],retry:false,queryFn:async({signal})=>dataOrThrow(await api.POST('/academic/deliveries/bulk-assignment-options',{body:{items:[{id:d.id,expectedVersion:d.version}]},signal}))});
  const candidates=options.data?.items??[];
  const name=(binding?:string)=>candidates.find(item=>item.teacherBindingId===binding)?.name||binding;
  const save = useSave(async () => dataOrThrow(await api.PUT('/academic/deliveries/{id}/assignments', { params: ids(d.id), body: { expectedVersion: version.base, teacherBindingId: revoke ? undefined : teacher } })));
  if (save.data) return <AcademicDialog title="教师分配" pending={false} close={close}>
    <p role="status">{save.data.teacherBindingId ? `已指派：${name(save.data.teacherBindingId)}` : '已撤销指派'} · 版本 {save.data.version}</p>
    <div className="biz-actions"><button className="biz-primary" onClick={close}>完成</button></div>
  </AcademicDialog>;
  return <AcademicDialog title="教师分配" close={close} pending={save.isPending} wide>
    <Notice tone="info">{d.category || kinds[d.kind]} · {d.content} · 当前教师：{name(d.teacherBindingId) ?? '无'}</Notice>
    {version.stale && <DeliveryFacts d={d} />}
    <form onSubmit={save.submit}>
      {(d.teacherBindingId || revoke) && <label><input type="checkbox" checked={revoke} onChange={e => setRevoke(e.target.checked)} /> 撤销现有指派</label>}
      {!revoke && <QueryState query={options}>{page=>page.items.length ? <Field label="授课教师">
        <select aria-label="授课教师" required value={teacher} onChange={e=>setTeacher(e.target.value)}><option value="">请选择授课教师</option>
        {page.items.map(t=><option key={t.teacherBindingId} value={t.teacherBindingId}>{t.name} · {t.teacherBindingId.slice(0,8)}</option>)}</select>
      </Field> : <Notice tone="warning">本专业暂无具备该类目资格的在岗教师，请先在员工与权限中设置授课资格。</Notice>}</QueryState>}
      {version.guard}{save.notice}<div className="biz-actions">
        <button type="button" className="button outline" disabled={save.isPending} onClick={close}>取消</button>
        <button className="biz-primary" disabled={save.blocked || version.stale || (revoke ? !d.teacherBindingId : !candidates.some(t=>t.teacherBindingId===teacher) || teacher === d.teacherBindingId)}>{revoke ? '撤销指派' : '指派老师'}</button>
      </div>
    </form>
  </AcademicDialog>;
}
function useDelivery(id: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...useKey(), 'delivery', id], queryFn: async ({signal}) => dataOrThrow(await api.GET('/academic/deliveries/{id}', { params: ids(id), signal })) });
}

function ReportAction({ id, action, rows }: { id: string; action: string; rows?: S['B2OverviewItem'][] }) {
  const router = useRouter();
  const current = useDelivery(id);
  const close = () => void router.navigate({ to: '.', search: true, replace: true, resetScroll: false });
  if (!current.isSuccess) return <AcademicDialog title="交付详情" pending={false} close={close}>
    {current.isError ? <Failure error={current.error} retry={() => void current.refetch()} /> : <p role="status">正在读取交付…</p>}
  </AcademicDialog>;
  const d = current.data;
  const row = rows?.find(r => r.delivery.id === id && r.delivery.version === d.version && r.delivery.studentId === d.studentId);
  if (action === 'reminders') return <DeliveryReminders delivery={d} row={row} close={close} />;
  if (action === 'assign') return <Assign d={d} close={close} />;
  return <ServiceEditor delivery={d} studentId={d.studentId} studentName={row?.studentName} leadId={d.leadId} close={close} adjust={action === 'adjust'} />;
}

export function ReportOverlay({ rows }: { rows?: S['B2OverviewItem'][] }) {
  const overlay = useLocation({ select: location => location.state.deliveryOverlay });
  return overlay && <ReportAction key={`${overlay.action}:${overlay.id}`} {...overlay} rows={rows} />;
}

export function DeliveryDetail({ id }: { id: string }) {
  const { api } = useWorkspace(); const key = useKey();
  const router = useRouter(); const location = useLocation();
  const mode = ['deadline', 'assign', 'history', 'reminders'].includes(location.hash) ? location.hash : null;
  const setMode = (next: string | null) => void router.navigate({ href: location.pathname + location.searchStr + (next ? `#${next}` : ''), replace: true });
  const current = useDelivery(id);
  const history = useQuery({ enabled: mode === 'history', queryKey: [...key,'deliveryHistory',id], queryFn: async ({signal}) => dataOrThrow(await api.GET('/academic/deliveries/{id}/history', { params: ids(id), signal })) });
  return <><div className="page-heading"><PageTitle eyebrow="教务履约" title="交付详情" /><PageLink to="/academic/deliveries">全部交付</PageLink></div>
    <QueryState query={current}>{d => <>
    <Panel title={d.content} actions={<div className="biz-actions"><StudentLink id={d.studentId}>学生履约计划</StudentLink><PageLink to={`/tickets?student=${encodeURIComponent(d.studentId)}`}>学生协同工单</PageLink></div>}>
      {mode === 'reminders' ? <details><summary>查看交付详情 · DDL {d.deadline || '未设'} · {d.status}</summary><DeliveryFacts d={d} /></details> : <DeliveryFacts d={d} />}
      {!mode && <div className="biz-actions">{Object.entries({deadline: '修改交付', assign: '教师分配', reminders: '人工催办', history: '交付历史'}).map(([m,label]) => <button className={m === 'deadline' ? 'biz-primary' : 'button outline'} key={m} onClick={() => setMode(m)}>{label}</button>)}</div>}
    </Panel>
    {mode === 'deadline' && <div id="deadline"><ServiceEditor delivery={d} studentId={d.studentId} leadId={d.leadId} close={() => setMode(null)} /></div>}
    {mode === 'assign' && <div id="assign"><Assign d={d} close={() => setMode(null)} /></div>}
    {mode === 'reminders' && <DeliveryReminders delivery={d} close={() => setMode(null)} />}
    {mode === 'history' && <Panel title="交付历史" actions={<button className="button outline" onClick={() => setMode(null)}>收起历史</button>}><QueryState query={history}>{r => r.items.length ? r.items.map(v => <details key={v.version}><summary>版本 {v.version} · {v.content}</summary><DeliveryFacts d={v} /></details>) : <Empty title="暂无修订记录">当前交付尚无可见历史。</Empty>}</QueryState></Panel>}</>}</QueryState></>;
}
