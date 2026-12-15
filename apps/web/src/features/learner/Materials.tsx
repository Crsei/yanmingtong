import { useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { DownloadFile, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { categories, FrozenNotice, label, Stamp, useLearnerWrite, useResults, type StudentSchema } from './shared';

type Material = StudentSchema['B5PMaterial'];
type Task = StudentSchema['B5PTask'];

function TaskOptions({ tasks, category }: { tasks: Task[]; category: Material['category'] }) {
  return <>{tasks.filter(task => task.kind === category).map(task => <option key={task.id} value={task.id}>{task.content} · {task.target} · {task.deadline ?? '未设截止日期'}</option>)}</>;
}
function NewMaterial({ studentId, tasks }: { studentId: string; tasks: Task[] }) {
  const { api } = useWorkspace();
  const [file, setFile] = useState<StudentSchema['FileView'] | null>(null);
  const [category, setCategory] = useState<Material['category']>('paper');
  const [title, setTitle] = useState('');
  const [deliveryId, setDeliveryId] = useState('');
  const [uploadKey, resetUpload] = useState(0);
  const change = useLearnerWrite(async (body: StudentSchema['B5PMaterialInput']) => {
    const saved = dataOrThrow(await api.POST('/student/me/materials', { body }));
    setTitle(''); setDeliveryId(''); setFile(null); resetUpload(k => k + 1);
    return `已保存${saved.deliveryId ? '并关联任务' : '为私有材料'}：${saved.title}`;
  });
  return <><p className="biz-note">文件上传完成后才可新增。默认仅自己可见；选择同类别的本人任务后，该任务当前有权查看的人员才可访问。</p>
    <PrivateUpload key={`${studentId}/${uploadKey}`} purpose="student_material" resourceId={studentId} label="材料文件" onReady={setFile} disabled={change.locked} />
    <form className="biz-fields" onSubmit={e => { e.preventDefault(); if (file && !change.locked) change.submit({ fileId: file.id, title: title.trim(), category, ...(deliveryId && { deliveryId }) }); }}>
      <label className="biz-field">材料名称<input required maxLength={1024} value={title} onChange={e => setTitle(e.target.value)} disabled={change.busy} /></label>
      <label className="biz-field">材料类别<select value={category} disabled={change.busy} onChange={e => { const next = categories.find(c => c === e.target.value); if (next) { setCategory(next); setDeliveryId(''); } }}>{categories.map(c => <option key={c} value={c}>{label(c)}</option>)}</select></label>
      <label className="biz-field">关联任务<select value={deliveryId} disabled={change.busy} onChange={e => setDeliveryId(e.target.value)}><option value="">不关联，仅自己可见</option><TaskOptions tasks={tasks} category={category} /></select></label>
      <div className="biz-actions"><button className="biz-primary" disabled={!file || !title.trim() || change.locked}>新增个人材料</button></div>{change.feedback}
    </form></>;
}
function SavedMaterial({ material: m, tasks, frozen }: { material: Material; tasks: Task[]; frozen: boolean }) {
  const { api } = useWorkspace();
  const [selected, setSelected] = useState(m.deliveryId ?? '');
  const task = m.deliveryId ? tasks.find(t => t.id === m.deliveryId) : undefined;
  const change = useLearnerWrite(async (deliveryId: string | null) => {
    const result = dataOrThrow(await api.PUT('/student/me/materials/{id}/task', { params: { path: { id: m.id } }, body: deliveryId ? { deliveryId } : {} }));
    setSelected(result.deliveryId ?? '');
    return result.deliveryId ? `已更新「${result.title}」的任务关联。` : `已撤回「${result.title}」的共享。`;
  });
  return <article className="biz-card"><p className="eyebrow">{label(m.category)} · <Stamp value={m.createdAt} /></p><h3>{m.title}</h3>
    <p>{m.deliveryId ? `已关联任务：${task?.content || '原任务'}` : '私有 · 未关联任务'}</p><DownloadFile id={m.fileId}>下载个人材料</DownloadFile>
    {!frozen && <label className="biz-field">共享给任务<select value={selected} disabled={change.locked} onChange={e => setSelected(e.target.value)}><option value="">选择同类别任务</option><TaskOptions tasks={tasks} category={m.category} /></select></label>}
    <div className="biz-actions">{!frozen && <button type="button" className="button outline" disabled={change.locked || !selected || selected === m.deliveryId} onClick={() => change.submit(selected)}>保存关联</button>}{m.deliveryId && <button type="button" className="button outline" onClick={() => change.submit(null)} disabled={change.locked}>撤回共享</button>}</div>{change.feedback}</article>;
}
export function Materials({ data }: { data: StudentSchema['B5PDashboard'] }) {
  const results = useResults();
  return <QueryState query={results}>{r => { const frozen = r.admission?.frozen === true; return <>
    <Panel title="上传个人材料">{frozen ? <FrozenNotice /> : <NewMaterial key={data.profile.id} studentId={data.profile.id} tasks={data.tasks} />}</Panel>
    <Panel title="材料清单">{data.materials.length ? <div className="biz-cards">{data.materials.map(m => <SavedMaterial key={m.id} material={m} tasks={data.tasks} frozen={frozen} />)}</div> : <Empty title="暂无个人材料">上传文件并保存后，可在这里管理任务共享。</Empty>}</Panel></>; }}</QueryState>;
}
