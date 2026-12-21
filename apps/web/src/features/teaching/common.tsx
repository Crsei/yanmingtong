import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink } from '../../ui/Business';

export type Schema = components['schemas'];
const kinds: Record<string, string> = { paper: '论文', portfolio: '作品集', patent: '专利', competition: '竞赛', writing: '文书', interview: '面试', other: '其他', lesson_evidence: '课程凭证' };
export const kindName = (kind: string) => kinds[kind] ?? kind;
export const deliveryStage = (value: string) => value === 'open' ? '进行中' : value || '未填写';
export const libraryKinds = { lecture: '讲座资料', skills: '技能课资料', text: '文本资料' };
export const lessonKinds = { portfolio: '作品集', design_software: '设计软件', gpa: '绩点辅导', paper: '论文', patent: '专利', competition: '竞赛', other: '其他' };
export const lessonCategories = ['作品集', '夏令营预推免', '论文', '专利', '竞赛', '绩点辅导', '试听课', '南网', '英语课', '其他', '设计软件'] as const;
export const field = (form: FormData, key: string) => String(form.get(key) ?? '').trim();
export function safeUrl(value: string) {
  if (!/^https?:\/\//i.test(value)) return undefined;
  try {
    const url = new URL(value);
    return url.hostname && !url.username && !url.password ? url.href : undefined;
  } catch { return undefined; }
}
export function ExternalLink({ url, children }: { url: string; children: ReactNode }) {
  const href = safeUrl(url);
  return href ? <a href={href} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">{children}（外部网站）</a> : <span>链接格式不受支持</span>;
}
export function useRoster() {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'teaching', 'roster'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/advising/students', { signal })) });
}
export function useLibrary() {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'teaching', 'library'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/teaching/library', { signal })) });
}
export function useOverview() {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'teaching', 'overview'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/teaching/me/overview', { signal })) });
}
export function useTask(id: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'teaching', 'task', id], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/teaching/tasks/{id}', { params: { path: { id } }, signal })) });
}

// Append endpoints have no idempotency contract. A lost response must not cause an automatic replay.
export function useAppend() {
  const cache = useQueryClient();
  const lock = useRef(false);
  const [busy, setBusy] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [failure, setFailure] = useState('');
  const [receipt, setReceipt] = useState('');
  async function run(command: () => Promise<string>, reset: () => void) {
    if (lock.current || uncertain) return;
    lock.current = true; setBusy(true); setReceipt(''); setFailure('');
    try {
      const result = await command();
      reset(); setReceipt(result);
      await cache.invalidateQueries({ queryKey: ['portal'] });
    } catch (e) {
      const unknown = !(e instanceof ApiFailure) || e.status >= 500;
      setFailure(unknown ? '未取得确定回执。请先核对记录，避免重复提交。' : explain(e));
      setUncertain(unknown);
      if (unknown || e instanceof ApiFailure && [403, 404, 409].includes(e.status)) await cache.invalidateQueries({ queryKey: ['portal'] });
    } finally { lock.current = false; setBusy(false); }
  }
  const feedback = <>{failure && <p role="alert" className="error-panel">{failure}</p>}{receipt && <p role="status">{receipt}</p>}
    {uncertain && <button className="button outline" type="button" disabled={busy} onClick={() => { setUncertain(false); setFailure(''); }}>已核对未登记，允许重新提交</button>}</>;
  return { run, disabled: busy || uncertain, feedback };
}
export function Facts({ rows }: { rows: [string, ReactNode][] }) {
  return <dl className="biz-facts">{rows.map(([k,v]) => <div key={k}><dt>{k}</dt><dd>{v == null || v === '' ? '未填写' : v}</dd></div>)}</dl>;
}
export function Tickets({ items }: { items: Schema['B3Ticket'][] }) {
  return items.length ? <ul className="teach-tickets">{items.map(t => <li key={t.id}>
    <PageLink to={`/tickets/${t.id}`}>{t.content}<small>查看工单 →</small></PageLink>
  </li>)}</ul> : <p className="biz-note">暂无待处理工单。</p>;
}

export function Deadline({ alert }: { alert: Schema['B3Delivery']['alert'] }) {
  if (alert === 'overdue') return <span className="badge" data-tone="red">已逾期</span>;
  if (alert === 'near') return <span className="badge" data-tone="amber">临近 DDL</span>;
  return alert ? <span className="badge">{alert}</span> : null;
}

export function Completion({ percent }: { percent: number }) {
  return <span className="teach-progress"><progress max={100} value={percent} aria-label="完成进度" />{percent}%</span>;
}

export function TeachingDialog({ title, drawer, onDismiss, children }: {
  title: string; drawer?: boolean; onDismiss: () => void; children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const Title = drawer ? 'h1' : 'h2';
  // Close while the modal is still connected so the browser restores its opener.
  useLayoutEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return <dialog ref={ref} className={drawer ? 'teach-dialog teach-drawer' : 'teach-dialog'}
    aria-labelledby={titleId} onCancel={e => { e.preventDefault(); onDismiss(); }}>
    <header><Title id={titleId}>{title}</Title><button type="button" aria-label="关闭" onClick={onDismiss}>×</button></header>
    {children}
  </dialog>;
}

export function PageRows<T>({ items, size, unit, children }: {
  items: T[]; size: number; unit: string; children: (rows: T[]) => ReactNode;
}) {
  const [page, setPage] = useState(1);
  const count = Math.ceil(items.length / size);
  const current = Math.min(page, count);
  const offset = (current - 1) * size;
  const first = Math.max(1, Math.min(current - 2, count - 4));
  return <>
    {children(count <= 1 ? items : items.slice(offset, offset + size))}
    <div className="teach-pages">
      <span>共 {items.length} {unit} · 当前显示 {offset + 1}–{Math.min(items.length, offset + size)} {unit}</span>
      {count > 1 && <nav aria-label="记录分页">
        <button type="button" disabled={current === 1} onClick={() => setPage(current - 1)}>‹ 上一页</button>
        {Array.from({ length: Math.min(5, count) }, (_, i) => first + i).map(n =>
          <button key={n} type="button" aria-current={n === current ? 'page' : undefined} onClick={() => setPage(n)}>{n}</button>)}
        <button type="button" disabled={current === count} onClick={() => setPage(current + 1)}>下一页 ›</button>
      </nav>}
    </div>
  </>;
}
