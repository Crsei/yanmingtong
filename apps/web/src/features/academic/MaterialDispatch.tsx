import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { Pager, Panel, QueryState } from '../../ui/Business';
import { LibraryBrowser } from '../teaching/Library';
import { PageRows, TeachingDialog, useAppend } from '../teaching/common';
import { Field, useKey, type S } from './shared';
import './material-dispatch.css';

type Ref = S['B3DispatchRef'];
type Dispatch = S['B3Dispatch'];
type Review = Pick<Dispatch, 'body' | 'students' | 'majors' | 'materials'>;
type Draft = Review & { request: S['B3DispatchInput'] };
const names = (list: Ref[]) => list.map(item => item.name).join('、');
const toggle = (ids: string[], id: string) => ids.includes(id) ? ids.filter(x => x !== id) : [...ids, id];

function RecipientList({ students, majors }: Pick<Review, 'students' | 'majors'>) {
  return <>
    <h3>{majors.length ? `按专业 · ${names(majors)}` : '指定学生'} · 去重后 {students.length} 人</h3>
    <PageRows items={students} size={30} unit="人">{rows => <ul>
      {rows.map(s => <li key={s.id}>{s.name} <small>{s.id}</small>
        {'reachable' in s && !s.reachable && <span className="badge" data-tone="amber">无法送达</span>}</li>)}
    </ul>}</PageRows>
  </>;
}

function DispatchDetails({ record }: { record: Review }) {
  return <div className="dispatch-details">
    <RecipientList majors={record.majors} students={record.students} />
    <h3>随附资料 · {record.materials.length} 份</h3>
    <p>{names(record.materials)}</p>
    <h3>消息内容</h3><p>{record.body}</p>
  </div>;
}

function History({ cursor, change }: { cursor?: string; change: (id?: string) => void }) {
  const { api } = useWorkspace();
  const [all, setAll] = useState(false);
  const [opened, setOpened] = useState<Dispatch>();
  const history = useQuery({ queryKey: [...useKey(), 'material-history', cursor ?? ''], queryFn: async ({ signal }) =>
    dataOrThrow(await api.GET('/academic/library/dispatches', { params: { query: { cursor } }, signal })) });
  return <Panel title="发送记录" actions={<button className="text-action" type="button" onClick={() => { setAll(!all); change(); }}>{all ? '最近记录' : '全部记录 →'}</button>}>
    <QueryState query={history}>{({ items, nextCursor }) => <>
      <div className="table-scroll"><table aria-label="我的资料发送记录">
        <thead><tr><th>发送时间</th><th>发送范围</th><th>消息内容</th><th>送达</th></tr></thead>
        <tbody>{(all ? items : items.slice(0, 3)).map(r => <tr key={r.id}>
          <td><time dateTime={r.createdAt}>{new Date(r.createdAt).toLocaleString('zh-CN', { hour12: false })}</time></td>
          <td>{r.majors.length ? names(r.majors) : `指定学生 · ${r.students.length} 人`}</td>
          <td><button type="button" className="dispatch-record" aria-haspopup="dialog" onClick={() => setOpened(r)}>{r.body}</button>
            <button type="button" className="text-action" onClick={() => setOpened(r)}>查看名单及 {r.materials.length} 份资料</button></td>
          <td><span className="badge" data-tone={r.delivered === r.students.length ? 'green' : 'amber'}>{r.delivered} / {r.students.length} 已送达</span></td>
        </tr>)}</tbody>
      </table></div>
      {!items.length && <p className="library-no-history">暂无发送记录</p>}
      {all && <Pager cursor={cursor} next={nextCursor} onChange={change} />}
    </>}</QueryState>
    <p className="biz-note">仅显示本人发送的记录。送达按已写入站内消息的学生人数统计，不代表已读或下载。</p>
    {opened && <TeachingDialog title="发送记录详情" onDismiss={() => setOpened(undefined)}>
      <p>{new Date(opened.createdAt).toLocaleString('zh-CN')} · 已送达 {opened.delivered} 人</p>
      <DispatchDetails record={opened} />
    </TeachingDialog>}
  </Panel>;
}

export function MaterialDispatch({ items, edit, creating }: { items: S['B3Material'][]; edit: (id: string) => void; creating: boolean }) {
  const { api } = useWorkspace();
  const roster = useQuery({ queryKey: [...useKey(), 'material-recipients'], queryFn: async ({ signal }) =>
    dataOrThrow(await api.GET('/academic/library/recipients', { signal })) });
  const action = useAppend();
  const [materialIds, setMaterials] = useState<string[]>([]);
  const [byMajor, setByMajor] = useState(true);
  const [picked, setPicked] = useState<string[]>([]);
  const [search, setSearch] = useState('');
  const [message, setMessage] = useState('');
  const [draft, setDraft] = useState<Draft>();
  const [showScope, setShowScope] = useState(false);
  const [cursor, setCursor] = useState<string>();
  const selection = useMemo(() => new Set(picked), [picked]);
  const choices = byMajor ? roster.data?.majors : roster.data?.students;
  const term = search.trim().toLowerCase();
  const matches = useMemo(() => choices?.filter(r => r.name.toLowerCase().includes(term) || r.id.includes(term)) ?? [], [choices, term]);
  const scope = useMemo(() => {
    const majors = byMajor ? roster.data?.majors.filter(m => selection.has(m.id)) ?? [] : [];
    const students = roster.data?.students.filter(s => byMajor ? s.majorIds.some(id => selection.has(id)) : selection.has(s.id)) ?? [];
    return { majors, students, unreachable: students.filter(s => !s.reachable) };
  }, [roster.data, selection, byMajor]);
  const attachments = items.filter(m => materialIds.includes(m.id));
  const stale = (byMajor ? scope.majors : scope.students).length !== picked.length || attachments.length !== materialIds.length;
  const body = message.trim();
  const overLimit = scope.students.length > 20000;
  const disabled = action.disabled || creating;
  const blocked = disabled || stale || !body || !scope.students.length || overLimit || !!scope.unreachable.length || !attachments.length;
  function clearScope() { setPicked([]); setSearch(''); }
  function review() {
    if (blocked) return;
    // Freeze both identity sets and material versions; background refreshes must
    // never replace the list the sender is looking at in the confirmation dialog.
    setDraft({ body, students: scope.students, majors: scope.majors, materials: attachments.map(m => ({ id: m.id, name: m.title })),
      request: { body, materials: attachments.map(({ id, version }) => ({ id, version })), majorIds: scope.majors.map(m => m.id), studentIds: scope.students.map(s => s.id) } });
  }
  function send() {
    if (!draft || disabled) return;
    setDraft(undefined);
    setCursor(undefined);
    void action.run(async () => {
      const r = dataOrThrow(await api.POST('/academic/library/dispatches', { body: draft.request }));
      return `已发送 ${r.materials.length} 份资料，站内消息已送达 ${r.delivered} 人。`;
    }, () => { clearScope(); setMaterials([]); setMessage(''); });
  }
  return <>
    <LibraryBrowser items={items} manage={{ edit, disabled }} forwarding={{ ids: materialIds, disabled, toggle: id => setMaterials(toggle(materialIds, id)) }} />
    <div className="library-messages academic-dispatch">
      <Panel title="发送专业消息" actions={<svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" stroke="currentColor" strokeWidth="1.5" fill="none" strokeLinejoin="round"><path d="M1 6 15 1l-5 14-2-7-7-2zM8 8l7-7" /></svg>}>
        <QueryState query={roster}>{() => <form className="teach-form" onSubmit={e => { e.preventDefault(); review(); }}>
          <fieldset disabled={disabled}>
            <legend className="sr-only">发送范围</legend>
            <div className="library-recipients">
              <span>本部门 · 发送范围</span>
              {[true, false].map(major => <button type="button" key={String(major)} className="dispatch-mode" aria-pressed={byMajor === major}
                onClick={() => { if (byMajor !== major) { setByMajor(major); clearScope(); } }}>{major ? '按专业' : '指定学生'}</button>)}
              {!!picked.length && <button type="button" className="text-action" onClick={clearScope}>清空</button>}
            </div>
            <input type="search" aria-label="筛选发送范围" value={search} placeholder={byMajor ? '选择入学规划中的专业（可多选）' : '搜索学生姓名或学生编号'} onChange={e => setSearch(e.target.value)} />
            {matches.length ? <PageRows key={`${byMajor}/${term}`} items={matches} size={30} unit={byMajor ? '个专业' : '人'}>{page => <div className="teach-choices">
              {page.map(r => <label key={r.id} title={r.id}>
                <input type="checkbox" checked={selection.has(r.id)} disabled={!selection.has(r.id) && picked.length >= (byMajor ? 512 : 20000)} onChange={() => setPicked(toggle(picked, r.id))} />
                <span>{r.name}<small>{r.id}</small>{'reachable' in r && !r.reachable && ' · 无法送达'}</span>
              </label>)}
            </div>}</PageRows> : <p className="biz-note">{byMajor ? '没有匹配的入学专业，可切换到指定学生。' : '没有匹配的学生。'}</p>}
            {!!attachments.length && <div className="library-picked">{attachments.map(m => <button key={m.id} type="button" aria-label={`移除资料 ${m.title}`} onClick={() => setMaterials(toggle(materialIds, m.id))}>{m.title} ×</button>)}</div>}
            {stale && <p role="alert">范围或资料已变化。<button type="button" className="text-action" onClick={() => { clearScope(); setMaterials([]); }}>清空后重选</button></p>}
            {overLimit && <p role="alert">本批超过 20000 人，请缩小发送范围。</p>}
            {!!scope.unreachable.length && <p role="alert">{names(scope.unreachable.slice(0, 3))}等 {scope.unreachable.length} 人无法接收站内消息，不能整批发送。请核对学生账号或改选范围。</p>}
            <Field label="消息内容"><textarea required maxLength={2048} value={message} onChange={e => setMessage(e.target.value)} placeholder="填写本次资料的学习安排" /></Field>
          </fieldset>
          <div className="teach-submit"><span aria-live="polite">去重后 {scope.students.length} 人 · {attachments.length} 份资料</span>
            {!!scope.students.length && <button type="button" className="text-action" onClick={() => setShowScope(true)}>查看范围</button>}
            <button className="biz-primary" type="submit" disabled={blocked}>核对并发送</button></div>
          {action.feedback}
        </form>}</QueryState>
      </Panel>
      <History cursor={cursor} change={setCursor} />
      {showScope && <TeachingDialog title="查看发送范围" onDismiss={() => setShowScope(false)}>
        <div className="dispatch-details"><RecipientList students={scope.students} majors={scope.majors} /></div>
      </TeachingDialog>}
      {draft && <TeachingDialog title="核对发送范围" onDismiss={() => setDraft(undefined)}>
        <DispatchDetails record={draft} />
        <p className="biz-note">仅向以上学生追加资料授权，保留已有名单。范围变化或任一学生无法送达时整批取消。</p>
        <footer className="teach-submit"><button type="button" className="button outline" onClick={() => setDraft(undefined)}>取消</button>
          <button type="button" className="biz-primary" disabled={disabled} onClick={send}>确认发送</button></footer>
      </TeachingDialog>}
    </div>
  </>;
}
