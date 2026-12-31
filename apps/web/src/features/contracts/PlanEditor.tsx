import { useRef, useState, type FormEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { Panel } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { useSalesChoices } from '../sales/CreateSalesLead';
import { salesKeys } from '../sales/model';
import { planRead, type Schema } from './data';

type Profile = Schema['ServiceProfile'];
type Row = Schema['DraftDelivery'] & { rowKey: string };
type Draft = { version: number; profile: Profile; rows: Row[] };
const profileFields = [
  ['level', '层次'], ['cohort', '届别'], ['targetSchool', '目标学校'], ['classType', '班型'],
  ['destination', '最终去向'], ['entryDate', '入学时间'], ['serviceStatus', '服务状态'],
] as const;
const rowFields = [['content', '交付内容'], ['target', '交付目标'], ['deadline', '交付截止日期'], ['status', '当前状态'], ['notes', '备注']] as const;
export function MajorPicker({value,change,required=false}:{value?:string;change:(id:string)=>void;required?:boolean}) {
  const options=useSalesChoices();
  const majors=options.data?.majors??[];
  const chosen=majors.find(v=>v.id===value);
  return <label className="biz-field"><span>{required?'* ':''}专业</span>
    <select value={chosen?.id??''} onChange={e=>change(e.target.value)} required={required} aria-label="专业">
      <option value="">请选择专业</option>
      {(['设计','理工','文科'] as const).map(track=>{
        const major=majors.find(m=>m.name===track);
        return <option key={track} value={major?.id??track} disabled={!major}>{track}</option>;
      })}
    </select>
    {chosen && <small>教务负责人 · {chosen.head}</small>}
    {options.isError ? <small role="alert">专业加载失败</small> : options.isSuccess && majors.length<3 && <small>请在“部门与专业”中补齐教务负责人。</small>}
  </label>;
}
function fromPlan(p: Schema['PlanView']): Draft {
  return { version: p.version, profile: p.serviceProfile, rows: p.deliveryItems.map(r => ({ ...r, rowKey: r.id })) };
}
export function PlanSummary({ plan }: { plan: Schema['PlanView'] }) {
  return <><dl className="biz-facts contract-plan-facts"><div><dt>专业</dt><dd>{plan.serviceProfile.majorName || '未指定'}</dd></div>{profileFields.map(([k, label]) => <div key={k}><dt>{label}</dt><dd>{plan.serviceProfile[k] || '未填写'}</dd></div>)}</dl>
    <h3>交付清单</h3>{plan.deliveryItems.length ? <ol>{plan.deliveryItems.map(row => <li key={row.id}><strong>{row.category && row.category+' · '}{row.content}</strong>　{row.teacherName||'待派师'}<dl className="biz-facts">{rowFields.slice(1).map(([k, label]) => <div key={k}><dt>{label}</dt><dd>{row[k] || '未填写'}</dd></div>)}</dl></li>)}</ol> : <p>尚无交付条目。</p>}</>;
}

export function PlanEditor({ id, plan, locked, setDirty, reload }: { id: string; plan: Schema['PlanView']; locked: boolean; setDirty?: (dirty: boolean) => void; reload: () => Promise<void> }) {
  const { api } = useWorkspace();
  const cache = useQueryClient();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [saved, setSaved] = useState<number>();
  const [error, setError] = useState('');
  const [review, setReview] = useState(false);
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const needsReview = review || (!!draft && draft.version !== plan.version);
  const current = draft ?? fromPlan(plan);
  function change(next: Draft) { setDraft(next); setDirty?.(true); setSaved(undefined); setError(''); }
  function move(i: number, step: number) {
    const rows = [...current.rows];
    [rows[i], rows[i + step]] = [rows[i + step]!, rows[i]!];
    change({ ...current, rows });
  }
  function discard() { setDraft(null); setDirty?.(false); setReview(false); setError(''); }
  async function save(e: FormEvent) {
    e.preventDefault();
    if (!draft || locked || needsReview || inFlight.current) return;
    inFlight.current = true; setBusy(true); setError('');
    try {
      // Only the server-issued id follows an existing item through reorder/edit; a new row has no id on the wire.
      const updated = dataOrThrow(await api.PUT('/sales/leads/{id}/plan', { params: { path: { id } }, body: {
        expectedVersion: draft.version,
        serviceProfile: Object.fromEntries(Object.entries(draft.profile).filter(([, value]) => value !== '')),
        deliveryItems: draft.rows.map(({ id: deliveryId, content, target, deadline, status, notes, category }) => ({
          id: deliveryId, category:category||undefined, content, target: target || undefined, deadline: deadline || undefined, status: status || undefined, notes: notes || undefined,
        })),
      } }));
      cache.setQueryData(planRead(api, id).queryKey, updated); discard();
      await Promise.all([reload(), cache.invalidateQueries({ queryKey: salesKeys.detail(id) }), cache.invalidateQueries({ queryKey: salesKeys.lists })]);
      setSaved(updated.version);
    } catch (err) {
      setError(explain(err));
      if (!(err instanceof ApiFailure) || err.status >= 500 || [401, 403, 404, 409].includes(err.status)) {
        setReview(true); await reload();
      }
    } finally { inFlight.current = false; setBusy(false); }
  }
  return <Panel title="初始服务与交付规划" actions={<span className="badge" data-tone={draft ? 'amber' : 'blue'}>{draft ? '未保存' : `版本 ${current.version}`}</span>}>
    <Notice>选择服务专业，签单后由对应教务负责人按交付类目派师。</Notice>
    {error && <p role="alert" className="error-panel">{error}</p>}
    {saved !== undefined && <p role="status">已保存服务规划，版本 {saved}。</p>}
    {needsReview && <div role="alert"><p>请核对服务端规划（版本 {plan.version}）与下方草稿；不会自动覆盖任何修改。</p><details><summary>查看服务端规划</summary><PlanSummary plan={plan}/></details>
      <button type="button" className="button outline" disabled={busy} onClick={discard}>采用服务端规划并重新编辑</button></div>}
    <form onSubmit={save}><fieldset className="contract-form" disabled={locked || busy || needsReview}><legend>学生服务初始信息</legend><div className="biz-fields">
      <MajorPicker value={current.profile.majorId} change={majorId=>change({...current,profile:{...current.profile,majorId,majorName:undefined,advisorId:undefined}})}/>
      {profileFields.map(([k, label]) => <label className="biz-field" key={k}>{label}<input type={k === 'entryDate' ? 'date' : 'text'} maxLength={128}
        value={current.profile[k] ?? ''} onChange={e => change({ ...current, profile: { ...current.profile, [k]: e.target.value } })}/></label>)}
    </div><h3>交付清单</h3><datalist id="service-categories">{['论文','作品集','文书','竞赛','专利'].map(v=><option key={v}>{v}</option>)}</datalist>{current.rows.map((row, i) => <fieldset className="contract-delivery" key={row.rowKey}><legend>交付 {i + 1}</legend><div className="biz-fields">
      <label className="biz-field">交付类目<input list="service-categories" maxLength={40} value={row.category??''} onChange={e=>change({...current,rows:current.rows.map((r,j)=>i===j?{...r,category:e.target.value}:r)})}/></label>
      {rowFields.map(([k, label]) => <label key={k} className="biz-field">{label}<input type={k === 'deadline' ? 'date' : 'text'} required={k === 'content'} maxLength={k === 'status' ? 128 : 2048}
        value={row[k] ?? ''} onChange={e => change({ ...current, rows: current.rows.map((r, j) => j === i ? { ...r, [k]: e.target.value } : r) })}/></label>)}
    </div><div className="biz-actions"><button className="text-action" type="button" disabled={!i} onClick={() => move(i, -1)}>上移</button><button className="text-action" type="button" disabled={i === current.rows.length - 1} onClick={() => move(i, 1)}>下移</button>
      <button className="text-action" type="button" onClick={() => change({ ...current, rows: current.rows.filter((_, j) => j !== i) })}>移除交付</button></div></fieldset>)}
      {!current.rows.length && <p className="biz-note">尚无交付条目。</p>}
      <div className="biz-actions"><button className="button outline" type="button" disabled={current.rows.length >= 100} onClick={() => change({ ...current, rows: [...current.rows, { rowKey: crypto.randomUUID(), content: '' }] })}>添加交付</button>
      <button className="biz-primary" type="submit" disabled={!draft}>保存服务规划</button>{draft && <button type="button" className="text-action" onClick={discard}>放弃修改</button>}</div>
    </fieldset></form></Panel>;
}
