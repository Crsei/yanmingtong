import { useState, type FormEvent } from 'react';
import type { ApiClient, components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { Panel } from '../../ui/Business';
import { artifact, goals, names, paths, patentTypes, statuses, type CaseView, type Kind, type Patent } from './model';

type S = components['schemas'];
export type Draft = {
  expectedVersion: number; percent: string; resultUrl: string;
  competitionType: string; registration: string; award: string; authors: string;
  patentType: Patent['patentType'] | ''; goal: Patent['goal'] | ''; path: Patent['path'] | '';
  status: Patent['status'] | ''; holders: string; inventors: string;
};
export function draftFrom({ record }: CaseView): Draft {
  const comp = record && 'authors' in record ? record : undefined;
  const patent = record && 'inventors' in record ? record : undefined;
  return { expectedVersion: record?.version ?? 0, percent: record ? String(record.percent) : '', resultUrl: record?.resultUrl ?? '',
    competitionType: comp?.competitionType ?? '', registration: comp?.registration ?? '', award: comp?.award ?? '', authors: comp?.authors.join('\n') ?? '',
    patentType: patent?.patentType ?? '', goal: patent?.goal ?? '', path: patent?.path ?? '', status: patent?.status ?? '',
    holders: patent?.holders.join('\n') ?? '', inventors: patent?.inventors.join('\n') ?? '' };
}
export function reconcile(base: Draft, local: Draft, current: Draft): Draft {
  const merged = { ...current };
  for (const field of ['competitionType', 'registration', 'award', 'authors', 'holders', 'inventors', 'percent', 'resultUrl'] as const) {
    if (local[field] !== base[field]) merged[field] = local[field];
  }
  if (current.expectedVersion === 0) {
    return { ...merged, patentType: local.patentType, goal: local.goal, path: local.path, status: local.status };
  }
  if (local.path === current.path && local.patentType === current.patentType && local.goal === current.goal && local.status !== base.status) merged.status = local.status;
  return merged;
}

function entries(value: string) { return value.split('\n').map(s => s.trim()).filter(Boolean); }
function firstNode(path: Draft['path']): Draft['status'] { return path === 'school' ? 'school_complete' : path === 'personal' ? 'fee_reduced' : ''; }
type Input = S['B3CompetitionInput'] | S['B3PatentInput'];
function payload(kind: Kind, d: Draft): Input | string {
  const percent = Number(d.percent);
  if (!d.percent.trim() || !Number.isInteger(percent) || percent < 0 || percent > 100) return '完成百分比必须是 0 至 100 的整数。';
  const link = d.resultUrl.trim();
  if (link && !artifact(link)) return '成果链接必须是有效的 HTTP 或 HTTPS 地址，且不能包含登录凭据。';
  const common = { percent, expectedVersion: d.expectedVersion, ...(link && { resultUrl: link }) };
  if (kind === 'competition') {
    const authors = entries(d.authors), competitionType = d.competitionType.trim(), registration = d.registration.trim(), award = d.award.trim();
    if (!competitionType || !registration || !award) return '请填写竞赛类型、报名状态和获奖状态。';
    if (!authors.length || authors.some(s => Array.from(s).length > 128)) return '请按署名顺序填写作者，每行一位，每位最多 128 个字符。';
    return { ...common, competitionType, registration, award, authors };
  }
  const { patentType, goal, path, status } = d;
  if (!patentType || !goal || !path || !status) return '请完整选择专利类型、办理目标、办理路径和节点。';
  const holders = entries(d.holders), inventors = entries(d.inventors);
  if (!holders.length || !inventors.length || [holders, inventors].some(names => names.some(s => Array.from(s).length > 128))) return '权利人、发明人均需按顺序逐行填写，每位最多 128 个字符。';
  return { ...common, patentType, goal, path, status, holders, inventors };
}
export async function saveProgress(api: ApiClient, id: string, body: Input) {
  const params = { path: { id } };
  return 'authors' in body ? dataOrThrow(await api.PATCH('/competitions/{id}/progress', { params, body }))
    : dataOrThrow(await api.PATCH('/patents/{id}/progress', { params, body }));
}

function Choice<K extends string>({ label, value, choices, disabled, onChange }: {
  label: string; value: K | ''; choices: Partial<Record<K, string>>; disabled?: boolean; onChange: (next: K | '') => void;
}) {
  const keys = Object.keys(choices) as K[];
  return <label className="biz-field">{label}<select aria-label={label} value={value} disabled={disabled} required onChange={e => onChange(keys.find(k => k === e.target.value) ?? '')}>
    <option value="">请选择</option>{keys.map(k => <option key={k} value={k}>{choices[k]}</option>)}
  </select></label>;
}
export function CaseEditor({ kind, draft: d, setDraft, busy, blocked, save, cancel }: {
  kind: Kind; draft: Draft; setDraft: (d: Draft) => void; busy: boolean; blocked: boolean;
  save: (body: Input) => void; cancel: () => void;
}) {
  const [validation, setValidation] = useState('');
  const change = (values: Partial<Draft>) => { setDraft({ ...d, ...values }); setValidation(''); };
  const fixed = d.expectedVersion > 0;
  const first = firstNode(d.path);
  const nodes: Partial<typeof statuses> = { ...(first && { [first]: statuses[first] }), ...(fixed && { accepted: statuses.accepted, published: statuses.published, granted: statuses.granted }) };
  function submit(e: FormEvent) {
    e.preventDefault();
    const body = payload(kind, d);
    if (typeof body === 'string') setValidation(body);
    else if (!busy && !blocked) save(body);
  }
  return <Panel title={`编辑${names[kind]}进度`}><form onSubmit={submit}>
    <p className="biz-note">{fixed ? `草稿依据：版本 ${d.expectedVersion}` : '首次登记。'} 不会更改合同目标、交付期限或教师分配。</p>
    <fieldset disabled={busy} className="biz-fields case-fields"><legend>案件事实</legend>
      {kind === 'competition' ? <>
        <label className="biz-field">竞赛类型<input required maxLength={128} value={d.competitionType} onChange={e => change({ competitionType: e.target.value })}/></label>
        <label className="biz-field">报名状态<input required maxLength={128} value={d.registration} onChange={e => change({ registration: e.target.value })}/></label>
        <label className="biz-field">获奖状态<input required maxLength={128} value={d.award} onChange={e => change({ award: e.target.value })}/></label>
        <label className="biz-field">作者排序（每行一位）<textarea required rows={4} value={d.authors} onChange={e => change({ authors: e.target.value })}/></label>
      </> : <>
        <Choice label="专利类型" choices={patentTypes} value={d.patentType} disabled={fixed} onChange={patentType => change({ patentType })}/>
        <Choice label="办理目标" choices={goals} value={d.goal} disabled={fixed} onChange={goal => change({ goal })}/>
        <Choice label="办理路径" choices={paths} value={d.path} disabled={fixed} onChange={path => change({ path, status: firstNode(path) })}/>
        <Choice label="办理节点" choices={nodes} value={d.status} disabled={!fixed} onChange={status => change({ status })}/>
        <p className="biz-note">{fixed ? '选择的是实际办理节点，不代表转换已获批准。服务器按本部门、类型、目标和路径的批准记录核验。' : '个人路径首次只能登记已办理费减，学校路径首次只能登记学校流程已完成。'}</p>
        <label className="biz-field">权利人排序（每行一位）<textarea required rows={4} value={d.holders} onChange={e => change({ holders: e.target.value })}/></label>
        <label className="biz-field">发明人排序（每行一位）<textarea required rows={4} value={d.inventors} onChange={e => change({ inventors: e.target.value })}/></label>
      </>}
      <label className="biz-field">完成百分比<input type="number" min="0" max="100" step="1" required placeholder="0 – 100" value={d.percent} onChange={e => change({ percent: e.target.value })}/></label>
      <label className="biz-field">成果链接<input type="url" maxLength={2048} placeholder="https://" value={d.resultUrl} onChange={e => change({ resultUrl: e.target.value })}/></label>
    </fieldset>
    {d.percent && Number(d.percent) >= 0 && Number(d.percent) <= 100 && <progress aria-label="草稿进度" value={Number(d.percent)} max={100} />}
    {validation && <p className="error-panel" role="alert">{validation}</p>}
    <div className="biz-actions"><button className="biz-primary" disabled={busy || blocked}>保存{names[kind]}进度</button><button type="button" className="button outline" disabled={busy} onClick={cancel}>取消编辑</button></div>
  </form></Panel>;
}
