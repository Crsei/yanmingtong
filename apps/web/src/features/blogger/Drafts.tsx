import * as Dialog from '@radix-ui/react-dialog';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { Empty } from '../../ui/Feedback';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { clock, LinkMark, PublishedLink, recordPage, RecordPages, usePublications, webLink } from './records';

type Draft = components['schemas']['PromotionDraft'];
type Input = components['schemas']['PromotionDraftInput'];
const actions = { create: '创建草稿', save: '保存修改', publish: '登记发布' };

function manuscript(d?: Draft): Input {
  return { expectedVersion: d?.version ?? 0, topic: d?.topic ?? '', script: d?.script,
    imageIds: d?.imageIds ?? [], platform: d?.platform, account: d?.account, url: d?.url, notes: d?.notes };
}

function ImageTile({ id, index, remove }: { id: string; index: number; remove?: () => void }) {
  const { api, session } = useWorkspace();
  const [preview, setPreview] = useState(false);
  const [url, setUrl] = useState('');
  const image = useQuery({
    queryKey: ['portal', 'blogger-image', session.bindingId, id],
    enabled: preview && !session.systemPreview, gcTime: 0,
    queryFn: async ({ signal }) => {
      const file = dataOrThrow(await api.GET('/files/{id}/access', {
        params: { path: { id } }, parseAs: 'blob', cache: 'no-store', signal,
      }));
      if (file.type !== 'image/png' && file.type !== 'image/jpeg') throw new Error('无法预览此文件格式。');
      return file;
    },
  });
  useEffect(() => {
    if (!image.data) return;
    const src = URL.createObjectURL(image.data);
    setUrl(src);
    return () => URL.revokeObjectURL(src);
  }, [image.data]);
  if (session.systemPreview) return <span className="biz-note">配图 {index}（系统预览不提供私有文件内容）</span>;
  return <div className="blogger-image-tile">
    {preview ? <QueryState query={image}>{() => url && <img src={url} alt={`配图 ${index}`} />}</QueryState>
      : <button type="button" className="blogger-image-button" onClick={() => setPreview(true)}>预览配图 {index}</button>}
    <DownloadFile id={id}>下载配图 {index}</DownloadFile>
    {remove && <button type="button" className="text-action" onClick={remove}>移除配图 {index}</button>}
  </div>;
}

type Editor = { initial?: Draft; trigger: HTMLButtonElement };
function DraftEditor({ initial, close, restoreFocus }: { initial?: Draft; close: () => void; restoreFocus: () => void }) {
  const { api, session } = useWorkspace();
  const queries = useQueryClient();
  const [id] = useState(() => initial?.id ?? crypto.randomUUID());
  const [saved, setSaved] = useState(initial);
  const [form, setForm] = useState(() => manuscript(initial));
  const [dirty, setDirty] = useState(false);
  const [adding, setAdding] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const writing = useRef(false);
  const published = !!saved?.promotionId;
  const ready = !!saved && !dirty && !adding && !conflict && !published;

  function edit(change: Partial<Input>) {
    setForm(current => ({ ...current, ...change }));
    setDirty(true); setConfirmed(false); setNotice(''); setError('');
  }
  async function submit(mode: 'save' | 'publish' | 'reload' | 'close') {
    if (writing.current) return;
    if ((mode === 'reload' || mode === 'close') && (dirty || adding) && !window.confirm('有未保存的修改，确定放弃吗？')) return;
    if (mode === 'close') { close(); return; }
    if (adding || published) return;
    if (mode === 'publish' && (!ready || !confirmed)) return;
    if (mode === 'save' && (!form.topic.trim() || conflict)) {
      setError(conflict ? '请先核对最新版本。' : '请填写宣发选题。'); return;
    }
    writing.current = true; setBusy(true); setError(''); setNotice('');
    const params = { path: { id } };
    try {
      let result: Draft;
      if (mode === 'reload') {
        result = dataOrThrow(await api.GET('/blogger/promotion-drafts/{id}', { params }));
      } else if (mode === 'publish') {
        result = dataOrThrow(await api.POST('/blogger/promotion-drafts/{id}/publish', {
          params, body: { expectedVersion: form.expectedVersion, confirmed },
        }));
        setNotice('已登记发布，可在登记获客时关联这条宣发。');
      } else {
        const body: Input = { ...form, topic: form.topic.trim(), script: form.script?.trim() ? form.script : undefined,
          platform: form.platform?.trim() || undefined, account: form.account?.trim() || undefined,
          url: form.url?.trim() || undefined, notes: form.notes?.trim() || undefined };
        result = dataOrThrow(await api.PUT('/blogger/promotion-drafts/{id}', { params, body }));
        setNotice(`草稿已保存 · 第 ${result.version} 版`);
      }
      setSaved(result); setForm(manuscript(result)); setDirty(false); setConfirmed(false); setConflict(false);
      void queries.invalidateQueries({ queryKey: ['portal', 'blogger', 'publications', session.bindingId] });
      if (result.promotionId) void queries.invalidateQueries({ queryKey: ['portal', 'blogger', 'promotion-choices', session.bindingId] });
    } catch (cause) {
      if (cause instanceof ApiFailure && cause.status === 409) setConflict(true);
      const retryable = !(cause instanceof ApiFailure) || cause.status >= 500;
      setError(explain(cause) + (retryable && mode !== 'reload' ? ' 未收到回执，可保持内容不变重试同一操作。' : ''));
    } finally { writing.current = false; setBusy(false); }
  }
  const complete = !!saved?.platform && !!saved.account && webLink(saved.url ?? '');
  return <Dialog.Root open onOpenChange={open => { if (!open) void submit('close'); }}>
    <Dialog.Portal container={document.getElementById('workspace-overlays')}>
    <Dialog.Overlay className="blogger-overlay" />
    <Dialog.Content className="biz-page blogger-dialog blogger-draft" aria-describedby={undefined}
      onInteractOutside={event => event.preventDefault()}
      onCloseAutoFocus={event => { event.preventDefault(); restoreFocus(); }}>
    <div className="blogger-draft-heading">
      <Dialog.Title>{published ? '已发布原稿' : '编写宣发'}</Dialog.Title>
      <span className="badge" data-tone="blue">{busy ? '正在处理…' : dirty ? '未保存' : saved ? `第 ${saved.version} 版` : '新建草稿'}</span>
      <Dialog.Close type="button" aria-label="返回稿件列表" title="返回稿件列表" className="blogger-close" disabled={busy}>×</Dialog.Close>
    </div>
    <form className="blogger-draft-form" onSubmit={event => { event.preventDefault(); if (dirty) void submit('save'); }}>
      <fieldset disabled={busy || published} aria-label="发布信息" className="blogger-draft-details">
        <Notice tone="info">当前博主：{session.displayName} · {published ? '原稿和登记信息不可修改。' : '仅本人可见，填写选题后即可保存草稿。'}</Notice>
        <label className="biz-field">选题标题<input required maxLength={128} placeholder="请输入选题" value={form.topic} onChange={e => edit({ topic: e.target.value })}/></label>
        <div className="biz-fields">
          <label>宣发平台<input maxLength={128} placeholder="请输入平台" value={form.platform ?? ''} onChange={e => edit({ platform: e.target.value })}/></label>
          <label>发布账号<input maxLength={128} placeholder="请输入账号" value={form.account ?? ''} onChange={e => edit({ account: e.target.value })}/></label>
        </div>
        <label className="biz-field">发布链接<span className="blogger-link-input"><LinkMark />
          <input inputMode="url" maxLength={2048} placeholder="https://" value={form.url ?? ''} onChange={e => edit({ url: e.target.value })}/>
        </span></label>
        {published && saved?.url ? <PublishedLink url={saved.url} /> : <p className="biz-note">请填写完整的 http:// 或 https:// 链接，不含账号密码。</p>}
        <label className="biz-field">备注<textarea rows={4} maxLength={2048} placeholder="选填" value={form.notes ?? ''} onChange={e => edit({ notes: e.target.value })}/></label>
      </fieldset>
      <div className="blogger-materials">
        <label className="biz-field">脚本<textarea rows={4} disabled={busy || published} maxLength={10000} value={form.script ?? ''} onChange={e => edit({ script: e.target.value })}/></label>
        <div className="blogger-image-heading">配图素材<small>已上传 {form.imageIds.length} / 9 张</small></div>
        <div className="blogger-images">
          {form.imageIds.map((fileId, index) => <ImageTile id={fileId} key={fileId} index={index + 1}
            remove={published || busy ? undefined : () => edit({ imageIds: form.imageIds.filter(v => v !== fileId) })} />)}
          {!published && form.imageIds.length < 9 && !adding && <button type="button" className="blogger-image-button" disabled={busy} onClick={() => setAdding(true)}>
            <span aria-hidden="true">＋</span>添加配图
          </button>}
          {published && !form.imageIds.length && <span className="biz-note">无配图</span>}
        </div>
        {adding && <>
          <PrivateUpload label="选择配图" purpose="promotion_image" resourceId={session.userId} onReady={file => {
            if (!file) return;
            edit({ imageIds: [...form.imageIds, file.id] }); setAdding(false);
          }}/>
          <button type="button" className="text-action" onClick={() => setAdding(false)}>取消添加配图</button>
        </>}
        <div className="blogger-image-heading">发布状态</div>
        <div className="blogger-publish-state" data-published={published}>{published ? '已发布' : '草稿'}</div>
        {!published && <p className="blogger-publish-tip">仅登记已对外发布的内容，不会代为发帖。{!ready || !complete ? '请填写平台、账号和有效发布链接并保存草稿。' : '登记后不可更改。'}</p>}
        {saved && <><h3>操作日志</h3><ol className="blogger-history">{saved.history.map(h => <li key={h.version}>
          <time dateTime={h.recordedAt}>{clock.format(new Date(h.recordedAt))}</time><span>第 {h.version} 版 · {actions[h.action]}</span>
        </li>)}</ol></>}
        {error && <p role="alert" className="error-panel">{error}</p>}
        {conflict && <div className="biz-actions">本地内容已保留，可先复制需要的文字。<button type="button" className="button outline" disabled={busy || adding} onClick={() => void submit('reload')}>重新载入最新版本</button></div>}
        {notice && <p className="blogger-receipt" role="status">{notice}</p>}
        {!published && <div className="blogger-draft-footer">
          {adding && <p className="biz-note">请先完成或取消配图上传。</p>}
          {ready && complete && <label><input type="checkbox" disabled={busy} checked={confirmed} onChange={e => setConfirmed(e.target.checked)}/>我确认此链接已在外部平台发布</label>}
          <div className="biz-actions">
            <button type="submit" className="button outline" disabled={busy || adding || !dirty || conflict}>保存草稿</button>
            <button type="button" className="biz-primary" disabled={busy || !ready || !complete || !confirmed} onClick={() => void submit('publish')}>登记发布</button>
          </div>
        </div>}
      </div>
    </form>
    </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}

const tabs = ['全部', '草稿', '已发布'] as const;

export function Drafts() {
  const { api } = useWorkspace();
  const list = usePublications();
  const newDraft = useRef<HTMLButtonElement>(null);
  const platforms = useMemo(() => {
    const values = new Set<string>();
    for (const row of list.data?.rows ?? []) if (row.post) values.add(row.post.platform);
    return values;
  }, [list.data]);
  const [page, setPage] = useState(0);
  const [tab, setTab] = useState<typeof tabs[number]>('全部');
  const [search, setSearch] = useState('');
  const [platform, setPlatform] = useState('');
  const [order, setOrder] = useState('new');
  const [editing, setEditing] = useState<Editor>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  async function open(id: string, trigger: HTMLButtonElement) {
    setLoading(true); setError('');
    try {
      const initial = dataOrThrow(await api.GET('/blogger/promotion-drafts/{id}', { params: { path: { id } } }));
      setEditing({ initial, trigger });
    }
    catch (cause) { setError(explain(cause)); }
    finally { setLoading(false); }
  }
  const data = list.data;
  const counts = [data?.rows.length, data?.unpublished, data?.published];
  return <section className="panel blogger-records blogger-publications" aria-label="宣发记录">
    <div className="biz-tabs">{tabs.map((t, i) => <button type="button" key={t} aria-pressed={tab === t} onClick={() => {
      setTab(t); setPage(0); setPlatform('');
    }}>{t} {counts[i]}</button>)}</div>
    {editing && <DraftEditor initial={editing.initial} close={() => { setEditing(undefined); setError(''); }}
      restoreFocus={() => (editing.trigger.isConnected ? editing.trigger : newDraft.current)?.focus()} />}
    {error && <p className="error-panel" role="alert">{error}</p>}
    <div className="biz-toolbar blogger-filters">
      <input type="search" aria-label="搜索宣发" placeholder={tab === '草稿' ? '搜索选题' : '搜索选题 / 账号 / 备注'} value={search}
        onChange={e => { setSearch(e.target.value); setPage(0); }} />
      {tab !== '草稿' && <select aria-label="按平台筛选" value={platform} onChange={e => { setPlatform(e.target.value); setPage(0); }}>
        <option value="">全部平台</option>
        {Array.from(platforms, value => <option key={value}>{value}</option>)}
      </select>}
      <select aria-label="按更新时间排序" value={order} onChange={e => { setOrder(e.target.value); setPage(0); }}>
        <option value="new">最新优先</option><option value="old">最早优先</option>
      </select>
      {(search || platform) && <button type="button" className="text-action" onClick={() => { setSearch(''); setPlatform(''); setPage(0); }}>清空</button>}
      <button type="button" ref={newDraft} disabled={loading} className="button outline blogger-new-draft" onClick={event => setEditing({ trigger: event.currentTarget })}>新建草稿</button>
    </div>
    <QueryState query={list}>{items => {
      const term = search.trim().toLowerCase();
      const rows = tab === '全部' && !platform && !term && order === 'new' ? items.rows : items.rows.filter(({ post, draft }) =>
        (tab === '全部' || (tab === '草稿' ? !post : !!post)) && (!platform || post?.platform === platform) &&
        (!term || [draft?.topic, post?.account, post?.platform, post?.notes, post?.url].some(value => value?.toLowerCase().includes(term))));
      if (order === 'old') rows.reverse();
      const { page: current, visible } = recordPage(rows, page);
      return <>
        {!items.rows.length ? <Empty title="暂无宣发">新建草稿，或直接登记已发布的链接。</Empty>
          : !rows.length ? <p className="biz-note">没有匹配的宣发记录。</p>
          : <div className="table-scroll"><table aria-label="我的宣发">
            <thead><tr>{['平台', '发布账号', '选题 / 状态', '更新时间', '发布链接', '备注'].map(t => <th key={t} scope="col">{t}</th>)}</tr></thead>
            <tbody>{visible.map(({ draft, post, date, time }) =>
              <tr key={draft?.id ?? post?.id} data-draft={!post}>
                <th scope="row">{post?.platform ?? '—'}</th><td>{post?.account ?? '—'}</td>
                <td>{draft ? <ul className="blogger-drafts"><li>
                  <span title={draft.topic}>{draft.topic}</span>
                  <span className="badge" data-tone={post ? 'green' : undefined}>{post ? '已发布' : '草稿'}</span>
                  <button type="button" disabled={loading} className="text-action" onClick={event => void open(draft.id, event.currentTarget)}>{post ? '查看原稿' : '继续编辑'}</button>
                </li></ul> : <span className="badge" data-tone="green">已发布</span>}</td>
                <td><time dateTime={date}>{clock.format(time)}</time>{draft && <small>第 {draft.version} 版</small>}</td>
                <td>{post ? <PublishedLink url={post.url} /> : '待发布'}</td><td>{post?.notes || '—'}</td>
              </tr>)}</tbody>
          </table></div>}
        <RecordPages count={rows.length} page={current} onChange={setPage} />
      </>;
    }}</QueryState>
    <p className="blogger-rule"><span className="badge" data-tone="blue">发布说明</span>草稿需先保存，再确认外部链接并登记发布。只有已发布的宣发可关联获客。</p>
  </section>;
}
