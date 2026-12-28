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
export const nonHourlyOnly: readonly string[] = ['报销', '奖金', '工资'];
export const lessonCategories: readonly string[] = ['作品集', '夏令营预推免', '论文', '专利', '竞赛', '绩点辅导', '聊单咨询', '试听课', '讲座课', '南网', '实习', '英语课', ...nonHourlyOnly, '其他', '设计软件'];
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
const localTime = new Intl.DateTimeFormat('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const timeZone = localTime.resolvedOptions().timeZone;
const pad = (n: number) => String(n).padStart(2, '0');

function localInstant(day: string, time: string, nextDay = false) {
  if (!day || !time) return;
  const date = new Date(`${day}T00:00`);
  if (nextDay) date.setDate(date.getDate() + 1);
  const hour = Number(time.slice(0, 2));
  const minute = Number(time.slice(3, 5));
  date.setHours(hour, minute, 0, 0);
  if (date.getHours() === hour && date.getMinutes() === minute) return date;
}

// Only derive a missing value. Editing either field must not discard the other.
interface LessonTimeOptions {
  initialStart?: () => string;
  initialEnd?: () => string;
  initialMinutes?: string;
  units?: string;
}

export function useLessonTime(day: string, options: LessonTimeOptions = {}) {
  const [start, setStart] = useState(options.initialStart ?? '');
  const [end, setEnd] = useState(options.initialEnd ?? '');
  const [duration, setDuration] = useState(options.initialMinutes ?? '');
  const from = localInstant(day, start);
  const to = localInstant(day, end, end < start);
  const elapsed = from && to ? (to.getTime() - from.getTime()) / 60_000 : 0;
  const hours = Number(options.units || 0);
  const converted = Math.round(hours * 60);
  const value = duration ? Number(duration) : hours && Number((converted / 60).toFixed(2)) === hours ? converted : elapsed;
  const minutes = Number.isInteger(value) && value > 0 && value <= 1440 ? value : 0;
  const error = end && !start ? '填写结束时间时，请同时填写开始时间。'
    : day && start && !from ? '请填写有效的本地开始时间。'
      : day && end && (elapsed <= 0 || elapsed > 1440) ? '请核对起止时间，时间段须大于零且不超过 24 小时。' : '';
  const until = to ?? (from && minutes ? new Date(from.getTime() + minutes * 60_000) : undefined);
  let startedAt: string | undefined;
  if (from) {
    const offset = -from.getTimezoneOffset();
    const zone = `${offset < 0 ? '-' : '+'}${pad(Math.floor(Math.abs(offset) / 60))}:${pad(Math.abs(offset) % 60)}`;
    startedAt = `${day}T${start.slice(0, 5)}:00${zone}`;
  }
  return {
    start, setStart, setEnd, setDuration, error, minutes,
    duration: duration || String(minutes || ''),
    end: end || (until ? `${pad(until.getHours())}:${pad(until.getMinutes())}` : ''),
    startedAt, endedAt: to?.toISOString(),
    summary: from && until && !error ? `结束时间 ${localTime.format(until)} · ${timeZone}` : '',
  };
}

interface LessonClockFields {
  start: string; end: string; duration: string;
  setStart: (start: string) => void;
  setEnd: (end: string) => void;
  setDuration: (duration: string) => void;
}

export function LessonTimeFields({ timing, label, className, allowPending = false }: {
  timing: LessonClockFields; label: string; className?: string; allowPending?: boolean;
}) {
  return <>
    <label className={className}>开始时间（选填）<input name="startedAt" type="time" step="60" value={timing.start} onChange={e => timing.setStart(e.target.value)} /></label>
    <label className={className}>结束时间（选填）<input type="time" step="60" value={timing.end} onChange={e => timing.setEnd(e.target.value)} /></label>
    <label className={className}>{label}{allowPending && '（选填）'}<input name="minutes" type="number" required={!allowPending} min="1" max="1440" step="1" inputMode="numeric" placeholder={allowPending ? '可留空，稍后补录' : '1 至 1440'} value={timing.duration} onChange={e => timing.setDuration(e.target.value)} /></label>
  </>;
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
