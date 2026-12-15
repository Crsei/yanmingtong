import { useRef, useState, type FormEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Failure } from '../../ui/Feedback';
import { Panel } from '../../ui/Business';
import { Facts, When } from './Records';
import { DossierDialog } from './DossierDialog';

type S = components['schemas'];
type Action = NonNullable<S['B5PProfile']['admissionActions']>[number];
type Outcome = S['B5PAdmission']['outcome'];
const actions = { archive: '归档', reopen: '重启', correct: '更正' } satisfies Record<Action, string>;
const submitLabels = { archive: '确认归档', reopen: '确认重启', correct: '提交更正' };
const outcomes = { admitted: '已录取', not_admitted: '未录取', other: '其他去向' } satisfies Record<Outcome, string>;
const stages: Record<string, string> = { submitted: '已投递', interview: '已进面', interviewed: '已面试', offered: '已获录取', rejected: '未通过', withdrawn: '已撤回' };
const kinds: Record<string, string> = { summer_camp: '夏令营', pre_admission: '预推免' };
function Decisions({ id, student, data, result, grants, onDenied, refresh }: {
  id: string; student: string; data: S['B5PResults']; result: S['B5PAdmission']; grants: Action[];
  onDenied: (e: ApiFailure) => void; refresh: () => Promise<boolean>;
}) {
  const { api, session } = useWorkspace();
  const queries = useQueryClient();
  const [action, setAction] = useState<Action | ''>('');
  const [outcome, setOutcome] = useState<Outcome>(result.outcome);
  const [destination, setDestination] = useState(result.destination);
  const [application, setApplication] = useState(result.applicationId || '');
  const [reason, setReason] = useState('');
  const [baseVersion, setBaseVersion] = useState(result.version);
  const [review, setReview] = useState(false);
  const [error, setError] = useState<unknown>();
  const [receipt, setReceipt] = useState('');
  const [busy, setBusy] = useState(false);
  const lock = useRef(false);
  const choices = grants.filter(a => result.frozen ? a === 'reopen' : a !== 'reopen');
  const applications = action === 'correct' && outcome === 'admitted' ? data.applications.filter(a => a.stage === 'offered') : data.applications;
  const needsReview = review || (!!action && result.version !== baseVersion);
  const missingDestination = action === 'correct' && outcome === 'admitted' && !destination.trim();
  const invalidApplication = action === 'correct' && !!application && !applications.some(a => a.id === application);
  const blocked = busy || needsReview || !reason.trim() || missingDestination || invalidApplication;

  function choose(value: string) {
    setAction(choices.find(a => a === value) || '');
    setReceipt(''); setError(undefined); setReason('');
    setOutcome(result.outcome); setDestination(result.destination); setApplication(result.applicationId || '');
    setBaseVersion(result.version);
  }
  async function save(event: FormEvent) {
    event.preventDefault();
    if (lock.current || !action || !choices.includes(action) || blocked) return;
    lock.current = true; setBusy(true); setReceipt(''); setError(undefined);
    const params = { path: { id } };
    const decision = { expectedVersion: baseVersion, reason: reason.trim() };
    try {
      const response = action === 'correct'
        ? await api.POST('/students/{id}/admissions/corrections', { params, body: { ...decision, outcome, destination: destination.trim() || undefined, applicationId: application || undefined } })
        : action === 'archive' ? await api.POST('/students/{id}/admissions/archive', { params, body: decision })
        : await api.POST('/students/{id}/admissions/reopen', { params, body: decision });
      const saved = dataOrThrow(response);
      setReceipt(`${actions[action]}已记录，版本 ${saved.version}。`); setReason(''); setBaseVersion(saved.version); setAction('');
      setOutcome(saved.outcome); setDestination(saved.destination); setApplication(saved.applicationId || '');
      await queries.invalidateQueries({ queryKey: ['portal', 'dossier', session.bindingId, id] });
    } catch (err) {
      if (err instanceof ApiFailure && (err.status === 403 || err.status === 404)) { onDenied(err); return; }
      setError(err);
      if (!(err instanceof ApiFailure) || err.status === 409 || err.status >= 500) { setReview(true); await refresh(); }
    } finally { lock.current = false; setBusy(false); }
  }
  const fields = action && choices.includes(action) && <div className="dossier-decision">
      <div className="dossier-current">
        <strong>{student}</strong>
        <span className="badge" data-tone="blue">{result.frozen ? '已归档' : '未归档'} · 版本 {result.version}</span>
        <p>{outcomes[result.outcome]}{result.destination && ` / ${result.destination}`}</p>
      </div>
      {action === 'correct' && <>
        <fieldset className="dossier-outcome" disabled={busy}><legend>更正结果</legend>
          {(Object.keys(outcomes) as Outcome[]).map(value => <label key={value}>
            <input type="radio" name="outcome" value={value} checked={outcome === value} onChange={() => { setOutcome(value); setApplication(''); }} />
            {outcomes[value]}
          </label>)}
        </fieldset>
        <label className="biz-field">最终去向<input required={outcome === 'admitted'} placeholder={outcome === 'admitted' ? '录取院校及专业（必填）' : '填写去向（选填）'}
          maxLength={1024} value={destination} disabled={busy} onChange={e => setDestination(e.target.value)} /></label>
        <label className="biz-field">关联投递<select value={application} disabled={busy} onChange={e => setApplication(e.target.value)}>
          <option value="">无线上的关联投递</option>
          {invalidApplication && <option value={application} disabled>原投递不可用，请重新选择</option>}
          {applications.map(a => <option key={a.id} value={a.id}>{a.school} · {a.title}</option>)}
        </select></label>
      </>}
      <label className="biz-field">操作原因<textarea required maxLength={1024} placeholder={`填写${actions[action]}原因（必填）`} disabled={busy} value={reason} onChange={e => setReason(e.target.value)} /></label>
      {action === 'archive' && <p className="biz-note">归档将冻结该学生的升学记录、本人资料及材料新增或共享；不会改动教学、财务事实。</p>}
      {action === 'reopen' && <p className="biz-note">重启解除本模块冻结，不删除历史归档记录，也不会自动更正最终去向。</p>}
      {error != null && <Failure error={error} />}
      <button type="submit" className="biz-primary" disabled={blocked}>{busy ? '正在提交…' : submitLabels[action]}</button>
    </div>;
  return <Panel title="升学结果维护" actions={<span className="badge" data-tone="blue">版本 {result.version}</span>}>
    {receipt && <p role="status">{receipt}</p>}
    {!choices.length ? <p className="biz-note">{result.frozen ? '结果已归档；须另获重启授权后才能更正。' : '当前身份未获此学生的归档或更正授权。'}</p> : <form onSubmit={e => void save(e)}>
      <label className="biz-field">升学操作<select required disabled={busy || needsReview} value={action && choices.includes(action) ? action : ''} onChange={e => choose(e.target.value)}><option value="">请选择操作</option>{choices.map(a => <option key={a} value={a}>{actions[a]}</option>)}</select></label>
      {action && fields && !needsReview ? <DossierDialog title={action === 'correct' ? '更新录取结果' : `${actions[action]}升学结果`} busy={busy} onDismiss={() => setAction('')}>
        {fields}
      </DossierDialog> : fields}
      {needsReview && <div role="alert"><p>记录已变化或提交结果待核对。草稿未重发，请核对下方操作历史后再继续。</p><button type="button" className="button outline" disabled={busy} onClick={async () => {
        const before = result.version;
        if (await refresh()) { setBaseVersion(before); setReview(false); setError(undefined); }
      }}>已核对，使用当前版本</button></div>}
    </form>}
  </Panel>;
}

export function Admissions({ id, student, data, grants, refresh, onDenied }: {
  id: string; student: string; data: S['B5PResults']; grants: Action[]; refresh: () => Promise<boolean>; onDenied: (e: ApiFailure) => void;
}) {
  const titles = new Map(data.applications.map(a => [a.id, `${a.school} · ${a.title}`]));
  const current = data.admission;
  const [group, setGroup] = useState('');
  const applications = group ? data.applications.filter(a => group === 'interview'
    ? a.history.some(e => e.stage === 'interview' || e.stage === 'interviewed') : a.kind === group) : data.applications;
  return <><div className="dossier-columns dossier-admissions"><Panel title="投递与面试进程" actions={<span className="badge" data-tone="blue">共 {applications.length} 条</span>}>
    <div className="dossier-stages" role="group" aria-label="升学阶段">
      {Object.entries({ '': '全部', summer_camp: '夏令营投递', pre_admission: '预推免投递', interview: '进面 / 面试后' }).map(([key, label]) =>
        <button key={key} type="button" aria-pressed={key === group} onClick={() => setGroup(key)}>{label}</button>)}
    </div>
    {applications.length ? applications.map(a => <article className="dossier-entry" key={a.id}>
      <div className="dossier-stage"><h3>{a.title}</h3>
        <span className="badge" data-tone={a.stage === 'offered' ? 'green' : 'blue'}>{stages[a.stage] || a.stage}</span>
      </div>
      <p>{a.school} · {kinds[a.kind] || a.kind} · 版本 {a.version}</p>
      <ol className="dossier-timeline" aria-label="阶段历史">{a.history.map(e => <li key={e.version}>
        <strong>{stages[e.stage] || e.stage}</strong><When value={e.recordedAt} />{e.note && <p>{e.note}</p>}
      </li>)}</ol>
    </article>) : <p>{group ? '此阶段暂无投递记录。' : '暂无投递记录。'}</p>}</Panel>
    <div><Panel title="最终录取去向" actions={current && <span className="badge" data-tone={current.frozen ? 'green' : 'blue'}>{current.frozen ? '已归档' : '未归档'}</span>}>
      {current ? <div className="dossier-result">
        <h3>{outcomes[current.outcome]}</h3>
        <Facts items={[['最终去向', current.destination], ['关联投递', current.applicationId && (titles.get(current.applicationId) || current.applicationId)]]} />
      </div> : <p>尚未登记最终结果，不能归档、更正或重启。</p>}
    </Panel>
    {current && <Decisions id={id} student={student} data={data} result={current} grants={grants} onDenied={onDenied} refresh={refresh} />}</div>
  </div>
  <Panel title="升学操作历史">{data.history.length ? data.history.map(e => <article className="dossier-entry" key={e.version}>
    <div className="dossier-stage"><h3>{e.action === 'record' ? '登记结果' : e.action === 'correct' || e.action === 'archive' || e.action === 'reopen' ? actions[e.action] : e.action} · 版本 {e.version}</h3>
      <When value={e.recordedAt} /></div>
    <Facts items={[
      ['当时结果', outcomes[e.outcome]], ['当时去向', e.destination], ['当时状态', e.frozen ? '已归档' : '未归档'],
      ['关联投递', e.applicationId && (titles.get(e.applicationId) || e.applicationId)], ['原因', e.reason],
    ]} />
    <details><summary>操作身份与审批依据</summary>
      <Facts items={[['操作者编号', e.actorId], ['操作身份编号', e.bindingId], ['审批依据', e.approvalRef]]} />
    </details>
  </article>) : <p>暂无升学操作历史。</p>}</Panel></>;
}
