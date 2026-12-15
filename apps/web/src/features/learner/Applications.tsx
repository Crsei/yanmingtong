import { useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { PageLink, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { FrozenNotice, label, Stamp, useLearnerWrite, useResults, type StudentSchema } from './shared';

type Application = StudentSchema['B5PApplication'];
type Transition = StudentSchema['B5PTransition'];
type Results = StudentSchema['B5POwnResults'];
const transitions: Record<string, readonly Transition['stage'][]> = {
  submitted: ['interview', 'offered', 'rejected', 'withdrawn'],
  interview: ['interviewed', 'rejected', 'withdrawn'],
  interviewed: ['offered', 'rejected', 'withdrawn'],
};
export function Apply({ id, results }: { id: string; results: Results }) {
  const { api } = useWorkspace();
  const [note, setNote] = useState('');
  const change = useLearnerWrite(async (body: StudentSchema['B5PApplyInput']) => {
    const saved = dataOrThrow(await api.POST('/student/me/applications', { body }));
    return `已登记「${saved.title}」：${label(saved.stage)}`;
  });
  const existing = results.applications.find(a => a.opportunityId === id);
  return existing ? <p>投递状态：{label(existing.stage)} · <PageLink to="/student/applications">查看我的投递</PageLink></p> : results.admission?.frozen ? <p className="biz-note">已归档，无法登记新投递。</p> : <form className="biz-fields" onSubmit={e => { e.preventDefault(); change.submit({ opportunityId: id, ...(note.trim() && { note: note.trim() }) }); }}>
    <p className="biz-note">仅登记已发生的投递，不会向院校提交申请。</p><label className="biz-field">投递说明<textarea value={note} maxLength={1024} disabled={change.locked} onChange={e => setNote(e.target.value)} /></label><div className="biz-actions"><button className="biz-primary" disabled={change.locked}>登记投递</button></div>{change.feedback}</form>;
}

function ApplicationCard({ app, frozen }: { app: Application; frozen: boolean }) {
  const { api } = useWorkspace();
  const change = useLearnerWrite(async (body: Transition) => {
    const saved = dataOrThrow(await api.POST('/student/me/applications/{id}/transitions', { params: { path: { id: app.id } }, body }));
    return `已更新至${label(saved.stage)} · 版本 ${saved.version}`;
  });
  const next = transitions[app.stage];
  return <article className="biz-card"><p className="eyebrow">{label(app.kind)} · {app.school}</p><h3>{app.title}</h3><p>当前阶段：<strong>{label(app.stage)}</strong> · 版本 {app.version}</p>
    <h4>阶段历史</h4><ol>{app.history.map(event => <li key={event.version}><strong>{label(event.stage)}</strong> · <Stamp value={event.recordedAt} /> · 版本 {event.version}{event.note && <p>{event.note}</p>}</li>)}</ol>
    {!frozen && next && <form key={app.version} className="biz-fields" onSubmit={e => { e.preventDefault(); const values = new FormData(e.currentTarget); const stage = next.find(s => s === values.get('stage')); if (stage) change.submit({ expectedVersion: app.version, stage, note: String(values.get('note')).trim() }); }}>
      <label className="biz-field">下一阶段<select name="stage" required defaultValue="" disabled={change.locked}><option value="">请选择</option>{next.map(s => <option key={s} value={s}>{label(s)}</option>)}</select></label>
      <label className="biz-field">阶段说明<textarea name="note" required maxLength={1024} disabled={change.locked} /></label><div className="biz-actions"><button className="button outline" disabled={change.locked}>更新阶段</button></div>
    </form>}{change.feedback}</article>;
}
function FinalOutcome({ data }: { data: Results }) {
  const { api } = useWorkspace();
  const [outcome, setOutcome] = useState<StudentSchema['B5POutcomeInput']['outcome'] | ''>('');
  const change = useLearnerWrite(async (body: StudentSchema['B5POutcomeInput']) => {
    const saved = dataOrThrow(await api.POST('/student/me/outcome', { body }));
    return `已登记最终结果：${label(saved.outcome)} · 版本 ${saved.version}`;
  });
  const r = data.admission;
  if (r) return <><dl className="biz-facts"><div><dt>录取结果</dt><dd>{label(r.outcome)}</dd></div><div><dt>最终去向</dt><dd>{r.destination || '未登记去向'}</dd></div><div><dt>关联投递</dt><dd>{r.applicationId ? data.applications.find(a => a.id === r.applicationId)?.title ?? '关联记录不可见' : '未关联投递'}</dd></div><div><dt>档案状态</dt><dd>{r.frozen ? '已归档' : '未归档'} · 版本 {r.version}</dd></div></dl><p className="biz-note">已登记的最终结果不能由学生覆盖，如需更正请联系有相应授权的工作人员。</p>{change.feedback}</>;
  const allowed = outcome === 'admitted' ? data.applications.filter(a => a.stage === 'offered') : data.applications;
  return <form className="biz-fields" onSubmit={e => { e.preventDefault(); if (!outcome) return; const f = new FormData(e.currentTarget); const destination = String(f.get('destination')).trim(), applicationId = String(f.get('applicationId')); change.submit({ outcome, ...(destination && { destination }), ...(applicationId && { applicationId }), reason: String(f.get('reason')).trim() }); }}>
    <p className="biz-note">登记本人最终结果后不能自行更正。线下去向可独立登记；如为录取，关联投递必须已获得录取。</p>
    <label className="biz-field">录取结果<select required value={outcome} disabled={change.locked} onChange={e => { const v = e.target.value; if (v === '' || v === 'admitted' || v === 'not_admitted' || v === 'other') setOutcome(v); }}><option value="">请选择</option>{['admitted', 'not_admitted', 'other'].map(s => <option key={s} value={s}>{label(s)}</option>)}</select></label>
    <label className="biz-field">最终去向<input name="destination" required={outcome === 'admitted'} maxLength={1024} disabled={change.locked} /></label>
    <label className="biz-field">关联投递<select key={outcome} name="applicationId" defaultValue="" disabled={change.locked}><option value="">不关联投递</option>{allowed.map(a => <option key={a.id} value={a.id}>{a.title} · {a.school} · {label(a.stage)}</option>)}</select></label>
    <label className="biz-field">登记原因<textarea required maxLength={1024} name="reason" disabled={change.locked} /></label><div className="biz-actions"><button className="biz-primary" disabled={change.locked || !outcome}>登记最终结果</button></div>{change.feedback}</form>;
}
export function Applications() {
  const results = useResults();
  return <QueryState query={results}>{data => <>{data.admission?.frozen && <FrozenNotice />}<Panel title="我的投递" actions={<PageLink to="/student/admissions">浏览资讯并登记投递</PageLink>}>
    {data.applications.length ? <div className="biz-cards">{data.applications.map(app => <ApplicationCard key={app.id} app={app} frozen={data.admission?.frozen === true} />)}</div> : <Empty title="暂无投递记录">在已发布的夏令营或预推免资讯中登记实际投递。</Empty>}</Panel><Panel title="最终录取结果"><FinalOutcome data={data} /></Panel></>}</QueryState>;
}
