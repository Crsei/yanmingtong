import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useLocation, useRouter } from '@tanstack/react-router';
import type { components } from '@yanmingtong/api-client';
import { useWorkspace } from '../../lib/workspace';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { PageLink } from '../../ui/Business';

export type S = components['schemas'];
export const ids = (id: string) => ({ path: { id } });
export const uuid = '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}';
export const kinds: Record<S['B2Delivery']['kind'], string> = { paper: '论文', portfolio: '作品集', competition: '竞赛', patent: '专利', writing: '文书', interview: '面试', other: '其他' };
export const studentPath = (id: string) => `/academic/students/${encodeURIComponent(id)}`;
export const deliveryPath = (id: string) => `/academic/deliveries/${encodeURIComponent(id)}`;
export const ticketPath = (id: string) => `/tickets/${encodeURIComponent(id)}`;
export function StudentLink({ id, children }: { id: string; children: ReactNode }) { return <PageLink to={studentPath(id)}>{children}</PageLink>; }
export function DeliveryLink({ id, children }: { id: string; children: ReactNode }) { return <PageLink to={deliveryPath(id)}>{children}</PageLink>; }
export function Field({ label, children }: { label: string; children: ReactNode }) { return <label className="biz-field"><span>{label}</span>{children}</label>; }
export function Facts({ pairs }: { pairs: ReadonlyArray<readonly [string, ReactNode]> }) {
  return <dl className="biz-facts">{pairs.map(([k,v]) => <div key={k}><dt>{k}</dt><dd>{v === '' || v == null ? '未填写' : v}</dd></div>)}</dl>;
}
export function useKey() { const { session } = useWorkspace(); return ['portal', session.bindingId, 'academic'] as const; }
// Store only non-sensitive classifications and the server paging cursor in the URL.
export function useBrowse() {
  const location = useLocation(); const router = useRouter(); const query = new URLSearchParams(location.searchStr);
  const allow = (key: string, values: readonly string[]) => { const v = query.get(key) ?? ''; return values.includes(v) ? v : ''; };
  const rawCursor = query.get('cursor') ?? '';
  const filters = { kind: allow('kind', Object.keys(kinds)), alert: allow('alert', ['near','overdue','none']), progress: allow('progress', ['ongoing','done']), assignment: allow('assignment', ['missing']), cursor: new RegExp(`^${uuid}$`).test(rawCursor) ? rawCursor : '' };
  function change(key: keyof typeof filters, v?: string) {
    const next = new URLSearchParams();
    for (const [k,value] of Object.entries({ ...filters, [key]: v ?? '' })) if (value) next.set(k,value);
    void router.navigate({ href: location.pathname + (next.size ? `?${next}` : '') });
  }
  return { filters, change };
}
export function useIntakes(cursor?: string) {
  const { api } = useWorkspace(); return useQuery({ queryKey: [...useKey(), 'intakes', cursor ?? ''], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/academic/intakes', { params: { query: { cursor, limit: 25 } }, signal })) });
}
export function usePlanningOptions() {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...useKey(), 'planning-options'], queryFn: async ({signal}) =>
    dataOrThrow(await api.GET('/academic/planning-options', {signal})) });
}
export function useOverview() {
  const { api } = useWorkspace(); return useQuery({ queryKey: [...useKey(), 'overview'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/academic/overview', { signal })) });
}
export function useSupervision() {
  const { api } = useWorkspace(); return useQuery({ queryKey: [...useKey(), 'supervision'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/academic/supervision', { signal })) });
}
export function useLearning(id: string) {
  const { api } = useWorkspace(); return useQuery({ enabled: !!id, queryKey: [...useKey(), 'learning', id], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/students/{id}/learning', { params: ids(id), signal })) });
}
// No B2/B3 command here accepts an idempotency key. Never transparently replay a write.
export function useSave<T>(send: () => Promise<T>) {
  const cache = useQueryClient(); const lock = useRef(false);
  const refresh = () => cache.invalidateQueries({ queryKey: ['portal'] });
  const mutation = useMutation({ mutationFn: send, retry: false, onSuccess: refresh,
    onError: async error => { if (!(error instanceof ApiFailure) || [401,403,404,409].includes(error.status) || error.status >= 500) await refresh(); },
    onSettled: () => { lock.current = false; },
  });
  const unknown = mutation.isError && (!(mutation.error instanceof ApiFailure) || mutation.error.status >= 500);
  return { ...mutation, submit: (e?: FormEvent) => { e?.preventDefault(); if (!lock.current && !unknown) { lock.current = true; mutation.mutate(); } },
    notice: mutation.isError ? <div className="error-panel" role="alert"><p>{explain(mutation.error)}</p>{unknown && <><p>提交结果未知。请先核对已刷新的业务记录；不要重复提交。</p><button type="button" className="button outline" onClick={() => mutation.reset()}>已核对记录</button></>}</div> : null,
    blocked: mutation.isPending || unknown };
}
// Keep the draft's original server version even when an active query is invalidated.
export function useBaseVersion(version: number) {
  const [base, setBase] = useState(version); const stale = base !== version;
  return { base, stale, guard: stale && <div className="error-panel" role="alert">记录已由版本 {base} 更新到 {version}。请对照上方最新内容后再提交。 <button className="button outline" type="button" onClick={() => setBase(version)}>已核对最新版本，保留草稿</button></div> };
}
