import { useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { kindLabel, Moment, pageParams, pageSize, PublicationPager, type S } from './view';

type Source = S['B5CSource'];

export function EditorialSources() {
  const { api, session } = useWorkspace();
  const qc = useQueryClient();
  const [cursor, setCursor] = useState<string>();
  const [register, setRegister] = useState(false);
  const [selected, setSelected] = useState('');
  const [receipt, setReceipt] = useState('');
  const sources = useQuery({
    queryKey: ['portal','publishing','sources',cursor],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/editorial/sources', { params: { query: pageParams(cursor) }, signal })),
  });
  function updated(source: Source) {
    setReceipt(source.enabled ? `调度已更新：${source.url} · 版本 ${source.version}` : `已登记：${source.url} · 编号 ${source.id}。运营核准启用前不会采集。`);
    setRegister(false);
    setSelected('');
    void qc.invalidateQueries({ queryKey:['portal','publishing'] });
  }
  return <Panel title="本部门招生资讯来源" actions={<div className="biz-actions">
    <button type="button" className="button outline" onClick={()=>void sources.refetch()}>刷新来源</button>
    {!session.systemPreview && <button type="button" className="biz-primary" aria-expanded={register} onClick={()=>{setRegister(!register);setSelected('');setReceipt('');}}>{register?'取消登记':'登记来源'}</button>}
  </div>}>
    <p className="biz-note">登记不等于启用。请先取得采集、转载、提醒和模型处理许可，由运营复核具体地址、频率及网络白名单。暂停不撤下已发布内容。</p>
    {session.systemPreview && <p className="biz-note">预览中仅可查看来源，不能登记或调整。</p>}
    {receipt && <p role="status">{receipt}</p>}
    <QueryState query={sources}>{rows=><>
      {register && <SourceForm onSave={updated}/>}
      {rows.length ? <div className="editorial-list">{rows.slice(0,pageSize).map(source=><article className="editorial-item" key={source.id}>
        <div className="editorial-line">
          <h3>{kindLabel(source.kind)} · {source.mode==='feed'?'RSS / Atom 索引':'单篇文档'}</h3>
          <span className="badge" data-tone={!source.enabled?'amber':source.paused?'blue':'green'}>{!source.enabled?'未启用':source.paused?'已暂停':'已启用'}</span>
          {source.enabled && !session.systemPreview && <button className="text-action" type="button" aria-expanded={selected===source.id} onClick={()=>{setSelected(selected===source.id?'':source.id);setRegister(false);setReceipt('');}}>{selected===source.id?'收起调度':'调整调度'}</button>}
        </div>
        <p>{source.url}</p>
        <p className="biz-note">采集间隔 {source.periodSeconds} 秒 · 提前提醒 {source.reminderSeconds} 秒{source.enabled && !source.paused && <> · 下次计划 <Moment value={source.nextRun}/></>}</p>
        <p className="biz-note">审批依据：{source.policyRef} · 来源编号：{source.id}</p>
        {source.enabled && selected===source.id && <SourceForm key={source.version} source={source} onSave={updated}/>}
      </article>)}</div> : !register && <Empty title="尚未登记来源">仅支持获准的具体文档或内嵌正文的 RSS / Atom 索引。</Empty>}
      <PublicationPager rows={rows} idOf={s=>s.id} cursor={cursor} onChange={next=>{setCursor(next);setSelected('');}}/>
    </>}</QueryState>
  </Panel>;
}

function SourceForm({source, onSave}: {source?:Source; onSave:(source:Source)=>void}) {
  const { api } = useWorkspace();
  const [busy,setBusy] = useState(false);
  const [failure,setFailure] = useState('');
  async function submit(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    const data = new FormData(e.currentTarget);
    const field = (name:string)=>String(data.get(name)??'').trim();
    const policyRef=field('policyRef');
    const periodSeconds=Number(field('period'));
    setFailure('');
    if(!policyRef || (source && policyRef!==source.policyRef)) {
      setFailure('请核对并填写完整的审批依据。');return;
    }
    setBusy(true);
    try {
      if (source) {
        const body={policyRef, periodSeconds, paused:data.has('paused'), expectedVersion:source.version, reason:field('reason')};
        onSave(dataOrThrow(await api.PUT('/editorial/sources/{id}/schedule',{params:{path:{id:source.id}},body})));
      } else {
        const kind=field('kind'), mode=field('mode');
        if ((kind!=='summer_camp' && kind!=='pre_admission') || (mode!=='document' && mode!=='feed')) {
          setFailure('请选择栏目和来源类型。');return;
        }
        onSave(dataOrThrow(await api.POST('/editorial/sources',{body:{url:field('url'),kind,mode,policyRef,periodSeconds,reminderSeconds:Number(field('reminder'))}})));
      }
    } catch(error) {
      setFailure(error instanceof ApiFailure && error.problem.fields?.url ? '请使用获准的具体 HTTPS 规范地址，不得带凭证、片段或搜索参数。' : explain(error));
    } finally { setBusy(false); }
  }
  return <form className="editorial-source-form" onSubmit={submit}>
    <fieldset className="biz-fields" disabled={busy}><legend>{source?'调整采集计划':'登记获批来源'}</legend>
      {source ? <>
        <p className="biz-note editorial-wide">采集间隔不得少于审批要求的 {source.minimumPeriodSeconds} 秒，缩短间隔不会提前本次计划。暂停后不能继续采集、审核或发布，仍可撤下。</p>
        <label><input type="checkbox" name="paused" defaultChecked={source.paused}/> 暂停采集</label>
        <label className="biz-field">调度变更理由<input name="reason" required maxLength={1024}/></label>
      </> : <>
        <label className="biz-field">资讯栏目<select required name="kind" defaultValue=""><option value="">请选择栏目</option><option value="summer_camp">夏令营</option><option value="pre_admission">预推免</option></select></label>
        <label className="biz-field">来源类型<select required name="mode" defaultValue=""><option value="">请选择来源类型</option><option value="document">单篇文档</option><option value="feed">RSS / Atom 索引</option></select></label>
        <label className="biz-field editorial-wide">规范 HTTPS 网址<input required type="url" pattern="https://.+" name="url" maxLength={2048} autoComplete="off"/></label>
        <p className="biz-note editorial-wide">不接受站点首页、搜索页或带凭证的网址。索引仅处理含正文和同站规范链接的条目，不访问链接；每次至多 200 条。相同链接、审批和分类版本下，正文不变不重复送审。</p>
        <label className="biz-field">提前提醒秒数<input type="number" min={1} max={31536000} required name="reminder"/></label>
      </>}
      <label className="biz-field">采集间隔秒数<input type="number" name="period" min={source?.minimumPeriodSeconds??60} max={31536000} required defaultValue={source?.periodSeconds}/></label>
      <label className="biz-field">{source?'重新填写审批依据':'审批依据（批准单编号）'}<input name="policyRef" required maxLength={512} autoComplete="off"/></label>
      <button className="biz-primary">{busy?'正在提交…':source?'保存调度':'提交登记'}</button>
    </fieldset>
    {failure && <p role="alert">{failure}</p>}
  </form>;
}
