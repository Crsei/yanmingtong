import { useId, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { Empty } from '../../ui/Feedback';
import { DownloadFile, PageTitle, Pager, QueryState } from '../../ui/Business';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { Notice } from '../../ui/Design';
import { Field, ids, useBaseVersion, useIntakes, useKey, useOverview, useSave, uuid, type S } from './shared';
import { MaterialDispatch } from './MaterialDispatch';
import { useLibrary } from '../teaching/common';
import '../teaching/teaching.css';

const categories: Record<S['B3MaterialInput']['category'],string> = { lecture:'讲座',skills:'技能课',text:'文本' };
function FilePrompt({ text }: { text: string }) {
  return <>
    <svg aria-hidden="true" width="61" height="56" viewBox="0 0 61 56" fill="none">
      <rect x="3" y="4" width="48" height="42" rx="7" fill="currentColor" />
      <path d="M8 37l13-16 10 11 6-7 8 12z" fill="white" /><circle cx="37" cy="15" r="4.5" fill="white" />
      <path d="M56 14v28a9 9 0 0 1-9 9H17" stroke="currentColor" strokeWidth="4" strokeLinecap="round" />
    </svg>
    <span className="biz-primary">{text}</span>
  </>;
}

function CatalogForm({ done, close }: { done: (id: string) => void; close: () => void }) {
  const {api,session}=useWorkspace(); const [title,setTitle]=useState(''); const [category,setCategory]=useState<S['B3MaterialInput']['category']>('lecture'); const [file,setFile]=useState<S['FileView']|null>(null);
  const save=useSave(async ()=>{ if (!file) throw new Error('请先确认资料文件。'); return dataOrThrow(await api.POST('/academic/library',{body:{title:title.trim(),category,fileId:file.id}})); });
  if (save.data) return <div role="status" className="academic-upload-result">
    <p>资料已入库 · 版本 {save.data.version}。尚未对师生开放。</p>
    <button className="button outline" type="button" onClick={close}>完成</button>
    <button className="biz-primary" type="button" onClick={()=>done(save.data!.id)}>设置开放范围</button>
  </div>;
  return <section className="academic-upload" aria-label="新增资料">
    <PrivateUpload purpose="library_material" resourceId={session.departmentId} disabled={save.isPending} label="资料文件"
      picker={<FilePrompt text={file ? '更换资料' : '上传资料'} />} onReady={next => {
      setFile(next);
      if (next && !title.trim()) setTitle(next.filename.slice(0,128));
    }} />
    <div>
      <h2>自动识别文件信息</h2>
      <div className="biz-fields academic-file-info">
        <Field label="资料标题"><input autoFocus required maxLength={128} placeholder="可编辑文件名" value={title} onChange={e=>setTitle(e.target.value)} /></Field>
        <Field label="文件格式"><input readOnly value={file?.contentType.split('/')[1]?.toUpperCase() ?? '—'} /></Field>
        <Field label="文件大小"><input readOnly value={file ? `${(file.size / 1024).toFixed(1)} KiB` : '—'} /></Field>
        <Field label="所属部门"><input readOnly value={session.departmentName} /></Field>
        <Field label="资料分类"><select value={category} onChange={e=>setCategory(e.target.value as S['B3MaterialInput']['category'])}>{Object.entries(categories).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></Field>
      </div>
      {save.notice}<div className="biz-actions"><button type="button" className="button outline" disabled={save.isPending} onClick={close}>取消</button>
        <button type="button" className="biz-primary" disabled={!file || !title.trim() || save.blocked} onClick={()=>save.submit()}>加入资料库</button>
      </div>
    </div>
  </section>;
}
function BindingList({label,selected,choose,options}:{label:string;selected:string[];choose:(v:string[])=>void;options:Map<string,string>}) {
  const [value,setValue]=useState(''); const list=useId(); const valid = new RegExp(`^${uuid}$`).test(value) && !selected.includes(value.toLowerCase());
  return <fieldset><legend>{label === '学管绑定编号' ? '开放给学管' : '开放给课任老师'}</legend><Field label={label}><input pattern={uuid} list={list} value={value} placeholder="选择已见绑定或输入获准 UUID" onChange={e=>setValue(e.target.value.trim())}/></Field><datalist id={list}>{[...options].map(([id,n])=><option key={id} value={id}>{n}</option>)}</datalist><button type="button" className="button outline" disabled={!valid} onClick={()=>{choose([...selected,value.toLowerCase()]);setValue('');}}>添加{label === '学管绑定编号' ? '学管' : '老师'}</button>{value && !valid && <p>需要有效且未重复的绑定编号。</p>}{selected.length ? <ul>{selected.map(id=><li key={id}>{options.get(id)} {id} <button type="button" className="button outline" aria-label={`移除${id}`} onClick={()=>choose(selected.filter(x=>x!==id))}>移除</button></li>)}</ul> : <p>拟开放名单为空</p>}</fieldset>;
}
function Audience({material,close}:{material:S['B3Material'];close:()=>void}) {
  const {api}=useWorkspace(); const key=useKey(); const version=useBaseVersion(material.version); const [cursor,setCursor]=useState<string>(); const intake=useIntakes(cursor); const overview=useOverview();
  const [advisor,setAdvisor]=useState<string[]>([]); const [teachers,setTeachers]=useState<string[]>([]); const [students,setStudents]=useState(new Map<string,string>()); const [notify,setNotify]=useState(false); const [agreed,setAgreed]=useState(false); const [planStudent,setPlanStudent]=useState('');
  const plans=useQuery({enabled:!!planStudent, queryKey:[...key,'plans',planStudent],queryFn:async ({signal})=>dataOrThrow(await api.GET('/academic/students/{id}/plans',{params:ids(planStudent),signal}))});
  const knownTeachers=new Map<string,string>(); if (overview.isSuccess) overview.data.items.forEach(({studentName,delivery:d})=>{if(d.teacherBindingId) knownTeachers.set(d.teacherBindingId,`${studentName} · ${d.content}`);});
  const knownAdvisors=new Map<string,string>(); if (plans.isSuccess) plans.data.items.forEach(p=>{if(p.advisorBindingId) knownAdvisors.set(p.advisorBindingId,`${p.classType || '服务计划'} · ${p.targetSchool || p.leadId}`);});
  const save=useSave(async ()=> dataOrThrow(await api.PUT('/academic/library/{id}/audience',{params:ids(material.id),body:{expectedVersion:version.base,advisorBindings:advisor,teacherBindings:teachers,students:[...students.keys()],notifyStudents:notify && students.size>0}})));
  if (save.data) return <div role="status"><p>开放范围已更新 · 版本 {save.data.version}。</p><button type="button" className="button outline" onClick={close}>完成</button></div>;
  return <div className="academic-audience">
    <Notice tone="warning">设置「{material.title}」的完整开放名单（资料版本 {material.version}）。服务器不返回原授权名单，以下是拟替换的名单，不是当前名单。空名单将撤回对应受众；通知不等于互联网公开。</Notice>
    <fieldset><legend>开放给学生</legend><QueryState query={intake}>{p=>{ const opts=new Map(p.items.map(i=>[i.studentId,i.customerName]));return <><Field label="学生选择"><select value="" onChange={e=>{const id=e.target.value;if(id){setStudents(new Map(students).set(id,opts.get(id)!));setAgreed(false);}}}><option value="">从本部门交接记录选择学生</option>{[...opts].map(([id,n])=><option key={id} value={id} disabled={students.has(id)}>{n} · {id}</option>)}</select></Field><Field label="查找学生计划中的学管"><select value={opts.has(planStudent)?planStudent:''} onChange={e=>setPlanStudent(e.target.value)}><option value="">选择学生查看学管候选</option>{[...opts].map(([id,n])=><option key={id} value={id}>{n} · {id}</option>)}</select></Field><Pager cursor={cursor} next={p.nextCursor} onChange={x=>{setCursor(x);setPlanStudent('');}}/></>;}}</QueryState>{students.size ? <ul>{[...students].map(([id,n])=><li key={id}>{n} · {id} <button type="button" className="button outline" aria-label={`移除学生${n}`} onClick={()=>{const next=new Map(students);next.delete(id);setStudents(next);setAgreed(false);}}>移除</button></li>)}</ul> : <p>拟开放学生名单为空</p>}</fieldset>
    {planStudent && <QueryState query={plans}>{()=> <p>学生计划中有 {knownAdvisors.size} 个学管绑定可供选择。</p>}</QueryState>}<BindingList label="学管绑定编号" selected={advisor} choose={v=>{setAdvisor(v);setAgreed(false);}} options={knownAdvisors}/>
    <QueryState query={overview}>{()=> <p>当前交付中有 {knownTeachers.size} 个有效教师绑定可供选择。</p>}</QueryState><BindingList label="教师绑定编号" selected={teachers} choose={v=>{setTeachers(v);setAgreed(false);}} options={knownTeachers}/>
    <p className="biz-note">也可使用管理员提供的本部门有效学管、教师角色绑定编号，不能使用用户编号代替。</p><label><input type="checkbox" checked={students.size>0 && notify} disabled={!students.size} onChange={e=>{setNotify(e.target.checked);setAgreed(false);}} /> 通知学生</label><p>拟授权：学管 {advisor.length} 人，老师 {teachers.length} 人，学生 {students.size} 人。</p>
    <label><input type="checkbox" checked={agreed} onChange={e=>setAgreed(e.target.checked)} /> 我已核对完整名单，确认替换原开放范围</label>{version.guard}{save.notice}<div className="biz-actions"><button type="button" className="biz-primary" disabled={!agreed || save.blocked || version.stale} onClick={()=>save.submit()}>替换开放范围</button><button type="button" className="button outline" disabled={save.isPending} onClick={close}>取消</button></div></div>;
}
export function Library() {
  const [create, setCreate] = useState(false);
  const [edit, setEdit] = useState('');
  const q = useLibrary();
  const editing = q.data?.items.find(item => item.id === edit);
  return <div className="library-center academic-library">
    <div className="page-heading">
      <PageTitle title="资料中心" eyebrow="教务资料库">共享教学资料 · 师生开放范围与学生通知</PageTitle>
      <span className="badge" data-tone="blue">本部门 · 教务权限</span>
    </div>
    <Notice tone="info">资料入库后默认不开放。勾选资料群发会追加学生授权，保留原名单；可在单份资料的「设置开放范围」中撤回授权。</Notice>
    {create ? <CatalogForm close={() => setCreate(false)} done={id => { setCreate(false); setEdit(id); }} /> :
      <section className="academic-upload">
        <button className="academic-add-file" type="button" disabled={!!editing} onClick={() => setCreate(true)}>
          <FilePrompt text="新增资料" />
        </button>
        <div><h2>上传教学资料</h2><p>选择 PDF、PNG 或 JPEG 文件，最大 10 MiB。</p>
          <p className="biz-note">确认资料标题和分类后加入资料库，再选择开放对象。</p></div>
      </section>}
    <QueryState query={q}>{({ items }) => editing
      ? <article key={editing.id} className="panel academic-grants">
          <div className="panel-heading"><h2>{editing.title}</h2><DownloadFile id={editing.fileId}>下载资料</DownloadFile></div>
          <Audience material={editing} close={() => setEdit('')} />
        </article>
      : <MaterialDispatch items={items} edit={setEdit} creating={create} />}</QueryState>
  </div>;
}
