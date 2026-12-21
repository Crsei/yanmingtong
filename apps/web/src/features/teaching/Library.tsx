import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { PageRows, TeachingDialog, libraryKinds, useAppend, useLibrary, useRoster, type Schema } from './common';
import './advising.css';

type Material = Schema['B3Material'];
type Receipt = { at: Date; count: number; recipients: string[]; body: string; attachments: number };
type Forwarding = { ids: string[]; toggle: (id: string) => void; disabled: boolean };
const categories = Object.keys(libraryKinds) as Material['category'][];
const maxFiles = 8, maxStudents = 128;

function DocumentBody({ file, title }: { file: Blob; title: string }) {
  const [url, setUrl] = useState('');
  const [zoom, setZoom] = useState(100);
  const pdf = file.type === 'application/pdf';
  const recording = file.type === 'video/mp4';
  const format = recording ? 'MP4' : pdf ? 'PDF' : file.type === 'image/png' ? 'PNG' : 'JPEG';
  const [failed, setFailed] = useState(false);
  const size = file.size < 1024 ? `${file.size} B` : file.size < 1024 ** 2
    ? `${(file.size / 1024).toFixed(1)} KB` : `${(file.size / 1024 ** 2).toFixed(1)} MB`;
  useEffect(() => {
    const next = URL.createObjectURL(file);
    setUrl(next);
    return () => URL.revokeObjectURL(next);
  }, [file]);
  if (!url) return null;
  return <>
    <div className="library-preview-tools">
      <span className="badge" data-tone="blue">{format} · 只读预览</span>
      {pdf ? <span>在 PDF 阅读器中翻页、缩放</span> : !recording && !failed && <div role="group" aria-label="图片缩放">
        <button type="button" aria-label="缩小预览" disabled={zoom <= 50} onClick={() => setZoom(z => z - 25)}>−</button>
        <button type="button" aria-label="重置缩放" title="恢复至 100%" disabled={zoom === 100} onClick={() => setZoom(100)}>{zoom}%</button>
        <button type="button" aria-label="放大预览" disabled={zoom >= 250} onClick={() => setZoom(z => z + 25)}>＋</button>
      </div>}
    </div>
    {pdf ? <iframe className="teach-preview" src={`${url}#view=FitH`} title={title} referrerPolicy="no-referrer" />
      : failed ? <p role="alert">{recording ? '浏览器无法播放此录屏，请下载原件查看。' : '图片无法显示，请下载原件查看。'}</p>
      : recording ? <video className="teach-preview" aria-label={title} controls playsInline preload="metadata" src={url} onError={() => setFailed(true)} />
      : <div className="teach-preview" tabIndex={0} role="region" aria-label="图片预览">
        <img style={{ width: `${zoom}%`, height: `${zoom}%` }} src={url} alt={title} onError={() => setFailed(true)} />
      </div>}
    <p className="library-file-info"><span>文件信息</span><span title={`${file.size.toLocaleString('zh-CN')} 字节`}>{format} · {size}</span></p>
  </>;
}

export function Preview({ item, onDismiss }: { item: Material; onDismiss: () => void }) {
  return <FilePreview item={item} category={libraryKinds[item.category]} onDismiss={onDismiss} />;
}

export function FilePreview({ item, category, onDismiss }: {
  item: Pick<Material, 'fileId' | 'title'> & { category?: string }; category: string; onDismiss: () => void;
}) {
  const { api, session } = useWorkspace();
  const query = useQuery({
    queryKey: ['portal', 'teaching', 'preview', session.bindingId, item.fileId],
    enabled: !session.systemPreview,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const file = dataOrThrow(await api.GET('/files/{id}/access', {
        params: { path: { id: item.fileId } }, parseAs: 'blob', cache: 'no-store', signal,
      }));
      if (!['application/pdf', 'image/png', 'image/jpeg'].includes(file.type) && !(item.category === 'lesson_evidence' && file.type === 'video/mp4')) throw new Error('暂不支持预览该文件格式。');
      return file;
    },
  });
  return <TeachingDialog title={`资料预览 · ${item.title}`} onDismiss={onDismiss}>
    {session.systemPreview ? <p className="biz-note">系统预览不提供私有文件内容。</p> :
      query.isFetching ? <p role="status">正在读取授权文件…</p> :
      <QueryState query={query}>{file => <DocumentBody file={file} title={item.title} />}</QueryState>}
    <footer className="teach-submit library-download"><span>{category}</span><button type="button" className="button outline" onClick={onDismiss}>取消</button>
      {query.isSuccess && !query.isFetching && <DownloadFile id={item.fileId}>下载资料</DownloadFile>}
    </footer>
  </TeachingDialog>;
}

export function MaterialIcon({ category }: { category: Material['category'] }) {
  return <svg width="31" height="31" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    {category === 'lecture' ? <path d="M2 4h20M4 4v12h16V4m-8 12v5m-4 0 4-3 4 3M10 7l5 3-5 3z" />
      : category === 'skills' ? <path d="M2 5h20v14H2zM10 9l5 3-5 3z" />
      : <path d="M4 5h16M4 10h16M4 15h16M4 20h10" />}
  </svg>;
}

export function LibraryBrowser({ items, forwarding, manage }: {
  items: Material[]; forwarding?: Forwarding; manage?: { edit: (id: string) => void; disabled: boolean };
}) {
  const [category, setCategory] = useState('');
  const [keyword, setKeyword] = useState('');
  const [order, setOrder] = useState('');
  const [focused, setFocused] = useState('');
  const [preview, setPreview] = useState('');
  const selected = items.find(m => m.id === preview);
  const rows = useMemo(() => {
    const term = keyword.trim().toLowerCase();
    const matches = items.filter(m => (!category || m.category === category) && m.title.toLowerCase().includes(term));
    if (order === 'category') matches.sort((a, b) => libraryKinds[a.category].localeCompare(libraryKinds[b.category], 'zh-CN'));
    else if (order) matches.sort((a, b) => order === 'asc' ? a.title.localeCompare(b.title, 'zh-CN') : b.title.localeCompare(a.title, 'zh-CN'));
    return matches;
  }, [items, category, keyword, order]);
  function open(id: string) { setFocused(id); setPreview(id); }
  return <section className="panel library-browser" aria-label={manage ? '本部门资料' : '已开放资料'}>
    <div className="page-heading">
      <div className="biz-tabs" role="group" aria-label="资料类别">
        <button type="button" aria-pressed={!category} onClick={() => setCategory('')}>全部资料</button>
        {categories.map(c => <button key={c} type="button" aria-pressed={category === c} onClick={() => setCategory(c)}>{libraryKinds[c].replace('资料', '')}</button>)}
      </div>
      <div className="biz-toolbar teach-filter">
        <input type="search" aria-label="搜索资料名称" placeholder="搜索资料名称 / 关键词" value={keyword} onChange={e => setKeyword(e.target.value)} />
        <select aria-label="资料排序" value={order} onChange={e => setOrder(e.target.value)}>
          <option value="">默认排序</option><option value="asc">名称升序</option><option value="desc">名称降序</option><option value="category">按分类</option>
        </select>
      </div>
    </div>
    <div className="library-summary"><span aria-live="polite">共 {rows.length} 份资料{forwarding && ` · 已选 ${forwarding.ids.length} / ${maxFiles} 份`}</span>
      <span><svg aria-hidden="true" width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5"><rect x="2.5" y="7" width="11" height="7" rx="1"/><path d="M5 7V5a3 3 0 0 1 6 0v2m-3 3v2"/></svg>{manage ? '教务维护 · 按名单开放' : '教务维护 · 只读资料库'}</span>
    </div>
    {rows.length ? <PageRows items={rows} size={6} unit="份资料" key={JSON.stringify([category, keyword, order])}>{page => {
      const current = page.find(m => m.id === focused) ?? page.find(m => forwarding?.ids.includes(m.id)) ?? page[0]!;
      return <div className="library-shelf">
        <div className="teach-materials">{page.map(m => {
          const checked = forwarding?.ids.includes(m.id) ?? false;
          const limited = forwarding && !checked && forwarding.ids.length >= maxFiles;
          const active = current.id === m.id;
          return <article key={m.id} data-current={active} data-selected={checked}>
            <div>
              <h3><button type="button" onClick={() => setFocused(m.id)} aria-pressed={active} title={m.title}><span>{m.title}</span></button></h3>
              <span className="badge" data-tone="blue">{libraryKinds[m.category]}</span>
              {checked && <span className="library-checked">{manage ? '已选发送' : '已选转发'}</span>}
              <div className="biz-actions">
                <button type="button" className="library-open" aria-haspopup="dialog" onClick={() => open(m.id)}>预览</button>
                <DownloadFile id={m.fileId}>下载资料<span aria-hidden="true"> ↓</span></DownloadFile>
                {manage && <button type="button" className="text-action" disabled={manage.disabled} onClick={() => manage.edit(m.id)}>设置开放范围</button>}
              </div>
            </div>
            <button type="button" className="teach-document" data-kind={m.category} onClick={() => open(m.id)} aria-label={`预览 ${m.title}`} aria-haspopup="dialog"><MaterialIcon category={m.category} /></button>
            {forwarding && <input type="checkbox" aria-label={`${manage ? '发送' : '转发'} ${m.title}`} checked={checked} disabled={forwarding.disabled || limited}
              onChange={() => { setFocused(m.id); forwarding.toggle(m.id); }} />}
          </article>;
        })}</div>
        <aside aria-label="当前资料">
          <span className="library-current">当前资料</span>
          <strong aria-live="polite">{current.title}</strong>
          <span className="badge" data-tone="blue">{libraryKinds[current.category]}</span>
          {manage && <small>版本 {current.version} · 资料编号：{current.id}</small>}
          <div className="biz-actions"><button type="button" className="library-open" aria-haspopup="dialog" onClick={() => open(current.id)}>只读预览</button>
            {forwarding && <button type="button" className="text-action" onClick={() => forwarding.toggle(current.id)}
              disabled={forwarding.disabled || (!forwarding.ids.includes(current.id) && forwarding.ids.length >= maxFiles)}>
              {manage ? (forwarding.ids.includes(current.id) ? '取消选择' : '选择此资料') :
                (forwarding.ids.includes(current.id) ? '取消转发' : '转发此资料')}</button>}
          </div>
        </aside>
      </div>;
    }}</PageRows> : items.length ? <Empty title="没有匹配的资料">请切换分类或修改关键词。
      <button type="button" className="text-action" onClick={() => { setCategory(''); setKeyword(''); }}>清除资料筛选</button>
    </Empty> : manage ? <Empty title="暂无资料">请先上传文件并将其加入本部门资料库。</Empty>
      : <Empty title="暂无已开放资料">当前身份尚无可查看的资料，请联系教务核对开放范围。</Empty>}
    {selected && <Preview item={selected} key={selected.fileId} onDismiss={() => setPreview('')} />}
  </section>;
}

function SendHistory({ records }: { records: Receipt[] }) {
  return <Panel title="发送记录" actions={<span className="biz-note">仅本次页面</span>}>
    <div className="table-scroll"><table>
      <thead><tr><th>回执时间</th><th>发送范围</th><th>消息内容</th><th>登记结果</th></tr></thead>
      <tbody>{records.map((r, index) => <tr key={`${r.at.getTime()}-${index}`}>
        <td><time dateTime={r.at.toISOString()}>{r.at.toLocaleTimeString('zh-CN', { hour12: false })}</time></td>
        <td>{r.recipients.join('、')}</td><td>{r.body}{r.attachments > 0 && <small>附 {r.attachments} 份资料</small>}</td>
        <td><span className="badge" data-tone="green">已登记 {r.count} 条</span></td>
      </tr>)}</tbody>
    </table></div>
    {!records.length && <p className="library-no-history">暂无发送记录</p>}
    <p className="biz-note">仅显示本页收到的站内消息登记回执，不代表学生已读。离开页面后清空。</p>
  </Panel>;
}

function Compose({ materials }: { materials: Material[] }) {
  const { api } = useWorkspace();
  const roster = useRoster();
  const action = useAppend();
  const students = useMemo(() => {
    const own = new Map<string, string>();
    for (const plan of roster.data?.items ?? []) if (plan.assignedToMe) own.set(plan.studentId, plan.name);
    return own;
  }, [roster.data]);
  const [studentIds, setStudents] = useState<string[]>([]);
  const [materialIds, setMaterials] = useState<string[]>(() => {
    const selected = new URLSearchParams(window.location.search).get('material');
    return selected && materials.some(m => m.id === selected) ? [selected] : [];
  });
  const [search, setSearch] = useState('');
  const [message, setMessage] = useState('');
  const [confirm, setConfirm] = useState(false);
  const [records, setRecords] = useState<Receipt[]>([]);
  const recipients = studentIds.filter(id => students.has(id));
  const attachments = materials.filter(m => materialIds.includes(m.id));
  const selectionChanged = recipients.length !== studentIds.length || attachments.length !== materialIds.length;
  const matches = useMemo(() => {
    const term = search.trim().toLowerCase();
    return Array.from(students).filter(([id, name]) => name.toLowerCase().includes(term) || id.includes(term));
  }, [search, students]);
  const body = message.trim();
  const blocked = action.disabled || roster.isError || !body || !recipients.length || selectionChanged;
  const names = recipients.map(id => students.get(id)!);
  function send() {
    if (blocked) return;
    setConfirm(false);
    void action.run(async () => {
      const r = dataOrThrow(await api.POST('/advising/messages', { body: { studentIds: recipients, materialIds, body } }));
      const record = { at: new Date(), count: r.count, recipients: names, body, attachments: materialIds.length };
      setRecords(previous => [record, ...previous]);
      return `已登记 ${r.count} 条站内消息（非已读回执）。`;
    }, () => { setStudents([]); setMaterials([]); setSearch(''); setMessage(''); });
  }
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (blocked) return;
    if (attachments.length || recipients.length > 1) setConfirm(true);
    else send();
  }
  return <>
    <LibraryBrowser items={materials} forwarding={{
      ids: attachments.map(m => m.id), disabled: action.disabled || roster.isError || !students.size,
      toggle: id => setMaterials(materialIds.includes(id) ? materialIds.filter(m => m !== id) : [...materialIds, id]),
    }} />
    <QueryState query={roster}>{() => students.size ? <div className="library-messages">
      <Panel title="发送专业消息" actions={<svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" stroke="currentColor" strokeWidth="1.5" fill="none" strokeLinejoin="round"><path d="M1 6 15 1l-5 14-2-7-7-2zM8 8l7-7" /></svg>}>
        <form onSubmit={submit} className="teach-form">
          <fieldset disabled={action.disabled}><legend className="sr-only">收件学生</legend>
            <div className="library-recipients"><span>本人名下 · 已选 {recipients.length} / {maxStudents} 人</span>
              {recipients.length > 0 && <button type="button" className="text-action" onClick={() => setStudents([])}>清空</button>}
              {students.size <= maxStudents && <button type="button" className="text-action" onClick={() => setStudents([...students.keys()])}>全选名下学生</button>}
            </div>
            <input type="search" aria-label="筛选收件人" placeholder="选择我的专业学生（可多选发送）" value={search} onChange={e => setSearch(e.target.value)} />
            <div className="teach-choices">{matches.map(([id, name]) =>
              <label key={id} title={id}><input type="checkbox" checked={recipients.includes(id)} disabled={!recipients.includes(id) && recipients.length >= maxStudents}
                onChange={e => setStudents(e.target.checked ? [...recipients, id] : recipients.filter(s => s !== id))} />
                <span>{name}<small>{id}</small></span>
              </label>)}
              {!matches.length && <p className="biz-note">没有符合条件的收件人。</p>}
            </div>
            {!!attachments.length && <div className="library-picked">{attachments.map(m =>
              <button type="button" key={m.id} aria-label={`移除资料 ${m.title}`} onClick={() => setMaterials(materialIds.filter(id => id !== m.id))}>{m.title} ×</button>)}</div>}
            {selectionChanged && <p role="alert">收件人或资料的授权已变化。<button className="button outline" type="button" onClick={() => { setStudents(recipients); setMaterials(attachments.map(m => m.id)); setConfirm(false); }}>移除失效选择</button></p>}
            <label className="biz-field">通知正文<textarea required maxLength={2048} value={message} onChange={e => setMessage(e.target.value)} placeholder="输入需要发送给学生的消息" /></label>
          </fieldset>
          <div className="teach-submit">
            <span title={names.join('、')}>{names.length ? `${names.length} 位收件人` : '请选择收件人'} · {attachments.length ? `${attachments.length} 份附件` : '纯文字通知'}</span>
            <button type="submit" className="biz-primary" disabled={blocked}>发送通知</button>
          </div>{action.feedback}
        </form>
      </Panel>
      <SendHistory records={records} />
      {confirm && <TeachingDialog title="确认发送" onDismiss={() => setConfirm(false)}>
        <div className="library-confirm">
          <Notice>将发送至 {names.length} 位学生：{names.join('、')}</Notice>
          <p>{body}</p>
          {attachments.length > 0 && <section>
            <h3>随附资料 · {attachments.length} 份</h3>
            <ul>{attachments.map(m => <li key={m.id}>{m.title}</li>)}</ul>
            <small>所有收件人须已有授权，否则整批不发送。</small>
          </section>}
          {selectionChanged && <p role="alert">授权已变化，请取消后重新选择。</p>}
        </div>
        <footer className="teach-submit"><button type="button" className="button outline" onClick={() => setConfirm(false)}>取消</button>
          <button type="button" className="biz-primary" onClick={send} disabled={blocked}>确认发送</button></footer>
      </TeachingDialog>}
    </div> : <Empty title="暂无本人负责的学生">同专业的只读学生不能作为通知收件人。</Empty>}</QueryState>
  </>;
}

function LibraryCenter({ advising, messages = false }: { advising: boolean; messages?: boolean }) {
  const query = useLibrary();
  return <div className="library-center" data-advising={advising}>
    <div className="page-heading">
      <PageTitle title={messages ? '消息与资料管理' : '资料中心'}>共享教学资料只读 · {advising ? '专业消息发送与登记记录' : '预览与下载已开放课件'}</PageTitle>
      {advising && <PageLink className="badge" to={messages ? '/advising/resources' : '/advising/messages'}>{messages ? '返回资料中心' : '学管权限 · 发送学生通知'}</PageLink>}
    </div>
    <Notice>全局资料库仅由教务维护。可预览、下载，不可上传、编辑或删除。{advising && '仅可向本人名下学生发送站内消息，转发不扩大授权。'}</Notice>
    <QueryState query={query}>{({ items }) => advising ? <Compose materials={items} /> : <LibraryBrowser items={items} />}</QueryState>
  </div>;
}

export function Library({ advising }: { advising: boolean }) {
  return <LibraryCenter advising={advising} />;
}

export function Messages() {
  return <LibraryCenter advising messages />;
}
