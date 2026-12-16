import { useMemo, useState, type FormEvent } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, Pager, QueryState } from '../../ui/Business';
import { Empty, Failure } from '../../ui/Feedback';
import { PrivateUpload } from '../../ui/PrivateUpload';
import type { Role } from '../portal/catalog';
import './announcements.css';

type S = components['schemas'];
type Recipient = S['AnnouncementRecipient'];
type Message = S['Announcement'];
type HistoryFilter = { keyword?: string; day?: string; cursor?: string };
const stamp = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', dateStyle: 'medium', timeStyle: 'short' });
const historyKey = ['portal', 'announcements', 'sent'] as const;

function MessageContent({ message, sent = false }: { message: Message; sent?: boolean }) {
  return <article className="bulletin-detail">
    <h3>{message.title}</h3>
    <div className="bulletin-meta">
      <span>{message.senderName} · {roleLabel(message.senderRole)}</span>
      <time dateTime={message.createdAt}>{stamp.format(new Date(message.createdAt))}</time>
      {message.deadline && <span>截止 {message.deadline}</span>}
    </div>
    {sent && <div className="bulletin-receipt">
      <span>{message.targeted ? '指定人员' : message.targetRole ? `全体${roleLabel(message.targetRole)}` : '本部门全体员工'}</span>
      <span className="badge" data-tone="blue">已读 {message.readCount} / {message.recipientCount}</span>
      {!!message.recipients?.length && <details><summary>接收名单</summary>
        {message.recipients.map(r => <span key={r.bindingId}>{r.displayName}（{roleLabel(r.role)}） </span>)}
      </details>}
    </div>}
    <p className="bulletin-text">{message.body}</p>
    {message.attachments.length > 0 && <div className="bulletin-files"><h4>附加文件</h4>
      {message.attachments.map(file => <DownloadFile key={file.id} id={file.id}>{file.filename} · {Math.ceil(file.size / 1024)} KB</DownloadFile>)}
    </div>}
  </article>;
}

export function ReceivedAnnouncement({ id }: { id: string }) {
  const { api } = useWorkspace();
  const query = useQuery({ queryKey: ['portal', 'announcements', 'received', id],
    queryFn: async ({signal}) => dataOrThrow(await api.GET('/announcements/{id}', { params: {path: {id}}, signal })),
  });
  return <QueryState query={query}>{message => <MessageContent message={message} />}</QueryState>;
}

function History({ filter, change }: { filter: HistoryFilter; change: (next: HistoryFilter) => void }) {
  const { api } = useWorkspace();
  const [selected, select] = useState('');
  const { keyword, day, cursor } = filter;
  const history = useQuery({ queryKey: [...historyKey, filter],
    queryFn: async ({signal}) => dataOrThrow(await api.GET('/announcements', {
      params: { query: { keyword, from: day, to: day, cursor } }, signal,
    })),
  });
  const current = history.isSuccess ? history.data.items.find(item => item.id === selected) ?? history.data.items[0] : undefined;
  return <section className="inbox-columns bulletin-history" aria-label="发布历史">
    <section className="panel inbox-list">
      <div className="panel-heading"><h2>历史记录</h2>
        <button type="button" className="text-action" disabled={history.isFetching} onClick={() => void history.refetch()}>刷新已读人数</button>
      </div>
      <form key={`${keyword ?? ''}:${day ?? ''}`} className="inbox-filters" onSubmit={event => {
        event.preventDefault();
        const form = new FormData(event.currentTarget);
        change({ keyword: String(form.get('keyword')).trim() || undefined, day: String(form.get('day')) || undefined });
        select('');
      }}>
        <input aria-label="搜索已发公告" type="search" name="keyword" placeholder="搜索标题或正文" defaultValue={keyword} maxLength={128} />
        <input type="date" name="day" aria-label="发布日期（北京时间）" defaultValue={day} />
        <button className="button outline">查询</button>
        {(keyword || day) && <button type="button" className="text-action" onClick={() => { change({}); select(''); }}>清空筛选</button>}
      </form>
      <QueryState query={history}>{page => <>
        {page.items.length ? <div className="bulletin-list">{page.items.map(item =>
          <button key={item.id} type="button" aria-pressed={item.id === current?.id} onClick={() => select(item.id)}>
            <span>{item.title}</span><time dateTime={item.createdAt}>{stamp.format(new Date(item.createdAt))}</time>
          </button>)}
        </div> : <Empty title={keyword || day || cursor ? '未找到公告' : '暂无已发公告'}>这里只显示当前身份发布的公告。</Empty>}
        <Pager cursor={cursor} next={page.nextCursor} onChange={next => { change({...filter, cursor: next}); select(''); }} />
      </>}</QueryState>
    </section>
    <section className="panel inbox-message" aria-label="已发公告详情">
      {current ? <MessageContent sent message={current} />
        : <p className="biz-note">选择一条发布记录，查看内容、附件与阅读情况。</p>}
    </section>
  </section>;
}

function Compose({ people, published, reset, confirmation }: {
  people: Recipient[]; published: (message: Message) => void; reset: () => void; confirmation: string;
}) {
  const { api, session } = useWorkspace();
  const [role, setRole] = useState<Role | ''>('teacher');
  const [selected, select] = useState<Set<string> | null>(null);
  const [name, search] = useState('');
  const [files, setFiles] = useState<S['FileView'][]>([]);
  const [upload, newUpload] = useState(0);
  const [waiting, setWaiting] = useState(false);
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [deadline, setDeadline] = useState('');
  const roles = useMemo(() => Array.from(new Set<Role>(['teacher', ...people.map(person => person.role)])), [people]);
  const candidates = useMemo(() => role ? people.filter(r => r.role === role) : people, [people, role]);
  const matches = useMemo(() => {
    const term = name.trim();
    return term ? candidates.filter(person => person.displayName.includes(term)) : candidates;
  }, [name, candidates]);
  const count = selected?.size ?? candidates.length;
  const send = useMutation({
    mutationFn: async (request: { body: S['AnnouncementInput']; key: string }) => dataOrThrow(await api.POST('/announcements', {
      body: request.body, params: { header: { 'Idempotency-Key': request.key } },
    })),
    onSuccess: published,
  });
  // A lost response might follow a commit. Retry that exact request, not a second broadcast.
  const uncertain = send.isError && (!(send.error instanceof ApiFailure) || send.error.status >= 500);
  const locked = send.isPending || uncertain;
  const discardUpload = () => { newUpload(n => n + 1); setWaiting(false); };
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (locked || waiting || !count || !title.trim() || !body.trim()) return;
    send.mutate({ key: crypto.randomUUID(), body: {
      title: title.trim(), body: body.trim(), targetRole: role || undefined, deadline: deadline || undefined,
      recipientBindingIds: selected ? [...selected] : undefined, fileIds: files.length ? files.map(file => file.id) : undefined,
    }});
  }
  return <form className="panel bulletin-form" onSubmit={submit} aria-label="新建公告">
    <div className="panel-heading"><h2>新建公告</h2><span className="biz-note">仅本部门 · {selected ? `已选 ${count} 个身份` : `当前 ${count} 个在岗身份，按发送时名单投递`}</span></div>
    <fieldset disabled={locked}>
      <div className="biz-fields bulletin-fields">
        <label>标题<input required value={title} onChange={e => setTitle(e.target.value)} placeholder="填写公告标题" maxLength={128} /></label>
        <div className="biz-field"><div className="bulletin-target"><label htmlFor="target-role">通知范围</label>
          <button type="button" className="text-action" aria-pressed={selected !== null} onClick={() => { select(selected ? null : new Set()); search(''); }}>{selected ? '返回按范围发送' : '指定人员'}</button>
        </div>
          <select id="target-role" value={role} onChange={e => { setRole(e.target.value as Role | ''); select(selected ? new Set() : null); search(''); }}>
            {session.role === 'director' && <option value="">本部门全体员工</option>}
            {roles.map(key => <option value={key} key={key}>全体{roleLabel(key)}</option>)}
          </select>
        </div>
        <label>截止日期<input type="date" value={deadline} onChange={e => setDeadline(e.target.value)} /></label>
      </div>
      {selected && <div className="bulletin-people">
        <input type="search" aria-label="查找接收人" placeholder="按姓名查找" value={name} onChange={e => search(e.target.value)} />
        {name.trim() && !matches.length && <p>没有姓名匹配的接收人。</p>}
        <div>{matches.map(person => <label key={person.bindingId}>
          <input type="checkbox" checked={selected.has(person.bindingId)} onChange={e => {
            const next = new Set(selected);
            if (e.target.checked) next.add(person.bindingId); else next.delete(person.bindingId);
            select(next);
          }} />
          {person.displayName} · {roleLabel(person.role)} <small>{person.bindingId.slice(-6)}</small>
        </label>)}</div>
      </div>}
      {!candidates.length && <p className="biz-note">该范围内暂无可接收公告的在岗人员。</p>}
      <div className="bulletin-body">
        <label className="biz-field">公告正文<textarea required value={body} rows={3} onChange={e => setBody(e.target.value)} placeholder="填写通知事项与办理要求" maxLength={2048} /></label>
        <div className="biz-field">添加附件
          {files.length < 10 && <div>
            <PrivateUpload key={upload} onPendingChange={setWaiting} purpose="announcement" resourceId={session.departmentId} label="公告附件" picker={<span>＋ 选择文件</span>}
              onReady={file => { if (file) { setFiles(prev => [...prev, file]); discardUpload(); } }} />
            {waiting && <button type="button" className="text-action" onClick={discardUpload}>移除待上传文件</button>}
          </div>}
          {files.map(file => <div key={file.id} className="bulletin-target">{file.filename}
            <button type="button" className="text-action" onClick={() => setFiles(files.filter(f => f.id !== file.id))}>移除</button>
          </div>)}
        </div>
      </div>
    </fieldset>
    {send.isError && <Failure error={send.error} />}
    <div className="biz-actions">
      {confirmation && !send.isError && !title && !body && <span role="status" className="bulletin-success">{confirmation}</span>}
      {uncertain && <span>结果不确定，请先核对历史记录。同一请求重试不会重复发送。</span>}
      <button type="button" className="text-action" onClick={reset} disabled={send.isPending}>取消</button>
      {uncertain ? <button type="button" className="biz-primary" onClick={() => send.mutate(send.variables)}>重试原请求</button>
        : <button type="submit" className="biz-primary" disabled={locked || waiting || !title.trim() || !body.trim() || !count}>{send.isPending ? '正在发送…' : '发送公告'}</button>}
    </div>
  </form>;
}

export default function Announcements() {
  const { api, session } = useWorkspace();
  const cache = useQueryClient();
  const [version, setVersion] = useState(0);
  const [filter, change] = useState<HistoryFilter>({});
  const [confirmation, setConfirmation] = useState('');
  const roster = useQuery({ queryKey: ['portal', 'announcements', 'recipients'], enabled: !session.systemPreview,
    queryFn: async ({signal}) => dataOrThrow(await api.GET('/announcements/recipients', {signal})),
  });
  function published(message: Message) {
    setConfirmation(`《${message.title}》已发送至 ${message.recipientCount} 个站内收件箱。`);
    setVersion(v => v + 1); change({});
    void cache.invalidateQueries({queryKey: historyKey});
  }
  return <div className="bulletin-board">
    {!session.systemPreview && <QueryState query={roster}>{page => <Compose key={version} people={page.items} published={published} confirmation={confirmation}
      reset={() => { setVersion(v => v + 1); setConfirmation(''); }} />}</QueryState>}
    <History key={version} filter={filter} change={change} />
  </div>;
}
